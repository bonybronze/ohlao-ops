package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
)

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
		AutoModelSyncEnabled:       false,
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
	// Legacy policy field: model mapping changes always require manual selection.
	out.AutoModelSyncEnabled = false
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

func isExcludedFreeAccountName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	return strings.HasPrefix(upper, "PACKET-FREE-") || strings.HasPrefix(upper, "FREE")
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
