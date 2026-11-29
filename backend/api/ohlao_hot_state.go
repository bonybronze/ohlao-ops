package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type ohlaoRuntimeHotStateSnapshot struct {
	GeneratedAt time.Time                   `json:"generated_at"`
	Window      ohlaoRuntimeWindow          `json:"window"`
	Source      ohlaoSourceState            `json:"source"`
	Redis       ohlaoRuntimeHotStateRedis   `json:"redis"`
	Summary     ohlaoRuntimeHotStateSummary `json:"summary"`
	ByAccount   []ohlaoRuntimeHotStateItem  `json:"by_account"`
	ByModel     []ohlaoRuntimeHotStateItem  `json:"by_model"`
	ByChannel   []ohlaoRuntimeHotStateItem  `json:"by_channel"`
}

type ohlaoRuntimeHotStateRedis struct {
	Enabled    bool   `json:"enabled"`
	Configured bool   `json:"configured"`
	Connected  bool   `json:"connected"`
	Hit        bool   `json:"hit"`
	Wrote      bool   `json:"wrote"`
	Stale      bool   `json:"stale"`
	AgeSeconds int    `json:"age_seconds,omitempty"`
	Key        string `json:"key,omitempty"`
	TTLSeconds int    `json:"ttl_seconds"`
	Error      string `json:"error,omitempty"`
}

type ohlaoRuntimeHotStateSummary struct {
	Requests          int64    `json:"requests"`
	Errors            int64    `json:"errors"`
	ErrorRate         float64  `json:"error_rate"`
	Stream            int64    `json:"stream"`
	NonStream         int64    `json:"non_stream"`
	ImageRequests     int64    `json:"image_requests"`
	CacheReadTokens   int64    `json:"cache_read_tokens"`
	CacheCreateTokens int64    `json:"cache_create_tokens"`
	OutputTokens      int64    `json:"output_tokens"`
	TTFTP50Ms         *int64   `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms         *int64   `json:"ttft_p90_ms,omitempty"`
	TTFTP95Ms         *int64   `json:"ttft_p95_ms,omitempty"`
	AvgTPS            *float64 `json:"avg_tps,omitempty"`
	TPSP50            *float64 `json:"tps_p50,omitempty"`
	TPSP90            *float64 `json:"tps_p90,omitempty"`
}

type ohlaoRuntimeHotStateItem struct {
	Key               string   `json:"key"`
	AccountID         *int64   `json:"account_id,omitempty"`
	AccountName       string   `json:"account_name,omitempty"`
	ChannelID         *int64   `json:"channel_id,omitempty"`
	Model             string   `json:"model,omitempty"`
	Requests          int64    `json:"requests"`
	Errors            int64    `json:"errors"`
	ErrorRate         float64  `json:"error_rate"`
	OutputTokens      int64    `json:"output_tokens"`
	CacheReadTokens   int64    `json:"cache_read_tokens"`
	CacheCreateTokens int64    `json:"cache_create_tokens"`
	TTFTP50Ms         *int64   `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms         *int64   `json:"ttft_p90_ms,omitempty"`
	AvgTPS            *float64 `json:"avg_tps,omitempty"`
	TPSP50            *float64 `json:"tps_p50,omitempty"`
}

type ohlaoRuntimeHotStateRedisConfig struct {
	Enabled    bool
	Addr       string
	Password   string
	DB         int
	KeyPrefix  string
	TTLSeconds int
	StaleAfter int
}

type hotStateLocalCacheEntry struct {
	snapshot  ohlaoRuntimeHotStateSnapshot
	expiresAt time.Time
}

type hotStateFlightCall struct {
	wg       sync.WaitGroup
	snapshot ohlaoRuntimeHotStateSnapshot
	err      error
}

var (
	hotStateLocalCacheMu sync.Mutex
	hotStateLocalCache   = map[string]hotStateLocalCacheEntry{}
	hotStateFlightMu     sync.Mutex
	hotStateFlights      = map[string]*hotStateFlightCall{}
	hotStateLoadSnapshot = generateOHLaoRuntimeHotStateSnapshot
)

func hotStateLocalCacheTTL() time.Duration {
	seconds := envInt("OPS_HOT_STATE_LOCAL_CACHE_SECONDS", 8)
	if seconds <= 0 {
		return 0
	}
	return time.Duration(clampInt(seconds, 1, 60)) * time.Second
}

func cloneHotStateSnapshot(src ohlaoRuntimeHotStateSnapshot) ohlaoRuntimeHotStateSnapshot {
	out := src
	out.ByAccount = append([]ohlaoRuntimeHotStateItem(nil), src.ByAccount...)
	out.ByModel = append([]ohlaoRuntimeHotStateItem(nil), src.ByModel...)
	out.ByChannel = append([]ohlaoRuntimeHotStateItem(nil), src.ByChannel...)
	return out
}

func getHotStateLocalCache(key string, now time.Time) (ohlaoRuntimeHotStateSnapshot, bool) {
	ttl := hotStateLocalCacheTTL()
	if ttl <= 0 {
		return ohlaoRuntimeHotStateSnapshot{}, false
	}
	hotStateLocalCacheMu.Lock()
	defer hotStateLocalCacheMu.Unlock()
	entry, ok := hotStateLocalCache[key]
	if !ok {
		return ohlaoRuntimeHotStateSnapshot{}, false
	}
	if !now.Before(entry.expiresAt) {
		delete(hotStateLocalCache, key)
		return ohlaoRuntimeHotStateSnapshot{}, false
	}
	return cloneHotStateSnapshot(entry.snapshot), true
}

func setHotStateLocalCache(key string, snapshot ohlaoRuntimeHotStateSnapshot, now time.Time) {
	ttl := hotStateLocalCacheTTL()
	if ttl <= 0 || snapshot.Source.Error != "" {
		return
	}
	hotStateLocalCacheMu.Lock()
	defer hotStateLocalCacheMu.Unlock()
	hotStateLocalCache[key] = hotStateLocalCacheEntry{
		snapshot:  cloneHotStateSnapshot(snapshot),
		expiresAt: now.Add(ttl),
	}
}

func resetHotStateLocalCache() {
	hotStateLocalCacheMu.Lock()
	hotStateLocalCache = map[string]hotStateLocalCacheEntry{}
	hotStateLocalCacheMu.Unlock()
}

func loadHotStateSingleflight(
	ctx context.Context,
	flightKey string,
	forceRefresh bool,
	fn func(context.Context) (ohlaoRuntimeHotStateSnapshot, error),
) (ohlaoRuntimeHotStateSnapshot, error) {
	hotStateFlightMu.Lock()
	if !forceRefresh {
		if call, ok := hotStateFlights[flightKey]; ok {
			hotStateFlightMu.Unlock()
			call.wg.Wait()
			return cloneHotStateSnapshot(call.snapshot), call.err
		}
	}
	call := &hotStateFlightCall{}
	call.wg.Add(1)
	hotStateFlights[flightKey] = call
	hotStateFlightMu.Unlock()

	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	snapshot, err := fn(runCtx)
	cancel()

	call.snapshot = cloneHotStateSnapshot(snapshot)
	call.err = err
	call.wg.Done()

	hotStateFlightMu.Lock()
	if hotStateFlights[flightKey] == call {
		delete(hotStateFlights, flightKey)
	}
	hotStateFlightMu.Unlock()

	return cloneHotStateSnapshot(snapshot), err
}

func generateOHLaoRuntimeHotStateSnapshot(
	ctx context.Context,
	window ohlaoRuntimeWindow,
	limit int,
	redisCfg ohlaoRuntimeHotStateRedisConfig,
	redisKey string,
) (ohlaoRuntimeHotStateSnapshot, error) {
	snapshot := newOHLaoRuntimeHotStateSnapshot(window, redisCfg, redisKey)
	err := generateOHLaoRuntimeHotState(ctx, window, limit, redisCfg, redisKey, &snapshot)
	return snapshot, err
}

func ohlaoRuntimeHotState(c *gin.Context) {
	window := ohlaoRuntimeWindowFromQuery(c.Query("window"))
	limit := clampInt(queryInt(c, "limit", 12), 5, 30)
	forceRefresh := strings.EqualFold(c.Query("refresh"), "true") || c.Query("refresh") == "1"
	redisCfg := ohlaoRuntimeHotStateRedisConfigFromEnv(window.Key)
	redisKey := ohlaoRuntimeHotStateRedisKey(redisCfg, window)
	localKey := fmt.Sprintf("%s:%d", window.Key, limit)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()

	if !forceRefresh {
		if cached, ok := getHotStateLocalCache(localKey, time.Now()); ok {
			c.JSON(http.StatusOK, gin.H{"data": cached})
			return
		}
		if redisCfg.Enabled {
			cached, err := ohlaoRuntimeHotStateRedisGet(ctx, redisCfg, redisKey)
			if err == nil && cached != nil {
				applyOHLaoRuntimeHotStateRedisMeta(cached, redisCfg, redisKey, true, false, "")
				setHotStateLocalCache(localKey, *cached, time.Now())
				c.JSON(http.StatusOK, gin.H{"data": cached})
				return
			}
		}
	}

	snapshot, err := loadHotStateSingleflight(ctx, localKey, forceRefresh, func(runCtx context.Context) (ohlaoRuntimeHotStateSnapshot, error) {
		snap, loadErr := hotStateLoadSnapshot(runCtx, window, limit, redisCfg, redisKey)
		if loadErr == nil {
			setHotStateLocalCache(localKey, snap, time.Now())
		}
		return snap, loadErr
	})
	if err != nil {
		if snapshot.Source.Error != "" {
			c.JSON(http.StatusOK, gin.H{"data": snapshot})
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func generateOHLaoRuntimeHotState(ctx context.Context, window ohlaoRuntimeWindow, limit int, redisCfg ohlaoRuntimeHotStateRedisConfig, redisKey string, snapshot *ohlaoRuntimeHotStateSnapshot) error {
	db, err := openSub2DB(ctx)
	if err != nil {
		snapshot.Source = ohlaoSourceState{Connected: false, Error: err.Error()}
		return nil
	}

	if err := loadOHLaoRuntimeHotState(ctx, db, window.Minutes, limit, snapshot); err != nil {
		return err
	}

	if redisCfg.Enabled {
		payload, err := json.Marshal(snapshot)
		if err != nil {
			snapshot.Redis.Error = err.Error()
		} else if err := ohlaoRuntimeHotStateRedisSet(ctx, redisCfg, snapshot.Redis.Key, payload); err != nil {
			snapshot.Redis.Error = err.Error()
		} else {
			snapshot.Redis.Connected = true
			snapshot.Redis.Wrote = true
		}
	}
	return nil
}

func loadOHLaoRuntimeHotState(ctx context.Context, db *sql.DB, windowMinutes int, limit int, out *ohlaoRuntimeHotStateSnapshot) error {
	var (
		summaryRaw   []byte
		byAccountRaw []byte
		byModelRaw   []byte
		byChannelRaw []byte
	)
	err := db.QueryRowContext(ctx, `
		WITH base AS MATERIALIZED (
			SELECT
				account_id,
				channel_id,
				COALESCE(NULLIF(requested_model, ''), NULLIF(upstream_model, ''), model, 'unknown') AS model_name,
				stream,
				image_count,
				first_token_ms,
				duration_ms,
				output_tokens,
				cache_read_tokens,
				cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens AS cache_create_tokens,
				CASE
					WHEN duration_ms > 0 AND output_tokens > 0
					THEN output_tokens::double precision / GREATEST(duration_ms::double precision / 1000.0, 0.001)
				END AS tps
			FROM usage_logs
			WHERE created_at > NOW() - ($1::int * INTERVAL '1 minute')
		),
		err_summary AS (
			SELECT COUNT(*) AS errors
			FROM ops_error_logs
			WHERE created_at > NOW() - ($1::int * INTERVAL '1 minute')
		),
		err_acc AS (
			SELECT account_id, COUNT(*) AS errors
			FROM ops_error_logs
			WHERE created_at > NOW() - ($1::int * INTERVAL '1 minute') AND account_id IS NOT NULL
			GROUP BY account_id
		),
		err_model AS (
			SELECT COALESCE(NULLIF(requested_model, ''), NULLIF(upstream_model, ''), model, 'unknown') AS model_name, COUNT(*) AS errors
			FROM ops_error_logs
			WHERE created_at > NOW() - ($1::int * INTERVAL '1 minute')
			GROUP BY 1
		),
		summary_agg AS (
			SELECT json_build_object(
				'requests', COUNT(*),
				'errors', COALESCE((SELECT errors FROM err_summary), 0),
				'stream', COUNT(*) FILTER (WHERE stream = true),
				'non_stream', COUNT(*) FILTER (WHERE COALESCE(stream, false) = false),
				'image_requests', COUNT(*) FILTER (WHERE COALESCE(image_count, 0) > 0),
				'cache_read_tokens', COALESCE(SUM(cache_read_tokens), 0),
				'cache_create_tokens', COALESCE(SUM(cache_create_tokens), 0),
				'output_tokens', COALESCE(SUM(output_tokens), 0),
				'ttft_p50_ms', (percentile_disc(0.5) WITHIN GROUP (ORDER BY first_token_ms) FILTER (WHERE first_token_ms IS NOT NULL))::bigint,
				'ttft_p90_ms', (percentile_disc(0.9) WITHIN GROUP (ORDER BY first_token_ms) FILTER (WHERE first_token_ms IS NOT NULL))::bigint,
				'ttft_p95_ms', (percentile_disc(0.95) WITHIN GROUP (ORDER BY first_token_ms) FILTER (WHERE first_token_ms IS NOT NULL))::bigint,
				'avg_tps', AVG(tps) FILTER (WHERE tps IS NOT NULL),
				'tps_p50', percentile_disc(0.5) WITHIN GROUP (ORDER BY tps) FILTER (WHERE tps IS NOT NULL),
				'tps_p90', percentile_disc(0.9) WITHIN GROUP (ORDER BY tps) FILTER (WHERE tps IS NOT NULL)
			) AS payload
			FROM base
		),
		account_agg AS (
			SELECT COALESCE(json_agg(t ORDER BY requests DESC), '[]'::json) AS payload FROM (
				SELECT
					b.account_id,
					COALESCE(a.name, '') AS account_name,
					COUNT(*) AS requests,
					COALESCE(e.errors, 0) AS errors,
					COALESCE(SUM(b.output_tokens), 0) AS output_tokens,
					COALESCE(SUM(b.cache_read_tokens), 0) AS cache_read_tokens,
					COALESCE(SUM(b.cache_create_tokens), 0) AS cache_create_tokens,
					(percentile_disc(0.5) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p50_ms,
					(percentile_disc(0.9) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p90_ms,
					AVG(b.tps) FILTER (WHERE b.tps IS NOT NULL) AS avg_tps,
					percentile_disc(0.5) WITHIN GROUP (ORDER BY b.tps) FILTER (WHERE b.tps IS NOT NULL) AS tps_p50
				FROM base b
				LEFT JOIN accounts a ON a.id = b.account_id
				LEFT JOIN err_acc e ON e.account_id = b.account_id
				GROUP BY b.account_id, a.name, e.errors
				ORDER BY COUNT(*) DESC
				LIMIT $2
			) t
		),
		model_agg AS (
			SELECT COALESCE(json_agg(t ORDER BY requests DESC), '[]'::json) AS payload FROM (
				SELECT
					b.model_name AS model,
					COUNT(*) AS requests,
					COALESCE(e.errors, 0) AS errors,
					COALESCE(SUM(b.output_tokens), 0) AS output_tokens,
					COALESCE(SUM(b.cache_read_tokens), 0) AS cache_read_tokens,
					COALESCE(SUM(b.cache_create_tokens), 0) AS cache_create_tokens,
					(percentile_disc(0.5) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p50_ms,
					(percentile_disc(0.9) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p90_ms,
					AVG(b.tps) FILTER (WHERE b.tps IS NOT NULL) AS avg_tps,
					percentile_disc(0.5) WITHIN GROUP (ORDER BY b.tps) FILTER (WHERE b.tps IS NOT NULL) AS tps_p50
				FROM base b
				LEFT JOIN err_model e ON e.model_name = b.model_name
				GROUP BY b.model_name, e.errors
				ORDER BY COUNT(*) DESC
				LIMIT $2
			) t
		),
		channel_agg AS (
			SELECT COALESCE(json_agg(t ORDER BY requests DESC), '[]'::json) AS payload FROM (
				SELECT
					b.channel_id,
					COUNT(*) AS requests,
					0::bigint AS errors,
					COALESCE(SUM(b.output_tokens), 0) AS output_tokens,
					COALESCE(SUM(b.cache_read_tokens), 0) AS cache_read_tokens,
					COALESCE(SUM(b.cache_create_tokens), 0) AS cache_create_tokens,
					(percentile_disc(0.5) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p50_ms,
					(percentile_disc(0.9) WITHIN GROUP (ORDER BY b.first_token_ms) FILTER (WHERE b.first_token_ms IS NOT NULL))::bigint AS ttft_p90_ms,
					AVG(b.tps) FILTER (WHERE b.tps IS NOT NULL) AS avg_tps,
					percentile_disc(0.5) WITHIN GROUP (ORDER BY b.tps) FILTER (WHERE b.tps IS NOT NULL) AS tps_p50
				FROM base b
				GROUP BY b.channel_id
				ORDER BY COUNT(*) DESC
				LIMIT $2
			) t
		)
		SELECT
			(SELECT payload FROM summary_agg),
			(SELECT payload FROM account_agg),
			(SELECT payload FROM model_agg),
			(SELECT payload FROM channel_agg)
	`, windowMinutes, limit).Scan(&summaryRaw, &byAccountRaw, &byModelRaw, &byChannelRaw)
	if err != nil {
		return err
	}
	if len(summaryRaw) > 0 {
		if err := json.Unmarshal(summaryRaw, &out.Summary); err != nil {
			return err
		}
		out.Summary.ErrorRate = rate(out.Summary.Errors, out.Summary.Requests)
	}
	byAccount := []ohlaoRuntimeHotStateItem{}
	if len(byAccountRaw) > 0 {
		_ = json.Unmarshal(byAccountRaw, &byAccount)
		for i := range byAccount {
			if byAccount[i].AccountID != nil {
				byAccount[i].Key = fmt.Sprintf("#%d", *byAccount[i].AccountID)
			}
			if byAccount[i].AccountName != "" {
				byAccount[i].Key = byAccount[i].AccountName
			}
			byAccount[i].ErrorRate = rate(byAccount[i].Errors, byAccount[i].Requests)
		}
	}
	byModel := []ohlaoRuntimeHotStateItem{}
	if len(byModelRaw) > 0 {
		_ = json.Unmarshal(byModelRaw, &byModel)
		for i := range byModel {
			byModel[i].Key = byModel[i].Model
			byModel[i].ErrorRate = rate(byModel[i].Errors, byModel[i].Requests)
		}
	}
	byChannel := []ohlaoRuntimeHotStateItem{}
	if len(byChannelRaw) > 0 {
		_ = json.Unmarshal(byChannelRaw, &byChannel)
		for i := range byChannel {
			if byChannel[i].ChannelID != nil {
				byChannel[i].Key = fmt.Sprintf("channel #%d", *byChannel[i].ChannelID)
			} else {
				byChannel[i].Key = "unknown channel"
			}
			byChannel[i].ErrorRate = rate(byChannel[i].Errors, byChannel[i].Requests)
		}
	}
	out.ByAccount = byAccount
	out.ByModel = byModel
	out.ByChannel = byChannel
	return nil
}

func newOHLaoRuntimeHotStateSnapshot(window ohlaoRuntimeWindow, redisCfg ohlaoRuntimeHotStateRedisConfig, redisKey string) ohlaoRuntimeHotStateSnapshot {
	return ohlaoRuntimeHotStateSnapshot{
		GeneratedAt: time.Now(),
		Window:      window,
		Source:      ohlaoSourceState{Connected: true},
		Redis: ohlaoRuntimeHotStateRedis{
			Enabled:    redisCfg.Enabled,
			Configured: redisCfg.Addr != "",
			Key:        redisKey,
			TTLSeconds: redisCfg.TTLSeconds,
		},
		ByAccount: []ohlaoRuntimeHotStateItem{},
		ByModel:   []ohlaoRuntimeHotStateItem{},
		ByChannel: []ohlaoRuntimeHotStateItem{},
	}
}

func applyOHLaoRuntimeHotStateRedisMeta(snapshot *ohlaoRuntimeHotStateSnapshot, cfg ohlaoRuntimeHotStateRedisConfig, key string, hit bool, wrote bool, errText string) {
	age := int(time.Since(snapshot.GeneratedAt).Seconds())
	if age < 0 {
		age = 0
	}
	snapshot.Redis = ohlaoRuntimeHotStateRedis{
		Enabled:    cfg.Enabled,
		Configured: cfg.Addr != "",
		Connected:  hit || wrote || errText == "",
		Hit:        hit,
		Wrote:      wrote,
		Stale:      age > cfg.StaleAfter,
		AgeSeconds: age,
		Key:        key,
		TTLSeconds: cfg.TTLSeconds,
		Error:      errText,
	}
}

// RegisterRuntimeHotStateJob registers the Redis hot-state collector with a managed job runner.
// Returns true if the collector is enabled and registered.
func RegisterRuntimeHotStateJob(runner interface {
	RegisterPeriodic(string, time.Duration, time.Duration, func(context.Context) error)
}, log *slog.Logger) bool {
	cfg := ohlaoRuntimeHotStateRedisConfigFromEnv("")
	if !cfg.Enabled || !envBoolDefault("OPS_REDIS_HOT_STATE_COLLECTOR_ENABLED", true) {
		if log != nil {
			log.Info("runtime hot state collector disabled")
		}
		return false
	}
	windows := ohlaoRuntimeHotStateCollectorWindows()
	if len(windows) == 0 {
		if log != nil {
			log.Warn("runtime hot state collector has no windows")
		}
		return false
	}
	interval := time.Duration(clampInt(envInt("OPS_REDIS_HOT_STATE_COLLECTOR_INTERVAL_SECONDS", 30), 5, 300)) * time.Second
	limit := clampInt(envInt("OPS_REDIS_HOT_STATE_LIMIT", 12), 5, 30)
	if log != nil {
		labels := make([]string, 0, len(windows))
		for _, window := range windows {
			labels = append(labels, window.Key)
		}
		log.Info("runtime hot state collector started", "interval", interval.String(), "windows", strings.Join(labels, ","))
	}
	runner.RegisterPeriodic("runtime_hot_state", 0, interval, func(ctx context.Context) error {
		runOHLaoRuntimeHotStateCollector(ctx, cfg, windows, limit, log)
		return nil
	})
	return true
}

func runOHLaoRuntimeHotStateCollector(ctx context.Context, cfg ohlaoRuntimeHotStateRedisConfig, windows []ohlaoRuntimeWindow, limit int, log *slog.Logger) {
	for _, window := range windows {
		select {
		case <-ctx.Done():
			return
		default:
		}

		runCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		key := ohlaoRuntimeHotStateRedisKey(cfg, window)
		snapshot := newOHLaoRuntimeHotStateSnapshot(window, cfg, key)
		err := generateOHLaoRuntimeHotState(runCtx, window, limit, cfg, key, &snapshot)
		cancel()
		if err != nil {
			if log != nil {
				log.Warn("runtime hot state collect failed", "window", window.Key, "err", err)
			}
			continue
		}
		if snapshot.Source.Error != "" && log != nil {
			log.Warn("runtime hot state source unavailable", "window", window.Key, "err", snapshot.Source.Error)
		}
	}
}

func ohlaoRuntimeHotStateCollectorWindows() []ohlaoRuntimeWindow {
	raw := strings.TrimSpace(os.Getenv("OPS_REDIS_HOT_STATE_WINDOWS"))
	if raw == "" {
		raw = "1m,5m,15m"
	}
	seen := map[string]bool{}
	windows := []ohlaoRuntimeWindow{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		window := ohlaoRuntimeWindowFromQuery(part)
		if seen[window.Key] {
			continue
		}
		seen[window.Key] = true
		windows = append(windows, window)
	}
	return windows
}

func loadOHLaoRuntimeHotStateSummary(ctx context.Context, db *sql.DB, windowMinutes int, out *ohlaoRuntimeHotStateSummary) error {
	var p50, p90, p95 sql.NullInt64
	var avgTPS, p50TPS, p90TPS sql.NullFloat64
	row := db.QueryRowContext(ctx, `
		with base as (
			select
				first_token_ms,
				duration_ms,
				output_tokens,
				stream,
				image_count,
				cache_read_tokens,
				cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens as cache_create_tokens,
				case
					when duration_ms > 0 and output_tokens > 0
					then output_tokens::double precision / greatest(duration_ms::double precision / 1000.0, 0.001)
				end as tps
			from usage_logs
			where created_at > now() - ($1::int * interval '1 minute')
		)
		select
			count(*) as requests,
			(select count(*) from ops_error_logs where created_at > now() - ($1::int * interval '1 minute')) as errors,
			count(*) filter (where stream = true) as stream,
			count(*) filter (where coalesce(stream, false) = false) as non_stream,
			count(*) filter (where coalesce(image_count, 0) > 0) as image_requests,
			coalesce(sum(cache_read_tokens), 0) as cache_read_tokens,
			coalesce(sum(cache_create_tokens), 0) as cache_create_tokens,
			coalesce(sum(output_tokens), 0) as output_tokens,
			percentile_disc(0.5) within group (order by first_token_ms) filter (where first_token_ms is not null) as p50_ttft,
			percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) as p90_ttft,
			percentile_disc(0.95) within group (order by first_token_ms) filter (where first_token_ms is not null) as p95_ttft,
			avg(tps) filter (where tps is not null) as avg_tps,
			percentile_disc(0.5) within group (order by tps) filter (where tps is not null) as p50_tps,
			percentile_disc(0.9) within group (order by tps) filter (where tps is not null) as p90_tps
		from base
	`, windowMinutes)
	if err := row.Scan(
		&out.Requests,
		&out.Errors,
		&out.Stream,
		&out.NonStream,
		&out.ImageRequests,
		&out.CacheReadTokens,
		&out.CacheCreateTokens,
		&out.OutputTokens,
		&p50,
		&p90,
		&p95,
		&avgTPS,
		&p50TPS,
		&p90TPS,
	); err != nil {
		return err
	}
	out.TTFTP50Ms = nullIntPtr(p50)
	out.TTFTP90Ms = nullIntPtr(p90)
	out.TTFTP95Ms = nullIntPtr(p95)
	out.AvgTPS = nullFloatPtr(avgTPS)
	out.TPSP50 = nullFloatPtr(p50TPS)
	out.TPSP90 = nullFloatPtr(p90TPS)
	out.ErrorRate = rate(out.Errors, out.Requests)
	return nil
}

func loadOHLaoRuntimeHotStateByAccount(ctx context.Context, db *sql.DB, windowMinutes int, limit int) ([]ohlaoRuntimeHotStateItem, error) {
	rows, err := db.QueryContext(ctx, `
		with base as (
			select
				account_id,
				first_token_ms,
				duration_ms,
				output_tokens,
				cache_read_tokens,
				cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens as cache_create_tokens,
				case
					when duration_ms > 0 and output_tokens > 0
					then output_tokens::double precision / greatest(duration_ms::double precision / 1000.0, 0.001)
				end as tps
			from usage_logs
			where created_at > now() - ($1::int * interval '1 minute')
		),
		e as (
			select account_id, count(*) errors
			from ops_error_logs
			where created_at > now() - ($1::int * interval '1 minute') and account_id is not null
			group by account_id
		)
		select
			b.account_id,
			coalesce(a.name, '') as account_name,
			count(*) as requests,
			coalesce(e.errors, 0) as errors,
			coalesce(sum(b.output_tokens), 0) as output_tokens,
			coalesce(sum(b.cache_read_tokens), 0) as cache_read_tokens,
			coalesce(sum(b.cache_create_tokens), 0) as cache_create_tokens,
			percentile_disc(0.5) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p50_ttft,
			percentile_disc(0.9) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p90_ttft,
			avg(b.tps) filter (where b.tps is not null) as avg_tps,
			percentile_disc(0.5) within group (order by b.tps) filter (where b.tps is not null) as p50_tps
		from base b
		left join accounts a on a.id = b.account_id
		left join e on e.account_id = b.account_id
		group by b.account_id, a.name, e.errors
		order by count(*) desc
		limit $2
	`, windowMinutes, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoRuntimeHotStateItem{}
	for rows.Next() {
		item, err := scanOHLaoRuntimeHotStateItem(rows, "account")
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoRuntimeHotStateByModel(ctx context.Context, db *sql.DB, windowMinutes int, limit int) ([]ohlaoRuntimeHotStateItem, error) {
	rows, err := db.QueryContext(ctx, `
		with base as (
			select
				coalesce(nullif(requested_model, ''), nullif(upstream_model, ''), model, 'unknown') as model_name,
				first_token_ms,
				duration_ms,
				output_tokens,
				cache_read_tokens,
				cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens as cache_create_tokens,
				case
					when duration_ms > 0 and output_tokens > 0
					then output_tokens::double precision / greatest(duration_ms::double precision / 1000.0, 0.001)
				end as tps
			from usage_logs
			where created_at > now() - ($1::int * interval '1 minute')
		),
		e as (
			select coalesce(nullif(requested_model, ''), nullif(upstream_model, ''), model, 'unknown') as model_name, count(*) errors
			from ops_error_logs
			where created_at > now() - ($1::int * interval '1 minute')
			group by coalesce(nullif(requested_model, ''), nullif(upstream_model, ''), model, 'unknown')
		)
		select
			b.model_name,
			count(*) as requests,
			coalesce(e.errors, 0) as errors,
			coalesce(sum(b.output_tokens), 0) as output_tokens,
			coalesce(sum(b.cache_read_tokens), 0) as cache_read_tokens,
			coalesce(sum(b.cache_create_tokens), 0) as cache_create_tokens,
			percentile_disc(0.5) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p50_ttft,
			percentile_disc(0.9) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p90_ttft,
			avg(b.tps) filter (where b.tps is not null) as avg_tps,
			percentile_disc(0.5) within group (order by b.tps) filter (where b.tps is not null) as p50_tps
		from base b
		left join e on e.model_name = b.model_name
		group by b.model_name, e.errors
		order by count(*) desc
		limit $2
	`, windowMinutes, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoRuntimeHotStateItem{}
	for rows.Next() {
		item, err := scanOHLaoRuntimeHotStateItem(rows, "model")
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoRuntimeHotStateByChannel(ctx context.Context, db *sql.DB, windowMinutes int, limit int) ([]ohlaoRuntimeHotStateItem, error) {
	rows, err := db.QueryContext(ctx, `
		with base as (
			select
				channel_id,
				first_token_ms,
				duration_ms,
				output_tokens,
				cache_read_tokens,
				cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens as cache_create_tokens,
				case
					when duration_ms > 0 and output_tokens > 0
					then output_tokens::double precision / greatest(duration_ms::double precision / 1000.0, 0.001)
				end as tps
			from usage_logs
			where created_at > now() - ($1::int * interval '1 minute')
		)
		select
			b.channel_id,
			count(*) as requests,
			0::bigint as errors,
			coalesce(sum(b.output_tokens), 0) as output_tokens,
			coalesce(sum(b.cache_read_tokens), 0) as cache_read_tokens,
			coalesce(sum(b.cache_create_tokens), 0) as cache_create_tokens,
			percentile_disc(0.5) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p50_ttft,
			percentile_disc(0.9) within group (order by b.first_token_ms) filter (where b.first_token_ms is not null) as p90_ttft,
			avg(b.tps) filter (where b.tps is not null) as avg_tps,
			percentile_disc(0.5) within group (order by b.tps) filter (where b.tps is not null) as p50_tps
		from base b
		group by b.channel_id
		order by count(*) desc
		limit $2
	`, windowMinutes, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoRuntimeHotStateItem{}
	for rows.Next() {
		item, err := scanOHLaoRuntimeHotStateItem(rows, "channel")
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type ohlaoRuntimeHotStateScanner interface {
	Scan(dest ...any) error
}

func scanOHLaoRuntimeHotStateItem(row ohlaoRuntimeHotStateScanner, dimension string) (ohlaoRuntimeHotStateItem, error) {
	var item ohlaoRuntimeHotStateItem
	var p50, p90 sql.NullInt64
	var avgTPS, p50TPS sql.NullFloat64
	switch dimension {
	case "account":
		var accountID sql.NullInt64
		if err := row.Scan(
			&accountID,
			&item.AccountName,
			&item.Requests,
			&item.Errors,
			&item.OutputTokens,
			&item.CacheReadTokens,
			&item.CacheCreateTokens,
			&p50,
			&p90,
			&avgTPS,
			&p50TPS,
		); err != nil {
			return item, err
		}
		item.AccountID = nullIntPtr(accountID)
		if item.AccountID != nil {
			item.Key = fmt.Sprintf("#%d", *item.AccountID)
		}
		if item.AccountName != "" {
			item.Key = item.AccountName
		}
	case "model":
		if err := row.Scan(
			&item.Model,
			&item.Requests,
			&item.Errors,
			&item.OutputTokens,
			&item.CacheReadTokens,
			&item.CacheCreateTokens,
			&p50,
			&p90,
			&avgTPS,
			&p50TPS,
		); err != nil {
			return item, err
		}
		item.Key = item.Model
	case "channel":
		var channelID sql.NullInt64
		if err := row.Scan(
			&channelID,
			&item.Requests,
			&item.Errors,
			&item.OutputTokens,
			&item.CacheReadTokens,
			&item.CacheCreateTokens,
			&p50,
			&p90,
			&avgTPS,
			&p50TPS,
		); err != nil {
			return item, err
		}
		item.ChannelID = nullIntPtr(channelID)
		if item.ChannelID != nil {
			item.Key = fmt.Sprintf("channel #%d", *item.ChannelID)
		} else {
			item.Key = "unknown channel"
		}
	default:
		return item, fmt.Errorf("unknown hot state dimension %q", dimension)
	}
	item.TTFTP50Ms = nullIntPtr(p50)
	item.TTFTP90Ms = nullIntPtr(p90)
	item.AvgTPS = nullFloatPtr(avgTPS)
	item.TPSP50 = nullFloatPtr(p50TPS)
	item.ErrorRate = rate(item.Errors, item.Requests)
	return item, nil
}

func ohlaoRuntimeHotStateRedisConfigFromEnv(windowKey string) ohlaoRuntimeHotStateRedisConfig {
	addr := strings.TrimSpace(os.Getenv("SUB2API_REDIS_ADDR"))
	if addr == "" {
		addr = "sub2api-redis:6379"
	}
	prefix := strings.TrimSpace(os.Getenv("OPS_REDIS_HOT_STATE_KEY_PREFIX"))
	if prefix == "" {
		prefix = "ops:runtime_hot_state"
	}
	ttl := clampInt(envInt("OPS_REDIS_HOT_STATE_TTL_SECONDS", 90), 30, 300)
	staleAfter := clampInt(envInt("OPS_REDIS_HOT_STATE_STALE_SECONDS", 30), 10, ttl)
	return ohlaoRuntimeHotStateRedisConfig{
		Enabled:    envBool("OPS_REDIS_HOT_STATE_ENABLED"),
		Addr:       addr,
		Password:   os.Getenv("SUB2API_REDIS_PASSWORD"),
		DB:         clampInt(envInt("SUB2API_REDIS_DB", 0), 0, 15),
		KeyPrefix:  strings.TrimSuffix(prefix, ":"),
		TTLSeconds: ttl,
		StaleAfter: staleAfter,
	}
}

func ohlaoRuntimeHotStateRedisKey(cfg ohlaoRuntimeHotStateRedisConfig, window ohlaoRuntimeWindow) string {
	return cfg.KeyPrefix + ":" + window.Key
}

func ohlaoRuntimeHotStateRedisGet(ctx context.Context, cfg ohlaoRuntimeHotStateRedisConfig, key string) (*ohlaoRuntimeHotStateSnapshot, error) {
	conn, reader, err := ohlaoRuntimeHotStateRedisConn(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	raw, err := redisCommandString(conn, reader, "GET", key)
	if errors.Is(err, errRedisNil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snapshot ohlaoRuntimeHotStateSnapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func ohlaoRuntimeHotStateRedisSet(ctx context.Context, cfg ohlaoRuntimeHotStateRedisConfig, key string, payload []byte) error {
	conn, reader, err := ohlaoRuntimeHotStateRedisConn(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close()
	return redisCommand(conn, reader, "SET", key, string(payload), "EX", strconv.Itoa(cfg.TTLSeconds))
}

func ohlaoRuntimeHotStateRedisConn(ctx context.Context, cfg ohlaoRuntimeHotStateRedisConfig) (net.Conn, *bufio.Reader, error) {
	if cfg.Addr == "" {
		return nil, nil, errors.New("SUB2API_REDIS_ADDR is not configured")
	}
	dialer := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", cfg.Addr)
	if err != nil {
		return nil, nil, fmt.Errorf("connect redis: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	reader := bufio.NewReader(conn)
	if cfg.Password != "" {
		if err := redisCommand(conn, reader, "AUTH", cfg.Password); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
	}
	if cfg.DB > 0 {
		if err := redisCommand(conn, reader, "SELECT", strconv.Itoa(cfg.DB)); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
	}
	return conn, reader, nil
}

func redisCommand(conn net.Conn, reader *bufio.Reader, args ...string) error {
	_, err := redisCommandString(conn, reader, args...)
	return err
}

var errRedisNil = errors.New("redis nil")

func redisCommandString(conn net.Conn, reader *bufio.Reader, args ...string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if _, err := fmt.Fprintf(conn, "*%d\r\n", len(args)); err != nil {
		return "", err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return "", err
		}
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if strings.HasPrefix(line, "-") {
		return "", errors.New(strings.TrimPrefix(line, "-"))
	}
	if strings.HasPrefix(line, "+") || strings.HasPrefix(line, ":") {
		return strings.TrimPrefix(line, line[:1]), nil
	}
	if strings.HasPrefix(line, "$") {
		size, err := strconv.Atoi(strings.TrimPrefix(line, "$"))
		if err != nil {
			return "", err
		}
		if size < 0 {
			return "", errRedisNil
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return "", err
		}
		return string(buf[:size]), nil
	}
	return "", fmt.Errorf("unexpected redis response %q", line)
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func envBoolDefault(name string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
