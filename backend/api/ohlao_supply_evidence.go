package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

// Group allowlists match the requested model (case-insensitive glob). Account
// mappings match source keys, case-sensitively, with trailing stars only.
type supplyAllowlist struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
	invalid bool
}

func (g supplyAllowlist) allows(model string) bool {
	if g.invalid {
		return false
	}
	if !g.Enabled {
		return true
	}
	for _, pattern := range g.Models {
		parts := strings.Split(strings.ToLower(strings.TrimSpace(pattern)), "*")
		for _, name := range []string{model, strings.TrimPrefix(model, "models/"), strings.TrimSuffix(model, "-thinking")} {
			name = strings.ToLower(name)
			if len(parts) == 1 {
				if name == parts[0] {
					return true
				}
				continue
			}
			rest, ok := strings.CutPrefix(name, parts[0])
			if !ok {
				continue
			}
			for _, part := range parts[1 : len(parts)-1] {
				_, rest, ok = strings.Cut(rest, part)
				if !ok {
					break
				}
			}
			if ok && strings.HasSuffix(rest, parts[len(parts)-1]) {
				return true
			}
		}
	}
	return false
}

type supplyMapping map[string]string

func (m supplyMapping) supports(model string) bool {
	if v, ok := m[model]; ok {
		return strings.TrimSpace(v) != ""
	}
	longest := -1
	target := ""
	for key, v := range m {
		if strings.HasSuffix(key, "*") && strings.HasPrefix(model, strings.TrimSuffix(key, "*")) && len(key) > longest {
			longest = len(key)
			target = v
		}
	}
	return strings.TrimSpace(target) != ""
}
func decodeSupplyMapping(raw string, unrestricted bool) supplyMapping {
	var m supplyMapping
	// A pass-through account accepts arbitrary model names locally. This alone
	// cannot prove that the upstream offers them. Ignore stale mapping entries.
	if unrestricted || json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

type supplyCoverage struct {
	Models    []string       `json:"models"`
	Source    string         `json:"source"`
	Providers map[string]int `json:"providers"`
	Missing   []string       `json:"missing"`
	Pending   bool           `json:"pending"`
	Minimum   int            `json:"minimum"`
	allow     supplyAllowlist
}

func (c supplyCoverage) covers(m supplyMapping) bool {
	if len(c.Models) == 0 || c.allow.invalid {
		return false
	}
	for _, name := range c.Models {
		if !c.allow.allows(name) || !m.supports(name) {
			return false
		}
	}
	return true
}
func (c supplyCoverage) count(accounts []OHLaoGroupEconomicsAccount, excluded int64, minProviders int) supplyCoverage {
	c.Providers = map[string]int{}
	c.Missing = nil
	c.Minimum = 0
	c.Pending = len(c.Models) == 0 || c.allow.invalid
	for i, model := range c.Models {
		hosts := map[string]bool{}
		for _, a := range accounts {
			if a.AccountID == excluded || !c.allow.allows(model) {
				continue
			}
			if len(a.mapping) == 0 || a.ProviderHost == "" {
				c.Pending = true
				continue
			}
			if a.mapping.supports(model) {
				hosts[a.ProviderHost] = true
			}
		}
		n := len(hosts)
		c.Providers[model] = n
		if i == 0 || n < c.Minimum {
			c.Minimum = n
		}
		if n < minProviders {
			c.Missing = append(c.Missing, model)
		}
	}
	return c
}
func loadSupplyDemand(ctx context.Context, db *sql.DB) map[int64][]string {
	rows, err := db.QueryContext(ctx, `select distinct group_id, coalesce(nullif(trim(requested_model),''),trim(model),'') as requested
 from usage_logs where created_at>=now()-interval '7 days' and group_id is not null order by 1,2`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := map[int64][]string{}
	for rows.Next() {
		var id int64
		var m string
		if rows.Scan(&id, &m) != nil {
			return nil
		}
		if m != "" && m != "unknown" {
			result[id] = append(result[id], m)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return result
}
func newSupplyCoverage(required, recent []string, raw string) supplyCoverage {
	c := supplyCoverage{Source: "contract"}
	c.allow.invalid = json.Unmarshal([]byte(raw), &c.allow) != nil
	if len(required) == 0 {
		required = recent
		c.Source = "usage_7d"
	}
	for _, m := range required {
		m = strings.TrimSpace(m)
		if m != "" && !slices.Contains(c.Models, m) {
			c.Models = append(c.Models, m)
		}
	}
	return c
}

type supplyPricing struct {
	Mode                                     string  `json:"mode"`
	ManualRate                               float64 `json:"manual_rate"`
	EffectiveRate                            float64 `json:"effective_rate"`
	ConservativeRate                         float64 `json:"conservative_rate"`
	ActiveOverrides                          int     `json:"active_overrides"`
	Configured                               int     `json:"configured"`
	Reason                                   string  `json:"reason,omitempty"`
	Samples                                  int     `json:"samples"`
	P10                                      float64 `json:"p10"`
	P50                                      float64 `json:"p50"`
	P90                                      float64 `json:"p90"`
	HistoryRead                              bool    `json:"history_read"`
	defaultNet, conservativeNet, selectedNet float64
}
type supplyOverride struct {
	configured, active int
	lowest             sql.NullFloat64
	standard           bool
}

func loadSupplyOverrides(ctx context.Context, db *sql.DB) (map[int64]supplyOverride, string) {
	// Access follows User.CanBindGroup, including restricted public groups. Do
	// not expose user identifiers. Missing permissions/schema fail closed.
	rExists, rReadable, rTable, rErr := probeSub2TableColumns(ctx, db, "user_group_rate_multipliers", "user_id", "group_id", "rate_multiplier", "expires_at")
	if rErr != nil {
		return nil, translateSub2DBErrorString(rErr, "专属价待核，无法检查专属倍率表权限")
	}
	if !rTable {
		return nil, "专属价待核：缺少 user_group_rate_multipliers 表"
	}
	for _, col := range []string{"user_id", "group_id", "rate_multiplier"} {
		if !rExists[col] || !rReadable[col] {
			return nil, "专属价待核：缺少 user_group_rate_multipliers(" + col + ") 只读权限或列结构"
		}
	}
	expiryClause := "true"
	if rExists["expires_at"] {
		if !rReadable["expires_at"] {
			return nil, "专属价待核：缺少 user_group_rate_multipliers(expires_at) 的 SELECT 权限"
		}
		expiryClause = "(r.expires_at is null or r.expires_at > now())"
	}

	rows, err := db.QueryContext(ctx, `with overrides as (
 select r.group_id,r.rate_multiplier,
 (u.deleted_at is null and u.status='active' and u.role='user' and not(lower(u.email)=any(coalesce($1::text[], '{}'::text[])))
 and (not g.is_exclusive and not u.restrict_public_groups or exists(select 1 from user_allowed_groups a where a.user_id=u.id and a.group_id=g.id))
 and `+expiryClause+`) as eligible
 from user_group_rate_multipliers r join users u on u.id=r.user_id join groups g on g.id=r.group_id
 where r.rate_multiplier is not null)
 select g.id,g.subscription_type='standard',count(o.rate_multiplier),count(*) filter(where o.eligible),min(o.rate_multiplier) filter(where o.eligible)
 from groups g left join overrides o on o.group_id=g.id where g.deleted_at is null and g.status='active' group by g.id,g.subscription_type`, pq.Array(ohlaoInternalUserEmails()))
	if err != nil {
		return nil, translateSub2DBErrorString(err, "专属价待核，无法读取有效用户或分组权限")
	}
	defer rows.Close()
	out := map[int64]supplyOverride{}
	for rows.Next() {
		var id int64
		var v supplyOverride
		if rows.Scan(&id, &v.standard, &v.configured, &v.active, &v.lowest) != nil {
			return nil, "专属价待核，专属倍率字段读取失败"
		}
		out[id] = v
	}
	if err := rows.Err(); err != nil {
		return nil, translateSub2DBErrorString(err, "专属价待核，无法读取有效用户或分组权限")
	}
	return out, ""
}
func loadSupplyHistory(ctx context.Context, db *sql.DB) map[int64]supplyPricing {
	rows, err := db.QueryContext(ctx, `select l.group_id,count(*),percentile_cont(array[.1,.5,.9]) within group(order by (l.actual_cost/l.total_cost)::double precision)
 from usage_logs l join users u on u.id=l.user_id where l.created_at>=now()-interval '7 days' and l.group_id is not null
 and l.subscription_id is null and l.billing_type=0 and l.total_cost>0 and l.actual_cost is not null and u.role='user' and not(lower(u.email)=any(coalesce($1::text[], '{}'::text[]))) group by l.group_id`, pq.Array(ohlaoInternalUserEmails()))
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[int64]supplyPricing{}
	for rows.Next() {
		var id int64
		var p supplyPricing
		var q pq.Float64Array
		if rows.Scan(&id, &p.Samples, &q) != nil || len(q) != 3 {
			return nil
		}
		p.P10, p.P50, p.P90 = q[0], q[1], q[2]
		out[id] = p
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}
func evaluateSupplyPrice(rate, discount float64, ct storage.OHLaoGroupSupplyContract, overrides map[int64]supplyOverride, history map[int64]supplyPricing, id int64, overrideReason ...string) supplyPricing {
	p := history[id]
	p.HistoryRead = history != nil
	p.Mode = ct.PriceMode
	p.ManualRate = ct.ManualSellRate
	if p.Mode == "" {
		p.Mode = "minimum"
	}
	v, ok := overrides[id]
	p.Configured = v.configured
	p.ActiveOverrides = v.active
	p.ConservativeRate = rate
	if v.lowest.Valid {
		p.ConservativeRate = math.Min(rate, v.lowest.Float64)
	}
	p.EffectiveRate = p.ConservativeRate
	switch p.Mode {
	case "default":
		p.EffectiveRate = rate
	case "manual":
		p.EffectiveRate = p.ManualRate
		p.ConservativeRate = math.Min(p.ConservativeRate, p.ManualRate)
	case "minimum":
	default:
		p.Reason = "未知售价策略"
	}
	factor := 1 - discount/100
	p.defaultNet = rate * factor
	p.conservativeNet = p.ConservativeRate * factor
	p.selectedNet = p.EffectiveRate * factor
	if !ok {
		reason := ""
		if len(overrideReason) > 0 {
			reason = strings.TrimSpace(overrideReason[0])
		}
		if reason == "" {
			reason = "专属价待核，无法读取有效用户或分组权限"
		}
		p.Reason = reason
	} else if !v.standard {
		p.Reason = "订阅组需单独核价"
	} else if p.conservativeNet <= 0 || p.selectedNet <= 0 {
		p.Reason = "有效售价为零或无效"
	}
	return p
}
func supplyMargin(net, cost float64) float64 {
	if net <= 0 {
		return 0
	}
	return 100 * (net - cost) / net
}
func (p supplyPricing) admit(cost, threshold float64) bool {
	return p.Reason == "" && cost > 0 && p.conservativeNet > 0 && supplyMargin(p.conservativeNet, cost) >= threshold && supplyMargin(p.selectedNet, cost) >= threshold
}

func (p supplyPricing) margin(cost float64) *float64 {
	if p.Reason != "" || cost <= 0 {
		return nil
	}
	m := supplyMargin(p.conservativeNet, cost)
	return &m
}
func loadSupplyPriceBook(ctx context.Context, ops *gorm.DB, sub *sql.DB, policy OHLaoAutopilotPolicy) (map[int64]supplyPricing, map[int64]float64) {
	var contracts []storage.OHLaoGroupSupplyContract
	if ops == nil || ops.WithContext(ctx).Find(&contracts).Error != nil {
		return nil, nil
	}
	byID := map[int64]storage.OHLaoGroupSupplyContract{}
	for _, ct := range contracts {
		byID[ct.GroupID] = ct
	}
	overrides, overrideReason := loadSupplyOverrides(ctx, sub)
	rows, err := sub.QueryContext(ctx, `select id,coalesce(rate_multiplier,0) from groups where status='active' and deleted_at is null`)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	prices := map[int64]supplyPricing{}
	margins := map[int64]float64{}
	for rows.Next() {
		var id int64
		var rate float64
		if rows.Scan(&id, &rate) != nil {
			return nil, nil
		}
		ct := byID[id]
		prices[id] = evaluateSupplyPrice(rate, policy.SellerDiscountFactorPct, ct, overrides, nil, id, overrideReason)
		margins[id] = policy.MinNetMarginPct
		if ct.MinNetMarginPct != nil {
			margins[id] = *ct.MinNetMarginPct
		}
	}
	if rows.Err() != nil {
		return nil, nil
	}
	return prices, margins
}
func confirmStandby(ctx context.Context, ops *gorm.DB, sub *sql.DB, gid, aid int64, channel uint, key int64, auto bool) bool {
	policy := loadOHLaoAutopilotPolicy(ctx, ops)
	if auto && (!policy.Enabled || policy.Mode != autopilotModeFull || !policy.AutoStandbyPromoteEnabled) {
		return false
	}
	rows, err := buildOHLaoGroupEconomicsMatrix(ctx, ops, sub, policy)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if row.GroupID == gid && row.SingleProviderRisk && (!auto || row.OperatorLockedUntil == nil) {
			for _, c := range row.StandbyCandidates {
				if c.LinkedAccountID == aid && channel == c.ChannelID && key == c.UpstreamKeyID && (!auto || c.StandbyApproved) {
					return true
				}
			}
		}
	}
	return false
}
