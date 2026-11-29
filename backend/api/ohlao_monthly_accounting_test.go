package api

import (
	"testing"
	"time"
)

func TestClosedOHLaoCalendarMonth(t *testing.T) {
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, loc)

	tests := []struct {
		name       string
		rangeValue ohlaoBillingRange
		want       bool
	}{
		{
			name:       "complete month",
			rangeValue: ohlaoBillingRange{Start: start, End: start.AddDate(0, 1, 0)},
			want:       true,
		},
		{
			name:       "single day",
			rangeValue: ohlaoBillingRange{Start: start, End: start.AddDate(0, 0, 1)},
			want:       false,
		},
		{
			name:       "cross month range",
			rangeValue: ohlaoBillingRange{Start: start, End: start.AddDate(0, 2, 0)},
			want:       false,
		},
		{
			name:       "partial month",
			rangeValue: ohlaoBillingRange{Start: start.AddDate(0, 0, 1), End: start.AddDate(0, 1, 0)},
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isClosedOHLaoCalendarMonth(tt.rangeValue); got != tt.want {
				t.Fatalf("isClosedOHLaoCalendarMonth() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNormalizeBusinessCostCategoryAllowsMonthlyAdjustment(t *testing.T) {
	if got := normalizeBusinessCostCategory(" monthly_adjustment "); got != "monthly_adjustment" {
		t.Fatalf("normalizeBusinessCostCategory() = %q, want monthly_adjustment", got)
	}
}
