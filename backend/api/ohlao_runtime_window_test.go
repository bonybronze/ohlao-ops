package api

import (
	"testing"
	"time"
)

func TestParseCustomAnd7dRuntimeWindows(t *testing.T) {
	w7 := ohlaoRuntimeWindowFromQuery("7d")
	if w7.Key != "7d" || w7.Label != "7天" || w7.Minutes != 10080 {
		t.Fatalf("unexpected 7d window: %+v", w7)
	}
	if dur, cnt, fmtStr := runtimeTimelineSpec(w7); dur != 6*time.Hour || cnt != 28 || fmtStr != "01-02 15h" {
		t.Fatalf("unexpected 7d timeline spec: dur=%v cnt=%d fmt=%s", dur, cnt, fmtStr)
	}

	loc := ohlaoBillingLocation()
	now := time.Date(2026, 12, 1, 18, 0, 0, 0, loc)
	wc := parseCustomRuntimeWindow("2026-11-25", "2026-11-28", now)
	if wc.Key != "custom" || !wc.IsCustom || wc.Label != "11-25 ~ 11-28" {
		t.Fatalf("unexpected custom window: %+v", wc)
	}
	if wc.End.Sub(wc.Start) != 4*24*time.Hour {
		t.Fatalf("expected 4 days span, got %v", wc.End.Sub(wc.Start))
	}
	if dur, cnt, fmtStr := runtimeTimelineSpec(wc); dur != 6*time.Hour || cnt == 0 || fmtStr != "01-02 15h" {
		t.Fatalf("unexpected 4d custom timeline spec: dur=%v cnt=%d fmt=%s", dur, cnt, fmtStr)
	}

	// Span > 30 days should be clamped to 30 days ending at endDate
	clamped := parseCustomRuntimeWindow("2026-09-01", "2026-11-30", now)
	if clamped.End.Sub(clamped.Start) != 30*24*time.Hour {
		t.Fatalf("expected 30d clamp, got %v", clamped.End.Sub(clamped.Start))
	}
	if dur, cnt, fmtStr := runtimeTimelineSpec(clamped); dur != 24*time.Hour || cnt != 30 || fmtStr != "01-02" {
		t.Fatalf("unexpected 30d timeline spec: dur=%v cnt=%d fmt=%s", dur, cnt, fmtStr)
	}
}
