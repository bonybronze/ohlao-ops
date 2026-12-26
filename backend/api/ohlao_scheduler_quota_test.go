package api

import (
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestComputeOHLaoGroupQuotaSummariesDeduplicatesSharedChannelsAndAggregatesOAuth(t *testing.T) {
	now := time.Now()
	future := now.Add(2 * time.Hour)
	bal1 := 120.50
	bal2 := 8.20
	zero := 0.0

	channels := []storage.Channel{
		{ID: 1, Name: "upstream-a", SiteURL: "https://api-a.example.com", LastBalance: &bal1, BalanceThreshold: 20},
		{ID: 2, Name: "upstream-b", SiteURL: "https://api-b.example.com", LastBalance: &bal2, BalanceThreshold: 15},
		{ID: 3, Name: "upstream-empty", SiteURL: "https://api-c.example.com", LastBalance: &zero, BalanceThreshold: 10},
	}

	accounts := []schedulerQuotaAccount{
		// Group 10 has 2 keys bound to the SAME channel 1 (must count $120.50 only once!) + 1 key on channel 2 ($8.20, low)
		{
			ID: 101, Status: "active", Schedulable: true, Priority: 20,
			BaseURL:  "https://api-a.example.com/v1",
			GroupIDs: []int64{10},
		},
		{
			ID: 102, Status: "active", Schedulable: true, Priority: 35,
			ExtraJSON: `{"ohlao_upstream_binding":{"channel_id":1}}`,
			GroupIDs:  []int64{10},
		},
		{
			ID: 103, Status: "active", Schedulable: true, Priority: 50,
			ExtraJSON: `{"ohlao_upstream_binding":{"channel_id":2}}`,
			GroupIDs:  []int64{10},
		},
		// Inactive disabled account on channel 3 should not contribute balance or priority span
		{
			ID: 104, Status: "disabled", Schedulable: false, Priority: 99,
			ExtraJSON: `{"ohlao_upstream_binding":{"channel_id":3}}`,
			GroupIDs:  []int64{10},
		},
		// Group 20 is pure OAuth (Codex) with no bound upstream dollar balance
		{
			ID: 201, Status: "active", Schedulable: true, Priority: 25,
			ExtraJSON:        `{"codex_5h_used_percent":20}`,
			SessionWindowEnd: &future,
			GroupIDs:         []int64{20},
		},
		{
			ID: 202, Status: "active", Schedulable: true, Priority: 40,
			ExtraJSON:        `{"codex_5h_used_percent":40}`,
			SessionWindowEnd: &future,
			GroupIDs:         []int64{20},
		},
	}

	summaries := computeOHLaoGroupQuotaSummaries(accounts, channels, map[int64]storage.AdaptiveDispatchState{}, true, now)

	g10, ok := summaries[10]
	if !ok {
		t.Fatalf("missing group 10 summary")
	}
	if g10.AvailableBalanceUSD == nil || math.Abs(*g10.AvailableBalanceUSD-128.70) > 1e-6 {
		t.Fatalf("group 10 AvailableBalanceUSD = %v, want 128.70 (deduplicated)", g10.AvailableBalanceUSD)
	}
	if g10.BalanceChannelCount != 2 || g10.LowBalanceChannelCount != 1 {
		t.Fatalf("group 10 channel counts = (%d, %d), want (2, 1)", g10.BalanceChannelCount, g10.LowBalanceChannelCount)
	}
	if g10.PriorityMin == nil || *g10.PriorityMin != 20 || g10.PriorityMax == nil || *g10.PriorityMax != 50 {
		t.Fatalf("group 10 priority span mismatch: min=%v max=%v", g10.PriorityMin, g10.PriorityMax)
	}
	if g10.SchedulingMode != "weighted_lb" {
		t.Fatalf("group 10 mode = %q, want weighted_lb", g10.SchedulingMode)
	}

	g20, ok := summaries[20]
	if !ok {
		t.Fatalf("missing group 20 summary")
	}
	if g20.AvailableBalanceUSD != nil {
		t.Fatalf("pure OAuth group 20 should have nil AvailableBalanceUSD, got %v", *g20.AvailableBalanceUSD)
	}
	if g20.QuotaAccountCount != 2 || g20.AvgQuotaRemainingPct == nil || math.Abs(*g20.AvgQuotaRemainingPct-70) > 1e-6 {
		t.Fatalf("group 20 OAuth quota mismatch: count=%d avg=%v", g20.QuotaAccountCount, g20.AvgQuotaRemainingPct)
	}
}
