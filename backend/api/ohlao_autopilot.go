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
var (
	autopilotMutationMu    sync.Mutex
	autopilotOpenSub2DB    = openSub2DB
	autopilotNewSub2Writer = newSub2APIWriter
)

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
	autopilotStatusExpired     = "expired"
	autopilotStatusFailed      = "failed"

	// 忽略建议后的静默期：一键清理默认静默 24 小时，防止下一轮巡检把同一条建议立刻建回来。
	autopilotDismissQuietDuration = 24 * time.Hour
	autopilotStalePendingDuration = 24 * time.Hour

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
	autopilotKindRateGuardPaused    = "rate_guard_paused"
	autopilotKindRateGuardRecovered = "rate_guard_recovered"
)

// OHLaoAutopilotPolicy defines the unmanned stop-loss, redundancy, and safety guardrails.
type OHLaoAutopilotPolicy struct {
	Enabled                    bool    `json:"enabled"`
	Mode                       string  `json:"mode"` // observe | stop_loss | autopilot
	RateGuardEnabled           *bool   `json:"rate_guard_enabled,omitempty"`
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
	} else if out.RealCostMinSamples > ohlaoCustomerReviewLimit {
		out.RealCostMinSamples = ohlaoCustomerReviewLimit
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
	mapping           supplyMapping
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
	DefaultMargin      float64  `json:"default_margin_pct"`
	ConservativeMargin *float64 `json:"conservative_margin_pct,omitempty"`
	Review             string   `json:"review,omitempty"`
	ChannelID          uint     `json:"channel_id"`
	ChannelName        string   `json:"channel_name"`
	UpstreamKeyID      int64    `json:"upstream_key_id"`
	KeyName            string   `json:"key_name"`
	UpstreamGroup      string   `json:"upstream_group"`
	EffectiveRatio     float64  `json:"effective_ratio"`
	ProjectedMargin    float64  `json:"projected_margin_pct"`
	StandbyApproved    bool     `json:"standby_approved"`
	LinkedAccountID    int64    `json:"linked_account_id,omitempty"`
	CapabilityTags     []string `json:"capability_tags,omitempty"`
}

// OHLaoGroupEconomicsRow is the per-group profit & redundancy health card.
type OHLaoGroupEconomicsRow struct {
	Coverage               supplyCoverage               `json:"coverage"`
	Pricing                supplyPricing                `json:"pricing"`
	ConservativeMargin     *float64                     `json:"conservative_margin_pct,omitempty"`
	MinMargin              float64                      `json:"min_margin_pct"`
	ReviewCandidates       []OHLaoStandbyCandidate      `json:"review_candidates,omitempty"`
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
	PriorityOrderLocked    bool                         `json:"priority_order_locked"`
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

var exclusiveCapabilityTags = map[string]bool{
	"image":  true,
	"kiro":   true,
	"cursor": true,
	"aws":    true,
}

func capabilityTagsCompatible(required, candidate []string) bool {
	reqSet := make(map[string]bool, len(required))
	for _, req := range required {
		if r := strings.ToLower(strings.TrimSpace(req)); r != "" {
			reqSet[r] = true
		}
	}
	candSet := make(map[string]bool, len(candidate))
	for _, t := range candidate {
		if c := strings.ToLower(strings.TrimSpace(t)); c != "" {
			candSet[c] = true
		}
	}
	// Dedicated modal/protocol keys (image / kiro / cursor / aws) must never match groups that don't require them.
	for tag := range exclusiveCapabilityTags {
		if candSet[tag] && !reqSet[tag] {
			return false
		}
	}
	for r := range reqSet {
		if !candSet[r] {
			return false
		}
	}
	return true
}

const (
	autopilotPriorityMinAbsDiff = 0.01
	autopilotPriorityMinRelDiff = 0.10
	autopilotPriorityTierEps    = 0.005
)

func isGroupCostSignificantlyCheaper(cheaper, costlier float64) bool {
	diff := costlier - cheaper
	if diff < autopilotPriorityMinAbsDiff-1e-9 {
		return false
	}
	if costlier <= 0 {
		return diff >= autopilotPriorityMinAbsDiff-1e-9
	}
	return diff/costlier >= autopilotPriorityMinRelDiff-1e-9
}

type groupPriorityRebalanceItem struct {
	AccountID      int64   `json:"account_id"`
	AccountName    string  `json:"account_name"`
	EffectiveCost  float64 `json:"effective_cost"`
	FromPriority   int64   `json:"from_priority"`
	TargetPriority int64   `json:"target_priority"`
}

type groupPriorityRebalancePlan struct {
	Cheapest   OHLaoGroupEconomicsAccount
	All        []groupPriorityRebalanceItem
	Changed    []groupPriorityRebalanceItem
	TargetByID map[string]int64
	BeforeByID map[string]int64
	Preview    string
}

func buildGroupPriorityRebalancePlan(accs []OHLaoGroupEconomicsAccount) groupPriorityRebalancePlan {
	plan := groupPriorityRebalancePlan{
		TargetByID: map[string]int64{},
		BeforeByID: map[string]int64{},
	}
	if len(accs) == 0 {
		return plan
	}
	ordered := append([]OHLaoGroupEconomicsAccount(nil), accs...)
	sort.Slice(ordered, func(i, j int) bool {
		if math.Abs(ordered[i].EffectiveCost-ordered[j].EffectiveCost) >= autopilotPriorityTierEps-1e-9 {
			return ordered[i].EffectiveCost < ordered[j].EffectiveCost
		}
		if ordered[i].GroupPriority != ordered[j].GroupPriority {
			return ordered[i].GroupPriority < ordered[j].GroupPriority
		}
		return ordered[i].AccountID < ordered[j].AccountID
	})
	plan.Cheapest = ordered[0]

	type tierGroup struct {
		priority int64
		cost     float64
		names    []string
	}
	tiers := make([]tierGroup, 0, len(ordered))
	targetPrio := int64(10)
	tierAnchorCost := ordered[0].EffectiveCost
	for i, acc := range ordered {
		if i > 0 && acc.EffectiveCost-tierAnchorCost >= autopilotPriorityTierEps-1e-9 {
			targetPrio += 10
			tierAnchorCost = acc.EffectiveCost
		}
		item := groupPriorityRebalanceItem{
			AccountID:      acc.AccountID,
			AccountName:    acc.AccountName,
			EffectiveCost:  acc.EffectiveCost,
			FromPriority:   acc.GroupPriority,
			TargetPriority: targetPrio,
		}
		plan.All = append(plan.All, item)
		key := strconv.FormatInt(acc.AccountID, 10)
		plan.TargetByID[key] = targetPrio
		plan.BeforeByID[key] = acc.GroupPriority
		if acc.GroupPriority != targetPrio {
			plan.Changed = append(plan.Changed, item)
		}
		if len(tiers) == 0 || tiers[len(tiers)-1].priority != targetPrio {
			tiers = append(tiers, tierGroup{priority: targetPrio, cost: acc.EffectiveCost, names: []string{emptyAsDash(acc.AccountName)}})
		} else {
			tiers[len(tiers)-1].names = append(tiers[len(tiers)-1].names, emptyAsDash(acc.AccountName))
		}
	}

	previewParts := make([]string, 0, len(tiers))
	for _, tg := range tiers {
		label := strings.Join(tg.names, "/")
		if len(tg.names) > 2 {
			label = fmt.Sprintf("%s/%s 等%d号", tg.names[0], tg.names[1], len(tg.names))
		}
		previewParts = append(previewParts, fmt.Sprintf("P%d:%s(%.3fx)", tg.priority, label, tg.cost))
	}
	plan.Preview = strings.Join(previewParts, " → ")
	return plan
}

func groupHasRecentUsage(ctx context.Context, subDB *sql.DB, groupID int64) bool {
	if subDB == nil || groupID <= 0 {
		return false
	}
	var hasUsage bool
	if err := subDB.QueryRowContext(ctx, `select exists(select 1 from usage_logs where group_id = $1 and created_at >= now() - interval '7 days')`, groupID).Scan(&hasUsage); err != nil {
		return false
	}
	return hasUsage
}

func reconcileStalePatrolPendingActions(
	ctx context.Context,
	db *gorm.DB,
	now time.Time,
	activeMatrixDedupKeys map[string]bool,
	activeMatrixGroupTags map[int64][]string,
) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var pending []storage.OHLaoAutopilotAction
	if err := db.WithContext(ctx).
		Where("status = ? AND kind IN ?", autopilotStatusPending, []string{
			autopilotKindPriorityInverted,
			autopilotKindCostDragAccount,
			autopilotKindSingleProviderRisk,
			autopilotKindModelDrift,
			autopilotKindArbitrage,
		}).
		Find(&pending).Error; err != nil {
		return 0, err
	}
	var resolved int64
	for _, act := range pending {
		reason := ""
		if act.Kind == autopilotKindArbitrage {
			if act.GroupID > 0 {
				tags, ok := activeMatrixGroupTags[act.GroupID]
				if !ok {
					reason = "target_group_inactive"
				} else {
					var payload struct {
						UpstreamGroup string `json:"upstream_group"`
					}
					_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
					if strings.TrimSpace(payload.UpstreamGroup) != "" && !capabilityTagsCompatible(tags, inferCapabilityTags(payload.UpstreamGroup, "")) {
						reason = "capability_tags_incompatible"
					}
				}
			}
		} else if !activeMatrixDedupKeys[act.DedupKey] {
			reason = "condition_cleared_on_patrol"
		}
		if reason == "" {
			continue
		}
		afterRaw, _ := json.Marshal(map[string]any{"reason": reason})
		tx := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
			Where("id = ? AND status = ?", act.ID, autopilotStatusPending).
			Updates(map[string]any{
				"status":     autopilotStatusResolved,
				"after_json": string(afterRaw),
				"updated_at": now,
			})
		if tx.Error != nil {
			return resolved, tx.Error
		}
		resolved += tx.RowsAffected
	}
	return resolved, nil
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
		Where("(automatic = ? OR status = ?) AND kind NOT IN ? AND applied_at >= ?",
			true, autopilotStatusAutoApplied, []string{autopilotKindRateGuardPaused, autopilotKindRateGuardRecovered}, cutoff).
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
			existing.Kind = action.Kind
			existing.Severity = action.Severity
			existing.Title = action.Title
			existing.Summary = action.Summary
			existing.DeepLink = action.DeepLink
			existing.EstimatedImpact = action.EstimatedImpact
			if action.Kind == autopilotKindSingleProviderRisk {
				existing.AccountID = action.AccountID
				existing.ChannelID = action.ChannelID
				existing.UpstreamKeyID = action.UpstreamKeyID
			}
			existing.ActionPayloadJSON = action.ActionPayloadJSON
			existing.UpdatedAt = now
			return false, opsDB.WithContext(ctx).Save(&existing).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	// 「一键清理 / 忽略」后的静默期内，同一 dedup_key 不再重新生成。
	if strings.TrimSpace(action.DedupKey) != "" && action.Status == autopilotStatusPending {
		var muted storage.OHLaoAutopilotAction
		err := opsDB.WithContext(ctx).
			Where("dedup_key = ? AND status IN ? AND dismissed_until IS NOT NULL AND dismissed_until > ?",
				action.DedupKey, []string{autopilotStatusDismissed, autopilotStatusExpired}, now).
			Order("dismissed_until desc").Limit(1).Find(&muted).Error
		if err == nil && muted.ID > 0 {
			return false, nil
		}
		if err != nil {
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
		if err := storage.InstanceRows(opsDB.WithContext(ctx), "main").Where("upstream_status = 1 AND missing_streak = 0 AND health_flag NOT IN ?", []string{"disabled", "removed"}).Find(&keySnapshots).Error; err != nil {
			return nil, err
		}
		var channels []storage.Channel
		if opsDB.WithContext(ctx).Where("instance_id = ? AND archived_at IS NULL", "main").Find(&channels).Error == nil {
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
		Allowlist   string
		ID          int64
		Name        string
		Platform    string
		SellRate    float64
		Description string
		SortOrder   int
	}
	groups := make([]subGroup, 0)
	allowlistExpr := "'{}'"
	if gExists, gReadable, gTable, gErr := probeSub2TableColumns(ctx, subDB, "groups", "model_allowlist"); gErr != nil {
		return nil, translateSub2DBError(gErr)
	} else if !gTable {
		return nil, errors.New("主站数据库缺少 groups 表")
	} else if gExists["model_allowlist"] {
		if !gReadable["model_allowlist"] {
			return nil, errors.New("主站数据库只读权限不足：缺少 groups(model_allowlist) 的 SELECT 权限，请在系统设置运行只读权限自检")
		}
		allowlistExpr = "coalesce(model_allowlist::text, '{}')"
	}
	gRows, err := subDB.QueryContext(ctx, `
		select id, coalesce(name, ''), coalesce(platform, ''), coalesce(rate_multiplier, 0),
		       coalesce(description, ''), coalesce(sort_order, 0), `+allowlistExpr+`
		from groups
		where deleted_at is null and status = 'active'
		order by platform asc, sort_order asc, id asc
	`)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	for gRows.Next() {
		var g subGroup
		if gRows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate, &g.Description, &g.SortOrder, &g.Allowlist) != nil {
			gRows.Close()
			return nil, errors.New("无法读取分组模型规则")
		}
		groups = append(groups, g)
	}
	if err := gRows.Err(); err != nil {
		gRows.Close()
		return nil, translateSub2DBError(err)
	}
	gRows.Close()
	demand := loadSupplyDemand(ctx, subDB)
	overrides, overrideReason := loadSupplyOverrides(ctx, subDB)
	history := loadSupplyHistory(ctx, subDB)
	passthroughSQL, err := buildSupplyPassthroughSQL(ctx, subDB)
	if err != nil {
		return nil, err
	}
	// Query active schedulable account-group memberships.
	accountsByGroup := map[int64][]OHLaoGroupEconomicsAccount{}
	mRows, err := subDB.QueryContext(ctx, `
		select ag.group_id, a.id, coalesce(a.name, ''), coalesce(a.type, ''),
		       coalesce(a.priority, 100), coalesce(ag.priority, a.priority, 100),
		       coalesce(a.rate_multiplier, 0),
		       coalesce(a.credentials->>'base_url', ''),
		       coalesce(a.credentials->'model_mapping','{}'::jsonb)::text,
               `+passthroughSQL+`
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
		return nil, translateSub2DBError(err)
	}
	for mRows.Next() {
		var gid int64
		var acc OHLaoGroupEconomicsAccount
		var baseURL, rawMapping string
		var unrestricted bool
		if err := mRows.Scan(&gid, &acc.AccountID, &acc.AccountName, &acc.AccountType, &acc.Priority, &acc.GroupPriority, &acc.RateMultiplier, &baseURL, &rawMapping, &unrestricted); err != nil {
			mRows.Close()
			return nil, err
		}
		acc.mapping = decodeSupplyMapping(rawMapping, unrestricted)
		acc.ModelMappingCount = len(acc.mapping)
		acc.ProviderHost = providerHostFromURL(baseURL, "")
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
		return nil, translateSub2DBError(err)
	}
	eligibleStandby := map[int64]ohlaoAccountKeyBaseline{}
	eligibleRows, err := subDB.QueryContext(ctx, `select a.id,coalesce(a.credentials->'model_mapping','{}'::jsonb)::text,`+passthroughSQL+` from accounts a
 where deleted_at is null and status='active' and schedulable=true and type='apikey'
		and (temp_unschedulable_until is null or temp_unschedulable_until<=now())
		and (rate_limit_reset_at is null or rate_limit_reset_at<=now())
		and (overload_until is null or overload_until<=now())`)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	eligibleIDs := map[int64]supplyMapping{}
	for eligibleRows.Next() {
		var id int64
		var raw string
		var unrestricted bool
		if err := eligibleRows.Scan(&id, &raw, &unrestricted); err != nil {
			eligibleRows.Close()
			return nil, err
		}
		eligibleIDs[id] = decodeSupplyMapping(raw, unrestricted)
	}
	if err := eligibleRows.Err(); err != nil {
		eligibleRows.Close()
		return nil, err
	}
	eligibleRows.Close()
	for _, a := range candidateAccounts {
		if _, ok := eligibleIDs[a.Baseline.ID]; ok {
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

		price := evaluateSupplyPrice(g.SellRate, policy.SellerDiscountFactorPct, ct, overrides, history, g.ID, overrideReason)
		netSell := roundAutoPricingFloat(price.defaultNet)
		accs := accountsByGroup[g.ID]
		if accs == nil {
			accs = []OHLaoGroupEconomicsAccount{}
		}
		// Skip empty/test shell groups that have no active accounts, no explicit supply contract, and no recent 7d traffic.
		if len(accs) == 0 && !hasContract && !groupHasRecentUsage(ctx, subDB, g.ID) {
			continue
		}
		coverage := newSupplyCoverage(parseJSONStringSlice(ct.RequiredModelsJSON), demand[g.ID], g.Allowlist).count(accs, 0, minProviders)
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

		// Detect priority inversion: a significantly cheaper account shares or sits behind a costlier one.
		// Respect operator-locked group ordering and allow same-tier accounts to tie for round-robin balancing.
		priorityOrderLocked := hasContract && ct.PriorityOrderLocked
		priorityInverted := false
		if !priorityOrderLocked {
			for i := 0; i < len(accs); i++ {
				for j := i + 1; j < len(accs); j++ {
					a, b := accs[i], accs[j]
					if isGroupCostSignificantlyCheaper(a.EffectiveCost, b.EffectiveCost) && a.GroupPriority >= b.GroupPriority {
						priorityInverted = true
					}
					if isGroupCostSignificantlyCheaper(b.EffectiveCost, a.EffectiveCost) && b.GroupPriority >= a.GroupPriority {
						priorityInverted = true
					}
				}
			}
		}

		// Detect "cost drag" outlier account: removing the single most expensive account still keeps >= minProviders
		// and lifts worstNetMarginPct by >= 8 percentage points.
		// Exempt intentional non-loss fallback backups strictly isolated at a lower priority behind all cheaper primaries.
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
			dragAcc := accs[mostExpIdx]
			isLowPrioNonLossFallback := dragAcc.NetMarginPct >= 0
			if isLowPrioNonLossFallback {
				hasStrictlyCheaper := false
				for i, other := range accs {
					if i == mostExpIdx {
						continue
					}
					if isGroupCostSignificantlyCheaper(other.EffectiveCost, dragAcc.EffectiveCost) {
						hasStrictlyCheaper = true
						if other.GroupPriority >= dragAcc.GroupPriority {
							isLowPrioNonLossFallback = false
							break
						}
					}
				}
				if !hasStrictlyCheaper {
					isLowPrioNonLossFallback = false
				}
			}
			if !isLowPrioNonLossFallback {
				remaining := coverage.count(accs, dragAcc.AccountID, minProviders)
				remMaxCost := 0.0
				for i, a := range accs {
					if i == mostExpIdx {
						continue
					}

					if remMaxCost == 0 || a.EffectiveCost > remMaxCost {
						remMaxCost = a.EffectiveCost
					}
				}
				if remaining.Minimum >= minProviders && len(accs)-1 >= ct.MinAvailable && netSell > 0 {
					newMarginPct := math.Round(((netSell-remMaxCost)/netSell)*1000) / 10
					if newMarginPct-worstNetMarginPct >= 8.0 {
						costDragID = dragAcc.AccountID
						costDragName = dragAcc.AccountName
						costDragImproved = newMarginPct
					}
				}
			}
		}

		// Find cross-provider standby/eligible candidates from upstream key snapshots.
		var reviews []OHLaoStandbyCandidate
		standbyCandidates := make([]OHLaoStandbyCandidate, 0)
		for _, snap := range keySnapshots {
			if snap.EffectiveRatio <= 0 || !strings.EqualFold(snap.InferredPlatform, g.Platform) ||
				snap.HealthFlag == "disabled" || snap.HealthFlag == "removed" ||
				(!snap.UnlimitedQuota && snap.RemainQuota <= 0) || snap.LastSeenAt.Before(time.Now().Add(-15*time.Minute)) {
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
				provider := providerHostFromURL(a.BaseURL, "")
				if ch, ok := channelMetaByHost[provider]; ok {
					provider = providerHostFromURL(ch.SiteURL, "apikey")
				}
				if provider == "" || providers[provider] {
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
				if !coverage.covers(eligibleIDs[aid]) {
					continue
				}
				linkedAccID = aid
				break
			}
			if linkedAccID == 0 {
				continue
			}
			candidate := OHLaoStandbyCandidate{
				ChannelID:       snap.ChannelID,
				ChannelName:     snap.ChannelName,
				UpstreamKeyID:   snap.UpstreamKeyID,
				KeyName:         snap.KeyName,
				UpstreamGroup:   snap.UpstreamGroup,
				EffectiveRatio:  snap.EffectiveRatio,
				ProjectedMargin: supplyMargin(price.selectedNet, snap.EffectiveRatio), DefaultMargin: supplyMargin(price.defaultNet, snap.EffectiveRatio), ConservativeMargin: price.margin(snap.EffectiveRatio),
				StandbyApproved: (snap.StandbyApproved || explicitForGroup) && snap.ChannelBalance != nil && *snap.ChannelBalance > 0 && (!hasContract || ct.StandbyAutoPromote),
				LinkedAccountID: linkedAccID,
				CapabilityTags:  snapTags,
			}
			if !price.admit(snap.EffectiveRatio, minMarginPct) {
				candidate.StandbyApproved = false
				candidate.Review = price.Reason
				if candidate.Review == "" {
					candidate.Review = "保守毛利低于准入线"
				}
				if len(reviews) < 5 {
					reviews = append(reviews, candidate)
				}
				continue
			}
			standbyCandidates = append(standbyCandidates, candidate)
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
		singleProvider := coverage.Minimum < minProviders
		if coverage.Pending {
			issues = append(issues, "覆盖待核，无法确认的来源未计入")
		}
		if len(coverage.Missing) > 0 {
			issues = append(issues, "缺备用模型："+strings.Join(coverage.Missing, "、"))
		}
		if price.Reason != "" {
			issues = append(issues, price.Reason)
		} else if len(accs) > 0 && !price.admit(maxCost, minMarginPct) {
			issues = append(issues, "保守毛利低于准入线，请复核专属价")
		}
		if len(issues) > 0 {
			healthLevel = "warning"
		}
		if len(accs) == 0 {
			issues = append(issues, "无可用活跃账号")
			healthLevel = "critical"
		} else {
			if worstNetMarginPct < minMarginPct {
				issues = append(issues, fmt.Sprintf("最坏净毛利 %.1f%% 低于红线 %.1f%%", worstNetMarginPct, minMarginPct))
				healthLevel = "critical"
			}
			if singleProvider {
				issues = append(issues, fmt.Sprintf("独立上游不足（%d/%d 家）", coverage.Minimum, minProviders))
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
			GroupID:           g.ID,
			GroupName:         g.Name,
			Platform:          g.Platform,
			SellRate:          roundAutoPricingFloat(g.SellRate),
			NetSellRate:       netSell,
			MinCost:           roundAutoPricingFloat(minCost),
			MaxCost:           roundAutoPricingFloat(maxCost),
			WorstSpread:       worstSpread,
			WorstNetMarginPct: worstNetMarginPct,
			ActiveAccounts:    len(accs),
			UniqueProviders:   coverage.Minimum, Coverage: coverage, Pricing: price, MinMargin: minMarginPct, ConservativeMargin: price.margin(maxCost), ReviewCandidates: reviews,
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
			PriorityOrderLocked:    priorityOrderLocked,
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
// customer sample hints -> group matrix diagnostics -> T0 stop-loss/priority rebalance -> T1 standby promotion.
// All slow upstream HTTP reads run outside autopilotMutationMu so manual actions never stall behind periodic scans.
func RunOHLaoAutopilotCycle(ctx context.Context, d *Deps, trigger string) (ohlaoAutopilotRunResult, error) {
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

	// 1. Official provider status guard check (read-only external HTTP, outside mutation lock).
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

	// Pre-collect real-pricing + rate-monitor snapshots outside the mutation lock so user clicks never block on upstream HTTP.
	var prefetchedRealPricing *ohlaoRealModelPricingSnapshot
	var prefetchedRateItems []ohlaoRateMonitorItem
	if policy.RealCostBreakerEnabled && d.Channels != nil {
		defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
		rates := ohlaoRealPricingExchangeRates{
			DefaultQuotaCNYRate: defaultQuotaCNY,
			LocalQuotaCNYRate:   localQuotaCNY,
			OfficialUSDCNYRate:  officialUSDCNY,
		}
		if snap, snapErr := buildOHLaoRealModelPricingSnapshot(ctx, d, nil, rates, false); snapErr == nil && snap.Sub2APIConnected {
			snapCopy := snap
			prefetchedRealPricing = &snapCopy
			if accounts, accErr := loadOHLaoAccountKeyBaselines(ctx, subDB); accErr == nil {
				if exempt, exErr := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB); exErr == nil {
					markOHLaoRateGuardExemptions(accounts, exempt)
				}
				if channels, chErr := d.Channels.ForInstance("main").ListMonitorEnabled(); chErr == nil {
					prefetchedRateItems, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
				}
			}
		}
	}

	// Enter mutation critical section only after all slow upstream HTTP fetches finish.
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()

	// Reload policy under lock in case user changed mode during HTTP fetch.
	policy = loadOHLaoAutopilotPolicy(ctx, d.DB)
	res.Mode = policy.Mode
	if expired, expErr := expireStaleAutopilotActions(ctx, d.DB, now); expErr != nil {
		res.Notes = append(res.Notes, "清理过期待办失败："+expErr.Error())
	} else if expired > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("已归档 %d 条超过 24 小时未更新的旧待办", expired))
	}

	writer := newSub2APIWriter()
	canWrite := !sub2api.WriteDisabled() && autopilotNetPolicyActive(policy)

	// Customer sample hints remain advisory even when other automation is enabled.
	if policy.RealCostBreakerEnabled {
		tripped, pendingCnt := runRealCostSurgeBreakerWithPrefetch(ctx, d, subDB, writer, policy, canWrite, prefetchedRealPricing, prefetchedRateItems)
		res.RealCostTripped = tripped
		res.AutoAppliedCount += tripped
		res.PendingCreated += pendingCnt
	}

	// 3. Build live Profit & Redundancy Matrix.
	matrix, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy)
	if err != nil {
		return res, err
	}

	activeMatrixDedupKeys := make(map[string]bool)
	activeMatrixGroupTags := make(map[int64][]string, len(matrix))

	for _, row := range matrix {
		activeMatrixGroupTags[row.GroupID] = row.CapabilityTags
		locked := row.OperatorLockedUntil != nil && row.OperatorLockedUntil.After(now)

		// 2a. Priority inversion detection & T0 auto-rebalance (1 grouped action per group, preserving same-cost tiers).
		if row.PriorityInverted && !row.PriorityOrderLocked && len(row.Accounts) >= 2 {
			plan := buildGroupPriorityRebalancePlan(row.Accounts)
			if len(plan.Changed) > 0 {
				dedupKey := fmt.Sprintf("priority_inverted_group:%d", row.GroupID)
				payloadBytes, _ := json.Marshal(map[string]any{
					"op":       "rebalance_group_priority",
					"scope":    "group",
					"group_id": row.GroupID,
					"items":    plan.Changed,
				})
				beforeMap := map[string]any{"scope": "group", "priorities": plan.BeforeByID}
				afterMap := map[string]any{"scope": "group", "priorities": plan.TargetByID}
				beforeBytes, _ := json.Marshal(beforeMap)
				afterBytes, _ := json.Marshal(afterMap)
				if canWrite && policy.AutoRebalancePriority && !locked {
					if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
						res.BlastRadiusTripped = true
						dispatchBlastRadiusBreakerAlert(ctx, d, policy)
					} else if reservationID, err := reserveAutopilotMutation(ctx, d.DB, plan.Cheapest.AccountID, row.GroupID, "rebalance_group_priority", beforeMap); err != nil {
						res.BlastRadiusTripped = true
					} else {
						allApplied := true
						appliedAny := false
						var applyErr error
						for i, item := range plan.Changed {
							if pErr := setAutopilotGroupPriority(ctx, writer, item.AccountID, row.GroupID, item.TargetPriority, "autopilot group priority rebalance"); pErr != nil {
								allApplied = false
								applyErr = pErr
								if i == 0 {
									appliedAny = false
								}
								break
							}
							appliedAny = true
						}
						if allApplied {
							t := time.Now()
							_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
								ID:                reservationID,
								DedupKey:          dedupKey,
								Kind:              autopilotKindPriorityInverted,
								Severity:          notify.SeverityP2,
								Status:            autopilotStatusAutoApplied,
								Title:             fmt.Sprintf("已自动按成本重排优先级：%s（%s 等 %d 号）", row.GroupName, emptyAsDash(plan.Cheapest.AccountName), len(plan.Changed)),
								Summary:           fmt.Sprintf("已按折后成本分梯队整组重排（同成本并列轮询）：%s。", plan.Preview),
								DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
								AccountID:         plan.Cheapest.AccountID,
								AccountName:       plan.Cheapest.AccountName,
								GroupID:           row.GroupID,
								GroupName:         row.GroupName,
								ActionPayloadJSON: string(payloadBytes),
								BeforeJSON:        string(beforeBytes),
								AfterJSON:         string(afterBytes),
								CanRollback:       true,
								AppliedAt:         &t,
							})
							res.AutoAppliedCount++
						} else if !appliedAny {
							failSummary := "自动重排组内优先级首项失败，未产生部分写入"
							if applyErr != nil {
								failSummary += "：" + applyErr.Error()
							}
							_ = d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
								Where("id = ? AND status = ?", reservationID, "applying").
								Updates(map[string]any{
									"status":     autopilotStatusFailed,
									"summary":    failSummary,
									"updated_at": time.Now(),
								}).Error
						}
					}
				} else {
					activeMatrixDedupKeys[dedupKey] = true
					if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						DedupKey:          dedupKey,
						Kind:              autopilotKindPriorityInverted,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusPending,
						Title:             fmt.Sprintf("优先级倒挂：%s 按成本重排组内优先级（%s 等 %d 号）", row.GroupName, emptyAsDash(plan.Cheapest.AccountName), len(plan.Changed)),
						Summary:           fmt.Sprintf("最便宜主力 %s（%.4fx）未处于最高优先梯队；建议整组按成本分梯队重排（同成本并列轮询）：%s。", emptyAsDash(plan.Cheapest.AccountName), plan.Cheapest.EffectiveCost, plan.Preview),
						DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						AccountID:         plan.Cheapest.AccountID,
						AccountName:       plan.Cheapest.AccountName,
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

		// 2b. Cost-drag outlier account suggestion (e.g. removing 0.08 outlier from 0.085 group).
		if row.CostDragAccountID > 0 {
			dedupKey := fmt.Sprintf("cost_drag:%d:%d", row.GroupID, row.CostDragAccountID)
			activeMatrixDedupKeys[dedupKey] = true
			payloadBytes, _ := json.Marshal(map[string]any{
				"op":         "remove_from_group",
				"account_id": row.CostDragAccountID,
				"group_id":   row.GroupID,
			})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          dedupKey,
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
			if canWrite && policy.Mode == autopilotModeFull && policy.AutoStandbyPromoteEnabled && !locked && bestStandby != nil &&
				confirmStandby(ctx, d.DB, subDB, row.GroupID, bestStandby.LinkedAccountID, bestStandby.ChannelID, bestStandby.UpstreamKeyID, true) {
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
			// Only push actionable standby promotion or P0 zero-account outage into the Change Inbox.
			// Routine single-provider groups without any standby remain visible in KPI & Group Health Matrix.
			var actionableStandby *OHLaoStandbyCandidate
			for i := range row.StandbyCandidates {
				if row.StandbyCandidates[i].LinkedAccountID > 0 {
					actionableStandby = &row.StandbyCandidates[i]
					break
				}
			}
			if !promoted && (row.ActiveAccounts == 0 || actionableStandby != nil) {
				dedupKey := fmt.Sprintf("single_provider:%d", row.GroupID)
				activeMatrixDedupKeys[dedupKey] = true
				sev := notify.SeverityP1
				title := fmt.Sprintf("单点上游风险：%s 仅剩 %d/%d 家厂商", row.GroupName, row.UniqueProviders, row.MinUniqueProviders)
				nextHint := "暂无已入库合规备胎，请在上游渠道新增可用号源"
				payload := map[string]any{"op": "single_provider_alert", "group_id": row.GroupID}
				deepLink := "/channels/key-hub"
				if row.ActiveAccounts == 0 {
					sev = notify.SeverityP0
					title = fmt.Sprintf("分组断流风险：%s 当前无可用活跃账号", row.GroupName)
				}
				var choice OHLaoStandbyCandidate
				if actionableStandby != nil {
					choice = *actionableStandby
					nextHint = fmt.Sprintf("推荐备胎：%s · %s（折后 %.4fx，预计净毛利 %.1f%%）", actionableStandby.ChannelName, actionableStandby.UpstreamGroup, actionableStandby.EffectiveRatio, actionableStandby.ProjectedMargin)
					payload = map[string]any{"op": "promote_standby", "account_id": actionableStandby.LinkedAccountID, "group_id": row.GroupID}
					deepLink = fmt.Sprintf("/autopilot?group_id=%d", row.GroupID)
				}
				payloadBytes, _ := json.Marshal(payload)
				if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
					DedupKey: dedupKey,
					Kind:     autopilotKindSingleProviderRisk,
					Severity: sev,
					Status:   autopilotStatusPending,
					Title:    title,
					Summary:  nextHint, AccountID: choice.LinkedAccountID, ChannelID: choice.ChannelID, UpstreamKeyID: choice.UpstreamKeyID,
					DeepLink:          deepLink,
					GroupID:           row.GroupID,
					GroupName:         row.GroupName,
					ActionPayloadJSON: string(payloadBytes),
				}); created {
					res.PendingCreated++
					if d.Dispatcher != nil {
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
			dedupKey := fmt.Sprintf("model_drift:%d", row.GroupID)
			activeMatrixDedupKeys[dedupKey] = true
			payloadBytes, _ := json.Marshal(map[string]any{"op": "sync_group_models", "group_id": row.GroupID})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          dedupKey,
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

	if cleared, recErr := reconcileStalePatrolPendingActions(ctx, d.DB, now, activeMatrixDedupKeys, activeMatrixGroupTags); recErr != nil {
		res.Notes = append(res.Notes, "自动结案失效待办失败："+recErr.Error())
	} else if cleared > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("已自动结案 %d 条条件已消除或升级合并的旧待办", cleared))
	}
	if policy.RealCostBreakerEnabled {
		if noiseResolved, noiseErr := resolveNoiseSampleCostHints(ctx, d.DB, now); noiseErr != nil {
			res.Notes = append(res.Notes, "清理微额样本噪声失败："+noiseErr.Error())
		} else if noiseResolved > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("已自动过滤 %d 条低于最小金额门槛的微额样本提示", noiseResolved))
		}
	}

	if trigger != "" {
		res.Notes = append(res.Notes, fmt.Sprintf("触发来源：%s，扫描 %d 个活跃分组", trigger, len(matrix)))
	}
	return res, nil
}

// runRealCostSurgeBreaker retains its legacy entry point for the sample-hint scanner.
func runRealCostSurgeBreaker(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	w sub2api.Writer,
	policy OHLaoAutopilotPolicy,
	canWrite bool,
) (trippedCount int, pendingCount int) {
	return runRealCostSurgeBreakerWithPrefetch(ctx, d, subDB, w, policy, canWrite, nil, nil)
}

func runRealCostSurgeBreakerWithPrefetch(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	_ sub2api.Writer,
	policy OHLaoAutopilotPolicy,
	_ bool,
	prefetchedSnap *ohlaoRealModelPricingSnapshot,
	prefetchedItems []ohlaoRateMonitorItem,
) (trippedCount int, pendingCount int) {
	if d == nil || d.DB == nil || d.Channels == nil || subDB == nil {
		return 0, 0
	}
	defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
	var snap ohlaoRealModelPricingSnapshot
	if prefetchedSnap != nil {
		snap = *prefetchedSnap
	} else {
		rates := ohlaoRealPricingExchangeRates{
			DefaultQuotaCNYRate: defaultQuotaCNY,
			LocalQuotaCNYRate:   localQuotaCNY,
			OfficialUSDCNYRate:  officialUSDCNY,
		}
		loaded, err := buildOHLaoRealModelPricingSnapshot(ctx, d, nil, rates, false)
		if err != nil || !loaded.Sub2APIConnected {
			return 0, 0
		}
		snap = loaded
	}

	items := prefetchedItems
	if items == nil {
		accounts, err := loadOHLaoAccountKeyBaselines(ctx, subDB)
		if err != nil {
			return 0, 0
		}
		exempt, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
		if err != nil {
			return 0, 0
		}
		markOHLaoRateGuardExemptions(accounts, exempt)
		channels, err := d.Channels.ForInstance("main").ListMonitorEnabled()
		if err != nil {
			return 0, 0
		}
		items, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
	}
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
			key := fmt.Sprintf("%d:%s", ch.ChannelID, strings.ToLower(strings.TrimSpace(grp.GroupName)))
			for _, sample := range grp.CustomerSamples {
				if sample.Requests < policy.RealCostMinSamples || sample.LatestAt.IsZero() {
					continue
				}
				gm, ok := groupMeta[sample.GroupID]
				if !ok {
					continue
				}
				accountName := ""
				for _, ks := range keySnapMap[key] {
					if ks.UpstreamKeyID == sample.UpstreamKeyID && containsAutopilotID(parseJSONInt64Slice(ks.LinkedAccountIDsJSON), sample.AccountID) && containsAutopilotID(parseJSONInt64Slice(ks.LinkedGroupIDsJSON), sample.GroupID) {
						accountName = ks.KeyName
						break
					}
				}
				if accountName == "" || localQuotaCNY <= 0 || ch.EffectiveQuotaCNYRate <= 0 {
					continue
				}
				hint := sampleCostHint(sample, storage.Channel{ID: ch.ChannelID, Name: ch.ChannelName}, accountName, gm.Name, grp.GroupName, ch.EffectiveQuotaCNYRate, localQuotaCNY, policy)
				effectiveKind := ""
				if hint != nil {
					effectiveKind = hint.Kind
				}
				if created, err := persistSampleCostHint(ctx, d.DB, ch.ChannelID, sample, effectiveKind, hint); err == nil && created {
					pendingCount++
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
			ID          int64
			Name        string
			Platform    string
			SellRate    float64
			Description string
			HasActive   bool
		}
		groupsByID := map[int64]gInfo{}
		prices := map[int64]supplyPricing{}
		margins := map[int64]float64{}
		groupsByPlatform := map[string][]gInfo{}
		if subDB, err := openSub2DB(ctx); err == nil {
			if rows, qErr := subDB.QueryContext(ctx, `
				select g.id, coalesce(g.name,''), coalesce(g.platform,''), coalesce(g.rate_multiplier,0), coalesce(g.description,''),
				       exists (
				         select 1
				         from account_groups ag
				         join accounts a on a.id = ag.account_id
				         where ag.group_id = g.id
				           and a.deleted_at is null
				           and a.status = 'active'
				           and a.schedulable = true
				       ) as has_active
				from groups g
				where g.deleted_at is null and g.status = 'active' and g.rate_multiplier > 0.015
			`); qErr == nil {
				for rows.Next() {
					var g gInfo
					if rows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate, &g.Description, &g.HasActive) == nil {
						groupsByID[g.ID] = g
						if g.HasActive {
							p := strings.ToLower(strings.TrimSpace(g.Platform))
							groupsByPlatform[p] = append(groupsByPlatform[p], g)
						}
					}
				}
				rows.Close()
				prices, margins = loadSupplyPriceBook(ctx, d.DB, subDB, policy)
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
								if rc.OldRatio > 0 && rc.NewRatio > rc.OldRatio {
									payload, _ := json.Marshal(map[string]any{"op": "price_hint", "old_ratio": rc.OldRatio, "new_ratio": rc.NewRatio})
									_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
										DedupKey: fmt.Sprintf("price_increase:%d:%d:%d", ch.ID, ks.UpstreamKeyID, gid), Kind: autopilotKindPriceIncrease, Severity: notify.SeverityP1, Status: autopilotStatusPending,
										Title:     fmt.Sprintf("上游报价上涨：%s · %s", ch.Name, rc.GroupName),
										Summary:   fmt.Sprintf("上游报价由 %.4fx 调至 %.4fx（+%.1f%%），影响 [%s]。涨价与客户样本毛利分别判断，仅提示，未更改售价或路由。", rc.OldRatio, rc.NewRatio, (rc.NewRatio/rc.OldRatio-1)*100, gm.Name),
										ChannelID: ch.ID, ChannelName: ch.Name, UpstreamKeyID: ks.UpstreamKeyID, UpstreamGroupID: rc.GroupID, GroupID: gid, GroupName: gm.Name,
										DeepLink: fmt.Sprintf("/channels/pricing?channel_id=%d", ch.ID), ActionPayloadJSON: string(payload),
									})
								}
								marginPct := math.Round(((netSell-effNew)/netSell)*1000) / 10
								tag := "正常"
								if effNew > netSell {
									tag = "预计亏损"
									assessment.Severity = notify.SeverityP0
								} else if marginPct < policy.MinNetMarginPct {
									tag = "预计低毛利"
									if assessment.Severity == "" {
										assessment.Severity = notify.SeverityP1
									}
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
				upTags := inferCapabilityTags(rc.GroupName, "")
				isNewGroup := event == storage.EventRateAdded
				var reusableKeyCount int64
				if d.DB != nil {
					_ = d.DB.WithContext(ctx).Model(&storage.OHLaoUpstreamKeySnapshot{}).
						Where("channel_id = ? AND lower(trim(upstream_group)) = ? AND upstream_status = 1 AND missing_streak = 0 AND (unlimited_quota = ? OR remain_quota > 0)", ch.ID, gKey, true).
						Count(&reusableKeyCount).Error
				}
				hasReusableKey := reusableKeyCount > 0
				for _, gm := range groupsByPlatform[plat] {
					if !capabilityTagsCompatible(inferCapabilityTags(gm.Name, gm.Description), upTags) {
						continue
					}
					price, ok := prices[gm.ID]
					if !ok || !price.admit(effNew, math.Max(margins[gm.ID], policy.ArbitrageMinSavingsPct)) {
						continue
					}
					marginPct := supplyMargin(price.conservativeNet, effNew)
					assessment.Arbitrage = true
					if assessment.Severity == "" {
						assessment.Severity = notify.SeverityP1
					}
					reusableHint := ""
					if hasReusableKey {
						reusableHint = " · 已有可用 Key 可核准入冷备"
					}
					assessment.SummaryLines = append(assessment.SummaryLines,
						fmt.Sprintf("套利机会：%s 折后 %.4fx，对接 [%s](%.4fx) 预计净毛利 %.1f%%%s", rc.GroupName, effNew, gm.Name, price.ConservativeRate, marginPct, reusableHint))
					assessment.ActionHint = "请点击待办直达「准入与货源」核对模型并确认入冷备"
					payloadBytes, _ := json.Marshal(map[string]any{
						"op":              "arbitrage_review",
						"channel_id":      ch.ID,
						"upstream_group":  rc.GroupName,
						"effective_ratio": effNew,
						"target_group_id": gm.ID,
						"is_new_group":    isNewGroup,
						"reusable_key":    hasReusableKey,
					})
					titlePrefix := "低价套利机会"
					if isNewGroup {
						titlePrefix = "发现新增低价分组"
					}
					_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						DedupKey:          fmt.Sprintf("arbitrage:%d:%s:%d", ch.ID, gKey, gm.ID),
						Kind:              autopilotKindArbitrage,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusPending,
						Title:             fmt.Sprintf("%s：%s·%s (折后 %.4fx)", titlePrefix, ch.Name, rc.GroupName, effNew),
						Summary:           fmt.Sprintf("适配我方 [%s]（售价 %.4fx），预计净毛利 %.1f%%%s，请核对货源与备用账号。", gm.Name, price.ConservativeRate, marginPct, reusableHint),
						DeepLink:          fmt.Sprintf("/autopilot?tab=matrix&group_id=%d&supply_open=1&supply_q=%s", gm.ID, url.QueryEscape(rc.GroupName)),
						ChannelID:         ch.ID,
						ChannelName:       ch.Name,
						GroupID:           gm.ID,
						GroupName:         gm.Name,
						ActionPayloadJSON: string(payloadBytes),
					})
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
	fmt.Fprintf(&b, "运行模式：%s | 低毛利提示线：%.1f%%（策略估算的卖方折损预留 %.1f%%）\n", policy.Mode, policy.MinNetMarginPct, policy.SellerDiscountFactorPct)
	fmt.Fprintf(&b, "自动执行动作：%d 次（摘除/回写成本/提权/补位；客户样本毛利与涨价仅提示）\n", autoCount)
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
	rgEnabled := rateGuardWriteEnabled(policy)
	policy.RateGuardEnabled = &rgEnabled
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
		Where("status IN ?", []string{autopilotStatusPending, "applying"}).
		Order("case when status = 'applying' then 0 else 1 end asc, case severity when 'p0' then 0 when 'p1' then 1 else 2 end asc, updated_at desc, id desc").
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
		Where("status IN ?", []string{autopilotStatusResolved, autopilotStatusAutoApplied, autopilotStatusApplied, autopilotStatusRolledBack, autopilotStatusDismissed, autopilotStatusExpired, autopilotStatusFailed, "applying"}).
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
	rgEnabled := rateGuardWriteEnabled(saved)
	saved.RateGuardEnabled = &rgEnabled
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
		GroupName           string   `json:"group_name"`
		Platform            string   `json:"platform"`
		CapabilityTags      []string `json:"capability_tags"`
		PriceMode           *string  `json:"price_mode"`
		ManualSellRate      *float64 `json:"manual_sell_rate"`
		RequiredModels      []string `json:"required_models"`
		MinAvailable        int      `json:"min_available"`
		MinUniqueProviders  int      `json:"min_unique_providers"`
		MinNetMarginPct     *float64 `json:"min_net_margin_pct"`
		HourlyLossCapUSD    *float64 `json:"hourly_loss_cap_usd"`
		StandbyAutoPromote  *bool    `json:"standby_auto_promote"`
		PriorityOrderLocked *bool    `json:"priority_order_locked"`
		LockMinutes         *int     `json:"lock_minutes"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.HourlyLossCapUSD != nil && *in.HourlyLossCapUSD > 0 {
		fail(c, http.StatusBadRequest, errors.New("小时亏损额度尚未接入实扣账本，不能保存为生效保护"))
		return
	}
	var existing storage.OHLaoGroupSupplyContract
	loadErr := d.DB.WithContext(c.Request.Context()).First(&existing, gid).Error
	if loadErr != nil && !errors.Is(loadErr, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, loadErr)
		return
	}
	hasExisting := loadErr == nil
	mode, manual := existing.PriceMode, existing.ManualSellRate
	if mode == "" {
		mode = "minimum"
	}
	if in.PriceMode != nil {
		mode = *in.PriceMode
	}
	if in.ManualSellRate != nil {
		manual = *in.ManualSellRate
	}
	if (mode != "minimum" && mode != "default" && mode != "manual") || manual < 0 || (mode == "manual" && manual <= 0) {
		fail(c, http.StatusBadRequest, errors.New("售价策略无效或缺少正数保底售价"))
		return
	}

	groupName := strings.TrimSpace(in.GroupName)
	if groupName == "" && hasExisting {
		groupName = existing.GroupName
	}
	platform := strings.TrimSpace(in.Platform)
	if platform == "" && hasExisting {
		platform = existing.Platform
	}
	minAvailable := in.MinAvailable
	if minAvailable < 1 {
		if hasExisting && existing.MinAvailable >= 1 {
			minAvailable = existing.MinAvailable
		} else {
			minAvailable = 2
		}
	}
	minUniqueProviders := in.MinUniqueProviders
	if minUniqueProviders < 1 {
		if hasExisting && existing.MinUniqueProviders >= 1 {
			minUniqueProviders = existing.MinUniqueProviders
		} else {
			minUniqueProviders = 2
		}
	}
	tagsJSON := "[]"
	if in.CapabilityTags != nil {
		if raw, mErr := json.Marshal(in.CapabilityTags); mErr == nil {
			tagsJSON = string(raw)
		}
	} else if hasExisting && strings.TrimSpace(existing.CapabilityTagsJSON) != "" {
		tagsJSON = existing.CapabilityTagsJSON
	}
	modelsJSON := "[]"
	if in.RequiredModels != nil {
		if raw, mErr := json.Marshal(in.RequiredModels); mErr == nil {
			modelsJSON = string(raw)
		}
	} else if hasExisting && strings.TrimSpace(existing.RequiredModelsJSON) != "" {
		modelsJSON = existing.RequiredModelsJSON
	}
	minNetMarginPct := in.MinNetMarginPct
	if minNetMarginPct == nil && hasExisting {
		minNetMarginPct = existing.MinNetMarginPct
	}
	standbyAutoPromote := false
	if in.StandbyAutoPromote != nil {
		standbyAutoPromote = *in.StandbyAutoPromote
	} else if hasExisting {
		standbyAutoPromote = existing.StandbyAutoPromote
	}
	priorityOrderLocked := false
	if in.PriorityOrderLocked != nil {
		priorityOrderLocked = *in.PriorityOrderLocked
	} else if hasExisting {
		priorityOrderLocked = existing.PriorityOrderLocked
	}
	var lockUntil *time.Time
	if in.LockMinutes != nil {
		if *in.LockMinutes > 0 {
			t := time.Now().Add(time.Duration(*in.LockMinutes) * time.Minute)
			lockUntil = &t
		}
	} else if hasExisting {
		lockUntil = existing.OperatorLockedUntil
	}
	now := time.Now()
	rec := storage.OHLaoGroupSupplyContract{
		GroupID:            gid,
		GroupName:          groupName,
		Platform:           platform,
		CapabilityTagsJSON: tagsJSON,
		RequiredModelsJSON: modelsJSON, PriceMode: mode, ManualSellRate: manual,
		MinAvailable:        minAvailable,
		MinUniqueProviders:  minUniqueProviders,
		MinNetMarginPct:     minNetMarginPct,
		HourlyLossCapUSD:    in.HourlyLossCapUSD,
		StandbyAutoPromote:  standbyAutoPromote,
		PriorityOrderLocked: priorityOrderLocked,
		OperatorLockedUntil: lockUntil,
		UpdatedAt:           now,
	}
	if err := d.DB.WithContext(c.Request.Context()).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"group_name", "platform", "capability_tags_json", "required_models_json", "price_mode", "manual_sell_rate",
			"min_available", "min_unique_providers", "min_net_margin_pct",
			"hourly_loss_cap_usd", "standby_auto_promote", "priority_order_locked", "operator_locked_until", "updated_at",
		}),
	}).Create(&rec).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if rec.PriorityOrderLocked {
		_ = d.DB.WithContext(c.Request.Context()).Model(&storage.OHLaoAutopilotAction{}).
			Where("status = ? AND kind = ? AND group_id = ?", autopilotStatusPending, autopilotKindPriorityInverted, gid).
			Updates(map[string]any{
				"status":     autopilotStatusResolved,
				"after_json": `{"reason":"priority_order_locked"}`,
				"updated_at": now,
			}).Error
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
	if act.Kind == autopilotKindRealCostSurge || op == "cost_hint" || op == "price_hint" || op == "single_provider_alert" || op == "arbitrage_review" {
		fail(c, http.StatusConflict, errors.New("该记录仅作提示，不执行账号或分组变更"))
		return
	}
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
	case "rebalance_group_priority":
		var groupPayload struct {
			GroupID int64                        `json:"group_id"`
			Items   []groupPriorityRebalanceItem `json:"items"`
		}
		if err := json.Unmarshal([]byte(act.ActionPayloadJSON), &groupPayload); err != nil || len(groupPayload.Items) == 0 {
			fail(c, http.StatusConflict, errors.New("整组重排明细缺失，请重新巡检"))
			return
		}
		gid := act.GroupID
		if gid <= 0 {
			gid = groupPayload.GroupID
		}
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforePrios := make(map[string]int64, len(groupPayload.Items))
		afterPrios := make(map[string]int64, len(groupPayload.Items))
		for _, item := range groupPayload.Items {
			var previous int64
			if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, item.AccountID, gid).Scan(&previous); err != nil {
				fail(c, http.StatusConflict, errors.New("组内账号关系已变化，请重新巡检"))
				return
			}
			key := strconv.FormatInt(item.AccountID, 10)
			beforePrios[key] = previous
			afterPrios[key] = item.TargetPriority
		}
		beforeData = map[string]any{"scope": "group", "priorities": beforePrios}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, beforeData); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		for _, item := range groupPayload.Items {
			if err := setAutopilotGroupPriority(ctx, writer, item.AccountID, gid, item.TargetPriority, "operator apply group priority rebalance"); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
		}
		afterData = map[string]any{"scope": "group", "priorities": afterPrios}
		act.CanRollback = true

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
		if !confirmStandby(ctx, d.DB, db, act.GroupID, act.AccountID, act.ChannelID, act.UpstreamKeyID, false) {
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
	writer := autopilotNewSub2Writer()

	db, err := autopilotOpenSub2DB(ctx)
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
	if op == "rebalance_group_priority" {
		afterPrios, okA := after["priorities"].(map[string]any)
		beforePrios, okB := before["priorities"].(map[string]any)
		if !okA || !okB || len(afterPrios) == 0 || len(beforePrios) == 0 || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("整组重排记录缺少原优先级快照，请核对后手动恢复"))
			return
		}
		for aidStr, rawTarget := range afterPrios {
			aid, pErr := strconv.ParseInt(aidStr, 10, 64)
			target, valid := rawTarget.(float64)
			var current int64
			if pErr != nil || !valid || db.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, aid, act.GroupID).Scan(&current) != nil || current != int64(target) {
				fail(c, http.StatusConflict, errors.New("当前组内优先级与本次整组重排结果不符，请核对后手动恢复"))
				return
			}
		}
	}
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

	var (
		rebalanceAIDs  []int64
		rebalanceVals  map[int64]int64
		setPriorityVal int64
		syncCostVal    float64
		syncCostWriter sub2api.ExtendedWriter
	)
	switch op {
	case "rebalance_group_priority":
		beforePrios, okB := before["priorities"].(map[string]any)
		if !okB || len(beforePrios) == 0 || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("整组重排记录缺少原优先级快照，请核对后手动恢复"))
			return
		}
		rebalanceAIDs = make([]int64, 0, len(beforePrios))
		rebalanceVals = make(map[int64]int64, len(beforePrios))
		for aidStr, rawPrev := range beforePrios {
			aid, pErr := strconv.ParseInt(aidStr, 10, 64)
			prev, valid := rawPrev.(float64)
			if pErr != nil || !valid {
				fail(c, http.StatusConflict, errors.New("整组重排快照格式异常，请核对后手动恢复"))
				return
			}
			rebalanceAIDs = append(rebalanceAIDs, aid)
			rebalanceVals[aid] = int64(prev)
		}
		sort.Slice(rebalanceAIDs, func(i, j int) bool { return rebalanceAIDs[i] < rebalanceAIDs[j] })
	case "set_priority":
		prev, valid := before["priority"].(float64)
		if !valid || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版动作缺少原组内优先级，请核对历史后手动恢复"))
			return
		}
		setPriorityVal = int64(prev)
	case "remove_from_group":
		if act.Kind == autopilotKindRealCostSurge && payload["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版暗涨熔断同时改写了未留原值的账号成本，请核对后手动恢复"))
			return
		}
	case "promote_standby", "disable_invalid_account":
	case "sync_account_cost":
		v, valid := before["rate_multiplier"].(float64)
		if !valid {
			fail(c, http.StatusConflict, errors.New("缺少原成本倍率，请核对后手动恢复"))
			return
		}
		extW, ok := writer.(sub2api.ExtendedWriter)
		if !ok {
			fail(c, http.StatusBadRequest, errors.New("当前写入器不支持回滚成本倍率"))
			return
		}
		syncCostVal = v
		syncCostWriter = extW
	default:
		fail(c, http.StatusBadRequest, errors.New("该动作类型暂不支持自动回滚"))
		return
	}

	if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, nil); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	switch op {
	case "rebalance_group_priority":
		for _, aid := range rebalanceAIDs {
			if err := setAutopilotGroupPriority(ctx, writer, aid, act.GroupID, rebalanceVals[aid], "operator rollback group priority rebalance"); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
		}

	case "set_priority":
		if err := setAutopilotGroupPriority(ctx, writer, act.AccountID, act.GroupID, setPriorityVal, "operator rollback group priority"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "remove_from_group":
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
		if _, err := syncCostWriter.SetAccountRateMultiplier(ctx, act.AccountID, syncCostVal, "operator rollback cost multiplier"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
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
	muteUntil := now.Add(autopilotDismissQuietDuration)
	if err := d.DB.WithContext(c.Request.Context()).
		Model(&storage.OHLaoAutopilotAction{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":          autopilotStatusDismissed,
			"dismissed_until": muteUntil,
			"updated_at":      now,
		}).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": id, "status": autopilotStatusDismissed}})
}

// ohlaoClearAutopilotActions 一键清理待办建议：把当前 pending 全部标记为 dismissed，
// 并设置静默期（默认 24 小时），避免下一轮巡检立即把同样的建议重新生成。
// 支持按 kind / severity 过滤，未传则清理全部待办；已执行/回滚/待核对的记录不受影响。
func ohlaoClearAutopilotActions(c *gin.Context, d *Deps) {
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	var in struct {
		Kind      string `json:"kind"`
		Severity  string `json:"severity"`
		MuteHours int    `json:"mute_hours"`
	}
	_ = c.ShouldBindJSON(&in)
	now := time.Now()
	muteUntil := now.Add(autopilotDismissQuietDuration)
	if in.MuteHours > 0 {
		hours := in.MuteHours
		if hours > 24*30 {
			hours = 24 * 30
		}
		muteUntil = now.Add(time.Duration(hours) * time.Hour)
	}
	q := d.DB.WithContext(c.Request.Context()).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ?", autopilotStatusPending)
	if kind := strings.TrimSpace(in.Kind); kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if sev := strings.ToLower(strings.TrimSpace(in.Severity)); sev != "" {
		q = q.Where("severity = ?", sev)
	}
	tx := q.Updates(map[string]any{
		"status":          autopilotStatusDismissed,
		"dismissed_until": muteUntil,
		"updated_at":      now,
	})
	if tx.Error != nil {
		fail(c, http.StatusInternalServerError, tx.Error)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"cleared":         tx.RowsAffected,
		"dismissed_until": muteUntil,
	}})
}

// expireStaleAutopilotActions 归档长时间没有被更新的 pending 建议。
// 这些建议往往条件已变化、也没有人处理，继续留在待办箱只会让队列越来越吵。
func expireStaleAutopilotActions(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	if db == nil {
		return 0, nil
	}
	res := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ? AND updated_at < ?", autopilotStatusPending, now.Add(-autopilotStalePendingDuration)).
		Updates(map[string]any{
			"status":     autopilotStatusExpired,
			"updated_at": now,
			"after_json": `{"reason":"stale_pending_expired"}`,
		})
	return res.RowsAffected, res.Error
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

// rateGuardWriteEnabled decouples automatic rate-guard removals/recoveries from
// the broader autopilot switch when explicitly configured, while preserving
// legacy behavior when RateGuardEnabled is nil.
func rateGuardWriteEnabled(p OHLaoAutopilotPolicy) bool {
	if p.RateGuardEnabled != nil {
		return *p.RateGuardEnabled
	}
	return autopilotNetPolicyActive(p)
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
