package api

import (
	"testing"
	"time"
)

func TestOHLaoGroupAvailabilityStatus(t *testing.T) {
	tests := []struct {
		name      string
		total     int64
		available int64
		want      string
	}{
		{name: "available account", total: 3, available: 1, want: "operational"},
		{name: "all accounts unavailable", total: 3, available: 0, want: "unavailable"},
		{name: "empty group", total: 0, available: 0, want: "observing"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ohlaoGroupAvailabilityStatus(test.total, test.available); got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestResolveOHLaoGroupStatusUsesFreshProbe(t *testing.T) {
	now := time.Date(2026, 8, 18, 14, 0, 0, 0, time.UTC)
	fresh := now.Add(-30 * time.Second)
	status, source, reason := resolveOHLaoGroupStatus(5, 3, "degraded", &fresh, 60, now)
	if status != "degraded" || source != "active_probe" || reason != "probe_degraded" {
		t.Fatalf("fresh probe = %q, %q, %q", status, source, reason)
	}
}

func TestResolveOHLaoGroupStatusFailsClosedWhenProbeStale(t *testing.T) {
	now := time.Date(2026, 8, 18, 14, 0, 0, 0, time.UTC)
	stale := now.Add(-16 * time.Minute)
	status, source, reason := resolveOHLaoGroupStatus(5, 3, "operational", &stale, 60, now)
	if status != "observing" || source != "active_probe" || reason != "probe_stale" {
		t.Fatalf("stale probe = %q, %q, %q", status, source, reason)
	}
}

func TestResolveOHLaoGroupStatusMapsProbeFailureToUnavailable(t *testing.T) {
	now := time.Date(2026, 8, 18, 14, 0, 0, 0, time.UTC)
	fresh := now.Add(-30 * time.Second)
	status, source, reason := resolveOHLaoGroupStatus(5, 3, "failed", &fresh, 600, now)
	if status != "unavailable" || source != "active_probe" || reason != "probe_failed" {
		t.Fatalf("failed probe = %q, %q, %q", status, source, reason)
	}
}

func TestOHLaoUnmonitoredGroupStatusFailsClosed(t *testing.T) {
	tests := []struct {
		name      string
		total     int64
		available int64
		status    string
		reason    string
	}{
		{name: "capacity without probe", total: 3, available: 1, status: "observing", reason: "no_probe_configured"},
		{name: "no available account", total: 3, available: 0, status: "unavailable", reason: "no_available_accounts"},
		{name: "empty group", total: 0, available: 0, status: "observing", reason: "no_probe_configured"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status, reason := ohlaoUnmonitoredGroupStatus(test.total, test.available)
			if status != test.status || reason != test.reason {
				t.Fatalf("unmonitored status = %q, %q; want %q, %q", status, reason, test.status, test.reason)
			}
		})
	}
}

func TestResolveOHLaoPassiveGroupStatusUsesTenMinuteMetrics(t *testing.T) {
	now := time.Date(2026, 8, 19, 3, 10, 20, 0, time.UTC)
	metrics := []ohlaoV2MetricPoint{
		{BucketStart: time.Date(2026, 8, 19, 3, 0, 0, 0, time.UTC), Requests: 80, Errors: 2},
		{BucketStart: time.Date(2026, 8, 19, 3, 5, 0, 0, time.UTC), Requests: 70, Errors: 12},
		{BucketStart: time.Date(2026, 8, 19, 3, 10, 0, 0, time.UTC), Requests: 60, Errors: 18},
	}
	thresholds := ohlaoV2Thresholds{MinimumSample: 50, WarningErrorRate: 0.05, CriticalErrorRate: 0.20}
	status, source, reason, checkedAt, requests, errorRate, timeline := resolveOHLaoPassiveGroupStatus(4, 3, metrics, thresholds, 5*time.Minute, now)
	if status != "degraded" || source != "passive_monitor" || reason != "passive_error_warning" {
		t.Fatalf("passive status = %q, %q, %q", status, source, reason)
	}
	if checkedAt == nil || requests != 210 || errorRate == nil || *errorRate < 0.15 || *errorRate > 0.16 {
		t.Fatalf("passive metrics = checkedAt=%v requests=%d errorRate=%v", checkedAt, requests, errorRate)
	}
	if len(timeline) != 3 || timeline[0].Status != "operational" || timeline[1].Status != "degraded" || timeline[2].Status != "unavailable" {
		t.Fatalf("passive timeline = %#v", timeline)
	}
}

func TestResolveOHLaoPassiveGroupStatusMarksLowSampleAsObserving(t *testing.T) {
	now := time.Date(2026, 8, 19, 3, 10, 20, 0, time.UTC)
	metrics := []ohlaoV2MetricPoint{{BucketStart: now.Truncate(time.Minute), Requests: 12, Errors: 0}}
	thresholds := ohlaoV2Thresholds{MinimumSample: 50, WarningErrorRate: 0.05, CriticalErrorRate: 0.20}
	status, source, reason, _, _, _, timeline := resolveOHLaoPassiveGroupStatus(2, 1, metrics, thresholds, 5*time.Minute, now)
	if status != "observing" || source != "passive_monitor" || reason != "passive_sample_insufficient" {
		t.Fatalf("low sample status = %q, %q, %q", status, source, reason)
	}
	if len(timeline) != 3 || timeline[2].Status != "observing" {
		t.Fatalf("low sample timeline = %#v", timeline)
	}
}
