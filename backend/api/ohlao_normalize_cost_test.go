package api

import (
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestOHLaoNormalizeCostDailyPointsPreservesObservedDates(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "custom",
		Start:      start,
		End:        start.AddDate(0, 0, 3),
		StartLabel: "2026-07-01",
		EndLabel:   "2026-07-03",
	}
	points := ohlaoNormalizeCostDailyPoints(&connector.CostRangeResult{
		Daily: []connector.CostDailyPoint{
			{Date: "2026-07-02", Cost: 1.25, Observed: true},
			{Date: "2026-07-02", Cost: 0.75},
		},
	}, r)
	if len(points) != 3 {
		t.Fatalf("points = %d, want 3", len(points))
	}
	if points[0].Observed || points[2].Observed {
		t.Fatalf("missing dates must remain unobserved: %#v", points)
	}
	if !points[1].Observed || math.Abs(points[1].Cost-2) > 0.0000001 {
		t.Fatalf("observed point = %#v, want cost 2", points[1])
	}
}
