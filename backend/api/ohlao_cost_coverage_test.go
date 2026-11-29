package api

import (
	"math"
	"testing"
	"time"
)

func TestOHLaoChannelCostCoverageUsesCurrentTimeForOpenRange(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Now().In(loc)
	start := now.Add(-6 * time.Hour)
	end := now.Add(6 * time.Hour)
	rows := []ohlaoChannelCostSample{
		{ChannelID: 1, TodayCost: 1, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: 1, TodayCost: 2, SampledAt: now.Add(-10 * time.Minute)},
	}

	_, _, incomplete := ohlaoChannelCostCoverage(rows, start, end)
	if incomplete {
		t.Fatal("fresh open-range samples must be complete through the current time")
	}
}

func TestOHLaoChannelCostCoverageRejectsStaleOpenRange(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Now().In(loc)
	start := now.Add(-6 * time.Hour)
	end := now.Add(6 * time.Hour)
	rows := []ohlaoChannelCostSample{
		{ChannelID: 1, TodayCost: 1, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: 1, TodayCost: 2, SampledAt: now.Add(-2 * time.Hour)},
	}

	_, _, incomplete := ohlaoChannelCostCoverage(rows, start, end)
	if !incomplete {
		t.Fatal("stale open-range samples must remain incomplete")
	}
}

func TestSumOHLaoTodayCostIncrementsIgnoresTransientCounterOutlier(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 8, 16, 0, 0, 0, 0, loc)
	total := 307.8009
	rows := []ohlaoChannelCostSample{
		{ChannelID: 15, TodayCost: 25.5633, TotalCost: &total, SampledAt: start.Add(13*time.Hour + 45*time.Minute)},
		{ChannelID: 15, TodayCost: 3.8985, TotalCost: &total, SampledAt: start.Add(13*time.Hour + 45*time.Minute + time.Second)},
		{ChannelID: 15, TodayCost: 25.5666, TotalCost: &total, SampledAt: start.Add(14 * time.Hour)},
	}
	if got := sumOHLaoTodayCostIncrements(rows, start, start.AddDate(0, 0, 1)); math.Abs(got-25.5666) > 0.0000001 {
		t.Fatalf("transient counter outlier was counted: got %.8f", got)
	}
}

func TestSumOHLaoTodayCostIncrementsKeepsPersistentReset(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 8, 16, 0, 0, 0, 0, loc)
	total1 := 307.8
	total2 := 307.9
	rows := []ohlaoChannelCostSample{
		{ChannelID: 15, TodayCost: 25, TotalCost: &total1, SampledAt: start.Add(10 * time.Hour)},
		{ChannelID: 15, TodayCost: 3.9, TotalCost: &total1, SampledAt: start.Add(10*time.Hour + 15*time.Minute)},
		{ChannelID: 15, TodayCost: 4.1, TotalCost: &total2, SampledAt: start.Add(10*time.Hour + 30*time.Minute)},
	}
	if got := sumOHLaoTodayCostIncrements(rows, start, start.AddDate(0, 0, 1)); math.Abs(got-29.1) > 0.0000001 {
		t.Fatalf("persistent reset was discarded: got %.8f", got)
	}
}
