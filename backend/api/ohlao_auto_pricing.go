package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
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

const (
	autoPricingActionNone            = "none"
	autoPricingActionRaise           = "raise"
	autoPricingActionRestoreBaseline = "restore_baseline"
	autoPricingActionManualApply     = "manual_apply"
	autoPricingActionManualRestore   = "manual_restore"

	autoPricingModeObserve = "observe"
	autoPricingModeApply   = "apply"
)

type AutoPricingGroupRule struct {
	GroupID              int64    `json:"group_id"`
	GroupName            string   `json:"group_name"`
	Enabled              *bool    `json:"enabled,omitempty"`
	MinAvailableAccounts *int     `json:"min_available_accounts,omitempty"`
	MarkupPercent        *float64 `json:"markup_percent,omitempty"`
	MinMargin            *float64 `json:"min_margin,omitempty"`
	MaxRateMultiplier    *float64 `json:"max_rate_multiplier,omitempty"`
	PinnedBaselineRate   *float64 `json:"pinned_baseline_rate,omitempty"`
}

type AutoPricingPolicy struct {
	Enabled              bool                   `json:"enabled"`
	Mode                 string                 `json:"mode"`
	MinAvailableAccounts int                    `json:"min_available_accounts"`
	MarkupPercent        float64                `json:"markup_percent"`
	MinMargin            float64                `json:"min_margin"`
	MaxRateMultiplier    float64                `json:"max_rate_multiplier"`
	RoundStep            float64                `json:"round_step"`
	CooldownSeconds      int                    `json:"cooldown_seconds"`
	AutoRestoreBaseline  bool                   `json:"auto_restore_baseline"`
	NotifyOnAdjust       bool                   `json:"notify_on_adjust"`
	GroupRules           []AutoPricingGroupRule `json:"group_rules"`
}

func defaultAutoPricingPolicy() AutoPricingPolicy {
	return AutoPricingPolicy{
		Enabled:              false,
		Mode:                 autoPricingModeObserve,
		MinAvailableAccounts: 2,
		MarkupPercent:        10,
		MinMargin:            0.05,
		MaxRateMultiplier:    5.0,
		RoundStep:            0.01,
		CooldownSeconds:      300,
		AutoRestoreBaseline:  true,
		NotifyOnAdjust:       true,
		GroupRules:           []AutoPricingGroupRule{},
	}
}

func normalizeAutoPricingPolicy(in AutoPricingPolicy) AutoPricingPolicy {
	def := defaultAutoPricingPolicy()
	out := in
	mode := strings.ToLower(strings.TrimSpace(out.Mode))
	if mode != autoPricingModeApply {
		mode = autoPricingModeObserve
	}
	out.Mode = mode
	if out.MinAvailableAccounts < 1 {
		out.MinAvailableAccounts = def.MinAvailableAccounts
	} else if out.MinAvailableAccounts > 50 {
		out.MinAvailableAccounts = 50
	}
	if math.IsNaN(out.MarkupPercent) || math.IsInf(out.MarkupPercent, 0) || out.MarkupPercent < 0 {
		out.MarkupPercent = def.MarkupPercent
	} else if out.MarkupPercent > 500 {
		out.MarkupPercent = 500
	} else {
		out.MarkupPercent = roundAutoPricingFloat(out.MarkupPercent)
	}
	if math.IsNaN(out.MinMargin) || math.IsInf(out.MinMargin, 0) || out.MinMargin < 0 {
		out.MinMargin = def.MinMargin
	} else if out.MinMargin > 20 {
		out.MinMargin = 20
	} else {
		out.MinMargin = roundAutoPricingFloat(out.MinMargin)
	}
	if math.IsNaN(out.MaxRateMultiplier) || math.IsInf(out.MaxRateMultiplier, 0) || out.MaxRateMultiplier <= 0 {
		out.MaxRateMultiplier = def.MaxRateMultiplier
	} else if out.MaxRateMultiplier > 100 {
		out.MaxRateMultiplier = 100
	} else {
		out.MaxRateMultiplier = roundAutoPricingFloat(out.MaxRateMultiplier)
	}
	if math.IsNaN(out.RoundStep) || math.IsInf(out.RoundStep, 0) || out.RoundStep < 0.001 || out.RoundStep > 1 {
		out.RoundStep = def.RoundStep
	} else {
		out.RoundStep = roundAutoPricingFloat(out.RoundStep)
	}
	if out.CooldownSeconds < 30 {
		out.CooldownSeconds = def.CooldownSeconds
	} else if out.CooldownSeconds > 86400 {
		out.CooldownSeconds = 86400
	}

	cleanedRules := make([]AutoPricingGroupRule, 0, len(in.GroupRules))
	seenGroup := make(map[string]bool, len(in.GroupRules))
	for _, rule := range in.GroupRules {
		r := rule
		r.GroupName = strings.TrimSpace(r.GroupName)
		if r.GroupID <= 0 && r.GroupName == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", r.GroupID, strings.ToLower(r.GroupName))
		if seenGroup[key] {
			continue
		}
		seenGroup[key] = true
		if r.MinAvailableAccounts != nil {
			v := clampInt(*r.MinAvailableAccounts, 1, 50)
			r.MinAvailableAccounts = &v
		}
		if r.MarkupPercent != nil {
			v := clampFloat(*r.MarkupPercent, 0, 500, def.MarkupPercent)
			r.MarkupPercent = &v
		}
		if r.MinMargin != nil {
			v := clampFloat(*r.MinMargin, 0, 20, def.MinMargin)
			r.MinMargin = &v
		}
		if r.MaxRateMultiplier != nil {
			v := clampFloat(*r.MaxRateMultiplier, 0.01, 100, def.MaxRateMultiplier)
			r.MaxRateMultiplier = &v
		}
		if r.PinnedBaselineRate != nil {
			if math.IsNaN(*r.PinnedBaselineRate) || math.IsInf(*r.PinnedBaselineRate, 0) || *r.PinnedBaselineRate <= 0 {
				r.PinnedBaselineRate = nil
			} else {
				v := clampFloat(*r.PinnedBaselineRate, 0.001, 100, *r.PinnedBaselineRate)
				r.PinnedBaselineRate = &v
			}
		}
		cleanedRules = append(cleanedRules, r)
	}
	out.GroupRules = cleanedRules
	return out
}

func clampFloat(v, minV, maxV, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return roundAutoPricingFloat(v)
}

func roundAutoPricingFloat(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func ceilAutoPriceStep(value, step float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	if step <= 0 {
		step = 0.01
	}
	steps := math.Ceil((value - 1e-9) / step)
	return roundAutoPricingFloat(steps * step)
}

type autoPricingSub2Group struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

type autoPricingGroupMember struct {
	AccountID int64
	GroupID   int64
	HasAPIKey bool
}

type autoPricingCandidateAccount struct {
	AccountID              int64   `json:"account_id"`
	AccountName            string  `json:"account_name"`
	ChannelID              uint    `json:"channel_id"`
	ChannelName            string  `json:"channel_name"`
	UpstreamRatio          float64 `json:"upstream_ratio"`
	EffectiveUpstreamRatio float64 `json:"effective_upstream_ratio"`
	RequiredRate           float64 `json:"required_rate"`
	GuardPaused            bool    `json:"guard_paused"`
	WithinCap              bool    `json:"within_cap"`
}

type OHLaoAutoPricingGroupEvaluation struct {
	GroupID                int64                        `json:"group_id"`
	GroupName              string                       `json:"group_name"`
	Platform               string                       `json:"platform"`
	RuleEnabled            bool                         `json:"rule_enabled"`
	HasCustomRule          bool                         `json:"has_custom_rule"`
	CurrentRate            float64                      `json:"current_rate"`
	BaselineRate           float64                      `json:"baseline_rate"`
	Elevated               bool                         `json:"elevated"`
	MinAvailableTarget     int                          `json:"min_available_target"`
	MarkupPercent          float64                      `json:"markup_percent"`
	MinMargin              float64                      `json:"min_margin"`
	MaxRateMultiplier      float64                      `json:"max_rate_multiplier"`
	HealthyAvailableCount  int                          `json:"healthy_available_count"`
	OAuthAvailableCount    int                          `json:"oauth_available_count"`
	KeyHealthyCount        int                          `json:"key_healthy_count"`
	GuardPausedRecoverable int                          `json:"guard_paused_recoverable"`
	Shortfall              int                          `json:"shortfall"`
	Status                 string                       `json:"status"`
	RecommendedAction      string                       `json:"recommended_action"`
	RecommendedRate        *float64                     `json:"recommended_rate,omitempty"`
	RecoverableCount       int                          `json:"recoverable_count"`
	ProjectedAvailable     int                          `json:"projected_available"`
	CooldownActive         bool                         `json:"cooldown_active"`
	CooldownRemainingSec   int                          `json:"cooldown_remaining_sec"`
	AnchorCandidate        *autoPricingCandidateAccount `json:"anchor_candidate,omitempty"`
	Reason                 string                       `json:"reason"`
	LastAdjustedAt         *time.Time                   `json:"last_adjusted_at,omitempty"`
	LastAction             string                       `json:"last_action,omitempty"`
}

type OHLaoAutoPricingSummary struct {
	TotalGroups          int `json:"total_groups"`
	NeedsRaiseCount      int `json:"needs_raise_count"`
	ElevatedGroupsCount  int `json:"elevated_groups_count"`
	RestoreReadyCount    int `json:"restore_ready_count"`
	CappedBlockedCount   int `json:"capped_blocked_count"`
	RecentRecoveredTotal int `json:"recent_recovered_total"`
}

type OHLaoAutoPricingOverview struct {
	GeneratedAt      time.Time                         `json:"generated_at"`
	Sub2APIConnected bool                              `json:"sub2api_connected"`
	Sub2APIError     string                            `json:"sub2api_error,omitempty"`
	CanWrite         bool                              `json:"can_write"`
	Policy           AutoPricingPolicy                 `json:"policy"`
	Summary          OHLaoAutoPricingSummary           `json:"summary"`
	Groups           []OHLaoAutoPricingGroupEvaluation `json:"groups"`
	Events           []storage.OHLaoAutoPricingEvent   `json:"events"`
}

func loadAutoPricingPolicy(ctx context.Context, db *gorm.DB) (AutoPricingPolicy, error) {
	def := defaultAutoPricingPolicy()
	if db == nil {
		return def, nil
	}
	var rec storage.OHLaoAutoPricingPolicyRecord
	err := db.WithContext(ctx).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	var rules []AutoPricingGroupRule
	if strings.TrimSpace(rec.GroupRulesJSON) != "" {
		_ = json.Unmarshal([]byte(rec.GroupRulesJSON), &rules)
	}
	return normalizeAutoPricingPolicy(AutoPricingPolicy{
		Enabled:              rec.Enabled,
		Mode:                 rec.Mode,
		MinAvailableAccounts: rec.MinAvailableAccounts,
		MarkupPercent:        rec.MarkupPercent,
		MinMargin:            rec.MinMargin,
		MaxRateMultiplier:    rec.MaxRateMultiplier,
		RoundStep:            rec.RoundStep,
		CooldownSeconds:      rec.CooldownSeconds,
		AutoRestoreBaseline:  rec.AutoRestoreBaseline,
		NotifyOnAdjust:       rec.NotifyOnAdjust,
		GroupRules:           rules,
	}), nil
}

func saveAutoPricingPolicy(ctx context.Context, db *gorm.DB, policy AutoPricingPolicy) (AutoPricingPolicy, error) {
	normalized := normalizeAutoPricingPolicy(policy)
	if db == nil {
		return normalized, errors.New("database is not configured")
	}
	rulesRaw, err := json.Marshal(normalized.GroupRules)
	if err != nil {
		return normalized, err
	}
	var rec storage.OHLaoAutoPricingPolicyRecord
	err = db.WithContext(ctx).First(&rec).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return normalized, err
	}
	rec.Enabled = normalized.Enabled
	rec.Mode = normalized.Mode
	rec.MinAvailableAccounts = normalized.MinAvailableAccounts
	rec.MarkupPercent = normalized.MarkupPercent
	rec.MinMargin = normalized.MinMargin
	rec.MaxRateMultiplier = normalized.MaxRateMultiplier
	rec.RoundStep = normalized.RoundStep
	rec.CooldownSeconds = normalized.CooldownSeconds
	rec.AutoRestoreBaseline = normalized.AutoRestoreBaseline
	rec.NotifyOnAdjust = normalized.NotifyOnAdjust
	rec.GroupRulesJSON = string(rulesRaw)

	if rec.ID == 0 {
		if err := db.WithContext(ctx).Create(&rec).Error; err != nil {
			return normalized, err
		}
	} else {
		if err := db.WithContext(ctx).Save(&rec).Error; err != nil {
			return normalized, err
		}
	}
	return normalized, nil
}

func loadAutoPricingGroupStates(ctx context.Context, db *gorm.DB) (map[int64]storage.OHLaoAutoPricingGroupState, error) {
	out := map[int64]storage.OHLaoAutoPricingGroupState{}
	if db == nil {
		return out, nil
	}
	var rows []storage.OHLaoAutoPricingGroupState
	if err := db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.GroupID] = row
	}
	return out, nil
}

func loadAutoPricingEvents(ctx context.Context, db *gorm.DB, limit int) ([]storage.OHLaoAutoPricingEvent, error) {
	if db == nil {
		return []storage.OHLaoAutoPricingEvent{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	var rows []storage.OHLaoAutoPricingEvent
	if err := db.WithContext(ctx).Order("id desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []storage.OHLaoAutoPricingEvent{}
	}
	return rows, nil
}

func loadSub2AutoPricingSnapshot(ctx context.Context, subDB *sql.DB) (
	groups []autoPricingSub2Group,
	members []autoPricingGroupMember,
	eligibleAccounts map[int64]bool,
	err error,
) {
	groups = []autoPricingSub2Group{}
	members = []autoPricingGroupMember{}
	eligibleAccounts = map[int64]bool{}
	if subDB == nil {
		return groups, members, eligibleAccounts, nil
	}

	groupRows, err := subDB.QueryContext(ctx, `
		select id, coalesce(name, ''), coalesce(platform, ''), coalesce(rate_multiplier, 0)
		from groups
		where deleted_at is null and status = 'active'
		order by sort_order asc, id asc
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer groupRows.Close()
	for groupRows.Next() {
		var g autoPricingSub2Group
		if err := groupRows.Scan(&g.ID, &g.Name, &g.Platform, &g.RateMultiplier); err != nil {
			return nil, nil, nil, err
		}
		groups = append(groups, g)
	}
	if err := groupRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	acctRows, err := subDB.QueryContext(ctx, `
		select id
		from accounts
		where deleted_at is null
		  and status = 'active'
		  and schedulable = true
		  and (temp_unschedulable_until is null or temp_unschedulable_until <= now())
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer acctRows.Close()
	for acctRows.Next() {
		var id int64
		if err := acctRows.Scan(&id); err != nil {
			return nil, nil, nil, err
		}
		eligibleAccounts[id] = true
	}
	if err := acctRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	memberRows, err := subDB.QueryContext(ctx, `
		select
			ag.account_id,
			ag.group_id,
			(coalesce(a.credentials->>'api_key', '') <> '') as has_api_key
		from account_groups ag
		join accounts a on a.id = ag.account_id
		where a.deleted_at is null
		  and a.status = 'active'
		  and a.schedulable = true
		  and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= now())
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer memberRows.Close()
	for memberRows.Next() {
		var m autoPricingGroupMember
		if err := memberRows.Scan(&m.AccountID, &m.GroupID, &m.HasAPIKey); err != nil {
			return nil, nil, nil, err
		}
		members = append(members, m)
	}
	if err := memberRows.Err(); err != nil {
		return nil, nil, nil, err
	}
	return groups, members, eligibleAccounts, nil
}

func findMatchingAutoPricingRule(rules []AutoPricingGroupRule, g autoPricingSub2Group) (*AutoPricingGroupRule, bool) {
	for i := range rules {
		if rules[i].GroupID > 0 && rules[i].GroupID == g.ID {
			return &rules[i], true
		}
		if rules[i].GroupName != "" && strings.EqualFold(rules[i].GroupName, g.Name) {
			return &rules[i], true
		}
	}
	return nil, false
}

func evaluateOHLaoAutoPricingGroups(
	groups []autoPricingSub2Group,
	members []autoPricingGroupMember,
	eligibleAccounts map[int64]bool,
	items []ohlaoRateMonitorItem,
	recoveryMargin float64,
	policy AutoPricingPolicy,
	states map[int64]storage.OHLaoAutoPricingGroupState,
	now time.Time,
	economics ...OHLaoAutopilotPolicy,
) []OHLaoAutoPricingGroupEvaluation {
	policy = normalizeAutoPricingPolicy(policy)
	var netPolicy OHLaoAutopilotPolicy
	if len(economics) > 0 && (rateGuardWriteEnabled(economics[0]) || autopilotNetPolicyActive(economics[0])) {
		netPolicy = economics[0]
	}
	type acctGroupSummary struct {
		AccountID              int64
		AccountName            string
		ChannelID              uint
		ChannelName            string
		GuardPaused            bool
		RateGuardExempt        bool
		MonitorEnabled         bool
		Matched                bool
		Inverted               bool
		UpstreamRatio          float64
		EffectiveUpstreamRatio float64
		RequiredRate           float64
	}

	itemsByGroup := make(map[int64]map[int64]*acctGroupSummary)
	for _, item := range items {
		if item.LocalGroupID <= 0 || item.AccountID <= 0 {
			continue
		}
		byAcct := itemsByGroup[item.LocalGroupID]
		if byAcct == nil {
			byAcct = make(map[int64]*acctGroupSummary)
			itemsByGroup[item.LocalGroupID] = byAcct
		}
		sum := byAcct[item.AccountID]
		if sum == nil {
			sum = &acctGroupSummary{
				AccountID:   item.AccountID,
				AccountName: item.AccountName,
				ChannelID:   item.ChannelID,
				ChannelName: item.ChannelName,
			}
			byAcct[item.AccountID] = sum
		}
		if item.GuardPaused {
			sum.GuardPaused = true
		}
		if item.RateGuardExempt {
			sum.RateGuardExempt = true
		}
		if item.ChannelMonitorEnabled {
			sum.MonitorEnabled = true
		}
		if item.Matched && item.UpstreamRatio != nil && *item.UpstreamRatio > 0 {
			upRatio := *item.UpstreamRatio
			effRatio := upRatio
			if item.EffectiveUpstreamRatio != nil && *item.EffectiveUpstreamRatio > 0 {
				effRatio = *item.EffectiveUpstreamRatio
			}
			if !sum.Matched || effRatio > sum.EffectiveUpstreamRatio {
				sum.UpstreamRatio = upRatio
				sum.EffectiveUpstreamRatio = effRatio
				sum.ChannelID = item.ChannelID
				sum.ChannelName = item.ChannelName
			}
			sum.Matched = true
			if isOHLaoRateItemInverted(item, netPolicy.MinNetMarginPct, netPolicy.SellerDiscountFactorPct) && item.ChannelMonitorEnabled && !item.RateGuardExempt {
				sum.Inverted = true
			}
		}
	}

	membersByGroup := make(map[int64][]autoPricingGroupMember)
	for _, m := range members {
		membersByGroup[m.GroupID] = append(membersByGroup[m.GroupID], m)
	}

	evals := make([]OHLaoAutoPricingGroupEvaluation, 0, len(groups))
	for _, g := range groups {
		rule, hasCustom := findMatchingAutoPricingRule(policy.GroupRules, g)
		ruleEnabled := true
		minAvail := policy.MinAvailableAccounts
		markupPct := policy.MarkupPercent
		minMargin := policy.MinMargin
		maxRate := policy.MaxRateMultiplier
		var pinnedBaseline *float64
		if rule != nil {
			if rule.Enabled != nil {
				ruleEnabled = *rule.Enabled
			}
			if rule.MinAvailableAccounts != nil {
				minAvail = *rule.MinAvailableAccounts
			}
			if rule.MarkupPercent != nil {
				markupPct = *rule.MarkupPercent
			}
			if rule.MinMargin != nil {
				minMargin = *rule.MinMargin
			}
			if rule.MaxRateMultiplier != nil {
				maxRate = *rule.MaxRateMultiplier
			}
			pinnedBaseline = rule.PinnedBaselineRate
		}

		state, hasState := states[g.ID]
		elevated := hasState && state.Elevated
		baselineRate := g.RateMultiplier
		if pinnedBaseline != nil && *pinnedBaseline > 0 {
			baselineRate = *pinnedBaseline
		} else if elevated && state.BaselineRate > 0 {
			baselineRate = state.BaselineRate
		}

		cooldownActive := false
		cooldownRem := 0
		if hasState && state.LastAdjustedAt != nil && policy.CooldownSeconds > 0 {
			elapsed := now.Sub(*state.LastAdjustedAt)
			if elapsed >= 0 && elapsed < time.Duration(policy.CooldownSeconds)*time.Second {
				cooldownActive = true
				cooldownRem = int(math.Ceil((time.Duration(policy.CooldownSeconds)*time.Second - elapsed).Seconds()))
			}
		}

		byAcct := itemsByGroup[g.ID]
		groupMembers := membersByGroup[g.ID]
		oauthAvail := 0
		keyHealthy := 0
		memberAccountSet := make(map[int64]bool, len(groupMembers))
		for _, m := range groupMembers {
			memberAccountSet[m.AccountID] = true
			if !m.HasAPIKey {
				oauthAvail++
				continue
			}
			sum := byAcct[m.AccountID]
			if sum != nil && sum.Matched && !sum.Inverted {
				keyHealthy++
			}
		}
		healthyAvail := oauthAvail + keyHealthy

		candidates := make([]autoPricingCandidateAccount, 0)
		allEligiblePaused := 0
		for acctID, sum := range byAcct {
			if eligibleAccounts != nil && !eligibleAccounts[acctID] {
				continue
			}
			if !sum.Matched || sum.UpstreamRatio <= 0 || sum.RateGuardExempt || !sum.MonitorEnabled {
				continue
			}
			inGroup := memberAccountSet[acctID]
			needsRaiseOrRescue := sum.GuardPaused || (inGroup && sum.Inverted)
			if sum.GuardPaused {
				allEligiblePaused++
			}
			if !needsRaiseOrRescue {
				continue
			}
			byMarkup := sum.EffectiveUpstreamRatio * (1.0 + markupPct/100.0)
			byMargin := sum.EffectiveUpstreamRatio + minMargin
			byGuard := requiredAutopilotRecoveryRate(sum.EffectiveUpstreamRatio, math.Max(minMargin, recoveryMargin), netPolicy) + 0.0002
			reqRate := ceilAutoPriceStep(math.Max(math.Max(byMarkup, byMargin), byGuard), policy.RoundStep)
			candidates = append(candidates, autoPricingCandidateAccount{
				AccountID:              acctID,
				AccountName:            sum.AccountName,
				ChannelID:              sum.ChannelID,
				ChannelName:            sum.ChannelName,
				UpstreamRatio:          roundAutoPricingFloat(sum.UpstreamRatio),
				EffectiveUpstreamRatio: roundAutoPricingFloat(sum.EffectiveUpstreamRatio),
				RequiredRate:           reqRate,
				GuardPaused:            sum.GuardPaused,
				WithinCap:              reqRate <= maxRate+1e-6,
			})
		}

		eval := OHLaoAutoPricingGroupEvaluation{
			GroupID:                g.ID,
			GroupName:              g.Name,
			Platform:               g.Platform,
			RuleEnabled:            ruleEnabled,
			HasCustomRule:          hasCustom,
			CurrentRate:            roundAutoPricingFloat(g.RateMultiplier),
			BaselineRate:           roundAutoPricingFloat(baselineRate),
			Elevated:               elevated,
			MinAvailableTarget:     minAvail,
			MarkupPercent:          markupPct,
			MinMargin:              minMargin,
			MaxRateMultiplier:      maxRate,
			HealthyAvailableCount:  healthyAvail,
			OAuthAvailableCount:    oauthAvail,
			KeyHealthyCount:        keyHealthy,
			GuardPausedRecoverable: allEligiblePaused,
			ProjectedAvailable:     healthyAvail,
			CooldownActive:         cooldownActive,
			CooldownRemainingSec:   cooldownRem,
			RecommendedAction:      autoPricingActionNone,
		}
		if hasState {
			eval.LastAdjustedAt = state.LastAdjustedAt
			eval.LastAction = state.LastAction
		}

		if !ruleEnabled {
			eval.Status = "disabled"
			eval.Reason = "已针对该分组关闭自动调价规则"
			evals = append(evals, eval)
			continue
		}

		if healthyAvail < minAvail {
			shortfall := minAvail - healthyAvail
			eval.Shortfall = shortfall

			withinCap := make([]autoPricingCandidateAccount, 0, len(candidates))
			overCap := make([]autoPricingCandidateAccount, 0)
			for _, cand := range candidates {
				if cand.RequiredRate <= g.RateMultiplier+1e-6 && !cand.GuardPaused {
					continue
				}
				if cand.WithinCap {
					withinCap = append(withinCap, cand)
				} else {
					overCap = append(overCap, cand)
				}
			}
			sort.Slice(withinCap, func(i, j int) bool {
				if withinCap[i].RequiredRate != withinCap[j].RequiredRate {
					return withinCap[i].RequiredRate < withinCap[j].RequiredRate
				}
				return withinCap[i].AccountID < withinCap[j].AccountID
			})
			sort.Slice(overCap, func(i, j int) bool {
				if overCap[i].RequiredRate != overCap[j].RequiredRate {
					return overCap[i].RequiredRate < overCap[j].RequiredRate
				}
				return overCap[i].AccountID < overCap[j].AccountID
			})

			if len(withinCap) > 0 {
				idx := shortfall - 1
				if idx >= len(withinCap) {
					idx = len(withinCap) - 1
				}
				anchor := withinCap[idx]
				recRate := roundAutoPricingFloat(math.Min(anchor.RequiredRate, maxRate))
				recoverable := 0
				for _, cand := range candidates {
					if cand.RequiredRate <= recRate+1e-6 {
						recoverable++
					}
				}
				eval.AnchorCandidate = &anchor
				eval.RecommendedRate = &recRate
				eval.RecoverableCount = recoverable
				eval.ProjectedAvailable = healthyAvail + recoverable
				if recRate > g.RateMultiplier+1e-6 {
					eval.Status = "recommend_raise"
					eval.RecommendedAction = autoPricingActionRaise
					eval.Reason = fmt.Sprintf(
						"健康可用仅 %d/%d 个，跟随「%s」上游倍率 %.4f 加价至 %.4f 可恢复 %d 个账号",
						healthyAvail, minAvail, emptyAsDash(anchor.ChannelName), anchor.UpstreamRatio, recRate, recoverable,
					)
				} else {
					eval.Status = "healthy"
					eval.Reason = fmt.Sprintf("当前倍率 %.4f 已覆盖 %d 个候选账号，等待倍率守护下轮释放", g.RateMultiplier, recoverable)
				}
			} else if len(overCap) > 0 {
				cheapest := overCap[0]
				eval.AnchorCandidate = &cheapest
				eval.Status = "capped_blocked"
				eval.Reason = fmt.Sprintf(
					"健康可用仅 %d/%d 个，但最低成本候选「%s」需调高至 %.4f，已超出封顶倍率 %.4f",
					healthyAvail, minAvail, emptyAsDash(cheapest.ChannelName), cheapest.RequiredRate, maxRate,
				)
			} else {
				eval.Status = "no_candidate"
				eval.Reason = fmt.Sprintf("健康可用仅 %d/%d 个，且上游暂无可加价恢复的后备 Key 账号，请补充新号", healthyAvail, minAvail)
			}
			evals = append(evals, eval)
			continue
		}

		if elevated && baselineRate > 0 && baselineRate < g.RateMultiplier-1e-6 {
			healthyAtBaseline := oauthAvail
			seenMemberOrPaused := map[int64]bool{}
			for _, m := range groupMembers {
				if !m.HasAPIKey {
					continue
				}
				seenMemberOrPaused[m.AccountID] = true
				sum := byAcct[m.AccountID]
				if sum == nil || !sum.Matched {
					continue
				}
				if sum.RateGuardExempt || !sum.MonitorEnabled {
					healthyAtBaseline++
					continue
				}
				if baselineRate+ohlaoRateGuardMarginEpsilon >= requiredAutopilotRecoveryRate(sum.EffectiveUpstreamRatio, recoveryMargin, netPolicy) {
					healthyAtBaseline++
				}
			}
			for acctID, sum := range byAcct {
				if seenMemberOrPaused[acctID] || !sum.GuardPaused {
					continue
				}
				if eligibleAccounts != nil && !eligibleAccounts[acctID] {
					continue
				}
				if sum.Matched && baselineRate+ohlaoRateGuardMarginEpsilon >= requiredAutopilotRecoveryRate(sum.EffectiveUpstreamRatio, recoveryMargin, netPolicy) {
					healthyAtBaseline++
				}
			}
			if policy.AutoRestoreBaseline && healthyAtBaseline >= minAvail {
				restoreRate := roundAutoPricingFloat(baselineRate)
				eval.Status = "recommend_restore"
				eval.RecommendedAction = autoPricingActionRestoreBaseline
				eval.RecommendedRate = &restoreRate
				eval.ProjectedAvailable = healthyAtBaseline
				eval.Reason = fmt.Sprintf("主力低价账号已充足（回落至原价 %.4f 仍有 %d/%d 个健康可用），建议恢复基准原价", restoreRate, healthyAtBaseline, minAvail)
			} else {
				eval.Status = "elevated_holding"
				eval.Reason = fmt.Sprintf("当前正以 %.4f 保供运行（健康 %d/%d）；若降回原价 %.4f 将仅剩 %d 个可用，继续保持保供价", g.RateMultiplier, healthyAvail, minAvail, baselineRate, healthyAtBaseline)
			}
			evals = append(evals, eval)
			continue
		}

		eval.Status = "healthy"
		eval.Reason = fmt.Sprintf("可用账号充足（%d/%d 个），无需调价", healthyAvail, minAvail)
		evals = append(evals, eval)
	}

	statusRank := func(status string) int {
		switch status {
		case "recommend_raise":
			return 0
		case "capped_blocked":
			return 1
		case "no_candidate":
			return 2
		case "recommend_restore":
			return 3
		case "elevated_holding":
			return 4
		case "healthy":
			return 5
		default:
			return 6
		}
	}
	sort.SliceStable(evals, func(i, j int) bool {
		ri, rj := statusRank(evals[i].Status), statusRank(evals[j].Status)
		if ri != rj {
			return ri < rj
		}
		return evals[i].GroupID < evals[j].GroupID
	})
	return evals
}

var (
	autoPricingGroupLocksMu sync.Mutex
	autoPricingGroupLocks   = make(map[int64]*sync.Mutex)
)

func lockAutoPricingGroup(groupID int64) func() {
	autoPricingGroupLocksMu.Lock()
	mu, ok := autoPricingGroupLocks[groupID]
	if !ok {
		mu = &sync.Mutex{}
		autoPricingGroupLocks[groupID] = mu
	}
	autoPricingGroupLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func runOHLaoAutoPricingPreGuard(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	accounts []ohlaoAccountKeyBaseline,
	items []ohlaoRateMonitorItem,
	recoveryMargin float64,
) map[int64]float64 {
	if d == nil || d.DB == nil || subDB == nil || sub2api.WriteDisabled() {
		return nil
	}
	policy, err := loadAutoPricingPolicy(ctx, d.DB)
	if err != nil || !policy.Enabled || policy.Mode != autoPricingModeApply {
		return nil
	}
	groups, members, eligible, err := loadSub2AutoPricingSnapshot(ctx, subDB)
	if err != nil {
		return nil
	}
	states, err := loadAutoPricingGroupStates(ctx, d.DB)
	if err != nil {
		return nil
	}
	now := time.Now()
	evals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, items, recoveryMargin, policy, states, now, loadOHLaoAutopilotPolicy(ctx, d.DB))
	_, adjustedRates := applyAutoPricingEvaluations(ctx, d, subDB, newSub2APIWriter(), policy, states, evals, "scheduled", 0, false, now)
	return adjustedRates
}

func applyGroupRateAdjustmentsToMonitorItems(items []ohlaoRateMonitorItem, adjustedRates map[int64]float64) []ohlaoRateMonitorItem {
	if len(adjustedRates) == 0 || len(items) == 0 {
		return items
	}
	out := make([]ohlaoRateMonitorItem, len(items))
	copy(out, items)
	for idx := range out {
		actualRate, ok := adjustedRates[out[idx].LocalGroupID]
		if !ok {
			continue
		}
		out[idx].LocalRatio = actualRate
		if out[idx].UpstreamRatio != nil {
			m := actualRate - *out[idx].UpstreamRatio
			out[idx].Margin = &m
		}
		if out[idx].EffectiveUpstreamRatio != nil {
			em := actualRate - *out[idx].EffectiveUpstreamRatio
			out[idx].EffectiveMargin = &em
		}
	}
	return out
}

func applyAutoPricingEvaluations(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	writer sub2api.Writer,
	policy AutoPricingPolicy,
	states map[int64]storage.OHLaoAutoPricingGroupState,
	evals []OHLaoAutoPricingGroupEvaluation,
	triggerSource string,
	targetGroupID int64,
	ignoreCooldown bool,
	now time.Time,
) (int, map[int64]float64) {
	if d == nil || d.DB == nil || writer == nil {
		return 0, nil
	}
	var unresolved int64
	if err := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil || unresolved > 0 {
		return 0, nil
	}
	applied := 0
	adjustedRates := make(map[int64]float64)
	for _, eval := range evals {
		if locked, err := autopilotGroupLocked(ctx, d.DB, eval.GroupID); err != nil || locked {
			continue
		}
		if targetGroupID > 0 && eval.GroupID != targetGroupID {
			continue
		}
		if eval.RecommendedAction == autoPricingActionNone || eval.RecommendedRate == nil {
			continue
		}
		if !ignoreCooldown && eval.CooldownActive {
			continue
		}
		targetRate := *eval.RecommendedRate
		if math.Abs(targetRate-eval.CurrentRate) < 1e-6 {
			continue
		}

		unlock := lockAutoPricingGroup(eval.GroupID)
		// 在分组互斥锁内复核本地最新状态与 Sub2API 最新倍率，消除与并发手动触发/恢复基线的竞态。
		latestStates, stateErr := loadAutoPricingGroupStates(ctx, d.DB)
		if stateErr != nil {
			unlock()
			continue
		}
		if stateErr == nil {
			if latestState, ok := latestStates[eval.GroupID]; ok {
				states[eval.GroupID] = latestState
				if !ignoreCooldown && latestState.LastAdjustedAt != nil && policy.CooldownSeconds > 0 {
					elapsed := now.Sub(*latestState.LastAdjustedAt)
					if elapsed >= 0 && elapsed < time.Duration(policy.CooldownSeconds)*time.Second {
						unlock()
						continue
					}
				}
				if eval.RecommendedAction == autoPricingActionRestoreBaseline && !latestState.Elevated {
					unlock()
					continue
				}
			}
		}
		if subDB != nil {
			var liveRate float64
			if err := subDB.QueryRowContext(ctx, `select coalesce(rate_multiplier, 0) from groups where id = $1 and deleted_at is null`, eval.GroupID).Scan(&liveRate); err == nil {
				if math.Abs(liveRate-eval.CurrentRate) > 1e-6 {
					unlock()
					continue
				}
			} else {
				unlock()
				continue
			}
		}

		writeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		res, err := writer.SetGroupRate(writeCtx, eval.GroupName, targetRate)
		cancel()
		if err != nil {
			unlock()
			if d.Log != nil {
				d.Log.Warn("auto pricing SetGroupRate failed", "group", eval.GroupName, "target_rate", targetRate, "err", err)
			}
			continue
		}

		actualRate := targetRate
		if res != nil && res.RateMultiplier > 0 {
			actualRate = roundAutoPricingFloat(res.RateMultiplier)
		}

		eventAction := eval.RecommendedAction
		elevatedAfter := eval.RecommendedAction == autoPricingActionRaise
		if triggerSource == "manual" {
			if eval.RecommendedAction == autoPricingActionRaise {
				eventAction = autoPricingActionManualApply
			} else if eval.RecommendedAction == autoPricingActionRestoreBaseline {
				eventAction = autoPricingActionManualRestore
			}
		}

		state, ok := states[eval.GroupID]
		if !ok {
			state = storage.OHLaoAutoPricingGroupState{
				GroupID:      eval.GroupID,
				GroupName:    eval.GroupName,
				BaselineRate: eval.BaselineRate,
			}
		} else if state.BaselineRate <= 0 {
			state.BaselineRate = eval.BaselineRate
		}
		if !state.Elevated && elevatedAfter {
			state.BaselineRate = eval.CurrentRate
		}
		state.GroupName = eval.GroupName
		state.LastAdjustedRate = actualRate
		state.Elevated = elevatedAfter
		adjTime := now
		state.LastAdjustedAt = &adjTime
		state.LastAction = eventAction
		state.LastReason = eval.Reason

		_ = d.DB.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "group_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"group_name", "baseline_rate", "last_adjusted_rate", "elevated", "last_adjusted_at", "last_action", "last_reason", "updated_at"}),
		}).Create(&state).Error

		ev := storage.OHLaoAutoPricingEvent{
			GroupID:            eval.GroupID,
			GroupName:          eval.GroupName,
			Action:             eventAction,
			TriggerSource:      triggerSource,
			PreviousRate:       eval.CurrentRate,
			NewRate:            actualRate,
			BaselineRate:       state.BaselineRate,
			AvailableBefore:    eval.HealthyAvailableCount,
			MinAvailableTarget: eval.MinAvailableTarget,
			RecoveredAccounts:  eval.RecoverableCount,
			Reason:             eval.Reason,
		}
		if eval.AnchorCandidate != nil {
			ev.AnchorChannelName = eval.AnchorCandidate.ChannelName
			ev.AnchorAccountName = eval.AnchorCandidate.AccountName
			ev.AnchorUpstreamRatio = eval.AnchorCandidate.UpstreamRatio
		}
		_ = d.DB.WithContext(ctx).Create(&ev).Error
		unlock()

		adjustedRates[eval.GroupID] = actualRate

		if d.Dispatcher != nil && policy.NotifyOnAdjust {
			dispatchAutoPricingNotification(d, eval, state.BaselineRate, actualRate, eventAction)
		}
		applied++
	}
	if len(adjustedRates) == 0 {
		return applied, nil
	}
	return applied, adjustedRates
}

func dispatchAutoPricingNotification(
	d *Deps,
	eval OHLaoAutoPricingGroupEvaluation,
	baselineRate float64,
	newRate float64,
	action string,
) {
	var subject string
	if action == autoPricingActionRestoreBaseline || action == autoPricingActionManualRestore {
		subject = fmt.Sprintf("分组「%s」已回落基准原价 %.4f", eval.GroupName, newRate)
	} else {
		subject = fmt.Sprintf("分组「%s」自动加价保供至 %.4f", eval.GroupName, newRate)
	}
	anchorLine := ""
	if eval.AnchorCandidate != nil {
		anchorLine = fmt.Sprintf("\n跟随上游：%s（%s，上游倍率 %.4f）", emptyAsDash(eval.AnchorCandidate.ChannelName), emptyAsDash(eval.AnchorCandidate.AccountName), eval.AnchorCandidate.UpstreamRatio)
	}
	channelID := uint(0)
	if eval.AnchorCandidate != nil {
		channelID = eval.AnchorCandidate.ChannelID
	}
	body := fmt.Sprintf(
		"分组：%s\n调整倍率：%.4f → %.4f（原基准 %.4f）\n当前健康水位：%d / 最低 %d\n预计恢复可用账号：%d 个%s\n说明：%s",
		eval.GroupName, eval.CurrentRate, newRate, baselineRate, eval.HealthyAvailableCount, eval.MinAvailableTarget, eval.RecoverableCount, anchorLine, eval.Reason,
	)
	msg := notify.Message{
		Event:     storage.EventRateAutoAdjusted,
		ChannelID: channelID,
		ModelName: eval.GroupName,
		Subject:   subject,
		Body:      body,
	}
	d.launchAsync(8*time.Second, func(ctx context.Context) {
		if err := d.Dispatcher.Dispatch(ctx, msg); err != nil && d.Log != nil {
			d.Log.Warn("dispatch auto pricing notification failed", "group", eval.GroupName, "err", err)
		}
	})
}

func buildOHLaoAutoPricingOverview(ctx context.Context, d *Deps) (OHLaoAutoPricingOverview, error) {
	if d == nil || d.DB == nil {
		return OHLaoAutoPricingOverview{}, errors.New("ops services are not configured")
	}
	policy, err := loadAutoPricingPolicy(ctx, d.DB)
	if err != nil {
		return OHLaoAutoPricingOverview{}, err
	}
	events, err := loadAutoPricingEvents(ctx, d.DB, 50)
	if err != nil {
		return OHLaoAutoPricingOverview{}, err
	}
	recentRecovered := 0
	for _, ev := range events {
		if ev.Action == autoPricingActionRaise || ev.Action == autoPricingActionManualApply {
			recentRecovered += ev.RecoveredAccounts
		}
	}

	out := OHLaoAutoPricingOverview{
		GeneratedAt: time.Now(),
		CanWrite:    !sub2api.WriteDisabled(),
		Policy:      policy,
		Summary: OHLaoAutoPricingSummary{
			RecentRecoveredTotal: recentRecovered,
		},
		Groups: []OHLaoAutoPricingGroupEvaluation{},
		Events: events,
	}

	subDB, err := openSub2DB(ctx)
	if err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
		return out, nil
	}

	guardConfig, _ := loadOHLaoRateGuardConfig(d)
	exemptAccounts, _ := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	var accounts []ohlaoAccountKeyBaseline
	if sub2api.IsSchedulerWriteDisabled() {
		accounts, err = loadOHLaoAccountKeyBaselines(ctx, subDB)
	} else {
		accounts, err = loadOHLaoRateGuardAccountKeyBaselines(ctx, subDB, d.DB)
	}
	if err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
		return out, nil
	}
	markOHLaoRateGuardExemptions(accounts, exemptAccounts)

	var monitored []storage.Channel
	if d.Channels != nil {
		monitored, _ = d.Channels.ForInstance("main").ListMonitorEnabled()
	}
	items, _ := buildOHLaoRateMonitorItems(ctx, d, monitored, accounts, nil)
	groups, members, eligible, err := loadSub2AutoPricingSnapshot(ctx, subDB)
	if err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
		return out, nil
	}
	states, err := loadAutoPricingGroupStates(ctx, d.DB)
	if err != nil {
		return out, err
	}

	evals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, items, guardConfig.GuardRecoveryMargin, policy, states, time.Now(), loadOHLaoAutopilotPolicy(ctx, d.DB))
	out.Sub2APIConnected = true
	out.Groups = evals
	out.Summary.TotalGroups = len(evals)
	for _, ev := range evals {
		if ev.Status == "recommend_raise" {
			out.Summary.NeedsRaiseCount++
		}
		if ev.Elevated {
			out.Summary.ElevatedGroupsCount++
		}
		if ev.Status == "recommend_restore" {
			out.Summary.RestoreReadyCount++
		}
		if ev.Status == "capped_blocked" {
			out.Summary.CappedBlockedCount++
		}
	}
	return out, nil
}

func ohlaoGetAutoPricingOverview(c *gin.Context, d *Deps) {
	ctx, cancel := contextWithTimeout(c, 15*time.Second)
	defer cancel()
	overview, err := buildOHLaoAutoPricingOverview(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": overview})
}

func ohlaoSaveAutoPricingPolicy(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	var in AutoPricingPolicy
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	saved, err := saveAutoPricingPolicy(c.Request.Context(), d.DB, in)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := contextWithTimeout(c, 15*time.Second)
	defer cancel()
	overview, err := buildOHLaoAutoPricingOverview(ctx, d)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"policy": saved}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": overview})
}

func ohlaoRunAutoPricing(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	var in struct {
		Apply          bool  `json:"apply"`
		GroupID        int64 `json:"group_id"`
		IgnoreCooldown bool  `json:"ignore_cooldown"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	if in.Apply && rejectIfSub2WriteDisabled(c) {
		return
	}

	ctx, cancel := contextWithTimeout(c, 25*time.Second)
	defer cancel()

	applied := 0
	if in.Apply {
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		policy, err := loadAutoPricingPolicy(ctx, d.DB)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		guardConfig, _ := loadOHLaoRateGuardConfig(d)
		exemptAccounts, _ := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
		accounts, err := loadOHLaoRateGuardAccountKeyBaselines(ctx, subDB, d.DB)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		markOHLaoRateGuardExemptions(accounts, exemptAccounts)
		var monitored []storage.Channel
		if d.Channels != nil {
			monitored, _ = d.Channels.ForInstance("main").ListMonitorEnabled()
		}
		items, _ := buildOHLaoRateMonitorItems(ctx, d, monitored, accounts, nil)
		groups, members, eligible, err := loadSub2AutoPricingSnapshot(ctx, subDB)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		states, err := loadAutoPricingGroupStates(ctx, d.DB)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		evals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, items, guardConfig.GuardRecoveryMargin, policy, states, time.Now(), loadOHLaoAutopilotPolicy(ctx, d.DB))
		applied, _ = applyAutoPricingEvaluations(ctx, d, subDB, newSub2APIWriter(), policy, states, evals, "manual", in.GroupID, in.IgnoreCooldown, time.Now())
		if applied > 0 {
			_ = RunOHLaoRateMarginGuard(ctx, d)
			invalidateChannelRelatedCaches(ctx, d, 0)
		}
	}

	overview, err := buildOHLaoAutoPricingOverview(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"applied": applied, "overview": overview}})
}

func ohlaoRestoreAutoPricingBaseline(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group id"))
		return
	}

	ctx, cancel := contextWithTimeout(c, 25*time.Second)
	defer cancel()

	subDB, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}

	unlock := lockAutoPricingGroup(groupID)
	var groupName string
	var currentRate float64
	if err := subDB.QueryRowContext(ctx, `select coalesce(name, ''), coalesce(rate_multiplier, 0) from groups where id = $1 and deleted_at is null`, groupID).Scan(&groupName, &currentRate); err != nil {
		unlock()
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, errors.New("group not found"))
			return
		}
		fail(c, http.StatusBadGateway, err)
		return
	}

	states, err := loadAutoPricingGroupStates(ctx, d.DB)
	if err != nil {
		unlock()
		fail(c, http.StatusInternalServerError, err)
		return
	}
	policy, _ := loadAutoPricingPolicy(ctx, d.DB)
	baselineRate := 0.0
	for _, rule := range policy.GroupRules {
		if (rule.GroupID == groupID || (rule.GroupName != "" && strings.EqualFold(rule.GroupName, groupName))) && rule.PinnedBaselineRate != nil && *rule.PinnedBaselineRate > 0 {
			baselineRate = *rule.PinnedBaselineRate
			break
		}
	}
	if baselineRate <= 0 {
		if st, ok := states[groupID]; ok && st.BaselineRate > 0 {
			baselineRate = st.BaselineRate
		}
	}
	if baselineRate <= 0 {
		unlock()
		fail(c, http.StatusBadRequest, errors.New("当前分组尚未记录可回落的基准原价"))
		return
	}

	if _, err := newSub2APIWriter().SetGroupRate(ctx, groupName, baselineRate); err != nil {
		unlock()
		mapSub2APIWriteError(c, err)
		return
	}

	now := time.Now()
	st := states[groupID]
	st.GroupID = groupID
	st.GroupName = groupName
	st.BaselineRate = baselineRate
	st.LastAdjustedRate = baselineRate
	st.Elevated = false
	st.LastAdjustedAt = &now
	st.LastAction = autoPricingActionManualRestore
	st.LastReason = fmt.Sprintf("人工确认回落基准原价 %.4f", baselineRate)

	_ = d.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"group_name", "baseline_rate", "last_adjusted_rate", "elevated", "last_adjusted_at", "last_action", "last_reason", "updated_at"}),
	}).Create(&st).Error

	_ = d.DB.WithContext(ctx).Create(&storage.OHLaoAutoPricingEvent{
		GroupID:       groupID,
		GroupName:     groupName,
		Action:        autoPricingActionManualRestore,
		TriggerSource: "manual",
		PreviousRate:  currentRate,
		NewRate:       baselineRate,
		BaselineRate:  baselineRate,
		Reason:        st.LastReason,
	}).Error
	unlock()

	_ = RunOHLaoRateMarginGuard(ctx, d)
	invalidateChannelRelatedCaches(ctx, d, 0)

	overview, err := buildOHLaoAutoPricingOverview(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": overview})
}
