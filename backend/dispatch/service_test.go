package dispatch

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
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
