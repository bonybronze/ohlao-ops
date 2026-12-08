package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/gin-gonic/gin"
)

const (
	ohlaoOfficialStatusTTL        = 60 * time.Second
	ohlaoOfficialHTTPTimeout      = 4 * time.Second
	ohlaoOfficialColdStartWait    = 2500 * time.Millisecond
	ohlaoTelemetrySnapshotTTL     = 20 * time.Second
	ohlaoTelemetryMaxTPS          = 1200.0
	ohlaoFingerprintVerifiedFloor = 99.0
	ohlaoUsageColsCacheTTL        = 5 * time.Minute
)

// OHLaoOfficialProviderStatus compares an upstream official provider status page
// against OHLao's real local gateway performance within the selected window.
type OHLaoOfficialProviderStatus struct {
	Provider             string  `json:"provider"`
	DisplayName          string  `json:"display_name"`
	OfficialStatus       string  `json:"official_status"` // operational | degraded | major_outage | unknown
	OfficialDescription  string  `json:"official_description"`
	OfficialPageURL      string  `json:"official_page_url"`
	OfficialCheckedAt    string  `json:"official_checked_at"`
	LocalStatus          string  `json:"local_status"` // healthy | degraded | outage | idle
	LocalSuccessRate     float64 `json:"local_success_rate"`
	AvgTTFTMs            int     `json:"avg_ttft_ms"`
	AvgTPS               float64 `json:"avg_tps"`
	CacheHitRate         float64 `json:"cache_hit_rate"`
	SampleCount          int64   `json:"sample_count"`
	ErrorCount           int64   `json:"error_count"`
	Verdict              string  `json:"verdict"` // both_healthy | official_issue_routed | official_issue_impacted | local_degraded | idle
	VerdictLabel         string  `json:"verdict_label"`
	VerdictDetail        string  `json:"verdict_detail"`
	AutopilotGuardActive bool    `json:"autopilot_guard_active"`
}

// OHLaoVerificationFingerprint summarizes group-level passive protocol verification
// derived from real Sub2API usage_logs (zero extra probe token spend, read-only).
type OHLaoVerificationFingerprint struct {
	SampleCount        int64    `json:"sample_count"`
	CheckedCount       int64    `json:"checked_count"`
	MismatchCount      int64    `json:"mismatch_count"`
	ModelMatchRate     float64  `json:"model_match_rate"`
	CacheHitRate       float64  `json:"cache_hit_rate"`
	UltraFastRate      float64  `json:"ultrafast_rate"`
	StreamCompleteRate float64  `json:"stream_complete_rate"`
	AvgTTFTMs          int      `json:"avg_ttft_ms"`
	P90TTFTMs          int      `json:"p90_ttft_ms,omitempty"`
	AvgTPS             float64  `json:"avg_tps"`
	Verified           bool     `json:"verified"`
	Status             string   `json:"status"` // verified | suspect | mismatch | degraded | idle
	StatusLabel        string   `json:"status_label"`
	Issues             []string `json:"issues,omitempty"`
}

// OHLaoOfficialTelemetryOverview is returned by GET /api/ohlao/telemetry/official-status.
type OHLaoOfficialTelemetryOverview struct {
	WindowKey          string                                 `json:"window_key"`
	WindowMinutes      int                                    `json:"window_minutes"`
	OfficialStatus     []OHLaoOfficialProviderStatus          `json:"official_status"`
	GuardActiveVendors []string                               `json:"guard_active_vendors"`
	ByGroup            map[int64]OHLaoVerificationFingerprint `json:"by_group"`
	GeneratedAt        time.Time                              `json:"generated_at"`
}

type officialRawSnapshot struct {
	Status      string
	Description string
	PageURL     string
	CheckedAt   time.Time
}

type ohlaoOfficialStatusCache struct {
	mu      sync.RWMutex
	items   map[string]officialRawSnapshot
	expires time.Time
	client  *http.Client
	urls    map[string]string

	flightMu sync.Mutex
	inFlight chan struct{}
}

func newOHLaoOfficialStatusCache(client *http.Client) *ohlaoOfficialStatusCache {
	if client == nil {
		client = &http.Client{
			Timeout:       ohlaoOfficialHTTPTimeout,
			Transport:     outbound.NewSafeTransport(4*time.Second, 4*time.Second, 15*time.Second),
			CheckRedirect: outbound.SafeRedirectCheck,
		}
	}
	return &ohlaoOfficialStatusCache{
		items:  make(map[string]officialRawSnapshot, 3),
		client: client,
		urls: map[string]string{
			"openai":    "https://status.openai.com/api/v2/summary.json",
			"anthropic": "https://status.anthropic.com/api/v2/summary.json",
			"gemini":    "https://status.cloud.google.com/incidents.json",
		},
	}
}

var defaultOHLaoOfficialCache = newOHLaoOfficialStatusCache(nil)

func defaultUnknownOHLaoOfficialStatuses(now time.Time) map[string]officialRawSnapshot {
	return map[string]officialRawSnapshot{
		"openai": {
			Status:      "unknown",
			Description: "官方状态页暂未返回，以本站实测为准",
			PageURL:     "https://status.openai.com",
			CheckedAt:   now,
		},
		"anthropic": {
			Status:      "unknown",
			Description: "官方状态页暂未返回，以本站实测为准",
			PageURL:     "https://status.anthropic.com",
			CheckedAt:   now,
		},
		"gemini": {
			Status:      "unknown",
			Description: "官方状态页暂未返回，以本站实测为准",
			PageURL:     "https://status.cloud.google.com",
			CheckedAt:   now,
		},
	}
}

func cloneOfficialSnapshots(src map[string]officialRawSnapshot) map[string]officialRawSnapshot {
	out := make(map[string]officialRawSnapshot, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (c *ohlaoOfficialStatusCache) Get(ctx context.Context, force bool) map[string]officialRawSnapshot {
	if c == nil {
		return defaultUnknownOHLaoOfficialStatuses(time.Now().UTC())
	}
	now := time.Now().UTC()
	c.mu.RLock()
	if !force && len(c.items) > 0 && now.Before(c.expires) {
		out := cloneOfficialSnapshots(c.items)
		c.mu.RUnlock()
		return out
	}
	hasStale := len(c.items) > 0
	var stale map[string]officialRawSnapshot
	if hasStale {
		stale = cloneOfficialSnapshots(c.items)
	}
	c.mu.RUnlock()

	if !force && hasStale {
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), ohlaoOfficialHTTPTimeout+time.Second)
			defer cancel()
			_ = c.refreshCoalesced(bgCtx)
		}()
		return stale
	}

	fetchCtx, cancel := context.WithTimeout(ctx, ohlaoOfficialColdStartWait)
	defer cancel()
	if res := c.refreshCoalesced(fetchCtx); len(res) > 0 {
		return res
	}
	if hasStale {
		return stale
	}
	return defaultUnknownOHLaoOfficialStatuses(now)
}

func (c *ohlaoOfficialStatusCache) refreshCoalesced(ctx context.Context) map[string]officialRawSnapshot {
	c.flightMu.Lock()
	if ch := c.inFlight; ch != nil {
		c.flightMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil
		}
		c.mu.RLock()
		out := cloneOfficialSnapshots(c.items)
		c.mu.RUnlock()
		return out
	}
	ch := make(chan struct{})
	c.inFlight = ch
	c.flightMu.Unlock()

	defer func() {
		c.flightMu.Lock()
		close(ch)
		c.inFlight = nil
		c.flightMu.Unlock()
	}()

	return c.refreshAll(ctx)
}

func (c *ohlaoOfficialStatusCache) refreshAll(ctx context.Context) map[string]officialRawSnapshot {
	now := time.Now().UTC()
	res := defaultUnknownOHLaoOfficialStatuses(now)
	var wg sync.WaitGroup
	var mu sync.Mutex

	fetch := func(provider string, fn func(context.Context, string) (officialRawSnapshot, error)) {
		defer wg.Done()
		rawURL := strings.TrimSpace(c.urls[provider])
		if rawURL == "" {
			return
		}
		snap, err := fn(ctx, rawURL)
		if err != nil {
			return
		}
		snap.CheckedAt = now
		mu.Lock()
		res[provider] = snap
		mu.Unlock()
	}

	wg.Add(3)
	go fetch("openai", func(ctx context.Context, u string) (officialRawSnapshot, error) {
		return c.fetchAtlassianStatuspage(ctx, u, "https://status.openai.com")
	})
	go fetch("anthropic", func(ctx context.Context, u string) (officialRawSnapshot, error) {
		return c.fetchAtlassianStatuspage(ctx, u, "https://status.anthropic.com")
	})
	go fetch("gemini", func(ctx context.Context, u string) (officialRawSnapshot, error) {
		return c.fetchGoogleCloudStatus(ctx, u, "https://status.cloud.google.com")
	})
	wg.Wait()

	c.mu.Lock()
	c.items = cloneOfficialSnapshots(res)
	c.expires = time.Now().UTC().Add(ohlaoOfficialStatusTTL)
	c.mu.Unlock()
	return res
}

func (c *ohlaoOfficialStatusCache) fetchAtlassianStatuspage(ctx context.Context, endpoint, pageURL string) (officialRawSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return officialRawSnapshot{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OHLao-Ops-Telemetry/1.6")
	resp, err := c.client.Do(req)
	if err != nil {
		return officialRawSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return officialRawSnapshot{}, fmt.Errorf("statuspage http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return officialRawSnapshot{}, err
	}
	var payload struct {
		Status struct {
			Indicator   string `json:"indicator"`
			Description string `json:"description"`
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return officialRawSnapshot{}, err
	}
	status := mapOfficialStatusIndicator(payload.Status.Indicator)
	desc := strings.TrimSpace(payload.Status.Description)
	if desc == "" {
		desc = defaultOfficialStatusDescription(status)
	}
	return officialRawSnapshot{
		Status:      status,
		Description: truncateRunes(desc, 120),
		PageURL:     pageURL,
	}, nil
}

func (c *ohlaoOfficialStatusCache) fetchGoogleCloudStatus(ctx context.Context, endpoint, pageURL string) (officialRawSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return officialRawSnapshot{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OHLao-Ops-Telemetry/1.6")
	resp, err := c.client.Do(req)
	if err != nil {
		return officialRawSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return officialRawSnapshot{}, fmt.Errorf("gcp status http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return officialRawSnapshot{}, err
	}
	var incidents []struct {
		End              *string `json:"end"`
		Severity         string  `json:"severity"`
		ServiceName      string  `json:"service_name"`
		ExternalDesc     string  `json:"external_desc"`
		AffectedProducts []struct {
			Title string `json:"title"`
		} `json:"affected_products"`
	}
	if err := json.Unmarshal(body, &incidents); err != nil {
		return officialRawSnapshot{}, err
	}
	worst := "operational"
	worstDesc := "All Vertex / Gemini Systems Operational"
	for _, inc := range incidents {
		if inc.End != nil && strings.TrimSpace(*inc.End) != "" {
			continue
		}
		if !isGoogleGeminiOfficialIncident(inc.ServiceName, inc.ExternalDesc, inc.AffectedProducts) {
			continue
		}
		sev := strings.ToLower(strings.TrimSpace(inc.Severity))
		if sev == "high" || sev == "critical" {
			worst = "major_outage"
			if strings.TrimSpace(inc.ExternalDesc) != "" {
				worstDesc = truncateRunes(inc.ExternalDesc, 96)
			} else {
				worstDesc = "Google Cloud AI / Vertex Active Outage"
			}
			break
		}
		if worst == "operational" {
			worst = "degraded"
			if strings.TrimSpace(inc.ExternalDesc) != "" {
				worstDesc = truncateRunes(inc.ExternalDesc, 96)
			} else {
				worstDesc = "Google Cloud AI / Vertex Degraded"
			}
		}
	}
	return officialRawSnapshot{
		Status:      worst,
		Description: worstDesc,
		PageURL:     pageURL,
	}, nil
}

func isGoogleGeminiOfficialIncident(serviceName, desc string, products []struct {
	Title string `json:"title"`
}) bool {
	var b strings.Builder
	b.WriteString(strings.ToLower(serviceName))
	b.WriteByte(' ')
	b.WriteString(strings.ToLower(desc))
	for _, p := range products {
		b.WriteByte(' ')
		b.WriteString(strings.ToLower(p.Title))
	}
	haystack := b.String()
	for _, kw := range []string{"gemini", "vertex", "generative", "ai platform", "ai studio", "cloud ai"} {
		if strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}

func mapOfficialStatusIndicator(indicator string) string {
	switch strings.ToLower(strings.TrimSpace(indicator)) {
	case "none", "operational":
		return "operational"
	case "minor", "maintenance", "degraded_performance":
		return "degraded"
	case "major", "critical", "major_outage", "partial_outage":
		return "major_outage"
	default:
		return "unknown"
	}
}

func defaultOfficialStatusDescription(status string) string {
	switch status {
	case "operational":
		return "All Systems Operational"
	case "degraded":
		return "Degraded Performance Reported"
	case "major_outage":
		return "Upstream Service Disruption"
	default:
		return "官方状态页暂未返回，以本站实测为准"
	}
}

func isOfficialStatusDegraded(status string) bool {
	return status == "degraded" || status == "major_outage"
}

func normalizeOfficialProvider(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "openai"), strings.Contains(s, "codex"), strings.Contains(s, "gpt"):
		return "openai"
	case strings.Contains(s, "anthropic"), strings.Contains(s, "claude"), strings.Contains(s, "kiro"):
		return "anthropic"
	case strings.Contains(s, "gemini"), strings.Contains(s, "google"), strings.Contains(s, "vertex"), strings.Contains(s, "antigravity"):
		return "gemini"
	default:
		return "other"
	}
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

func calcOHLaoTelemetryTPS(outputTokens, durationMs, ttftMs int64) float64 {
	if outputTokens <= 0 || durationMs <= 0 {
		return 0
	}
	genMs := durationMs
	if ttftMs > 0 && durationMs > ttftMs+50 {
		genMs = durationMs - ttftMs
	}
	if genMs < 50 {
		genMs = 50
	}
	tps := float64(outputTokens) * 1000.0 / float64(genMs)
	if tps > ohlaoTelemetryMaxTPS {
		tps = ohlaoTelemetryMaxTPS
	}
	return math.Round(tps*10) / 10
}

type usageLogTelemetryColumns struct {
	hasMismatch    bool
	hasServiceTier bool
	hasCacheRead   bool
	checkedAt      time.Time
}

var (
	usageColsMu    sync.RWMutex
	usageColsCache usageLogTelemetryColumns
)

func detectUsageLogsTelemetryColumns(ctx context.Context, db *sql.DB) usageLogTelemetryColumns {
	now := time.Now()
	usageColsMu.RLock()
	if !usageColsCache.checkedAt.IsZero() && now.Sub(usageColsCache.checkedAt) < ohlaoUsageColsCacheTTL {
		res := usageColsCache
		usageColsMu.RUnlock()
		return res
	}
	usageColsMu.RUnlock()

	res := usageLogTelemetryColumns{
		hasMismatch:    true,
		hasServiceTier: true,
		hasCacheRead:   true,
		checkedAt:      now,
	}
	if db == nil {
		return res
	}
	rows, err := db.QueryContext(ctx, `
		select column_name
		from information_schema.columns
		where table_schema = current_schema()
		  and table_name = 'usage_logs'
		  and column_name in ('upstream_model_mismatch', 'service_tier', 'cache_read_tokens')
	`)
	if err != nil {
		return res
	}
	defer rows.Close()
	foundAny := false
	found := map[string]bool{}
	for rows.Next() {
		var col string
		if rows.Scan(&col) == nil {
			foundAny = true
			found[strings.ToLower(strings.TrimSpace(col))] = true
		}
	}
	if foundAny {
		res.hasMismatch = found["upstream_model_mismatch"]
		res.hasServiceTier = found["service_tier"]
		res.hasCacheRead = found["cache_read_tokens"]
	}
	usageColsMu.Lock()
	usageColsCache = res
	usageColsMu.Unlock()
	return res
}

type fingerprintRawAgg struct {
	SampleCount     int64
	CheckedCount    int64
	MismatchCount   int64
	CacheHitCount   int64
	UltraFastCount  int64
	NonEmptyOutCnt  int64
	TTFTMsSum       int64
	TTFTCount       int64
	P90TTFTMs       int64
	OutputTokensSum int64
	DurationMsSum   int64
}

func mergeFingerprintRaw(a, b fingerprintRawAgg) fingerprintRawAgg {
	a.SampleCount += b.SampleCount
	a.CheckedCount += b.CheckedCount
	a.MismatchCount += b.MismatchCount
	a.CacheHitCount += b.CacheHitCount
	a.UltraFastCount += b.UltraFastCount
	a.NonEmptyOutCnt += b.NonEmptyOutCnt
	a.TTFTMsSum += b.TTFTMsSum
	a.TTFTCount += b.TTFTCount
	if b.P90TTFTMs > a.P90TTFTMs {
		a.P90TTFTMs = b.P90TTFTMs
	}
	a.OutputTokensSum += b.OutputTokensSum
	a.DurationMsSum += b.DurationMsSum
	return a
}

func finalizeOHLaoFingerprint(r fingerprintRawAgg) OHLaoVerificationFingerprint {
	out := OHLaoVerificationFingerprint{
		SampleCount:        r.SampleCount,
		CheckedCount:       r.CheckedCount,
		MismatchCount:      r.MismatchCount,
		ModelMatchRate:     100.0,
		CacheHitRate:       0,
		UltraFastRate:      0,
		StreamCompleteRate: 100.0,
		P90TTFTMs:          int(r.P90TTFTMs),
		Verified:           true,
		Status:             "idle",
		StatusLabel:        "暂无采样",
	}
	if r.SampleCount <= 0 {
		return out
	}
	if r.CheckedCount > 0 {
		out.ModelMatchRate = math.Round(float64(r.CheckedCount-r.MismatchCount)*10000.0/float64(r.CheckedCount)) / 100.0
	}
	out.CacheHitRate = math.Round(float64(r.CacheHitCount)*1000.0/float64(r.SampleCount)) / 10.0
	out.UltraFastRate = math.Round(float64(r.UltraFastCount)*1000.0/float64(r.SampleCount)) / 10.0
	out.StreamCompleteRate = math.Round(float64(r.NonEmptyOutCnt)*1000.0/float64(r.SampleCount)) / 10.0
	if r.TTFTCount > 0 {
		out.AvgTTFTMs = int(math.Round(float64(r.TTFTMsSum) / float64(r.TTFTCount)))
	}
	out.AvgTPS = calcOHLaoTelemetryTPS(r.OutputTokensSum, r.DurationMsSum, r.TTFTMsSum)

	out.Status = "verified"
	out.StatusLabel = "指纹一致"
	issues := make([]string, 0, 3)

	if r.CheckedCount >= 3 && r.MismatchCount > 0 {
		if out.ModelMatchRate < 90.0 || (r.MismatchCount >= 3 && out.ModelMatchRate < 95.0) {
			out.Verified = false
			out.Status = "mismatch"
			out.StatusLabel = "模型不一致"
			issues = append(issues, fmt.Sprintf("响应模型不一致 %d/%d (%.1f%%)", r.MismatchCount, r.CheckedCount, out.ModelMatchRate))
		} else if out.ModelMatchRate < ohlaoFingerprintVerifiedFloor {
			out.Verified = false
			out.Status = "suspect"
			out.StatusLabel = "轻微漂移"
			issues = append(issues, fmt.Sprintf("模型偶发漂移 %d/%d (%.1f%%)", r.MismatchCount, r.CheckedCount, out.ModelMatchRate))
		}
	}
	if r.SampleCount >= 10 && out.StreamCompleteRate < 92.0 {
		issues = append(issues, fmt.Sprintf("流式输出完整率偏低 (%.1f%%)", out.StreamCompleteRate))
		if out.Status == "verified" {
			out.Status = "degraded"
			out.StatusLabel = "输出截断"
		}
	}
	if r.SampleCount >= 10 && out.AvgTPS > 0 && out.AvgTPS < 12.0 {
		issues = append(issues, fmt.Sprintf("吐字速率偏慢 (%.1f tok/s)", out.AvgTPS))
		if out.Status == "verified" {
			out.Status = "degraded"
			out.StatusLabel = "速率偏慢"
		}
	}
	if r.SampleCount >= 10 && out.AvgTTFTMs > 12000 {
		issues = append(issues, fmt.Sprintf("首字延迟偏高 (%.1fs)", float64(out.AvgTTFTMs)/1000.0))
		if out.Status == "verified" {
			out.Status = "degraded"
			out.StatusLabel = "首字偏慢"
		}
	}
	if len(issues) > 0 {
		out.Issues = issues
	}
	return out
}

type ohlaoTelemetryFingerprintBundle struct {
	ByProvider       map[string]fingerprintRawAgg
	ByGroup          map[int64]OHLaoVerificationFingerprint
	ErrorsByProvider map[string]int64
}

func loadOHLaoTelemetryFingerprints(
	ctx context.Context,
	db *sql.DB,
	since, until time.Time,
) (ohlaoTelemetryFingerprintBundle, error) {
	bundle := ohlaoTelemetryFingerprintBundle{
		ByProvider:       make(map[string]fingerprintRawAgg, 4),
		ByGroup:          make(map[int64]OHLaoVerificationFingerprint, 16),
		ErrorsByProvider: make(map[string]int64, 4),
	}
	if db == nil {
		return bundle, nil
	}

	cols := detectUsageLogsTelemetryColumns(ctx, db)
	checkedExpr := "0::bigint"
	mismatchExpr := "0::bigint"
	if cols.hasMismatch {
		checkedExpr = "count(*) filter (where ul.upstream_model_mismatch is not null)"
		mismatchExpr = "count(*) filter (where ul.upstream_model_mismatch is true)"
	}
	cacheHitExpr := "0::bigint"
	if cols.hasCacheRead {
		cacheHitExpr = "count(*) filter (where coalesce(ul.cache_read_tokens, 0) > 0)"
	}
	ultraExpr := "0::bigint"
	if cols.hasServiceTier {
		ultraExpr = "count(*) filter (where lower(coalesce(ul.service_tier, '')) in ('priority', 'fast'))"
	}

	query := fmt.Sprintf(`
		select
			lower(coalesce(nullif(g.platform, ''), '')) as platform,
			coalesce(ul.group_id, 0) as group_id,
			count(*) as sample_count,
			%s as checked_count,
			%s as mismatch_count,
			%s as cache_hit_count,
			%s as ultrafast_count,
			count(*) filter (where coalesce(ul.output_tokens, 0) > 0) as non_empty_out,
			coalesce(sum(ul.first_token_ms) filter (where ul.first_token_ms is not null and ul.first_token_ms > 0), 0) as ttft_sum_ms,
			count(*) filter (where ul.first_token_ms is not null and ul.first_token_ms > 0) as ttft_count,
			coalesce(percentile_disc(0.9) within group (order by ul.first_token_ms) filter (where ul.first_token_ms is not null and ul.first_token_ms > 0), 0)::bigint as p90_ttft_ms,
			coalesce(sum(ul.output_tokens) filter (where ul.output_tokens is not null and ul.output_tokens > 0), 0) as output_tokens_sum,
			coalesce(sum(ul.duration_ms) filter (where ul.duration_ms is not null and ul.duration_ms > 0), 0) as duration_sum_ms
		from usage_logs ul
		left join groups g on g.id = ul.group_id
		where ul.created_at >= $1::timestamptz
		  and ul.created_at < $2::timestamptz
		group by 1, 2
	`, checkedExpr, mismatchExpr, cacheHitExpr, ultraExpr)

	rows, err := db.QueryContext(ctx, query, since, until)
	if err != nil {
		return bundle, err
	}
	defer rows.Close()

	groupRaw := make(map[int64]fingerprintRawAgg, 16)
	for rows.Next() {
		var rawPlatform string
		var gid int64
		var raw fingerprintRawAgg
		if scanErr := rows.Scan(
			&rawPlatform, &gid,
			&raw.SampleCount, &raw.CheckedCount, &raw.MismatchCount,
			&raw.CacheHitCount, &raw.UltraFastCount, &raw.NonEmptyOutCnt,
			&raw.TTFTMsSum, &raw.TTFTCount, &raw.P90TTFTMs,
			&raw.OutputTokensSum, &raw.DurationMsSum,
		); scanErr != nil {
			continue
		}
		prov := normalizeOfficialProvider(rawPlatform)
		bundle.ByProvider[prov] = mergeFingerprintRaw(bundle.ByProvider[prov], raw)
		if gid > 0 {
			groupRaw[gid] = mergeFingerprintRaw(groupRaw[gid], raw)
		}
	}
	if err := rows.Err(); err != nil {
		return bundle, err
	}

	// Best-effort load recent effective error counts per provider for official status comparison.
	errRows, errQ := db.QueryContext(ctx, `
		select
			lower(coalesce(g.platform, '')) as platform,
			count(*) as err_cnt
		from ops_error_logs e
		left join groups g on g.id = e.group_id
		where e.created_at >= $1::timestamptz
		  and e.created_at < $2::timestamptz
		  and coalesce(e.error_owner, '') <> 'client'
		group by 1
	`, since, until)
	if errQ == nil && errRows != nil {
		for errRows.Next() {
			var plat string
			var cnt int64
			if errRows.Scan(&plat, &cnt) == nil {
				p := normalizeOfficialProvider(plat)
				bundle.ErrorsByProvider[p] += cnt
			}
		}
		errRows.Close()
	}

	for gid, raw := range groupRaw {
		bundle.ByGroup[gid] = finalizeOHLaoFingerprint(raw)
	}
	return bundle, nil
}

func buildOfficialProviderComparisons(
	officialMap map[string]officialRawSnapshot,
	bundle ohlaoTelemetryFingerprintBundle,
	now time.Time,
) ([]OHLaoOfficialProviderStatus, []string) {
	specs := []struct {
		key  string
		name string
	}{
		{"openai", "OpenAI"},
		{"anthropic", "Anthropic"},
		{"gemini", "Google (Gemini)"},
	}
	defaults := defaultUnknownOHLaoOfficialStatuses(now)
	items := make([]OHLaoOfficialProviderStatus, 0, len(specs))
	guardVendors := make([]string, 0, len(specs))

	for _, sp := range specs {
		off, ok := officialMap[sp.key]
		if !ok || off.Status == "" {
			off = defaults[sp.key]
		}
		raw := bundle.ByProvider[sp.key]
		errCnt := bundle.ErrorsByProvider[sp.key]
		totalReq := raw.SampleCount + errCnt

		successRate := 100.0
		localStatus := "idle"
		if totalReq > 0 {
			successRate = math.Round(float64(raw.SampleCount)*1000.0/float64(totalReq)) / 10.0
			switch {
			case successRate >= 97.5:
				localStatus = "healthy"
			case successRate >= 90.0:
				localStatus = "degraded"
			default:
				localStatus = "outage"
			}
		}

		fp := finalizeOHLaoFingerprint(raw)
		verdict, label, detail := computeOfficialComparisonVerdict(sp.name, off.Status, localStatus, successRate, totalReq)
		guardActive := isOfficialStatusDegraded(off.Status)
		if guardActive {
			guardVendors = append(guardVendors, sp.key)
		}

		items = append(items, OHLaoOfficialProviderStatus{
			Provider:             sp.key,
			DisplayName:          sp.name,
			OfficialStatus:       off.Status,
			OfficialDescription:  off.Description,
			OfficialPageURL:      off.PageURL,
			OfficialCheckedAt:    off.CheckedAt.UTC().Format(time.RFC3339),
			LocalStatus:          localStatus,
			LocalSuccessRate:     successRate,
			AvgTTFTMs:            fp.AvgTTFTMs,
			AvgTPS:               fp.AvgTPS,
			CacheHitRate:         fp.CacheHitRate,
			SampleCount:          totalReq,
			ErrorCount:           errCnt,
			Verdict:              verdict,
			VerdictLabel:         label,
			VerdictDetail:        detail,
			AutopilotGuardActive: guardActive,
		})
	}
	return items, guardVendors
}

func computeOfficialComparisonVerdict(displayName, officialStatus, localStatus string, successRate float64, totalReq int64) (verdict, label, detail string) {
	officialBad := isOfficialStatusDegraded(officialStatus)
	localGood := localStatus == "healthy" || localStatus == "idle"
	if officialBad {
		if localGood {
			return "official_issue_routed",
				"官方异常 · 本站稳定",
				fmt.Sprintf("%s 官方状态页报告异常，本站多池可用率 %.1f%%；Autopilot 已开启官方故障防误杀保护。", displayName, successRate)
		}
		return "official_issue_impacted",
			"官方故障波及",
			fmt.Sprintf("%s 官方故障影响中（本站可用率 %.1f%%）；Autopilot 已暂停纯波动类误杀，仅保留成本与失效止损。", displayName, successRate)
	}
	if totalReq == 0 && localStatus == "idle" {
		return "idle", "暂无采样", fmt.Sprintf("%s 官方正常，当前窗口内暂无调用采样。", displayName)
	}
	if localStatus == "degraded" || localStatus == "outage" {
		return "local_degraded",
			"本站上游异常",
			fmt.Sprintf("%s 官方状态正常，但本站可用率仅 %.1f%%，请优先排查本侧上游 Key 与线路。", displayName, successRate)
	}
	return "both_healthy", "双轨正常", fmt.Sprintf("%s 官方与本站网关均运行平稳（可用率 %.1f%%）。", displayName, successRate)
}

var ohlaoOfficialTelemetryCache = newBoundedTTLCache[OHLaoOfficialTelemetryOverview](ohlaoTelemetrySnapshotTTL, 8, nil)

func loadOHLaoOfficialTelemetryOverview(ctx context.Context, windowRaw string, force bool) (OHLaoOfficialTelemetryOverview, error) {
	spec, _ := parseOHLaoGroupStatusWindow(windowRaw)
	if strings.TrimSpace(windowRaw) == "" {
		spec = ohlaoGroupStatusWindowSpec{
			Key:            "1h",
			Duration:       1 * time.Hour,
			BucketDuration: 3 * time.Minute,
			BucketCount:    20,
		}
	}
	if !force {
		if cached, ok := ohlaoOfficialTelemetryCache.get(spec.Key); ok {
			return cached, nil
		}
	}

	now := time.Now().UTC()
	since := now.Add(-spec.Duration)

	officialMap := defaultOHLaoOfficialCache.Get(ctx, force)

	var bundle ohlaoTelemetryFingerprintBundle
	if db, err := openOHLaoRuntimeDBFn(ctx); err == nil && db != nil {
		if loaded, lErr := loadOHLaoTelemetryFingerprints(ctx, db, since, now); lErr == nil {
			bundle = loaded
		}
	}
	if bundle.ByGroup == nil {
		bundle.ByGroup = map[int64]OHLaoVerificationFingerprint{}
	}

	comparisons, guardVendors := buildOfficialProviderComparisons(officialMap, bundle, now)
	overview := OHLaoOfficialTelemetryOverview{
		WindowKey:          spec.Key,
		WindowMinutes:      int(spec.Duration.Minutes()),
		OfficialStatus:     comparisons,
		GuardActiveVendors: guardVendors,
		ByGroup:            bundle.ByGroup,
		GeneratedAt:        now,
	}
	ohlaoOfficialTelemetryCache.set(spec.Key, overview)
	return overview, nil
}

func ohlaoGetOfficialTelemetry(c *gin.Context, _ *Deps) {
	force := isRuntimeForceRefresh(c)
	windowRaw := strings.TrimSpace(c.Query("window"))
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()

	overview, err := loadOHLaoOfficialTelemetryOverview(ctx, windowRaw, force)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"data": overview})
}
