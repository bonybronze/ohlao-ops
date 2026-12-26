package dispatch

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
)

type decision struct {
	account    accountSnapshot
	row        storage.AdaptiveDispatchState
	metrics    Metrics
	evaluation Evaluation
}

func evaluateDisabledAccount(account accountSnapshot, row storage.AdaptiveDispatchState, metrics Metrics) decision {
	row.State = string(StateHealthy)
	row.RecommendedState = string(StateHealthy)
	row.CandidateState = ""
	row.CandidateSince = nil
	row.ConsecutiveFailures = 0
	row.ProbeSuccesses = 0
	row.PriorityApplied = false
	row.AutoPriority = 0
	row.BaselinePriority = account.Priority
	row.HasBaselinePriority = true
	return decision{
		account:    account,
		row:        row,
		metrics:    metrics,
		evaluation: Evaluation{State: StateHealthy, Reason: "账号未启用或已人工停调，静默待命"},
	}
}

func isOperatorDisabled(account accountSnapshot, row storage.AdaptiveDispatchState) bool {
	if account.Status != "active" {
		return true
	}
	if !account.Schedulable {
		return !(row.PauseApplied || strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix))
	}
	return false
}

func evaluateAccount(policy Policy, account accountSnapshot, row storage.AdaptiveDispatchState, metrics Metrics, now time.Time) decision {
	result := policy.Evaluate(State(row.State), valueTime(row.LastTransitionAt), metrics, now)
	return decision{account: account, row: row, metrics: metrics, evaluation: result}
}

// confirmEvaluation prevents a transient sample from changing normal dispatch
// state. Hard-open protection remains immediate; all other state changes must
// persist for ConfirmationSeconds before the normal policy can act on them.
func confirmEvaluation(cfg config.AdaptiveDispatchConfig, row *storage.AdaptiveDispatchState, next Evaluation, now time.Time) Evaluation {
	if row == nil {
		return next
	}
	current := normalizeState(State(row.State))
	if next.State == current {
		row.CandidateState = ""
		row.CandidateSince = nil
		return next
	}
	if next.State == StateOpen || cfg.ConfirmationSeconds <= 0 {
		row.CandidateState = ""
		row.CandidateSince = nil
		return next
	}
	if row.CandidateState != string(next.State) || row.CandidateSince == nil {
		candidateAt := now
		row.CandidateState = string(next.State)
		row.CandidateSince = &candidateAt
		return Evaluation{State: current, Reason: fmt.Sprintf("candidate %s; confirming for %ds", next.State, cfg.ConfirmationSeconds)}
	}
	if now.Before(row.CandidateSince.Add(time.Duration(cfg.ConfirmationSeconds) * time.Second)) {
		remaining := int(row.CandidateSince.Add(time.Duration(cfg.ConfirmationSeconds) * time.Second).Sub(now).Round(time.Second).Seconds())
		return Evaluation{State: current, Reason: fmt.Sprintf("candidate %s; %ds remaining", next.State, max(remaining, 0))}
	}
	row.CandidateState = ""
	row.CandidateSince = nil
	return next
}

func initializeState(row *storage.AdaptiveDispatchState, account accountSnapshot) {
	if row.AccountID == 0 {
		row.AccountID = account.ID
		row.State = string(StateHealthy)
		row.RecommendedState = string(StateHealthy)
	}
	row.AccountName = account.Name
	row.Platform = account.Platform
	if !row.HasBaselinePriority {
		row.BaselinePriority = account.Priority
		row.HasBaselinePriority = true
	}
	if row.PriorityApplied && account.Priority != row.AutoPriority {
		// An operator or another OPS job changed the value. Treat the new value
		// as the baseline instead of restoring over an external decision.
		row.BaselinePriority = account.Priority
		row.AutoPriority = 0
		row.PriorityApplied = false
	}
	if !row.PriorityApplied {
		row.BaselinePriority = account.Priority
	}
	if strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix) {
		row.PauseApplied = true
	}
}

func copyMetrics(row *storage.AdaptiveDispatchState, metrics Metrics) {
	row.Attempts1m = metrics.Attempts1m
	row.Successes1m = metrics.Successes1m
	row.HardErrors1m = metrics.HardErrors1m
	row.SoftErrors1m = metrics.SoftErrors1m
	row.RateLimitErrors1m = metrics.RateLimitErrors1m
	row.ModelErrors1m = metrics.ModelErrors1m
	row.SourceErrorRate1m = metrics.SourceErrorRate1m
	row.Attempts15m = metrics.Attempts15m
	row.Successes15m = metrics.Successes15m
	row.SourceErrors15m = metrics.SourceErrors15m
	row.SourceErrorRate15m = metrics.SourceErrorRate15m
	row.ShortTTFTP90Ms = metrics.ShortTTFTP90Ms
	row.LongTTFTP90Ms = metrics.LongTTFTP90Ms
	row.ConsecutiveFailures = metrics.ConsecutiveFailures
	row.ShortSlow = metrics.ShortSlow
	row.LongSlow = metrics.LongSlow
	row.ProfitKnown = metrics.ProfitKnown
	row.ProfitMargin1h = metrics.ProfitMargin1h
	row.ProfitPerRequest1h = metrics.ProfitPerRequest1h
	row.CostSource = metrics.CostSource
	row.DiscountRate = metrics.DiscountRate
	row.EWMAErrorRate = metrics.EWMAErrorRate
	row.EWMATTFTMs = metrics.EWMATTFTMs
	row.NativeCooldownUntil = metrics.NativeCooldownUntil
	row.NativeCooldownReason = metrics.NativeCooldownReason
	row.GroupTTFTBaselineMs = metrics.GroupTTFTBaselineMs
	row.QuotaRemainingPct = metrics.QuotaRemainingPct
	row.QuotaResetAt = metrics.QuotaResetAt
	row.ChannelKey = metrics.ChannelKey
	row.ChannelDegraded = metrics.ChannelDegraded
}

func effectiveDiscountRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 1
	}
	return v
}

func normalizeURLHostKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Host))
}

func applyAccountEconomicSignal(m *Metrics, accountID int64, u usageMetric, signals economicSignals) {
	discountRate := 1.0
	if d, ok := signals.AccountDiscounts[accountID]; ok && d > 0 {
		discountRate = d
	}
	m.DiscountRate = discountRate

	if sig, ok := signals.LedgerRates[accountID]; ok && u.Revenue1h.Valid && u.Successes1h > 0 && u.Revenue1h.Float64 > 0 {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - sig.CostRate
		m.ProfitPerRequest1h = u.Revenue1h.Float64 * m.ProfitMargin1h / float64(u.Successes1h)
		m.CostSource = "ledger_daily"
		m.DiscountRate = sig.DiscountRate
		return
	}
	if u.CostRows1h > 0 && u.Successes1h > 0 && u.Revenue1h.Valid && u.Revenue1h.Float64 > 0 && u.UpstreamCost1h.Valid && u.UpstreamCost1h.Float64 > 0 {
		discountedCost := u.UpstreamCost1h.Float64 * discountRate
		costRate := discountedCost / u.Revenue1h.Float64
		if !math.IsNaN(costRate) && !math.IsInf(costRate, 0) && costRate >= 0 {
			m.ProfitKnown = true
			m.ProfitMargin1h = 1 - costRate
			m.ProfitPerRequest1h = (u.Revenue1h.Float64 - discountedCost) / float64(u.Successes1h)
			m.CostSource = "realtime_1h"
			m.DiscountRate = discountRate
			return
		}
	}
	if contract, ok := signals.ContractRates[accountID]; ok {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - contract.CostRate
		m.ProfitPerRequest1h = 0
		m.CostSource = "contract_ratio"
		m.DiscountRate = contract.DiscountRate
		return
	}
	if sig, ok := signals.LedgerRates[accountID]; ok {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - sig.CostRate
		m.ProfitPerRequest1h = 0
		m.CostSource = "ledger_daily"
		m.DiscountRate = sig.DiscountRate
	}
}

func shortMetricWindowSeconds(cronExpr string) int {
	intervalSec := cronIntervalSeconds(cronExpr)
	win := intervalSec * 2
	if win < 60 {
		return 60
	}
	if win > 600 {
		return 600
	}
	return win
}

func cronIntervalSeconds(expr string) int {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 6 {
		return 30
	}
	secField, minField, hourField := fields[0], fields[1], fields[2]
	if strings.HasPrefix(secField, "*/") {
		if n, err := strconv.Atoi(strings.TrimPrefix(secField, "*/")); err == nil && n > 0 {
			return n
		}
	}
	if strings.HasPrefix(minField, "*/") {
		if m, err := strconv.Atoi(strings.TrimPrefix(minField, "*/")); err == nil && m > 0 {
			return m * 60
		}
	}
	if strings.HasPrefix(hourField, "*/") {
		if h, err := strconv.Atoi(strings.TrimPrefix(hourField, "*/")); err == nil && h > 0 {
			return h * 3600
		}
	}
	return 30
}

func sourceErrorRate(successes, hard, soft, rateLimit int64) float64 {
	denominator := successes + hard + soft + rateLimit
	if denominator <= 0 {
		return 0
	}
	return float64(hard+soft) / float64(denominator)
}

func availableGroups(accounts []accountSnapshot, now time.Time) map[int64]int {
	result := map[int64]int{}
	for _, account := range accounts {
		if !accountAvailable(account, now) {
			continue
		}
		for _, groupID := range account.GroupIDs {
			result[groupID]++
		}
	}
	return result
}

func buildGroupIDSet(ids []int64) map[int64]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			set[id] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func hasAnyGroup(groupIDs []int64, target map[int64]struct{}) bool {
	if len(target) == 0 {
		return true
	}
	for _, id := range groupIDs {
		if _, ok := target[id]; ok {
			return true
		}
	}
	return false
}

func formatAccountGroupNames(groupIDs []int64, names map[int64]string) string {
	if len(groupIDs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(groupIDs))
	for _, id := range groupIDs {
		if label := strings.TrimSpace(names[id]); label != "" {
			parts = append(parts, label)
		} else {
			parts = append(parts, fmt.Sprintf("#%d", id))
		}
	}
	return strings.Join(parts, ", ")
}

func valueTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func applyNativeCooldownSignals(accounts []accountSnapshot, metrics map[int64]Metrics, now time.Time) {
	if metrics == nil {
		return
	}
	for _, account := range accounts {
		var until *time.Time
		var reason string
		pick := func(t *time.Time, r string) {
			if t == nil || t.IsZero() || !t.After(now) {
				return
			}
			if until == nil || t.After(*until) {
				cp := *t
				until = &cp
				reason = r
			}
		}
		pick(account.RateLimitResetAt, "rate_limit")
		pick(account.OverloadUntil, "overload")
		if !strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix) {
			pick(account.TempUntil, "temp_unschedulable")
		}
		if until == nil && account.AutoPauseOnExpired && account.ExpiresAt != nil && !account.ExpiresAt.IsZero() && !account.ExpiresAt.After(now) {
			cp := *account.ExpiresAt
			until = &cp
			reason = "expired"
		}
		if until == nil {
			continue
		}
		m := metrics[account.ID]
		m.NativeCooldownActive = true
		m.NativeCooldownUntil = until
		m.NativeCooldownReason = reason
		metrics[account.ID] = m
	}
}

// ExtractOAuthQuotaSignal parses Sub2API OAuth quota utilization hints stored in
// accounts.extra and computes the tightest remaining quota percentage.
func ExtractOAuthQuotaSignal(extraJSON string, sessionWindowEnd *time.Time, now time.Time) (*float64, *time.Time) {
	raw := strings.TrimSpace(extraJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return nil, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || len(payload) == 0 {
		return nil, nil
	}

	type candidate struct {
		remainingPct float64
		resetAt      *time.Time
	}
	candidates := make([]candidate, 0, 3)

	collect := func(usedKey, resetKey string) {
		usedRaw, ok := payload[usedKey]
		if !ok || usedRaw == nil {
			return
		}
		usedVal, ok := parseFloatAny(usedRaw)
		if !ok || math.IsNaN(usedVal) || math.IsInf(usedVal, 0) {
			return
		}
		// Normalize 0..1 fractions (e.g. grok_sched_utilization = 0.86) to 0..100%.
		if usedVal > 0 && usedVal <= 1 {
			usedVal *= 100
		}
		var resetAt *time.Time
		if resetKey != "" {
			if resetRaw, hasReset := payload[resetKey]; hasReset {
				resetAt = parseTimeAny(resetRaw)
			}
		}
		if resetAt == nil && sessionWindowEnd != nil && !sessionWindowEnd.IsZero() {
			cp := *sessionWindowEnd
			resetAt = &cp
		}
		if resetAt != nil && !resetAt.After(now) {
			return
		}
		rem := clampFloat(100-usedVal, 0, 100)
		candidates = append(candidates, candidate{remainingPct: rem, resetAt: resetAt})
	}

	collect("codex_5h_used_percent", "codex_5h_reset_at")
	collect("codex_7d_used_percent", "codex_7d_reset_at")
	collect("grok_sched_utilization", "grok_sched_reset_at")

	if len(candidates) == 0 {
		return nil, nil
	}
	best := candidates[0]
	for _, item := range candidates[1:] {
		if item.remainingPct < best.remainingPct {
			best = item
		}
	}
	rem := best.remainingPct
	return &rem, best.resetAt
}

func applyOAuthQuotaSignals(accounts []accountSnapshot, metrics map[int64]Metrics, now time.Time) {
	if metrics == nil {
		return
	}
	for _, account := range accounts {
		remPct, resetAt := ExtractOAuthQuotaSignal(account.ExtraJSON, account.SessionWindowEnd, now)
		if remPct == nil {
			continue
		}
		m := metrics[account.ID]
		m.QuotaRemainingPct = remPct
		m.QuotaResetAt = resetAt
		if *remPct < 15 {
			m.QuotaLow = true
		}
		if resetAt != nil && resetAt.After(now) && resetAt.Sub(now) <= 2*time.Hour && *remPct >= 35 {
			m.QuotaExpiringSoon = true
		}
		metrics[account.ID] = m
	}
}

func applyGroupContextSignals(accounts []accountSnapshot, metrics map[int64]Metrics, _ config.AdaptiveDispatchConfig, weightedLB bool, _ time.Time) {
	if metrics == nil {
		return
	}
	groupTTFTs := map[int64][]int64{}
	groupMinPri := map[int64]int64{}
	groupMaxPri := map[int64]int64{}

	for _, account := range accounts {
		m := metrics[account.ID]
		for _, gid := range account.GroupIDs {
			if m.LongTTFTP90Ms > 0 {
				groupTTFTs[gid] = append(groupTTFTs[gid], m.LongTTFTP90Ms)
			}
			if _, exists := groupMinPri[gid]; !exists || account.Priority < groupMinPri[gid] {
				groupMinPri[gid] = account.Priority
			}
			if _, exists := groupMaxPri[gid]; !exists || account.Priority > groupMaxPri[gid] {
				groupMaxPri[gid] = account.Priority
			}
		}
	}
	groupMedianTTFT := make(map[int64]int64, len(groupTTFTs))
	for gid, values := range groupTTFTs {
		groupMedianTTFT[gid] = medianInt64(values)
	}

	for _, account := range accounts {
		m := metrics[account.ID]
		m.GroupWeightedLB = weightedLB
		var minPri, maxPri int64
		var baselines []int64
		for i, gid := range account.GroupIDs {
			if med := groupMedianTTFT[gid]; med > 0 {
				baselines = append(baselines, med)
			}
			if gMin, ok := groupMinPri[gid]; ok && (i == 0 || gMin < minPri) {
				minPri = gMin
			}
			if gMax, ok := groupMaxPri[gid]; ok && (i == 0 || gMax > maxPri) {
				maxPri = gMax
			}
		}
		if len(baselines) > 0 {
			m.GroupTTFTBaselineMs = medianInt64(baselines)
		}
		m.GroupMinPriority = minPri
		m.GroupMaxPriority = maxPri
		metrics[account.ID] = m
	}
}

func applyChannelFailureAggregation(accounts []accountSnapshot, metrics map[int64]Metrics) {
	if metrics == nil {
		return
	}
	type channelAgg struct {
		accountIDs     []int64
		failingAccount int
	}
	byKey := map[string]*channelAgg{}
	for _, account := range accounts {
		key := resolveDispatchChannelKey(account)
		if key == "" {
			continue
		}
		m := metrics[account.ID]
		m.ChannelKey = key
		metrics[account.ID] = m

		agg, ok := byKey[key]
		if !ok {
			agg = &channelAgg{}
			byKey[key] = agg
		}
		agg.accountIDs = append(agg.accountIDs, account.ID)
		if m.HardErrors1m+m.SoftErrors1m >= 2 || (m.Attempts1m >= 3 && m.SourceErrorRate1m >= 0.2) {
			agg.failingAccount++
		}
	}

	for _, agg := range byKey {
		if agg.failingAccount < 2 {
			continue
		}
		for _, id := range agg.accountIDs {
			m := metrics[id]
			m.ChannelDegraded = true
			m.ChannelFailingAccounts = agg.failingAccount
			metrics[id] = m
		}
	}
}

func resolveDispatchChannelKey(account accountSnapshot) string {
	if strings.TrimSpace(account.ChannelKey) != "" {
		return strings.TrimSpace(account.ChannelKey)
	}
	if account.ChannelID > 0 {
		return fmt.Sprintf("channel:%d", account.ChannelID)
	}
	if raw := strings.TrimSpace(account.ExtraJSON); raw != "" && raw != "{}" {
		var payload map[string]any
		if json.Unmarshal([]byte(raw), &payload) == nil {
			if binding, ok := payload["ohlao_upstream_binding"].(map[string]any); ok {
				if name := strings.TrimSpace(fmt.Sprint(binding["channel_name"])); name != "" && name != "<nil>" {
					return "channel:" + name
				}
				if cid := strings.TrimSpace(fmt.Sprint(binding["channel_id"])); cid != "" && cid != "<nil>" && cid != "0" {
					return "channel:" + cid
				}
				if siteURL := strings.TrimSpace(fmt.Sprint(binding["site_url"])); siteURL != "" && siteURL != "<nil>" {
					if u, err := url.Parse(siteURL); err == nil && u.Host != "" {
						return "host:" + strings.ToLower(u.Host)
					}
				}
			}
		}
	}
	if rawURL := strings.TrimSpace(account.BaseURL); rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
			return "host:" + strings.ToLower(u.Host)
		}
	}
	return ""
}

func applyEWMAAndStickyGrace(row storage.AdaptiveDispatchState, metrics *Metrics, _ time.Time) {
	if metrics == nil {
		return
	}
	const alpha = 0.35
	if row.EWMAErrorRate <= 0 && row.Attempts1m == 0 && row.Attempts15m == 0 {
		metrics.EWMAErrorRate = metrics.SourceErrorRate1m
	} else {
		metrics.EWMAErrorRate = alpha*metrics.SourceErrorRate1m + (1-alpha)*row.EWMAErrorRate
	}

	currTTFT := float64(metrics.ShortTTFTP90Ms)
	if currTTFT <= 0 {
		currTTFT = float64(metrics.LongTTFTP90Ms)
	}
	if row.EWMATTFTMs <= 0 {
		metrics.EWMATTFTMs = currTTFT
	} else if currTTFT > 0 {
		metrics.EWMATTFTMs = alpha*currTTFT + (1-alpha)*row.EWMATTFTMs
	} else {
		metrics.EWMATTFTMs = row.EWMATTFTMs
	}

	// Accounts actively serving sticky-session traffic with zero hard failures receive
	// a 1.5x jitter tolerance margin so brief hiccups do not prematurely thrash sessions.
	if metrics.HardErrors1m == 0 && metrics.Successes1m >= 3 && metrics.Successes15m >= 10 {
		metrics.StickyGraceActive = true
	}
}

func channelAlertCooldownID(channelKey string) uint {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(channelKey)))
	return uint(0x80000000 | (h.Sum32() & 0x7fffffff))
}

func medianInt64(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]int64, len(values))
	copy(sorted, values)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

func parseFloatAny(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		trimmed := strings.TrimSuffix(strings.TrimSpace(v), "%")
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func parseTimeAny(raw any) *time.Time {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		if sec, err := strconv.ParseInt(trimmed, 10, 64); err == nil && sec > 0 {
			if sec > 1_000_000_000_000 {
				t := time.UnixMilli(sec)
				return &t
			}
			t := time.Unix(sec, 0)
			return &t
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, trimmed); err == nil {
				return &t
			}
		}
	case float64:
		if v > 0 {
			sec := int64(v)
			if sec > 1_000_000_000_000 {
				t := time.UnixMilli(sec)
				return &t
			}
			t := time.Unix(sec, 0)
			return &t
		}
	case int64:
		if v > 0 {
			t := time.Unix(v, 0)
			return &t
		}
	}
	return nil
}
