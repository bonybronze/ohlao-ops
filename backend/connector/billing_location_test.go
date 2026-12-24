package connector

import (
	"testing"
	"time"
)

// Issue #48: the business day starts at Beijing midnight even when the
// process timezone is UTC (00:30 Beijing is still the previous UTC date).
func TestBillingDayStartUsesBeijingMidnight(t *testing.T) {
	now := time.Date(2026, 5, 31, 16, 30, 0, 0, time.UTC) // 2026-06-01 00:30 Beijing
	got := BillingDayStart(now)
	want := time.Date(2026, 5, 31, 16, 0, 0, 0, time.UTC) // 2026-06-01 00:00 Beijing
	if !got.Equal(want) {
		t.Fatalf("BillingDayStart(%s) = %s, want %s", now, got, want)
	}
	if got.Format("2006-01-02 15:04:05") != "2026-06-01 00:00:00" {
		t.Fatalf("BillingDayStart formatted = %s, want 2026-06-01 00:00:00", got.Format("2006-01-02 15:04:05"))
	}
}
