package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type monitoredKeysFixture struct {
	apiKeyChannelServiceStub
	mu     sync.Mutex
	called []uint
}

type blockedKeysFixture struct {
	apiKeyChannelServiceStub
	started chan uint
}

func (f *blockedKeysFixture) ListAPIKeys(ctx context.Context, id uint, _ connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	f.started <- id
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestRateComparisonUsesConfiguredWorkersAndReportsCancelledChannels(t *testing.T) {
	f := &blockedKeysFixture{started: make(chan uint, 8)}
	m := &batchTestMonitor{}
	m.runner.ConfigureConcurrency(2)
	channels := []storage.Channel{}
	for id := uint(1); id <= 8; id++ {
		channels = append(channels, storage.Channel{ID: id, MonitorEnabled: id != 8})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan []ohlaoRateMonitorError, 1)
	go func() {
		_, errs := buildOHLaoRateMonitorItems(ctx, &Deps{ChannelSvc: f, Monitor: m}, channels, nil, nil)
		done <- errs
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-f.started:
		case <-time.After(time.Second):
			t.Fatal("configured workers did not start")
		}
	}
	select {
	case <-f.started:
		t.Fatal("rate comparison bypassed configured concurrency")
	default:
	}
	cancel()
	select {
	case errs := <-done:
		if len(errs) != 7 {
			t.Fatalf("cancelled channels lost their diagnostics: %+v", errs)
		}
		for _, item := range errs {
			if item.ChannelID == 8 || !strings.Contains(item.Message, "canceled") {
				t.Fatalf("invalid cancellation: %+v", item)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled batch did not return")
	}
}

func TestDailyStatsCancelledBeforeDispatchRetainsEachChannel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	channels := []storage.Channel{{ID: 1, Name: "first"}, {ID: 2, Name: "second"}}
	items := collectOHLaoDailyUpstreamStatsBatch(ctx, &Deps{}, channels, time.Now())
	if len(items) != len(channels) {
		t.Fatalf("missing channel results: %+v", items)
	}
	for i, item := range items {
		if item.ChannelID != channels[i].ID || item.Success || !strings.Contains(item.Error, "canceled") {
			t.Fatalf("cancelled item lost identity or claimed success: %+v", item)
		}
	}
}

func TestRateMonitorReadsDuringCollectionAndRecoversFromFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := &Deps{DB: openTestDB(t)}
	r := ohlaoTodayBillingRange()
	key := ohlaoRateMonitorCacheKey(r, "all")
	old := ohlaoRateMonitorSnapshot{GeneratedAt: time.Now().Add(-time.Minute), Items: []ohlaoRateMonitorItem{}, Billing: ohlaoRateMonitorBilling{TotalRequests: 42}}
	if err := saveOHLaoRateMonitorCache(context.Background(), d.DB, key, r, "all", old); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan struct{})
	var runs atomic.Int32
	collect := func(context.Context) error { runs.Add(1); <-blocked; return errors.New("provider unavailable") }
	d.startRateMonitorRefresh(key, "first", true, true, collect)
	d.startRateMonitorRefresh(key, "duplicate", true, true, collect)
	router := gin.New()
	router.GET("/rate-monitor", func(c *gin.Context) { ohlaoRateMonitor(c, d) })
	read := func() ohlaoRateMonitorSnapshot {
		t.Helper()
		w := httptest.NewRecorder()
		started := time.Now()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/rate-monitor?range=today", nil))
		if w.Code != 200 || time.Since(started) > 250*time.Millisecond {
			t.Fatalf("page waited on upstream: %d %s", w.Code, w.Body.String())
		}
		var body struct {
			Data ohlaoRateMonitorSnapshot `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	data := read()
	if !data.Refreshing || !data.HasSnapshot || data.Billing.TotalRequests != 42 {
		t.Fatalf("existing snapshot lost: %+v", data)
	}
	close(blocked)
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			d.rateMonitorMu.Lock()
			running := d.rateMonitorJobs[key].running
			d.rateMonitorMu.Unlock()
			if !running {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("collection did not finish")
	}
	wait()
	data = read()
	if data.Refreshing || data.RefreshError != "provider unavailable" || data.Billing.TotalRequests != 42 || runs.Load() != 1 {
		t.Fatalf("failed refresh lost evidence/repeated collection: %+v runs=%d", data, runs.Load())
	}
	// A failed explicit refresh must retry after its delay, even when the old
	// historical snapshot still falls within its normal freshness interval.
	d.rateMonitorMu.Lock()
	d.rateMonitorJobs[key].retryAt = time.Now().Add(-time.Second)
	d.rateMonitorMu.Unlock()
	d.startRateMonitorRefresh(key, "", false, false, func(ctx context.Context) error {
		old.Billing.TotalRequests = 43
		old.GeneratedAt = time.Now()
		return saveOHLaoRateMonitorCache(ctx, d.DB, key, r, "all", old)
	})
	wait()
	data = read()
	if data.RefreshError != "" || data.Refreshing || data.Billing.TotalRequests != 43 {
		t.Fatalf("retry did not recover: %+v", data)
	}
}

func TestRateMonitorFirstLoadReturnsPendingWithoutWaitingForUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := &Deps{DB: openTestDB(t)}
	r := ohlaoTodayBillingRange()
	key := ohlaoRateMonitorCacheKey(r, "all")
	blocked, finished := make(chan struct{}), make(chan struct{})
	d.startRateMonitorRefresh(key, "first", true, true, func(context.Context) error {
		defer close(finished)
		<-blocked
		return errors.New("provider unavailable")
	})
	router := gin.New()
	router.GET("/rate-monitor", func(c *gin.Context) { ohlaoRateMonitor(c, d) })
	w := httptest.NewRecorder()
	start := time.Now()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rate-monitor?range=today", nil))
	elapsed := time.Since(start)
	close(blocked)
	<-finished
	var response struct {
		Data ohlaoRateMonitorSnapshot `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || elapsed > 250*time.Millisecond || response.Data.HasSnapshot || !response.Data.Refreshing || response.Data.CanWrite {
		t.Fatalf("initial read should be pending and unwritable: elapsed=%s body=%s", elapsed, w.Body.String())
	}
}

func (f *monitoredKeysFixture) ListAPIKeys(_ context.Context, id uint, _ connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, id)
	return &connector.APIKeyPage{}, nil
}

func TestRateComparisonDoesNotContactDisabledChannels(t *testing.T) {
	f := &monitoredKeysFixture{}
	channels := []storage.Channel{
		{ID: 1, SiteURL: "https://disabled.example", MonitorEnabled: false},
		{ID: 2, SiteURL: "https://active.example", MonitorEnabled: true},
	}
	for _, selected := range []map[uint]bool{nil, {1: true, 2: true}} {
		f.called = nil
		_, errs := buildOHLaoRateMonitorItems(context.Background(), &Deps{ChannelSvc: f}, channels, nil, selected)
		if len(errs) != 0 || len(f.called) != 1 || f.called[0] != 2 {
			t.Fatalf("automatic comparison contacted disabled channel: calls=%v errors=%v", f.called, errs)
		}
	}
}

func TestCumulativeCostDoesNotLogIntoDisabledOrUnneededChannels(t *testing.T) {
	// Any unexpected Resolve call on this fixture fails instead of logging in.
	d := &Deps{ChannelSvc: &monitoredKeysFixture{}}
	for _, ids := range []map[uint]bool{nil, {1: true}} {
		result := loadOHLaoRechargeLedgerCosts(context.Background(), d, ohlaoTodayBillingRange(), []storage.Channel{{ID: 1, Type: storage.ChannelTypeSub2API, MonitorEnabled: false}}, ids)
		if len(result) != 0 {
			t.Fatalf("unexpected fallback: %v", result)
		}
	}
}

type accountingRetryFixture struct {
	stubMonitor
	calls int
}

func (f *accountingRetryFixture) CaptureDailyReconciliation(context.Context, time.Time) error {
	f.calls++
	return errors.New("provider page unavailable")
}

func TestDailyRetryEndpointRetainsFailureAndReportsTerminalState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_DATABASE_DSN", "")
	f := &accountingRetryFixture{}
	d := &Deps{DB: openTestDB(t), Monitor: f}
	router := gin.New()
	registerOHLao(router.Group("/api"), d)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting/retry", strings.NewReader(`{"business_date":"2026-07-19"}`))
	r.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stage":"error"`) || f.calls != 1 {
		t.Fatalf("retry response: %d %s calls=%d", w.Code, w.Body.String(), f.calls)
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := d.DB.First(&raw).Error; err != nil {
		t.Fatal(err)
	}
	if raw.CollectionStatus != "failed" || raw.NextRetryAt == nil {
		t.Fatalf("failed retry was not retained: %+v", raw)
	}
}

func TestDailyAccountingRetryClosesOnlyCompleteEvidenceAndPreservesConfirmation(t *testing.T) {
	d := &Deps{DB: openTestDB(t)}
	ctx := context.Background()
	date := "2026-07-19"
	in := ohlaoDailyAccountingRawSnapshotInput{
		ohlaoDailyAccountingClosureInput: ohlaoDailyAccountingClosureInput{BusinessDate: date, CustomerRevenue: 20, ChannelCost: 8},
		CollectionStatus:                 "partial", CollectionError: "page two unavailable",
	}
	if err := finishDailyAccountingAttempt(ctx, d, date, in, nil); err != nil {
		t.Fatal(err)
	}
	if err := finishDailyAccountingAttempt(ctx, d, date, in, errors.New("provider unavailable")); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := d.DB.Model(&storage.OHLaoDailyAccountingClosure{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("partial/failed evidence created a confirmed ledger")
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := d.DB.First(&raw).Error; err != nil {
		t.Fatal(err)
	}
	if raw.ConsecutiveFailures != 2 || raw.NextRetryAt == nil || time.Until(*raw.NextRetryAt) < 29*time.Minute || raw.LatestStatus != "failed" || raw.ChannelCost != 8 {
		t.Fatalf("retry state or original evidence lost: %+v", raw)
	}
	in.CollectionStatus, in.CollectionError, in.ChannelCost = "success", "", 10
	if err := finishDailyAccountingAttempt(ctx, d, date, in, nil); err != nil {
		t.Fatal(err)
	}
	var closure storage.OHLaoDailyAccountingClosure
	if err := d.DB.First(&closure).Error; err != nil {
		t.Fatal(err)
	}
	if closure.ChannelCost != 10 || closure.ConfirmedAt.IsZero() {
		t.Fatalf("retry failed to close: %+v", closure)
	}
	if err := d.DB.Model(&closure).Updates(map[string]any{"channel_cost": 11, "note": "manually reconciled", "version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	in.ChannelCost = 12
	if err := finishDailyAccountingAttempt(ctx, d, date, in, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.First(&closure).Error; err != nil {
		t.Fatal(err)
	}
	if closure.ChannelCost != 11 || closure.Version != 2 {
		t.Fatalf("retry overwrote confirmed ledger: %+v", closure)
	}
	if err := d.DB.First(&raw).Error; err != nil {
		t.Fatal(err)
	}
	latest := dailyAccountingLatestRawSnapshotView(raw)
	if raw.ConsecutiveFailures != 0 || latest == nil || latest.ChannelCost != 12 || latest.CollectionStatus != "success" {
		t.Fatalf("late evidence not available for review: %+v", raw)
	}
}
