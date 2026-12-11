package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

func ohlaoRuntimeWindowFromQuery(raw string) ohlaoRuntimeWindow {
	now := time.Now().UTC()
	var w ohlaoRuntimeWindow
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "1m", "minute":
		w = ohlaoRuntimeWindow{Key: "1m", Label: "1分钟", Minutes: 1}
	case "15", "15m":
		w = ohlaoRuntimeWindow{Key: "15m", Label: "15分钟", Minutes: 15}
	case "30", "30m":
		w = ohlaoRuntimeWindow{Key: "30m", Label: "30分钟", Minutes: 30}
	case "1h", "60", "60m":
		w = ohlaoRuntimeWindow{Key: "1h", Label: "1小时", Minutes: 60}
	case "6h", "360", "360m":
		w = ohlaoRuntimeWindow{Key: "6h", Label: "6小时", Minutes: 360}
	case "24h", "1d", "1440", "1440m":
		w = ohlaoRuntimeWindow{Key: "24h", Label: "24小时", Minutes: 1440}
	case "7d", "10080", "10080m":
		w = ohlaoRuntimeWindow{Key: "7d", Label: "7天", Minutes: 10080}
	default:
		w = ohlaoRuntimeWindow{Key: "5m", Label: "5分钟", Minutes: 5}
	}
	w.End = now
	w.Start = now.Add(-time.Duration(w.Minutes) * time.Minute)
	return w
}

func ohlaoRuntimeWindowFromContext(c *gin.Context) ohlaoRuntimeWindow {
	if c == nil {
		return ohlaoRuntimeWindowFromQuery("")
	}
	raw := strings.ToLower(strings.TrimSpace(c.Query("window")))
	if raw == "custom" {
		return parseCustomRuntimeWindow(c.Query("start"), c.Query("end"), time.Now())
	}
	return ohlaoRuntimeWindowFromQuery(raw)
}

func parseCustomRuntimeWindow(startRaw, endRaw string, now time.Time) ohlaoRuntimeWindow {
	loc := ohlaoBillingLocation()
	startDate, startOK := parseOHLaoBillingDate(startRaw, loc)
	endDate, endOK := parseOHLaoBillingDate(endRaw, loc)
	if !startOK || !endOK || endDate.Before(startDate) {
		return ohlaoRuntimeWindowFromQuery("7d")
	}
	if endDate.Sub(startDate) > 29*24*time.Hour {
		startDate = endDate.AddDate(0, 0, -29)
	}
	endBound := endDate.AddDate(0, 0, 1)
	if endBound.After(now) {
		endBound = now
	}
	if !endBound.After(startDate) {
		return ohlaoRuntimeWindowFromQuery("24h")
	}
	mins := int(math.Round(endBound.Sub(startDate).Minutes()))
	if mins < 1 {
		mins = 1
	}
	return ohlaoRuntimeWindow{
		Key:      "custom",
		Label:    fmt.Sprintf("%s ~ %s", startDate.Format("01-02"), endDate.Format("01-02")),
		Minutes:  mins,
		Start:    startDate.UTC(),
		End:      endBound.UTC(),
		IsCustom: true,
	}
}


const (
	groupStatusCacheTTL          = 5 * time.Second
	groupStatusWindowCacheTTL    = 15 * time.Second
	ohlaoRuntimeCacheTTL         = 3 * time.Second
	ohlaoRuntimeCacheMaxEntries  = 32
	ohlaoRuntimeMaxConcurrency   = 4
	ohlaoBillingSummaryCacheTTL  = 5 * time.Second
)

type flightCall[T any] struct {
	done     chan struct{}
	val      T
	err      error
	panicked any
}

type singleflightGroup[T any] struct {
	mu    sync.Mutex
	calls map[string]*flightCall[T]
}

// Do deduplicates concurrent work by key. When tryCache is provided, it is
// checked under the flight lock before starting a new call (lock order: g.mu -> cache.mu).
func (g *singleflightGroup[T]) Do(
	reqCtx context.Context,
	key string,
	bypass bool,
	tryCache func() (T, bool),
	clone func(T) T,
	fn func() (T, error),
) (T, error) {
	if bypass {
		val, err := fn()
		if clone != nil {
			val = clone(val)
		}
		return val, err
	}

	g.mu.Lock()
	if tryCache != nil {
		if cached, ok := tryCache(); ok {
			g.mu.Unlock()
			if clone != nil {
				cached = clone(cached)
			}
			return cached, nil
		}
	}
	if g.calls == nil {
		g.calls = make(map[string]*flightCall[T])
	}
	if existing, ok := g.calls[key]; ok {
		g.mu.Unlock()
		select {
		case <-existing.done:
			if existing.panicked != nil {
				var zero T
				return zero, fmt.Errorf("singleflight panic: %v", existing.panicked)
			}
			val := existing.val
			if clone != nil {
				val = clone(val)
			}
			return val, existing.err
		case <-reqCtx.Done():
			var zero T
			return zero, reqCtx.Err()
		}
	}

	call := &flightCall[T]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	func() {
		defer func() {
			if r := recover(); r != nil {
				call.panicked = r
			}
			g.mu.Lock()
			if g.calls[key] == call {
				delete(g.calls, key)
			}
			g.mu.Unlock()
			close(call.done)
			if call.panicked != nil {
				panic(call.panicked)
			}
		}()
		call.val, call.err = fn()
	}()

	val := call.val
	if clone != nil {
		val = clone(val)
	}
	return val, call.err
}

type boundedCacheEntry[T any] struct {
	val       T
	cachedAt  time.Time
	expiresAt time.Time
}

type boundedTTLCache[T any] struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	clone      func(T) T
	now        func() time.Time
	entries    map[string]boundedCacheEntry[T]
}

func newBoundedTTLCache[T any](ttl time.Duration, maxEntries int, clone func(T) T) *boundedTTLCache[T] {
	return &boundedTTLCache[T]{
		ttl:        ttl,
		maxEntries: maxEntries,
		clone:      clone,
		now:        time.Now,
		entries:    make(map[string]boundedCacheEntry[T]),
	}
}

func (c *boundedTTLCache[T]) get(key string) (T, bool) {
	if c == nil || c.ttl <= 0 {
		var zero T
		return zero, false
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		var zero T
		return zero, false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.entries, key)
		var zero T
		return zero, false
	}
	val := entry.val
	if c.clone != nil {
		val = c.clone(val)
	}
	return val, true
}

func (c *boundedTTLCache[T]) set(key string, val T) {
	if c == nil || c.ttl <= 0 || c.maxEntries <= 0 {
		return
	}
	stored := val
	if c.clone != nil {
		stored = c.clone(val)
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]boundedCacheEntry[T])
	}
	for k, existing := range c.entries {
		if !now.Before(existing.expiresAt) {
			delete(c.entries, k)
		}
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		oldestKey := ""
		var oldestAt time.Time
		for k, existing := range c.entries {
			if oldestKey == "" || existing.cachedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = existing.cachedAt
			}
		}
		if oldestKey != "" {
			delete(c.entries, oldestKey)
		}
	}
	c.entries[key] = boundedCacheEntry[T]{
		val:       stored,
		cachedAt:  now,
		expiresAt: now.Add(c.ttl),
	}
}

func (c *boundedTTLCache[T]) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]boundedCacheEntry[T])
	c.mu.Unlock()
}

type groupStatusFlightResult struct {
	items  []ohlaoGroupStatus
	at     time.Time
	status int
	err    error
}

func cloneGroupStatusFlightResult(res groupStatusFlightResult) groupStatusFlightResult {
	out := res
	if res.items != nil {
		out.items = append([]ohlaoGroupStatus(nil), res.items...)
	}
	return out
}

func cloneSliceNonNil[T any](src []T) []T {
	if len(src) == 0 {
		return []T{}
	}
	out := make([]T, len(src))
	copy(out, src)
	return out
}

func cloneOHLaoRuntimeSnapshot(src ohlaoRuntimeSnapshot) ohlaoRuntimeSnapshot {
	out := src
	out.AccountPool.ByPlatform = cloneSliceNonNil(src.AccountPool.ByPlatform)
	out.Traffic.IgnoredClasses = cloneSliceNonNil(src.Traffic.IgnoredClasses)
	out.Groups = cloneSliceNonNil(src.Groups)
	out.Errors = cloneSliceNonNil(src.Errors)
	if len(src.HotAccounts) == 0 {
		out.HotAccounts = []ohlaoHotAccount{}
	} else {
		out.HotAccounts = make([]ohlaoHotAccount, len(src.HotAccounts))
		for i, item := range src.HotAccounts {
			out.HotAccounts[i] = item
			out.HotAccounts[i].Groups = cloneSliceNonNil(item.Groups)
			out.HotAccounts[i].Channels = cloneSliceNonNil(item.Channels)
		}
	}
	out.Heartbeats = cloneSliceNonNil(src.Heartbeats)
	out.Timeline = cloneSliceNonNil(src.Timeline)
	out.ErrorFingerprints = cloneSliceNonNil(src.ErrorFingerprints)
	out.IgnoredErrorClasses = cloneSliceNonNil(src.IgnoredErrorClasses)
	return out
}

var (
	ohlaoRuntimeCache          = newBoundedTTLCache[ohlaoRuntimeSnapshot](ohlaoRuntimeCacheTTL, ohlaoRuntimeCacheMaxEntries, cloneOHLaoRuntimeSnapshot)
	ohlaoRuntimeFlights        = &singleflightGroup[ohlaoRuntimeSnapshot]{}
	loadOHLaoRuntimeSnapshotFn = loadOHLaoRuntimeSnapshot
	openOHLaoRuntimeDBFn       = openSub2DB

	ohlaoGroupStatusFlights = &singleflightGroup[groupStatusFlightResult]{}

	ohlaoBillingSummaryCache   = newBoundedTTLCache[ohlaoBillingSummary](ohlaoBillingSummaryCacheTTL, ohlaoRuntimeCacheMaxEntries, nil)
	ohlaoBillingSummaryFlights = &singleflightGroup[ohlaoBillingSummary]{}
)

func resetOHLaoRuntimeCachesForTest() {
	ohlaoRuntimeCache.clear()
	ohlaoRuntimeCache.mu.Lock()
	ohlaoRuntimeCache.now = time.Now
	ohlaoRuntimeCache.mu.Unlock()
	loadOHLaoRuntimeSnapshotFn = loadOHLaoRuntimeSnapshot
	openOHLaoRuntimeDBFn = openSub2DB

	ohlaoBillingSummaryCache.clear()
	ohlaoBillingSummaryCache.mu.Lock()
	ohlaoBillingSummaryCache.now = time.Now
	ohlaoBillingSummaryCache.mu.Unlock()
}

func isRuntimeForceRefresh(c *gin.Context) bool {
	if c == nil {
		return false
	}
	force := strings.TrimSpace(c.Query("force"))
	refresh := strings.TrimSpace(c.Query("refresh"))
	return force == "1" || strings.EqualFold(force, "true") ||
		refresh == "1" || strings.EqualFold(refresh, "true")
}

func ohlaoRuntimeCacheKey(window ohlaoRuntimeWindow, ignoredKey string) string {
	if !window.IsCustom {
		return window.Key + "|||" + ignoredKey
	}
	loc := ohlaoBillingLocation()
	startStr := window.Start.In(loc).Format("2006-01-02")
	endDisplay := window.End.In(loc)
	if endDisplay.Hour() == 0 && endDisplay.Minute() == 0 && endDisplay.Second() == 0 && endDisplay.Nanosecond() == 0 {
		endDisplay = endDisplay.AddDate(0, 0, -1)
	}
	return window.Key + "|" + startStr + "|" + endDisplay.Format("2006-01-02") + "|" + ignoredKey
}

type ohlaoGroupStatusWindowSpec struct {
	Key            string
	Duration       time.Duration
	BucketDuration time.Duration
	BucketCount    int
}

func parseOHLaoGroupStatusWindow(raw string) (ohlaoGroupStatusWindowSpec, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ohlaoGroupStatusWindowSpec{}, false
	}
	switch trimmed {
	case "6h", "360", "360m":
		return ohlaoGroupStatusWindowSpec{
			Key:            "6h",
			Duration:       6 * time.Hour,
			BucketDuration: 15 * time.Minute,
			BucketCount:    24,
		}, true
	case "24h", "1d", "1440", "1440m":
		return ohlaoGroupStatusWindowSpec{
			Key:            "24h",
			Duration:       24 * time.Hour,
			BucketDuration: 1 * time.Hour,
			BucketCount:    24,
		}, true
	default:
		return ohlaoGroupStatusWindowSpec{
			Key:            "1h",
			Duration:       1 * time.Hour,
			BucketDuration: 3 * time.Minute,
			BucketCount:    20,
		}, true
	}
}

func ohlaoGroupStatuses(c *gin.Context, d *Deps) {
	if !authorizeOHLaoGroupStatus(c, d) {
		fail(c, http.StatusForbidden, errors.New("forbidden"))
		return
	}
	serveOHLaoGroupStatuses(c, d)
}

func ohlaoAdminGroupStatuses(c *gin.Context, d *Deps) {
	serveOHLaoGroupStatuses(c, d)
}

func readGroupStatusCache(d *Deps, hasWindow bool, cacheKey string) ([]ohlaoGroupStatus, time.Time, bool) {
	if d == nil {
		return nil, time.Time{}, false
	}
	d.groupStatusMu.Lock()
	defer d.groupStatusMu.Unlock()
	if hasWindow {
		if entry, ok := d.groupStatusWindowCache[cacheKey]; ok && len(entry.data) > 0 && time.Since(entry.at) < groupStatusWindowCacheTTL {
			return append([]ohlaoGroupStatus(nil), entry.data...), entry.at, true
		}
		return nil, time.Time{}, false
	}
	if len(d.groupStatusCacheData) > 0 && time.Since(d.groupStatusCacheAt) < groupStatusCacheTTL {
		return append([]ohlaoGroupStatus(nil), d.groupStatusCacheData...), d.groupStatusCacheAt, true
	}
	return nil, time.Time{}, false
}

func serveOHLaoGroupStatuses(c *gin.Context, d *Deps) {
	force := isRuntimeForceRefresh(c)
	windowSpec, hasWindow := parseOHLaoGroupStatusWindow(c.Query("window"))
	rawIgnore, hasIgnore := c.GetQuery("ignore_errors")
	_, ignoredMap, ignoredKey := parseIgnoredErrorClasses(rawIgnore, hasIgnore)
	cacheKey := windowSpec.Key + "|" + ignoredKey

	if !force {
		if items, at, ok := readGroupStatusCache(d, hasWindow, cacheKey); ok {
			if items == nil {
				items = []ohlaoGroupStatus{}
			}
			c.Header("Cache-Control", "no-store")
			c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": items, "generated_at": at}})
			return
		}
	}

	flightKey := fmt.Sprintf("%p|%t|%s", d, hasWindow, cacheKey)
	tryCache := func() (groupStatusFlightResult, bool) {
		if force {
			return groupStatusFlightResult{}, false
		}
		items, at, ok := readGroupStatusCache(d, hasWindow, cacheKey)
		if !ok {
			return groupStatusFlightResult{}, false
		}
		return groupStatusFlightResult{items: items, at: at, status: http.StatusOK}, true
	}

	res, waitErr := ohlaoGroupStatusFlights.Do(
		c.Request.Context(),
		flightKey,
		force,
		tryCache,
		cloneGroupStatusFlightResult,
		func() (groupStatusFlightResult, error) {
			timeout := 5 * time.Second
			if hasWindow {
				timeout = 8 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), timeout)
			defer cancel()

			db, err := openOHLaoRuntimeDBFn(ctx)
			if err != nil {
				return groupStatusFlightResult{status: http.StatusServiceUnavailable, err: err}, nil
			}

			observedAt := time.Now().UTC()
			var items []ohlaoGroupStatus
			if hasWindow {
				items, err = loadOHLaoGroupStatusesWithWindow(ctx, db, observedAt, windowSpec, ignoredMap)
			} else {
				items, err = loadOHLaoGroupStatuses(ctx, db, observedAt)
			}
			if err != nil {
				return groupStatusFlightResult{status: http.StatusInternalServerError, err: err}, nil
			}
			if d != nil && d.DB != nil {
				enrichGroupStatusesWithQuota(ctx, db, d.DB, items, observedAt)
			}
			if d != nil {
				d.groupStatusMu.Lock()
				if hasWindow {
					if d.groupStatusWindowCache == nil {
						d.groupStatusWindowCache = make(map[string]groupStatusWindowCacheEntry)
					}
					for k, entry := range d.groupStatusWindowCache {
						if time.Since(entry.at) >= groupStatusWindowCacheTTL {
							delete(d.groupStatusWindowCache, k)
						}
					}
					d.groupStatusWindowCache[cacheKey] = groupStatusWindowCacheEntry{at: observedAt, data: items}
				} else {
					d.groupStatusCacheData = items
					d.groupStatusCacheAt = observedAt
				}
				d.groupStatusMu.Unlock()
			}
			return groupStatusFlightResult{items: items, at: observedAt, status: http.StatusOK}, nil
		},
	)
	if waitErr != nil {
		c.AbortWithStatus(499)
		return
	}
	if res.err != nil {
		fail(c, res.status, res.err)
		return
	}
	items := res.items
	if items == nil {
		items = []ohlaoGroupStatus{}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": items, "generated_at": res.at}})
}

func authorizeOHLaoGroupStatus(c *gin.Context, d *Deps) bool {
	if c == nil || c.Request == nil {
		return false
	}
	if d != nil && d.Runtime != nil {
		authSvc := d.Runtime.CurrentAuth()
		if authSvc == nil {
			return true
		}
		if tok := auth.ExtractToken(c.Request); tok != "" {
			if _, err := authSvc.Verify(tok); err == nil {
				return true
			}
		}
	}

	var expectedTokens []string
	for _, envKey := range []string{"OPS_STATUS_TOKEN", "OPS_AFFILIATE_TOKEN"} {
		if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
			expectedTokens = append(expectedTokens, val)
		}
	}
	if len(expectedTokens) > 0 {
		candidates := []string{
			strings.TrimSpace(c.GetHeader("X-Ops-Status-Token")),
			strings.TrimSpace(c.Query("token")),
		}
		for _, expected := range expectedTokens {
			for _, provided := range candidates {
				if len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1 {
					return true
				}
			}
		}
		return false
	}

	return !hasProxyForwardHeaders(c.Request) && isInternalStatusRequestIP(c.Request.RemoteAddr)
}

var proxyForwardHeaderNames = []string{
	"X-Forwarded-For",
	"X-Real-IP",
	"Forwarded",
	"CF-Connecting-IP",
	"True-Client-IP",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Forwarded-Prefix",
	"Via",
}

func hasProxyForwardHeaders(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, name := range proxyForwardHeaderNames {
		if strings.TrimSpace(r.Header.Get(name)) != "" {
			return true
		}
	}
	return false
}

var tailscaleCGNATNet = &net.IPNet{
	IP:   net.IPv4(100, 64, 0, 0),
	Mask: net.CIDRMask(10, 32),
}

func isInternalStatusRequestIP(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || (tailscaleCGNATNet != nil && tailscaleCGNATNet.Contains(ip))
}

func ohlaoBillingSummaryView(c *gin.Context, d *Deps) {
	r := ohlaoBillingRangeFromQuery(c)
	force := isRuntimeForceRefresh(c)
	cacheKey := fmt.Sprintf("%p|%s|%s|%s", d, r.Key, r.StartLabel, r.EndLabel)
	if !force {
		if cached, ok := ohlaoBillingSummaryCache.get(cacheKey); ok {
			c.JSON(http.StatusOK, gin.H{"data": cached})
			return
		}
	}

	tryCache := func() (ohlaoBillingSummary, bool) {
		return ohlaoBillingSummaryCache.get(cacheKey)
	}
	snapshot, waitErr := ohlaoBillingSummaryFlights.Do(
		c.Request.Context(),
		cacheKey,
		force,
		tryCache,
		nil,
		func() (ohlaoBillingSummary, error) {
			baseCtx := c.Request.Context()
			if !force {
				baseCtx = context.WithoutCancel(baseCtx)
			}
			ctx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
			defer cancel()
			snap := loadOHLaoBillingSummary(ctx, d, r)
			if snap.Source.Connected {
				ohlaoBillingSummaryCache.set(cacheKey, snap)
			}
			return snap, nil
		},
	)
	if waitErr != nil {
		c.AbortWithStatus(499)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func loadOHLaoBillingSummary(ctx context.Context, d *Deps, r ohlaoBillingRange) ohlaoBillingSummary {
	snapshot := ohlaoBillingSummary{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: false},
	}
	db, err := openOHLaoRuntimeDBFn(ctx)
	if err != nil {
		snapshot.Source.Error = err.Error()
		return snapshot
	}

	ignoredAccountIDs, err := ignoredOHLaoBusinessAccountIDs(ctx, d)
	if err != nil {
		snapshot.Source.Error = err.Error()
		return snapshot
	}
	internalEmails := ohlaoInternalUserEmails()
	row := db.QueryRowContext(ctx, `
		select
			coalesce(sum(l.actual_cost) filter (
				where not (lower(coalesce(u.email, '')) = any($3))
				  and not (coalesce(l.account_id, 0) = any($4))
				  and l.subscription_id is null
			), 0) as customer_revenue,
			coalesce(sum(l.actual_cost) filter (
				where lower(coalesce(u.email, '')) = any($3)
				  and l.subscription_id is null
			), 0) as internal_revenue,
			count(*) filter (
				where not (lower(coalesce(u.email, '')) = any($3))
				  and not (coalesce(l.account_id, 0) = any($4))
				  and l.subscription_id is null
			) as customer_requests
		from usage_logs l
		left join users u on u.id = l.user_id
		where l.created_at >= $1 and l.created_at < $2
	`, r.Start, r.End, pq.Array(internalEmails), pq.Array(ignoredAccountIDs))
	if err := row.Scan(&snapshot.TodayCustomerRevenue, &snapshot.TodayInternalRevenue, &snapshot.TodayRequests); err != nil {
		snapshot.Source.Error = err.Error()
		return snapshot
	}
	snapshot.Source.Connected = true
	return snapshot
}

func ignoredOHLaoBusinessAccountIDs(ctx context.Context, d *Deps) ([]int64, error) {
	if d == nil || d.DB == nil {
		return []int64{}, nil
	}
	var rows []storage.OHLaoBusinessAttribution
	if err := d.DB.WithContext(ctx).
		Where("attribution_kind = ? and account_id > 0", "ignore").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load ignored business accounts: %w", err)
	}
	ids := make([]int64, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if row.AccountID <= 0 || seen[row.AccountID] {
			continue
		}
		seen[row.AccountID] = true
		ids = append(ids, row.AccountID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func newEmptyOHLaoRuntimeSnapshot(window ohlaoRuntimeWindow, ignoredClasses []string) ohlaoRuntimeSnapshot {
	copiedIgnored := append([]string(nil), ignoredClasses...)
	if copiedIgnored == nil {
		copiedIgnored = []string{}
	}
	return ohlaoRuntimeSnapshot{
		GeneratedAt: time.Now(),
		Window:      window,
		Source:      ohlaoSourceState{Connected: false},
		AccountPool: ohlaoAccountPool{
			ByPlatform: []ohlaoPlatformCount{},
		},
		Traffic: ohlaoTrafficStats{
			IgnoredClasses: append([]string(nil), copiedIgnored...),
		},
		Groups:              []ohlaoGroupStat{},
		Errors:              []ohlaoErrorLog{},
		HotAccounts:         []ohlaoHotAccount{},
		Heartbeats:          []ohlaoJobHeartbeat{},
		Timeline:            []ohlaoRuntimeTimelinePoint{},
		ErrorFingerprints:   []ohlaoErrorFingerprint{},
		IgnoredErrorClasses: copiedIgnored,
	}
}

func ohlaoRuntime(c *gin.Context) {
	window := ohlaoRuntimeWindowFromContext(c)
	rawIgnore, hasIgnore := c.GetQuery("ignore_errors")
	ignoredClasses, ignoredMap, ignoredKey := parseIgnoredErrorClasses(rawIgnore, hasIgnore)
	force := isRuntimeForceRefresh(c)
	cacheKey := ohlaoRuntimeCacheKey(window, ignoredKey)

	if !force {
		if cached, ok := ohlaoRuntimeCache.get(cacheKey); ok {
			c.JSON(http.StatusOK, gin.H{"data": cached})
			return
		}
	}

	timeout := 8 * time.Second
	if window.Minutes > 360 || window.IsCustom {
		timeout = 15 * time.Second
	}

	tryCache := func() (ohlaoRuntimeSnapshot, bool) {
		return ohlaoRuntimeCache.get(cacheKey)
	}
	snapshot, waitErr := ohlaoRuntimeFlights.Do(
		c.Request.Context(),
		cacheKey,
		force,
		tryCache,
		cloneOHLaoRuntimeSnapshot,
		func() (ohlaoRuntimeSnapshot, error) {
			baseCtx := c.Request.Context()
			if !force {
				baseCtx = context.WithoutCancel(baseCtx)
			}
			ctx, cancel := context.WithTimeout(baseCtx, timeout)
			defer cancel()

			snap := loadOHLaoRuntimeSnapshotFn(ctx, window, ignoredClasses, ignoredMap)
			if snap.Source.Connected {
				ohlaoRuntimeCache.set(cacheKey, snap)
			}
			return snap, nil
		},
	)
	if waitErr != nil {
		c.AbortWithStatus(499)
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func loadOHLaoRuntimeSnapshot(
	ctx context.Context,
	window ohlaoRuntimeWindow,
	ignoredClasses []string,
	ignoredMap map[string]bool,
) ohlaoRuntimeSnapshot {
	snapshot := newEmptyOHLaoRuntimeSnapshot(window, ignoredClasses)
	db, err := openOHLaoRuntimeDBFn(ctx)
	if err != nil {
		snapshot.Source = ohlaoSourceState{Connected: false, Error: err.Error()}
		return snapshot
	}

	snapshot.Source = ohlaoSourceState{Connected: true}
	var (
		poolRes    ohlaoAccountPool
		poolErr    error
		trafficRes ohlaoTrafficStats
		trafficErr error

		groupsRes       []ohlaoGroupStat
		groupsErr       error
		errorsRes       []ohlaoErrorLog
		errorsErr       error
		hotAccountsRes  []ohlaoHotAccount
		hotAccountsErr  error
		opsRes          ohlaoOpsStats
		opsErr          error
		serverRes       ohlaoServerStatus
		serverErr       error
		heartbeatsRes   []ohlaoJobHeartbeat
		heartbeatsErr   error
		timelineRes     []ohlaoRuntimeTimelinePoint
		timelineErr     error
		fingerprintsRes []ohlaoErrorFingerprint
		fingerprintsErr error
	)

	sem := make(chan struct{}, ohlaoRuntimeMaxConcurrency)
	var wg sync.WaitGroup
	run := func(errSlot *error, fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				*errSlot = ctx.Err()
				return
			}
			*errSlot = fn()
		}()
	}

	run(&poolErr, func() error {
		return loadOHLaoAccountPool(ctx, db, &poolRes)
	})
	run(&trafficErr, func() error {
		return loadOHLaoTraffic(ctx, db, window, ignoredMap, &trafficRes)
	})
	run(&groupsErr, func() error {
		var e error
		groupsRes, e = loadOHLaoGroupStats(ctx, db, window, ignoredMap)
		return e
	})
	run(&errorsErr, func() error {
		var e error
		errorsRes, e = loadOHLaoLatestErrors(ctx, db, window, 30)
		return e
	})
	run(&hotAccountsErr, func() error {
		var e error
		hotAccountsRes, e = loadOHLaoHotAccounts(ctx, db, window, ignoredMap)
		return e
	})
	run(&opsErr, func() error {
		var e error
		opsRes, e = loadOHLaoOpsStats(ctx, db, window)
		return e
	})
	run(&serverErr, func() error {
		var e error
		serverRes, e = loadOHLaoServerStatus(ctx, db)
		return e
	})
	run(&heartbeatsErr, func() error {
		var e error
		heartbeatsRes, e = loadOHLaoHeartbeats(ctx, db)
		return e
	})
	run(&timelineErr, func() error {
		var e error
		timelineRes, e = loadOHLaoRuntimeTimeline(ctx, db, window, ignoredMap)
		return e
	})
	run(&fingerprintsErr, func() error {
		var e error
		fingerprintsRes, e = loadOHLaoErrorFingerprints(ctx, db, window, ignoredMap, 8)
		return e
	})

	wg.Wait()

	if poolErr != nil {
		snapshot.Source = ohlaoSourceState{Connected: false, Error: poolErr.Error()}
	} else {
		snapshot.AccountPool = poolRes
		if snapshot.AccountPool.ByPlatform == nil {
			snapshot.AccountPool.ByPlatform = []ohlaoPlatformCount{}
		}
	}
	if trafficErr != nil {
		if snapshot.Source.Error == "" {
			snapshot.Source = ohlaoSourceState{Connected: false, Error: trafficErr.Error()}
		}
	} else {
		snapshot.Traffic = trafficRes
	}
	snapshot.Traffic.IgnoredClasses = append([]string(nil), ignoredClasses...)

	if groupsErr == nil && groupsRes != nil {
		snapshot.Groups = groupsRes
	}
	if errorsErr == nil && errorsRes != nil {
		snapshot.Errors = errorsRes
	}
	if hotAccountsErr == nil && hotAccountsRes != nil {
		snapshot.HotAccounts = hotAccountsRes
	}
	if opsErr == nil {
		snapshot.Ops = opsRes
	}
	if serverErr == nil {
		snapshot.Server = serverRes
	}
	if heartbeatsErr == nil && heartbeatsRes != nil {
		snapshot.Heartbeats = heartbeatsRes
	}
	if timelineErr == nil && timelineRes != nil {
		snapshot.Timeline = timelineRes
	}
	if fingerprintsErr == nil && fingerprintsRes != nil {
		snapshot.ErrorFingerprints = fingerprintsRes
	}
	snapshot.GeneratedAt = time.Now()
	return snapshot
}


func loadOHLaoAccountPool(ctx context.Context, db *sql.DB, out *ohlaoAccountPool) error {
	rows, err := db.QueryContext(ctx, `
		select
			coalesce(platform, 'unknown') as platform,
			count(*) as total,
			count(*) filter (where status = 'active') as active,
			count(*) filter (where coalesce(schedulable, false)) as schedulable,
			count(*) filter (where not coalesce(schedulable, false)) as unschedulable,
			count(*) filter (where status <> 'active' or error_message is not null) as abnormal,
			count(*) filter (
				where rate_limit_reset_at > now()
				   or overload_until > now()
				   or temp_unschedulable_until > now()
			) as cooling
		from accounts
		where deleted_at is null
		group by coalesce(platform, 'unknown')
		order by total desc, platform asc
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	var total, active, schedulable, unschedulable, abnormal, cooling int64
	byPlatform := []ohlaoPlatformCount{}
	for rows.Next() {
		var item ohlaoPlatformCount
		var platAbnormal, platCooling int64
		if err := rows.Scan(
			&item.Platform,
			&item.Total,
			&item.Active,
			&item.Schedulable,
			&item.Unschedulable,
			&platAbnormal,
			&platCooling,
		); err != nil {
			return err
		}
		total += item.Total
		active += item.Active
		schedulable += item.Schedulable
		unschedulable += item.Unschedulable
		abnormal += platAbnormal
		cooling += platCooling
		byPlatform = append(byPlatform, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	out.Total = total
	out.Active = active
	out.Schedulable = schedulable
	out.Unschedulable = unschedulable
	out.Abnormal = abnormal
	out.Cooling = cooling
	out.ByPlatform = byPlatform
	return nil
}

func loadOHLaoTraffic(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, ignored map[string]bool, out *ohlaoTrafficStats) error {
	var p50, p90 sql.NullInt64
	usageRow := db.QueryRowContext(ctx, `
		select
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz) as requests,
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and stream = true) as stream,
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and coalesce(stream, false) = false) as non_stream,
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and coalesce(image_count, 0) > 0) as image_requests,
			coalesce(sum(cache_read_tokens) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz), 0) as cache_read_tokens,
			coalesce(sum(cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz), 0) as cache_create_tokens,
			count(*) filter (where created_at > now() - interval '5 minutes') as requests_5m,
			count(*) filter (where created_at > now() - interval '1 hour') as requests_1h,
			count(*) filter (where created_at > now() - interval '1 hour' and stream = true) as stream_1h,
			count(*) filter (where created_at > now() - interval '1 hour' and coalesce(stream, false) = false) as non_stream_1h,
			count(*) filter (where created_at > now() - interval '1 hour' and coalesce(image_count, 0) > 0) as image_requests_1h,
			coalesce(sum(cache_read_tokens) filter (where created_at > now() - interval '1 hour'), 0) as cache_read_tokens_1h,
			coalesce(sum(cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens) filter (where created_at > now() - interval '1 hour'), 0) as cache_create_tokens_1h,
			percentile_disc(0.5) within group (order by first_token_ms) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and first_token_ms is not null) as p50_ttft,
			percentile_disc(0.9) within group (order by first_token_ms) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and first_token_ms is not null) as p90_ttft
		from usage_logs
		where (created_at >= $1::timestamptz and created_at < $2::timestamptz)
		   or created_at > now() - interval '1 hour'
	`, window.Start, window.End)
	if err := usageRow.Scan(
		&out.Requests,
		&out.Stream,
		&out.NonStream,
		&out.ImageRequests,
		&out.CacheReadTokens,
		&out.CacheCreateTokens,
		&out.Requests5m,
		&out.Requests1h,
		&out.Stream1h,
		&out.NonStream1h,
		&out.ImageRequests1h,
		&out.CacheReadTokens1h,
		&out.CacheCreateTokens1h,
		&p50,
		&p90,
	); err != nil {
		return err
	}

	effectiveWhere := opsErrorEffectiveWhereSQL("", ignored)
	errQuery := fmt.Sprintf(`
		select
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz and (%s)) as errors,
			count(*) filter (where created_at >= $1::timestamptz and created_at < $2::timestamptz) as raw_errors,
			count(*) filter (where created_at > now() - interval '5 minutes' and (%s)) as errors_5m,
			count(*) filter (where created_at > now() - interval '1 hour' and (%s)) as errors_1h
		from ops_error_logs
		where (created_at >= $1::timestamptz and created_at < $2::timestamptz)
		   or created_at > now() - interval '1 hour'
	`, effectiveWhere, effectiveWhere, effectiveWhere)
	if err := db.QueryRowContext(ctx, errQuery, window.Start, window.End).Scan(
		&out.Errors,
		&out.RawErrors,
		&out.Errors5m,
		&out.Errors1h,
	); err != nil {
		return err
	}
	if out.RawErrors > out.Errors {
		out.IgnoredErrors = out.RawErrors - out.Errors
	}
	out.TTFTP50Ms = nullIntPtr(p50)
	out.TTFTP90Ms = nullIntPtr(p90)
	out.ErrorRate = rate(out.Errors, out.Requests+out.Errors)
	out.ErrorRate1h = rate(out.Errors1h, out.Requests1h+out.Errors1h)
	return nil
}

func loadOHLaoGroupStats(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, ignored map[string]bool) ([]ohlaoGroupStat, error) {
	effectiveWhere := opsErrorEffectiveWhereSQL("", ignored)
	query := fmt.Sprintf(`
		with u as (
			select
				group_id,
				count(*) requests,
				count(*) filter (where coalesce(stream, false) = false) non_stream_requests,
				count(*) filter (where coalesce(image_count, 0) > 0) image_requests,
				coalesce(sum(cache_read_tokens), 0) cache_read_tokens,
				coalesce(sum(cache_creation_tokens + cache_creation_5m_tokens + cache_creation_1h_tokens), 0) cache_create_tokens,
				percentile_disc(0.5) within group (order by first_token_ms) filter (where first_token_ms is not null) p50_ttft,
				percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) p90_ttft
			from usage_logs
			where created_at >= $1::timestamptz and created_at < $2::timestamptz
			group by group_id
		),
		e as (
			select group_id, count(*) errors
			from ops_error_logs
			where created_at >= $1::timestamptz and created_at < $2::timestamptz
			  and (%s)
			group by group_id
		)
		select
			g.id,
			coalesce(g.name, '未分组') as group_name,
			coalesce(g.platform, '') as platform,
			coalesce(u.requests, 0) as requests,
			coalesce(e.errors, 0) as errors,
			coalesce(u.non_stream_requests, 0),
			coalesce(u.image_requests, 0),
			coalesce(u.cache_read_tokens, 0),
			coalesce(u.cache_create_tokens, 0),
			u.p50_ttft,
			u.p90_ttft
		from groups g
		left join u on u.group_id = g.id
		left join e on e.group_id = g.id
		where g.deleted_at is null and g.status = 'active'
		order by coalesce(u.requests, 0) desc, g.sort_order asc, g.id asc
	`, effectiveWhere)
	rows, err := db.QueryContext(ctx, query, window.Start, window.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoGroupStat{}
	for rows.Next() {
		var item ohlaoGroupStat
		var id sql.NullInt64
		var p50, p90 sql.NullInt64
		if err := rows.Scan(
			&id,
			&item.GroupName,
			&item.Platform,
			&item.Requests,
			&item.Errors,
			&item.NonStreamRequests,
			&item.ImageRequests,
			&item.CacheReadTokens,
			&item.CacheCreateTokens,
			&p50,
			&p90,
		); err != nil {
			return nil, err
		}
		item.GroupID = nullIntPtr(id)
		item.HasSample = item.Requests+item.Errors > 0
		item.TTFTP50Ms = nullIntPtr(p50)
		item.TTFTP90Ms = nullIntPtr(p90)
		item.ErrorRate = rate(item.Errors, item.Requests+item.Errors)
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoLatestErrors(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, limit int) ([]ohlaoErrorLog, error) {
	rows, err := db.QueryContext(ctx, `
		select
			e.id,
			e.account_id,
			coalesce(a.name, '') as account_name,
			e.group_id,
			coalesce(g.name, '') as group_name,
			coalesce(e.platform, '') as platform,
			coalesce(e.model, '') as model,
			e.status_code,
			coalesce(e.error_type, '') as error_type,
			coalesce(e.error_owner, '') as error_owner,
			coalesce(e.severity, '') as severity,
			left(coalesce(e.error_message, e.upstream_error_message, e.upstream_error_detail, e.error_body, ''), 240) as message,
			e.created_at
		from ops_error_logs e
		left join accounts a on a.id = e.account_id
		left join groups g on g.id = e.group_id
		where e.created_at >= $1::timestamptz and e.created_at < $2::timestamptz
		order by e.created_at desc
		limit $3
	`, window.Start, window.End, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoErrorLog{}
	for rows.Next() {
		var item ohlaoErrorLog
		var accountID, groupID, status sql.NullInt64
		if err := rows.Scan(
			&item.ID,
			&accountID,
			&item.AccountName,
			&groupID,
			&item.GroupName,
			&item.Platform,
			&item.Model,
			&status,
			&item.ErrorType,
			&item.ErrorOwner,
			&item.Severity,
			&item.Message,
			&item.CreatedAt,
		); err != nil {
			return nil, err
		}
		item.AccountID = nullIntPtr(accountID)
		item.GroupID = nullIntPtr(groupID)
		item.StatusCode = nullIntPtr(status)
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoHotAccounts(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, ignored map[string]bool) ([]ohlaoHotAccount, error) {
	effectiveWhere := opsErrorEffectiveWhereSQL("", ignored)
	query := fmt.Sprintf(`
		with u as (
			select
				account_id,
				count(*) requests,
				percentile_disc(0.5) within group (order by first_token_ms) filter (where first_token_ms is not null) p50_ttft
			from usage_logs
			where created_at >= $1::timestamptz and created_at < $2::timestamptz and account_id is not null
			group by account_id
		),
		e as (
			select account_id, count(*) errors
			from ops_error_logs
			where created_at >= $1::timestamptz and created_at < $2::timestamptz
			  and account_id is not null
			  and (%s)
			group by account_id
		),
		le as (
			select distinct on (account_id)
				account_id,
				left(coalesce(error_message, upstream_error_message, upstream_error_detail, error_body, ''), 200) latest_error,
				created_at latest_error_at
			from ops_error_logs
			where created_at >= $1::timestamptz and created_at < $2::timestamptz
			  and account_id is not null
			  and (%s)
			order by account_id, created_at desc
		),
		aggs as (
			select
				a.id,
				string_agg(distinct g.name, ', ' order by g.name) groups,
				string_agg(distinct concat_ws(E'\t', g.name, coalesce(g.rate_multiplier::text, '')), E'\n') group_rates,
				string_agg(distinct c.name, ', ' order by c.name) channels
			from accounts a
			left join account_groups ag on ag.account_id = a.id
			left join groups g on g.id = ag.group_id and g.deleted_at is null
			left join channel_groups cg on cg.group_id = g.id
			left join channels c on c.id = cg.channel_id
			where a.deleted_at is null
			group by a.id
		)
		select
			a.id,
			coalesce(a.name, '') as name,
			coalesce(a.platform, '') as platform,
			coalesce(a.status, '') as status,
			coalesce(a.schedulable, false) as schedulable,
			coalesce(aggs.groups, '') as groups,
			coalesce(aggs.channels, '') as channels,
			coalesce(u.requests, 0) as requests,
			coalesce(e.errors, 0) as errors,
			u.p50_ttft,
			coalesce(le.latest_error, '') as latest_error,
			le.latest_error_at
		from accounts a
		left join u on u.account_id = a.id
		left join e on e.account_id = a.id
		left join le on le.account_id = a.id
		left join aggs on aggs.id = a.id
		where a.deleted_at is null and (coalesce(u.requests, 0) > 0 or coalesce(e.errors, 0) > 0)
		order by coalesce(e.errors, 0) desc, coalesce(u.requests, 0) desc
		limit 24
	`, effectiveWhere, effectiveWhere)
	rows, err := db.QueryContext(ctx, query, window.Start, window.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoHotAccount{}
	for rows.Next() {
		var item ohlaoHotAccount
		var groups, channels string
		var p50 sql.NullInt64
		var latestAt sql.NullTime
		if err := rows.Scan(
			&item.AccountID,
			&item.Name,
			&item.Platform,
			&item.Status,
			&item.Schedulable,
			&groups,
			&channels,
			&item.Requests,
			&item.Errors,
			&p50,
			&item.LatestError,
			&latestAt,
		); err != nil {
			return nil, err
		}
		item.Groups = splitGroups(groups)
		item.Channels = splitGroups(channels)
		item.TTFTP50Ms = nullIntPtr(p50)
		item.LatestErrorAt = nullTimePtr(latestAt)
		item.ErrorRate = rate(item.Errors, item.Requests+item.Errors)
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoOpsStats(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow) (ohlaoOpsStats, error) {
	var out ohlaoOpsStats
	var windowStart, windowEnd sql.NullTime
	var avgQPS, maxQPS, avgTPS, maxTPS sql.NullFloat64
	var durationP50, durationP90, ttftP50, ttftP90 sql.NullInt64

	start := window.Start
	if window.End.Sub(start) < 2*time.Minute {
		start = window.End.Add(-2 * time.Minute)
	}

	row := db.QueryRowContext(ctx, `
		select
			count(*) as samples,
			min(created_at) as window_start,
			max(created_at) as window_end,
			coalesce(sum(success_count), 0) as success_count,
			coalesce(sum(error_count_total), 0) as error_count_total,
			coalesce(sum(business_limited_count), 0) as business_limited_count,
			coalesce(sum(upstream_error_count_excl_429_529), 0) as upstream_error_count_excl_429_529,
			coalesce(sum(upstream_429_count), 0) as upstream_429_count,
			coalesce(sum(upstream_529_count), 0) as upstream_529_count,
			coalesce(sum(token_consumed), 0) as token_consumed,
			coalesce(sum(account_switch_count), 0) as account_switch_count,
			avg(qps) as avg_qps,
			max(qps) as max_qps,
			avg(tps) as avg_tps,
			max(tps) as max_tps,
			(array_agg(duration_p50_ms order by created_at desc) filter (where duration_p50_ms is not null))[1] as duration_p50_ms,
			(array_agg(duration_p90_ms order by created_at desc) filter (where duration_p90_ms is not null))[1] as duration_p90_ms,
			(array_agg(ttft_p50_ms order by created_at desc) filter (where ttft_p50_ms is not null))[1] as ttft_p50_ms,
			(array_agg(ttft_p90_ms order by created_at desc) filter (where ttft_p90_ms is not null))[1] as ttft_p90_ms
		from ops_system_metrics
		where window_minutes = 1
		  and platform is null
		  and group_id is null
		  and created_at >= $1::timestamptz
		  and created_at < $2::timestamptz
	`, start, window.End)

	if err := row.Scan(
		&out.Samples,
		&windowStart,
		&windowEnd,
		&out.SuccessCount,
		&out.ErrorCountTotal,
		&out.BusinessLimitedCount,
		&out.UpstreamErrorCountExcl429,
		&out.Upstream429Count,
		&out.Upstream529Count,
		&out.TokenConsumed,
		&out.AccountSwitchCount,
		&avgQPS,
		&maxQPS,
		&avgTPS,
		&maxTPS,
		&durationP50,
		&durationP90,
		&ttftP50,
		&ttftP90,
	); err != nil {
		return out, err
	}
	out.WindowStart = nullTimePtr(windowStart)
	out.WindowEnd = nullTimePtr(windowEnd)
	out.AvgQPS = nullFloatPtr(avgQPS)
	out.MaxQPS = nullFloatPtr(maxQPS)
	out.AvgTPS = nullFloatPtr(avgTPS)
	out.MaxTPS = nullFloatPtr(maxTPS)
	out.DurationP50Ms = nullIntPtr(durationP50)
	out.DurationP90Ms = nullIntPtr(durationP90)
	out.TTFTP50Ms = nullIntPtr(ttftP50)
	out.TTFTP90Ms = nullIntPtr(ttftP90)
	out.ErrorRate = rate(out.ErrorCountTotal, out.SuccessCount+out.ErrorCountTotal)
	return out, nil
}

func loadOHLaoServerStatus(ctx context.Context, db *sql.DB) (ohlaoServerStatus, error) {
	var out ohlaoServerStatus
	var sampledAt sql.NullTime
	var cpuUsage, memoryUsage sql.NullFloat64
	var memoryUsed, memoryTotal, dbActive, dbIdle, dbWaiting, goroutines, queueDepth, redisTotal, redisIdle sql.NullInt64
	var dbOK, redisOK sql.NullBool

	row := db.QueryRowContext(ctx, `
		select
			created_at,
			cpu_usage_percent,
			memory_used_mb,
			memory_total_mb,
			memory_usage_percent,
			db_ok,
			redis_ok,
			db_conn_active::bigint,
			db_conn_idle::bigint,
			db_conn_waiting::bigint,
			goroutine_count::bigint,
			concurrency_queue_depth::bigint,
			redis_conn_total::bigint,
			redis_conn_idle::bigint
		from ops_system_metrics
		where window_minutes = 1 and platform is null and group_id is null
		order by created_at desc
		limit 1
	`)
	if err := row.Scan(
		&sampledAt,
		&cpuUsage,
		&memoryUsed,
		&memoryTotal,
		&memoryUsage,
		&dbOK,
		&redisOK,
		&dbActive,
		&dbIdle,
		&dbWaiting,
		&goroutines,
		&queueDepth,
		&redisTotal,
		&redisIdle,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return out, err
	}

	out.SampledAt = nullTimePtr(sampledAt)
	out.CPUUsagePercent = nullFloatPtr(cpuUsage)
	out.MemoryUsedMB = nullIntPtr(memoryUsed)
	out.MemoryTotalMB = nullIntPtr(memoryTotal)
	out.MemoryUsagePercent = nullFloatPtr(memoryUsage)
	out.DBOK = nullBoolPtr(dbOK)
	out.RedisOK = nullBoolPtr(redisOK)
	out.DBConnActive = nullIntPtr(dbActive)
	out.DBConnIdle = nullIntPtr(dbIdle)
	out.DBConnWaiting = nullIntPtr(dbWaiting)
	out.GoroutineCount = nullIntPtr(goroutines)
	out.ConcurrencyQueueDepth = nullIntPtr(queueDepth)
	out.RedisConnTotal = nullIntPtr(redisTotal)
	out.RedisConnIdle = nullIntPtr(redisIdle)
	if out.SampledAt != nil {
		out.Stale = time.Since(*out.SampledAt) > 3*time.Minute
	} else {
		out.Stale = true
	}
	out.Healthy = !out.Stale && boolPtrTrue(out.DBOK) && boolPtrTrue(out.RedisOK)
	return out, nil
}

func loadOHLaoHeartbeats(ctx context.Context, db *sql.DB) ([]ohlaoJobHeartbeat, error) {
	rows, err := db.QueryContext(ctx, `
		select
			job_name,
			last_run_at,
			last_success_at,
			last_error_at,
			left(coalesce(last_error, ''), 220) as last_error,
			last_duration_ms,
			updated_at,
			left(coalesce(last_result, ''), 220) as last_result
		from ops_job_heartbeats
		order by updated_at desc
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoJobHeartbeat{}
	for rows.Next() {
		var item ohlaoJobHeartbeat
		var lastRun, lastSuccess, lastError, updatedAt sql.NullTime
		var duration sql.NullInt64
		if err := rows.Scan(
			&item.JobName,
			&lastRun,
			&lastSuccess,
			&lastError,
			&item.LastError,
			&duration,
			&updatedAt,
			&item.LastResult,
		); err != nil {
			return nil, err
		}
		item.LastRunAt = nullTimePtr(lastRun)
		item.LastSuccessAt = nullTimePtr(lastSuccess)
		item.LastErrorAt = nullTimePtr(lastError)
		item.LastDurationMs = nullIntPtr(duration)
		item.UpdatedAt = nullTimePtr(updatedAt)
		items = append(items, item)
	}
	return items, rows.Err()
}


func loadOHLaoGroupStatuses(ctx context.Context, db *sql.DB, observedAt time.Time) ([]ohlaoGroupStatus, error) {
	v2Config, err := loadOHLaoV2Config(ctx, db)
	if err != nil {
		return nil, err
	}
	var v2Metrics map[int64][]ohlaoV2MetricPoint
	if v2Config.Enabled {
		windowStart := observedAt.Truncate(5 * time.Minute).Add(-15 * time.Minute)
		v2Metrics, err = loadOHLaoV2Metrics(ctx, db, windowStart, windowStart.Add(20*time.Minute))
		if err != nil {
			return nil, err
		}
	}

	rows, err := db.QueryContext(ctx, `
		select
			g.id,
			trim(coalesce(g.name, '')),
			coalesce(g.platform, ''),
			coalesce(g.rate_multiplier, 0),
			count(a.id) filter (
				where a.deleted_at is null and a.status = 'active'
			),
			count(a.id) filter (
				where a.deleted_at is null
					and a.status = 'active'
					and coalesce(a.schedulable, false)
					and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= $1)
					and (a.rate_limit_reset_at is null or a.rate_limit_reset_at <= $1)
					and (a.overload_until is null or a.overload_until <= $1)
			),
			monitor.group_name,
			monitor.interval_seconds,
			monitor.status,
			monitor.checked_at
		from groups g
		left join account_groups ag on ag.group_id = g.id
		left join accounts a on a.id = ag.account_id
		left join lateral (
			select
				cm.group_name,
				cm.interval_seconds,
				h.status,
				h.checked_at
			from channel_monitors cm
			left join lateral (
				select status, checked_at
				from channel_monitor_histories
				where monitor_id = cm.id
				order by checked_at desc
				limit 1
			) h on true
			where cm.enabled
				and trim(coalesce(cm.group_name, '')) = trim(coalesce(g.name, ''))
			order by cm.updated_at desc, cm.id desc
			limit 1
		) monitor on true
		where g.deleted_at is null and g.status = 'active'
		group by
			g.id, g.name, g.platform, g.rate_multiplier, g.sort_order,
			monitor.group_name, monitor.interval_seconds, monitor.status, monitor.checked_at
		order by g.sort_order asc, g.id asc
	`, observedAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoGroupStatus{}
	for rows.Next() {
		var item ohlaoGroupStatus
		var monitorGroupName sql.NullString
		var monitorIntervalSeconds sql.NullInt64
		var monitorStatus sql.NullString
		var monitorCheckedAt sql.NullTime
		if err := rows.Scan(
			&item.GroupID,
			&item.GroupName,
			&item.Platform,
			&item.RateMultiplier,
			&item.TotalAccounts,
			&item.AvailableAccounts,
			&monitorGroupName,
			&monitorIntervalSeconds,
			&monitorStatus,
			&monitorCheckedAt,
		); err != nil {
			return nil, err
		}
		var checkedAt *time.Time
		if monitorCheckedAt.Valid {
			value := monitorCheckedAt.Time
			checkedAt = &value
			item.MonitorCheckedAt = checkedAt
		}
		if v2Config.Enabled {
			if _, configured := v2Config.GroupIDs[item.GroupID]; configured {
				item.Status, item.StatusSource, item.StatusReason,
					item.MonitorCheckedAt, item.MonitorRequests, item.MonitorErrorRate, item.Timeline =
					resolveOHLaoPassiveGroupStatus(
						item.TotalAccounts,
						item.AvailableAccounts,
						v2Metrics[item.GroupID],
						v2Config.Thresholds,
						v2Config.RefreshInterval,
						observedAt,
					)
				item.MonitorWindowMin = 15
			} else {
				item.Status, item.StatusReason = ohlaoUnmonitoredGroupStatus(item.TotalAccounts, item.AvailableAccounts)
				item.StatusSource = "account_capacity"
			}
		} else if monitorGroupName.Valid {
			intervalSeconds := int64(0)
			if monitorIntervalSeconds.Valid {
				intervalSeconds = monitorIntervalSeconds.Int64
			}
			item.Status, item.StatusSource, item.StatusReason = resolveOHLaoGroupStatus(
				item.TotalAccounts,
				item.AvailableAccounts,
				monitorStatus.String,
				checkedAt,
				intervalSeconds,
				observedAt,
			)
		} else {
			item.Status, item.StatusReason = ohlaoUnmonitoredGroupStatus(item.TotalAccounts, item.AvailableAccounts)
			item.StatusSource = "account_capacity"
		}
		item.ObservedAt = observedAt
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadOHLaoV2Config(ctx context.Context, db *sql.DB) (ohlaoV2Config, error) {
	cfg := ohlaoV2Config{
		RefreshInterval: 5 * time.Minute,
		GroupIDs:        make(map[int64]struct{}),
		Thresholds: ohlaoV2Thresholds{
			MinimumSample:     50,
			WarningErrorRate:  0.05,
			CriticalErrorRate: 0.20,
		},
	}
	var enabled bool
	var refreshIntervalSeconds int
	var groupIDs pq.Int64Array
	var rawThresholds []byte
	err := db.QueryRowContext(ctx, `
		select enabled, refresh_interval_seconds, group_ids, health_thresholds
		from channel_monitor_v2_config
		where id = 1
	`).Scan(&enabled, &refreshIntervalSeconds, &groupIDs, &rawThresholds)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "channel_monitor_v2_config") && strings.Contains(strings.ToLower(err.Error()), "does not exist") {
			return cfg, nil
		}
		return cfg, fmt.Errorf("load channel monitor v2 config: %w", err)
	}
	cfg.Enabled = enabled
	if refreshIntervalSeconds >= 60 && refreshIntervalSeconds <= 3600 {
		cfg.RefreshInterval = time.Duration(refreshIntervalSeconds) * time.Second
	}
	for _, groupID := range groupIDs {
		cfg.GroupIDs[groupID] = struct{}{}
	}
	var thresholds struct {
		MinimumSample     int64   `json:"minimum_sample"`
		WarningErrorRate  float64 `json:"warning_error_rate"`
		CriticalErrorRate float64 `json:"critical_error_rate"`
	}
	if len(rawThresholds) > 0 && json.Unmarshal(rawThresholds, &thresholds) == nil {
		if thresholds.MinimumSample > 0 {
			cfg.Thresholds.MinimumSample = thresholds.MinimumSample
		}
		if thresholds.WarningErrorRate > 0 {
			cfg.Thresholds.WarningErrorRate = thresholds.WarningErrorRate
		}
		if thresholds.CriticalErrorRate > 0 {
			cfg.Thresholds.CriticalErrorRate = thresholds.CriticalErrorRate
		}
	}
	if cfg.Thresholds.CriticalErrorRate < cfg.Thresholds.WarningErrorRate {
		cfg.Thresholds.CriticalErrorRate = cfg.Thresholds.WarningErrorRate
	}
	return cfg, nil
}

func loadOHLaoV2Metrics(ctx context.Context, db *sql.DB, start, end time.Time) (map[int64][]ohlaoV2MetricPoint, error) {
	rows, err := db.QueryContext(ctx, `
		select group_id, bucket_start,
		       coalesce(sum(success_requests), 0) + coalesce(sum(error_requests), 0),
		       coalesce(sum(error_requests), 0)
		from channel_monitor_v2_metrics_1m
		where bucket_start >= $1 and bucket_start < $2
		group by group_id, bucket_start
		order by group_id, bucket_start
	`, start, end)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "channel_monitor_v2_metrics_1m") && strings.Contains(strings.ToLower(err.Error()), "does not exist") {
			return map[int64][]ohlaoV2MetricPoint{}, nil
		}
		return nil, fmt.Errorf("load channel monitor v2 metrics: %w", err)
	}
	defer rows.Close()
	metrics := make(map[int64][]ohlaoV2MetricPoint)
	for rows.Next() {
		var point ohlaoV2MetricPoint
		var groupID int64
		if err := rows.Scan(&groupID, &point.BucketStart, &point.Requests, &point.Errors); err != nil {
			return nil, err
		}
		metrics[groupID] = append(metrics[groupID], point)
	}
	return metrics, rows.Err()
}

func resolveOHLaoPassiveGroupStatus(
	totalAccounts, availableAccounts int64,
	metrics []ohlaoV2MetricPoint,
	thresholds ohlaoV2Thresholds,
	refreshInterval time.Duration,
	now time.Time,
) (string, string, string, *time.Time, int64, *float64, []ohlaoGroupTimelinePoint) {
	const (
		pointCount = 3
		bucketSize = 5 * time.Minute
	)
	points := make(map[int64]ohlaoV2MetricPoint, pointCount+1)
	var latest *time.Time
	var totalRequests, totalErrors int64
	for _, metric := range metrics {
		bucketStart := metric.BucketStart.Truncate(bucketSize)
		bucket := bucketStart.Unix()
		aggregated := points[bucket]
		aggregated.BucketStart = bucketStart
		aggregated.Requests += metric.Requests
		aggregated.Errors += metric.Errors
		points[bucket] = aggregated
		if latest == nil || metric.BucketStart.After(*latest) {
			value := metric.BucketStart
			latest = &value
		}
		totalRequests += metric.Requests
		totalErrors += metric.Errors
	}

	timeline := make([]ohlaoGroupTimelinePoint, 0, pointCount)
	end := now.Truncate(bucketSize)
	if latest != nil {
		latestBucket := latest.Truncate(bucketSize)
		if latestBucket.Before(end) {
			end = latestBucket
		}
	}
	start := end.Add(-(pointCount - 1) * bucketSize)
	for index := 0; index < pointCount; index++ {
		bucketStart := start.Add(time.Duration(index) * bucketSize)
		metric, ok := points[bucketStart.Unix()]
		point := ohlaoGroupTimelinePoint{Status: "observing"}
		if ok {
			point.CheckedAt = timePtr(metric.BucketStart)
			point.Requests = metric.Requests
			if metric.Requests > 0 {
				rate := float64(metric.Errors) / float64(metric.Requests)
				point.ErrorRate = &rate
				point.Status = passiveStatusForCounts(metric.Requests, metric.Errors, thresholds)
			}
		}
		timeline = append(timeline, point)
	}

	freshness := 2 * refreshInterval
	if freshness < 3*time.Minute {
		freshness = 3 * time.Minute
	}
	if freshness > 15*time.Minute {
		freshness = 15 * time.Minute
	}
	if latest == nil || latest.Before(now.Add(-freshness)) {
		return "observing", "passive_monitor", "passive_stale", latest, totalRequests, passiveErrorRate(totalRequests, totalErrors), timeline
	}
	if totalRequests < thresholds.MinimumSample {
		return "observing", "passive_monitor", "passive_sample_insufficient", latest, totalRequests, passiveErrorRate(totalRequests, totalErrors), timeline
	}
	if totalAccounts > 0 && availableAccounts == 0 {
		return "unavailable", "account_capacity", "no_available_accounts", latest, totalRequests, passiveErrorRate(totalRequests, totalErrors), timeline
	}
	rate := float64(totalErrors) / float64(totalRequests)
	switch {
	case rate >= thresholds.CriticalErrorRate:
		return "unavailable", "passive_monitor", "passive_error_critical", latest, totalRequests, &rate, timeline
	case rate >= thresholds.WarningErrorRate:
		return "degraded", "passive_monitor", "passive_error_warning", latest, totalRequests, &rate, timeline
	default:
		return "operational", "passive_monitor", "passive_operational", latest, totalRequests, &rate, timeline
	}
}

func passiveStatusForCounts(requests, errors int64, thresholds ohlaoV2Thresholds) string {
	if requests < thresholds.MinimumSample {
		return "observing"
	}
	rate := float64(errors) / float64(requests)
	switch {
	case rate >= thresholds.CriticalErrorRate:
		return "unavailable"
	case rate >= thresholds.WarningErrorRate:
		return "degraded"
	default:
		return "operational"
	}
}

func passiveErrorRate(requests, errors int64) *float64 {
	if requests <= 0 {
		return nil
	}
	rate := float64(errors) / float64(requests)
	return &rate
}

func timePtr(value time.Time) *time.Time {
	return &value
}

func resolveOHLaoGroupStatus(
	totalAccounts, availableAccounts int64,
	monitorStatus string,
	monitorCheckedAt *time.Time,
	monitorIntervalSeconds int64,
	now time.Time,
) (string, string, string) {
	freshness := 5 * time.Minute
	if monitorIntervalSeconds > 0 {
		freshness = 2 * time.Duration(monitorIntervalSeconds) * time.Second
		if freshness < 5*time.Minute {
			freshness = 5 * time.Minute
		}
		if freshness > 15*time.Minute {
			freshness = 15 * time.Minute
		}
	}
	if monitorCheckedAt == nil || monitorCheckedAt.Before(now.Add(-freshness)) {
		return "observing", "active_probe", "probe_stale"
	}
	switch strings.ToLower(strings.TrimSpace(monitorStatus)) {
	case "operational":
		return "operational", "active_probe", "probe_operational"
	case "degraded":
		return "degraded", "active_probe", "probe_degraded"
	case "failed", "error", "unavailable":
		return "unavailable", "active_probe", "probe_failed"
	default:
		return "observing", "active_probe", "probe_unknown"
	}
}

func ohlaoUnmonitoredGroupStatus(totalAccounts, availableAccounts int64) (string, string) {
	if ohlaoGroupAvailabilityStatus(totalAccounts, availableAccounts) == "unavailable" {
		return "unavailable", "no_available_accounts"
	}
	return "observing", "no_probe_configured"
}

func ohlaoGroupAvailabilityStatus(totalAccounts, availableAccounts int64) string {
	if availableAccounts > 0 {
		return "operational"
	}
	if totalAccounts > 0 {
		return "unavailable"
	}
	return "observing"
}

type groupBucketCounter struct {
	Successes       int64
	Errors          int64
	P90TTFT         *int64
	AvgTTFT         *int64
	OutputTokensSum int64
	DurationMsSum   int64
	TTFTMsSum       int64
}

func loadOHLaoGroupStatusesWithWindow(
	ctx context.Context,
	db *sql.DB,
	observedAt time.Time,
	spec ohlaoGroupStatusWindowSpec,
	ignored map[string]bool,
) ([]ohlaoGroupStatus, error) {
	items, err := loadOHLaoGroupStatuses(ctx, db, observedAt)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}

	bucketSec := int64(spec.BucketDuration.Seconds())
	endAligned := observedAt.UTC().Truncate(spec.BucketDuration).Add(spec.BucketDuration)
	startAligned := endAligned.Add(-time.Duration(spec.BucketCount) * spec.BucketDuration)

	type groupBucketKey struct {
		groupID int64
		bucket  int
	}
	counters := make(map[groupBucketKey]*groupBucketCounter)
	getCounter := func(gid int64, idx int) *groupBucketCounter {
		k := groupBucketKey{groupID: gid, bucket: idx}
		c := counters[k]
		if c == nil {
			c = &groupBucketCounter{}
			counters[k] = c
		}
		return c
	}

	// Query bucketed usage_logs (successes + p90/avg ttft + throughput sums) per group_id.
	usageRows, err := db.QueryContext(ctx, `
		select
			group_id,
			floor(extract(epoch from (created_at - $1::timestamptz)) / $2::double precision)::int as bucket_idx,
			count(*) as reqs,
			percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) as p90_ttft,
			round(avg(first_token_ms) filter (where first_token_ms is not null and first_token_ms > 0))::bigint as avg_ttft,
			coalesce(sum(output_tokens) filter (where output_tokens is not null and output_tokens > 0), 0)::bigint as out_tokens_sum,
			coalesce(sum(duration_ms) filter (where duration_ms is not null and duration_ms > 0), 0)::bigint as dur_ms_sum,
			coalesce(sum(first_token_ms) filter (where first_token_ms is not null and first_token_ms > 0), 0)::bigint as ttft_ms_sum
		from usage_logs
		where group_id is not null
		  and created_at >= $1::timestamptz
		  and created_at < $3::timestamptz
		group by group_id, bucket_idx
	`, startAligned, float64(bucketSec), endAligned)
	if err != nil {
		return nil, fmt.Errorf("load group status window usage buckets: %w", err)
	}
	defer usageRows.Close()
	for usageRows.Next() {
		var gid int64
		var idx int
		var reqs, outTokSum, durMsSum, ttftMsSum int64
		var p90, avgTTFT sql.NullInt64
		if scanErr := usageRows.Scan(&gid, &idx, &reqs, &p90, &avgTTFT, &outTokSum, &durMsSum, &ttftMsSum); scanErr != nil {
			return nil, scanErr
		}
		if idx < 0 || idx >= spec.BucketCount {
			continue
		}
		c := getCounter(gid, idx)
		c.Successes += reqs
		c.OutputTokensSum += outTokSum
		c.DurationMsSum += durMsSum
		c.TTFTMsSum += ttftMsSum
		if p90.Valid {
			v := p90.Int64
			c.P90TTFT = &v
		}
		if avgTTFT.Valid {
			v := avgTTFT.Int64
			c.AvgTTFT = &v
		}
	}
	if err := usageRows.Err(); err != nil {
		return nil, err
	}

	// Query bucketed ops_error_logs per group_id.
	errQuery := fmt.Sprintf(`
		select
			group_id,
			floor(extract(epoch from (created_at - $1::timestamptz)) / $2::double precision)::int as bucket_idx,
			count(*) as errs
		from ops_error_logs
		where group_id is not null
		  and created_at >= $1::timestamptz
		  and created_at < $3::timestamptz
		  and (%s)
		group by group_id, bucket_idx
	`, opsErrorEffectiveWhereSQL("", ignored))
	errRows, err := db.QueryContext(ctx, errQuery, startAligned, float64(bucketSec), endAligned)
	if err != nil {
		return nil, fmt.Errorf("load group status window error buckets: %w", err)
	}
	defer errRows.Close()
	for errRows.Next() {
		var gid, errs int64
		var idx int
		if scanErr := errRows.Scan(&gid, &idx, &errs); scanErr != nil {
			return nil, scanErr
		}
		if idx < 0 || idx >= spec.BucketCount {
			continue
		}
		c := getCounter(gid, idx)
		c.Errors += errs
	}
	if err := errRows.Err(); err != nil {
		return nil, err
	}

	// Query overall window P90 TTFT per group_id.
	windowP90ByGroup := make(map[int64]int64)
	p90Rows, err := db.QueryContext(ctx, `
		select
			group_id,
			percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) as p90_ttft
		from usage_logs
		where group_id is not null
		  and created_at >= $1::timestamptz
		  and created_at < $2::timestamptz
		group by group_id
	`, startAligned, endAligned)
	if err == nil {
		defer p90Rows.Close()
		for p90Rows.Next() {
			var gid int64
			var p90 sql.NullInt64
			if p90Rows.Scan(&gid, &p90) == nil && p90.Valid {
				windowP90ByGroup[gid] = p90.Int64
			}
		}
	}

	// Best-effort load protocol verification fingerprints per group and account for the same window.
	fpBundle, _ := loadOHLaoTelemetryFingerprints(ctx, db, startAligned, endAligned)

	for i := range items {
		item := &items[i]
		item.WindowKey = spec.Key
		item.BucketSeconds = bucketSec
		item.MonitorWindowMin = int(spec.Duration.Minutes())

		timeline := make([]ohlaoGroupTimelinePoint, 0, spec.BucketCount)
		var totalReqs, totalErrs int64
		var totalOutTok, totalDurMs, totalTTFTMs int64
		for idx := 0; idx < spec.BucketCount; idx++ {
			bStart := startAligned.Add(time.Duration(idx) * spec.BucketDuration)
			c := counters[groupBucketKey{groupID: item.GroupID, bucket: idx}]
			pt := ohlaoGroupTimelinePoint{
				Status:      "idle",
				BucketStart: timePtr(bStart),
				CheckedAt:   timePtr(bStart.Add(spec.BucketDuration)),
			}
			if c != nil {
				reqs := c.Successes + c.Errors
				pt.Requests = reqs
				pt.Errors = c.Errors
				pt.P90TTFTMs = c.P90TTFT
				pt.AvgTTFTMs = c.AvgTTFT
				if tps := calcOHLaoTelemetryTPS(c.OutputTokensSum, c.DurationMsSum, c.TTFTMsSum); tps > 0 {
					pt.AvgTPS = &tps
				}
				totalReqs += reqs
				totalErrs += c.Errors
				totalOutTok += c.OutputTokensSum
				totalDurMs += c.DurationMsSum
				totalTTFTMs += c.TTFTMsSum
				if reqs > 0 {
					er := float64(c.Errors) / float64(reqs)
					pt.ErrorRate = &er
					pt.Status = groupBucketStatus(reqs, c.Errors)
				}
			}
			timeline = append(timeline, pt)
		}
		item.Timeline = timeline
		item.MonitorRequests = totalReqs
		item.WindowErrors = totalErrs
		if tps := calcOHLaoTelemetryTPS(totalOutTok, totalDurMs, totalTTFTMs); tps > 0 {
			item.AvgTPS = &tps
		}
		if fp, ok := fpBundle.ByGroup[item.GroupID]; ok {
			fpCopy := fp
			item.Fingerprint = &fpCopy
			if item.AvgTPS == nil && fp.AvgTPS > 0 {
				v := fp.AvgTPS
				item.AvgTPS = &v
			}
		}
		if totalReqs > 0 {
			rate := float64(totalErrs) / float64(totalReqs)
			item.MonitorErrorRate = &rate
		} else {
			item.MonitorErrorRate = nil
		}
		if p90, ok := windowP90ByGroup[item.GroupID]; ok {
			v := p90
			item.P90TTFTMs = &v
		}
		if item.TotalAccounts > 0 && item.AvailableAccounts == 0 {
			item.Status = "unavailable"
			item.StatusReason = "no_available_accounts"
		} else if totalReqs > 0 && (item.Status == "observing" || item.StatusSource == "account_capacity") {
			item.Status = groupBucketStatus(totalReqs, totalErrs)
			item.StatusSource = "usage_window"
		}
	}

	return items, nil
}

func groupBucketStatus(requests, errs int64) string {
	if requests <= 0 {
		return "idle"
	}
	errRate := float64(errs) / float64(requests)
	if errRate >= 0.20 && (requests >= 5 || errs >= 2) {
		return "unavailable"
	}
	if errRate >= 0.05 {
		return "degraded"
	}
	return "operational"
}

func runtimeTimelineSpec(window ohlaoRuntimeWindow) (bucketDur time.Duration, bucketCount int, timeFmt string) {
	span := window.End.Sub(window.Start)
	switch {
	case span <= time.Minute:
		return 5 * time.Second, 12, "15:04:05"
	case span <= 5*time.Minute:
		return 20 * time.Second, 15, "15:04:05"
	case span <= 15*time.Minute:
		return 1 * time.Minute, 15, "15:04"
	case span <= 30*time.Minute:
		return 2 * time.Minute, 15, "15:04"
	case span <= 60*time.Minute:
		return 3 * time.Minute, 20, "15:04"
	case span <= 6*time.Hour:
		return 15 * time.Minute, 24, "15:04"
	case span <= 24*time.Hour:
		return 1 * time.Hour, 24, "15:04"
	case span <= 7*24*time.Hour:
		return 6 * time.Hour, 28, "01-02 15h"
	default:
		days := int(math.Ceil(span.Hours() / 24))
		if days < 1 {
			days = 1
		}
		if days > 31 {
			days = 31
		}
		return 24 * time.Hour, days, "01-02"
	}
}

func loadOHLaoRuntimeTimeline(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, ignored map[string]bool) ([]ohlaoRuntimeTimelinePoint, error) {
	bucketDur, bucketCount, timeFmt := runtimeTimelineSpec(window)
	bucketSec := bucketDur.Seconds()
	shanghai := ohlaoBillingLocation()

	var startAligned, endAligned time.Time
	if window.IsCustom {
		if bucketDur == 24*time.Hour {
			startLocal := window.Start.In(shanghai)
			startAligned = time.Date(startLocal.Year(), startLocal.Month(), startLocal.Day(), 0, 0, 0, 0, shanghai).UTC()
			endLocal := window.End.In(shanghai)
			endAligned = time.Date(endLocal.Year(), endLocal.Month(), endLocal.Day(), 0, 0, 0, 0, shanghai).UTC()
			if endAligned.Before(window.End) {
				endAligned = endAligned.Add(24 * time.Hour)
			}
		} else {
			startAligned = window.Start.Truncate(bucketDur)
			endAligned = window.End.Truncate(bucketDur)
			if endAligned.Before(window.End) {
				endAligned = endAligned.Add(bucketDur)
			}
		}
		bucketCount = int(math.Round(endAligned.Sub(startAligned).Seconds() / bucketSec))
		if bucketCount < 1 {
			bucketCount = 1
		}
		if bucketCount > 32 {
			bucketCount = 32
		}
	} else {
		endAligned = window.End.Truncate(bucketDur)
		if endAligned.Before(window.End) {
			endAligned = endAligned.Add(bucketDur)
		}
		startAligned = endAligned.Add(-time.Duration(bucketCount) * bucketDur)
	}

	points := make([]ohlaoRuntimeTimelinePoint, bucketCount)
	for idx := 0; idx < bucketCount; idx++ {
		bStart := startAligned.Add(time.Duration(idx) * bucketDur)
		points[idx] = ohlaoRuntimeTimelinePoint{
			BucketStart: bStart,
			Label:       bStart.In(shanghai).Format(timeFmt),
		}
	}

	usageRows, err := db.QueryContext(ctx, `
		select
			floor(extract(epoch from (created_at - $1::timestamptz)) / $2::double precision)::int as bucket_idx,
			count(*) as reqs,
			percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) as p90_ttft
		from usage_logs
		where created_at >= $1::timestamptz
		  and created_at < $3::timestamptz
		group by bucket_idx
	`, startAligned, bucketSec, endAligned)
	if err != nil {
		return nil, err
	}
	defer usageRows.Close()
	for usageRows.Next() {
		var idx int
		var reqs int64
		var p90 sql.NullInt64
		if scanErr := usageRows.Scan(&idx, &reqs, &p90); scanErr != nil {
			return nil, scanErr
		}
		if idx < 0 || idx >= bucketCount {
			continue
		}
		points[idx].Requests += reqs
		if p90.Valid {
			v := p90.Int64
			points[idx].TTFTP90Ms = &v
		}
	}
	if err := usageRows.Err(); err != nil {
		return nil, err
	}

	effectiveWhere := opsErrorEffectiveWhereSQL("", ignored)
	errQuery := fmt.Sprintf(`
		select
			floor(extract(epoch from (created_at - $1::timestamptz)) / $2::double precision)::int as bucket_idx,
			count(*) as raw_errs,
			count(*) filter (where %s) as eff_errs
		from ops_error_logs
		where created_at >= $1::timestamptz
		  and created_at < $3::timestamptz
		group by bucket_idx
	`, effectiveWhere)
	errRows, err := db.QueryContext(ctx, errQuery, startAligned, bucketSec, endAligned)
	if err != nil {
		return nil, err
	}
	defer errRows.Close()
	for errRows.Next() {
		var idx int
		var rawErrs, effErrs int64
		if scanErr := errRows.Scan(&idx, &rawErrs, &effErrs); scanErr != nil {
			return nil, scanErr
		}
		if idx < 0 || idx >= bucketCount {
			continue
		}
		points[idx].RawErrors += rawErrs
		points[idx].Errors += effErrs
	}
	if err := errRows.Err(); err != nil {
		return nil, err
	}

	for i := range points {
		points[i].ErrorRate = rate(points[i].Errors, points[i].Requests+points[i].Errors)
	}
	return points, nil
}

func loadOHLaoErrorFingerprints(ctx context.Context, db *sql.DB, window ohlaoRuntimeWindow, ignored map[string]bool, limit int) ([]ohlaoErrorFingerprint, error) {
	if limit <= 0 {
		limit = 8
	}
	rows, err := db.QueryContext(ctx, `
		select
			coalesce(error_owner, '') as owner,
			coalesce(error_source, '') as source,
			coalesce(error_type, '') as etype,
			coalesce(status_code, 0) as status_code,
			coalesce(upstream_status_code, 0) as upstream_status_code,
			count(*) as cnt,
			count(distinct account_id) filter (where account_id is not null) as affected_accounts,
			(array_agg(left(coalesce(error_message, upstream_error_message, upstream_error_detail, error_body, ''), 180) order by created_at desc))[1] as sample_msg,
			max(created_at) as latest_at
		from ops_error_logs
		where created_at >= $1::timestamptz and created_at < $2::timestamptz
		group by 1, 2, 3, 4, 5
		order by cnt desc, latest_at desc
		limit $3
	`, window.Start, window.End, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoErrorFingerprint{}
	for rows.Next() {
		var owner, source, etype, sampleMsg string
		var statusCode, upStatus, cnt, affected int64
		var latestAt time.Time
		if scanErr := rows.Scan(&owner, &source, &etype, &statusCode, &upStatus, &cnt, &affected, &sampleMsg, &latestAt); scanErr != nil {
			return nil, scanErr
		}
		category, isIgnored := classifyIgnoredErrorRow(owner, source, etype, statusCode, upStatus, ignored)
		key := fmt.Sprintf("%s|%s|%d|%d", owner, etype, statusCode, upStatus)
		items = append(items, ohlaoErrorFingerprint{
			Key:                key,
			Category:           category,
			Ignored:            isIgnored,
			ErrorOwner:         owner,
			ErrorType:          etype,
			StatusCode:         statusCode,
			UpstreamStatusCode: upStatus,
			Count:              cnt,
			AffectedAccounts:   affected,
			SampleMessage:      compactFingerprintMessage(sampleMsg),
			LatestAt:           latestAt,
		})
	}
	return items, rows.Err()
}

func compactFingerprintMessage(raw string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if len(cleaned) > 160 {
		return cleaned[:157] + "..."
	}
	return cleaned
}
