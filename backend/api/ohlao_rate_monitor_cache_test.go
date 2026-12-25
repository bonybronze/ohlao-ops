package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestOHLaoRateMonitorRecomputeFlag(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "enabled", value: "true", want: true},
		{name: "disabled", value: "false", want: false},
		{name: "missing", value: "", want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("GET", "/ohlao/rate-monitor?recompute="+test.value, nil)
			if got := ohlaoRateMonitorRecompute(ctx); got != test.want {
				t.Fatalf("recompute(%q) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}

func TestOHLaoRateMonitorCacheTTL(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	r := ohlaoBillingRange{
		Key:        "today",
		StartLabel: "2026-07-08",
		EndLabel:   "2026-07-08",
	}
	cacheKey := ohlaoRateMonitorCacheKey(r, "all")
	snapshot := ohlaoRateMonitorSnapshot{GeneratedAt: time.Now()}

	if err := saveOHLaoRateMonitorCache(ctx, db, cacheKey, r, "all", snapshot); err != nil {
		t.Fatalf("save cache: %v", err)
	}

	if _, _, ok, err := loadOHLaoRateMonitorCache(ctx, db, cacheKey, time.Minute); err != nil || !ok {
		t.Fatalf("fresh cache ok=%v err=%v, want hit", ok, err)
	}

	staleAt := time.Now().Add(-2 * time.Minute)
	if err := db.Model(&storage.OHLaoRateMonitorCache{}).
		Where("cache_key = ?", cacheKey).
		Updates(map[string]any{"updated_at": staleAt}).Error; err != nil {
		t.Fatalf("age cache: %v", err)
	}

	if _, _, ok, err := loadOHLaoRateMonitorCache(ctx, db, cacheKey, time.Minute); err != nil || ok {
		t.Fatalf("expired cache ok=%v err=%v, want miss", ok, err)
	}
}

func TestOHLaoRateMonitorCacheTTLUsesSeparateLiveAndMonthWindows(t *testing.T) {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	liveRange := ohlaoBillingRange{Key: "today", Start: dayStart, End: now}
	if got := ohlaoRateMonitorCacheTTL(liveRange); got != ohlaoRateMonitorTodayCacheTTL {
		t.Fatalf("today ttl = %v, want %v", got, ohlaoRateMonitorTodayCacheTTL)
	}

	monthRange := ohlaoBillingRange{Key: "month", Start: time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc), End: now}
	if got := ohlaoRateMonitorCacheTTL(monthRange); got != ohlaoRateMonitorMonthCacheTTL {
		t.Fatalf("month ttl = %v, want %v", got, ohlaoRateMonitorMonthCacheTTL)
	}

	historicalRange := ohlaoBillingRange{Key: "7d", Start: dayStart.AddDate(0, 0, -7), End: dayStart}
	if got := ohlaoRateMonitorCacheTTL(historicalRange); got != ohlaoRateMonitorHistoricalCacheTTL {
		t.Fatalf("historical ttl = %v, want %v", got, ohlaoRateMonitorHistoricalCacheTTL)
	}

	customIncludingToday := ohlaoBillingRange{Key: "custom", Start: dayStart.AddDate(0, 0, -1), End: dayStart.AddDate(0, 0, 1)}
	if got := ohlaoRateMonitorCacheTTL(customIncludingToday); got != ohlaoRateMonitorHistoricalCacheTTL {
		t.Fatalf("custom including today ttl = %v, want %v", got, ohlaoRateMonitorHistoricalCacheTTL)
	}
}

func TestOHLaoChannelCostPrefersTotalCostDelta(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 2, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 7)
	totalBefore := 100.0
	totalMid := 112.5
	totalEnd := 130.0
	rows := []ohlaoChannelCostSample{
		{ChannelID: 1, TodayCost: 9, TotalCost: &totalBefore, SampledAt: start.Add(-time.Hour)},
		{ChannelID: 1, TodayCost: 2, TotalCost: &totalMid, SampledAt: start.Add(24 * time.Hour)},
		{ChannelID: 1, TodayCost: 5, TotalCost: &totalEnd, SampledAt: start.Add(5 * 24 * time.Hour)},
	}

	got, ok := sumOHLaoTotalCostIncrements(rows, start, end)
	if !ok {
		t.Fatalf("total cost delta ok=false, want true")
	}
	if got != 30 {
		t.Fatalf("total cost delta = %v, want 30", got)
	}
}

func TestOHLaoNonBeijingTodayCostIgnoresHistoricalRechargeBackfill(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 8, 3, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	baselineTotal := 1208.5499
	beforeResetTotal := 1243.7075
	afterResetTotal := 1243.8971
	latestTotal := 1399.4872
	rows := []ohlaoChannelCostSample{
		{ChannelID: 2, TodayCost: 185.2941, TotalCost: &baselineTotal, SampledAt: start.Add(-time.Minute)},
		{ChannelID: 2, TodayCost: 220.4150, TotalCost: &beforeResetTotal, SampledAt: start.Add(5*time.Hour + 45*time.Minute)},
		{ChannelID: 2, TodayCost: 0.0101, TotalCost: &afterResetTotal, SampledAt: start.Add(6*time.Hour + time.Minute)},
		{ChannelID: 2, TodayCost: 155.6002, TotalCost: &latestTotal, SampledAt: start.Add(21*time.Hour + 15*time.Minute)},
	}

	got, ok := resolveOHLaoNonBeijingTodayCost(
		rows,
		ohlaoBillingRange{Key: "today", Start: start, End: end},
		ohlaoChannelCostResult{Source: "channel_snapshot"},
		ohlaoChannelCostResult{Cost: 680.527, Source: "channel_balance_delta"},
	)
	if !ok {
		t.Fatal("non-Beijing today cost was not resolved")
	}
	if diff := got.Cost - 190.9373; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("resolved cost = %.7f, want 190.9373", got.Cost)
	}
	if got.Source != "channel_total_cost_delta" {
		t.Fatalf("resolved source = %q, want channel_total_cost_delta", got.Source)
	}
}

func TestOHLaoChannelCostFallsBackToTodayCostWithoutTotalBaseline(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 2, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 7)
	totalMid := 112.5
	rows := []ohlaoChannelCostSample{
		{ChannelID: 1, TodayCost: 1, SampledAt: start.Add(-time.Hour)},
		{ChannelID: 1, TodayCost: 2, TotalCost: &totalMid, SampledAt: start.Add(24 * time.Hour)},
		{ChannelID: 1, TodayCost: 5, SampledAt: start.Add(2 * 24 * time.Hour)},
	}

	if _, ok := sumOHLaoTotalCostIncrements(rows, start, end); ok {
		t.Fatalf("total cost delta ok=true without baseline, want false")
	}
	got := sumOHLaoTodayCostIncrements(rows, start, end)
	if got != 4 {
		t.Fatalf("today cost fallback = %v, want 4", got)
	}
}

func TestOHLaoChannelCostIncludesFirstInRangeDayCost(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 1, 0)
	rows := []ohlaoChannelCostSample{
		{ChannelID: 1, TodayCost: 3.5, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: 1, TodayCost: 4.0, SampledAt: start.Add(1 * time.Hour)},
		{ChannelID: 1, TodayCost: 2.0, SampledAt: start.AddDate(0, 0, 1).Add(30 * time.Minute)},
	}

	got := sumOHLaoTodayCostIncrements(rows, start, end)
	if got != 6 {
		t.Fatalf("today cost fallback = %v, want 6", got)
	}
}

func TestOHLaoChannelCostSumsSegmentsAfterCounterReset(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 20, 0, 0, 0, 0, loc)
	end := start.Add(11 * time.Hour)
	rows := []ohlaoChannelCostSample{
		{ChannelID: 6, TodayCost: 26.8312, SampledAt: start.Add(-15 * time.Minute)},
		{ChannelID: 6, TodayCost: 0.0561, SampledAt: start.Add(47 * time.Second)},
		{ChannelID: 6, TodayCost: 4.5695, SampledAt: start.Add(3*time.Hour + 15*time.Minute)},
		{ChannelID: 6, TodayCost: 0, SampledAt: start.Add(3*time.Hour + 30*time.Minute)},
		{ChannelID: 6, TodayCost: 0.2063, SampledAt: start.Add(9*time.Hour + 30*time.Minute)},
		{ChannelID: 6, TodayCost: 1.4432, SampledAt: start.Add(10*time.Hour + 45*time.Minute)},
	}

	got := sumOHLaoTodayCostIncrements(rows, start, end)
	if diff := got - 6.0127; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("today cost with resets = %.4f, want 6.0127", got)
	}
}

func TestOHLaoChannelCostTreatsMatchingTotalDropsAsCorrections(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 27, 0, 0, 0, 0, loc)
	end := start.Add(14 * time.Hour)
	baselineTotal := 182.0314
	peakTotal := 197.46
	dipTotal := 196.0465
	latePeakTotal := 198.1366
	latestTotal := 197.7089
	rows := []ohlaoChannelCostSample{
		{ChannelID: 7, TodayCost: 0.7272, TotalCost: &baselineTotal, SampledAt: start.Add(-45 * time.Minute)},
		{ChannelID: 7, TodayCost: 15.4274, TotalCost: &peakTotal, SampledAt: start.Add(4*time.Hour + 15*time.Minute)},
		{ChannelID: 7, TodayCost: 14.0139, TotalCost: &dipTotal, SampledAt: start.Add(4*time.Hour + 30*time.Minute)},
		{ChannelID: 7, TodayCost: 16.104, TotalCost: &latePeakTotal, SampledAt: start.Add(13*time.Hour + 30*time.Minute)},
		{ChannelID: 7, TodayCost: 15.6763, TotalCost: &latestTotal, SampledAt: start.Add(13*time.Hour + 45*time.Minute)},
	}

	got := sumOHLaoTodayCostIncrements(rows, start, end)
	if diff := got - 15.6763; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("today cost with corrections = %.4f, want 15.6763", got)
	}
}

func TestOHLaoChannelCostUsesSnapshotsWhenLiveHistoryIsEmpty(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        start.Add(11 * time.Hour),
		StartLabel: start.Format("2006-01-02"),
		EndLabel:   start.Format("2006-01-02"),
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 6,
		CostDate:  r.StartLabel,
		Cost:      0,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  start.Add(9 * time.Hour),
	}).Error; err != nil {
		t.Fatalf("create empty live history: %v", err)
	}
	beforeTotal := 26.8312
	firstTotal := 27.8299
	preRechargeTotal := 32.3433
	resetTotal := 0.0
	currentTotal := 1.4432
	snapshots := []storage.CostSnapshot{
		{ChannelID: 6, TodayCost: 26.8312, TotalCost: &beforeTotal, SampledAt: start.Add(-15 * time.Minute)},
		{ChannelID: 6, TodayCost: 0.0561, TotalCost: &firstTotal, SampledAt: start.Add(47 * time.Second)},
		{ChannelID: 6, TodayCost: 4.5695, TotalCost: &preRechargeTotal, SampledAt: start.Add(3*time.Hour + 15*time.Minute)},
		{ChannelID: 6, TodayCost: 0, TotalCost: &resetTotal, SampledAt: start.Add(3*time.Hour + 30*time.Minute)},
		{ChannelID: 6, TodayCost: 1.4432, TotalCost: &currentTotal, SampledAt: start.Add(10*time.Hour + 45*time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create cost snapshots: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[6]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if diff := cost.Cost - 6.0127; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("channel cost = %.4f, want 6.0127", cost.Cost)
	}
	if cost.Source != "channel_snapshot" {
		t.Fatalf("cost source = %q, want channel_snapshot", cost.Source)
	}
}

func TestOHLaoChannelCostReconcilesHistoricalEmptyLedgerFromSnapshots(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := end.AddDate(0, 0, -1)
	r := ohlaoBillingRange{
		Key:        "yesterday",
		Start:      start,
		End:        end,
		StartLabel: start.Format("2006-01-02"),
		EndLabel:   start.Format("2006-01-02"),
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 6,
		CostDate:  r.StartLabel,
		Cost:      0,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  end,
	}).Error; err != nil {
		t.Fatalf("create empty historical ledger: %v", err)
	}
	beforeTotal := 80.0
	firstTotal := 100.5
	preRechargeTotal := 120.0
	resetTotal := 0.0
	currentTotal := 6.8312
	snapshots := []storage.CostSnapshot{
		{ChannelID: 6, TodayCost: 18, TotalCost: &beforeTotal, SampledAt: start.Add(-15 * time.Minute)},
		{ChannelID: 6, TodayCost: 0.5, TotalCost: &firstTotal, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: 6, TodayCost: 20, TotalCost: &preRechargeTotal, SampledAt: start.Add(12 * time.Hour)},
		{ChannelID: 6, TodayCost: 0, TotalCost: &resetTotal, SampledAt: start.Add(13 * time.Hour)},
		{ChannelID: 6, TodayCost: 6.8312, TotalCost: &currentTotal, SampledAt: start.Add(23*time.Hour + 45*time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create historical snapshots: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[6]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if diff := cost.Cost - 26.8312; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("channel cost = %.4f, want 26.8312", cost.Cost)
	}
	if cost.Source != "channel_snapshot" {
		t.Fatalf("cost source = %q, want channel_snapshot", cost.Source)
	}
	if cost.CoverageIncomplete {
		t.Fatalf("snapshot reconciliation remained incomplete")
	}
}

func TestOHLaoChannelCostUsesLocalDailyHistory(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "custom",
		Start:      start,
		End:        start.AddDate(0, 0, 3),
		StartLabel: "2026-08-01",
		EndLabel:   "2026-08-03",
	}
	if err := db.Create(&storage.ChannelCostDaily{ChannelID: 7, CostDate: "2026-08-01", Cost: 1.5, Source: "test", SyncedAt: start}).Error; err != nil {
		t.Fatalf("create day 1: %v", err)
	}
	if err := db.Create(&storage.ChannelCostDaily{ChannelID: 7, CostDate: "2026-08-02", Cost: 2.5, Source: "test", SyncedAt: start}).Error; err != nil {
		t.Fatalf("create day 2: %v", err)
	}
	if err := db.Create(&storage.ChannelCostDaily{ChannelID: 7, CostDate: "2026-08-03", Cost: 3, Source: "test", SyncedAt: start}).Error; err != nil {
		t.Fatalf("create day 3: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[7]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if cost.Cost != 7 {
		t.Fatalf("cost = %v, want 7", cost.Cost)
	}
	if cost.Source != "channel_history" {
		t.Fatalf("source = %q, want channel_history", cost.Source)
	}
	if cost.CoverageIncomplete {
		t.Fatalf("coverage incomplete = true, want false")
	}
}

func TestOHLaoChannelCostUsesLocalDailyHistoryForOpenToday(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 8, 9, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        start.Add(10 * time.Hour),
		StartLabel: "2026-08-09",
		EndLabel:   "2026-08-09",
	}
	if err := db.Create(&storage.ChannelCostDaily{ChannelID: 7, CostDate: "2026-08-09", Cost: 4.2, Source: "test", SyncedAt: start}).Error; err != nil {
		t.Fatalf("create today cost: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[7]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if cost.Cost != 4.2 {
		t.Fatalf("cost = %v, want 4.2", cost.Cost)
	}
	if cost.Source != "channel_history" {
		t.Fatalf("source = %q, want channel_history", cost.Source)
	}
	if cost.CoverageIncomplete {
		t.Fatalf("coverage incomplete = true, want false")
	}
}

func TestOHLaoChannelCostUsesCompleteSnapshotsAfterCounterCorrections(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 27, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        start.Add(14 * time.Hour),
		StartLabel: "2026-07-27",
		EndLabel:   "2026-07-27",
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 7,
		CostDate:  r.StartLabel,
		Cost:      15.677,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  start.Add(13*time.Hour + 47*time.Minute),
	}).Error; err != nil {
		t.Fatalf("create complete daily history: %v", err)
	}
	baselineTotal := 182.0314
	peakTotal := 197.46
	dipTotal := 196.0465
	latePeakTotal := 198.1366
	latestTotal := 197.7089
	snapshots := []storage.CostSnapshot{
		{ChannelID: 7, TodayCost: 0.7272, TotalCost: &baselineTotal, SampledAt: start.Add(-45 * time.Minute)},
		{ChannelID: 7, TodayCost: 15.4274, TotalCost: &peakTotal, SampledAt: start.Add(4*time.Hour + 15*time.Minute)},
		{ChannelID: 7, TodayCost: 14.0139, TotalCost: &dipTotal, SampledAt: start.Add(4*time.Hour + 30*time.Minute)},
		{ChannelID: 7, TodayCost: 16.104, TotalCost: &latePeakTotal, SampledAt: start.Add(13*time.Hour + 30*time.Minute)},
		{ChannelID: 7, TodayCost: 15.6763, TotalCost: &latestTotal, SampledAt: start.Add(13*time.Hour + 45*time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create fluctuating snapshots: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[7]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if diff := cost.Cost - 15.6763; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("cost = %.4f, want corrected snapshot total 15.6763", cost.Cost)
	}
	if cost.Source != "channel_snapshot" {
		t.Fatalf("source = %q, want channel_snapshot", cost.Source)
	}
}

func TestOHLaoChannelCostUsesNewerSnapshotsOverStaleOpenDailyHistory(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 28, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        start.Add(19 * time.Hour),
		StartLabel: "2026-07-28",
		EndLabel:   "2026-07-28",
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 7,
		CostDate:  r.StartLabel,
		Cost:      0.0327,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  start.Add(16 * time.Second),
	}).Error; err != nil {
		t.Fatalf("create stale open-day history: %v", err)
	}
	snapshots := []storage.CostSnapshot{
		{ChannelID: 7, TodayCost: 18.4541, SampledAt: start.Add(-15 * time.Minute)},
		{ChannelID: 7, TodayCost: 0.0327, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: 7, TodayCost: 4.3485, SampledAt: start.Add(18*time.Hour + 15*time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create open-day snapshots: %v", err)
	}

	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, nil, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[7]
	if !ok {
		t.Fatalf("channel cost missing")
	}
	if diff := cost.Cost - 4.3485; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("cost = %.4f, want current snapshot total 4.3485", cost.Cost)
	}
	if cost.Source != "channel_snapshot" {
		t.Fatalf("source = %q, want channel_snapshot", cost.Source)
	}
}

func TestOHLaoChannelCostUsesBalanceEstimateWhenLiveUsageStopsAfterRecharge(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	start := now.Add(-6 * time.Hour).Truncate(time.Minute)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        now.Add(time.Hour),
		StartLabel: now.Format("2006-01-02"),
		EndLabel:   now.Format("2006-01-02"),
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 8,
		CostDate:  r.StartLabel,
		Cost:      1.6503,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  start.Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create stale open-day history: %v", err)
	}
	snapshots := []storage.BalanceSnapshot{
		{ChannelID: 8, Balance: 61.8906, SampledAt: start.Add(time.Minute)},
		{ChannelID: 8, Balance: 60.2403, SampledAt: start.Add(time.Hour)},
		{ChannelID: 8, Balance: 159.9773, SampledAt: start.Add(time.Hour + 15*time.Minute)},
		{ChannelID: 8, Balance: 75.3888, SampledAt: now.Add(-time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create balance snapshots: %v", err)
	}

	channels := []storage.Channel{{ID: 8, Name: "Upstream-B Sub2API", MonitorEnabled: true}}
	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, channels, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[8]
	if !ok {
		t.Fatal("channel cost missing")
	}
	if diff := cost.Cost - 86.2388; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("cost = %.4f, want balance estimate 86.2388", cost.Cost)
	}
	if cost.Source != "channel_balance_delta_estimate" {
		t.Fatalf("source = %q, want channel_balance_delta_estimate", cost.Source)
	}
	if !cost.CoverageIncomplete {
		t.Fatal("live balance estimate must remain pending reconciliation")
	}
}

func TestOHLaoChannelCostKeepsFreshCounterWhenCumulativeRechargeIsBackfilled(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	// Keep the six-hour observation window inside one Shanghai business day.
	now := time.Date(2026, 8, 3, 12, 0, 0, 0, loc)
	start := now.Add(-6 * time.Hour).Truncate(time.Minute)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        now,
		StartLabel: now.Format("2006-01-02"),
		EndLabel:   now.Format("2006-01-02"),
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 17,
		CostDate:  r.StartLabel,
		Cost:      44.7516,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  start.Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create stale open-day history: %v", err)
	}
	totalStart, totalEnd := 1233.6962, 1341.9726
	costSnapshots := []storage.CostSnapshot{
		{ChannelID: 17, TodayCost: 0, TotalCost: &totalStart, SampledAt: start.Add(-time.Minute)},
		{ChannelID: 17, TodayCost: 44.7516, TotalCost: &totalStart, SampledAt: start.Add(time.Hour)},
		{ChannelID: 17, TodayCost: 108.2764, TotalCost: &totalEnd, SampledAt: now.Add(-time.Minute)},
	}
	if err := db.Create(&costSnapshots).Error; err != nil {
		t.Fatalf("create cost snapshots: %v", err)
	}
	balanceSnapshots := []storage.BalanceSnapshot{
		{ChannelID: 17, Balance: 121.3363, SampledAt: start.Add(time.Minute)},
		{ChannelID: 17, Balance: 101.3536, SampledAt: start.Add(time.Hour)},
		{ChannelID: 17, Balance: 103.8324, SampledAt: start.Add(time.Hour + 15*time.Minute)},
		{ChannelID: 17, Balance: 20.0272, SampledAt: now.Add(-time.Minute)},
	}
	if err := db.Create(&balanceSnapshots).Error; err != nil {
		t.Fatalf("create balance snapshots: %v", err)
	}
	if err := db.Create(&storage.ChannelRechargeSnapshot{
		ChannelID: 17, ChannelName: "Upstream-A", Kind: "recharge", DeltaAmount: 106,
		TotalAmount: 1362, Source: "user_profile_total", Complete: true,
		SampledAt: start.Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create cumulative recharge backfill: %v", err)
	}

	channels := []storage.Channel{{ID: 17, Name: "Upstream-A", MonitorEnabled: true}}
	got, err := loadOHLaoChannelCostsForBusiness(ctx, &Deps{DB: db}, r, channels, nil)
	if err != nil {
		t.Fatalf("load costs: %v", err)
	}
	cost, ok := got[17]
	if !ok {
		t.Fatal("channel cost missing")
	}
	if diff := cost.Cost - 108.2764; diff < -0.0000001 || diff > 0.0000001 {
		t.Fatalf("cost = %.4f, want fresh counter 108.2764", cost.Cost)
	}
	if cost.Source != "channel_snapshot" {
		t.Fatalf("source = %q, want channel_snapshot", cost.Source)
	}
	if cost.CoverageIncomplete {
		t.Fatal("fresh counter must not remain incomplete")
	}
}

func TestOHLaoBusinessAttributionOverridesMatchedChannel(t *testing.T) {
	db := openTestDB(t)
	channelID := uint(4)
	signature := ohlaoBusinessAttributionSignature(4438, "api_key", "https://upstream-r.example.com", "UPR-GPT-01", "")
	if err := db.Create(&storage.OHLaoBusinessAttribution{
		Signature:       signature,
		AccountID:       4438,
		AccountName:     "UPR-GPT-01",
		BaseURL:         "https://upstream-r.example.com",
		AccountKind:     "api_key",
		AttributionKind: "channel",
		LedgerCategory:  "channel",
		CostCategory:    "channel_balance",
		EntityKind:      "channel",
		EntityKey:       "channel:4",
		Label:           "内部渠道 RA",
		ChannelID:       &channelID,
	}).Error; err != nil {
		t.Fatalf("create attribution: %v", err)
	}
	items := []ohlaoBusinessAnalysis{{
		ChannelID:             9,
		ChannelName:           "Upstream-R-Alt",
		ChannelType:           "sub2api",
		AccountID:             4438,
		AccountName:           "UPR-GPT-01",
		BaseURL:               "https://upstream-r.example.com",
		AccountKind:           "api_key",
		AttributionSignature:  signature,
		AttributionSignatures: []string{signature},
		Unclassified:          false,
	}}
	channels := []storage.Channel{
		{ID: 4, Name: "Upstream-R Sub2API", Type: storage.ChannelTypeSub2API},
		{ID: 9, Name: "Upstream-R-Alt", Type: storage.ChannelTypeSub2API},
	}
	if err := applyOHLaoBusinessAttributions(context.Background(), db, items, channels); err != nil {
		t.Fatalf("apply attribution: %v", err)
	}
	if items[0].ChannelID != 4 || items[0].ChannelName != "Upstream-R Sub2API" {
		t.Fatalf("matched item channel = %d/%q, want 4/Upstream-R Sub2API", items[0].ChannelID, items[0].ChannelName)
	}
	if items[0].Unclassified {
		t.Fatalf("matched attributed item became unclassified")
	}
}

func TestOHLaoChannelCostsExcludeArchivedChannelEvidence(t *testing.T) {
	db := openTestDB(t)
	start := time.Date(2026, 8, 11, 0, 0, 0, 0, ohlaoBillingLocation())
	now := time.Now()
	active := storage.Channel{ID: 15, Name: "Upstream-C", Type: storage.ChannelTypeNewAPI, SiteURL: "https://active.example.com", Username: "u", PasswordCipher: "x", MonitorEnabled: true}
	archived := storage.Channel{ID: 27, Name: "Upstream-C-Old", Type: storage.ChannelTypeNewAPI, SiteURL: "https://archived.example.com", Username: "u", PasswordCipher: "x", MonitorEnabled: false, ArchivedAt: &now, ArchiveReason: "merged_into:15"}
	if err := db.Create(&active).Error; err != nil {
		t.Fatalf("create active channel: %v", err)
	}
	if err := db.Create(&archived).Error; err != nil {
		t.Fatalf("create archived channel: %v", err)
	}
	for _, row := range []storage.ChannelCostDaily{
		{ChannelID: active.ID, CostDate: "2026-08-11", Cost: 34.95, Source: storage.ChannelCostSourceUsageRecords, SyncedAt: now},
		{ChannelID: archived.ID, CostDate: "2026-08-11", Cost: 34.27, Source: storage.ChannelCostSourceUsageRecords, SyncedAt: now},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("create channel cost: %v", err)
		}
	}
	for _, row := range []storage.CostSnapshot{
		{ChannelID: active.ID, TodayCost: 34.95, SampledAt: start.Add(time.Hour)},
		{ChannelID: archived.ID, TodayCost: 34.27, SampledAt: start.Add(time.Hour)},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("create cost snapshot: %v", err)
		}
	}

	channels, err := storage.NewChannels(db).List()
	if err != nil {
		t.Fatalf("list active channels: %v", err)
	}
	r := ohlaoBillingRange{Key: "custom", Start: start, End: start.AddDate(0, 0, 1), StartLabel: "2026-08-11", EndLabel: "2026-08-11"}
	costs, err := loadOHLaoChannelCostsForBusiness(context.Background(), &Deps{DB: db}, r, channels, nil)
	if err != nil {
		t.Fatalf("load channel costs: %v", err)
	}
	if len(costs) != 1 || costs[active.ID].Cost != 34.95 {
		t.Fatalf("active costs = %#v, want only channel %d", costs, active.ID)
	}
	if _, ok := costs[archived.ID]; ok {
		t.Fatalf("archived channel %d remained in costs: %#v", archived.ID, costs)
	}
}

func TestOHLaoBusinessChannelAnalysisDoesNotUseUsageEstimateAsChannelCost(t *testing.T) {
	items := []ohlaoBusinessAnalysis{
		{
			ChannelID:   7,
			ChannelName: "测试渠道",
			ChannelType: "sub2api",
			Requests:    10,
			ActualCost:  999,
			BilledCost:  12,
		},
	}

	rows := buildOHLaoBusinessChannelAnalysis(items, nil, nil, nil)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	if rows[0].ActualCost != 0 {
		t.Fatalf("channel cost = %v, want 0 without channel snapshot", rows[0].ActualCost)
	}
	if rows[0].CostSource != "pending_reconciliation:missing_nonzero_cost" {
		t.Fatalf("cost source = %q, want pending missing cost", rows[0].CostSource)
	}
	if !rows[0].CostCoverageIncomplete {
		t.Fatalf("cost coverage incomplete = false, want true")
	}
}

func TestOHLaoBusinessChannelAnalysisDoesNotProrateAuthoritativeChannelCost(t *testing.T) {
	items := []ohlaoBusinessAnalysis{
		{
			ChannelID:   3,
			ChannelName: "XT Sub2API",
			ChannelType: "sub2api",
			AccountID:   148,
			Requests:    100,
			BilledCost:  320,
			CostSource:  "channel_history_allocated",
		},
		{
			ChannelID:    3,
			ChannelName:  "XT Sub2API",
			ChannelType:  "sub2api",
			AccountID:    35,
			Requests:     20,
			BilledCost:   80,
			CostSource:   "channel_history_allocated",
			InternalUser: true,
		},
		{
			ChannelID:    3,
			ChannelName:  "XT Sub2API",
			ChannelType:  "sub2api",
			AccountID:    0,
			Requests:     5,
			BilledCost:   20,
			CostSource:   "channel_history_allocated",
			Unclassified: true,
		},
	}
	channelCosts := map[uint]ohlaoChannelCostResult{
		3: {Cost: 105, Source: "channel_history"},
	}
	channels := []storage.Channel{{ID: 3, Name: "XT Sub2API", Type: storage.ChannelTypeSub2API}}

	applyChannelCostToBusiness(items, channelCosts)
	rows := buildOHLaoBusinessChannelAnalysis(items, channelCosts, channels, nil)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	if rows[0].ActualCost != 105 {
		t.Fatalf("operating cost = %v, want authoritative channel cost 105", rows[0].ActualCost)
	}
	if rows[0].BilledCost != 320 {
		t.Fatalf("channel billed = %v, want external billed 320", rows[0].BilledCost)
	}
	if rows[0].Profit != 215 {
		t.Fatalf("channel profit = %v, want customer billed minus channel cost 215", rows[0].Profit)
	}
	if rows[0].LocalUsageCost != 0 {
		t.Fatalf("local usage cost = %v, want 0 because channel cost was not prorated", rows[0].LocalUsageCost)
	}
	if rows[0].UpstreamReportedCost != 105 {
		t.Fatalf("upstream reported cost = %v, want 105", rows[0].UpstreamReportedCost)
	}
	if rows[0].InternalCost != 0 || rows[0].UnclassifiedCost != 0 {
		t.Fatalf("prorated costs = internal %v unclassified %v, want 0 and 0", rows[0].InternalCost, rows[0].UnclassifiedCost)
	}
	if rows[0].InternalBilledCost != 80 {
		t.Fatalf("administrator billed = %v, want separately recorded value 80", rows[0].InternalBilledCost)
	}
	if rows[0].CostDiscrepancy != 105 || rows[0].CostDisputed {
		t.Fatalf("authoritative snapshot mismatch should stay recorded without marking disputed: discrepancy=%v disputed=%v", rows[0].CostDiscrepancy, rows[0].CostDisputed)
	}
}

func TestOHLaoBusinessChannelAnalysisPreservesIncompleteCoverage(t *testing.T) {
	items := []ohlaoBusinessAnalysis{
		{ChannelID: 3, ChannelName: "XT Sub2API", Requests: 10, ActualCost: 8, BilledCost: 12, CostCoverageIncomplete: true},
	}
	channelCosts := map[uint]ohlaoChannelCostResult{
		3: {Cost: 8, Source: storage.ChannelCostSourceUsageRecords},
	}

	rows := buildOHLaoBusinessChannelAnalysis(items, channelCosts, nil, nil)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	if !rows[0].CostCoverageIncomplete || rows[0].ProfitRate != nil {
		t.Fatalf("incomplete item coverage must remain unverified: incomplete=%v profit_rate=%v", rows[0].CostCoverageIncomplete, rows[0].ProfitRate)
	}
}

func TestOHLaoBusinessChannelAnalysisUsesAuthoritativeTotalWhenLocalEvidenceIsDisputed(t *testing.T) {
	items := []ohlaoBusinessAnalysis{
		{ChannelID: 3, ChannelName: "XT Sub2API", Requests: 100, ActualCost: 80, BilledCost: 300},
		{ChannelID: 3, ChannelName: "XT Sub2API", Requests: 20, ActualCost: 10, BilledCost: 100, InternalUser: true},
	}
	channelCosts := map[uint]ohlaoChannelCostResult{
		3: {Cost: 100, Source: "channel_history"},
	}

	rows := buildOHLaoBusinessChannelAnalysis(items, channelCosts, nil, nil)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.ActualCost != 100 || row.InternalCost != 10 || row.Profit != 200 {
		t.Fatalf("authoritative channel economics: cost=%v internal=%v profit=%v", row.ActualCost, row.InternalCost, row.Profit)
	}
	if row.LocalUsageCost != 90 || row.UpstreamReportedCost != 100 || row.CostDiscrepancy != 10 {
		t.Fatalf("unexpected reconciliation evidence: local=%v upstream=%v discrepancy=%v", row.LocalUsageCost, row.UpstreamReportedCost, row.CostDiscrepancy)
	}
	if row.CostDisputed || row.CostCoverageIncomplete || row.ProfitRate == nil {
		t.Fatalf("authoritative upstream total with discount gap should keep profit rate computable: disputed=%v incomplete=%v profit_rate=%v", row.CostDisputed, row.CostCoverageIncomplete, row.ProfitRate)
	}
}

func TestOHLaoBusinessChannelAnalysisFlagsPendingOrMissingZeroCostDisputed(t *testing.T) {
	rows := buildOHLaoBusinessChannelAnalysis(
		[]ohlaoBusinessAnalysis{{ChannelID: 9, ChannelName: "ZERO-COST", Requests: 12, BilledCost: 5.5}},
		map[uint]ohlaoChannelCostResult{9: {Cost: 0, Source: storage.ChannelCostSourcePendingReconciliation}},
		nil, nil,
	)
	if len(rows) != 1 || !rows[0].CostDisputed || !rows[0].CostCoverageIncomplete || rows[0].ProfitRate != nil {
		t.Fatalf("expected missing/pending zero cost to be disputed and incomplete, got %+v", rows)
	}
}

func TestOHLaoBusinessChannelAnalysisPreservesRealLossWithoutInternalUsage(t *testing.T) {
	items := []ohlaoBusinessAnalysis{
		{ChannelID: 12, ChannelName: "SONE", Requests: 193, BilledCost: 2.55972568},
	}
	channelCosts := map[uint]ohlaoChannelCostResult{
		12: {Cost: 2.7182, Source: storage.ChannelCostSourceUsageRecords},
	}

	applyChannelCostToBusiness(items, channelCosts)
	rows := buildOHLaoBusinessChannelAnalysis(items, channelCosts, nil, nil)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.ActualCost != 2.7182 || row.UpstreamReportedCost != 2.7182 || row.InternalCost != 0 {
		t.Fatalf("unexpected cost split: operating=%v upstream=%v internal=%v", row.ActualCost, row.UpstreamReportedCost, row.InternalCost)
	}
	if row.Profit >= 0 {
		t.Fatalf("profit = %v, want genuine negative result", row.Profit)
	}
}

func TestOwnedPoolGatewayBaseURLMatchesKeepsPortBoundaries(t *testing.T) {
	keys := map[string]bool{}
	for _, key := range ownedPoolGatewayMatchKeys("http://10.77.20.2:18088", true) {
		keys[key] = true
	}
	for _, key := range ownedPoolGatewayMatchKeys("http://cli-proxy-api:8317/v1", true) {
		keys[key] = true
	}

	if !ownedPoolGatewayBaseURLMatches("http://10.77.20.2:18088", keys) {
		t.Fatalf("same host:port should match")
	}
	if !ownedPoolGatewayBaseURLMatches("http://cli-proxy-api:8317/v1", keys) {
		t.Fatalf("same service host:port should match")
	}
	if ownedPoolGatewayBaseURLMatches("http://10.77.20.2/v1", keys) {
		t.Fatalf("host without port must not match a configured different port")
	}
}

func TestOHLaoLocalPoolBaseURLRequiresExplicitLocalEndpoint(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{name: "empty OAuth endpoint", url: "", want: false},
		{name: "whitespace endpoint", url: "   ", want: false},
		{name: "public endpoint", url: "https://api.example.com/v1", want: false},
		{name: "private endpoint", url: "http://10.77.20.2/v1", want: true},
		{name: "CPA service", url: "http://cpa-openai-compat:8080/v1", want: true},
		{name: "CLI proxy service", url: "http://cli-proxy-api:8317/v1", want: true},
		{name: "generic docker service", url: "http://custom-pool:9000/v1", want: true},
		{name: "http public host", url: "http://relay.example.com/v1", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isOHLaoLocalPoolBaseURL(tt.url); got != tt.want {
				t.Fatalf("isOHLaoLocalPoolBaseURL(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestOHLaoOwnedPoolAccountIncludesOAuth(t *testing.T) {
	if !isOHLaoOwnedPoolAccount("oauth", "") {
		t.Fatal("OAuth account should be classified as an owned pool account")
	}
	if !isOHLaoOwnedPoolAccount("api_key", "http://10.77.20.2/v1") {
		t.Fatal("private API-key endpoint should be classified as an owned pool account")
	}
	if isOHLaoOwnedPoolAccount("api_key", "https://api.example.com/v1") {
		t.Fatal("public API-key endpoint should not be classified as an owned pool account")
	}
}

// Regression for issue #47: the upstream "today" counter resets at 23:00
// Beijing time, so the 0.50 sampled just after midnight was actually spent
// before midnight. An explicit same-day upstream usage-stats bill synced
// after the last snapshot (0.75) must win over both the snapshot sum and the
// non-Beijing-reset cumulative delta, which both report 1.25.
func TestOHLaoChannelCostPrefersNewerExplicitDailyBillOverCrossMidnightSnapshots(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "today",
		Start:      start,
		End:        start.Add(70 * time.Minute),
		StartLabel: "2026-06-01",
		EndLabel:   "2026-06-01",
	}

	for _, tc := range []struct {
		name            string
		nonBeijingReset bool
		withSnapshots   bool
		withDailyBill   bool
		wantCost        float64
		wantSource      string
		wantIncomplete  bool
	}{
		{name: "snapshots, reset switch off", withSnapshots: true, withDailyBill: true, wantCost: 0.75, wantSource: "channel_history"},
		{name: "snapshots, reset switch on", nonBeijingReset: true, withSnapshots: true, withDailyBill: true, wantCost: 0.75, wantSource: "channel_history"},
		{name: "no snapshots, reset switch off", withDailyBill: true, wantCost: 0.75, wantSource: "channel_history"},
		// Without an explicit daily bill the cross-midnight delta cannot be
		// attributed to today, so the snapshot estimate stays pending.
		{name: "no daily bill, reset switch off", withSnapshots: true, wantCost: 1.25, wantSource: "channel_snapshot", wantIncomplete: true},
		{name: "no daily bill, reset switch on", nonBeijingReset: true, withSnapshots: true, wantCost: 1.25, wantSource: "channel_total_cost_delta", wantIncomplete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			if tc.withSnapshots {
				totalBefore, totalAfterMidnight, totalLatest := 100.0, 100.50, 101.25
				snapshots := []storage.CostSnapshot{
					{ChannelID: 7, TodayCost: 0, TotalCost: &totalBefore, SampledAt: start.Add(-time.Hour)},
					{ChannelID: 7, TodayCost: 0.50, TotalCost: &totalAfterMidnight, SampledAt: start.Add(30 * time.Second)},
					{ChannelID: 7, TodayCost: 1.25, TotalCost: &totalLatest, SampledAt: start.Add(time.Hour)},
				}
				if err := db.Create(&snapshots).Error; err != nil {
					t.Fatalf("create snapshots: %v", err)
				}
			}
			if tc.withDailyBill {
				if err := db.Create(&storage.ChannelCostDaily{
					ChannelID: 7,
					CostDate:  "2026-06-01",
					Cost:      0.75,
					Source:    storage.ChannelCostSourceUpstreamUsageStats,
					SyncedAt:  start.Add(time.Hour + time.Second),
				}).Error; err != nil {
					t.Fatalf("create daily bill: %v", err)
				}
			}
			channels := []storage.Channel{{
				ID: 7, Name: "Sub2API upstream", Type: storage.ChannelTypeSub2API,
				MonitorEnabled: true, NonBeijingDayReset: tc.nonBeijingReset,
			}}
			got, err := loadOHLaoChannelCostsForBusiness(context.Background(), &Deps{DB: db}, r, channels, nil)
			if err != nil {
				t.Fatalf("load costs: %v", err)
			}
			cost, ok := got[7]
			if !ok {
				t.Fatal("channel cost missing")
			}
			if diff := cost.Cost - tc.wantCost; diff < -0.0000001 || diff > 0.0000001 {
				t.Fatalf("cost = %.4f, want %.4f", cost.Cost, tc.wantCost)
			}
			if cost.Source != tc.wantSource {
				t.Fatalf("source = %q, want %q", cost.Source, tc.wantSource)
			}
			if cost.CoverageIncomplete != tc.wantIncomplete {
				t.Fatalf("coverage incomplete = %v, want %v", cost.CoverageIncomplete, tc.wantIncomplete)
			}

			if tc.withSnapshots && tc.withDailyBill && !tc.nonBeijingReset {
				// Billed 1.00 through 01:05 against the explicit 0.75 bill is
				// a profit, not the -0.25 loss the 1.25 snapshot sum produced.
				lastUsedAt := start.Add(65 * time.Minute)
				items := []ohlaoBusinessAnalysis{{
					ChannelID: 7, ChannelName: "Sub2API upstream", Requests: 1,
					BilledCost: 1, LastUsedAt: &lastUsedAt,
				}}
				rows := buildOHLaoBusinessChannelAnalysis(items, got, channels, nil)
				if len(rows) != 1 {
					t.Fatalf("analysis rows = %d, want 1", len(rows))
				}
				if diff := rows[0].Profit - 0.25; diff < -0.0000001 || diff > 0.0000001 {
					t.Fatalf("profit = %.4f, want 0.25", rows[0].Profit)
				}
				if rows[0].CostCoverageIncomplete {
					t.Fatal("explicit daily bill must not be marked incomplete")
				}
			}
		})
	}
}
