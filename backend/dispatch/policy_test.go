package dispatch

import (
	"context"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestClassifyError(t *testing.T) {
	tests := []struct {
		name   string
		sample ErrorSample
		want   ErrorClass
	}{
		{name: "client 400", sample: ErrorSample{StatusCode: 400, ErrorOwner: "client"}, want: ErrorIgnored},
		{name: "client 401", sample: ErrorSample{StatusCode: 401, ErrorOwner: "client"}, want: ErrorIgnored},
		{name: "provider 403 hidden by gateway", sample: ErrorSample{StatusCode: 502, UpstreamStatusCode: 403, ErrorOwner: "provider"}, want: ErrorSourceHard},
		{name: "recovered provider 403", sample: ErrorSample{StatusCode: 200, UpstreamStatusCode: 403, ErrorOwner: "provider"}, want: ErrorSourceHard},
		{name: "provider 502", sample: ErrorSample{StatusCode: 502, UpstreamStatusCode: 502, ErrorOwner: "provider"}, want: ErrorSourceSoft},
		{name: "provider 429", sample: ErrorSample{StatusCode: 200, UpstreamStatusCode: 429, ErrorOwner: "provider"}, want: ErrorRateLimit},
		{name: "model missing", sample: ErrorSample{StatusCode: 404, ErrorOwner: "platform", Message: "model_not_found"}, want: ErrorModelOnly},
		{name: "group image capability missing", sample: ErrorSample{StatusCode: 403, ErrorOwner: "provider", Message: "Image generation is not enabled for this group"}, want: ErrorModelOnly},
		{name: "localized image capability missing", sample: ErrorSample{StatusCode: 403, ErrorOwner: "provider", Message: "当前 API Key 所属分组未开启生图能力"}, want: ErrorModelOnly},
		{name: "provider 403 balance remains hard", sample: ErrorSample{StatusCode: 403, ErrorOwner: "provider", Message: "Insufficient account balance"}, want: ErrorSourceHard},
		{name: "provider 400 balance is hard", sample: ErrorSample{StatusCode: 400, ErrorOwner: "provider", Message: "Insufficient balance"}, want: ErrorSourceHard},
		{name: "upstream quota exhausted is hard", sample: ErrorSample{StatusCode: 400, ErrorSource: "upstream_response", Message: "quota exhausted"}, want: ErrorSourceHard},
		{name: "client balance message remains ignored", sample: ErrorSample{StatusCode: 400, ErrorOwner: "client", Message: "Insufficient balance"}, want: ErrorIgnored},
		{name: "dns failure", sample: ErrorSample{StatusCode: 502, ErrorOwner: "provider", NetworkErrorType: "dns: no such host"}, want: ErrorSourceHard},
		{name: "expired certificate", sample: ErrorSample{StatusCode: 502, ErrorOwner: "provider", Message: "x509: certificate has expired"}, want: ErrorSourceHard},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyError(tt.sample); got != tt.want {
				t.Fatalf("ClassifyError() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPolicyTransitionsAndRecovery(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{})
	now := time.Now()

	opened := policy.Evaluate(StateHealthy, time.Time{}, Metrics{
		Attempts1m: 20, HardErrors1m: 10, SourceErrorRate1m: 0.5,
	}, now)
	if opened.State != StateOpen {
		t.Fatalf("state = %q, want open", opened.State)
	}

	halfOpen := policy.Evaluate(StateOpen, now.Add(-6*time.Minute), Metrics{}, now)
	if halfOpen.State != StateHalfOpen {
		t.Fatalf("state = %q, want half_open", halfOpen.State)
	}

	observed := policy.Evaluate(StateHalfOpen, now, Metrics{Successes1m: 3}, now)
	if observed.State != StateObserve {
		t.Fatalf("state = %q, want observe", observed.State)
	}

	healthy := policy.Evaluate(StateObserve, now, Metrics{
		Successes15m: 10, Attempts15m: 10, SourceErrorRate15m: 0,
	}, now)
	if healthy.State != StateHealthy {
		t.Fatalf("state = %q, want healthy", healthy.State)
	}
}

func TestFiveHundredsDegradeWithoutOpening(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{})
	result := policy.Evaluate(StateHealthy, time.Time{}, Metrics{
		Attempts1m: 20, SoftErrors1m: 12, SourceErrorRate1m: 0.6,
	}, time.Now())
	if result.State != StateDegraded {
		t.Fatalf("state = %q, want degraded", result.State)
	}
}

func TestConsecutiveFiveHundredsOpenCircuit(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{})
	result := policy.Evaluate(StateDegraded, time.Time{}, Metrics{
		Attempts1m: 8, SoftErrors1m: 8, SourceErrorRate1m: 1, ConsecutiveFailures: 8,
	}, time.Now())
	if result.State != StateOpen {
		t.Fatalf("state = %q, want open", result.State)
	}
}

func TestPriorityOnlyMovesTowardLowerPreference(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{})
	if got := policy.PriorityForState(20, StateDegraded); got != 600 {
		t.Fatalf("degraded priority = %d, want 600", got)
	}
	if got := policy.PriorityForState(999, StateHealthy); got != 999 {
		t.Fatalf("healthy priority = %d, want baseline 999", got)
	}
	if got := policy.PriorityForState(900, StateObserve); got != 900 {
		t.Fatalf("observe priority = %d, want baseline 900", got)
	}
}

func TestObjectivePriorityPromotesOnlyProfitableHealthyAccount(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "performance"})
	priority, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitSamples1h:    20,
		Successes15m:       10,
		ProfitKnown:        true,
		ProfitMargin1h:     0.55,
		LongTTFTP90Ms:      4_000,
		SourceErrorRate15m: 0,
	})
	if priority != 20 || reason == "" {
		t.Fatalf("objective priority = %d, reason=%q", priority, reason)
	}
	if priority, reason := policy.PriorityForObjective(999, StateHealthy, Metrics{
		ProfitSamples1h: 20, ProfitKnown: true, ProfitMargin1h: 0.55, LongTTFTP90Ms: 4_000,
	}); priority != 999 || reason != "" {
		t.Fatalf("reserved priority was promoted: %d, %q", priority, reason)
	}
	if priority, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitSamples1h: 20, ProfitKnown: false, LongTTFTP90Ms: 4_000,
	}); priority != 100 || reason != "" {
		t.Fatalf("incomplete cost data was promoted: %d, %q", priority, reason)
	}
}

func TestProfitProfileRequiresStableCostCompleteAccount(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "profit"})
	priority, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitSamples1h:    20,
		Successes15m:       10,
		ProfitKnown:        true,
		ProfitMargin1h:     0.72,
		ProfitPerRequest1h: 0.024,
		LongTTFTP90Ms:      4_000,
		SourceErrorRate15m: 0.01,
	})
	if priority != 26 || reason == "" {
		t.Fatalf("profit priority = %d, reason=%q", priority, reason)
	}
	if priority, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitSamples1h: 20, Successes15m: 10, ProfitKnown: true, ProfitMargin1h: 0.72, ProfitPerRequest1h: 0.024, LongTTFTP90Ms: 4_000, SourceErrorRate15m: 0.08,
	}); priority != 100 || reason != "" {
		t.Fatalf("unstable account was promoted: %d, %q", priority, reason)
	}
	lowerMarginPriority, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitSamples1h: 20, Successes15m: 10, ProfitKnown: true, ProfitMargin1h: 0.54, ProfitPerRequest1h: 0.018, LongTTFTP90Ms: 4_000, SourceErrorRate15m: 0.01,
	})
	if reason == "" || lowerMarginPriority <= priority {
		t.Fatalf("lower margin priority = %d, want lower preference than %d", lowerMarginPriority, priority)
	}
}

func TestConfirmationWindowHoldsNonCriticalTransitions(t *testing.T) {
	now := time.Now()
	row := storage.AdaptiveDispatchState{State: string(StateHealthy)}
	cfg := config.AdaptiveDispatchConfig{ConfirmationSeconds: 300}.WithDefaults()
	next := Evaluation{State: StateDegraded, Reason: "source failures exceeded degrade threshold"}

	if got := confirmEvaluation(cfg, &row, next, now); got.State != StateHealthy || row.CandidateState != string(StateDegraded) {
		t.Fatalf("first signal was not held: result=%#v row=%#v", got, row)
	}
	if got := confirmEvaluation(cfg, &row, next, now.Add(4*time.Minute)); got.State != StateHealthy {
		t.Fatalf("early signal was applied: %#v", got)
	}
	if got := confirmEvaluation(cfg, &row, next, now.Add(5*time.Minute)); got.State != StateDegraded || row.CandidateState != "" {
		t.Fatalf("confirmed signal was not applied: result=%#v row=%#v", got, row)
	}

	open := confirmEvaluation(cfg, &row, Evaluation{State: StateOpen, Reason: "hard failures"}, now.Add(5*time.Minute+time.Second))
	if open.State != StateOpen {
		t.Fatalf("hard-open protection was delayed: %#v", open)
	}
}

func TestPauseProtection(t *testing.T) {
	available := map[int64]int{1: 2, 2: 1}
	if reason := PauseProtectionReason([]int64{1}, available); reason != "" {
		t.Fatalf("unexpected protection: %s", reason)
	}
	if reason := PauseProtectionReason([]int64{1, 2}, available); reason == "" {
		t.Fatal("expected last-source protection")
	}
	if reason := PauseProtectionReason(nil, available); reason == "" {
		t.Fatal("expected ungrouped protection")
	}
}

func TestPauseProtectionKeepsConfiguredMinimum(t *testing.T) {
	available := map[int64]int{1: 2}
	if reason := PauseProtectionReasonWithMinimum([]int64{1}, available, 2); reason == "" {
		t.Fatal("expected two-source minimum protection")
	}
	available[1] = 3
	if reason := PauseProtectionReasonWithMinimum([]int64{1}, available, 2); reason != "" {
		t.Fatalf("unexpected protection with three available sources: %s", reason)
	}
}

func TestQueueGuardBlocksPausePlan(t *testing.T) {
	now := time.Now()
	service := &Service{
		cfg: config.AdaptiveDispatchConfig{
			Mode:                 "shadow",
			AutoPause:            true,
			MinAvailablePerGroup: 1,
			QueueDepthThreshold:  100,
		}.WithDefaults(),
		queueGuardActive: true,
		queueDepth:       150,
	}
	account := accountSnapshot{Status: "active", Schedulable: true, Priority: 100, GroupIDs: []int64{1}}
	plan := service.planAction(account, storage.AdaptiveDispatchState{}, Evaluation{State: StateOpen}, Metrics{}, map[int64]int{1: 3}, now)
	if !plan.pauseBlocked || !plan.blocked || !plan.proposedAvailable {
		t.Fatalf("queue guard did not block pause: %#v", plan)
	}
}

func TestObserveModePlansFullActionWithoutWriteConnection(t *testing.T) {
	now := time.Now()
	service := &Service{cfg: config.AdaptiveDispatchConfig{
		Mode:                 "observe",
		AutoPriority:         true,
		AutoPause:            true,
		AutoRecover:          true,
		MinAvailablePerGroup: 1,
	}.WithDefaults()}
	account := accountSnapshot{
		ID:          7,
		Name:        "observe-source",
		Status:      "active",
		Schedulable: true,
		Priority:    20,
		GroupIDs:    []int64{1},
	}
	row := storage.AdaptiveDispatchState{
		AccountID:           account.ID,
		State:               string(StateHealthy),
		RecommendedState:    string(StateOpen),
		BaselinePriority:    20,
		HasBaselinePriority: true,
	}
	metrics := Metrics{Attempts1m: 20, Successes1m: 10, HardErrors1m: 10, ShortTTFTP90Ms: 1000}
	available := map[int64]int{1: 2}

	if err := service.apply(context.Background(), account, &row, Evaluation{State: StateOpen, Reason: "open threshold"}, metrics, available, nil, nil, now); err != nil {
		t.Fatalf("observe apply: %v", err)
	}
	if row.ActionApplied {
		t.Fatal("observe action was marked as applied")
	}
	if row.ActualPriority != 20 || row.PlannedPriority != 999 {
		t.Fatalf("priority comparison = %d -> %d, want 20 -> 999", row.ActualPriority, row.PlannedPriority)
	}
	if !row.ActualAvailable || row.PlannedAvailable || row.PlannedAction != "priority_pause" || !row.PlannedChanged {
		t.Fatalf("unexpected planned state: %#v", row)
	}
}

func TestObserveModeRespectsLastSourceProtection(t *testing.T) {
	now := time.Now()
	service := &Service{cfg: config.AdaptiveDispatchConfig{Mode: "observe", AutoPriority: true, AutoPause: true}.WithDefaults()}
	account := accountSnapshot{ID: 8, Status: "active", Schedulable: true, Priority: 20, GroupIDs: []int64{1}}
	row := storage.AdaptiveDispatchState{AccountID: account.ID, State: string(StateHealthy), BaselinePriority: 20, HasBaselinePriority: true}
	available := map[int64]int{1: 1}

	if err := service.apply(context.Background(), account, &row, Evaluation{State: StateOpen, Reason: "open threshold"}, Metrics{}, available, nil, nil, now); err != nil {
		t.Fatalf("observe apply: %v", err)
	}
	if !row.PlannedBlocked || !row.PlannedAvailable || row.PlannedAction != "blocked" {
		t.Fatalf("last source was not protected: %#v", row)
	}
	if available[1] != 1 {
		t.Fatalf("unexpected available mutation: %d", available[1])
	}
}

func TestPriorityModeStillRecoversAutoPause(t *testing.T) {
	now := time.Now()
	service := &Service{cfg: config.AdaptiveDispatchConfig{Mode: "priority", AutoPriority: true, AutoRecover: true}.WithDefaults()}
	account := accountSnapshot{
		ID:          9,
		Status:      "active",
		Schedulable: true,
		Priority:    999,
		GroupIDs:    []int64{1},
		TempReason:  autoPausePrefix + " state=open",
		TempUntil:   ptrTime(now.Add(time.Minute)),
	}
	row := storage.AdaptiveDispatchState{AccountID: account.ID, BaselinePriority: 20, HasBaselinePriority: true, PauseApplied: true}
	plan := service.planAction(account, row, Evaluation{State: StateHealthy, Reason: "healthy"}, Metrics{}, map[int64]int{1: 1}, now)
	if !plan.recoveryCandidate || plan.pauseCandidate {
		t.Fatalf("priority mode recovery plan = %#v", plan)
	}
}

func TestPolicyIdleCooldownBreaksDeadlocks(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{CooldownSeconds: 300}.WithDefaults())
	now := time.Now()

	halfToObserve := policy.Evaluate(StateHalfOpen, now.Add(-6*time.Minute), Metrics{}, now)
	if halfToObserve.State != StateObserve {
		t.Fatalf("half_open idle cooldown = %q, want observe", halfToObserve.State)
	}

	degradedToObserve := policy.Evaluate(StateDegraded, now.Add(-6*time.Minute), Metrics{}, now)
	if degradedToObserve.State != StateObserve {
		t.Fatalf("degraded idle cooldown = %q, want observe", degradedToObserve.State)
	}

	observeWait := policy.Evaluate(StateObserve, now.Add(-6*time.Minute), Metrics{}, now)
	if observeWait.State != StateObserve {
		t.Fatalf("observe before 2*cooldown = %q, want observe", observeWait.State)
	}

	observeToHealthy := policy.Evaluate(StateObserve, now.Add(-11*time.Minute), Metrics{}, now)
	if observeToHealthy.State != StateHealthy {
		t.Fatalf("observe idle cooldown = %q, want healthy", observeToHealthy.State)
	}

	lowBalanceObserve := policy.Evaluate(StateObserve, now.Add(-15*time.Minute), Metrics{LowBalance: true}, now)
	if lowBalanceObserve.State != StateObserve {
		t.Fatalf("low-balance observe should stay observe, got %q", lowBalanceObserve.State)
	}
}

func TestPolicyLowMarginSoftDemotesHealthyAccount(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "profit"}.WithDefaults())
	demoted, reason := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:        true,
		ProfitSamples1h:    20,
		LongTTFTP90Ms:      3_000,
		ProfitMargin1h:     0.05,
		ProfitPerRequest1h: 0.001,
		CostSource:         "realtime_1h",
	})
	if demoted != 180 || reason == "" {
		t.Fatalf("low margin soft demote = (%d, %q), want (180, non-empty)", demoted, reason)
	}

	promotedContract, reasonContract := policy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:    true,
		ProfitMargin1h: 0.72,
		CostSource:     "contract_ratio",
	})
	if promotedContract >= 100 || reasonContract == "" {
		t.Fatalf("contract_ratio profitable account should promote below 100, got (%d, %q)", promotedContract, reasonContract)
	}
}

func TestClassifyErrorProviderTimeoutAndEOF(t *testing.T) {
	if got := ClassifyError(ErrorSample{StatusCode: 499, ErrorOwner: "provider"}); got != ErrorSourceSoft {
		t.Fatalf("provider 499 = %q, want source_soft", got)
	}
	if got := ClassifyError(ErrorSample{StatusCode: 499, ErrorOwner: "client"}); got != ErrorIgnored {
		t.Fatalf("client 499 = %q, want ignored", got)
	}
	if got := ClassifyError(ErrorSample{StatusCode: 504, ErrorOwner: "provider", Message: "context deadline exceeded"}); got != ErrorSourceHard {
		t.Fatalf("deadline exceeded = %q, want source_hard", got)
	}
	if got := ClassifyError(ErrorSample{StatusCode: 502, ErrorOwner: "provider", Message: "unexpected EOF"}); got != ErrorSourceHard {
		t.Fatalf("unexpected EOF = %q, want source_hard", got)
	}
}

func TestPolicyRateLimitDegradesWithoutOpeningAndSmoothBalancedGradient(t *testing.T) {
	policy := NewPolicy(config.AdaptiveDispatchConfig{}.WithDefaults())
	now := time.Now()

	res := policy.Evaluate(StateHealthy, time.Time{}, Metrics{
		Attempts1m:        20,
		RateLimitErrors1m: 12,
	}, now)
	if res.State != StateDegraded {
		t.Fatalf("sustained 429 state = %q, want degraded (never open)", res.State)
	}
	stillDegraded := policy.Evaluate(StateDegraded, time.Time{}, Metrics{
		Attempts1m:         20,
		RateLimitErrors1m:  2,
		RateLimitErrors15m: 15,
	}, now)
	if stillDegraded.State != StateDegraded {
		t.Fatalf("15m accumulated 429 state = %q, want degraded (not open)", stillDegraded.State)
	}

	balancedPolicy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "balanced"}.WithDefaults())
	topPriority, _ := balancedPolicy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:     true,
		ProfitSamples1h: 20,
		ProfitMargin1h:  0.65,
		LongTTFTP90Ms:   2_000,
	})
	midPriority, _ := balancedPolicy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:        true,
		ProfitSamples1h:    20,
		ProfitMargin1h:     0.40,
		LongTTFTP90Ms:      10_000,
		RateLimitErrors15m: 10,
	})
	if topPriority >= midPriority || topPriority < 25 || midPriority > 80 {
		t.Fatalf("balanced gradient expected top(%d) < mid(%d) inside [25, 80]", topPriority, midPriority)
	}
}

func ptrTime(value time.Time) *time.Time { return &value }

func ptrFloat(value float64) *float64 { return &value }

func TestPolicySub2APIGentleEnhancements(t *testing.T) {
	cfg := config.AdaptiveDispatchConfig{}.WithDefaults()
	policy := NewPolicy(cfg)
	now := time.Now()

	// 1. Native cooldown skips degradation and retains current state.
	nativeRes := policy.Evaluate(StateObserve, now.Add(-time.Minute), Metrics{
		NativeCooldownActive: true,
		NativeCooldownReason: "rate_limit",
		ConsecutiveHard:      5,
	}, now)
	if nativeRes.State != StateObserve {
		t.Fatalf("native cooldown changed state to %q, want observe", nativeRes.State)
	}

	// 2. High EWMA error rate delays premature recovery from degraded.
	holdDegraded := policy.Evaluate(StateDegraded, now.Add(-20*time.Minute), Metrics{
		Successes15m:       cfg.StableSuccesses15m + 10,
		SourceErrorRate15m: cfg.RecoveryErrorRate15m / 2,
		EWMAErrorRate:      cfg.RecoveryErrorRate15m + 0.05,
	}, now)
	if holdDegraded.State != StateDegraded {
		t.Fatalf("elevated EWMA recovered prematurely to %q, want degraded", holdDegraded.State)
	}

	// 3. OAuth low quota gently demotes to observe rather than opening.
	remPct := 8.5
	quotaRes := policy.Evaluate(StateHealthy, now.Add(-time.Minute), Metrics{
		QuotaRemainingPct: &remPct,
		QuotaLow:          true,
	}, now)
	if quotaRes.State != StateObserve {
		t.Fatalf("low oauth quota state = %q, want observe", quotaRes.State)
	}

	// 4. Channel degradation lowers minimum request sample gate by half (floor 3).
	if got := policy.effectiveMinRequests1m(Metrics{ChannelDegraded: false}); got != cfg.MinRequests1m {
		t.Fatalf("normal min requests = %d, want %d", got, cfg.MinRequests1m)
	}
	if got := policy.effectiveMinRequests1m(Metrics{ChannelDegraded: true}); got >= cfg.MinRequests1m || got < 3 {
		t.Fatalf("channel degraded min requests = %d, want in [3, %d)", got, cfg.MinRequests1m)
	}

	// 5. Group-relative speed score favors accounts faster than GroupTTFTBaselineMs and expiring quota.
	balancedPolicy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "balanced"}.WithDefaults())
	fastPri, _ := balancedPolicy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:         true,
		ProfitSamples1h:     100,
		ProfitMargin1h:      0.55,
		GroupTTFTBaselineMs: 4000,
		LongTTFTP90Ms:       2500,
		QuotaExpiringSoon:   true,
	})
	slowPri, _ := balancedPolicy.PriorityForObjective(100, StateHealthy, Metrics{
		ProfitKnown:         true,
		ProfitSamples1h:     100,
		ProfitMargin1h:      0.55,
		GroupTTFTBaselineMs: 4000,
		LongTTFTP90Ms:       8000,
	})
	if fastPri >= slowPri {
		t.Fatalf("expected faster/expiring account priority (%d) < slower account (%d)", fastPri, slowPri)
	}

	// 6. Group-bounded degradation priority keeps relative ordering within group ceiling.
	degradedPri := policy.PriorityForStateInGroup(20, StateDegraded, Metrics{
		GroupMaxPriority: 60,
	})
	if degradedPri <= 20 || degradedPri > 999 {
		t.Fatalf("PriorityForStateInGroup degraded priority out of range: %d", degradedPri)
	}
}
