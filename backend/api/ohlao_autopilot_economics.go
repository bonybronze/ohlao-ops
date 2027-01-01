package api

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/storage"
)

type ohlaoAutopilotSubGroup struct {
	Allowlist   string
	ID          int64
	Name        string
	Platform    string
	SellRate    float64
	Description string
	SortOrder   int
}

type ohlaoGroupEconomicsInput struct {
	policy            OHLaoAutopilotPolicy
	groups            []ohlaoAutopilotSubGroup
	contractsByGroup  map[int64]storage.OHLaoGroupSupplyContract
	keySnapshots      []storage.OHLaoUpstreamKeySnapshot
	channelMetaByHost map[string]storage.Channel
	demand            map[int64][]string
	overrides         map[int64]supplyOverride
	overrideReason    string
	history           map[int64]supplyPricing
	accountsByGroup   map[int64][]OHLaoGroupEconomicsAccount
	eligibleIDs       map[int64]supplyMapping
	eligibleStandby   map[int64]ohlaoAccountKeyBaseline
	hasRecentUsage    func(groupID int64) bool
}

func computeOHLaoGroupEconomicsRows(in ohlaoGroupEconomicsInput) []OHLaoGroupEconomicsRow {
	policy := in.policy
	groups := in.groups
	contractsByGroup := in.contractsByGroup
	keySnapshots := in.keySnapshots
	channelMetaByHost := in.channelMetaByHost
	demand := in.demand
	overrides := in.overrides
	overrideReason := in.overrideReason
	history := in.history
	accountsByGroup := in.accountsByGroup
	eligibleIDs := in.eligibleIDs
	eligibleStandby := in.eligibleStandby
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
		if len(accs) == 0 && !hasContract && (in.hasRecentUsage == nil || !in.hasRecentUsage(g.ID)) {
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
	return rows
}
