package api

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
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
	groupStatusCacheTTL         = 5 * time.Second
	groupStatusWindowCacheTTL   = 15 * time.Second
	ohlaoRuntimeCacheTTL        = 3 * time.Second
	ohlaoRuntimeCacheMaxEntries = 32
	ohlaoRuntimeMaxConcurrency  = 4
	ohlaoBillingSummaryCacheTTL = 5 * time.Second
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
	out.items = cloneSliceNonNil(res.items)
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

func newEmptyOHLaoRuntimeSnapshot(window ohlaoRuntimeWindow, ignoredClasses []string) ohlaoRuntimeSnapshot {
	copiedIgnored := cloneSliceNonNil(ignoredClasses)
	return ohlaoRuntimeSnapshot{
		GeneratedAt: time.Now(),
		Window:      window,
		Source:      ohlaoSourceState{Connected: false},
		AccountPool: ohlaoAccountPool{
			ByPlatform: []ohlaoPlatformCount{},
		},
		Traffic: ohlaoTrafficStats{
			IgnoredClasses: cloneSliceNonNil(copiedIgnored),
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

func compactFingerprintMessage(raw string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if len(cleaned) > 160 {
		return cleaned[:157] + "..."
	}
	return cleaned
}
