package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestOHLaoRateGuardCoverageUsesBaseline(t *testing.T) {
	now := time.Now()
	accounts := []ohlaoAccountKeyBaseline{
		{ID: 1, Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 11}, {ID: 12, GuardPaused: true}}},
		{ID: 2, Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 11}}},
		{ID: 3, RateGuardExempt: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 11}}},
	}
	ratio, margin := 1.0, 0.2
	observed := ohlaoRateMonitorItem{AccountID: 1, LocalGroupID: 11, ChannelMonitorEnabled: true, Matched: true, UpstreamRatio: &ratio, Margin: &margin}
	paused := observed
	paused.LocalGroupID, paused.GuardPaused = 12, true
	scan := buildOHLaoRateGuardScanStatus(nil, accounts, []ohlaoRateMonitorItem{observed, observed, paused}, nil, now)
	if scan.TotalRelations != 3 || scan.CoveredRelations != 2 || scan.UnknownRelations != 1 ||
		scan.ActiveRelations != 2 || scan.RecoveryRelations != 1 || scan.ExemptRelations != 1 {
		t.Fatalf("incorrect coverage or active/recovery/exempt boundary: %+v", scan)
	}
	if scan.CoveragePercent == nil || *scan.CoveragePercent < 66 || *scan.CoveragePercent > 67 {
		t.Fatalf("coverage: %v", scan.CoveragePercent)
	}
	unknown := observed
	unknown.Margin = nil
	scan = buildOHLaoRateGuardScanStatus(nil, accounts, []ohlaoRateMonitorItem{observed, unknown, paused}, nil, now)
	if scan.CoveredRelations != 1 {
		t.Fatalf("partially unknown relation counted as covered: %+v", scan)
	}
	empty := buildOHLaoRateGuardScanStatus(nil, nil, nil, nil, now)
	if empty.CoveragePercent != nil || nextOHLaoRateGuardStatus(ohlaoRateGuardStatus{}, empty, nil, now).State != "unknown" {
		t.Fatal("empty baseline must not look healthy/100%")
	}
}

func TestOHLaoRateGuardStatusPersistenceRecoveryAndStaleness(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	scan := &ohlaoRateGuardStatus{
		LastScanAt: &now, TotalRelations: 1, CoveredRelations: 1,
		Channels: []ohlaoRateGuardChannelStatus{{ChannelID: 1, ChannelName: "fixture"}, {ChannelID: 2}},
	}
	if err := recordOHLaoRateGuardStatus(ctx, db, scan, nil, now); err != nil {
		t.Fatal(err)
	}
	firstFailure := now.Add(time.Minute)
	scan.ChannelErrors = 1
	scan.Channels[0].Failed = true
	scan.Channels[0].Error = "status 401: credential expired"
	for i := 1; i <= 4; i++ {
		at := now.Add(time.Duration(i) * time.Minute)
		scan.LastScanAt = &at
		if err := recordOHLaoRateGuardStatus(ctx, db, scan, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	status, err := loadOHLaoRateGuardStatus(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	ch := status.Channels[0]
	if status.State != "degraded" || status.ConsecutiveFailures != 4 || ch.ConsecutiveFailures != 4 ||
		ch.LastSuccessAt == nil || !ch.LastSuccessAt.Equal(now) || ch.FailureSince == nil || !ch.FailureSince.Equal(firstFailure) || ch.Error != scan.Channels[0].Error {
		t.Fatalf("failure history lost: %+v %+v", status, ch)
	}
	failedAt := now.Add(5 * time.Minute)
	if err := recordOHLaoRateGuardStatus(ctx, db, nil, errors.New("fixture cycle error"), failedAt); err != nil {
		t.Fatal(err)
	}
	status, _ = loadOHLaoRateGuardStatus(ctx, db)
	if status.State != "failed" || status.LastScanAt.Equal(failedAt) || status.Channels[0].ConsecutiveFailures != 4 {
		t.Fatalf("cycle failure faked a channel scan: %+v", status)
	}
	if got := ohlaoRateGuardStatusView(status, failedAt.Add(ohlaoRateGuardStaleAfter+time.Second), "45 */1 * * * *"); got.State != "stale" {
		t.Fatalf("missed stale status: %+v", got)
	}
	recoveredAt := now.Add(6 * time.Minute)
	scan.LastScanAt, scan.ChannelErrors = &recoveredAt, 0
	scan.Channels = scan.Channels[:1]
	scan.Channels[0].Failed = false
	if err := recordOHLaoRateGuardStatus(ctx, db, scan, nil, recoveredAt); err != nil {
		t.Fatal(err)
	}
	status, _ = loadOHLaoRateGuardStatus(ctx, db)
	if status.State != "healthy" || status.ConsecutiveFailures != 0 || len(status.Channels) != 1 ||
		status.Channels[0].ConsecutiveFailures != 0 || status.Channels[0].FailureSince != nil || status.Channels[0].Error != "" ||
		!status.LastSuccessAt.Equal(recoveredAt) {
		t.Fatalf("recovery or inventory pruning failed: %+v", status)
	}
	var count int64
	db.Model(&storage.OHLaoRateGuardStatus{}).Count(&count)
	if count != 1 {
		t.Fatalf("unbounded history: %d rows", count)
	}
}

func TestOHLaoRateGuardStatusRespectsSchedule(t *testing.T) {
	now := time.Date(2026, 9, 6, 0, 0, 50, 0, time.UTC)
	status := ohlaoRateGuardStatus{State: "healthy", LastRunAt: &now}
	for _, tc := range []struct {
		name, cron string
		after      time.Duration
		state      string
	}{
		{"default overdue", "45 */1 * * * *", 4 * time.Minute, "stale"},
		{"slow not due", "45 */10 * * * *", 5 * time.Minute, "healthy"},
		{"slow overdue", "45 */10 * * * *", 13 * time.Minute, "stale"},
		{"invalid fallback", "invalid", 4 * time.Minute, "stale"},
		{"daily Shanghai", "0 0 9 * * *", 2 * time.Hour, "stale"},
		{"explicit timezone", "CRON_TZ=UTC 0 0 9 * * *", 2 * time.Hour, "healthy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ohlaoRateGuardStatusView(status, now.Add(tc.after), tc.cron); got.State != tc.state {
				t.Fatalf("state=%s, want %s", got.State, tc.state)
			}
		})
	}
}

func TestOHLaoRateGuardStatusSeparatesExecutionFromCoverage(t *testing.T) {
	now := time.Now().UTC()
	previous := ohlaoRateGuardStatus{State: "healthy", LastSuccessAt: &now, LastCompletedAt: &now}
	at := now.Add(time.Minute)
	scan := &ohlaoRateGuardStatus{
		LastScanAt: &at, TotalRelations: 10, CoveredRelations: 9, UnknownRelations: 1,
		CandidateRelations: 3, AttemptedRelations: 2, DeferredRelations: 1,
		PausedGroups: 1, RecoveredGroups: 1, ResumeAfterAccountID: 5916, ResumeAfterGroupID: 9,
	}
	partial := nextOHLaoRateGuardStatus(previous, scan, context.DeadlineExceeded, at)
	if partial.State != "partial" || !partial.LastCompletedAt.Equal(now) || !partial.LastSuccessAt.Equal(now) ||
		partial.ResumeAfterAccountID != 5916 || partial.AttemptedRelations != 2 || partial.DeferredRelations != 1 {
		t.Fatalf("partial progress not retained: %+v", partial)
	}
	deferred := *scan
	deferred.AttemptedRelations, deferred.PausedGroups, deferred.RecoveredGroups = 0, 0, 0
	deferred.DeferredRelations = deferred.CandidateRelations
	waiting := nextOHLaoRateGuardStatus(previous, &deferred, context.DeadlineExceeded, at)
	if waiting.State != "partial" || !waiting.LastCompletedAt.Equal(now) {
		t.Fatalf("unattempted candidates lost their safe continuation state: %+v", waiting)
	}
	scan.AttemptedRelations, scan.DeferredRelations = 3, 0
	complete := nextOHLaoRateGuardStatus(partial, scan, nil, at)
	if complete.State != "degraded" || !complete.LastCompletedAt.Equal(at) || !complete.LastSuccessAt.Equal(now) {
		t.Fatalf("successful execution must not claim full scan coverage: %+v", complete)
	}
	scan.CoveredRelations, scan.UnknownRelations = 10, 0
	healthy := nextOHLaoRateGuardStatus(complete, scan, nil, at)
	if healthy.State != "healthy" || !healthy.LastSuccessAt.Equal(at) || !healthy.LastCompletedAt.Equal(at) {
		t.Fatalf("full success missing: %+v", healthy)
	}
	scan.AttemptedRelations, scan.FailedRelations = 3, 3
	scan.PausedGroups, scan.RecoveredGroups = 0, 0
	failed := nextOHLaoRateGuardStatus(healthy, scan, errors.New("fixture transaction failure"), at)
	if failed.State != "failed" {
		t.Fatalf("no completed action must not look partially successful: %+v", failed)
	}
}

func TestOHLaoRateGuardStatusSkipsDisabledChannelFailures(t *testing.T) {
	channels := []storage.Channel{{ID: 1, MonitorEnabled: true}, {ID: 2, MonitorEnabled: false}}
	scan := buildOHLaoRateGuardScanStatus(channels, nil, nil, []ohlaoRateMonitorError{{ChannelID: 1, Message: "upstream timeout"}, {ChannelID: 2}}, time.Now())
	if scan.ChannelErrors != 1 || len(scan.Channels) != 1 || scan.Channels[0].ChannelID != 1 || scan.Channels[0].Error != "upstream timeout" {
		t.Fatalf("disabled channel reported as guard failure: %+v", scan)
	}
}

func TestOHLaoRateGuardNextScheduleDoesNotClaimARun(t *testing.T) {
	now := time.Date(2026, 11, 15, 0, 0, 50, 0, time.UTC)
	status := ohlaoRateGuardStatusView(ohlaoRateGuardStatus{State: "unknown"}, now, "45 */1 * * * *")
	if status.NextScheduledAt == nil || !status.NextScheduledAt.Equal(now.Add(55*time.Second)) || status.LastRunAt != nil || status.State != "unknown" {
		t.Fatalf("schedule must be visible without inventing an execution: %+v", status)
	}
	invalid := ohlaoRateGuardStatusView(ohlaoRateGuardStatus{State: "unknown"}, now, "invalid")
	if invalid.NextScheduledAt != nil {
		t.Fatal("invalid schedule must not invent a retry deadline")
	}
}

func TestOHLaoRateGuardStatusRetainsCursorAcrossEarlyFailure(t *testing.T) {
	now := time.Now()
	previous := ohlaoRateGuardStatus{State: "partial", ResumeAfterAccountID: 5916, ResumeAfterGroupID: 9,
		CandidateRelations: 3, AttemptedRelations: 2, PausedGroups: 2,
		LegacyResumeAfterAccountID: 5001, LegacyAttemptedAccounts: 2, LegacyFailedAccounts: 1}
	next := nextOHLaoRateGuardStatus(previous, nil, errors.New("fixture scan failure"), now)
	if next.State != "failed" || next.ResumeAfterAccountID != 5916 || next.ResumeAfterGroupID != 9 ||
		next.AttemptedRelations != 0 || next.PausedGroups != 0 || next.LegacyResumeAfterAccountID != 5001 || next.LegacyAttemptedAccounts != 0 {
		t.Fatalf("early failure lost cursor or reused old actions: %+v", next)
	}
	disabled := nextOHLaoRateGuardStatus(previous, &ohlaoRateGuardStatus{WriteDisabled: true, TotalRelations: 1, CoveredRelations: 1}, nil, now)
	if disabled.State != "disabled" || disabled.LastCompletedAt != nil || disabled.LastSuccessAt != nil {
		t.Fatalf("observe-only pass claimed action success: %+v", disabled)
	}
}

func TestOHLaoRateGuardStatusPersistsLegacyContinuation(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UTC()
	scan := &ohlaoRateGuardStatus{LastScanAt: &now, TotalRelations: 3, CoveredRelations: 3,
		LegacyCandidateAccounts: 2, LegacyAttemptedAccounts: 1, LegacyFailedAccounts: 1,
		LegacyDeferredAccounts: 1, LegacyResumeAfterAccountID: 5001}
	if err := recordOHLaoRateGuardStatus(context.Background(), db, scan, context.DeadlineExceeded, now); err != nil {
		t.Fatal(err)
	}
	status, err := loadOHLaoRateGuardStatus(context.Background(), db)
	if err != nil || status.State != "partial" || status.LegacyResumeAfterAccountID != 5001 ||
		status.LegacyDeferredAccounts != 1 || status.LastCompletedAt != nil {
		t.Fatalf("legacy continuation not visible or durable: %+v %v", status, err)
	}
	scan.LegacyAttemptedAccounts, scan.LegacyFailedAccounts, scan.LegacyDeferredAccounts = 2, 0, 0
	if err := recordOHLaoRateGuardStatus(context.Background(), db, scan, nil, now); err != nil {
		t.Fatal(err)
	}
	status, err = loadOHLaoRateGuardStatus(context.Background(), db)
	if err != nil || status.State != "healthy" || status.LastCompletedAt == nil {
		t.Fatalf("legacy completion not accounted: %+v %v", status, err)
	}
}

func TestOHLaoRateGuardConcurrentCompletions(t *testing.T) {
	db := openTestDB(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := recordOHLaoRateGuardStatus(context.Background(), db, nil, errors.New("fixture"), time.Now()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	status, err := loadOHLaoRateGuardStatus(context.Background(), db)
	if err != nil || status.ConsecutiveFailures != 8 {
		t.Fatalf("lost concurrent failures: %+v %v", status, err)
	}
}

func TestOHLaoRateGuardEarlyFailureRecordedWithCanceledContext(t *testing.T) {
	db := openTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RunOHLaoRateMarginGuard(ctx, &Deps{DB: db}); err == nil {
		t.Fatal("missing dependencies must fail")
	}
	status, err := loadOHLaoRateGuardStatus(context.Background(), db)
	if err != nil || status.State != "failed" || status.LastRunAt == nil {
		t.Fatalf("early failure not recorded: %+v %v", status, err)
	}
}

func TestOHLaoRateGuardStatusEndpointDoesNotProbeUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	Register(router, &Deps{DB: db})
	for _, path := range []string{"/api/ohlao/rate-guard/status", "/healthz"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestOHLaoRateGuardUnknownBreakdownAndInvertedAccounts(t *testing.T) {
	now := time.Now().UTC()
	channels := []storage.Channel{
		{ID: 1, Name: "enabled-ok", SiteURL: "https://ok.example", MonitorEnabled: true},
		{ID: 2, Name: "enabled-err", SiteURL: "https://err.example", MonitorEnabled: true},
		{ID: 3, Name: "disabled-ch", SiteURL: "https://disabled.example", MonitorEnabled: false},
	}
	accounts := []ohlaoAccountKeyBaseline{
		{ID: 1, Name: "acc-ok", BaseURL: "https://ok.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 10, Name: "g10"}}},
		{ID: 2, Name: "acc-err", BaseURL: "https://err.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 11, Name: "g11"}}},
		{ID: 3, Name: "acc-disabled", BaseURL: "https://disabled.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 12, Name: "g12"}}},
		{ID: 4, Name: "acc-nomatch", BaseURL: "https://unknown-host.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 13, Name: "g13"}}},
		{ID: 5, Name: "acc-unmapped", BaseURL: "https://ok.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 14, Name: "g14"}}},
		{ID: 6, Name: "acc-noratio", BaseURL: "https://ok.example", Status: "active", Schedulable: true, GroupRates: []ohlaoSchedulerGroupRate{{ID: 15, Name: "g15"}}},
	}
	okRatio := 1.0
	negMargin := -0.05
	items := []ohlaoRateMonitorItem{
		{ChannelID: 1, ChannelName: "enabled-ok", ChannelMonitorEnabled: true, AccountID: 1, AccountName: "acc-ok", LocalGroupID: 10, LocalGroup: "g10", Matched: true, UpstreamRatio: &okRatio, Margin: &negMargin},
		{ChannelID: 2, ChannelName: "enabled-err", ChannelMonitorEnabled: true, AccountID: 2, AccountName: "acc-err", LocalGroupID: 11, LocalGroup: "g11", MatchSource: "上游 key 列表读取失败"},
		{ChannelID: 1, ChannelName: "enabled-ok", ChannelMonitorEnabled: true, AccountID: 5, AccountName: "acc-unmapped", LocalGroupID: 14, LocalGroup: "g14", Matched: false, MatchSource: "本地 key 未在上游 key 列表找到"},
		{ChannelID: 1, ChannelName: "enabled-ok", ChannelMonitorEnabled: true, AccountID: 6, AccountName: "acc-noratio", LocalGroupID: 15, LocalGroup: "g15", Matched: true, MatchSource: "已匹配 key，但上游组倍率缺失"},
	}
	scanErrs := []ohlaoRateMonitorError{{ChannelID: 2, ChannelName: "enabled-err", Message: "401 unauthorized"}}
	scan := buildOHLaoRateGuardScanStatus(channels, accounts, items, scanErrs, now)

	if scan.TotalRelations != 6 || scan.CoveredRelations != 1 || scan.UnknownRelations != 5 {
		t.Fatalf("unexpected totals: %+v", scan)
	}
	if scan.InvertedAccounts != 1 {
		t.Fatalf("expected 1 inverted account, got %d", scan.InvertedAccounts)
	}
	bd := scan.UnknownBreakdown
	if bd.ChannelDisabled != 1 || bd.ChannelFetchError != 1 || bd.NoChannelMatch != 1 || bd.UnmappedKey != 1 || bd.MissingUpstreamRatio != 1 {
		t.Fatalf("unexpected breakdown: %+v", bd)
	}
	if bd.ChannelDisabled+bd.ChannelFetchError+bd.NoChannelMatch+bd.UnmappedKey+bd.MissingUpstreamRatio != scan.UnknownRelations {
		t.Fatalf("breakdown sum mismatch: %+v vs unknown=%d", bd, scan.UnknownRelations)
	}
	if len(scan.UnknownSamples) != 5 {
		t.Fatalf("expected 5 unknown samples, got %d", len(scan.UnknownSamples))
	}
}

func TestOHLaoRateGuardUnknownSamplesCappedAt30(t *testing.T) {
	now := time.Now().UTC()
	var accounts []ohlaoAccountKeyBaseline
	for i := 1; i <= 40; i++ {
		accounts = append(accounts, ohlaoAccountKeyBaseline{
			ID:         int64(i),
			BaseURL:    "https://missing.example",
			Status:     "active",
			GroupRates: []ohlaoSchedulerGroupRate{{ID: int64(100 + i), Name: "g"}},
		})
	}
	scan := buildOHLaoRateGuardScanStatus(nil, accounts, nil, nil, now)
	if scan.UnknownRelations != 40 || scan.UnknownBreakdown.NoChannelMatch != 40 {
		t.Fatalf("expected 40 unmapped no_channel_match, got %+v", scan)
	}
	if len(scan.UnknownSamples) != maxOHLaoRateGuardUnknownSamples {
		t.Fatalf("expected samples capped at %d, got %d", maxOHLaoRateGuardUnknownSamples, len(scan.UnknownSamples))
	}
}

func TestOHLaoRateGuardStatusRequiresAuthentication(t *testing.T) {
	svc, err := auth.New("fixture-admin", "fixture-password", "fixture-secret-for-local-tests-only", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := svc.Login("fixture-admin", "fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	d := &Deps{
		DB: openTestDB(t),
		Runtime: runtimeconfig.New("", "", nil, nil, nil, nil, svc, nil,
			config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	}
	router := gin.New()
	Register(router, d)
	for _, path := range []string{"/api/ohlao/rate-guard/status", "/monitor/api/ohlao/rate-guard/status"} {
		for _, value := range []string{"", "invalid", token} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if value != "" {
				req.Header.Set("Authorization", "Bearer "+value)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			want := http.StatusUnauthorized
			if value == token {
				want = http.StatusOK
				if rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("authenticated status must not be cached")
				}
			}
			if rec.Code != want {
				t.Fatalf("%s: status=%d, want %d", path, rec.Code, want)
			}
		}
	}
}
