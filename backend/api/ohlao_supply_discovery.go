package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type supplyOffer struct {
	siteID         uint
	NeedsQuota     bool                      `json:"needs_quota,omitempty"`
	Source         string                    `json:"source"`
	Revision       string                    `json:"revision"`
	GroupID        int64                     `json:"group_id"`
	ChannelID      uint                      `json:"channel_id"`
	Channel        string                    `json:"channel"`
	Host           string                    `json:"host"`
	Independent    bool                      `json:"independent"`
	Upstream       string                    `json:"upstream"`
	UpstreamID     int64                     `json:"upstream_id"`
	Covered        []string                  `json:"covered"`
	Missing        []string                  `json:"missing"`
	Billing        []string                  `json:"billing"`
	Cost           float64                   `json:"cost"`
	Status         string                    `json:"status"`
	KeyID          int64                     `json:"key_id,omitempty"`
	AccountID      int64                     `json:"account_id,omitempty"`
	Schedulable    *bool                     `json:"schedulable,omitempty"`
	AccountStatus  string                    `json:"account_status,omitempty"`
	Samples        int                       `json:"samples"`
	Success        *float64                  `json:"success,omitempty"`
	P95            *float64                  `json:"p95,omitempty"`
	LastRequestAt  *time.Time                `json:"last_request_at,omitempty"`
	TelemetryKnown bool                      `json:"telemetry_known,omitempty"`
	Block          string                    `json:"block,omitempty"`
	Pool           *storage.OHLaoSupplyEntry `json:"pool,omitempty"`
	ch             storage.Channel
	target         OHLaoGroupEconomicsRow
}

func supplyHash(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func supplyFactor(ch storage.Channel) float64 {
	base, local, _ := ohlaoQuotaExchangeRates()
	if local > 0 {
		return effectiveChannelQuotaCNYRate(ch, base) / local
	}
	return effectiveChannelDiscountRate(ch.DiscountRate)
}
func supplyGroupMatch(name string, id int64, group string, groupID int64) bool {
	if id > 0 && groupID > 0 {
		return id == groupID
	}
	return name != "" && strings.TrimSpace(name) == strings.TrimSpace(group)
}
func (o *supplyOffer) classify(keys []storage.OHLaoUpstreamKeySnapshot, accounts map[int64]ohlaoAccountKeyBaseline, now time.Time) {
	o.Status = "new_key"
	for _, k := range keys {
		if !supplyGroupMatch(o.Upstream, o.UpstreamID, k.UpstreamGroup, k.UpstreamGroupID) {
			if o.UpstreamID > 0 && slices.Contains(parseJSONInt64Slice(k.FallbackGroupIDsJSON), o.UpstreamID) && o.KeyID == 0 {
				o.Status = "unknown"
				o.KeyID = k.UpstreamKeyID
			}
			continue
		}
		if k.UpstreamStatus != 1 || k.MissingStreak != 0 || k.LastSeenAt.Before(now.Add(-15*time.Minute)) || (!k.UnlimitedQuota && k.RemainQuota <= 0) || k.HealthFlag == "disabled" || k.HealthFlag == "removed" {
			if o.Status == "new_key" {
				o.Status = "unknown"
			}
			continue
		}
		var ids map[int64]string
		_ = json.Unmarshal([]byte(k.LinkedCredentialsJSON), &ids)
		linked := parseJSONInt64Slice(k.LinkedAccountIDsJSON)
		if len(linked) == 0 && o.Status != "reuse" && o.Status != "link_key" {
			o.KeyID = k.UpstreamKeyID
			o.Status = "link_key"
		}
		for _, id := range linked {
			a, ok := accounts[id]
			if !ok || ids[id] != autopilotAccountIdentity(a) {
				if o.Status == "new_key" {
					o.Status = "unknown"
				}
				continue
			}
			for _, g := range a.GroupRates {
				if g.ID == o.GroupID {
					o.AccountID = id
					o.KeyID = k.UpstreamKeyID
					o.Status = "bound"
					sched := strings.EqualFold(strings.TrimSpace(a.Status), "active") && a.Schedulable
					o.Schedulable = &sched
					o.AccountStatus = strings.TrimSpace(a.Status)
					return
				}
			}
			if a.Status == "active" && a.Schedulable && strings.EqualFold(a.Platform, o.target.Platform) {
				o.AccountID = id
				o.KeyID = k.UpstreamKeyID
				o.Status = "reuse"
			} else if o.Status == "new_key" {
				o.Status = "unknown"
			}
		}
	}
}
func (o *supplyOffer) boundStateLabel() string {
	if o.siteID != 0 {
		return "已在服务"
	}
	if o.AccountStatus != "" && !strings.EqualFold(o.AccountStatus, "active") {
		return fmt.Sprintf("已绑定 · 账号未启用（%s）", o.AccountStatus)
	}
	if o.Schedulable != nil && !*o.Schedulable {
		if o.Pool != nil && o.Pool.State == "ready" {
			return "已绑定 · 冷备（未放量）"
		}
		return "已绑定 · 调度关闭"
	}
	if !o.TelemetryKnown {
		return "已绑定 · 可调度（近期统计未知）"
	}
	if o.Samples == 0 {
		return "可调度 · 近 24h 无流量"
	}
	return "已在服务"
}

func (o *supplyOffer) eligibility() string {
	u, err := url.Parse(o.ch.SiteURL)
	switch {
	case o.Status == "bound":
		return o.boundStateLabel()
	case o.Status == "unknown" || o.Status == "catalog":
		return "需人工确认分组和权限"
	case err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || !o.Independent:
		return "来源未知或与组内来源重复"
	case len(o.Covered) == 0 || len(o.Missing) > 0:
		return "目标模型覆盖不足或待核"
	case len(o.Billing) != 1 || o.Billing[0] != storage.BillingKindToken:
		return "计费口径待核"
	case o.target.Pricing.Reason != "":
		return o.target.Pricing.Reason
	case !o.target.Pricing.admit(o.Cost, o.target.MinMargin):
		return "成本待核或保守毛利不足"
	case o.ch.Type != storage.ChannelTypeSub2API && o.ch.Type != storage.ChannelTypeNewAPI:
		return "渠道不支持自动接入"
	case o.ch.Type == storage.ChannelTypeSub2API && o.UpstreamID <= 0:
		return "上游分组编号待核"
	case o.target.OperatorLockedUntil != nil:
		return "销售组已锁定"
	}
	return ""
}

// Only read local inventory and existing account telemetry. Never probe a model.
func scanSupply(ctx context.Context, d *Deps, sub *sql.DB, gid int64) ([]supplyOffer, error) {
	matrix, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, sub, loadOHLaoAutopilotPolicy(ctx, d.DB))
	if err != nil {
		return nil, err
	}
	var target OHLaoGroupEconomicsRow
	for _, r := range matrix {
		if r.GroupID == gid {
			target = r
			break
		}
	}
	if target.GroupID == 0 {
		return nil, errors.New("目标分组不可用")
	}
	acc, err := loadChannelKeyAccountRows(ctx, sub)
	if err != nil {
		return nil, err
	}
	accounts := map[int64]ohlaoAccountKeyBaseline{}
	for _, a := range acc {
		accounts[a.Baseline.ID] = a.Baseline
	}
	return scanSupplyCatalog(ctx, d, sub, target, accounts, nil)
}
func scanSupplyCatalog(ctx context.Context, d *Deps, sub *sql.DB, target OHLaoGroupEconomicsRow, accounts map[int64]ohlaoAccountKeyBaseline, site *newAPISupplySite) ([]supplyOffer, error) {
	gid := target.GroupID
	var siteID uint
	if site != nil {
		siteID = site.client.siteID
	}
	var err error
	db := d.DB.WithContext(ctx)
	var channels []storage.Channel
	var rates []storage.RateSnapshot
	var models []storage.UpstreamModel
	var keys []storage.OHLaoUpstreamKeySnapshot
	var entries []storage.OHLaoSupplyEntry
	owner := "main"
	if siteID != 0 {
		owner = ownedInstanceID(siteID)
	}
	rows := storage.InstanceRows(db, owner)
	if err = db.Where("instance_id = ? AND archived_at is null", owner).Find(&channels).Error; err != nil {
		return nil, err
	}
	if err = rows.Order("channel_id,model_name").Find(&rates).Error; err != nil {
		return nil, err
	}
	if err = rows.Select("channel_id,group_name,group_id,model_name,billing_kind,group_ratio,fetched_at").Order("channel_id,group_name,model_name").Find(&models).Error; err != nil {
		return nil, err
	}
	if err = rows.Order("channel_id,upstream_key_id").Find(&keys).Error; err != nil {
		return nil, err
	}
	if err = db.Where("site_id=? and group_id=?", siteID, gid).Find(&entries).Error; err != nil {
		return nil, err
	}
	byChannel := map[uint]storage.Channel{}
	byKey := map[uint][]storage.OHLaoUpstreamKeySnapshot{}
	pool := map[string]*storage.OHLaoSupplyEntry{}
	for _, ch := range channels {
		byChannel[ch.ID] = ch
	}
	for _, k := range keys {
		byKey[k.ChannelID] = append(byKey[k.ChannelID], k)
	}
	for i := range entries {
		pool[entries[i].Source] = &entries[i]
	}
	type groupKey struct {
		channel uint
		name    string
	}
	type catalog struct {
		rate     storage.RateSnapshot
		models   map[string]storage.UpstreamModel
		conflict bool
	}
	groups := map[groupKey]*catalog{}
	for _, r := range rates {
		groups[groupKey{r.ChannelID, r.ModelName}] = &catalog{r, map[string]storage.UpstreamModel{}, false}
	}
	for _, m := range models {
		k := groupKey{m.ChannelID, m.GroupName}
		g := groups[k]
		if g == nil {
			g = &catalog{storage.RateSnapshot{ChannelID: m.ChannelID, ModelName: m.GroupName, UpstreamGroupID: m.GroupID}, map[string]storage.UpstreamModel{}, false}
			groups[k] = g
		}
		if !supplyGroupMatch(k.name, g.rate.UpstreamGroupID, m.GroupName, m.GroupID) {
			g.conflict = true
		}
		g.models[m.ModelName] = m
	}
	var result []supplyOffer
	now := time.Now()
	var accountIDs []int64
	for k, g := range groups {
		ch, ok := byChannel[k.channel]
		if !ok {
			continue
		}
		r := g.rate
		o := supplyOffer{GroupID: gid, ChannelID: ch.ID, Channel: ch.Name, Host: providerHostFromURL(ch.SiteURL, ""), Independent: true, Upstream: k.name, UpstreamID: r.UpstreamGroupID, ch: ch, target: target}
		o.Source = supplyHash([]any{gid, ch.ID, k.name, r.UpstreamGroupID})
		if site != nil {
			o.siteID = siteID
			o.Source = supplyHash([]any{siteID, site.client.cred.BaseURL, target.GroupName, ch.ID, k.name, r.UpstreamGroupID})
		}
		o.Pool = pool[o.Source]
		for _, a := range target.Accounts {
			if a.ProviderHost == o.Host || a.ChannelID == ch.ID {
				o.Independent = false
			}
		}
		for _, name := range target.Coverage.Models {
			m, ok := g.models[name]
			if !ok || !target.Coverage.allow.allows(name) {
				o.Missing = append(o.Missing, name)
				continue
			}
			o.Covered = append(o.Covered, name)
			if !slices.Contains(o.Billing, m.BillingKind) {
				o.Billing = append(o.Billing, m.BillingKind)
			}
			if m.FetchedAt.Before(now.Add(-24 * time.Hour)) {
				g.conflict = true
			}
		}
		o.Cost = r.Ratio * supplyFactor(ch) * connector.RechargeCostFactor(ch.RechargeMultiplier, ch.RechargeMultiplierMode)
		if site == nil {
			o.classify(byKey[ch.ID], accounts, now)
		} else {
			site.classify(&o, byKey[ch.ID], now)
		}
		o.NeedsQuota = o.Status == "new_key" && ch.Type == storage.ChannelTypeNewAPI && o.Pool == nil
		if o.Status != "bound" {
			switch {
			case g.conflict || k.name == "" || r.ID > 0 && r.LastSeenAt.Before(now.Add(-24*time.Hour)):
				o.Status = "unknown"
			case r.ID == 0:
				o.Status = "catalog"
			}
		}
		if site != nil && o.Status == "bound" && o.Schedulable == nil {
			sched := true
			o.Schedulable = &sched
			if o.AccountStatus == "" {
				o.AccountStatus = "active"
			}
		}
		if o.AccountID > 0 {
			accountIDs = append(accountIDs, o.AccountID)
		}
		result = append(result, o)
	}
	var stats map[int64]supplyOffer
	var telemetryOK bool
	if site == nil {
		stats, telemetryOK = supplyTelemetry(ctx, sub, accountIDs)
	} else {
		stats = site.stats
		telemetryOK = site.stats != nil
	}
	for i := range result {
		o := &result[i]
		s := stats[o.AccountID]
		o.Success, o.Samples, o.P95, o.LastRequestAt = s.Success, s.Samples, s.P95, s.LastRequestAt
		o.TelemetryKnown = telemetryOK && o.AccountID > 0
		o.Block = o.eligibility()
		snapshot := *o
		snapshot.LastRequestAt = nil
		snapshot.TelemetryKnown = false
		if site != nil {
			snapshot.Samples = 0
			snapshot.Success = nil
			snapshot.P95 = nil
		}
		o.Revision = supplyHash([]any{snapshot, target.GroupName, target.Pricing, target.MinMargin, o.ch.SiteURL})
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if len(a.Covered) != len(b.Covered) {
			return len(a.Covered) > len(b.Covered)
		}
		if a.Cost != b.Cost {
			return a.Cost < b.Cost
		}
		return a.Source < b.Source
	})
	return result, nil
}
func supplyTelemetry(ctx context.Context, db *sql.DB, ids []int64) (map[int64]supplyOffer, bool) {
	if len(ids) == 0 {
		return map[int64]supplyOffer{}, true
	}
	includeErrorLogs := true
	if errCols, errReadable, errTable, probeErr := probeSub2TableColumns(ctx, db, "ops_error_logs", "account_id", "status_code", "created_at"); probeErr == nil {
		if !errTable || !errCols["account_id"] || !errReadable["account_id"] || !errCols["status_code"] || !errReadable["status_code"] || !errCols["created_at"] || !errReadable["created_at"] {
			includeErrorLogs = false
		}
	}
	obsSQL := `select account_id,1 as ok,case when stream and first_token_ms>0 then first_token_ms end as ttft,created_at from usage_logs where account_id=any($1) and created_at>=now()-interval '24 hours'`
	if includeErrorLogs {
		obsSQL += ` union all select account_id,0,null,created_at from ops_error_logs where account_id=any($1) and status_code>=400 and created_at>=now()-interval '24 hours'`
	}
	rows, err := db.QueryContext(ctx, `with observations as (`+obsSQL+`)
 select account_id,count(*),100.0*avg(ok),percentile_cont(.95) within group(order by ttft),max(created_at) from observations group by account_id`, pq.Array(ids))
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	out := map[int64]supplyOffer{}
	for rows.Next() {
		var s supplyOffer
		var lastAt sql.NullTime
		if rows.Scan(&s.AccountID, &s.Samples, &s.Success, &s.P95, &lastAt) != nil {
			return nil, false
		}
		if lastAt.Valid {
			t := lastAt.Time
			s.LastRequestAt = &t
		}
		out[s.AccountID] = s
	}
	if rows.Err() != nil {
		return nil, false
	}
	return out, true
}
func supplyPreview(c *gin.Context, d *Deps) {
	var in struct {
		GroupID int64             `json:"group_id"`
		Known   map[string]string `json:"known"`
	}
	if c.ShouldBindJSON(&in) != nil || in.GroupID <= 0 {
		fail(c, 400, errors.New("请选择销售组"))
		return
	}
	ctx := c.Request.Context()
	sub, err := openSub2DB(ctx)
	if err != nil {
		fail(c, 502, translateSub2DBError(err))
		return
	}
	offers, err := scanSupply(ctx, d, sub, in.GroupID)
	if err != nil {
		fail(c, 502, translateSub2DBError(err))
		return
	}
	writeSupplyPreview(c, offers, in.Known)
}
func writeSupplyPreview(c *gin.Context, offers []supplyOffer, known map[string]string) {
	changed := []supplyOffer{}
	for _, o := range offers {
		if known[o.Source] != o.Revision {
			changed = append(changed, o)
		}
		delete(known, o.Source)
	}
	removed := []string{}
	for id := range known {
		removed = append(removed, id)
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"offers": changed, "removed": removed, "total": len(offers)}})
}
