package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

func TestChannelAPIKeysCacheTTLOutlivesRateGuardPeriod(t *testing.T) {
	if channelAPIKeysCacheTTL < 3*time.Minute {
		t.Fatalf("channelAPIKeysCacheTTL = %s, want >= 3m so 60s RateGuardCron hits cache", channelAPIKeysCacheTTL)
	}
}

func TestOHLaoRuntimeHotStateRedisPoolReusesAndReconnects(t *testing.T) {
	resetHotStateLocalCache()
	t.Cleanup(resetHotStateLocalCache)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	var (
		accepts        atomic.Int32
		closeAfterNext atomic.Bool
		closedCh       = make(chan struct{}, 4)
		storeMu        sync.Mutex
		kvStore        = map[string]string{}
	)

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			accepts.Add(1)
			go func(c net.Conn) {
				defer func() {
					_ = c.Close()
					select {
					case closedCh <- struct{}{}:
					default:
					}
				}()
				r := bufio.NewReader(c)
				for {
					header, rErr := r.ReadString('\n')
					if rErr != nil {
						return
					}
					header = strings.TrimSpace(header)
					if !strings.HasPrefix(header, "*") {
						return
					}
					argc, _ := strconv.Atoi(strings.TrimPrefix(header, "*"))
					args := make([]string, 0, argc)
					for i := 0; i < argc; i++ {
						szLine, lErr := r.ReadString('\n')
						if lErr != nil {
							return
						}
						sz, _ := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(szLine), "$"))
						buf := make([]byte, sz+2)
						if _, lErr = io.ReadFull(r, buf); lErr != nil {
							return
						}
						args = append(args, string(buf[:sz]))
					}
					if len(args) == 0 {
						continue
					}
					switch strings.ToUpper(args[0]) {
					case "AUTH", "SELECT":
						_, _ = io.WriteString(c, "+OK\r\n")
					case "SET":
						storeMu.Lock()
						kvStore[args[1]] = args[2]
						storeMu.Unlock()
						_, _ = io.WriteString(c, "+OK\r\n")
					case "GET":
						storeMu.Lock()
						val, ok := kvStore[args[1]]
						storeMu.Unlock()
						if !ok {
							_, _ = io.WriteString(c, "$-1\r\n")
						} else {
							_, _ = fmt.Fprintf(c, "$%d\r\n%s\r\n", len(val), val)
						}
					default:
						_, _ = io.WriteString(c, "-ERR unknown\r\n")
					}
					if strings.EqualFold(args[0], "GET") && closeAfterNext.CompareAndSwap(true, false) {
						return
					}
				}
			}(conn)
		}
	}()

	cfg := ohlaoRuntimeHotStateRedisConfig{
		Enabled:    true,
		Addr:       ln.Addr().String(),
		Password:   "secret",
		DB:         1,
		KeyPrefix:  "ops:hot",
		TTLSeconds: 90,
	}
	ctx := context.Background()

	// 1. Miss returns (nil, nil) and keeps connection pooled.
	gotMiss, err := ohlaoRuntimeHotStateRedisGet(ctx, cfg, "ops:hot:5m")
	if err != nil || gotMiss != nil {
		t.Fatalf("expected nil miss without error, got %+v, %v", gotMiss, err)
	}

	// 2. SET + GET reuse the exact same pooled TCP connection (accepts == 1).
	snap := ohlaoRuntimeHotStateSnapshot{Summary: ohlaoRuntimeHotStateSummary{Requests: 77}}
	payload, _ := json.Marshal(snap)
	if err := ohlaoRuntimeHotStateRedisSet(ctx, cfg, "ops:hot:5m", payload); err != nil {
		t.Fatalf("RedisSet: %v", err)
	}
	closeAfterNext.Store(true)
	gotHit, err := ohlaoRuntimeHotStateRedisGet(ctx, cfg, "ops:hot:5m")
	if err != nil || gotHit == nil || gotHit.Summary.Requests != 77 {
		t.Fatalf("RedisGet hit mismatch: got=%+v err=%v", gotHit, err)
	}
	if accepts.Load() != 1 {
		t.Fatalf("expected 1 pooled TCP connection across 3 commands, got %d accepts", accepts.Load())
	}

	// 3. Server closed the idle socket after previous GET; next GET transparently dials a fresh conn and succeeds.
	select {
	case <-closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for mock redis server to close socket")
	}
	gotRecovered, err := ohlaoRuntimeHotStateRedisGet(ctx, cfg, "ops:hot:5m")
	if err != nil || gotRecovered == nil || gotRecovered.Summary.Requests != 77 {
		t.Fatalf("expected transparent reconnect on closed pooled conn, got=%+v err=%v", gotRecovered, err)
	}
	if accepts.Load() != 2 {
		t.Fatalf("expected reconnect to establish 2nd TCP connection, got %d accepts", accepts.Load())
	}
}
