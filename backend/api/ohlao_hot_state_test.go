package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestOHLaoRuntimeHotStateSingleflightAndLocalCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("OPS_REDIS_HOT_STATE_ENABLED", "false")
	t.Setenv("OPS_HOT_STATE_LOCAL_CACHE_SECONDS", "8")
	resetHotStateLocalCache()
	t.Cleanup(resetHotStateLocalCache)

	prevLoader := hotStateLoadSnapshot
	t.Cleanup(func() { hotStateLoadSnapshot = prevLoader })

	var calls atomic.Int32
	gate := make(chan struct{})
	hotStateLoadSnapshot = func(ctx context.Context, window ohlaoRuntimeWindow, limit int, redisCfg ohlaoRuntimeHotStateRedisConfig, redisKey string) (ohlaoRuntimeHotStateSnapshot, error) {
		n := calls.Add(1)
		if n == 1 {
			<-gate
		}
		snap := newOHLaoRuntimeHotStateSnapshot(window, redisCfg, redisKey)
		snap.Summary.Requests = int64(100 * n)
		return snap, nil
	}

	router := gin.New()
	router.GET("/api/ohlao/runtime-hot-state", ohlaoRuntimeHotState)

	// 1. 并发请求应合并为 1 次后端查询
	const concurrency = 6
	var wg sync.WaitGroup
	codes := make([]int, concurrency)
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func(idx int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime-hot-state?window=5m&limit=12", nil))
			codes[idx] = rec.Code
		}(i)
	}
	time.Sleep(40 * time.Millisecond)
	close(gate)
	wg.Wait()

	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("request %d status=%d, want 200", i, code)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent requests triggered %d loader calls, want 1", got)
	}

	// 2. TTL 内再次读取命中进程内本地缓存，不再调用 loader
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime-hot-state?window=5m&limit=12", nil))
	if rec.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatalf("expected cache hit: status=%d calls=%d", rec.Code, calls.Load())
	}

	// 3. refresh=1 绕过本地缓存并更新缓存值
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime-hot-state?window=5m&limit=12&refresh=1", nil))
	if rec.Code != http.StatusOK || calls.Load() != 2 {
		t.Fatalf("expected force refresh call: status=%d calls=%d", rec.Code, calls.Load())
	}
}

func TestOHLaoRuntimeHotStateErrorsDoNotPolluteCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("OPS_REDIS_HOT_STATE_ENABLED", "false")
	t.Setenv("OPS_HOT_STATE_LOCAL_CACHE_SECONDS", "8")
	resetHotStateLocalCache()
	t.Cleanup(resetHotStateLocalCache)

	prevLoader := hotStateLoadSnapshot
	t.Cleanup(func() { hotStateLoadSnapshot = prevLoader })

	var calls atomic.Int32
	hotStateLoadSnapshot = func(ctx context.Context, window ohlaoRuntimeWindow, limit int, redisCfg ohlaoRuntimeHotStateRedisConfig, redisKey string) (ohlaoRuntimeHotStateSnapshot, error) {
		n := calls.Add(1)
		snap := newOHLaoRuntimeHotStateSnapshot(window, redisCfg, redisKey)
		if n == 1 {
			return snap, errors.New("upstream db timeout")
		}
		snap.Summary.Requests = 42
		return snap, nil
	}

	router := gin.New()
	router.GET("/api/ohlao/runtime-hot-state", ohlaoRuntimeHotState)

	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime-hot-state?window=5m", nil))
	if rec1.Code != http.StatusInternalServerError {
		t.Fatalf("first call status=%d, want 500", rec1.Code)
	}

	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime-hot-state?window=5m", nil))
	if rec2.Code != http.StatusOK || calls.Load() != 2 {
		t.Fatalf("error polluted cache: status=%d calls=%d", rec2.Code, calls.Load())
	}
}
