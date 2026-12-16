package storage

import (
	"path/filepath"
	"testing"
	"time"
)

func openRatesCostTestDB(t *testing.T) *Rates {
	t.Helper()
	db, err := Open(DBConfig{
		Driver: DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "rates-cost-test.db"),
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return NewRates(db)
}

func TestTotalCostDeltaUsesBeijingDayInsteadOfUpstreamReset(t *testing.T) {
	rates := openRatesCostTestDB(t)
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 7, 15, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)

	appendCost := func(at time.Time, today, total float64) {
		t.Helper()
		if err := rates.AppendCost(&CostSnapshot{ChannelID: 2, TodayCost: today, TotalCost: &total, SampledAt: at}); err != nil {
			t.Fatalf("append cost: %v", err)
		}
	}
	appendCost(start.Add(-15*time.Minute), 14.9, 455.0)
	appendCost(start.Add(15*time.Minute), 14.95, 455.05)
	appendCost(start.Add(5*time.Hour+45*time.Minute), 15.0, 455.10)
	appendCost(start.Add(6*time.Hour), 0, 455.12)
	appendCost(start.Add(12*time.Hour), 2.8, 457.90)

	got, ok, err := rates.TotalCostDelta(2, start, end)
	if err != nil {
		t.Fatalf("total cost delta: %v", err)
	}
	if !ok {
		t.Fatal("expected a complete cumulative-cost window")
	}
	if got < 2.899999 || got > 2.900001 {
		t.Fatalf("cost = %.6f, want 2.9", got)
	}
}

func TestTotalCostDeltaRequiresBaseline(t *testing.T) {
	rates := openRatesCostTestDB(t)
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 7, 15, 0, 0, 0, 0, loc)
	total := 10.0
	if err := rates.AppendCost(&CostSnapshot{ChannelID: 3, TodayCost: 10, TotalCost: &total, SampledAt: start.Add(time.Hour)}); err != nil {
		t.Fatalf("append cost: %v", err)
	}
	if _, ok, err := rates.TotalCostDelta(3, start, start.AddDate(0, 0, 1)); err != nil || ok {
		t.Fatalf("missing baseline result: ok=%v err=%v", ok, err)
	}
}

func TestTodayCostDeltaSumsSegmentsAcrossRechargeReset(t *testing.T) {
	rates := openRatesCostTestDB(t)
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 7, 19, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	appendCost := func(at time.Time, today float64) {
		t.Helper()
		if err := rates.AppendCost(&CostSnapshot{ChannelID: 6, TodayCost: today, SampledAt: at}); err != nil {
			t.Fatalf("append cost: %v", err)
		}
	}
	appendCost(start.Add(-15*time.Minute), 18)
	appendCost(start.Add(15*time.Minute), 0.5)
	appendCost(start.Add(12*time.Hour), 20)
	appendCost(start.Add(13*time.Hour), 0)
	appendCost(start.Add(23*time.Hour+45*time.Minute), 6.8312)

	got, complete, err := rates.TodayCostDelta(6, start, end)
	if err != nil || !complete {
		t.Fatalf("today cost delta: complete=%v err=%v", complete, err)
	}
	if got < 26.8311999 || got > 26.8312001 {
		t.Fatalf("cost = %.7f, want 26.8312", got)
	}
}

func TestBalanceFallbackPreservesPositiveDailyEvidence(t *testing.T) {
	rates := openRatesCostTestDB(t)
	for i, source := range []string{ChannelCostSourceUpstreamUsageStats, ChannelCostSourceBalanceReconciled} {
		day := "2026-07-19"
		id := uint(i + 1)
		for _, input := range []ChannelCostDaily{
			{ChannelID: id, CostDate: day, Cost: 10, Source: source},
			{ChannelID: id, CostDate: day, Cost: 9.5, Source: ChannelCostSourceBalanceReconciled},
		} {
			if err := rates.UpsertChannelCostDaily(&input); err != nil {
				t.Fatal(err)
			}
		}
		var row ChannelCostDaily
		if err := rates.db.Where("channel_id = ? AND cost_date = ?", id, day).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.Cost != 10 || row.Source != source {
			t.Fatalf("counter replaced %s: %+v", source, row)
		}
	}
}

func TestReconciledCostReplacesEmptyUsageLedger(t *testing.T) {
	rates := openRatesCostTestDB(t)
	day := "2026-07-19"
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 6,
		CostDate:  day,
		Cost:      0,
		Source:    ChannelCostSourceUsageRecords,
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save empty usage ledger: %v", err)
	}
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 6,
		CostDate:  day,
		Cost:      26.8312,
		Source:    ChannelCostSourceBalanceReconciled,
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save reconciled cost: %v", err)
	}

	var row ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 6, day).First(&row).Error; err != nil {
		t.Fatalf("load reconciled cost: %v", err)
	}
	if row.Cost != 26.8312 || row.Source != ChannelCostSourceBalanceReconciled {
		t.Fatalf("reconciled row = %+v", row)
	}
}

func TestCaptureChannelUsageRecordsIgnoresEmptyResult(t *testing.T) {
	rates := openRatesCostTestDB(t)
	created, err := rates.CaptureChannelUsageRecords(6, "2026-07-19", nil, time.Now())
	if err != nil || created {
		t.Fatalf("empty capture: created=%v err=%v", created, err)
	}
	var captures int64
	if err := rates.db.Model(&ChannelUsageCapture{}).Where("channel_id = ?", 6).Count(&captures).Error; err != nil {
		t.Fatalf("count captures: %v", err)
	}
	if captures != 0 {
		t.Fatalf("empty capture persisted %d rows", captures)
	}
}

func TestRecordChannelRechargeSnapshotOnlyAppendsCumulativeChanges(t *testing.T) {
	rates := openRatesCostTestDB(t)
	base := time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC)
	baseline := &ChannelRechargeSnapshot{
		ChannelID:   6,
		ChannelName: "Upstream-D Sub2API",
		TotalAmount: 710,
		Source:      "user_profile_total",
		Complete:    true,
		SampledAt:   base,
	}
	created, err := rates.RecordChannelRechargeSnapshot(baseline)
	if err != nil || !created || baseline.Kind != "baseline" || baseline.DeltaAmount != 0 {
		t.Fatalf("baseline: created=%v err=%v row=%+v", created, err, baseline)
	}

	duplicate := &ChannelRechargeSnapshot{
		ChannelID:   6,
		ChannelName: "Upstream-D Sub2API",
		TotalAmount: 710,
		Source:      "user_profile_total",
		Complete:    true,
		SampledAt:   base.Add(time.Hour),
	}
	created, err = rates.RecordChannelRechargeSnapshot(duplicate)
	if err != nil || created {
		t.Fatalf("duplicate: created=%v err=%v", created, err)
	}

	recharge := &ChannelRechargeSnapshot{
		ChannelID:   6,
		ChannelName: "Upstream-D Sub2API",
		TotalAmount: 760,
		Source:      "user_profile_total",
		Complete:    true,
		SampledAt:   base.Add(2 * time.Hour),
	}
	created, err = rates.RecordChannelRechargeSnapshot(recharge)
	if err != nil || !created || recharge.Kind != "recharge" || recharge.DeltaAmount != 50 {
		t.Fatalf("recharge: created=%v err=%v row=%+v", created, err, recharge)
	}

	correction := &ChannelRechargeSnapshot{
		ChannelID:   6,
		ChannelName: "Upstream-D Sub2API",
		TotalAmount: 755,
		Source:      "redeem_history",
		Complete:    false,
		SampledAt:   base.Add(3 * time.Hour),
	}
	created, err = rates.RecordChannelRechargeSnapshot(correction)
	if err != nil || !created || correction.Kind != "correction" || correction.DeltaAmount != -5 {
		t.Fatalf("correction: created=%v err=%v row=%+v", created, err, correction)
	}

	var rows []ChannelRechargeSnapshot
	if err := rates.db.Where("channel_id = ?", 6).Order("id asc").Find(&rows).Error; err != nil {
		t.Fatalf("load rows: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
}

func TestDailyCostDoesNotReplaceObservedValueWithUpstreamZero(t *testing.T) {
	rates := openRatesCostTestDB(t)
	day := "2026-07-16"
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 2,
		CostDate:  day,
		Cost:      12.5,
		Source:    "monitor_today",
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save observed cost: %v", err)
	}
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 2,
		CostDate:  day,
		Cost:      0,
		Source:    "sub2api_history",
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save zero history: %v", err)
	}

	var row ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 2, day).First(&row).Error; err != nil {
		t.Fatalf("load daily cost: %v", err)
	}
	if row.Cost != 12.5 || row.Source != "monitor_today" {
		t.Fatalf("daily cost overwritten: %+v", row)
	}
}

func TestFinalizeDailyCostDoesNotUseBoundarySnapshots(t *testing.T) {
	rates := openRatesCostTestDB(t)
	channelID := uint(7)
	openingDate := "2026-07-16"
	closingDate := "2026-07-17"
	if _, err := rates.CaptureChannelReconciliationSnapshot(&ChannelReconciliationSnapshot{
		ChannelID:              channelID,
		BoundaryDate:           openingDate,
		Balance:                100,
		TotalCompletedRecharge: 40,
		SampledAt:              time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("capture opening: %v", err)
	}
	if _, err := rates.CaptureChannelReconciliationSnapshot(&ChannelReconciliationSnapshot{
		ChannelID:              channelID,
		BoundaryDate:           closingDate,
		Balance:                70,
		TotalCompletedRecharge: 80,
		SampledAt:              time.Date(2026, 7, 17, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("capture closing: %v", err)
	}

	source, err := rates.FinalizeChannelCostDaily(channelID, openingDate, closingDate, time.Now())
	if err != nil {
		t.Fatalf("finalize daily cost: %v", err)
	}
	if source != ChannelCostSourcePendingReconciliation {
		t.Fatalf("source = %q, want %q", source, ChannelCostSourcePendingReconciliation)
	}

	var row ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", channelID, openingDate).First(&row).Error; err != nil {
		t.Fatalf("load finalized cost: %v", err)
	}
	if row.Cost != 0 {
		t.Fatalf("cost = %v, want 0", row.Cost)
	}
}

func TestDailyCostUsageRecordsAreFrozen(t *testing.T) {
	rates := openRatesCostTestDB(t)
	day := "2026-07-16"
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 9,
		CostDate:  day,
		Cost:      12.5,
		Source:    ChannelCostSourceUsageRecords,
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save usage records: %v", err)
	}
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 9,
		CostDate:  day,
		Cost:      0,
		Source:    ChannelCostSourcePendingReconciliation,
		SyncedAt:  time.Now(),
	}); err != nil {
		t.Fatalf("save later missing records: %v", err)
	}
	var row ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 9, day).First(&row).Error; err != nil {
		t.Fatalf("load daily cost: %v", err)
	}
	if row.Cost != 12.5 || row.Source != ChannelCostSourceUsageRecords {
		t.Fatalf("usage record cost changed: %+v", row)
	}
}

func TestUpstreamUsageStatsRemainAuthoritativeOverUsageRecordDetail(t *testing.T) {
	rates := openRatesCostTestDB(t)
	date := "2026-07-16"
	capturedAt := time.Date(2026, 7, 17, 12, 1, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))

	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 10,
		CostDate:  date,
		Cost:      8,
		Source:    ChannelCostSourceUsageRecords,
		SyncedAt:  capturedAt,
	}); err != nil {
		t.Fatalf("save usage record total: %v", err)
	}
	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 10,
		CostDate:  date,
		Cost:      9.25,
		Source:    ChannelCostSourceUpstreamUsageStats,
		SyncedAt:  capturedAt,
	}); err != nil {
		t.Fatalf("save upstream usage stats: %v", err)
	}

	var row ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 10, date).First(&row).Error; err != nil {
		t.Fatalf("load daily cost: %v", err)
	}
	if row.Cost != 9.25 || row.Source != ChannelCostSourceUpstreamUsageStats {
		t.Fatalf("daily cost = %+v", row)
	}

	if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
		ChannelID: 11,
		CostDate:  date,
		Cost:      9.25,
		Source:    ChannelCostSourceUpstreamUsageStats,
		SyncedAt:  capturedAt,
	}); err != nil {
		t.Fatalf("save stats before detail: %v", err)
	}
	created, err := rates.CaptureChannelUsageRecords(11, date, []UsageRecordInput{{
		UpstreamUsageID: 1002,
		APIKeyID:        51,
		OccurredAt:      capturedAt.Add(-13 * time.Hour),
		ActualCost:      7,
		Cost:            7,
	}}, capturedAt)
	if err != nil || !created {
		t.Fatalf("detail capture: created=%v err=%v", created, err)
	}
	row = ChannelCostDaily{}
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 11, date).First(&row).Error; err != nil {
		t.Fatalf("reload daily cost: %v", err)
	}
	if row.Cost != 9.25 || row.Source != ChannelCostSourceUpstreamUsageStats {
		t.Fatalf("authoritative stats were overwritten: %+v", row)
	}
}

func TestCaptureChannelUsageRecordsKeepsFirstSuccessfulCapture(t *testing.T) {
	rates := openRatesCostTestDB(t)
	date := "2026-07-16"
	capturedAt := time.Date(2026, 7, 17, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	created, err := rates.CaptureChannelUsageRecords(11, date, []UsageRecordInput{{
		UpstreamUsageID: 901,
		APIKeyID:        22,
		OccurredAt:      capturedAt.Add(-time.Hour),
		ActualCost:      1.5,
		Cost:            0.5,
	}}, capturedAt)
	if err != nil || !created {
		t.Fatalf("first capture: created=%v err=%v", created, err)
	}
	created, err = rates.CaptureChannelUsageRecords(11, date, []UsageRecordInput{{
		UpstreamUsageID: 901,
		APIKeyID:        22,
		OccurredAt:      capturedAt.Add(-time.Hour),
		ActualCost:      9,
		Cost:            3,
	}}, capturedAt.Add(time.Hour))
	if err != nil || created {
		t.Fatalf("second capture: created=%v err=%v", created, err)
	}
	var capture ChannelUsageCapture
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 11, date).First(&capture).Error; err != nil {
		t.Fatalf("load capture: %v", err)
	}
	if capture.RecordCount != 1 || capture.Cost != 1.5 {
		t.Fatalf("capture = %+v", capture)
	}
	var daily ChannelCostDaily
	if err := rates.db.Where("channel_id = ? AND cost_date = ?", 11, date).First(&daily).Error; err != nil {
		t.Fatalf("load day ledger: %v", err)
	}
	if daily.Cost != 1.5 || daily.Source != ChannelCostSourceUsageRecords {
		t.Fatalf("daily = %+v", daily)
	}
}

func TestDeleteArchivedUsageRecordsBeforeKeepsUnconfirmedAndRecentRows(t *testing.T) {
	rates := openRatesCostTestDB(t)
	confirmedAt := time.Date(2026, 10, 1, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	if err := rates.db.Create(&OHLaoDailyAccountingClosure{
		BusinessDate: "2026-06-01",
		ConfirmedAt:  confirmedAt,
	}).Error; err != nil {
		t.Fatalf("create confirmed closure: %v", err)
	}
	if err := rates.db.Create(&OHLaoDailyAccountingClosure{
		BusinessDate: "2026-06-02",
	}).Error; err != nil {
		t.Fatalf("create unconfirmed closure: %v", err)
	}
	rows := []ChannelUsageRecord{
		{ChannelID: 1, UpstreamUsageID: 101, APIKeyID: 11, CostDate: "2026-06-01", OccurredAt: confirmedAt, ActualCost: 1, Cost: 1, CapturedAt: confirmedAt},
		{ChannelID: 1, UpstreamUsageID: 102, APIKeyID: 11, CostDate: "2026-06-02", OccurredAt: confirmedAt, ActualCost: 2, Cost: 2, CapturedAt: confirmedAt},
		{ChannelID: 1, UpstreamUsageID: 103, APIKeyID: 11, CostDate: "2026-10-01", OccurredAt: confirmedAt, ActualCost: 3, Cost: 3, CapturedAt: confirmedAt},
	}
	if err := rates.db.Create(&rows).Error; err != nil {
		t.Fatalf("create usage rows: %v", err)
	}
	deleted, err := rates.DeleteArchivedUsageRecordsBefore("2026-07-01")
	if err != nil {
		t.Fatalf("delete archived usage rows: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted rows = %d, want 1", deleted)
	}
	var remaining int64
	if err := rates.db.Model(&ChannelUsageRecord{}).Count(&remaining).Error; err != nil {
		t.Fatalf("count remaining usage rows: %v", err)
	}
	if remaining != 2 {
		t.Fatalf("remaining rows = %d, want 2", remaining)
	}
}

func TestSyncChannelRatesHandlesCreateUpdateTouchDelete(t *testing.T) {
	rates := openRatesCostTestDB(t)
	t1 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	if err := rates.SyncChannelRates(7, RateSyncBatch{
		CreateSnapshots: []RateSnapshot{
			{ModelName: "alpha", Description: "d1", Ratio: 1.0, CompletionRatio: 2.0},
			{ModelName: "beta", Description: "d2", Ratio: 2.0, CompletionRatio: 3.0},
			{ModelName: "gamma", Description: "d3", Ratio: 3.0, CompletionRatio: 4.0},
		},
		SyncedAt: t1,
	}); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	existing, err := rates.ListByChannel(7)
	if err != nil || len(existing) != 3 {
		t.Fatalf("initial list = %d err=%v", len(existing), err)
	}
	byName := map[string]RateSnapshot{}
	for _, item := range existing {
		byName[item.ModelName] = item
	}

	t2 := t1.Add(15 * time.Minute)
	oldRatio := 2.0
	oldComp := 3.0
	if err := rates.SyncChannelRates(7, RateSyncBatch{
		CreateSnapshots: []RateSnapshot{
			{ModelName: "delta", Description: "d4", Ratio: 4.0, CompletionRatio: 5.0},
		},
		UpdateSnapshots: []RateSnapshot{
			{ID: byName["beta"].ID, ModelName: "beta", Description: "d2-new", Ratio: 2.5, CompletionRatio: 3.5},
		},
		TouchModelNames: []string{"alpha"},
		Changes: []RateChangeLog{
			{ModelName: "beta", OldRatio: &oldRatio, NewRatio: 2.5, OldCompletionRatio: &oldComp, NewCompletionRatio: 3.5},
		},
		DeleteModels: []string{"gamma"},
		SyncedAt:     t2,
	}); err != nil {
		t.Fatalf("second sync: %v", err)
	}

	after, err := rates.ListByChannel(7)
	if err != nil {
		t.Fatalf("list after sync: %v", err)
	}
	if len(after) != 3 {
		t.Fatalf("after count = %d, want 3", len(after))
	}
	afterMap := map[string]RateSnapshot{}
	for _, item := range after {
		afterMap[item.ModelName] = item
	}
	if _, ok := afterMap["gamma"]; ok {
		t.Fatal("gamma should have been deleted")
	}
	if !afterMap["alpha"].FirstSeenAt.Equal(t1) || !afterMap["alpha"].LastSeenAt.Equal(t2) {
		t.Fatalf("alpha timestamps = (%v, %v), want (%v, %v)", afterMap["alpha"].FirstSeenAt, afterMap["alpha"].LastSeenAt, t1, t2)
	}
	if afterMap["beta"].Ratio != 2.5 || afterMap["beta"].Description != "d2-new" {
		t.Fatalf("beta not updated: %+v", afterMap["beta"])
	}
	if afterMap["delta"].Ratio != 4.0 || !afterMap["delta"].FirstSeenAt.Equal(t2) {
		t.Fatalf("delta not created properly: %+v", afterMap["delta"])
	}

	var logs []RateChangeLog
	if err := rates.db.Where("channel_id = ?", 7).Find(&logs).Error; err != nil {
		t.Fatalf("query change logs: %v", err)
	}
	if len(logs) != 1 || logs[0].ModelName != "beta" || logs[0].NewRatio != 2.5 {
		t.Fatalf("unexpected change logs: %+v", logs)
	}
}
