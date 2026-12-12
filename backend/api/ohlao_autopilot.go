package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Serialize local reconciliation and operator actions across independent schedulers.
var autopilotMutationMu sync.Mutex

const (
	autopilotModeObserve  = "observe"
	autopilotModeStopLoss = "stop_loss"
	autopilotModeFull     = "autopilot"

	autopilotStatusPending     = "pending"
	autopilotStatusAutoApplied = "auto_applied"
	autopilotStatusApplied     = "applied"
	autopilotStatusRolledBack  = "rolled_back"
	autopilotStatusDismissed   = "dismissed"
	autopilotStatusResolved    = "resolved"

	autopilotKindRealCostSurge      = "real_cost_surge"
	autopilotKindSingleProviderRisk = "single_provider_risk"
	autopilotKindCostDragAccount    = "cost_drag_account"
	autopilotKindPriorityInverted   = "priority_inverted"
	autopilotKindKeyInvalidated     = "key_invalidated"
	autopilotKindUpstreamRemoved    = "upstream_removed"
	autopilotKindUpstreamAdded      = "upstream_added"
	autopilotKindArbitrage          = "arbitrage_opportunity"
	autopilotKindModelDrift         = "model_drift"
	autopilotKindCostSynced         = "cost_synced"
	autopilotKindStandbyPromoted    = "standby_promoted"
)

// OHLaoAutopilotPolicy defines the unmanned stop-loss, redundancy, and safety guardrails.
type OHLaoAutopilotPolicy struct {
	Enabled                    bool    `json:"enabled"`
	Mode                       string  `json:"mode"` // observe | stop_loss | autopilot
	MinNetMarginPct            float64 `json:"min_net_margin_pct"`
	RecoveryMarginPct          float64 `json:"recovery_margin_pct"`
	SellerDiscountFactorPct    float64 `json:"seller_discount_factor_pct"`
	MinUniqueProviders         int     `json:"min_unique_providers"`
	SyncAccountCostEnabled     bool    `json:"sync_account_cost_enabled"`
	AutoRebalancePriority      bool    `json:"auto_rebalance_priority"`
	RealCostBreakerEnabled     bool    `json:"real_cost_breaker_enabled"`
	RealCostMinSamples         int64   `json:"real_cost_min_samples"`
	RealCostMinSpendUSD        float64 `json:"real_cost_min_spend_usd"`
	RealCostMaxDriftPct        float64 `json:"real_cost_max_drift_pct"`
	AutoDisableInvalidKeys     bool    `json:"auto_disable_invalid_keys"`
	AutoModelSyncEnabled       bool    `json:"auto_model_sync_enabled"`
	AutoStandbyPromoteEnabled  bool    `json:"auto_standby_promote_enabled"`
	OfficialOutageGuardEnabled bool    `json:"official_outage_guard_enabled"`
	HourlyLossCapUSD           float64 `json:"hourly_loss_cap_usd"`
	BlastRadiusMaxPer10m       int     `json:"blast_radius_max_per_10m"`
	OperatorLockMinutes        int     `json:"operator_lock_minutes"`
	ArbitrageMinSavingsPct     float64 `json:"arbitrage_min_savings_pct"`
}

func defaultOHLaoAutopilotPolicy() OHLaoAutopilotPolicy {
	return OHLaoAutopilotPolicy{
		Enabled:                    false,
		Mode:                       autopilotModeObserve,
		MinNetMarginPct:            5.0,
		RecoveryMarginPct:          10.0,
		SellerDiscountFactorPct:    5.0,
		MinUniqueProviders:         2,
		SyncAccountCostEnabled:     true,
		AutoRebalancePriority:      true,
		RealCostBreakerEnabled:     true,
		RealCostMinSamples:         5,
		RealCostMinSpendUSD:        1.5,
		RealCostMaxDriftPct:        15.0,
		AutoDisableInvalidKeys:     true,
		AutoModelSyncEnabled:       true,
		AutoStandbyPromoteEnabled:  false,
		OfficialOutageGuardEnabled: true,
		HourlyLossCapUSD:           0,
		BlastRadiusMaxPer10m:       6,
		OperatorLockMinutes:        60,
		ArbitrageMinSavingsPct:     15.0,
	}
}

func normalizeOHLaoAutopilotPolicy(in OHLaoAutopilotPolicy) OHLaoAutopilotPolicy {
	def := defaultOHLaoAutopilotPolicy()
	out := in
	mode := strings.ToLower(strings.TrimSpace(out.Mode))
	switch mode {
	case autopilotModeObserve, autopilotModeStopLoss, autopilotModeFull:
		out.Mode = mode
	default:
		out.Mode = def.Mode
	}
	out.MinNetMarginPct = clampFloat(out.MinNetMarginPct, 0, 80, def.MinNetMarginPct)
	out.RecoveryMarginPct = clampFloat(out.RecoveryMarginPct, out.MinNetMarginPct, 90, math.Max(def.RecoveryMarginPct, out.MinNetMarginPct+2))
	out.SellerDiscountFactorPct = clampFloat(out.SellerDiscountFactorPct, 0, 50, def.SellerDiscountFactorPct)
	if out.MinUniqueProviders < 1 {
		out.MinUniqueProviders = def.MinUniqueProviders
	} else if out.MinUniqueProviders > 10 {
		out.MinUniqueProviders = 10
	}
	if out.RealCostMinSamples < 1 {
		out.RealCostMinSamples = def.RealCostMinSamples
	} else if out.RealCostMinSamples > 500 {
		out.RealCostMinSamples = 500
	}
	out.RealCostMinSpendUSD = clampFloat(out.RealCostMinSpendUSD, 0, 1000, def.RealCostMinSpendUSD)
	out.RealCostMaxDriftPct = clampFloat(out.RealCostMaxDriftPct, 1, 500, def.RealCostMaxDriftPct)
	out.HourlyLossCapUSD = clampFloat(out.HourlyLossCapUSD, 0, 1000, def.HourlyLossCapUSD)
	if out.BlastRadiusMaxPer10m < 1 {
		out.BlastRadiusMaxPer10m = def.BlastRadiusMaxPer10m
	} else if out.BlastRadiusMaxPer10m > 100 {
		out.BlastRadiusMaxPer10m = 100
	}
	if out.OperatorLockMinutes < 0 {
		out.OperatorLockMinutes = def.OperatorLockMinutes
	} else if out.OperatorLockMinutes > 1440 {
		out.OperatorLockMinutes = 1440
	}
	out.ArbitrageMinSavingsPct = clampFloat(out.ArbitrageMinSavingsPct, 1, 90, def.ArbitrageMinSavingsPct)
	return out
}

func loadOHLaoAutopilotPolicy(ctx context.Context, db *gorm.DB) OHLaoAutopilotPolicy {
	def := defaultOHLaoAutopilotPolicy()
	if db == nil {
		return def
	}
	var rec storage.OHLaoAutopilotPolicyRecord
	if err := db.WithContext(ctx).First(&rec, 1).Error; err != nil {
		return def
	}
	if strings.TrimSpace(rec.PolicyJSON) == "" {
		return def
	}
	parsed := def
	if err := json.Unmarshal([]byte(rec.PolicyJSON), &parsed); err != nil {
		return def
	}
	return normalizeOHLaoAutopilotPolicy(parsed)
}

func saveOHLaoAutopilotPolicy(ctx context.Context, db *gorm.DB, in OHLaoAutopilotPolicy) (OHLaoAutopilotPolicy, error) {
	if in.HourlyLossCapUSD > 0 {
		return OHLaoAutopilotPolicy{}, errors.New("小时亏损额度尚未接入实扣账本，不能作为自动止损保护；请使用实测成本熔断阈值")
	}
	if db == nil {
		return OHLaoAutopilotPolicy{}, errors.New("database not configured")
	}
	norm := normalizeOHLaoAutopilotPolicy(in)
	raw, err := json.Marshal(norm)
	if err != nil {
		return OHLaoAutopilotPolicy{}, err
	}
	rec := storage.OHLaoAutopilotPolicyRecord{
		ID:         1,
		PolicyJSON: string(raw),
		UpdatedAt:  time.Now(),
	}
	if err := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"policy_json", "updated_at"}),
	}).Create(&rec).Error; err != nil {
		return OHLaoAutopilotPolicy{}, err
	}
	return norm, nil
}

// OHLaoGroupEconomicsAccount describes a live account inside one Sub2API group.
type OHLaoGroupEconomicsAccount struct {
	AccountID         int64   `json:"account_id"`
	AccountName       string  `json:"account_name"`
	ProviderHost      string  `json:"provider_host"`
	AccountType       string  `json:"account_type"`
	Priority          int64   `json:"priority"`
	GroupPriority     int64   `json:"group_priority"`
	RateMultiplier    float64 `json:"rate_multiplier"`
	EffectiveCost     float64 `json:"effective_cost"`
	NetMarginPct      float64 `json:"net_margin_pct"`
	ModelMappingCount int     `json:"model_mapping_count"`
	ChannelID         uint    `json:"channel_id,omitempty"`
	ChannelName       string  `json:"channel_name,omitempty"`
}

// OHLaoStandbyCandidate describes an approved or eligible key that can reinforce a group.
type OHLaoStandbyCandidate struct {
	ChannelID       uint     `json:"channel_id"`
	ChannelName     string   `json:"channel_name"`
	UpstreamKeyID   int64    `json:"upstream_key_id"`
	KeyName         string   `json:"key_name"`
	UpstreamGroup   string   `json:"upstream_group"`
	EffectiveRatio  float64  `json:"effective_ratio"`
	ProjectedMargin float64  `json:"projected_margin_pct"`
	StandbyApproved bool     `json:"standby_approved"`
	LinkedAccountID int64    `json:"linked_account_id,omitempty"`
	CapabilityTags  []string `json:"capability_tags,omitempty"`
}

// OHLaoGroupEconomicsRow is the per-group profit & redundancy health card.
type OHLaoGroupEconomicsRow struct {
	GroupID                int64                        `json:"group_id"`
	GroupName              string                       `json:"group_name"`
	Platform               string                       `json:"platform"`
	SellRate               float64                      `json:"sell_rate"`
	NetSellRate            float64                      `json:"net_sell_rate"`
	MinCost                float64                      `json:"min_cost"`
	MaxCost                float64                      `json:"max_cost"`
	WorstSpread            float64                      `json:"worst_spread"`
	WorstNetMarginPct      float64                      `json:"worst_net_margin_pct"`
	ActiveAccounts         int                          `json:"active_accounts"`
	UniqueProviders        int                          `json:"unique_providers"`
	MinUniqueProviders     int                          `json:"min_unique_providers"`
	SingleProviderRisk     bool                         `json:"single_provider_risk"`
	PriorityInverted       bool                         `json:"priority_inverted"`
	CostDragAccountID      int64                        `json:"cost_drag_account_id,omitempty"`
	CostDragAccountName    string                       `json:"cost_drag_account_name,omitempty"`
	CostDragImprovedMargin float64                      `json:"cost_drag_improved_margin_pct,omitempty"`
	EmptyModelMappingCount int                          `json:"empty_model_mapping_count"`
	HealthLevel            string                       `json:"health_level"` // healthy | warning | critical
	Issues                 []string                     `json:"issues"`
	CapabilityTags         []string                     `json:"capability_tags"`
	OperatorLockedUntil    *time.Time                   `json:"operator_locked_until,omitempty"`
	Accounts               []OHLaoGroupEconomicsAccount `json:"accounts"`
	StandbyCandidates      []OHLaoStandbyCandidate      `json:"standby_candidates"`
}

type ohlaoAutopilotOverview struct {
	Policy             OHLaoAutopilotPolicy           `json:"policy"`
	WriteDisabled      bool                           `json:"write_disabled"`
	BlastRadiusUsed10m int64                          `json:"blast_radius_used_10m"`
	BlastRadiusTripped bool                           `json:"blast_radius_tripped"`
	Sub2APIConnected   bool                           `json:"sub2api_connected"`
	Sub2APIError       string                         `json:"sub2api_error,omitempty"`
	OfficialStatuses   []OHLaoOfficialProviderStatus  `json:"official_statuses,omitempty"`
	GuardActiveVendors []string                       `json:"guard_active_vendors,omitempty"`
	Matrix             []OHLaoGroupEconomicsRow       `json:"matrix"`
	PendingActions     []storage.OHLaoAutopilotAction `json:"pending_actions"`
	RecentAutoActions  []storage.OHLaoAutopilotAction `json:"recent_auto_actions"`
	Summary            ohlaoAutopilotSummary          `json:"summary"`
	GeneratedAt        time.Time                      `json:"generated_at"`
}

type ohlaoAutopilotSummary struct {
	TotalGroups         int `json:"total_groups"`
	SingleProviderCount int `json:"single_provider_count"`
	PriorityInvertCount int `json:"priority_invert_count"`
	CostDragCount       int `json:"cost_drag_count"`
	EmptyModelMapCount  int `json:"empty_model_map_count"`
	PendingActionCount  int `json:"pending_action_count"`
	P0PendingCount      int `json:"p0_pending_count"`
	AutoApplied24h      int `json:"auto_applied_24h"`
}

type ohlaoAutopilotRunResult struct {
	Mode               string    `json:"mode"`
	AutoAppliedCount   int       `json:"auto_applied_count"`
	PendingCreated     int       `json:"pending_created"`
	CostSyncedCount    int       `json:"cost_synced_count"`
	RealCostTripped    int       `json:"real_cost_tripped"`
	StandbyPromoted    int       `json:"standby_promoted"`
	BlastRadiusTripped bool      `json:"blast_radius_tripped"`
	GuardActiveVendors []string  `json:"guard_active_vendors,omitempty"`
	Notes              []string  `json:"notes"`
	RanAt              time.Time `json:"ran_at"`
}

// inferCapabilityTags extracts normalized scenario capability tags from group/key naming.
func inferCapabilityTags(name, desc string) []string {
	text := strings.ToLower(strings.TrimSpace(name + " " + desc))
	tags := make([]string, 0, 4)
	add := func(tag string) {
		for _, existing := range tags {
			if existing == tag {
				return
			}
		}
		tags = append(tags, tag)
	}
	if strings.Contains(text, "ultrafast") || strings.Contains(text, "fast") || strings.Contains(text, "极速") {
		add("ultrafast_free")
	}
	if strings.Contains(text, "官key") || strings.Contains(text, "官k") || strings.Contains(text, "official") {
		add("official_key")
	}
	if strings.Contains(text, "0注入") || strings.Contains(text, "零注入") {
		add("zero_inject")
	}
	if strings.Contains(text, "不降智") || strings.Contains(text, "满血") {
		add("no_degrade")
	}
	if strings.Contains(text, "高缓") || strings.Contains(text, "高速") || strings.Contains(text, "pro") {
		add("high_cache")
	}
	if strings.Contains(text, "特价") || strings.Contains(text, "budget") || strings.Contains(text, "公益") || strings.Contains(text, "福利") {
		add("budget")
	}
	if strings.Contains(text, "生图") || strings.Contains(text, "image") || strings.Contains(text, "画图") {
		add("image")
	}
	if strings.Contains(text, "kiro") {
		add("kiro")
	}
	if strings.Contains(text, "cursor") {
		add("cursor")
	}
	if strings.Contains(text, "aws") || strings.Contains(text, "bedrock") {
		add("aws")
	}
	if strings.Contains(text, "max") || strings.Contains(text, "cc max") {
		add("cc_max")
	}
	if strings.Contains(text, "ultra") {
		add("ultra")
	}
	return tags
}

func capabilityTagsCompatible(required, candidate []string) bool {
	if len(required) == 0 {
		return true
	}
	set := make(map[string]bool, len(candidate))
	for _, t := range candidate {
		set[strings.ToLower(strings.TrimSpace(t))] = true
	}
	for _, req := range required {
		r := strings.ToLower(strings.TrimSpace(req))
		if r == "" {
			continue
		}
		if !set[r] {
			return false
		}
	}
	return true
}

func parseJSONStringSlice(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func parseJSONInt64Slice(raw string) []int64 {
	var out []int64
	if strings.TrimSpace(raw) == "" {
		return []int64{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []int64{}
	}
	if out == nil {
		return []int64{}
	}
	return out
}

func providerHostFromURL(rawURL, fallbackType string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return strings.ToLower(strings.TrimSpace(fallbackType))
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	if parsed, err := url.Parse(trimmed); err == nil && parsed.Host != "" {
		return strings.ToLower(parsed.Host)
	}
	return strings.ToLower(trimmed)
}

func checkAutopilotBlastRadius(ctx context.Context, opsDB *gorm.DB, policy OHLaoAutopilotPolicy) (int64, bool) {
	if opsDB == nil {
		return 0, true
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	var cnt int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("(automatic = ? OR status = ?) AND applied_at >= ?", true, autopilotStatusAutoApplied, cutoff).
		Count(&cnt).Error; err != nil {
		return 0, true
	}
	var unresolved int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
		return cnt, true
	}
	return cnt, unresolved > 0 || int(cnt) >= policy.BlastRadiusMaxPer10m
}

func upsertAutopilotAction(ctx context.Context, opsDB *gorm.DB, action *storage.OHLaoAutopilotAction) (created bool, err error) {
	if opsDB == nil || action == nil {
		return false, nil
	}
	now := time.Now()
	if action.CreatedAt.IsZero() {
		action.CreatedAt = now
	}
	action.UpdatedAt = now
	if action.ActionPayloadJSON == "" {
		action.ActionPayloadJSON = "{}"
	}
	if action.BeforeJSON == "" {
		action.BeforeJSON = "{}"
	}
	if action.AfterJSON == "" {
		action.AfterJSON = "{}"
	}
	// Deduplicate active pending actions by DedupKey so periodic runs refresh instead of spamming.
	if action.Status == autopilotStatusPending && strings.TrimSpace(action.DedupKey) != "" {
		var existing storage.OHLaoAutopilotAction
		err := opsDB.WithContext(ctx).
			Where("dedup_key = ? AND status = ?", action.DedupKey, autopilotStatusPending).
			First(&existing).Error
		if err == nil {
			existing.Severity = action.Severity
			existing.Title = action.Title
			existing.Summary = action.Summary
			existing.DeepLink = action.DeepLink
			existing.EstimatedImpact = action.EstimatedImpact
			existing.ActionPayloadJSON = action.ActionPayloadJSON
			existing.UpdatedAt = now
			return false, opsDB.WithContext(ctx).Save(&existing).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	if action.ID > 0 {
		action.Automatic = true
		return false, opsDB.WithContext(ctx).Save(action).Error
	}
	if err := opsDB.WithContext(ctx).Create(action).Error; err != nil {
		return false, err
	}
	return true, nil
}

// syncEffectiveCostsToSub2API writes verified effective upstream cost ratios back to
// Sub2API accounts.rate_multiplier so Sub2API's millisecond profit_control gate uses live costs.
func syncEffectiveCostsToSub2API(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	writer sub2api.Writer,
	items []ohlaoRateMonitorItem,
	policy OHLaoAutopilotPolicy,
) int {
	if d == nil || d.DB == nil || subDB == nil || writer == nil || sub2api.WriteDisabled() {
		return 0
	}
	extWriter, ok := writer.(sub2api.ExtendedWriter)
	if !ok {
		return 0
	}
	_, tripped := checkAutopilotBlastRadius(ctx, d.DB, policy)
	if tripped {
		return 0
	}

	// Pick worst (highest) observed effective cost per account across its observed channel items.
	type costCandidate struct {
		AccountID   int64
		AccountName string
		ChannelID   uint
		ChannelName string
		EffCost     float64
	}
	bestByAccount := map[int64]costCandidate{}
	protectedAccounts := map[int64]bool{}
	for _, item := range items {
		locked, err := autopilotGroupLocked(ctx, d.DB, item.LocalGroupID)
		if err != nil {
			return 0
		}
		if locked || item.RateGuardExempt {
			protectedAccounts[item.AccountID] = true
		}
	}
	for _, item := range items {
		if protectedAccounts[item.AccountID] || item.AccountID <= 0 || !item.Matched || !item.ChannelMonitorEnabled || item.RateGuardExempt {
			continue
		}
		eff := effectiveCostForGuard(item)
		if eff <= 0 {
			continue
		}
		eff = math.Round(eff*10000) / 10000
		if cur, exists := bestByAccount[item.AccountID]; !exists || eff > cur.EffCost {
			bestByAccount[item.AccountID] = costCandidate{
				AccountID:   item.AccountID,
				AccountName: item.AccountName,
				ChannelID:   item.ChannelID,
				ChannelName: item.ChannelName,
				EffCost:     eff,
			}
		}
	}
	if len(bestByAccount) == 0 {
		return 0
	}

	// Load current Sub2API accounts.rate_multiplier for diffing.
	curRates := map[int64]float64{}
	rows, err := subDB.QueryContext(ctx, `select id, coalesce(rate_multiplier, 0) from accounts where deleted_at is null and type = 'apikey'`)
	if err != nil {
		return 0
	}
	for rows.Next() {
		var aid int64
		var rate float64
		if rows.Scan(&aid, &rate) == nil {
			curRates[aid] = rate
		}
	}
	rows.Close()

	synced := 0
	for aid, cand := range bestByAccount {
		cur, exists := curRates[aid]
		if !exists {
			continue
		}
		if math.Abs(cur-cand.EffCost) < 0.001 {
			continue
		}
		_, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy)
		if blastTripped {
			dispatchBlastRadiusBreakerAlert(ctx, d, policy)
			break
		}
		reason := fmt.Sprintf("autopilot sync effective cost %.4f -> %.4f (%s)", cur, cand.EffCost, cand.ChannelName)
		reservationID, err := reserveAutopilotMutation(ctx, d.DB, aid, 0, "sync_account_cost", map[string]any{"rate_multiplier": cur})
		if err != nil {
			break
		}
		if _, err := extWriter.SetAccountRateMultiplier(ctx, aid, cand.EffCost, reason); err != nil {
			continue
		}
		now := time.Now()
		beforeBytes, _ := json.Marshal(map[string]any{"rate_multiplier": cur})
		afterBytes, _ := json.Marshal(map[string]any{"rate_multiplier": cand.EffCost})
		payloadBytes, _ := json.Marshal(map[string]any{"op": "sync_account_cost", "account_id": aid, "target_rate": cand.EffCost})
		_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
			ID:                reservationID,
			DedupKey:          fmt.Sprintf("cost_synced:%d", aid),
			Kind:              autopilotKindCostSynced,
			Severity:          notify.SeverityP2,
			Status:            autopilotStatusAutoApplied,
			Title:             fmt.Sprintf("自动回写成本倍率：%s (%.4f → %.4f)", emptyAsDash(cand.AccountName), cur, cand.EffCost),
			Summary:           fmt.Sprintf("来源渠道 %s 折后有效倍率更新，已同步至 Sub2API 供毫秒利润门实时消费。", emptyAsDash(cand.ChannelName)),
			DeepLink:          fmt.Sprintf("/rates?account_id=%d", aid),
			ChannelID:         cand.ChannelID,
			ChannelName:       cand.ChannelName,
			AccountID:         aid,
			AccountName:       cand.AccountName,
			ActionPayloadJSON: string(payloadBytes),
			BeforeJSON:        string(beforeBytes),
			AfterJSON:         string(afterBytes),
			CanRollback:       true,
			AppliedAt:         &now,
		})
		synced++
	}
	return synced
}

// buildOHLaoGroupEconomicsMatrix computes the real-time Profit & Redundancy Health Matrix across all active Sub2API groups.
func buildOHLaoGroupEconomicsMatrix(
	ctx context.Context,
	opsDB *gorm.DB,
	subDB *sql.DB,
	policy OHLaoAutopilotPolicy,
) ([]OHLaoGroupEconomicsRow, error) {
	if subDB == nil {
		return []OHLaoGroupEconomicsRow{}, errors.New("sub2api database unavailable")
	}

	// Load group supply contracts & upstream key snapshots from OPS DB.
	contractsByGroup := map[int64]storage.OHLaoGroupSupplyContract{}
	keySnapshots := []storage.OHLaoUpstreamKeySnapshot{}
	channelDiscountByHost := map[string]float64{}
	channelMetaByHost := map[string]storage.Channel{}
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	if opsDB != nil {
		var contracts []storage.OHLaoGroupSupplyContract
		if err := opsDB.WithContext(ctx).Find(&contracts).Error; err != nil {
			return nil, err
		}
		for _, ct := range contracts {
			contractsByGroup[ct.GroupID] = ct
		}
		if err := opsDB.WithContext(ctx).Where("upstream_status = 1 AND missing_streak = 0 AND health_flag NOT IN ?", []string{"disabled", "removed"}).Find(&keySnapshots).Error; err != nil {
			return nil, err
		}
		var channels []storage.Channel
		if opsDB.WithContext(ctx).Where("archived_at IS NULL").Find(&channels).Error == nil {
			for _, ch := range channels {
				qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
				factor := effectiveChannelDiscountRate(ch.DiscountRate)
				if localQuotaCNY > 0 {
					factor = qRate / localQuotaCNY
				}
				if h := providerHostFromURL(ch.SiteURL, ""); h != "" {
					channelDiscountByHost[h] = factor
					channelMetaByHost[h] = ch
				}
				if strings.TrimSpace(ch.URLAliasesJSON) != "" {
					var aliases []string
					if json.Unmarshal([]byte(ch.URLAliasesJSON), &aliases) == nil {
						for _, al := range aliases {
							if h := providerHostFromURL(al, ""); h != "" {
								channelDiscountByHost[h] = factor
								channelMetaByHost[h] = ch
							}
						}
					}
				}
			}
		}
	}

	// Query active Sub2API groups.
	type subGroup struct {
		ID          int64
		Name        string
		Platform    string
		SellRate    float64
		Description string
		SortOrder   int
	}
	groups := make([]subGroup, 0)
	gRows, err := subDB.QueryContext(ctx, `
		select id, coalesce(name, ''), coalesce(platform, ''), coalesce(rate_multiplier, 0),
		       coalesce(description, ''), coalesce(sort_order, 0)
		from groups
		where deleted_at is null and status = 'active'
		order by platform asc, sort_order asc, id asc
	`)
	if err != nil {
		return nil, err
	}
	for gRows.Next() {
		var g subGroup
		if gRows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate, &g.Description, &g.SortOrder) == nil {
			groups = append(groups, g)
		}
	}
	gRows.Close()

	// Query active schedulable account-group memberships.
	accountsByGroup := map[int64][]OHLaoGroupEconomicsAccount{}
	mRows, err := subDB.QueryContext(ctx, `
		select ag.group_id, a.id, coalesce(a.name, ''), coalesce(a.type, ''),
		       coalesce(a.priority, 100), coalesce(ag.priority, a.priority, 100),
		       coalesce(a.rate_multiplier, 0),
		       coalesce(a.credentials->>'base_url', ''),
		       case
		         when jsonb_typeof(a.credentials->'model_mapping') = 'object'
		         then (select count(*) from jsonb_object_keys(a.credentials->'model_mapping'))
		         else 0
		       end as mapping_cnt
		from account_groups ag
		join accounts a on a.id = ag.account_id
		where a.deleted_at is null
		  and a.status = 'active'
		  and a.schedulable = true
		  and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= now())
		  and (a.rate_limit_reset_at is null or a.rate_limit_reset_at <= now())
		  and (a.overload_until is null or a.overload_until <= now())
		order by ag.group_id asc, ag.priority asc, a.id asc
	`)
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var gid int64
		var acc OHLaoGroupEconomicsAccount
		var baseURL string
		if mRows.Scan(&gid, &acc.AccountID, &acc.AccountName, &acc.AccountType, &acc.Priority, &acc.GroupPriority, &acc.RateMultiplier, &baseURL, &acc.ModelMappingCount) != nil {
			continue
		}
		acc.ProviderHost = providerHostFromURL(baseURL, acc.AccountType)
		eff := acc.RateMultiplier
		if factor, ok := channelDiscountByHost[acc.ProviderHost]; ok && factor > 0 && acc.AccountType == "apikey" {
			// If account.rate_multiplier is already synced to effective cost, avoid double-discounting
			// by only applying discount when it hasn't been discounted below 1.0, or keeping rate_multiplier directly.
			if ch, chOk := channelMetaByHost[acc.ProviderHost]; chOk {
				acc.ChannelID = ch.ID
				acc.ChannelName = ch.Name
				acc.ProviderHost = providerHostFromURL(ch.SiteURL, acc.AccountType)
			}
		}
		acc.EffectiveCost = math.Round(eff*10000) / 10000
		accountsByGroup[gid] = append(accountsByGroup[gid], acc)
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return nil, err
	}
	mRows.Close()

	candidateAccounts, err := loadChannelKeyAccountRows(ctx, subDB)
	if err != nil {
		return nil, err
	}
	eligibleStandby := map[int64]ohlaoAccountKeyBaseline{}
	eligibleRows, err := subDB.QueryContext(ctx, `select id from accounts
		where deleted_at is null and status='active' and schedulable=true and type='apikey'
		and (temp_unschedulable_until is null or temp_unschedulable_until<=now())
		and (rate_limit_reset_at is null or rate_limit_reset_at<=now())
		and (overload_until is null or overload_until<=now())`)
	if err != nil {
		return nil, err
	}
	eligibleIDs := map[int64]bool{}
	for eligibleRows.Next() {
		var id int64
		if err := eligibleRows.Scan(&id); err != nil {
			eligibleRows.Close()
			return nil, err
		}
		eligibleIDs[id] = true
	}
	if err := eligibleRows.Err(); err != nil {
		eligibleRows.Close()
		return nil, err
	}
	eligibleRows.Close()
	for _, a := range candidateAccounts {
		if eligibleIDs[a.Baseline.ID] {
			eligibleStandby[a.Baseline.ID] = a.Baseline
		}
	}

	rows := make([]OHLaoGroupEconomicsRow, 0, len(groups))
	for _, g := range groups {
		// Skip free / promo welfare groups with near-zero rate unless explicitly contracted.
		ct, hasContract := contractsByGroup[g.ID]
		if g.SellRate <= 0.015 && !hasContract {
			continue
		}
		minProviders := policy.MinUniqueProviders
		if hasContract && ct.MinUniqueProviders > 0 {
			minProviders = ct.MinUniqueProviders
		}
		minMarginPct := policy.MinNetMarginPct
		if hasContract && ct.MinNetMarginPct != nil {
			minMarginPct = *ct.MinNetMarginPct
		}
		groupTags := inferCapabilityTags(g.Name, g.Description)
		if hasContract {
			if customTags := parseJSONStringSlice(ct.CapabilityTagsJSON); len(customTags) > 0 {
				groupTags = customTags
			}
		}

		netSell := roundAutoPricingFloat(g.SellRate * (1 - policy.SellerDiscountFactorPct/100.0))
		accs := accountsByGroup[g.ID]
		providers := map[string]bool{}
		minCost := 0.0
		maxCost := 0.0
		emptyModelCount := 0
		for i := range accs {
			if accs[i].ProviderHost != "" {
				providers[accs[i].ProviderHost] = true
			}
			c := accs[i].EffectiveCost
			if netSell > 0 {
				accs[i].NetMarginPct = math.Round(((netSell-c)/netSell)*1000) / 10
			}
			if i == 0 || c < minCost {
				minCost = c
			}
			if i == 0 || c > maxCost {
				maxCost = c
			}
			if accs[i].AccountType == "apikey" && accs[i].ModelMappingCount == 0 && !isExcludedFreeAccountName(accs[i].AccountName) {
				emptyModelCount++
			}
		}
		worstSpread := roundAutoPricingFloat(g.SellRate - maxCost)
		worstNetMarginPct := 0.0
		if netSell > 0 && len(accs) > 0 {
			worstNetMarginPct = math.Round(((netSell-maxCost)/netSell)*1000) / 10
		}

		// Detect priority inversion: a cheaper account has a strictly larger (worse) priority than a costlier one.
		priorityInverted := false
		for i := 0; i < len(accs); i++ {
			for j := i + 1; j < len(accs); j++ {
				a, b := accs[i], accs[j]
				if a.EffectiveCost+0.005 < b.EffectiveCost && a.GroupPriority >= b.GroupPriority {
					priorityInverted = true
				}
				if b.EffectiveCost+0.005 < a.EffectiveCost && b.GroupPriority >= a.GroupPriority {
					priorityInverted = true
				}
			}
		}

		// Detect "cost drag" outlier account: removing the single most expensive account still keeps >= minProviders
		// and lifts worstNetMarginPct by >= 8 percentage points (e.g., removing a 0.08 account from a 0.085 group).
		var costDragID int64
		var costDragName string
		var costDragImproved float64
		if len(accs) >= 3 && worstNetMarginPct < math.Max(15, minMarginPct+5) {
			mostExpIdx := 0
			for i := 1; i < len(accs); i++ {
				if accs[i].EffectiveCost > accs[mostExpIdx].EffectiveCost {
					mostExpIdx = i
				}
			}
			remProviders := map[string]bool{}
			remMaxCost := 0.0
			for i, a := range accs {
				if i == mostExpIdx {
					continue
				}
				if a.ProviderHost != "" {
					remProviders[a.ProviderHost] = true
				}
				if remMaxCost == 0 || a.EffectiveCost > remMaxCost {
					remMaxCost = a.EffectiveCost
				}
			}
			if len(remProviders) >= minProviders && len(accs)-1 >= ct.MinAvailable && netSell > 0 {
				newMarginPct := math.Round(((netSell-remMaxCost)/netSell)*1000) / 10
				if newMarginPct-worstNetMarginPct >= 8.0 {
					costDragID = accs[mostExpIdx].AccountID
					costDragName = accs[mostExpIdx].AccountName
					costDragImproved = newMarginPct
				}
			}
		}

		// Find cross-provider standby/eligible candidates from upstream key snapshots.
		standbyCandidates := make([]OHLaoStandbyCandidate, 0)
		for _, snap := range keySnapshots {
			if snap.EffectiveRatio <= 0 || !strings.EqualFold(snap.InferredPlatform, g.Platform) ||
				snap.HealthFlag == "disabled" || snap.HealthFlag == "removed" ||
				(!snap.UnlimitedQuota && snap.RemainQuota <= 0) || snap.LastSeenAt.Before(time.Now().Add(-15*time.Minute)) {
				continue
			}
			if netSell <= 0 {
				continue
			}
			projMargin := math.Round(((netSell-snap.EffectiveRatio)/netSell)*1000) / 10
			if projMargin < minMarginPct {
				continue
			}
			// Skip keys already linked to this group.
			linkedGroups := parseJSONInt64Slice(snap.LinkedGroupIDsJSON)
			alreadyIn := false
			for _, lg := range linkedGroups {
				if lg == g.ID {
					alreadyIn = true
					break
				}
			}
			if alreadyIn {
				continue
			}
			snapTags := parseJSONStringSlice(snap.CapabilityTagsJSON)
			if len(snapTags) == 0 {
				snapTags = inferCapabilityTags(snap.UpstreamGroup, snap.UpstreamDescription)
			}
			// Check explicit standby group assignment or capability compatibility.
			explicitForGroup := false
			for _, sg := range parseJSONInt64Slice(snap.StandbyGroupIDsJSON) {
				if sg == g.ID {
					explicitForGroup = true
					break
				}
			}
			if !explicitForGroup && !capabilityTagsCompatible(groupTags, snapTags) {
				continue
			}
			var linkedAccID int64
			var identities map[int64]string
			_ = json.Unmarshal([]byte(snap.LinkedCredentialsJSON), &identities)
			for _, aid := range parseJSONInt64Slice(snap.LinkedAccountIDsJSON) {
				a, eligible := eligibleStandby[aid]
				if !eligible || identities[aid] == "" || identities[aid] != autopilotAccountIdentity(a) || !strings.EqualFold(a.Platform, g.Platform) {
					continue
				}
				provider := providerHostFromURL(a.BaseURL, "apikey")
				if ch, ok := channelMetaByHost[provider]; ok {
					provider = providerHostFromURL(ch.SiteURL, "apikey")
				}
				if providers[provider] {
					continue
				}
				alreadyMember := false
				for _, gr := range a.GroupRates {
					if gr.ID == g.ID {
						alreadyMember = true
					}
				}
				if alreadyMember {
					continue
				}
				if required := parseJSONStringSlice(ct.RequiredModelsJSON); len(required) > 0 {
					var raw []byte
					if err := subDB.QueryRowContext(ctx, `select credentials->'model_mapping' from accounts where id=$1`, aid).Scan(&raw); err != nil {
						continue
					}
					var mapping map[string]string
					if json.Unmarshal(raw, &mapping) != nil {
						continue
					}
					complete := true
					for _, model := range required {
						if strings.TrimSpace(mapping[model]) == "" {
							complete = false
						}
					}
					if !complete {
						continue
					}
				}

				linkedAccID = aid
				break
			}
			if linkedAccID == 0 {
				continue
			}
			standbyCandidates = append(standbyCandidates, OHLaoStandbyCandidate{
				ChannelID:       snap.ChannelID,
				ChannelName:     snap.ChannelName,
				UpstreamKeyID:   snap.UpstreamKeyID,
				KeyName:         snap.KeyName,
				UpstreamGroup:   snap.UpstreamGroup,
				EffectiveRatio:  snap.EffectiveRatio,
				ProjectedMargin: projMargin,
				StandbyApproved: (snap.StandbyApproved || explicitForGroup) && snap.ChannelBalance != nil && *snap.ChannelBalance > 0 && (!hasContract || ct.StandbyAutoPromote),
				LinkedAccountID: linkedAccID,
				CapabilityTags:  snapTags,
			})
		}
		sort.Slice(standbyCandidates, func(i, j int) bool {
			if standbyCandidates[i].StandbyApproved != standbyCandidates[j].StandbyApproved {
				return standbyCandidates[i].StandbyApproved
			}
			return standbyCandidates[i].EffectiveRatio < standbyCandidates[j].EffectiveRatio
		})
		if len(standbyCandidates) > 5 {
			standbyCandidates = standbyCandidates[:5]
		}

		issues := make([]string, 0)
		healthLevel := "healthy"
		if hasContract && len(accs) < ct.MinAvailable {
			issues = append(issues, fmt.Sprintf("可用账号不足（%d/%d 个）", len(accs), ct.MinAvailable))
			healthLevel = "warning"
		}
		singleProvider := len(providers) < minProviders
		if len(accs) == 0 {
			issues = append(issues, "无可用活跃账号")
			healthLevel = "critical"
		} else {
			if worstNetMarginPct < minMarginPct {
				issues = append(issues, fmt.Sprintf("最坏净毛利 %.1f%% 低于红线 %.1f%%", worstNetMarginPct, minMarginPct))
				healthLevel = "critical"
			}
			if singleProvider {
				issues = append(issues, fmt.Sprintf("独立上游不足（%d/%d 家）", len(providers), minProviders))
				if healthLevel != "critical" {
					healthLevel = "warning"
				}
			}
			if priorityInverted {
				issues = append(issues, "组内优先级倒挂（便宜号排在贵号后面）")
				if healthLevel == "healthy" {
					healthLevel = "warning"
				}
			}
			if costDragID > 0 {
				issues = append(issues, fmt.Sprintf("贵杂号 %s 拉低最坏毛利（移出后升至 %.1f%%）", costDragName, costDragImproved))
				if healthLevel == "healthy" {
					healthLevel = "warning"
				}
			}
			if emptyModelCount > 0 {
				issues = append(issues, fmt.Sprintf("%d 个账号空白 model_mapping（404→503 风险）", emptyModelCount))
				if healthLevel == "healthy" {
					healthLevel = "warning"
				}
			}
		}

		var lockedUntil *time.Time
		if hasContract && ct.OperatorLockedUntil != nil && ct.OperatorLockedUntil.After(time.Now()) {
			t := *ct.OperatorLockedUntil
			lockedUntil = &t
		}

		rows = append(rows, OHLaoGroupEconomicsRow{
			GroupID:                g.ID,
			GroupName:              g.Name,
			Platform:               g.Platform,
			SellRate:               roundAutoPricingFloat(g.SellRate),
			NetSellRate:            netSell,
			MinCost:                roundAutoPricingFloat(minCost),
			MaxCost:                roundAutoPricingFloat(maxCost),
			WorstSpread:            worstSpread,
			WorstNetMarginPct:      worstNetMarginPct,
			ActiveAccounts:         len(accs),
			UniqueProviders:        len(providers),
			MinUniqueProviders:     minProviders,
			SingleProviderRisk:     singleProvider,
			PriorityInverted:       priorityInverted,
			CostDragAccountID:      costDragID,
			CostDragAccountName:    costDragName,
			CostDragImprovedMargin: costDragImproved,
			EmptyModelMappingCount: emptyModelCount,
			HealthLevel:            healthLevel,
			Issues:                 issues,
			CapabilityTags:         groupTags,
			OperatorLockedUntil:    lockedUntil,
			Accounts:               accs,
			StandbyCandidates:      standbyCandidates,
		})
	}

	levelRank := func(lvl string) int {
		switch lvl {
		case "critical":
			return 0
		case "warning":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := levelRank(rows[i].HealthLevel), levelRank(rows[j].HealthLevel)
		if ri != rj {
			return ri < rj
		}
		return rows[i].GroupID < rows[j].GroupID
	})
	return rows, nil
}

func isExcludedFreeAccountName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	return strings.HasPrefix(upper, "PACKET-FREE-") || strings.HasPrefix(upper, "FREE")
}

// RunOHLaoAutopilotCycle runs one ordered single-loop reconciliation:
// real-cost暗涨检测 -> group matrix diagnostics -> T0 stop-loss/priority rebalance -> T1 standby promotion.
func RunOHLaoAutopilotCycle(ctx context.Context, d *Deps, trigger string) (ohlaoAutopilotRunResult, error) {
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()
	now := time.Now()
	res := ohlaoAutopilotRunResult{
		Notes: []string{},
		RanAt: now,
	}
	if d == nil || d.DB == nil {
		return res, errors.New("autopilot dependencies unavailable")
	}
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	res.Mode = policy.Mode
	if !policy.Enabled {
		res.Notes = append(res.Notes, "智能调控自动执行已关闭，仅扫描并生成待办建议")
	}

	subDB, err := openSub2DB(ctx)
	if err != nil {
		return res, err
	}
	writer := newSub2APIWriter()
	canWrite := !sub2api.WriteDisabled() && autopilotNetPolicyActive(policy)

	// 1. Official provider status guard check (prevents false-positive auto-pauses during official outages).
	if policy.OfficialOutageGuardEnabled {
		offMap := defaultOHLaoOfficialCache.Get(ctx, false)
		for prov, snap := range offMap {
			if isOfficialStatusDegraded(snap.Status) {
				res.GuardActiveVendors = append(res.GuardActiveVendors, prov)
			}
		}
		sort.Strings(res.GuardActiveVendors)
		if len(res.GuardActiveVendors) > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("官方状态异常保护生效中：%s（已暂停非确凿波动类误杀）", strings.Join(res.GuardActiveVendors, ", ")))
		}
	}

	// 2. Real-cost surge circuit breaker (catches hidden 2x/6x upstream markups).
	if policy.RealCostBreakerEnabled {
		tripped, pendingCnt := runRealCostSurgeBreaker(ctx, d, subDB, writer, policy, canWrite)
		res.RealCostTripped = tripped
		res.AutoAppliedCount += tripped
		res.PendingCreated += pendingCnt
	}

	// 3. Build live Profit & Redundancy Matrix.
	matrix, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy)
	if err != nil {
		return res, err
	}

	for _, row := range matrix {
		locked := row.OperatorLockedUntil != nil && row.OperatorLockedUntil.After(now)

		// 2a. Priority inversion detection & T0 auto-rebalance.
		if row.PriorityInverted && len(row.Accounts) >= 2 {
			// Sort accounts by effective cost ascending -> assign clean priorities 10, 20, 30...
			ordered := append([]OHLaoGroupEconomicsAccount(nil), row.Accounts...)
			sort.Slice(ordered, func(i, j int) bool {
				if math.Abs(ordered[i].EffectiveCost-ordered[j].EffectiveCost) > 0.0005 {
					return ordered[i].EffectiveCost < ordered[j].EffectiveCost
				}
				return ordered[i].AccountID < ordered[j].AccountID
			})
			for idx, cheapest := range ordered {
				targetPrio := int64((idx + 1) * 10)
				if cheapest.GroupPriority != targetPrio {
					payloadBytes, _ := json.Marshal(map[string]any{
						"op":              "set_priority",
						"scope":           "group",
						"account_id":      cheapest.AccountID,
						"group_id":        row.GroupID,
						"target_priority": targetPrio,
					})
					beforeBytes, _ := json.Marshal(map[string]any{"priority": cheapest.GroupPriority, "scope": "group"})
					afterBytes, _ := json.Marshal(map[string]any{"priority": targetPrio})
					if canWrite && policy.AutoRebalancePriority && !locked {
						if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
							res.BlastRadiusTripped = true
							dispatchBlastRadiusBreakerAlert(ctx, d, policy)
							break
						}
						reservationID, err := reserveAutopilotMutation(ctx, d.DB, cheapest.AccountID, row.GroupID, "set_priority", map[string]any{"priority": cheapest.GroupPriority, "scope": "group"})
						if err != nil {
							res.BlastRadiusTripped = true
							break
						}
						if pErr := setAutopilotGroupPriority(ctx, writer, cheapest.AccountID, row.GroupID, targetPrio, "autopilot group priority rebalance"); pErr == nil {
							t := time.Now()
							_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
								ID:                reservationID,
								DedupKey:          fmt.Sprintf("priority_inverted:%d:%d", row.GroupID, cheapest.AccountID),
								Kind:              autopilotKindPriorityInverted,
								Severity:          notify.SeverityP2,
								Status:            autopilotStatusAutoApplied,
								Title:             fmt.Sprintf("已自动提权高毛利主力：%s (%s)", cheapest.AccountName, row.GroupName),
								Summary:           fmt.Sprintf("组内账号（%.4fx，净毛利 %.1f%%）优先级由 %d 提升至 %d，日常流量优先走高毛利通道。", cheapest.EffectiveCost, cheapest.NetMarginPct, cheapest.GroupPriority, targetPrio),
								DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
								AccountID:         cheapest.AccountID,
								AccountName:       cheapest.AccountName,
								GroupID:           row.GroupID,
								GroupName:         row.GroupName,
								ActionPayloadJSON: string(payloadBytes),
								BeforeJSON:        string(beforeBytes),
								AfterJSON:         string(afterBytes),
								CanRollback:       true,
								AppliedAt:         &t,
							})
							res.AutoAppliedCount++
						}
					} else {
						if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
							DedupKey:          fmt.Sprintf("priority_inverted:%d:%d", row.GroupID, cheapest.AccountID),
							Kind:              autopilotKindPriorityInverted,
							Severity:          notify.SeverityP1,
							Status:            autopilotStatusPending,
							Title:             fmt.Sprintf("优先级倒挂：%s 应提升 %s 为最高优先", row.GroupName, cheapest.AccountName),
							Summary:           fmt.Sprintf("账号 %s（成本 %.4fx）组内 priority=%d，建议按成本顺序调整组内优先级。", cheapest.AccountName, cheapest.EffectiveCost, cheapest.GroupPriority),
							DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
							AccountID:         cheapest.AccountID,
							AccountName:       cheapest.AccountName,
							GroupID:           row.GroupID,
							GroupName:         row.GroupName,
							ActionPayloadJSON: string(payloadBytes),
							BeforeJSON:        string(beforeBytes),
							AfterJSON:         string(afterBytes),
						}); created {
							res.PendingCreated++
						}
					}
				}
			}
		}

		// 2b. Cost-drag outlier account suggestion (e.g. removing 0.08 outlier from 0.085 group).
		if row.CostDragAccountID > 0 {
			payloadBytes, _ := json.Marshal(map[string]any{
				"op":         "remove_from_group",
				"account_id": row.CostDragAccountID,
				"group_id":   row.GroupID,
			})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          fmt.Sprintf("cost_drag:%d:%d", row.GroupID, row.CostDragAccountID),
				Kind:              autopilotKindCostDragAccount,
				Severity:          notify.SeverityP1,
				Status:            autopilotStatusPending,
				Title:             fmt.Sprintf("贵杂号拖死差价：建议将 %s 移出 %s", row.CostDragAccountName, row.GroupName),
				Summary:           fmt.Sprintf("当前组最坏净毛利仅 %.1f%%；移出 %s 后仍保留 >=%d 家独立上游，且最坏净毛利跃升至 %.1f%%。", row.WorstNetMarginPct, row.CostDragAccountName, row.MinUniqueProviders, row.CostDragImprovedMargin),
				DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
				AccountID:         row.CostDragAccountID,
				AccountName:       row.CostDragAccountName,
				GroupID:           row.GroupID,
				GroupName:         row.GroupName,
				ActionPayloadJSON: string(payloadBytes),
			}); created {
				res.PendingCreated++
			}
		}

		// 2c. Single-provider redundancy risk & T1 warm-standby auto-promotion.
		if row.SingleProviderRisk {
			var bestStandby *OHLaoStandbyCandidate
			for i := range row.StandbyCandidates {
				if row.StandbyCandidates[i].StandbyApproved && row.StandbyCandidates[i].LinkedAccountID > 0 {
					bestStandby = &row.StandbyCandidates[i]
					break
				}
			}
			promoted := false
			if canWrite && policy.Mode == autopilotModeFull && policy.AutoStandbyPromoteEnabled && !locked && bestStandby != nil {
				if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
					res.BlastRadiusTripped = true
					dispatchBlastRadiusBreakerAlert(ctx, d, policy)
					break
				}
				reservationID, err := reserveAutopilotMutation(ctx, d.DB, bestStandby.LinkedAccountID, row.GroupID, "promote_standby", map[string]any{"assigned": false})
				if err != nil {
					res.BlastRadiusTripped = true
					break
				}
				ok, err := writer.RestoreAccountToGroup(ctx, bestStandby.LinkedAccountID, row.GroupID, 40, "autopilot warm standby promotion", map[string]any{
					"source":        "ohlao-ops-autopilot",
					"group_id":      row.GroupID,
					"group_ids":     []int64{row.GroupID},
					"assignment_on": true,
					"reason":        "single provider redundancy protection",
				})
				if err == nil && ok {
					promoted = true
					res.StandbyPromoted++
					res.AutoAppliedCount++
					t := time.Now()
					payloadBytes, _ := json.Marshal(map[string]any{"op": "promote_standby", "account_id": bestStandby.LinkedAccountID, "group_id": row.GroupID})
					beforeBytes, _ := json.Marshal(map[string]any{"assigned": false})
					afterBytes, _ := json.Marshal(map[string]any{"assigned": true, "priority": 40})
					_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						ID:                reservationID,
						DedupKey:          fmt.Sprintf("standby_promoted:%d:%d", row.GroupID, bestStandby.LinkedAccountID),
						Kind:              autopilotKindStandbyPromoted,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusAutoApplied,
						Title:             fmt.Sprintf("已自动从预备池补位：%s 补入 %s", bestStandby.KeyName, row.GroupName),
						Summary:           fmt.Sprintf("原分组仅剩 %d 家上游，已自动将预核准备胎 %s（%s，折后 %.4fx，预计净毛利 %.1f%%）作为热备补入。", row.UniqueProviders, bestStandby.KeyName, bestStandby.ChannelName, bestStandby.EffectiveRatio, bestStandby.ProjectedMargin),
						DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						ChannelID:         bestStandby.ChannelID,
						ChannelName:       bestStandby.ChannelName,
						AccountID:         bestStandby.LinkedAccountID,
						AccountName:       bestStandby.KeyName,
						GroupID:           row.GroupID,
						GroupName:         row.GroupName,
						ActionPayloadJSON: string(payloadBytes),
						BeforeJSON:        string(beforeBytes),
						AfterJSON:         string(afterBytes),
						CanRollback:       true,
						AppliedAt:         &t,
					})
					if d.Dispatcher != nil {
						_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
							Event:       storage.EventAutopilotStandbyPromoted,
							Severity:    notify.SeverityP1,
							ChannelID:   bestStandby.ChannelID,
							CooldownKey: uint(row.GroupID),
							ModelName:   row.GroupName,
							Headline:    fmt.Sprintf("%s 触发单点保护，已自动补位预备池号源", row.GroupName),
							AccountLine: fmt.Sprintf("补入 %s（%s，折后 %.4fx，净毛利 %.1f%%）", bestStandby.KeyName, bestStandby.ChannelName, bestStandby.EffectiveRatio, bestStandby.ProjectedMargin),
							ActionTaken: "已自动绑定为 Priority 40 跨厂商热备并刷新调度快照",
							Redundancy:  fmt.Sprintf("独立上游由 %d 家恢复至 %d 家", row.UniqueProviders, row.UniqueProviders+1),
							NextStep:    "无需立即介入；如需撤回可点直达链接一键回滚",
							DeepLink:    fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						}))
					}
				}
			}
			if !promoted {
				nextHint := "暂无已入库合规备胎，请在上游渠道新增第 2 家厂商 Key"
				payload := map[string]any{"op": "single_provider_alert", "group_id": row.GroupID}
				if len(row.StandbyCandidates) > 0 {
					c := row.StandbyCandidates[0]
					nextHint = fmt.Sprintf("推荐备胎：%s · %s（折后 %.4fx，预计净毛利 %.1f%%）", c.ChannelName, c.UpstreamGroup, c.EffectiveRatio, c.ProjectedMargin)
					if c.LinkedAccountID > 0 {
						payload = map[string]any{"op": "promote_standby", "account_id": c.LinkedAccountID, "group_id": row.GroupID}
					}
				}
				payloadBytes, _ := json.Marshal(payload)
				if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
					DedupKey:          fmt.Sprintf("single_provider:%d", row.GroupID),
					Kind:              autopilotKindSingleProviderRisk,
					Severity:          notify.SeverityP1,
					Status:            autopilotStatusPending,
					Title:             fmt.Sprintf("单点上游风险：%s 仅剩 %d/%d 家厂商", row.GroupName, row.UniqueProviders, row.MinUniqueProviders),
					Summary:           nextHint,
					DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
					GroupID:           row.GroupID,
					GroupName:         row.GroupName,
					ActionPayloadJSON: string(payloadBytes),
				}); created {
					res.PendingCreated++
					if d.Dispatcher != nil {
						sev := notify.SeverityP1
						if row.ActiveAccounts == 0 {
							sev = notify.SeverityP0
						}
						_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
							Event:       storage.EventGroupRedundancyDegraded,
							Severity:    sev,
							CooldownKey: uint(row.GroupID),
							ModelName:   row.GroupName,
							Headline:    fmt.Sprintf("%s 容灾降级（仅 %d 家独立上游）", row.GroupName, row.UniqueProviders),
							AccountLine: fmt.Sprintf("当前售价 %.4fx，最坏成本 %.4fx，活跃账号 %d 个", row.SellRate, row.MaxCost, row.ActiveAccounts),
							ActionTaken: "已生成待办建议（未找到已核准自动补位号源）",
							Redundancy:  fmt.Sprintf("仅 %d/%d 家独立上游，存在单点断流风险", row.UniqueProviders, row.MinUniqueProviders),
							NextStep:    nextHint,
							DeepLink:    fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						}))
					}
				}
			}
		}

		// 2d. Empty model_mapping drift notice.
		if row.EmptyModelMappingCount > 0 {
			payloadBytes, _ := json.Marshal(map[string]any{"op": "sync_group_models", "group_id": row.GroupID})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          fmt.Sprintf("model_drift:%d", row.GroupID),
				Kind:              autopilotKindModelDrift,
				Severity:          notify.SeverityP1,
				Status:            autopilotStatusPending,
				Title:             fmt.Sprintf("空白模型映射风险：%s 有 %d 个账号待同步", row.GroupName, row.EmptyModelMappingCount),
				Summary:           "空白 model_mapping 会导致不兼容模型穿透上游报 404 并引发冷却风暴，建议一键同步 /v1/models。",
				DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
				GroupID:           row.GroupID,
				GroupName:         row.GroupName,
				ActionPayloadJSON: string(payloadBytes),
			}); created {
				res.PendingCreated++
			}
		}
	}

	if trigger != "" {
		res.Notes = append(res.Notes, fmt.Sprintf("触发来源：%s，扫描 %d 个活跃分组", trigger, len(matrix)))
	}
	return res, nil
}

// runRealCostSurgeBreaker inspects real sampled upstream billing ratios vs nominal/selling ratios
// to catch hidden 2x/6x markups before losses compound overnight.
func runRealCostSurgeBreaker(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	writer sub2api.Writer,
	policy OHLaoAutopilotPolicy,
	canWrite bool,
) (trippedCount int, pendingCount int) {
	if d == nil || d.DB == nil || d.Channels == nil || subDB == nil {
		return 0, 0
	}
	defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
	rates := ohlaoRealPricingExchangeRates{
		DefaultQuotaCNYRate: defaultQuotaCNY,
		LocalQuotaCNYRate:   localQuotaCNY,
		OfficialUSDCNYRate:  officialUSDCNY,
	}
	snap, err := buildOHLaoRealModelPricingSnapshot(ctx, d, nil, rates, false)
	if err != nil || !snap.Sub2APIConnected {
		return 0, 0
	}

	// Re-resolve current credentials and actual memberships. Cached snapshot ID
	// unions cannot establish an account-group relation or survive a key rotation.
	accounts, err := loadOHLaoAccountKeyBaselines(ctx, subDB)
	if err != nil {
		return 0, 0
	}
	exempt, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	if err != nil {
		return 0, 0
	}
	markOHLaoRateGuardExemptions(accounts, exempt)
	channels, err := d.Channels.ListMonitorEnabled()
	if err != nil {
		return 0, 0
	}
	items, _ := buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
	keySnapMap := map[string][]storage.OHLaoUpstreamKeySnapshot{}
	for _, item := range items {
		if !item.Matched || !item.ChannelMonitorEnabled || item.RateGuardExempt || !item.Schedulable || item.AccountStatus != "active" {
			continue
		}
		k := fmt.Sprintf("%d:%s", item.ChannelID, strings.ToLower(strings.TrimSpace(item.UpstreamGroup)))
		accJSON, _ := json.Marshal([]int64{item.AccountID})
		groupJSON, _ := json.Marshal([]int64{item.LocalGroupID})
		keySnapMap[k] = append(keySnapMap[k], storage.OHLaoUpstreamKeySnapshot{
			UpstreamKeyID: item.UpstreamKeyID, KeyName: item.AccountName,
			LinkedAccountIDsJSON: string(accJSON), LinkedGroupIDsJSON: string(groupJSON),
		})
	}

	// Load Sub2API group sell rates.
	groupMeta := map[int64]struct {
		Name     string
		SellRate float64
	}{}
	if gRows, err := subDB.QueryContext(ctx, `select id, coalesce(name, ''), coalesce(rate_multiplier, 0) from groups where deleted_at is null and status = 'active'`); err == nil {
		for gRows.Next() {
			var gid int64
			var name string
			var rate float64
			if gRows.Scan(&gid, &name, &rate) == nil {
				groupMeta[gid] = struct {
					Name     string
					SellRate float64
				}{Name: name, SellRate: rate}
			}
		}
		gRows.Close()
	}

	for _, ch := range snap.Channels {
		for _, grp := range ch.Groups {
			if grp.BillingKind == "per_unit" || grp.TokenRequests < policy.RealCostMinSamples {
				continue
			}
			if grp.RealUpstreamRatio == nil || *grp.RealUpstreamRatio <= 0 {
				continue
			}
			if grp.TokenOfficialCostUSD < policy.RealCostMinSpendUSD {
				continue
			}
			driftPct := 0.0
			if grp.RatioDriftPct != nil {
				driftPct = *grp.RatioDriftPct
			}
			if driftPct < policy.RealCostMaxDriftPct {
				continue
			}
			// Effective real ratio in our local quota unit.
			effFactor := 1.0
			if localQuotaCNY > 0 && ch.EffectiveQuotaCNYRate > 0 {
				effFactor = ch.EffectiveQuotaCNYRate / localQuotaCNY
			}
			realEffCost := roundAutoPricingFloat(*grp.RealUpstreamRatio * effFactor)
			if grp.EffectiveRealRatio != nil {
				realEffCost = *grp.EffectiveRealRatio
			}
			// Premium billing and a multi-key aggregate are evidence for review,
			// not proof that each associated key is secretly charging more.
			autoConfirmed := realCostSurgeAutoConfirmed(grp, policy, time.Now())
			key := fmt.Sprintf("%d:%s", ch.ChannelID, strings.ToLower(strings.TrimSpace(grp.GroupName)))
			matchedSnaps := keySnapMap[key]
			for _, ks := range matchedSnaps {
				if len(grp.SampledKeyIDs) == 0 || !containsAutopilotID(grp.SampledKeyIDs, ks.UpstreamKeyID) {
					continue
				}
				accIDs := parseJSONInt64Slice(ks.LinkedAccountIDsJSON)
				grpIDs := parseJSONInt64Slice(ks.LinkedGroupIDsJSON)
				for _, accID := range accIDs {
					for _, gid := range grpIDs {
						locked, lockErr := autopilotGroupLocked(ctx, d.DB, gid)
						if lockErr != nil {
							return trippedCount, pendingCount
						}
						gm, ok := groupMeta[gid]
						if !ok || gm.SellRate <= 0 {
							continue
						}
						netSell := gm.SellRate * (1 - policy.SellerDiscountFactorPct/100.0)
						// Only trip when real measured cost actually breaches net sell rate (negative real margin).
						if realEffCost <= netSell {
							continue
						}
						dedup := fmt.Sprintf("real_cost_surge:%d:%d:%d", ch.ChannelID, accID, gid)
						payloadBytes, _ := json.Marshal(map[string]any{
							"op":         "remove_from_group",
							"account_id": accID,
							"group_id":   gid,
							"real_cost":  realEffCost,
							"scope":      "group",
						})
						if canWrite && autoConfirmed && !locked {
							if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
								dispatchBlastRadiusBreakerAlert(ctx, d, policy)
								return trippedCount, pendingCount
							}
							reason := fmt.Sprintf("autopilot real-cost surge breaker: measured %.4fx > net sell %.4fx (drift +%.1f%%)", realEffCost, netSell, driftPct)
							var originalPriority int
							if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, accID, gid).Scan(&originalPriority); err != nil {
								continue
							}
							reservationID, err := reserveAutopilotMutation(ctx, d.DB, accID, gid, "remove_from_group", map[string]any{"assigned": true, "priority": originalPriority})
							if err != nil {
								return trippedCount, pendingCount
							}
							removed, prevPrio, rErr := writer.RemoveAccountFromGroup(ctx, accID, gid, reason, map[string]any{
								"source":        "ohlao-ops-autopilot",
								"group_id":      gid,
								"group_ids":     []int64{gid},
								"assignment_on": false,
								"reason":        reason,
							})
							if rErr == nil && removed {
								now := time.Now()
								beforeBytes, _ := json.Marshal(map[string]any{"assigned": true, "priority": prevPrio})
								afterBytes, _ := json.Marshal(map[string]any{"assigned": false, "measured_cost": realEffCost})
								_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
									ID:                reservationID,
									DedupKey:          dedup,
									Kind:              autopilotKindRealCostSurge,
									Severity:          notify.SeverityP0,
									Status:            autopilotStatusAutoApplied,
									Title:             fmt.Sprintf("实测暗涨熔断：%s 已自动移出 %s", ks.KeyName, gm.Name),
									Summary:           fmt.Sprintf("上游 %s·%s 标称 %.4fx，但近 %d 笔实测折后高达 %.4fx（偏移 +%.1f%%），已击穿组净售价 %.4fx，已自动摘除止损。", ch.ChannelName, grp.GroupName, grp.UpstreamRatio, grp.Requests, realEffCost, driftPct, netSell),
									DeepLink:          fmt.Sprintf("/channels/pricing?channel_id=%d", ch.ChannelID),
									ChannelID:         ch.ChannelID,
									ChannelName:       ch.ChannelName,
									AccountID:         accID,
									AccountName:       ks.KeyName,
									GroupID:           gid,
									GroupName:         gm.Name,
									UpstreamKeyID:     ks.UpstreamKeyID,
									EstimatedImpact:   roundAutoPricingFloat(grp.CapturedUpstreamQuota),
									ActionPayloadJSON: string(payloadBytes),
									BeforeJSON:        string(beforeBytes),
									AfterJSON:         string(afterBytes),
									CanRollback:       true,
									AppliedAt:         &now,
								})
								trippedCount++
								if d.Dispatcher != nil {
									_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
										Event:       storage.EventRealCostSurgePaused,
										Severity:    notify.SeverityP0,
										ChannelID:   ch.ChannelID,
										CooldownKey: uint(accID*1000 + gid),
										ModelName:   gm.Name,
										Headline:    fmt.Sprintf("%s 暗涨熔断：%s 实测倒挂，已自动止损", gm.Name, ks.KeyName),
										AccountLine: fmt.Sprintf("上游 %s·%s 标称 %.4fx，近 %d 笔实测折后 %.4fx（+%.1f%%）> 净售价 %.4fx", ch.ChannelName, grp.GroupName, grp.UpstreamRatio, grp.Requests, realEffCost, driftPct, netSell),
										ActionTaken: "已自动从该分组摘除，保留其他分组与账号成本配置",
										Redundancy:  "请核查该组剩余独立上游数量是否充足",
										NextStep:    "若确认为上游临时误扣，可在 OPS 变动待办中一键回滚",
										DeepLink:    fmt.Sprintf("/autopilot?group_id=%d", gid),
									}))
								}
							}
						} else {
							if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
								DedupKey:          dedup,
								Kind:              autopilotKindRealCostSurge,
								Severity:          notify.SeverityP0,
								Status:            autopilotStatusPending,
								Title:             fmt.Sprintf("疑似暗涨倒挂：%s 在 %s 实测 %.4fx", ks.KeyName, gm.Name, realEffCost),
								Summary:           fmt.Sprintf("近 %d 笔实测折后成本 %.4fx（标称 %.4fx，偏移 +%.1f%%），高于组净售价 %.4fx；建议立即摘除止损。", grp.Requests, realEffCost, grp.UpstreamRatio, driftPct, netSell),
								DeepLink:          fmt.Sprintf("/channels/pricing?channel_id=%d", ch.ChannelID),
								ChannelID:         ch.ChannelID,
								ChannelName:       ch.ChannelName,
								AccountID:         accID,
								AccountName:       ks.KeyName,
								GroupID:           gid,
								GroupName:         gm.Name,
								UpstreamKeyID:     ks.UpstreamKeyID,
								EstimatedImpact:   roundAutoPricingFloat(grp.CapturedUpstreamQuota),
								ActionPayloadJSON: string(payloadBytes),
							}); created {
								pendingCount++
							}
						}
					}
				}
			}
		}
	}
	return trippedCount, pendingCount
}

func dispatchBlastRadiusBreakerAlert(ctx context.Context, d *Deps, policy OHLaoAutopilotPolicy) {
	if d == nil || d.Dispatcher == nil {
		return
	}
	_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
		Event:       storage.EventAutopilotBlastBreaker,
		Severity:    notify.SeverityP0,
		CooldownKey: 999901,
		Headline:    "智能调控触发爆炸半径熔断，已暂停自动写入",
		AccountLine: fmt.Sprintf("近 10 分钟自动写操作达到上限 %d 次", policy.BlastRadiusMaxPer10m),
		ActionTaken: "OPS 已冻结本轮后续自动摘除/调权写入，防止上游集体异常导致误杀",
		Redundancy:  "现有线上分组保持当前状态",
		NextStep:    "请立即登录 OPS 检查上游采集状态与变动待办箱",
		DeepLink:    "/autopilot",
	}))
}

func removedGroup(event storage.NotificationEvent, change notify.RateChange) bool {
	return change.GroupID > 0 && (event == storage.EventRateRemoved || change.Removed)
}

// BuildOHLaoRateImpactEnricher returns a notify.RateImpactEnricher that maps upstream
// rate/structure changes onto local Sub2API bindings and arbitrage opportunities.
func BuildOHLaoRateImpactEnricher(d *Deps) notify.RateImpactEnricher {
	return func(ctx context.Context, ch *storage.Channel, event storage.NotificationEvent, changes []notify.RateChange) *notify.RateImpactAssessment {
		if d == nil || d.DB == nil || ch == nil || len(changes) == 0 {
			return nil
		}
		policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
		defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
		qRate := effectiveChannelQuotaCNYRate(*ch, defaultQuotaCNY)
		factor := effectiveChannelDiscountRate(ch.DiscountRate)
		if localQuotaCNY > 0 {
			factor = qRate / localQuotaCNY
		}
		costFactor, err := channelQuotaCostFactor(ctx, d, *ch)
		if err != nil {
			return nil
		}
		factor *= costFactor

		// Load cached key snapshots for this channel.
		var snaps []storage.OHLaoUpstreamKeySnapshot
		_ = d.DB.WithContext(ctx).Where("channel_id = ?", ch.ID).Find(&snaps).Error
		snapsByGroup := map[string][]storage.OHLaoUpstreamKeySnapshot{}
		snapsByID := map[int64][]storage.OHLaoUpstreamKeySnapshot{}
		for _, s := range snaps {
			if s.UpstreamStatus != 1 || s.MissingStreak > 0 {
				continue
			}
			if s.UpstreamGroupID > 0 {
				snapsByID[s.UpstreamGroupID] = append(snapsByID[s.UpstreamGroupID], s)
				continue
			}
			k := strings.ToLower(strings.TrimSpace(s.UpstreamGroup))
			snapsByGroup[k] = append(snapsByGroup[k], s)
		}

		// Load active Sub2API groups for arbitrage and margin comparisons.
		type gInfo struct {
			ID       int64
			Name     string
			Platform string
			SellRate float64
		}
		groupsByID := map[int64]gInfo{}
		groupsByPlatform := map[string][]gInfo{}
		if subDB, err := openSub2DB(ctx); err == nil {
			if rows, qErr := subDB.QueryContext(ctx, `select id, coalesce(name,''), coalesce(platform,''), coalesce(rate_multiplier,0) from groups where deleted_at is null and status = 'active' and rate_multiplier > 0.015`); qErr == nil {
				for rows.Next() {
					var g gInfo
					if rows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate) == nil {
						groupsByID[g.ID] = g
						p := strings.ToLower(strings.TrimSpace(g.Platform))
						groupsByPlatform[p] = append(groupsByPlatform[p], g)
					}
				}
				rows.Close()
			}
		}

		assessment := &notify.RateImpactAssessment{
			DeepLink: fmt.Sprintf("/autopilot?channel_id=%d", ch.ID),
		}
		for _, rc := range changes {
			if rc.GroupID > 0 && strings.TrimSpace(rc.OldGroupName) != "" {
				continue
			}
			gKey := strings.ToLower(strings.TrimSpace(rc.GroupName))
			linked := snapsByGroup[gKey]
			if rc.GroupID > 0 {
				linked = snapsByID[rc.GroupID]
			}
			effNew := roundAutoPricingFloat(rc.NewRatio * factor)
			if len(linked) > 0 {
				assessment.Relevant = true
				for _, ks := range linked {
					gids := parseJSONInt64Slice(ks.LinkedGroupIDsJSON)
					for _, gid := range gids {
						assessment.ImpactedCount++
						if gm, ok := groupsByID[gid]; ok {
							netSell := gm.SellRate * (1 - policy.SellerDiscountFactorPct/100.0)
							if removedGroup(event, rc) {
								assessment.Severity = notify.SeverityP0
								assessment.SummaryLines = append(assessment.SummaryLines,
									fmt.Sprintf("在用号 %s 的上游分组 #%d 已移除，影响我方 [%s]（售价 %.4fx）", ks.KeyName, rc.GroupID, gm.Name, gm.SellRate))
								assessment.ActionHint = "请为受影响的本地分组安排可用号源"
								_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
									DedupKey:        fmt.Sprintf("upstream_removed:%d:id:%d:%d:%d", ch.ID, rc.GroupID, ks.UpstreamKeyID, gid),
									UpstreamKeyID:   ks.UpstreamKeyID,
									UpstreamGroupID: rc.GroupID,
									Kind:            autopilotKindUpstreamRemoved,
									Severity:        notify.SeverityP0,
									Status:          autopilotStatusPending,
									Title:           fmt.Sprintf("上游分组已移除：%s·%s 影响 [%s]", ch.Name, rc.GroupName, gm.Name),
									Summary:         fmt.Sprintf("在用密钥 %s 绑定的分组 #%d 已从渠道可用分组中移除。", ks.KeyName, rc.GroupID),
									DeepLink:        fmt.Sprintf("/autopilot?group_id=%d", gid),
									ChannelID:       ch.ID,
									ChannelName:     ch.Name,
									GroupID:         gid,
									GroupName:       gm.Name,
								})
							} else if netSell > 0 {
								marginPct := math.Round(((netSell-effNew)/netSell)*1000) / 10
								tag := "正常"
								if marginPct < policy.MinNetMarginPct {
									tag = "⚠️跌破止损线"
									assessment.Severity = notify.SeverityP0
								} else if assessment.Severity == "" {
									assessment.Severity = notify.SeverityP1
								}
								assessment.SummaryLines = append(assessment.SummaryLines,
									fmt.Sprintf("[%s] 折后成本 %.4fx，净毛利 %.1f%%（%s）", gm.Name, effNew, marginPct, tag))
							}
						}
					}
				}
				continue
			}

			// Not linked yet: check if added or price-dropped group is an arbitrage opportunity.
			if rc.NewRatio > 0 && (event == storage.EventRateAdded || event == storage.EventRateStructureChanged || rc.NewRatio < rc.OldRatio) {
				plat := strings.ToLower(inferPlatformFromUpstreamGroup(rc.GroupName, ""))
				for _, gm := range groupsByPlatform[plat] {
					netSell := gm.SellRate * (1 - policy.SellerDiscountFactorPct/100.0)
					if netSell <= 0 {
						continue
					}
					marginPct := ((netSell - effNew) / netSell) * 100
					if marginPct >= policy.ArbitrageMinSavingsPct {
						assessment.Arbitrage = true
						if assessment.Severity == "" {
							assessment.Severity = notify.SeverityP1
						}
						assessment.SummaryLines = append(assessment.SummaryLines,
							fmt.Sprintf("套利机会：%s 折后 %.4fx，对接 [%s](%.4fx) 预计净毛利 %.1f%%", rc.GroupName, effNew, gm.Name, gm.SellRate, marginPct))
						assessment.ActionHint = "可在 OPS 变动待办箱一键建 Key 并同步模型上线"
						payloadBytes, _ := json.Marshal(map[string]any{
							"op":              "arbitrage_review",
							"channel_id":      ch.ID,
							"upstream_group":  rc.GroupName,
							"effective_ratio": effNew,
							"target_group_id": gm.ID,
						})
						_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
							DedupKey:          fmt.Sprintf("arbitrage:%d:%s:%d", ch.ID, gKey, gm.ID),
							Kind:              autopilotKindArbitrage,
							Severity:          notify.SeverityP1,
							Status:            autopilotStatusPending,
							Title:             fmt.Sprintf("低价套利机会：%s·%s (折后 %.4fx)", ch.Name, rc.GroupName, effNew),
							Summary:           fmt.Sprintf("适配我方 [%s]（售价 %.4fx），预计净毛利 %.1f%%，可前往密钥管理一键建号同步上线。", gm.Name, gm.SellRate, marginPct),
							DeepLink:          fmt.Sprintf("/channels/keys?channel_id=%d", ch.ID),
							ChannelID:         ch.ID,
							ChannelName:       ch.Name,
							GroupID:           gm.ID,
							GroupName:         gm.Name,
							ActionPayloadJSON: string(payloadBytes),
						})
						break
					}
				}
			}
		}
		if len(assessment.SummaryLines) > 6 {
			assessment.SummaryLines = append(assessment.SummaryLines[:6], fmt.Sprintf("…共 %d 条影响", len(assessment.SummaryLines)))
		}
		return assessment
	}
}

// RunOHLaoAutopilotDigest builds and dispatches either the morning duty digest or evening business digest.
func RunOHLaoAutopilotDigest(ctx context.Context, d *Deps, kind string, send bool) (notify.Message, error) {
	if d == nil || d.DB == nil {
		return notify.Message{}, errors.New("database not configured")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "evening" {
		kind = "morning"
	}
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	since := time.Now().Add(-12 * time.Hour)
	if kind == "evening" {
		loc := time.FixedZone("Asia/Shanghai", 8*60*60)
		nowLocal := time.Now().In(loc)
		since = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	}

	var autoActions, pendingActions []storage.OHLaoAutopilotAction
	var autoCount, pendingCount int64
	auto := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ? AND applied_at >= ?", autopilotStatusAutoApplied, since)
	if err := auto.Count(&autoCount).Error; err != nil {
		return notify.Message{}, err
	}
	if err := auto.Order("applied_at desc").Limit(5).Find(&autoActions).Error; err != nil {
		return notify.Message{}, err
	}
	pending := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", autopilotStatusPending)
	if err := pending.Count(&pendingCount).Error; err != nil {
		return notify.Message{}, err
	}
	if err := pending.Order("severity, updated_at desc, id desc").Limit(5).Find(&pendingActions).Error; err != nil {
		return notify.Message{}, err
	}

	singleProviders := []string{}
	matrixAvailable := false
	if subDB, err := openSub2DB(ctx); err == nil {
		if matrix, mErr := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy); mErr == nil {
			matrixAvailable = true
			for _, row := range matrix {
				if row.SingleProviderRisk {
					singleProviders = append(singleProviders, fmt.Sprintf("%s(%d家)", row.GroupName, row.UniqueProviders))
				}
			}
		}
	}

	title := "晨间智能调控值班简报"
	if kind == "evening" {
		title = "晚间经营与风控快报"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "运行模式：%s | 净毛利止损线：%.1f%%（卖方折损预留 %.1f%%）\n", policy.Mode, policy.MinNetMarginPct, policy.SellerDiscountFactorPct)
	fmt.Fprintf(&b, "自动执行动作：%d 次（实测暗涨/摘除/回写成本/提权/补位）\n", autoCount)
	for _, a := range autoActions {
		fmt.Fprintf(&b, "  · %s\n", a.Title)
	}
	if autoCount > 5 {
		fmt.Fprintf(&b, "  …其余 %d 条详见 OPS 审计\n", autoCount-5)
	}
	singleLabel := fmt.Sprintf("%d 组", len(singleProviders))
	if !matrixAvailable {
		singleLabel = "数据不可用"
		fmt.Fprintln(&b, "\n单点上游风险数据不可用")
	} else if len(singleProviders) > 0 {
		fmt.Fprintf(&b, "\n单点上游风险组（%d 个）：%s\n", len(singleProviders), strings.Join(singleProviders, "、"))
	} else {
		fmt.Fprintf(&b, "\n单点上游风险：全部主力组满足多厂商冗余\n")
	}
	if pendingCount > 0 {
		fmt.Fprintf(&b, "\n待处理建议（%d 条）：\n", pendingCount)
		for _, p := range pendingActions {
			fmt.Fprintf(&b, "  · [%s] %s\n", strings.ToUpper(p.Severity), p.Title)
		}
	} else {
		fmt.Fprintf(&b, "\n待办队列：已清零，运行平稳\n")
	}
	fmt.Fprintf(&b, "\n生成时间：%s", time.Now().Format("2006-01-02 15:04"))

	msg := notify.Message{
		Event:    storage.EventDailyAutopilotDigest,
		Severity: notify.SeverityP2,
		DeepLink: "/autopilot",
		Subject:  fmt.Sprintf("【%s】自动处置 %d 项 · 待办 %d 项 · 单点 %s", title, autoCount, pendingCount, singleLabel),
		Body:     strings.TrimSpace(b.String()),
	}
	if send && d.Dispatcher != nil {
		if err := d.Dispatcher.Dispatch(ctx, msg); err != nil {
			return msg, err
		}
	}
	return msg, nil
}

// --- HTTP Handlers ---

func ohlaoGetAutopilotOverview(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	ctx := c.Request.Context()
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	used10m, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy)

	out := ohlaoAutopilotOverview{
		Policy:             policy,
		WriteDisabled:      sub2api.WriteDisabled(),
		BlastRadiusUsed10m: used10m,
		BlastRadiusTripped: blastTripped,
		Matrix:             []OHLaoGroupEconomicsRow{},
		PendingActions:     []storage.OHLaoAutopilotAction{},
		RecentAutoActions:  []storage.OHLaoAutopilotAction{},
		GeneratedAt:        time.Now(),
	}

	if subDB, err := openSub2DB(ctx); err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
	} else {
		out.Sub2APIConnected = true
		if matrix, mErr := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy); mErr == nil {
			out.Matrix = matrix
		} else {
			out.Sub2APIError = mErr.Error()
		}
	}
	offCtx, offCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	if ov, oErr := loadOHLaoOfficialTelemetryOverview(offCtx, "1h", false); oErr == nil {
		out.OfficialStatuses = ov.OfficialStatus
		out.GuardActiveVendors = ov.GuardActiveVendors
	}
	offCancel()

	if err := d.DB.WithContext(ctx).
		Where("status = ?", autopilotStatusPending).
		Order("case severity when 'p0' then 0 when 'p1' then 1 else 2 end asc, updated_at desc, id desc").
		Find(&out.PendingActions).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	p0PendingCount := 0
	for _, action := range out.PendingActions {
		if strings.EqualFold(action.Severity, notify.SeverityP0) {
			p0PendingCount++
		}
	}

	if err := d.DB.WithContext(ctx).
		Where("status IN ?", []string{autopilotStatusResolved, autopilotStatusAutoApplied, autopilotStatusApplied, autopilotStatusRolledBack, autopilotStatusDismissed, "applying"}).
		Order("updated_at desc").
		Limit(50).
		Find(&out.RecentAutoActions).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	var auto24h int64
	_ = d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ? AND applied_at >= ?", autopilotStatusAutoApplied, time.Now().Add(-24*time.Hour)).
		Count(&auto24h)

	sum := ohlaoAutopilotSummary{
		TotalGroups:        len(out.Matrix),
		PendingActionCount: len(out.PendingActions),
		P0PendingCount:     p0PendingCount,
		AutoApplied24h:     int(auto24h),
	}
	for _, r := range out.Matrix {
		if r.SingleProviderRisk {
			sum.SingleProviderCount++
		}
		if r.PriorityInverted {
			sum.PriorityInvertCount++
		}
		if r.CostDragAccountID > 0 {
			sum.CostDragCount++
		}
		sum.EmptyModelMapCount += r.EmptyModelMappingCount
	}
	out.Summary = sum
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoSaveAutopilotPolicy(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	var in OHLaoAutopilotPolicy
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	saved, err := saveOHLaoAutopilotPolicy(c.Request.Context(), d.DB, in)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func ohlaoSaveGroupSupplyContract(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	gid, err := strconv.ParseInt(c.Param("group_id"), 10, 64)
	if err != nil || gid <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group_id"))
		return
	}
	var in struct {
		GroupName          string   `json:"group_name"`
		Platform           string   `json:"platform"`
		CapabilityTags     []string `json:"capability_tags"`
		RequiredModels     []string `json:"required_models"`
		MinAvailable       int      `json:"min_available"`
		MinUniqueProviders int      `json:"min_unique_providers"`
		MinNetMarginPct    *float64 `json:"min_net_margin_pct"`
		HourlyLossCapUSD   *float64 `json:"hourly_loss_cap_usd"`
		StandbyAutoPromote bool     `json:"standby_auto_promote"`
		LockMinutes        int      `json:"lock_minutes"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.MinAvailable < 1 {
		in.MinAvailable = 2
	}
	if in.MinUniqueProviders < 1 {
		in.MinUniqueProviders = 2
	}
	if in.HourlyLossCapUSD != nil && *in.HourlyLossCapUSD > 0 {
		fail(c, http.StatusBadRequest, errors.New("小时亏损额度尚未接入实扣账本，不能保存为生效保护"))
		return
	}
	tagsRaw, _ := json.Marshal(in.CapabilityTags)
	modelsRaw, _ := json.Marshal(in.RequiredModels)
	var lockUntil *time.Time
	if in.LockMinutes > 0 {
		t := time.Now().Add(time.Duration(in.LockMinutes) * time.Minute)
		lockUntil = &t
	}
	rec := storage.OHLaoGroupSupplyContract{
		GroupID:             gid,
		GroupName:           strings.TrimSpace(in.GroupName),
		Platform:            strings.TrimSpace(in.Platform),
		CapabilityTagsJSON:  string(tagsRaw),
		RequiredModelsJSON:  string(modelsRaw),
		MinAvailable:        in.MinAvailable,
		MinUniqueProviders:  in.MinUniqueProviders,
		MinNetMarginPct:     in.MinNetMarginPct,
		HourlyLossCapUSD:    in.HourlyLossCapUSD,
		StandbyAutoPromote:  in.StandbyAutoPromote,
		OperatorLockedUntil: lockUntil,
		UpdatedAt:           time.Now(),
	}
	if err := d.DB.WithContext(c.Request.Context()).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"group_name", "platform", "capability_tags_json", "required_models_json",
			"min_available", "min_unique_providers", "min_net_margin_pct",
			"hourly_loss_cap_usd", "standby_auto_promote", "operator_locked_until", "updated_at",
		}),
	}).Create(&rec).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rec})
}

func ohlaoRunAutopilot(c *gin.Context, d *Deps) {
	res, err := RunOHLaoAutopilotCycle(c.Request.Context(), d, "manual")
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func ohlaoApplyAutopilotAction(c *gin.Context, d *Deps) {
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(ctx).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("未找到该待办动作"))
		return
	}
	if act.Status != autopilotStatusPending {
		fail(c, http.StatusConflict, fmt.Errorf("当前状态为 %s，无法重复执行", act.Status))
		return
	}

	var payload map[string]any
	_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
	op, _ := payload["op"].(string)
	if act.AccountID == 0 {
		if v, ok := payload["account_id"].(float64); ok && v > 0 {
			act.AccountID = int64(v)
		}
	}
	writer := newSub2APIWriter()
	now := time.Now()
	var beforeData map[string]any
	var afterData map[string]any

	switch op {
	case "set_priority":
		targetPrio := int64(10)
		if v, ok := payload["target_priority"].(float64); ok && v >= 0 {
			targetPrio = int64(v)
		}
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		var previous int64
		if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&previous); err != nil {
			fail(c, http.StatusConflict, err)
			return
		}
		beforeData = map[string]any{"priority": previous, "scope": "group"}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, beforeData); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if err := setAutopilotGroupPriority(ctx, writer, act.AccountID, act.GroupID, targetPrio, "operator apply group priority"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"priority": previous, "scope": "group"}
		afterData = map[string]any{"priority": targetPrio}
		act.CanRollback = true

	case "remove_from_group":
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		var previous int64
		err = subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&previous)
		if err != nil {
			fail(c, http.StatusConflict, errors.New("原分组关系已变化，请重新巡检"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"assigned": true, "priority": previous}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		removed, prevPrio, err := writer.RemoveAccountFromGroup(ctx, act.AccountID, act.GroupID, "operator apply autopilot removal", map[string]any{
			"source": "ohlao-ops-autopilot", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": false,
		})
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"assigned": removed, "priority": prevPrio}
		afterData = map[string]any{"assigned": false}
		act.CanRollback = removed

	case "promote_standby":
		db, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		matrix, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, db, loadOHLaoAutopilotPolicy(ctx, d.DB))
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		eligible := false
		for _, row := range matrix {
			if row.GroupID == act.GroupID {
				for _, candidate := range row.StandbyCandidates {
					if candidate.LinkedAccountID == act.AccountID {
						eligible = true
					}
				}
			}
		}
		if !eligible {
			fail(c, http.StatusConflict, errors.New("备胎状态、厂商、能力或成本已变化，请重新巡检"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"assigned": false}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		ok, err := writer.RestoreAccountToGroup(ctx, act.AccountID, act.GroupID, 40, "operator apply standby promotion", map[string]any{
			"source": "ohlao-ops-autopilot", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": true,
		})
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"assigned": false}
		afterData = map[string]any{"assigned": ok, "priority": 40}
		act.CanRollback = ok

	case "disable_invalid_account":
		var latest storage.OHLaoUpstreamKeySnapshot
		if err := d.DB.WithContext(ctx).Where("channel_id = ? AND upstream_key_id = ?", act.ChannelID, act.UpstreamKeyID).First(&latest).Error; err != nil {
			fail(c, http.StatusConflict, err)
			return
		}
		account, err := invalidatedAutopilotAccount(ctx, d, latest, act.AccountID)
		if err != nil || account == nil || (latest.HealthFlag != "disabled" && latest.HealthFlag != "removed") {
			fail(c, http.StatusConflict, errors.New("账号状态、凭据或保护规则已变化，请重新同步核对"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"schedulable": account.Schedulable}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if _, err := writer.SetAccountSchedulable(ctx, act.AccountID, false, "operator apply invalid upstream key stop-loss"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"schedulable": account.Schedulable}
		afterData = map[string]any{"schedulable": false}
		act.CanRollback = true

	case "sync_group_models":
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, nil); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		syncRes, err := syncActiveSub2APIUpstreamModels(ctx, d, act.GroupID, false)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		afterData = map[string]any{"updated": syncRes.Updated, "checked": syncRes.Checked}
		act.CanRollback = false

	default:
		// Advisory-only action (e.g., arbitrage_review / single_provider_alert without linked account).
		afterData = map[string]any{"acknowledged": true}
		act.CanRollback = false
	}

	if beforeData != nil {
		if raw, err := json.Marshal(beforeData); err == nil {
			act.BeforeJSON = string(raw)
		}
	}
	if afterData != nil {
		if raw, err := json.Marshal(afterData); err == nil {
			act.AfterJSON = string(raw)
		}
	}
	act.Status = autopilotStatusApplied
	act.AppliedAt = &now
	act.UpdatedAt = now
	if err := d.DB.WithContext(ctx).Save(&act).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": act})
}

func ohlaoRollbackAutopilotAction(c *gin.Context, d *Deps) {
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(ctx).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("未找到该动作记录"))
		return
	}
	if !act.CanRollback || (act.Status != autopilotStatusAutoApplied && act.Status != autopilotStatusApplied) {
		fail(c, http.StatusConflict, errors.New("该记录不支持回滚或已回滚"))
		return
	}

	var payload map[string]any
	var before map[string]any
	_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
	_ = json.Unmarshal([]byte(act.BeforeJSON), &before)
	op, _ := payload["op"].(string)
	writer := newSub2APIWriter()

	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	var after map[string]any
	if err := json.Unmarshal([]byte(act.AfterJSON), &after); err != nil {
		fail(c, http.StatusConflict, err)
		return
	}
	// Refuse to undo a later operator edit or a newer reconciliation.
	if op == "set_priority" || op == "promote_standby" {
		var current int64
		target, valid := after["priority"].(float64)
		if err := db.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&current); err != nil || !valid || current != int64(target) {
			fail(c, http.StatusConflict, errors.New("当前组内优先级与本次动作结果不符，请核对后手动恢复"))
			return
		}
	}
	if op == "sync_account_cost" {
		var current float64
		target, valid := after["rate_multiplier"].(float64)
		if err := db.QueryRowContext(ctx, `select rate_multiplier from accounts where id=$1 and deleted_at is null`, act.AccountID).Scan(&current); err != nil || !valid || math.Abs(current-target) > 0.00001 {
			fail(c, http.StatusConflict, errors.New("成本倍率已被后续动作修改，请核对后手动恢复"))
			return
		}
	}
	if op == "disable_invalid_account" {
		rows, err := loadChannelKeyAccountRows(ctx, db)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		valid := false
		for _, row := range rows {
			if row.Baseline.ID == act.AccountID && autopilotAccountIdentity(row.Baseline) == payload["credential_identity"] {
				valid = true
			}
		}
		if !valid {
			fail(c, http.StatusConflict, errors.New("原凭据证据缺失或账号已更换密钥，请核对后手动恢复"))
			return
		}
	}

	if op == "set_priority" {
		if _, valid := before["priority"].(float64); !valid || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版动作缺少原组内优先级，请核对历史后手动恢复"))
			return
		}
	}
	if op == "remove_from_group" && act.Kind == autopilotKindRealCostSurge && payload["scope"] != "group" {
		fail(c, http.StatusConflict, errors.New("旧版暗涨熔断同时改写了未留原值的账号成本，请核对后手动恢复"))
		return
	}
	if op == "sync_account_cost" {
		if _, valid := before["rate_multiplier"].(float64); !valid {
			fail(c, http.StatusConflict, errors.New("缺少原成本倍率，请核对后手动恢复"))
			return
		}
	}
	if op != "set_priority" && op != "remove_from_group" && op != "promote_standby" && op != "disable_invalid_account" && op != "sync_account_cost" {
		fail(c, http.StatusBadRequest, errors.New("该动作类型暂不支持自动回滚"))
		return
	}
	if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, nil); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	switch op {
	case "set_priority":
		prev, valid := before["priority"].(float64)
		if !valid || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版动作缺少原组内优先级，请核对历史后手动恢复"))
			return
		}
		if err := setAutopilotGroupPriority(ctx, writer, act.AccountID, act.GroupID, int64(prev), "operator rollback group priority"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "remove_from_group":
		if act.Kind == autopilotKindRealCostSurge && payload["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版暗涨熔断同时改写了未留原值的账号成本，请核对后手动恢复"))
			return
		}
		prevPrio := 50
		if v, ok := before["priority"].(float64); ok {
			prevPrio = int(v)
		}
		if _, err := writer.RestoreAccountToGroup(ctx, act.AccountID, act.GroupID, prevPrio, "operator rollback autopilot removal", map[string]any{
			"source": "ohlao-ops-autopilot-rollback", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": true,
		}); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "promote_standby":
		if _, _, err := writer.RemoveAccountFromGroup(ctx, act.AccountID, act.GroupID, "operator rollback standby promotion", map[string]any{
			"source": "ohlao-ops-autopilot-rollback", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": false,
		}); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "disable_invalid_account":
		if _, err := writer.SetAccountSchedulable(ctx, act.AccountID, true, "operator rollback invalid account pause"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "sync_account_cost":
		extW, ok := writer.(sub2api.ExtendedWriter)
		if !ok {
			fail(c, http.StatusBadRequest, errors.New("当前写入器不支持回滚成本倍率"))
			return
		}
		if v, ok := before["rate_multiplier"].(float64); ok {
			if _, err := extW.SetAccountRateMultiplier(ctx, act.AccountID, v, "operator rollback cost multiplier"); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
		}
	default:
		fail(c, http.StatusBadRequest, errors.New("该动作类型暂不支持自动回滚"))
		return
	}

	now := time.Now()
	act.Status = autopilotStatusRolledBack
	act.CanRollback = false
	act.RolledBackAt = &now
	act.UpdatedAt = now
	if err := d.DB.WithContext(ctx).Save(&act).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": act})
}

func ohlaoDismissAutopilotAction(c *gin.Context, d *Deps) {
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(c.Request.Context()).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if act.Status == "applying" {
		var in struct {
			Reconciled bool `json:"reconciled"`
		}
		if c.ShouldBindJSON(&in) != nil || !in.Reconciled {
			fail(c, http.StatusConflict, errors.New("请先核对 Sub2API 实际状态，再确认解除冻结"))
			return
		}
	} else if act.Status != autopilotStatusPending {
		fail(c, http.StatusConflict, errors.New("已执行或回滚的审计记录不能忽略"))
		return
	}
	now := time.Now()
	if err := d.DB.WithContext(c.Request.Context()).
		Model(&storage.OHLaoAutopilotAction{}).
		Where("id = ?", id).
		Updates(map[string]any{"status": autopilotStatusDismissed, "updated_at": now}).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": id, "status": autopilotStatusDismissed}})
}

func ohlaoSendAutopilotDigest(c *gin.Context, d *Deps) {
	var in struct {
		Kind string `json:"kind"` // morning | evening
		Send bool   `json:"send"`
	}
	_ = c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Kind) == "" {
		in.Kind = "morning"
	}
	msg, err := RunOHLaoAutopilotDigest(c.Request.Context(), d, in.Kind, in.Send)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"subject": msg.Subject,
		"body":    msg.Body,
		"sent":    in.Send,
	}})
}

func setAutopilotGroupPriority(ctx context.Context, writer sub2api.Writer, accountID, groupID, priority int64, reason string) error {
	ext, ok := writer.(sub2api.ExtendedWriter)
	if !ok || groupID <= 0 {
		return sub2api.ErrUnsupportedAPIMutation
	}
	return ext.SetAccountGroupPriority(ctx, accountID, groupID, priority, reason)
}

func autopilotNetPolicyActive(p OHLaoAutopilotPolicy) bool {
	return p.Enabled && (p.Mode == autopilotModeStopLoss || p.Mode == autopilotModeFull)
}

// A recovery must clear both the absolute spread and the discounted net-margin
// hysteresis; the pricing planner and rate guard consume the same equation.
func requiredAutopilotRecoveryRate(cost, spread float64, p OHLaoAutopilotPolicy) float64 {
	required := cost + spread
	denom := (1 - p.SellerDiscountFactorPct/100) * (1 - p.RecoveryMarginPct/100)
	if denom > 0 && denom < 1 {
		required = math.Max(required, cost/denom)
	}
	return required
}

func autopilotGroupLocked(ctx context.Context, db *gorm.DB, groupID int64) (bool, error) {
	if db == nil {
		return false, errors.New("autopilot database unavailable")
	}
	if !db.Migrator().HasTable(&storage.OHLaoGroupSupplyContract{}) {
		return false, nil
	}
	var count int64
	err := db.WithContext(ctx).Model(&storage.OHLaoGroupSupplyContract{}).Where("group_id = ? AND operator_locked_until > ?", groupID, time.Now()).Count(&count).Error
	return count > 0, err
}

func containsAutopilotID(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func realCostSurgeAutoConfirmed(g ohlaoRealChannelGroupBreakdown, p OHLaoAutopilotPolicy, now time.Time) bool {
	return g.TokenRequests >= p.RealCostMinSamples && g.TokenOfficialCostUSD >= p.RealCostMinSpendUSD &&
		!g.HasPremiumTieredRequests && len(g.SampledKeyIDs) == 1 &&
		!g.LatestSampleAt.IsZero() && now.Sub(g.LatestSampleAt) >= 0 && now.Sub(g.LatestSampleAt) <= 15*time.Minute
}

func autopilotAccountIdentity(a ohlaoAccountKeyBaseline) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(a.BaseURL)+"\x00"+strings.TrimSpace(a.APIKey))))
}

// An old inventory snapshot never owns a manually paused or rotated account.
func invalidatedAutopilotAccount(ctx context.Context, d *Deps, snap storage.OHLaoUpstreamKeySnapshot, accountID int64) (*ohlaoAccountKeyBaseline, error) {
	var identities map[int64]string
	if err := json.Unmarshal([]byte(snap.LinkedCredentialsJSON), &identities); err != nil {
		return nil, err
	}
	if identities[accountID] == "" {
		return nil, nil
	}
	db, err := openChannelKeysSubDB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := loadChannelKeyAccountRows(ctx, db)
	if err != nil {
		return nil, err
	}
	exempt, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		a := row.Baseline
		if a.ID != accountID || exempt[a.ID] || a.Status != "active" || !a.Schedulable || autopilotAccountIdentity(a) != identities[a.ID] {
			continue
		}
		for _, g := range a.GroupRates {
			locked, err := autopilotGroupLocked(ctx, d.DB, g.ID)
			if err != nil {
				return nil, err
			}
			if locked {
				return nil, nil
			}
		}
		return &a, nil
	}
	return nil, nil
}

// Persist intent and rollback evidence before the side effect. An interrupted or
// failed HTTP request remains "applying" for reconciliation and still consumes
// the blast budget; it must never become an unaudited automatic retry.
func reserveAutopilotMutation(ctx context.Context, db *gorm.DB, accountID, groupID int64, op string, before map[string]any) (uint, error) {
	p := loadOHLaoAutopilotPolicy(ctx, db)
	if _, tripped := checkAutopilotBlastRadius(ctx, db, p); tripped {
		return 0, errors.New("autopilot mutation budget unavailable or exhausted")
	}
	var unresolved int64
	if err := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
		return 0, err
	}
	if unresolved > 0 {
		return 0, errors.New("an earlier automatic mutation requires reconciliation")
	}
	payload, _ := json.Marshal(map[string]any{"op": op, "account_id": accountID, "group_id": groupID})
	beforeJSON, _ := json.Marshal(before)
	now := time.Now()
	a := storage.OHLaoAutopilotAction{Automatic: true, Status: "applying", Kind: op,
		Title: "自动写入结果待核对", Summary: "已记录原状态；结果未确认前冻结后续自动写入，请核对实际状态后处理。",
		AccountID: accountID, GroupID: groupID, AppliedAt: &now, CreatedAt: now, UpdatedAt: now,
		ActionPayloadJSON: string(payload), BeforeJSON: string(beforeJSON), AfterJSON: "{}"}
	if err := db.WithContext(ctx).Create(&a).Error; err != nil {
		return 0, err
	}
	return a.ID, nil
}

// Save manual intent before contacting Sub2API too: an HTTP timeout or failed
// final audit write must not turn a completed mutation back into a retryable action.
func beginOperatorAutopilotMutation(ctx context.Context, db *gorm.DB, act *storage.OHLaoAutopilotAction, before map[string]any) error {
	if before != nil {
		raw, err := json.Marshal(before)
		if err != nil {
			return err
		}
		act.BeforeJSON = string(raw)
	}
	act.Status = "applying"
	act.CanRollback = false
	act.UpdatedAt = time.Now()
	return db.WithContext(ctx).Save(act).Error
}
