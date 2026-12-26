package dispatch

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
)

type fakeSub2Writer struct {
	priorityCalls []int64
	pausedCalls   []int64
	clearedCalls  []int64
}

func (f *fakeSub2Writer) Mode() string { return "fake" }

func (f *fakeSub2Writer) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*sub2api.AccountSchedulableResult, error) {
	return &sub2api.AccountSchedulableResult{ID: accountID, Schedulable: schedulable}, nil
}

func (f *fakeSub2Writer) SetAccountActive(ctx context.Context, accountID int64, active bool, reason string) (*sub2api.AccountActiveResult, error) {
	return &sub2api.AccountActiveResult{ID: accountID, Active: active}, nil
}

func (f *fakeSub2Writer) SetAccountPriority(ctx context.Context, accountID int64, priority int64, reason string) (*sub2api.AccountPriorityResult, error) {
	f.priorityCalls = append(f.priorityCalls, accountID*1000+priority)
	return &sub2api.AccountPriorityResult{ID: accountID, Priority: priority}, nil
}

func (f *fakeSub2Writer) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	f.pausedCalls = append(f.pausedCalls, accountID)
	return nil
}

func (f *fakeSub2Writer) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	f.clearedCalls = append(f.clearedCalls, accountID)
	return true, nil
}

func (f *fakeSub2Writer) SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*sub2api.GroupRateResult, error) {
	return &sub2api.GroupRateResult{GroupName: groupName, RateMultiplier: rateMultiplier}, nil
}

func (f *fakeSub2Writer) RemoveAccountFromGroup(ctx context.Context, accountID, groupID int64, reason string, outboxPayload map[string]any) (bool, int, error) {
	return true, 0, nil
}

func (f *fakeSub2Writer) RestoreAccountToGroup(ctx context.Context, accountID, groupID int64, priority int, reason string, outboxPayload map[string]any) (bool, error) {
	return true, nil
}

func (f *fakeSub2Writer) ClearLegacyRateGuardPause(ctx context.Context, accountID int64, reasonPrefixes []string, invertedGroupIDs []int64, outboxPayload map[string]any) (bool, error) {
	return true, nil
}

func (f *fakeSub2Writer) UpsertSchedulerSettings(ctx context.Context, settings map[string]string, outboxPayload map[string]any) error {
	return nil
}

func openDispatchTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "dispatch.db"),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sqlDB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestShortMetricWindowAlignsWithCronPeriod(t *testing.T) {
	if got := shortMetricWindowSeconds("*/30 * * * * *"); got != 60 {
		t.Fatalf("30s cron window = %d, want 60", got)
	}
	if got := shortMetricWindowSeconds("0 */5 * * * *"); got != 600 {
		t.Fatalf("5m cron window = %d, want 600", got)
	}
	if got := shortMetricWindowSeconds("0 */2 * * * *"); got != 240 {
		t.Fatalf("2m cron window = %d, want 240", got)
	}
}

func TestServiceObservePlansWithoutMutatingAndHalfOpenProbesAndGrayRollout(t *testing.T) {
	db := openDispatchTestDB(t)
	now := time.Now()
	lowBalance := 3.5
	if err := db.Create(&storage.Channel{
		Name:             "DemoUpstream",
		Type:             "newapi",
		SiteURL:          "https://upstream.example.com",
		MonitorEnabled:   true,
		BalanceThreshold: 10.0,
		LastBalance:      &lowBalance,
	}).Error; err != nil {
		t.Fatalf("seed low balance channel: %v", err)
	}

	// Pre-seed one half_open account whose cooldown has elapsed.
	store := storage.NewAdaptiveDispatchStates(db)
	past := now.Add(-10 * time.Minute)
	if err := store.Save(context.Background(), &storage.AdaptiveDispatchState{
		AccountID:        2,
		AccountName:      "HALF-OPEN-02",
		State:            string(StateOpen),
		RecommendedState: string(StateOpen),
		LastTransitionAt: &past,
		BaselinePriority: 50,
	}); err != nil {
		t.Fatalf("seed half_open state: %v", err)
	}

	// Verify observe mode plans without mutating AND never calls active prober even when enabled.
	obsCfg := config.DefaultAdaptiveDispatchConfig()
	obsCfg.Mode = "observe"
	obsCfg.HalfOpenProbeEnabled = true
	obsSvc := NewService(obsCfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	obsSvc.cfg.ConfirmationSeconds = 0
	writer := &fakeSub2Writer{}
	obsSvc.SetWriter(writer)
	probedIDs := []int64{}
	obsSvc.SetProber(func(ctx context.Context, accountID int64) (bool, string) {
		probedIDs = append(probedIDs, accountID)
		return true, "ok"
	})
	obsSvc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		return &snapshotBundle{
			Accounts: []accountSnapshot{
				{ID: 1, Name: "DemoUpstream-01", Status: "active", Schedulable: true, Priority: 20, ChannelID: 1, GroupIDs: []int64{10}},
				{ID: 2, Name: "HALF-OPEN-02", Status: "active", Schedulable: true, Priority: 999, GroupIDs: []int64{20}},
			},
			Metrics: map[int64]Metrics{
				1: {Successes1m: 10, Successes15m: 50},
				2: {Successes1m: 0, Successes15m: 10},
			},
			GroupNames: map[int64]string{10: "grp-a", 20: "grp-b"},
		}, nil
	}

	if err := obsSvc.Run(context.Background()); err != nil {
		t.Fatalf("observe run: %v", err)
	}
	if len(writer.priorityCalls) != 0 || len(writer.pausedCalls) != 0 {
		t.Fatalf("observe mode must not mutate sub2api, got calls %+v", writer)
	}
	if len(probedIDs) != 0 {
		t.Fatalf("observe mode must not call active prober, got %v", probedIDs)
	}
	states, _ := store.List(context.Background())
	byID := map[int64]storage.AdaptiveDispatchState{}
	for _, st := range states {
		byID[st.AccountID] = st
	}
	if byID[1].RecommendedState != string(StateObserve) || !byID[1].PlannedChanged || byID[1].PlannedPriority != 300 {
		t.Fatalf("expected account 1 low-balance observe plan priority=300, got %+v", byID[1])
	}
	if byID[2].RecommendedState != string(StateHalfOpen) || byID[2].ProbeSuccesses != 0 {
		t.Fatalf("expected account 2 to remain half_open in observe mode without probing, got %+v", byID[2])
	}

	// Switch to full mode enabled ONLY for group 10; account 2 (group 20) must be gray_skip and NOT probed.
	fullCfg := config.DefaultAdaptiveDispatchConfig()
	fullCfg.Mode = "full"
	fullCfg.HalfOpenProbeEnabled = true
	fullCfg.EnabledGroupIDs = []int64{10}
	fullSvc := NewService(fullCfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fullSvc.cfg.ConfirmationSeconds = 0
	fullSvc.SetWriter(writer)
	fullSvc.SetProber(func(ctx context.Context, accountID int64) (bool, string) {
		probedIDs = append(probedIDs, accountID)
		return true, "ok"
	})
	fullSvc.loadSnapshotFn = obsSvc.loadSnapshotFn
	if err := fullSvc.Run(context.Background()); err != nil {
		t.Fatalf("full run: %v", err)
	}
	if len(writer.priorityCalls) != 1 || writer.priorityCalls[0] != 1*1000+300 {
		t.Fatalf("expected only group-10 account 1 updated to 300, got %v", writer.priorityCalls)
	}
	events, err := store.ListEvents(context.Background(), 10)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 1 || events[0].AccountID != 1 || events[0].TargetPriority != 300 || events[0].GroupNames != "grp-a" {
		t.Fatalf("unexpected dispatch events: %#v", events)
	}
	afterStates, _ := store.List(context.Background())
	for _, st := range afterStates {
		if st.AccountID == 2 && st.LastAction != "gray_skip" {
			t.Fatalf("expected account 2 gray_skip, got %q", st.LastAction)
		}
	}

	// Simulate Sub2API reflecting priority=300 and run a second cycle to ensure
	// persistent low balance does not oscillate back to healthy or re-write priority.
	fullSvc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		return &snapshotBundle{
			Accounts: []accountSnapshot{
				{ID: 1, Name: "DemoUpstream-01", Status: "active", Schedulable: true, Priority: 300, ChannelID: 1, GroupIDs: []int64{10}},
				{ID: 2, Name: "HALF-OPEN-02", Status: "active", Schedulable: true, Priority: 999, GroupIDs: []int64{20}},
			},
			Metrics: map[int64]Metrics{
				1: {Successes1m: 10, Successes15m: 50},
				2: {Successes1m: 0, Successes15m: 10},
			},
			GroupNames: map[int64]string{10: "grp-a", 20: "grp-b"},
		}, nil
	}
	if err := fullSvc.Run(context.Background()); err != nil {
		t.Fatalf("second full run: %v", err)
	}
	if len(writer.priorityCalls) != 1 {
		t.Fatalf("expected no duplicate priority write on second run, got %v", writer.priorityCalls)
	}
	afterSecondStates, _ := store.List(context.Background())
	for _, st := range afterSecondStates {
		if st.AccountID == 1 && st.RecommendedState != string(StateObserve) {
			t.Fatalf("expected account 1 to stay observe under persistent low balance, got %q", st.RecommendedState)
		}
	}
	if len(probedIDs) != 0 {
		t.Fatalf("expected non-gray account 2 never probed in full mode, got %v", probedIDs)
	}
}

func TestServiceHalfOpenProbeCooldownAnd404DoesNotReopen(t *testing.T) {
	db := openDispatchTestDB(t)
	now := time.Now()
	store := storage.NewAdaptiveDispatchStates(db)
	past := now.Add(-10 * time.Minute)
	if err := store.Save(context.Background(), &storage.AdaptiveDispatchState{
		AccountID:        101,
		AccountName:      "GRAY-HALF-OPEN",
		State:            string(StateOpen),
		RecommendedState: string(StateOpen),
		LastTransitionAt: &past,
		BaselinePriority: 50,
	}); err != nil {
		t.Fatalf("seed half_open state: %v", err)
	}

	cfg := config.DefaultAdaptiveDispatchConfig()
	cfg.Mode = "full"
	cfg.HalfOpenProbeEnabled = true
	cfg.EnabledGroupIDs = []int64{10}
	svc := NewService(cfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.cfg.ConfirmationSeconds = 0
	svc.SetWriter(&fakeSub2Writer{})
	probeCalls := 0
	svc.SetProber(func(ctx context.Context, accountID int64) (bool, string) {
		probeCalls++
		return false, `API returned 404: {"error":{"type":"model_not_found"}}`
	})
	svc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		return &snapshotBundle{
			Accounts: []accountSnapshot{
				{ID: 101, Name: "GRAY-HALF-OPEN", Status: "active", Schedulable: true, Priority: 999, GroupIDs: []int64{10}},
			},
			Metrics: map[int64]Metrics{
				101: {Successes1m: 0, Successes15m: 10},
			},
			GroupNames: map[int64]string{10: "grp-a"},
		}, nil
	}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if probeCalls != 1 {
		t.Fatalf("expected 1 probe call on first run, got %d", probeCalls)
	}
	states, _ := store.List(context.Background())
	if len(states) != 1 || states[0].RecommendedState != string(StateHalfOpen) || states[0].HardErrors1m != 0 {
		t.Fatalf("expected 404 model mismatch not to reopen or count hard error, got %+v", states)
	}

	// Immediate second run within 10m cooldown must skip probing.
	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if probeCalls != 1 {
		t.Fatalf("expected probe cooldown to prevent second probe call, got %d", probeCalls)
	}
}

func TestServiceManualDisabledAccountsDoNotEmitBlockedNoise(t *testing.T) {
	db := openDispatchTestDB(t)
	now := time.Now()
	store := storage.NewAdaptiveDispatchStates(db)
	past := now.Add(-20 * time.Minute)
	if err := store.Save(context.Background(), &storage.AdaptiveDispatchState{
		AccountID:           201,
		AccountName:         "DISABLED-DEADLOCK",
		State:               string(StateDegraded),
		RecommendedState:    string(StateDegraded),
		LastTransitionAt:    &past,
		BaselinePriority:    20,
		HasBaselinePriority: true,
	}); err != nil {
		t.Fatalf("seed disabled deadlock state: %v", err)
	}

	cfg := config.DefaultAdaptiveDispatchConfig()
	cfg.Mode = "full"
	svc := NewService(cfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	writer := &fakeSub2Writer{}
	svc.SetWriter(writer)
	svc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		return &snapshotBundle{
			Accounts: []accountSnapshot{
				{ID: 201, Name: "DISABLED-DEADLOCK", Status: "active", Schedulable: false, Priority: 50, GroupIDs: []int64{10}},
			},
			Metrics:    map[int64]Metrics{},
			GroupNames: map[int64]string{10: "grp-a"},
		}, nil
	}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("service run: %v", err)
	}
	if len(writer.priorityCalls) != 0 || len(writer.pausedCalls) != 0 {
		t.Fatalf("disabled account must not trigger sub2api writes, got %+v", writer)
	}
	run, err := store.Run(context.Background())
	if err != nil {
		t.Fatalf("load run: %v", err)
	}
	if run.Blocked != 0 || run.PlannedChanges != 0 {
		t.Fatalf("expected zero blocked/planned_changes for disabled accounts, got blocked=%d planned_changes=%d", run.Blocked, run.PlannedChanges)
	}
	states, _ := store.List(context.Background())
	if len(states) != 1 || states[0].LastAction != "inactive_skip" || states[0].State != string(StateHealthy) || states[0].PlannedBlocked {
		t.Fatalf("unexpected disabled account state: %+v", states)
	}
}

func TestLoadEconomicSignalsThreeTiersAndDiscountMargin(t *testing.T) {
	db := openDispatchTestDB(t)
	now := time.Now()
	ch1 := storage.Channel{
		Name:         "DiscountChannel",
		Type:         "newapi",
		SiteURL:      "https://up-a.example.com",
		DiscountRate: 0.7,
	}
	if err := db.Create(&ch1).Error; err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	ch2 := storage.Channel{
		Name:         "FullPriceChannel",
		Type:         "newapi",
		SiteURL:      "https://up-b.example.com",
		DiscountRate: 1.0,
	}
	if err := db.Create(&ch2).Error; err != nil {
		t.Fatalf("create ch2: %v", err)
	}

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	date := now.In(loc).Format("2006-01-02")
	// Even with coverage_complete=false, single account ledger cost must be accepted and discounted.
	if err := db.Create(&storage.OHLaoAdaptiveAccountCostDaily{
		CostDate:           date,
		AccountID:          301,
		ChannelID:          ch1.ID,
		CustomerBilled:     100,
		ChannelBalanceCost: 80,
		RequestCount:       50,
		CostSource:         "channel_today",
		CoverageComplete:   false,
		SyncedAt:           now.Add(-30 * time.Minute),
	}).Error; err != nil {
		t.Fatalf("create ledger row: %v", err)
	}

	// Tier 3 contract ratio cache for account 303 (effective 0.92 vs local 1.0 => 8% margin => soft demote)
	// and account 304 (effective 0.35 vs local 1.0 => 65% margin => promote).
	cacheJSON := `{"items":[
		{"account_id":303,"local_ratio":1.0,"effective_upstream_ratio":0.92,"channel_discount_rate":1.0},
		{"account_id":304,"local_ratio":1.0,"effective_upstream_ratio":0.35,"channel_discount_rate":0.7}
	]}`
	if err := db.Create(&storage.OHLaoRateMonitorCache{
		CacheKey:    "today|all",
		RangeKey:    "today",
		RangeStart:  date,
		RangeEnd:    date,
		ChannelKey:  "all",
		PayloadJSON: cacheJSON,
	}).Error; err != nil {
		t.Fatalf("create rate monitor cache: %v", err)
	}

	accounts := []accountSnapshot{
		{ID: 301, Name: "LEDGER-ACC", ChannelID: int64(ch1.ID), Priority: 100},
		{ID: 302, Name: "RT1H-HOST-MATCH", BaseURL: "https://up-a.example.com/v1", Priority: 100},
		{ID: 303, Name: "CONTRACT-LOW", ChannelID: int64(ch2.ID), Priority: 100},
		{ID: 304, Name: "CONTRACT-HIGH", ChannelID: int64(ch1.ID), Priority: 100},
	}
	signals, err := loadEconomicSignals(context.Background(), db, accounts, now)
	if err != nil {
		t.Fatalf("loadEconomicSignals: %v", err)
	}

	// Tier 1: ledger_daily with coverage_complete=false & discount 0.7 => costRate=0.56 => margin=0.44
	var m301 Metrics
	applyAccountEconomicSignal(&m301, 301, usageMetric{
		Successes1h: 25,
		Revenue1h:   sql.NullFloat64{Float64: 10, Valid: true},
	}, signals)
	if !m301.ProfitKnown || m301.CostSource != "ledger_daily" || math.Abs(m301.ProfitMargin1h-0.44) > 1e-6 {
		t.Fatalf("account 301 Tier 1 mismatch: %+v", m301)
	}

	// Tier 2: realtime_1h matched by BaseURL host to ch1 (0.7) => cost=12*0.7=8.4 => margin=0.16
	var m302 Metrics
	applyAccountEconomicSignal(&m302, 302, usageMetric{
		Successes1h:    20,
		CostRows1h:     20,
		Revenue1h:      sql.NullFloat64{Float64: 10, Valid: true},
		UpstreamCost1h: sql.NullFloat64{Float64: 12, Valid: true},
	}, signals)
	if !m302.ProfitKnown || m302.CostSource != "realtime_1h" || math.Abs(m302.ProfitMargin1h-0.16) > 1e-6 {
		t.Fatalf("account 302 Tier 2 mismatch: %+v", m302)
	}

	// Tier 3 low margin (8%) => PriorityForObjective soft demotes from 100 to 180
	var m303 Metrics
	applyAccountEconomicSignal(&m303, 303, usageMetric{}, signals)
	if !m303.ProfitKnown || m303.CostSource != "contract_ratio" || math.Abs(m303.ProfitMargin1h-0.08) > 1e-6 {
		t.Fatalf("account 303 Tier 3 mismatch: %+v", m303)
	}
	policy := NewPolicy(config.AdaptiveDispatchConfig{PriorityProfile: "profit"}.WithDefaults())
	if target, _ := policy.PriorityForObjective(100, StateHealthy, m303); target != 180 {
		t.Fatalf("account 303 soft demote priority = %d, want 180", target)
	}

	// Tier 3 high margin (65%) => PriorityForObjective promotes below baseline 100
	var m304 Metrics
	applyAccountEconomicSignal(&m304, 304, usageMetric{}, signals)
	if target, _ := policy.PriorityForObjective(100, StateHealthy, m304); target >= 100 {
		t.Fatalf("account 304 contract_ratio promotion = %d, want < 100", target)
	}
}

func TestDispatchSub2APISignalsAndChannelAggregation(t *testing.T) {
	now := time.Now()
	future5h := now.Add(90 * time.Minute)
	future7d := now.Add(48 * time.Hour)
	past := now.Add(-10 * time.Minute)

	// 1. Codex 5h/7d tightest remaining quota + expiring window detection
	extra := `{"codex_5h_used_percent":45,"codex_5h_reset_at":` +
		strconvFormatInt(future5h.Unix()) + `,"codex_7d_used_percent":88,"codex_7d_reset_at":` +
		strconvFormatInt(future7d.Unix()) + `}`
	rem, reset := ExtractOAuthQuotaSignal(extra, nil, now)
	if rem == nil || math.Abs(*rem-12) > 1e-6 || reset == nil {
		t.Fatalf("ExtractOAuthQuotaSignal tightest mismatch: rem=%v reset=%v", rem, reset)
	}

	// 2. Grok fractional utilization + expired window ignored
	grokRem, _ := ExtractOAuthQuotaSignal(`{"grok_sched_utilization":0.6}`, &future5h, now)
	if grokRem == nil || math.Abs(*grokRem-40) > 1e-6 {
		t.Fatalf("ExtractOAuthQuotaSignal grok fraction mismatch: %v", grokRem)
	}
	expiredRem, _ := ExtractOAuthQuotaSignal(`{"codex_5h_used_percent":99}`, &past, now)
	if expiredRem != nil {
		t.Fatalf("expired window should be ignored, got %v", *expiredRem)
	}

	// 3. Native cooldown + Group TTFT baseline + Channel aggregation
	rlReset := now.Add(5 * time.Minute)
	expiredAt := now.Add(-2 * time.Minute)
	accounts := []accountSnapshot{
		{
			ID:               10,
			Name:             "A-RL",
			Priority:         20,
			GroupIDs:         []int64{1},
			RateLimitResetAt: &rlReset,
			ChannelID:        7,
		},
		{
			ID:                 11,
			Name:               "B-EXP",
			Priority:           40,
			GroupIDs:           []int64{1},
			ExpiresAt:          &expiredAt,
			AutoPauseOnExpired: true,
			ChannelID:          7,
		},
		{
			ID:        12,
			Name:      "C-OK",
			Priority:  60,
			GroupIDs:  []int64{1},
			ChannelID: 7,
			ExtraJSON: extra,
		},
	}
	metrics := map[int64]Metrics{
		10: {Attempts1m: 10, HardErrors1m: 3, SourceErrorRate1m: 0.30, LongTTFTP90Ms: 2000, Successes1m: 4, Successes15m: 12},
		11: {Attempts1m: 10, SoftErrors1m: 2, SourceErrorRate1m: 0.20, LongTTFTP90Ms: 4000},
		12: {Attempts1m: 10, Successes1m: 10, LongTTFTP90Ms: 6000},
	}

	applyNativeCooldownSignals(accounts, metrics, now)
	if !metrics[10].NativeCooldownActive || metrics[10].NativeCooldownReason != "rate_limit" {
		t.Fatalf("account 10 native cooldown mismatch: %+v", metrics[10])
	}
	if !metrics[11].NativeCooldownActive || metrics[11].NativeCooldownReason != "expired" {
		t.Fatalf("account 11 expired native cooldown mismatch: %+v", metrics[11])
	}
	if metrics[12].NativeCooldownActive {
		t.Fatalf("account 12 should not be in native cooldown")
	}

	applyOAuthQuotaSignals(accounts, metrics, now)
	if !metrics[12].QuotaLow || metrics[12].QuotaRemainingPct == nil {
		t.Fatalf("account 12 should mark QuotaLow (<15%%), got %+v", metrics[12])
	}

	applyGroupContextSignals(accounts, metrics, config.AdaptiveDispatchConfig{}.WithDefaults(), true, now)
	if metrics[10].GroupTTFTBaselineMs != 4000 || !metrics[10].GroupWeightedLB || metrics[10].GroupMaxPriority != 60 {
		t.Fatalf("group context mismatch: %+v", metrics[10])
	}

	applyChannelFailureAggregation(accounts, metrics)
	if !metrics[12].ChannelDegraded || metrics[12].ChannelKey != "channel:7" || metrics[12].ChannelFailingAccounts != 2 {
		t.Fatalf("channel failure aggregation should mark healthy peer #12 degraded: %+v", metrics[12])
	}

	// 4. EWMA smoothing & sticky grace
	m := Metrics{SourceErrorRate1m: 0.4, ShortTTFTP90Ms: 3000, Successes1m: 5, Successes15m: 15}
	applyEWMAAndStickyGrace(storage.AdaptiveDispatchState{EWMAErrorRate: 0.1, EWMATTFTMs: 1000, Attempts1m: 10}, &m, now)
	if !m.StickyGraceActive || math.Abs(m.EWMAErrorRate-(0.35*0.4+0.65*0.1)) > 1e-6 {
		t.Fatalf("EWMA / sticky grace mismatch: %+v", m)
	}
	if id := channelAlertCooldownID("channel:7"); id < 0x80000000 {
		t.Fatalf("channelAlertCooldownID should set high bit to avoid colliding with account IDs: %d", id)
	}
}

func strconvFormatInt(v int64) string {
	return `"` + time.Unix(v, 0).UTC().Format(time.RFC3339) + `"`
}

type failingTempPauseWriter struct {
	fakeSub2Writer
	tempPauseErr error
}

func (f *failingTempPauseWriter) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	if f.tempPauseErr != nil {
		return f.tempPauseErr
	}
	return f.fakeSub2Writer.SetAccountTempPause(ctx, accountID, until, reason)
}

func TestApplyAccountUpdatePreservesBaselineWhenTempPauseFails(t *testing.T) {
	db := openDispatchTestDB(t)
	cfg := config.DefaultAdaptiveDispatchConfig()
	cfg.Mode = "full"
	cfg.AutoPriority = true
	cfg.AutoPause = true
	cfg.ConfirmationSeconds = 0

	svc := NewService(cfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	writer := &failingTempPauseWriter{tempPauseErr: errors.New("sub2api temp pause timeout")}
	svc.SetWriter(writer)

	now := time.Now()
	account := accountSnapshot{
		ID:          101,
		Name:        "Acc-HalfSuccess",
		Status:      "active",
		Schedulable: true,
		Priority:    10,
		GroupIDs:    []int64{1},
	}
	row := storage.AdaptiveDispatchState{}
	initializeState(&row, account)
	if row.BaselinePriority != 10 {
		t.Fatalf("initial BaselinePriority = %d, want 10", row.BaselinePriority)
	}
	row.RecommendedState = string(StateOpen)

	targetPriority := int64(80)
	err := svc.applyAccountUpdate(ctxOrBg(t), account, &row, targetPriority, true, true, false, "hard open", map[int64]string{1: "default"}, now)
	if err == nil {
		t.Fatal("expected SetAccountTempPause failure to return error")
	}
	if !row.PriorityApplied || row.AutoPriority != 80 || row.BaselinePriority != 10 {
		t.Fatalf("expected priority state preserved on partial success, got PriorityApplied=%v AutoPriority=%d BaselinePriority=%d",
			row.PriorityApplied, row.AutoPriority, row.BaselinePriority)
	}

	var events []storage.AdaptiveDispatchEvent
	if err := db.Where("account_id = ?", account.ID).Find(&events).Error; err != nil {
		t.Fatalf("query events: %v", err)
	}
	if len(events) != 1 || events[0].Action != "priority" || events[0].PreviousPriority != 10 || events[0].TargetPriority != 80 {
		t.Fatalf("expected recorded priority event on partial success, got %+v", events)
	}

	// Next poll sees the updated priority (80) from Sub2API; baseline (10) must NOT be overwritten.
	nextAccount := account
	nextAccount.Priority = 80
	initializeState(&row, nextAccount)
	if row.BaselinePriority != 10 || !row.PriorityApplied {
		t.Fatalf("next initializeState overwrote baseline! BaselinePriority=%d PriorityApplied=%v", row.BaselinePriority, row.PriorityApplied)
	}
}

func ctxOrBg(t *testing.T) context.Context {
	t.Helper()
	return context.Background()
}

func TestAdaptiveUsageMetricsSQLAndRunTryLockAndProbeReserve(t *testing.T) {
	if !strings.Contains(adaptiveUsageMetricsSQL, "filter (where created_at > now() - interval '15 minutes' and first_token_ms is not null)") {
		t.Fatalf("adaptiveUsageMetricsSQL missing 15m filter on P9015m:\n%s", adaptiveUsageMetricsSQL)
	}
	defCfg := config.DefaultAdaptiveDispatchConfig()
	if time.Duration(defCfg.RunTimeoutSeconds)*time.Second < time.Duration(maxHalfOpenProbes)*halfOpenProbeTimeout+minRunPersistReserve {
		t.Fatalf("RunTimeoutSeconds=%ds must exceed %d*%s + %s", defCfg.RunTimeoutSeconds, maxHalfOpenProbes, halfOpenProbeTimeout, minRunPersistReserve)
	}

	db := openDispatchTestDB(t)
	store := storage.NewAdaptiveDispatchStates(db)
	past := time.Now().Add(-15 * time.Minute)
	if err := store.Save(context.Background(), &storage.AdaptiveDispatchState{
		AccountID:        501,
		AccountName:      "PROBE-BUDGET",
		State:            string(StateOpen),
		RecommendedState: string(StateOpen),
		LastTransitionAt: &past,
		BaselinePriority: 50,
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	cfg := config.DefaultAdaptiveDispatchConfig()
	cfg.Mode = "full"
	cfg.HalfOpenProbeEnabled = true
	svc := NewService(cfg, db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.SetWriter(&fakeSub2Writer{})

	// 1. When ctx remaining deadline <= minRunPersistReserve, probing is skipped so SaveMany still succeeds.
	var probed atomic.Int32
	svc.SetProber(func(ctx context.Context, accountID int64) (bool, string) {
		probed.Add(1)
		return true, "ok"
	})
	svc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		return &snapshotBundle{
			Accounts: []accountSnapshot{
				{ID: 501, Name: "PROBE-BUDGET", Status: "active", Schedulable: true, Priority: 999, GroupIDs: []int64{1}},
			},
			Metrics:    map[int64]Metrics{501: {Successes15m: 5}},
			GroupNames: map[int64]string{1: "default"},
		}, nil
	}
	tightCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := svc.Run(tightCtx); err != nil {
		t.Fatalf("Run with tight deadline failed: %v", err)
	}
	if probed.Load() != 0 {
		t.Fatalf("expected probe skipped under tight persist reserve, got %d", probed.Load())
	}

	// 2. Concurrent overlapping Run calls do not execute simultaneously (TryLock guard).
	entered := make(chan struct{})
	release := make(chan struct{})
	var snapshotCalls atomic.Int32
	svc.loadSnapshotFn = func(ctx context.Context, _ time.Time) (*snapshotBundle, error) {
		if snapshotCalls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return &snapshotBundle{}, nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = svc.Run(context.Background())
	}()
	<-entered
	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("concurrent Run should skip cleanly, got %v", err)
	}
	close(release)
	wg.Wait()
	if snapshotCalls.Load() != 1 {
		t.Fatalf("expected TryLock to prevent overlapping Run, got %d snapshot calls", snapshotCalls.Load())
	}
}

func TestAutoPauseDoesNotDeadlockOperatorDisabledOrNativeCooldown(t *testing.T) {
	now := time.Now()
	future := now.Add(5 * time.Minute)

	// 1. Account paused by OPS in API mode (!Schedulable + row.PauseApplied) is NOT operator-disabled.
	apiPaused := accountSnapshot{ID: 71, Status: "active", Schedulable: false, Priority: 999, GroupIDs: []int64{1}}
	rowPaused := storage.AdaptiveDispatchState{AccountID: 71, BaselinePriority: 20, HasBaselinePriority: true, PauseApplied: true, State: string(StateHalfOpen)}
	if isOperatorDisabled(apiPaused, rowPaused) {
		t.Fatal("API-mode OPS auto-paused account must not be treated as operator-disabled")
	}

	// Genuine operator disable (no PauseApplied and no autoPausePrefix) MUST still be operator-disabled.
	if !isOperatorDisabled(apiPaused, storage.AdaptiveDispatchState{AccountID: 71}) {
		t.Fatal("operator-disabled account without OPS auto-pause must remain disabled")
	}

	// 2. planAction generates recoveryCandidate for API-mode auto-paused account once state exits StateOpen.
	svc := &Service{cfg: config.AdaptiveDispatchConfig{Mode: "full", AutoPriority: true, AutoPause: true, AutoRecover: true}.WithDefaults()}
	plan := svc.planAction(apiPaused, rowPaused, Evaluation{State: StateHalfOpen, Reason: "cooldown elapsed"}, Metrics{}, map[int64]int{1: 1}, now)
	if !plan.recoveryCandidate {
		t.Fatalf("expected recoveryCandidate=true to break API-mode deadlock, got %+v", plan)
	}

	// 3. applyNativeCooldownSignals ignores OPS's own auto-pause TempUntil, while preserving native TempUntil.
	ownPaused := accountSnapshot{ID: 72, Status: "active", Schedulable: true, TempUntil: &future, TempReason: autoPausePrefix + " state=open"}
	nativePaused := accountSnapshot{ID: 73, Status: "active", Schedulable: true, TempUntil: &future, TempReason: "upstream 429 cooldown"}
	metrics := map[int64]Metrics{72: {}, 73: {}}
	applyNativeCooldownSignals([]accountSnapshot{ownPaused, nativePaused}, metrics, now)
	if metrics[72].NativeCooldownActive {
		t.Fatalf("OPS own auto-pause must not trigger NativeCooldownActive: %+v", metrics[72])
	}
	if !metrics[73].NativeCooldownActive || metrics[73].NativeCooldownReason != "temp_unschedulable" {
		t.Fatalf("native temp_unschedulable cooldown must still be respected: %+v", metrics[73])
	}
}
