package api

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestBusinessChannelAnalysisKeepsSnapshotCoverageSeparateFromUsageValue(t *testing.T) {
	rows := buildOHLaoBusinessChannelAnalysis(
		[]ohlaoBusinessAnalysis{
			{ChannelID: 17, ChannelName: "SIX", Requests: 4, BilledCost: 3.665346864, ActualCost: 10},
			{ChannelID: 17, ChannelName: "SIX", InternalUser: true, BilledCost: 13.415466588, ActualCost: 89.54047392},
		},
		map[uint]ohlaoChannelCostResult{
			17: {Cost: 11.0846, Source: "channel_snapshot"},
		},
		nil,
		nil,
	)
	if len(rows) != 1 {
		t.Fatalf("channel rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if math.Abs(row.InternalBilledCost-13.415466588) > 0.0000001 {
		t.Fatalf("internal billed = %v, want 13.415466588", row.InternalBilledCost)
	}
	if !row.ProfitComparable {
		t.Fatal("profit comparable = false, want administrator usage recorded separately")
	}
	if row.CostDisputed {
		t.Fatal("cost disputed = true, want false when authoritative channel snapshot exists even if local discount price differs")
	}
	if row.CostCoverageIncomplete {
		t.Fatal("cost coverage incomplete = true, want false because a value mismatch is not a snapshot gap")
	}
}

func TestApplyChannelProfitReconciliationUsesConfirmedCost(t *testing.T) {
	updatedAt := time.Date(2026, 8, 3, 2, 0, 0, 0, time.UTC)
	rows := []ohlaoBusinessAnalysis{{
		ChannelID:              17,
		BilledCost:             3.665346864,
		ActualCost:             11.0846,
		UpstreamReportedCost:   11.0846,
		InternalBilledCost:     13.415466588,
		CostDisputed:           true,
		CostCoverageIncomplete: true,
		ProfitComparable:       false,
		Profit:                 -7.419253136,
	}}

	applyOHLaoChannelProfitReconciliations(rows, map[uint]storage.OHLaoChannelProfitReconciliation{
		17: {
			ID:                         5,
			ConfirmedCost:              2.9,
			RecordedUpstreamCost:       11.0846,
			RecordedExternalBilledCost: 3.665346864,
			RecordedInternalBilledCost: 13.415466588,
			Note:                       "管理员使用已单独核减",
			UpdatedAt:                  updatedAt,
		},
	})

	row := rows[0]
	if row.ReconciliationID == nil || *row.ReconciliationID != 5 {
		t.Fatalf("reconciliation id = %v, want 5", row.ReconciliationID)
	}
	if math.Abs(row.ActualCost-2.9) > 0.0000001 {
		t.Fatalf("confirmed operating cost = %v, want 2.9", row.ActualCost)
	}
	if math.Abs(row.UpstreamReportedCost-11.0846) > 0.0000001 {
		t.Fatalf("upstream evidence = %v, want 11.0846", row.UpstreamReportedCost)
	}
	if row.ReconciliationUpstreamCost == nil || math.Abs(*row.ReconciliationUpstreamCost-11.0846) > 0.0000001 {
		t.Fatalf("saved upstream evidence = %v, want 11.0846", row.ReconciliationUpstreamCost)
	}
	if row.ReconciliationExternalBilledCost == nil || math.Abs(*row.ReconciliationExternalBilledCost-3.665346864) > 0.0000001 {
		t.Fatalf("saved external billed evidence = %v, want 3.665346864", row.ReconciliationExternalBilledCost)
	}
	if row.ReconciliationInternalBilledCost == nil || math.Abs(*row.ReconciliationInternalBilledCost-13.415466588) > 0.0000001 {
		t.Fatalf("saved internal billed evidence = %v, want 13.415466588", row.ReconciliationInternalBilledCost)
	}
	if math.Abs(row.Profit-0.765346864) > 0.0000001 {
		t.Fatalf("profit = %v, want 0.765346864", row.Profit)
	}
	if !row.ProfitComparable || row.CostDisputed || row.CostCoverageIncomplete {
		t.Fatalf("reconciled status comparable=%v disputed=%v incomplete=%v, want true false false", row.ProfitComparable, row.CostDisputed, row.CostCoverageIncomplete)
	}
}

func TestApplyBusinessChannelCostsUsesSavedReconciliation(t *testing.T) {
	billing := ohlaoRateMonitorBilling{
		TodayUserBilledCost: 3.665346864,
		TotalUserBilledCost: 3.665346864,
	}
	applyOHLaoBillingBusinessChannelCosts(&billing, []ohlaoBusinessAnalysis{{
		ChannelID:  17,
		ActualCost: 2.9,
	}})
	if math.Abs(billing.TotalUpstreamCost-2.9) > 0.0000001 {
		t.Fatalf("total operating cost = %v, want 2.9", billing.TotalUpstreamCost)
	}
	if math.Abs(billing.TotalProfit-0.765346864) > 0.0000001 {
		t.Fatalf("total profit = %v, want 0.765346864", billing.TotalProfit)
	}
}

func TestLoadChannelProfitReconciliationsUsesClosedBillingMonth(t *testing.T) {
	db := openTestDB(t)
	reconciliation := storage.OHLaoChannelProfitReconciliation{
		ChannelID:                  17,
		ChannelName:                "SIX",
		RangeKey:                   "custom",
		RangeStart:                 "2026-08-01",
		RangeEnd:                   "2026-08-31",
		ConfirmedCost:              2.9,
		RecordedUpstreamCost:       11.0846,
		RecordedExternalBilledCost: 3.665346864,
		RecordedInternalBilledCost: 13.415466588,
		Currency:                   "USD",
	}
	if err := db.Create(&reconciliation).Error; err != nil {
		t.Fatalf("create reconciliation: %v", err)
	}

	got, err := loadOHLaoChannelProfitReconciliations(context.Background(), db, ohlaoBillingRange{
		Key:        "custom",
		Start:      time.Date(2026, 8, 1, 0, 0, 0, 0, ohlaoBillingLocation()),
		End:        time.Date(2026, 9, 1, 0, 0, 0, 0, ohlaoBillingLocation()),
		StartLabel: "2026-08-01",
		EndLabel:   "2026-08-31",
	}, nil)
	if err != nil {
		t.Fatalf("load reconciliations: %v", err)
	}
	if row, ok := got[17]; !ok || math.Abs(row.ConfirmedCost-2.9) > 0.0000001 {
		t.Fatalf("loaded reconciliation = %#v, want channel 17 with cost 2.9", row)
	}
}
