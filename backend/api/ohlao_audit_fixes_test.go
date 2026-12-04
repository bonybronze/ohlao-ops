package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestFailHandlesNilError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("nil error falls back to status text", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		fail(c, http.StatusServiceUnavailable, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
		var payload map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode json: %v", err)
		}
		if payload["error"] != http.StatusText(http.StatusServiceUnavailable) {
			t.Fatalf("error = %q, want %q", payload["error"], http.StatusText(http.StatusServiceUnavailable))
		}
	})

	t.Run("non-nil error preserves message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		fail(c, http.StatusBadRequest, errors.New("bad payload"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
		var payload map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode json: %v", err)
		}
		if payload["error"] != "bad payload" {
			t.Fatalf("error = %q, want %q", payload["error"], "bad payload")
		}
	})
}

func TestSecurityAndRateGuardNilDepsReturn503WithoutPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name string
		fn   func(*gin.Context)
	}{
		{"security_overview_nil_deps", func(c *gin.Context) { ohlaoSecurityOverview(c, nil) }},
		{"security_ack_nil_deps", func(c *gin.Context) { ohlaoAckSecurityEvent(c, nil) }},
		{"security_ack_nil_db", func(c *gin.Context) { ohlaoAckSecurityEvent(c, &Deps{}) }},
		{"security_scan_nil_deps", func(c *gin.Context) { ohlaoScanSecurity(c, nil) }},
		{"security_save_policy_nil_deps", func(c *gin.Context) { ohlaoSaveSecurityPolicy(c, nil) }},
		{"security_save_policy_nil_db", func(c *gin.Context) { ohlaoSaveSecurityPolicy(c, &Deps{}) }},
		{"rate_guard_status_nil_deps", func(c *gin.Context) { getOHLaoRateGuardStatus(c, nil) }},
		{"rate_guard_status_nil_db", func(c *gin.Context) { getOHLaoRateGuardStatus(c, &Deps{}) }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			tc.fn(c)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
			}
			var payload map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode json: %v", err)
			}
			if strings.TrimSpace(payload["error"]) == "" {
				t.Fatalf("expected non-empty error message, got %s", rec.Body.String())
			}
		})
	}
}

func TestSchedulerAndFastPolicySlicesNeverSerializeNull(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, raw := range []string{"", "{}", `{"rules":null}`, "not-json"} {
		policy := parseOHLaoOpenAIFastPolicy(raw)
		encoded, err := json.Marshal(policy)
		if err != nil {
			t.Fatalf("marshal policy(%q): %v", raw, err)
		}
		if strings.Contains(string(encoded), `"rules":null`) {
			t.Fatalf("policy(%q) serialized null rules: %s", raw, encoded)
		}
		if !strings.Contains(string(encoded), `"rules":[]`) {
			t.Fatalf("policy(%q) expected [] rules, got: %s", raw, encoded)
		}
	}

	emptyStrategy := emptyOHLaoSchedulerStrategy()
	encodedStrategy, err := json.Marshal(emptyStrategy)
	if err != nil {
		t.Fatalf("marshal empty strategy: %v", err)
	}
	if strings.Contains(string(encodedStrategy), ":null") {
		t.Fatalf("empty strategy contains null slice: %s", encodedStrategy)
	}

	t.Setenv("SUB2API_DATABASE_DSN", "")
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/ohlao/scheduler/accounts", nil)
	ohlaoSchedulerAccounts(c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"groups":[]`, `"items":[]`, `"weights":[]`, `"rules":[]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("scheduler fallback missing %s in %s", want, body)
		}
	}
}

func TestDailyAccountingSlicesNeverSerializeNull(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if got := mustMarshalDailyAccountingDetails(nil); got != "[]" {
		t.Fatalf("mustMarshalDailyAccountingDetails(nil) = %q, want []", got)
	}

	row, err := dailyAccountingRowFromInput(ohlaoDailyAccountingClosureInput{
		BusinessDate:    "2026-07-16",
		CustomerRevenue: 10,
	})
	if err != nil {
		t.Fatalf("dailyAccountingRowFromInput: %v", err)
	}
	if row.ChannelDetailsJSON != "[]" {
		t.Fatalf("ChannelDetailsJSON = %q, want []", row.ChannelDetailsJSON)
	}

	closureView, err := dailyAccountingClosureView(storage.OHLaoDailyAccountingClosure{
		BusinessDate:       "2026-07-16",
		ChannelDetailsJSON: "null",
	})
	if err != nil {
		t.Fatalf("dailyAccountingClosureView: %v", err)
	}
	if closureView.ChannelDetails == nil {
		t.Fatal("closureView.ChannelDetails is nil, want non-nil empty slice")
	}

	rawView, err := dailyAccountingRawSnapshotView(storage.OHLaoDailyAccountingRawSnapshot{
		BusinessDate:       "2026-07-16",
		ChannelDetailsJSON: "null",
	})
	if err != nil {
		t.Fatalf("dailyAccountingRawSnapshotView: %v", err)
	}
	if rawView.ChannelDetails == nil {
		t.Fatal("rawView.ChannelDetails is nil, want non-nil empty slice")
	}

	latest := dailyAccountingLatestRawSnapshotView(storage.OHLaoDailyAccountingRawSnapshot{
		ID:                 1,
		BusinessDate:       "2026-07-16",
		LatestSnapshotJSON: `{"business_date":"2026-07-16","channel_details":null}`,
	})
	if latest == nil || latest.ChannelDetails == nil {
		t.Fatalf("latest.ChannelDetails is nil: %+v", latest)
	}

	db := openTestDB(t)
	if err := db.Create(&storage.OHLaoDailyAccountingClosure{
		BusinessDate:       "2026-07-16",
		CustomerRevenue:    100,
		ChannelCost:        50,
		OperatingProfit:    50,
		ChannelDetailsJSON: `[{"channel_id":1,"channel_name":"Alpha","customer_revenue":100,"channel_cost":50}]`,
	}).Error; err != nil {
		t.Fatalf("seed closure: %v", err)
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=total&include_details=false", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"channel_details":null`) {
		t.Fatalf("include_details=false serialized null channel_details: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"channel_details":[]`) {
		t.Fatalf("include_details=false missing [] channel_details: %s", rec.Body.String())
	}
}

func TestRateMonitorCacheChannelAliasAndAIAdvisorNonNullSlices(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	r := ohlaoBillingRange{Key: "today", StartLabel: "2026-07-08", EndLabel: "2026-07-08"}
	cacheKey := ohlaoRateMonitorCacheKey(r, "all") + ":rates"
	if err := db.Create(&storage.OHLaoRateMonitorCache{
		CacheKey:    cacheKey,
		RangeKey:    r.Key,
		RangeStart:  r.StartLabel,
		RangeEnd:    r.EndLabel,
		ChannelKey:  "all",
		PayloadJSON: `{"business":null,"business_channels":null,"items":null}`,
	}).Error; err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	loaded, _, found, err := loadOHLaoRateMonitorCache(ctx, db, cacheKey, time.Minute)
	if err != nil || !found {
		t.Fatalf("load cache found=%v err=%v", found, err)
	}
	encoded, err := json.Marshal(loaded)
	if err != nil {
		t.Fatalf("marshal loaded cache: %v", err)
	}
	for _, want := range []string{`"business":[]`, `"business_channels":[]`, `"items":[]`} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("rate monitor snapshot missing %s in %s", want, encoded)
		}
	}

	chOut := channelOutputWithUserID(nil, storage.Channel{ID: 1, Name: "Test", URLAliasesJSON: ""}, "")
	chEncoded, err := json.Marshal(chOut)
	if err != nil {
		t.Fatalf("marshal channel output: %v", err)
	}
	if !strings.Contains(string(chEncoded), `"url_aliases":[]`) {
		t.Fatalf("channelOutput missing [] url_aliases: %s", chEncoded)
	}

	for _, rawJSON := range []string{
		`{"summary":"ok","confidence":0.9,"recommendations":null}`,
		`{"summary":"ok","confidence":0.9}`,
	} {
		view := aiAdvisorRunToView(&storage.AIAdvisorRun{ID: 1, ResultJSON: rawJSON})
		if view.Result == nil || view.Result.Recommendations == nil {
			t.Fatalf("aiAdvisorRunToView(%s) returned nil recommendations: %+v", rawJSON, view.Result)
		}
		aiEncoded, err := json.Marshal(view)
		if err != nil {
			t.Fatalf("marshal advisor view: %v", err)
		}
		if !strings.Contains(string(aiEncoded), `"recommendations":[]`) {
			t.Fatalf("advisor view missing [] recommendations: %s", aiEncoded)
		}
	}
}

func TestSubscriptionLedgerCacheBoundedAndTTLEviction(t *testing.T) {
	subscriptionLedgerCache.Lock()
	subscriptionLedgerCache.entries = map[string]subscriptionLedgerCacheEntry{}
	subscriptionLedgerCache.Unlock()
	t.Cleanup(func() {
		subscriptionLedgerCache.Lock()
		subscriptionLedgerCache.entries = map[string]subscriptionLedgerCacheEntry{}
		subscriptionLedgerCache.Unlock()
	})

	base := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	storeSubscriptionLedgerCache("expired-key", ohlaoSubscriptionLedgerSnapshot{RangeKey: "expired"}, base.Add(-subscriptionLedgerCacheTTL-time.Second))
	if _, ok := readSubscriptionLedgerCache("expired-key", base); ok {
		t.Fatal("expected expired entry to miss")
	}
	subscriptionLedgerCache.Lock()
	if _, exists := subscriptionLedgerCache.entries["expired-key"]; exists {
		subscriptionLedgerCache.Unlock()
		t.Fatal("expected expired entry to be evicted on read")
	}
	subscriptionLedgerCache.Unlock()

	total := subscriptionLedgerCacheMaxEntries + 10
	for i := 0; i < total; i++ {
		key := fmt.Sprintf("custom:2026-08-%02d", i+1)
		storeSubscriptionLedgerCache(key, ohlaoSubscriptionLedgerSnapshot{RangeKey: key}, base.Add(time.Duration(i)*time.Millisecond))
	}
	subscriptionLedgerCache.Lock()
	count := len(subscriptionLedgerCache.entries)
	_, oldestStillPresent := subscriptionLedgerCache.entries["custom:2026-08-01"]
	_, newestPresent := subscriptionLedgerCache.entries[fmt.Sprintf("custom:2026-08-%02d", total)]
	subscriptionLedgerCache.Unlock()

	if count > subscriptionLedgerCacheMaxEntries {
		t.Fatalf("cache size = %d, exceeds max %d", count, subscriptionLedgerCacheMaxEntries)
	}
	if oldestStillPresent {
		t.Fatal("expected oldest entry to be evicted")
	}
	if !newestPresent {
		t.Fatal("expected newest entry to remain in cache")
	}
}

func TestRateMonitorJobsBoundedAndTTLEviction(t *testing.T) {
	now := time.Now()
	d := &Deps{
		rateMonitorJobs: make(map[string]*rateMonitorRefresh),
	}
	d.rateMonitorJobs["running-job"] = &rateMonitorRefresh{
		running:   true,
		touchedAt: now.Add(-2 * time.Hour),
	}
	d.rateMonitorJobs["expired-job"] = &rateMonitorRefresh{
		running:    false,
		finishedAt: now.Add(-rateMonitorJobTTL - time.Minute),
		touchedAt:  now.Add(-rateMonitorJobTTL - time.Minute),
	}
	for i := 0; i < rateMonitorJobMaxEntries+10; i++ {
		ts := now.Add(-time.Duration(rateMonitorJobMaxEntries+10-i) * time.Second)
		d.rateMonitorJobs[fmt.Sprintf("idle-%03d", i)] = &rateMonitorRefresh{
			running:    false,
			finishedAt: ts,
			touchedAt:  ts,
		}
	}

	d.rateMonitorMu.Lock()
	d.cleanupRateMonitorJobsLocked(now, "new-key")
	d.rateMonitorJobs["new-key"] = &rateMonitorRefresh{touchedAt: now}
	_, hasExpired := d.rateMonitorJobs["expired-job"]
	_, hasRunning := d.rateMonitorJobs["running-job"]
	_, hasOldestIdle := d.rateMonitorJobs["idle-000"]
	totalJobs := len(d.rateMonitorJobs)
	d.rateMonitorMu.Unlock()

	if hasExpired {
		t.Fatal("expected expired idle job to be evicted")
	}
	if !hasRunning {
		t.Fatal("running job must never be evicted")
	}
	if hasOldestIdle {
		t.Fatal("expected oldest idle job to be evicted when over capacity")
	}
	if totalJobs > rateMonitorJobMaxEntries {
		t.Fatalf("rateMonitorJobs count = %d, exceeds max %d", totalJobs, rateMonitorJobMaxEntries)
	}
}

func TestOHLaoRechargeLedgerBatchSnapshotAndBalances(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)

	bal1, bal2 := 25.0, 40.0
	ch1 := &storage.Channel{Name: "CH-1", Type: storage.ChannelTypeSub2API, SiteURL: "https://c1.example.com", Username: "u1", MonitorEnabled: true, LastBalance: &bal1}
	ch2 := &storage.Channel{Name: "CH-2", Type: storage.ChannelTypeSub2API, SiteURL: "https://c2.example.com", Username: "u2", MonitorEnabled: true, LastBalance: &bal2}
	if err := channels.Create(ch1); err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	if err := channels.Create(ch2); err != nil {
		t.Fatalf("create ch2: %v", err)
	}

	loc := ohlaoBillingLocation()
	dayStart := time.Date(2026, 7, 10, 0, 0, 0, 0, loc)
	_ = rates.UpsertChannelRechargeTotal(ch1.ID, 1, 500, dayStart.Add(12*time.Hour))
	_ = rates.UpsertChannelRechargeTotal(ch2.ID, 2, 800, dayStart.Add(12*time.Hour))

	// Multiple snapshots per channel including equal-timestamp tie-break by id desc.
	for _, snap := range []*storage.ChannelRechargeSnapshot{
		{ChannelID: ch1.ID, ChannelName: ch1.Name, TotalAmount: 400, Source: "old", Complete: false, SampledAt: dayStart.Add(-2 * time.Hour)},
		{ChannelID: ch1.ID, ChannelName: ch1.Name, Kind: "recharge", DeltaAmount: 100, TotalAmount: 500, Source: "tie-older-id", Complete: false, SampledAt: dayStart.Add(time.Hour)},
		{ChannelID: ch1.ID, ChannelName: ch1.Name, Kind: "recharge", DeltaAmount: 0, TotalAmount: 500, Source: "tie-newer-id", Complete: true, SampledAt: dayStart.Add(time.Hour)},
		{ChannelID: ch2.ID, ChannelName: ch2.Name, TotalAmount: 700, Source: "ch2-old", Complete: false, SampledAt: dayStart.Add(-3 * time.Hour)},
		{ChannelID: ch2.ID, ChannelName: ch2.Name, Kind: "recharge", DeltaAmount: 100, TotalAmount: 800, Source: "ch2-latest", Complete: true, SampledAt: dayStart.Add(2 * time.Hour)},
	} {
		if err := db.Create(snap).Error; err != nil {
			t.Fatalf("create snapshot: %v", err)
		}
	}

	// Balance snapshots before opening, inside range (ending), and after range.
	if err := db.Create([]storage.BalanceSnapshot{
		{ChannelID: ch1.ID, Balance: 90, SampledAt: dayStart.Add(-2 * time.Hour)},
		{ChannelID: ch1.ID, Balance: 110, SampledAt: dayStart.Add(-30 * time.Minute)},
		{ChannelID: ch1.ID, Balance: 88, SampledAt: dayStart.Add(23 * time.Hour)},
		{ChannelID: ch1.ID, Balance: 77, SampledAt: dayStart.Add(25 * time.Hour)},
		{ChannelID: ch2.ID, Balance: 210, SampledAt: dayStart.Add(-1 * time.Hour)},
		{ChannelID: ch2.ID, Balance: 195, SampledAt: dayStart.Add(20 * time.Hour)},
	}).Error; err != nil {
		t.Fatalf("seed balance snapshots: %v", err)
	}

	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db, Channels: channels, Rates: rates})
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/recharge-ledger?start=2026-07-10&end=2026-07-10", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Data ohlaoRechargeLedgerSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	byID := map[uint]ohlaoRechargeLedgerChannel{}
	for _, ch := range res.Data.Channels {
		byID[ch.ChannelID] = ch
	}
	c1 := byID[ch1.ID]
	c2 := byID[ch2.ID]
	if c1.Source != "tie-newer-id" || !c1.Complete || c1.OpeningBalance == nil || *c1.OpeningBalance != 110 || c1.EndingBalance == nil || *c1.EndingBalance != 88 {
		t.Fatalf("unexpected ch1 ledger: %+v", c1)
	}
	if c2.Source != "ch2-latest" || !c2.Complete || c2.OpeningBalance == nil || *c2.OpeningBalance != 210 || c2.EndingBalance == nil || *c2.EndingBalance != 195 {
		t.Fatalf("unexpected ch2 ledger: %+v", c2)
	}
}

func TestLoadOHLaoChannelCostSamplesScopedByChannelIDs(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	loc := ohlaoBillingLocation()
	start := time.Date(2026, 8, 5, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)

	t1Base := 10.0
	t1New := 15.0
	t2Base := 20.0
	if err := db.Create([]storage.CostSnapshot{
		{ChannelID: 1, TodayCost: 5, TotalCost: &t1Base, SampledAt: start.Add(-2 * time.Hour)},
		{ChannelID: 1, TodayCost: 8, TotalCost: &t1Base, SampledAt: start.Add(-30 * time.Minute)},
		{ChannelID: 1, TodayCost: 5, TotalCost: &t1New, SampledAt: start.Add(2 * time.Hour)},
		{ChannelID: 2, TodayCost: 9, TotalCost: &t2Base, SampledAt: start.Add(-time.Hour)},
		{ChannelID: 2, TodayCost: 4, TotalCost: &t2Base, SampledAt: start.Add(3 * time.Hour)},
	}).Error; err != nil {
		t.Fatalf("seed cost snapshots: %v", err)
	}

	baselines, rows, err := loadOHLaoChannelCostSamples(ctx, db, start, end, []uint{1})
	if err != nil {
		t.Fatalf("loadOHLaoChannelCostSamples: %v", err)
	}
	if len(baselines) != 1 || baselines[0].ChannelID != 1 || baselines[0].TodayCost != 8 {
		t.Fatalf("baselines = %+v, want single channel 1 latest baseline (today_cost=8)", baselines)
	}
	if len(rows) != 1 || rows[0].ChannelID != 1 || rows[0].TodayCost != 5 {
		t.Fatalf("rows = %+v, want only channel 1 in-range row", rows)
	}

	// Verify ohlaoCostSampleChannelIDs skips already-complete channels for historical ranges.
	rHist := ohlaoBillingRange{Key: "yesterday", Start: start, End: end, StartLabel: "2026-08-05", EndLabel: "2026-08-05"}
	existing := map[uint]ohlaoChannelCostResult{
		1: {Cost: 12, Source: storage.ChannelCostSourceUsageRecords, CoverageIncomplete: false},
	}
	need, scoped := ohlaoCostSampleChannelIDs(rHist, []storage.Channel{{ID: 1}, {ID: 2}}, nil, existing)
	if !scoped || len(need) != 1 || need[0] != 2 {
		t.Fatalf("ohlaoCostSampleChannelIDs = (%v, %v), want ([2], true)", need, scoped)
	}
}

func TestSaveBusinessAttributionTransactionRollbackAndExternalCostCacheInvalidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})

	// Seed a SQLite trigger that aborts when inserting the second signature so we can verify atomic rollback.
	if err := db.Exec(`
		CREATE TRIGGER abort_second_sig
		BEFORE INSERT ON ohlao_business_attributions
		WHEN NEW.signature = 'sig-fail'
		BEGIN
			SELECT RAISE(ABORT, 'simulated failure');
		END;
	`).Error; err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	failBody := []byte(`{"signatures":["sig-ok","sig-fail"],"attribution_kind":"oauth_pool","account_name":"PoolA"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/ohlao/business-attributions", bytes.NewReader(failBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("expected failure when trigger aborts second signature, got 200")
	}

	var count int64
	if err := db.Model(&storage.OHLaoBusinessAttribution{}).Where("signature = ?", "sig-ok").Count(&count).Error; err != nil {
		t.Fatalf("count attributions: %v", err)
	}
	if count != 0 {
		t.Fatalf("sig-ok persisted (%d rows) despite second signature failure; transaction did not roll back", count)
	}

	// Verify creating and deleting external cost invalidates OHLaoRateMonitorCache.
	seedCache := func(key string) {
		if err := db.Create(&storage.OHLaoRateMonitorCache{
			CacheKey: key, RangeKey: "today", RangeStart: "2026-08-05", RangeEnd: "2026-08-05",
			ChannelKey: "all", PayloadJSON: `{}`,
		}).Error; err != nil {
			t.Fatalf("seed cache: %v", err)
		}
	}
	cacheCount := func() int64 {
		var n int64
		if err := db.Model(&storage.OHLaoRateMonitorCache{}).Count(&n).Error; err != nil {
			t.Fatalf("count cache: %v", err)
		}
		return n
	}

	seedCache("cache-before-create")
	createBody := []byte(`{"amount":12.5,"cost_date":"2026-08-05","attribution_kind":"oauth_pool","account_name":"PoolA"}`)
	createReq := httptest.NewRequest(http.MethodPost, "/api/ohlao/business-external-costs", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create external cost status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	if n := cacheCount(); n != 0 {
		t.Fatalf("rate monitor cache count after create external cost = %d, want 0", n)
	}

	var created struct {
		Data storage.OHLaoBusinessExternalCost `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created external cost: %v", err)
	}

	seedCache("cache-before-delete")
	delReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/ohlao/business-external-costs/%d", created.Data.ID), nil)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete external cost status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	if n := cacheCount(); n != 0 {
		t.Fatalf("rate monitor cache count after delete external cost = %d, want 0", n)
	}
}

func TestRateMonitorAndSubscriptionCacheConcurrentRace(t *testing.T) {
	subscriptionLedgerCache.Lock()
	subscriptionLedgerCache.entries = map[string]subscriptionLedgerCacheEntry{}
	subscriptionLedgerCache.Unlock()
	t.Cleanup(func() {
		subscriptionLedgerCache.Lock()
		subscriptionLedgerCache.entries = map[string]subscriptionLedgerCacheEntry{}
		subscriptionLedgerCache.Unlock()
	})

	d := &Deps{ShutdownCtx: context.Background()}
	var wg sync.WaitGroup
	for i := 0; i < 80; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := fmt.Sprintf("range-%02d", i)
			now := time.Now()
			storeSubscriptionLedgerCache(key, ohlaoSubscriptionLedgerSnapshot{RangeKey: key}, now)
			_, _ = readSubscriptionLedgerCache(key, now)

			d.startRateMonitorRefresh(key, fmt.Sprintf("tok-%d", i), true, true, func(ctx context.Context) error {
				return nil
			})
			d.rateMonitorMu.Lock()
			if entry := d.rateMonitorJobs[key]; entry != nil {
				_ = entry.running
			}
			d.rateMonitorMu.Unlock()
		}()
	}
	wg.Wait()
	if err := d.WaitAsync(context.Background()); err != nil {
		t.Fatalf("WaitAsync: %v", err)
	}

	d.rateMonitorMu.Lock()
	jobCount := len(d.rateMonitorJobs)
	d.rateMonitorMu.Unlock()
	if jobCount > rateMonitorJobMaxEntries {
		t.Fatalf("concurrent rateMonitorJobs = %d, exceeds max %d", jobCount, rateMonitorJobMaxEntries)
	}
}

func TestCaptchaConfigsListBatchSpendStats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	captchas := storage.NewCaptchas(db)
	router := gin.New()
	registerCaptchas(router.Group("/api"), &Deps{DB: db, Captchas: captchas})

	// Empty list should succeed cleanly.
	reqEmpty := httptest.NewRequest(http.MethodGet, "/api/captcha-configs", nil)
	recEmpty := httptest.NewRecorder()
	router.ServeHTTP(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("empty GET /api/captcha-configs status = %d, body = %s", recEmpty.Code, recEmpty.Body.String())
	}

	c1 := storage.CaptchaConfig{Name: "CapOne", Type: storage.CaptchaYesCaptcha, Enabled: true}
	c2 := storage.CaptchaConfig{Name: "CapTwo", Type: storage.CaptchaTwoCaptcha, Enabled: true}
	if err := captchas.Create(&c1); err != nil {
		t.Fatalf("create c1: %v", err)
	}
	if err := captchas.Create(&c2); err != nil {
		t.Fatalf("create c2: %v", err)
	}

	now := time.Now()
	if err := db.Create([]storage.CaptchaBalanceSnapshot{
		{CaptchaConfigID: c1.ID, Balance: 10.0, Unit: "USD", SampledAt: now.Add(-2 * time.Hour)},
		{CaptchaConfigID: c1.ID, Balance: 7.5, Unit: "USD", SampledAt: now.Add(-1 * time.Hour)},
		{CaptchaConfigID: c2.ID, Balance: 50.0, Unit: "CNY", SampledAt: now.Add(-3 * time.Hour)},
		{CaptchaConfigID: c2.ID, Balance: 42.0, Unit: "CNY", SampledAt: now.Add(-30 * time.Minute)},
	}).Error; err != nil {
		t.Fatalf("seed snapshots: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/captcha-configs", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/captcha-configs status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []captchaConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("len(data) = %d, want 2", len(resp.Data))
	}
	if resp.Data[0].ID != c1.ID || resp.Data[0].Spend == nil || resp.Data[0].Spend.TotalSpend != 2.5 || resp.Data[0].Spend.Samples != 2 {
		t.Fatalf("data[0] = %+v, spend = %+v", resp.Data[0].ID, resp.Data[0].Spend)
	}
	if resp.Data[1].ID != c2.ID || resp.Data[1].Spend == nil || resp.Data[1].Spend.TotalSpend != 8.0 || resp.Data[1].Spend.Samples != 2 {
		t.Fatalf("data[1] = %+v, spend = %+v", resp.Data[1].ID, resp.Data[1].Spend)
	}
}
