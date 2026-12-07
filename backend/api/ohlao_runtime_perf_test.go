package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type mockSQLResponse struct {
	columns []string
	rows    [][]driver.Value
	err     error
}

type mockSQLRecorder struct {
	mu            sync.Mutex
	queries       []string
	activeQueries atomic.Int64
	maxConcurrent atomic.Int64
	delay         time.Duration
	handler       func(query string, args []driver.NamedValue) mockSQLResponse
}

func (r *mockSQLRecorder) recordStart(query string) {
	r.mu.Lock()
	r.queries = append(r.queries, query)
	r.mu.Unlock()

	cur := r.activeQueries.Add(1)
	for {
		prev := r.maxConcurrent.Load()
		if cur <= prev || r.maxConcurrent.CompareAndSwap(prev, cur) {
			break
		}
	}
}

func (r *mockSQLRecorder) recordEnd() {
	r.activeQueries.Add(-1)
}

func (r *mockSQLRecorder) queryCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queries)
}

func (r *mockSQLRecorder) queryList() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.queries))
	copy(out, r.queries)
	return out
}

var (
	mockSQLDriversOnce sync.Once
	mockSQLRegistryMu  sync.Mutex
	mockSQLRecorders   = map[string]*mockSQLRecorder{}
	mockSQLSeq         atomic.Int64
)

type mockSQLDriver struct{}

func (d *mockSQLDriver) Open(name string) (driver.Conn, error) {
	mockSQLRegistryMu.Lock()
	rec := mockSQLRecorders[name]
	mockSQLRegistryMu.Unlock()
	if rec == nil {
		return nil, fmt.Errorf("missing mock recorder for %s", name)
	}
	return &mockSQLConn{rec: rec}, nil
}

type mockSQLConn struct {
	rec *mockSQLRecorder
}

func (c *mockSQLConn) Prepare(query string) (driver.Stmt, error) {
	return nil, errors.New("not implemented")
}
func (c *mockSQLConn) Close() error              { return nil }
func (c *mockSQLConn) Begin() (driver.Tx, error) { return nil, errors.New("read-only") }

func (c *mockSQLConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.rec.recordStart(query)
	defer c.rec.recordEnd()

	if c.rec.delay > 0 {
		select {
		case <-time.After(c.rec.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp := c.rec.handler(query, args)
	if resp.err != nil {
		return nil, resp.err
	}
	return &mockSQLRows{columns: resp.columns, rows: resp.rows}, nil
}

type mockSQLRows struct {
	columns []string
	rows    [][]driver.Value
	idx     int
}

func (r *mockSQLRows) Columns() []string { return r.columns }
func (r *mockSQLRows) Close() error      { return nil }
func (r *mockSQLRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	row := r.rows[r.idx]
	r.idx++
	for i := range dest {
		if i < len(row) {
			dest[i] = row[i]
		} else {
			dest[i] = nil
		}
	}
	return nil
}

func openMockSQLDB(t *testing.T, rec *mockSQLRecorder) *sql.DB {
	t.Helper()
	mockSQLDriversOnce.Do(func() {
		sql.Register("ohlao_mock_sql", &mockSQLDriver{})
	})
	dsn := fmt.Sprintf("mock-%d", mockSQLSeq.Add(1))
	mockSQLRegistryMu.Lock()
	mockSQLRecorders[dsn] = rec
	mockSQLRegistryMu.Unlock()

	db, err := sql.Open("ohlao_mock_sql", dsn)
	if err != nil {
		t.Fatalf("open mock sql db: %v", err)
	}
	db.SetMaxOpenConns(10)
	t.Cleanup(func() {
		_ = db.Close()
		mockSQLRegistryMu.Lock()
		delete(mockSQLRecorders, dsn)
		mockSQLRegistryMu.Unlock()
	})
	return db
}

func TestLoadOHLaoAccountPoolSingleScanAndEmptyBoundary(t *testing.T) {
	t.Run("aggregates platforms in single scan", func(t *testing.T) {
		rec := &mockSQLRecorder{
			handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
				if !strings.Contains(query, "from accounts") || !strings.Contains(query, "group by coalesce(platform, 'unknown')") {
					t.Fatalf("unexpected account pool query: %s", query)
				}
				return mockSQLResponse{
					columns: []string{"platform", "total", "active", "schedulable", "unschedulable", "abnormal", "cooling"},
					rows: [][]driver.Value{
						{"claude", int64(10), int64(8), int64(7), int64(3), int64(2), int64(1)},
						{"openai", int64(5), int64(4), int64(4), int64(1), int64(1), int64(2)},
					},
				}
			},
		}
		db := openMockSQLDB(t, rec)
		var out ohlaoAccountPool
		if err := loadOHLaoAccountPool(context.Background(), db, &out); err != nil {
			t.Fatalf("loadOHLaoAccountPool failed: %v", err)
		}
		if rec.queryCount() != 1 {
			t.Fatalf("queryCount = %d, want 1", rec.queryCount())
		}
		if out.Total != 15 || out.Active != 12 || out.Schedulable != 11 || out.Unschedulable != 4 || out.Abnormal != 3 || out.Cooling != 3 {
			t.Fatalf("unexpected pool totals: %+v", out)
		}
		if len(out.ByPlatform) != 2 || out.ByPlatform[0].Platform != "claude" || out.ByPlatform[1].Platform != "openai" {
			t.Fatalf("unexpected ByPlatform: %+v", out.ByPlatform)
		}
	})

	t.Run("empty accounts table", func(t *testing.T) {
		rec := &mockSQLRecorder{
			handler: func(_ string, _ []driver.NamedValue) mockSQLResponse {
				return mockSQLResponse{
					columns: []string{"platform", "total", "active", "schedulable", "unschedulable", "abnormal", "cooling"},
					rows:    nil,
				}
			},
		}
		db := openMockSQLDB(t, rec)
		var out ohlaoAccountPool
		if err := loadOHLaoAccountPool(context.Background(), db, &out); err != nil {
			t.Fatalf("loadOHLaoAccountPool empty failed: %v", err)
		}
		if rec.queryCount() != 1 {
			t.Fatalf("queryCount = %d, want 1", rec.queryCount())
		}
		if out.Total != 0 || out.Active != 0 || out.Abnormal != 0 || out.Cooling != 0 || out.ByPlatform == nil || len(out.ByPlatform) != 0 {
			t.Fatalf("unexpected empty pool: %+v", out)
		}
	})
}

func TestLoadOHLaoTrafficTwoQueriesAndNullBoundary(t *testing.T) {
	window := ohlaoRuntimeWindowFromQuery("24h")
	_, ignoredMap, _ := parseIgnoredErrorClasses("", false)

	t.Run("aggregates usage_logs and ops_error_logs in two queries", func(t *testing.T) {
		rec := &mockSQLRecorder{
			handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
				lower := strings.ToLower(query)
				if !strings.Contains(lower, "created_at >= $1::timestamptz and created_at < $2::timestamptz") ||
					!strings.Contains(lower, "or created_at > now() - interval '1 hour'") {
					t.Fatalf("missing bounded dual-range predicate in query: %s", query)
				}
				if strings.Contains(lower, "from usage_logs") {
					if !strings.Contains(lower, "now() - interval '5 minutes'") || !strings.Contains(lower, "now() - interval '1 hour'") {
						t.Fatalf("missing 5m/1h now() branch in usage_logs query: %s", query)
					}
					return mockSQLResponse{
						columns: []string{
							"requests", "stream", "non_stream", "image_requests", "cache_read_tokens", "cache_create_tokens",
							"requests_5m", "requests_1h", "stream_1h", "non_stream_1h", "image_requests_1h",
							"cache_read_tokens_1h", "cache_create_tokens_1h", "p50_ttft", "p90_ttft",
						},
						rows: [][]driver.Value{{
							int64(100), int64(80), int64(20), int64(5), int64(500), int64(200),
							int64(10), int64(45), int64(40), int64(5), int64(2),
							int64(300), int64(100), int64(320), int64(890),
						}},
					}
				}
				if strings.Contains(lower, "from ops_error_logs") {
					return mockSQLResponse{
						columns: []string{"errors", "raw_errors", "errors_5m", "errors_1h"},
						rows:    [][]driver.Value{{int64(5), int64(8), int64(1), int64(5)}},
					}
				}
				t.Fatalf("unexpected query: %s", query)
				return mockSQLResponse{}
			},
		}
		db := openMockSQLDB(t, rec)
		var out ohlaoTrafficStats
		if err := loadOHLaoTraffic(context.Background(), db, window, ignoredMap, &out); err != nil {
			t.Fatalf("loadOHLaoTraffic failed: %v", err)
		}
		if rec.queryCount() != 2 {
			t.Fatalf("queryCount = %d, want 2", rec.queryCount())
		}
		if out.Requests != 100 || out.Errors != 5 || out.RawErrors != 8 || out.IgnoredErrors != 3 {
			t.Fatalf("unexpected traffic counts: %+v", out)
		}
		if out.TTFTP50Ms == nil || *out.TTFTP50Ms != 320 || out.TTFTP90Ms == nil || *out.TTFTP90Ms != 890 {
			t.Fatalf("unexpected TTFT percentiles: p50=%v p90=%v", out.TTFTP50Ms, out.TTFTP90Ms)
		}
		if out.ErrorRate != rate(5, 105) || out.ErrorRate1h != rate(5, 50) {
			t.Fatalf("unexpected error rates: rate=%v rate1h=%v", out.ErrorRate, out.ErrorRate1h)
		}
	})

	t.Run("empty tables return zeros and nil percentiles", func(t *testing.T) {
		rec := &mockSQLRecorder{
			handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
				if strings.Contains(strings.ToLower(query), "from usage_logs") {
					return mockSQLResponse{
						columns: []string{
							"requests", "stream", "non_stream", "image_requests", "cache_read_tokens", "cache_create_tokens",
							"requests_5m", "requests_1h", "stream_1h", "non_stream_1h", "image_requests_1h",
							"cache_read_tokens_1h", "cache_create_tokens_1h", "p50_ttft", "p90_ttft",
						},
						rows: [][]driver.Value{{
							int64(0), int64(0), int64(0), int64(0), int64(0), int64(0),
							int64(0), int64(0), int64(0), int64(0), int64(0),
							int64(0), int64(0), nil, nil,
						}},
					}
				}
				return mockSQLResponse{
					columns: []string{"errors", "raw_errors", "errors_5m", "errors_1h"},
					rows:    [][]driver.Value{{int64(0), int64(0), int64(0), int64(0)}},
				}
			},
		}
		db := openMockSQLDB(t, rec)
		var out ohlaoTrafficStats
		if err := loadOHLaoTraffic(context.Background(), db, window, ignoredMap, &out); err != nil {
			t.Fatalf("loadOHLaoTraffic empty failed: %v", err)
		}
		if out.Requests != 0 || out.Errors != 0 || out.IgnoredErrors != 0 || out.ErrorRate != 0 || out.ErrorRate1h != 0 {
			t.Fatalf("expected all zero counts, got %+v", out)
		}
		if out.TTFTP50Ms != nil || out.TTFTP90Ms != nil {
			t.Fatalf("expected nil TTFT pointers on empty table, got p50=%v p90=%v", out.TTFTP50Ms, out.TTFTP90Ms)
		}
	})
}

func newRuntimeMockRecorder(failHeartbeats bool, failPool bool, delay time.Duration) *mockSQLRecorder {
	return &mockSQLRecorder{
		delay: delay,
		handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
			lower := strings.ToLower(query)
			switch {
			case strings.Contains(lower, "from accounts") && strings.Contains(lower, "group by coalesce(platform"):
				if failPool {
					return mockSQLResponse{err: errors.New("accounts query failed")}
				}
				return mockSQLResponse{
					columns: []string{"platform", "total", "active", "schedulable", "unschedulable", "abnormal", "cooling"},
					rows:    [][]driver.Value{{"claude", int64(3), int64(3), int64(2), int64(1), int64(0), int64(1)}},
				}
			case strings.Contains(lower, "from usage_logs") && strings.Contains(lower, "requests_5m"):
				return mockSQLResponse{
					columns: []string{
						"requests", "stream", "non_stream", "image_requests", "cache_read_tokens", "cache_create_tokens",
						"requests_5m", "requests_1h", "stream_1h", "non_stream_1h", "image_requests_1h",
						"cache_read_tokens_1h", "cache_create_tokens_1h", "p50_ttft", "p90_ttft",
					},
					rows: [][]driver.Value{{
						int64(25), int64(20), int64(5), int64(0), int64(10), int64(5),
						int64(5), int64(25), int64(20), int64(5), int64(0),
						int64(10), int64(5), int64(150), int64(420),
					}},
				}
			case strings.Contains(lower, "from ops_error_logs") && strings.Contains(lower, "errors_5m"):
				return mockSQLResponse{
					columns: []string{"errors", "raw_errors", "errors_5m", "errors_1h"},
					rows:    [][]driver.Value{{int64(1), int64(2), int64(0), int64(1)}},
				}
			case strings.Contains(lower, "from groups g"):
				return mockSQLResponse{
					columns: []string{"id", "group_name", "platform", "requests", "errors", "non_stream_requests", "image_requests", "cache_read_tokens", "cache_create_tokens", "p50_ttft", "p90_ttft"},
					rows:    nil,
				}
			case strings.Contains(lower, "from ops_error_logs e"):
				return mockSQLResponse{
					columns: []string{"id", "account_id", "account_name", "group_id", "group_name", "platform", "model", "status_code", "error_type", "error_owner", "severity", "message", "created_at"},
					rows:    nil,
				}
			case strings.Contains(lower, "with u as") && strings.Contains(lower, "aggs as"):
				return mockSQLResponse{
					columns: []string{"id", "name", "platform", "status", "schedulable", "groups", "channels", "requests", "errors", "p50_ttft", "latest_error", "latest_error_at"},
					rows:    nil,
				}
			case strings.Contains(lower, "from ops_system_metrics") && strings.Contains(lower, "avg(qps)"):
				return mockSQLResponse{
					columns: []string{
						"samples", "window_start", "window_end", "success_count", "error_count_total",
						"business_limited_count", "upstream_error_count_excl_429_529", "upstream_429_count",
						"upstream_529_count", "token_consumed", "account_switch_count",
						"avg_qps", "max_qps", "avg_tps", "max_tps",
						"duration_p50_ms", "duration_p90_ms", "ttft_p50_ms", "ttft_p90_ms",
					},
					rows: [][]driver.Value{{int64(0), nil, nil, int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), nil, nil, nil, nil, nil, nil, nil, nil}},
				}
			case strings.Contains(lower, "from ops_system_metrics") && strings.Contains(lower, "cpu_usage_percent"):
				return mockSQLResponse{
					columns: []string{"created_at", "cpu_usage_percent", "memory_used_mb", "memory_total_mb", "memory_usage_percent", "db_ok", "redis_ok", "db_conn_active", "db_conn_idle", "db_conn_waiting", "goroutine_count", "concurrency_queue_depth", "redis_conn_total", "redis_conn_idle"},
					rows:    nil,
				}
			case strings.Contains(lower, "from ops_job_heartbeats"):
				if failHeartbeats {
					return mockSQLResponse{err: errors.New("heartbeats unavailable")}
				}
				return mockSQLResponse{
					columns: []string{"job_name", "last_run_at", "last_success_at", "last_error_at", "last_error", "last_duration_ms", "updated_at", "last_result"},
					rows:    nil,
				}
			case strings.Contains(lower, "bucket_idx") && strings.Contains(lower, "from usage_logs"):
				return mockSQLResponse{columns: []string{"bucket_idx", "reqs", "p90_ttft"}, rows: nil}
			case strings.Contains(lower, "bucket_idx") && strings.Contains(lower, "from ops_error_logs"):
				return mockSQLResponse{columns: []string{"bucket_idx", "raw_errs", "eff_errs"}, rows: nil}
			case strings.Contains(lower, "group by 1, 2, 3, 4, 5"):
				return mockSQLResponse{
					columns: []string{"owner", "source", "etype", "status_code", "upstream_status_code", "cnt", "affected_accounts", "sample_msg", "latest_at"},
					rows:    nil,
				}
			default:
				return mockSQLResponse{}
			}
		},
	}
}

func TestLoadOHLaoRuntimeSnapshotBoundedConcurrencyAndDegradation(t *testing.T) {
	t.Cleanup(resetOHLaoRuntimeCachesForTest)

	t.Run("bounded concurrency <= 4 and non-critical error does not break snapshot", func(t *testing.T) {
		resetOHLaoRuntimeCachesForTest()
		rec := newRuntimeMockRecorder(true, false, 20*time.Millisecond)
		db := openMockSQLDB(t, rec)
		openOHLaoRuntimeDBFn = func(context.Context) (*sql.DB, error) { return db, nil }

		window := ohlaoRuntimeWindowFromQuery("5m")
		ignoredClasses, ignoredMap, _ := parseIgnoredErrorClasses("", false)
		snap := loadOHLaoRuntimeSnapshot(context.Background(), window, ignoredClasses, ignoredMap)

		if !snap.Source.Connected || snap.Source.Error != "" {
			t.Fatalf("expected connected snapshot even when heartbeats fail, got %+v", snap.Source)
		}
		if snap.AccountPool.Total != 3 || snap.Traffic.Requests != 25 || snap.Traffic.IgnoredErrors != 1 {
			t.Fatalf("unexpected snapshot metrics: pool=%+v traffic=%+v", snap.AccountPool, snap.Traffic)
		}
		if snap.Heartbeats == nil || len(snap.Heartbeats) != 0 {
			t.Fatalf("expected non-nil empty heartbeats on failure, got %+v", snap.Heartbeats)
		}
		if maxConc := rec.maxConcurrent.Load(); maxConc < 2 || maxConc > ohlaoRuntimeMaxConcurrency {
			t.Fatalf("maxConcurrent = %d, want in [2, %d]", maxConc, ohlaoRuntimeMaxConcurrency)
		}
	})

	t.Run("account pool error marks source disconnected", func(t *testing.T) {
		resetOHLaoRuntimeCachesForTest()
		rec := newRuntimeMockRecorder(false, true, 0)
		db := openMockSQLDB(t, rec)
		openOHLaoRuntimeDBFn = func(context.Context) (*sql.DB, error) { return db, nil }

		window := ohlaoRuntimeWindowFromQuery("5m")
		ignoredClasses, ignoredMap, _ := parseIgnoredErrorClasses("", false)
		snap := loadOHLaoRuntimeSnapshot(context.Background(), window, ignoredClasses, ignoredMap)

		if snap.Source.Connected || !strings.Contains(snap.Source.Error, "accounts query failed") {
			t.Fatalf("expected disconnected source with pool error, got %+v", snap.Source)
		}
		if snap.Traffic.Requests != 25 {
			t.Fatalf("expected other loaders to still populate traffic, got %+v", snap.Traffic)
		}
	})
}

func TestOHLaoRuntimeSingleflightTTLForceAndBoundedEviction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(resetOHLaoRuntimeCachesForTest)

	t.Run("singleflight coalesces concurrent identical requests and isolates keys", func(t *testing.T) {
		resetOHLaoRuntimeCachesForTest()
		var calls atomic.Int64
		gate := make(chan struct{})
		loadOHLaoRuntimeSnapshotFn = func(_ context.Context, window ohlaoRuntimeWindow, ignoredClasses []string, _ map[string]bool) ohlaoRuntimeSnapshot {
			n := calls.Add(1)
			if window.Key == "5m" {
				<-gate
			}
			snap := newEmptyOHLaoRuntimeSnapshot(window, ignoredClasses)
			snap.Source = ohlaoSourceState{Connected: true}
			snap.Traffic.Requests = n
			return snap
		}

		router := gin.New()
		router.GET("/api/ohlao/runtime", ohlaoRuntime)

		const workers = 16
		var wg sync.WaitGroup
		wg.Add(workers)
		reqNums := make([]int64, workers)
		for i := 0; i < workers; i++ {
			go func(idx int) {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime?window=5m", nil)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Errorf("worker %d status = %d", idx, rec.Code)
					return
				}
				var body struct {
					Data ohlaoRuntimeSnapshot `json:"data"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Errorf("worker %d decode: %v", idx, err)
					return
				}
				reqNums[idx] = body.Data.Traffic.Requests
			}(i)
		}
		time.Sleep(30 * time.Millisecond)
		close(gate)
		wg.Wait()

		if calls.Load() != 1 {
			t.Fatalf("loader calls = %d, want 1", calls.Load())
		}
		for i, v := range reqNums {
			if v != 1 {
				t.Fatalf("worker %d got Requests=%d, want 1", i, v)
			}
		}

		// Different windowKey or ignore_errors must not hit 5m cache.
		for _, url := range []string{
			"/api/ohlao/runtime?window=1h",
			"/api/ohlao/runtime?window=5m&ignore_errors=none",
			"/api/ohlao/runtime?window=custom&start=2026-11-01&end=2026-11-02",
			"/api/ohlao/runtime?window=custom&start=2026-11-01&end=2026-11-03",
		} {
			req := httptest.NewRequest(http.MethodGet, url, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d", url, rec.Code)
			}
		}
		if calls.Load() != 5 {
			t.Fatalf("expected 5 total calls across distinct keys, got %d", calls.Load())
		}
	})

	t.Run("3s TTL cache hit, expiration, force/refresh bypass, and failed snapshot skip", func(t *testing.T) {
		resetOHLaoRuntimeCachesForTest()
		nowMu := sync.Mutex{}
		now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
		ohlaoRuntimeCache.mu.Lock()
		ohlaoRuntimeCache.now = func() time.Time {
			nowMu.Lock()
			defer nowMu.Unlock()
			return now
		}
		ohlaoRuntimeCache.mu.Unlock()

		var calls atomic.Int64
		connected := atomic.Bool{}
		connected.Store(true)
		loadOHLaoRuntimeSnapshotFn = func(_ context.Context, window ohlaoRuntimeWindow, ignoredClasses []string, _ map[string]bool) ohlaoRuntimeSnapshot {
			n := calls.Add(1)
			snap := newEmptyOHLaoRuntimeSnapshot(window, ignoredClasses)
			if !connected.Load() {
				snap.Source = ohlaoSourceState{Connected: false, Error: "db down"}
				return snap
			}
			snap.Source = ohlaoSourceState{Connected: true}
			snap.Traffic.Requests = n
			return snap
		}

		router := gin.New()
		router.GET("/api/ohlao/runtime", ohlaoRuntime)

		callOnce := func(target string) ohlaoRuntimeSnapshot {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d", target, rec.Code)
			}
			var body struct {
				Data ohlaoRuntimeSnapshot `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			return body.Data
		}

		if got := callOnce("/api/ohlao/runtime?window=5m"); got.Traffic.Requests != 1 {
			t.Fatalf("first call = %d, want 1", got.Traffic.Requests)
		}
		// 2.9s elapsed -> cache hit
		nowMu.Lock()
		now = now.Add(2900 * time.Millisecond)
		nowMu.Unlock()
		if got := callOnce("/api/ohlao/runtime?window=5m"); got.Traffic.Requests != 1 {
			t.Fatalf("cached call = %d, want 1", got.Traffic.Requests)
		}
		// force=1, force=true, refresh=1 -> bypass read cache
		for idx, bypassURL := range []string{
			"/api/ohlao/runtime?window=5m&force=1",
			"/api/ohlao/runtime?window=5m&force=true",
			"/api/ohlao/runtime?window=5m&refresh=1",
		} {
			want := int64(2 + idx)
			if got := callOnce(bypassURL); got.Traffic.Requests != want {
				t.Fatalf("%s got %d, want %d", bypassURL, got.Traffic.Requests, want)
			}
		}
		// Advance past 3s TTL -> cache expires
		nowMu.Lock()
		now = now.Add(3100 * time.Millisecond)
		nowMu.Unlock()
		if got := callOnce("/api/ohlao/runtime?window=5m"); got.Traffic.Requests != 5 {
			t.Fatalf("expired call = %d, want 5", got.Traffic.Requests)
		}

		// Disconnected snapshot must not be cached.
		nowMu.Lock()
		now = now.Add(5 * time.Second)
		nowMu.Unlock()
		connected.Store(false)
		if got := callOnce("/api/ohlao/runtime?window=5m"); got.Source.Connected {
			t.Fatalf("expected disconnected snapshot")
		}
		connected.Store(true)
		if got := callOnce("/api/ohlao/runtime?window=5m"); !got.Source.Connected || got.Traffic.Requests != 7 {
			t.Fatalf("expected immediate retry after failed snapshot, got connected=%v req=%d", got.Source.Connected, got.Traffic.Requests)
		}
	})

	t.Run("bounded cache caps entries at 32", func(t *testing.T) {
		resetOHLaoRuntimeCachesForTest()
		for i := 0; i < 45; i++ {
			snap := ohlaoRuntimeSnapshot{Source: ohlaoSourceState{Connected: true}}
			ohlaoRuntimeCache.set(fmt.Sprintf("k-%02d", i), snap)
		}
		ohlaoRuntimeCache.mu.Lock()
		count := len(ohlaoRuntimeCache.entries)
		ohlaoRuntimeCache.mu.Unlock()
		if count > ohlaoRuntimeCacheMaxEntries {
			t.Fatalf("cache entries = %d, want <= %d", count, ohlaoRuntimeCacheMaxEntries)
		}
	})
}

func TestServeOHLaoGroupStatusesSingleflight(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(resetOHLaoRuntimeCachesForTest)
	resetOHLaoRuntimeCachesForTest()

	var queryCalls atomic.Int64
	gate := make(chan struct{})
	rec := &mockSQLRecorder{
		handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
			if strings.Contains(strings.ToLower(query), "from channel_monitor_v2_config") {
				queryCalls.Add(1)
				<-gate
				return mockSQLResponse{err: errors.New(`relation "channel_monitor_v2_config" does not exist`)}
			}
			if strings.Contains(strings.ToLower(query), "from groups g") {
				return mockSQLResponse{
					columns: []string{"id", "name", "platform", "rate_multiplier", "total", "avail", "m_name", "m_int", "m_status", "m_at"},
					rows:    [][]driver.Value{{int64(1), "g1", "claude", float64(1.0), int64(2), int64(2), nil, nil, nil, nil}},
				}
			}
			return mockSQLResponse{}
		},
	}
	db := openMockSQLDB(t, rec)
	openOHLaoRuntimeDBFn = func(context.Context) (*sql.DB, error) { return db, nil }

	d := &Deps{}
	router := gin.New()
	router.GET("/api/ohlao/group-status", func(c *gin.Context) { serveOHLaoGroupStatuses(c, d) })

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d body=%s", w.Code, w.Body.String())
			}
		}()
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if queryCalls.Load() != 1 {
		t.Fatalf("group status DB queryCalls = %d, want 1", queryCalls.Load())
	}

	// Second wave hits d.groupStatusCacheData
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || queryCalls.Load() != 1 {
		t.Fatalf("expected cache hit on second call: status=%d queryCalls=%d", w.Code, queryCalls.Load())
	}

	// force=1 bypasses d.groupStatusCacheData and re-queries DB
	forceReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status?force=1", nil)
	forceW := httptest.NewRecorder()
	router.ServeHTTP(forceW, forceReq)
	if forceW.Code != http.StatusOK || queryCalls.Load() != 2 {
		t.Fatalf("expected force=1 cache bypass: status=%d queryCalls=%d", forceW.Code, queryCalls.Load())
	}
}

func TestOHLaoBillingSummarySingleflightAndCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(resetOHLaoRuntimeCachesForTest)
	resetOHLaoRuntimeCachesForTest()

	var queryCalls atomic.Int64
	gate := make(chan struct{})
	rec := &mockSQLRecorder{
		handler: func(_ string, _ []driver.NamedValue) mockSQLResponse {
			n := queryCalls.Add(1)
			if n == 1 {
				<-gate
			}
			return mockSQLResponse{
				columns: []string{"customer_revenue", "internal_revenue", "customer_requests"},
				rows:    [][]driver.Value{{float64(123.45), float64(6.78), int64(42)}},
			}
		},
	}
	db := openMockSQLDB(t, rec)
	openOHLaoRuntimeDBFn = func(context.Context) (*sql.DB, error) { return db, nil }

	d := &Deps{}
	router := gin.New()
	router.GET("/api/ohlao/billing-summary", func(c *gin.Context) { ohlaoBillingSummaryView(c, d) })

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/ohlao/billing-summary?range=today", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d", w.Code)
			}
		}()
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if queryCalls.Load() != 1 {
		t.Fatalf("billing summary queryCalls = %d, want 1", queryCalls.Load())
	}

	// Cached hit
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/billing-summary?range=today", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || queryCalls.Load() != 1 {
		t.Fatalf("expected billing summary cache hit, status=%d queryCalls=%d", w.Code, queryCalls.Load())
	}

	// force=1 bypass
	reqForce := httptest.NewRequest(http.MethodGet, "/api/ohlao/billing-summary?range=today&force=1", nil)
	wForce := httptest.NewRecorder()
	router.ServeHTTP(wForce, reqForce)
	if wForce.Code != http.StatusOK || queryCalls.Load() != 2 {
		t.Fatalf("expected force bypass, status=%d queryCalls=%d", wForce.Code, queryCalls.Load())
	}
}

func TestOHLaoCashflowSingleflightAndSub2ConcurrentQueries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	d := &Deps{DB: db}
	clearOHLaoCashflowCache(d)

	origFn := buildOHLaoCashflowSummaryFn
	t.Cleanup(func() { buildOHLaoCashflowSummaryFn = origFn })

	var buildCalls atomic.Int64
	gate := make(chan struct{})
	buildOHLaoCashflowSummaryFn = func(_ context.Context, _ *Deps, r ohlaoBillingRange) (ohlaoCashflowSummarySnapshot, error) {
		n := buildCalls.Add(1)
		if n == 1 {
			<-gate
		}
		return ohlaoCashflowSummarySnapshot{
			RangeKey:    r.Key,
			RangeStart:  r.StartLabel,
			RangeEnd:    r.EndLabel,
			GeneratedAt: time.Now(),
			CashIn:      ohlaoCashflowCashIn{TotalRevenue: 88.5},
			Channels:    []ohlaoCashflowChannelItem{},
		}, nil
	}

	router := gin.New()
	router.GET("/api/ohlao/cashflow-summary", func(c *gin.Context) { ohlaoCashflowSummary(c, d) })

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/ohlao/cashflow-summary?range=today", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d body=%s", w.Code, w.Body.String())
			}
		}()
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if buildCalls.Load() != 1 {
		t.Fatalf("cashflow buildCalls = %d, want 1", buildCalls.Load())
	}

	// Verify concurrent querySub2CashIn combines all 4 queries cleanly.
	rec := &mockSQLRecorder{
		delay: 15 * time.Millisecond,
		handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
			lower := strings.ToLower(query)
			switch {
			case strings.Contains(lower, "from payment_orders"):
				return mockSQLResponse{
					columns: []string{"order_kind", "amount", "cnt", "bonus", "bonus_cnt"},
					rows: [][]driver.Value{
						{"balance", float64(100), int64(2), float64(10), int64(1)},
						{"subscription", float64(50), int64(1), float64(0), int64(0)},
					},
				}
			case strings.Contains(lower, "from redeem_codes"):
				return mockSQLResponse{
					columns: []string{"kind", "amount", "cnt"},
					rows:    [][]driver.Value{{"cdk_redeem", float64(20), int64(1)}},
				}
			case strings.Contains(lower, "from promo_code_usages"):
				return mockSQLResponse{
					columns: []string{"sum", "cnt"},
					rows:    [][]driver.Value{{float64(5), int64(1)}},
				}
			case strings.Contains(lower, "from user_affiliate_ledger"):
				return mockSQLResponse{
					columns: []string{"action", "amount", "cnt"},
					rows:    [][]driver.Value{{"transfer", float64(3), int64(1)}, {"accrue", float64(7), int64(1)}},
				}
			default:
				return mockSQLResponse{}
			}
		},
	}
	sub2 := openMockSQLDB(t, rec)
	cashIn, err := querySub2CashIn(context.Background(), sub2, time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatalf("querySub2CashIn failed: %v", err)
	}
	if rec.maxConcurrent.Load() < 2 {
		t.Fatalf("expected concurrent querySub2CashIn execution, maxConcurrent=%d", rec.maxConcurrent.Load())
	}
	if cashIn.TotalRevenue != 170 || cashIn.OnlineRevenue != 150 || cashIn.CDKRedeemRevenue != 20 || cashIn.BonusCreditTotal != 18 || cashIn.AffiliateAccruedAmount != 7 {
		t.Fatalf("unexpected cashIn: %+v", cashIn)
	}
}

func TestCloneRuntimeAndHotStateSnapshotsNeverSerializeNilSlices(t *testing.T) {
	runtimeSrc := ohlaoRuntimeSnapshot{
		AccountPool: ohlaoAccountPool{ByPlatform: []ohlaoPlatformCount{}},
		Traffic:     ohlaoTrafficStats{IgnoredClasses: []string{}},
		Groups:      []ohlaoGroupStat{},
		Errors:      []ohlaoErrorLog{},
		HotAccounts: []ohlaoHotAccount{
			{
				AccountID: 101,
				Name:      "no-group-no-channel",
				Groups:    []string{},
				Channels:  []string{},
			},
		},
		Heartbeats:          []ohlaoJobHeartbeat{},
		Timeline:            []ohlaoRuntimeTimelinePoint{},
		ErrorFingerprints:   []ohlaoErrorFingerprint{},
		IgnoredErrorClasses: []string{},
	}
	runtimeCloned := cloneOHLaoRuntimeSnapshot(runtimeSrc)
	runtimeRaw, err := json.Marshal(runtimeCloned)
	if err != nil {
		t.Fatalf("marshal runtime snapshot failed: %v", err)
	}
	var runtimeDecoded map[string]any
	if err := json.Unmarshal(runtimeRaw, &runtimeDecoded); err != nil {
		t.Fatalf("unmarshal runtime snapshot failed: %v", err)
	}
	for _, field := range []string{"groups", "errors", "hot_accounts", "heartbeats", "timeline", "error_fingerprints", "ignored_error_classes"} {
		if runtimeDecoded[field] == nil {
			t.Fatalf("expected runtime field %q to serialize as [] instead of null: %s", field, string(runtimeRaw))
		}
	}
	hotAccounts, ok := runtimeDecoded["hot_accounts"].([]any)
	if !ok || len(hotAccounts) != 1 {
		t.Fatalf("unexpected hot_accounts decoded value: %#v", runtimeDecoded["hot_accounts"])
	}
	firstHot := hotAccounts[0].(map[string]any)
	if firstHot["groups"] == nil || firstHot["channels"] == nil {
		t.Fatalf("expected hot_accounts[0] groups/channels to serialize as [] instead of null: %#v", firstHot)
	}

	hotStateSrc := ohlaoRuntimeHotStateSnapshot{
		ByAccount: []ohlaoRuntimeHotStateItem{},
		ByModel:   []ohlaoRuntimeHotStateItem{},
		ByChannel: []ohlaoRuntimeHotStateItem{},
	}
	hotStateCloned := cloneHotStateSnapshot(hotStateSrc)
	hotStateRaw, err := json.Marshal(hotStateCloned)
	if err != nil {
		t.Fatalf("marshal hot-state snapshot failed: %v", err)
	}
	var hotStateDecoded map[string]any
	if err := json.Unmarshal(hotStateRaw, &hotStateDecoded); err != nil {
		t.Fatalf("unmarshal hot-state snapshot failed: %v", err)
	}
	for _, field := range []string{"by_account", "by_model", "by_channel"} {
		if hotStateDecoded[field] == nil {
			t.Fatalf("expected hot-state field %q to serialize as [] instead of null: %s", field, string(hotStateRaw))
		}
	}
}

var _ storage.Channel
