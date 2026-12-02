package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

const ohlaoRealPricingCacheTTL = 15 * time.Second

type ohlaoRealPricingExchangeRates struct {
	DefaultQuotaCNYRate float64 `json:"default_quota_cny_rate"`
	LocalQuotaCNYRate   float64 `json:"local_quota_cny_rate"`
	OfficialUSDCNYRate  float64 `json:"official_usd_cny_rate"`
	UsingCustomPreview  bool    `json:"using_custom_preview"`
}

type ohlaoRealPricingSummary struct {
	TotalCapturedUpstreamQuota float64  `json:"total_captured_upstream_quota"`
	TotalRealCostCNY           float64  `json:"total_real_cost_cny"`
	TotalOfficialCostUSD       float64  `json:"total_official_cost_usd"`
	TotalCustomerBilledQuota   float64  `json:"total_customer_billed_quota"`
	TotalCustomerBilledCNY     float64  `json:"total_customer_billed_cny"`
	TotalProfitCNY             float64  `json:"total_profit_cny"`
	ProfitRate                 *float64 `json:"profit_rate,omitempty"`
	AvgCNYPerOfficialUSD       *float64 `json:"avg_cny_per_official_usd,omitempty"`
	AvgOfficialDiscountRatio   *float64 `json:"avg_official_discount_ratio,omitempty"`
	RealCaptureChannels        int      `json:"real_capture_channels"`
	NominalFallbackChannels    int      `json:"nominal_fallback_channels"`
	DriftAlertChannels         int      `json:"drift_alert_channels"`
	ModelRowCount              int      `json:"model_row_count"`
}

type ohlaoRealChannelPricingSummary struct {
	ChannelID             uint     `json:"channel_id"`
	ChannelName           string   `json:"channel_name"`
	ChannelType           string   `json:"channel_type"`
	QuotaCNYRateCustom    *float64 `json:"quota_cny_rate_custom,omitempty"`
	BaseQuotaCNYRate      float64  `json:"base_quota_cny_rate"`
	DiscountRate          float64  `json:"discount_rate"`
	EffectiveQuotaCNYRate float64  `json:"effective_quota_cny_rate"`
	CapturedUpstreamQuota float64  `json:"captured_upstream_quota"`
	RealCostCNY           float64  `json:"real_cost_cny"`
	OfficialCostUSD       float64  `json:"official_cost_usd"`
	CustomerBilledQuota   float64  `json:"customer_billed_quota"`
	CustomerBilledCNY     float64  `json:"customer_billed_cny"`
	ProfitCNY             float64  `json:"profit_cny"`
	ProfitRate            *float64 `json:"profit_rate,omitempty"`
	NominalUpstreamRatio  *float64 `json:"nominal_upstream_ratio,omitempty"`
	RealUpstreamRatio     *float64 `json:"real_upstream_ratio,omitempty"`
	RatioDriftPct         *float64 `json:"ratio_drift_pct,omitempty"`
	CNYPerOfficialUSD     *float64 `json:"cny_per_official_usd,omitempty"`
	OfficialDiscountRatio *float64 `json:"official_discount_ratio,omitempty"`
	PricingSource         string   `json:"pricing_source"`
	CostSource            string   `json:"cost_source,omitempty"`
	CoverageIncomplete    bool     `json:"coverage_incomplete"`
	Requests              int64    `json:"requests"`
	TotalTokens           int64    `json:"total_tokens"`
}

type ohlaoRealModelPricingRow struct {
	ChannelID              uint     `json:"channel_id"`
	ChannelName            string   `json:"channel_name"`
	ChannelType            string   `json:"channel_type"`
	ModelName              string   `json:"model_name"`
	PricingSource          string   `json:"pricing_source"`
	EffectiveQuotaCNYRate  float64  `json:"effective_quota_cny_rate"`
	NominalUpstreamRatio   *float64 `json:"nominal_upstream_ratio,omitempty"`
	RealUpstreamRatio      *float64 `json:"real_upstream_ratio,omitempty"`
	RatioDriftPct          *float64 `json:"ratio_drift_pct,omitempty"`
	OfficialInputUSDPer1M  *float64 `json:"official_input_usd_per_1m,omitempty"`
	OfficialOutputUSDPer1M *float64 `json:"official_output_usd_per_1m,omitempty"`
	RealInputCNYPer1M      *float64 `json:"real_input_cny_per_1m,omitempty"`
	RealOutputCNYPer1M     *float64 `json:"real_output_cny_per_1m,omitempty"`
	RealInputUSDPer1M      *float64 `json:"real_input_usd_per_1m,omitempty"`
	RealOutputUSDPer1M     *float64 `json:"real_output_usd_per_1m,omitempty"`
	OfficialDiscountRatio  *float64 `json:"official_discount_ratio,omitempty"`
	BlendedCNYPer1M        *float64 `json:"blended_cny_per_1m,omitempty"`
	Requests               int64    `json:"requests"`
	InputTokens            int64    `json:"input_tokens"`
	OutputTokens           int64    `json:"output_tokens"`
	CacheReadTokens        int64    `json:"cache_read_tokens"`
	CacheCreateTokens      int64    `json:"cache_create_tokens"`
	TotalTokens            int64    `json:"total_tokens"`
	AllocatedUpstreamQuota float64  `json:"allocated_upstream_quota"`
	RealCostCNY            float64  `json:"real_cost_cny"`
	OfficialTotalCostUSD   float64  `json:"official_total_cost_usd"`
	CustomerBilledCNY      float64  `json:"customer_billed_cny"`
	ProfitCNY              float64  `json:"profit_cny"`
	ProfitRate             *float64 `json:"profit_rate,omitempty"`
}

type ohlaoRealModelPricingSnapshot struct {
	RangeKey        string                           `json:"range_key"`
	RangeLabel      string                           `json:"range_label"`
	RangeStart      string                           `json:"range_start"`
	RangeEnd        string                           `json:"range_end"`
	GeneratedAt     time.Time                        `json:"generated_at"`
	Sub2APIConnected bool                            `json:"sub2api_connected"`
	Sub2APIError    string                           `json:"sub2api_error,omitempty"`
	ExchangeRates   ohlaoRealPricingExchangeRates    `json:"exchange_rates"`
	Summary         ohlaoRealPricingSummary          `json:"summary"`
	Channels        []ohlaoRealChannelPricingSummary `json:"channels"`
	Models          []ohlaoRealModelPricingRow       `json:"models"`
}

type ohlaoChannelModelUsageAgg struct {
	ChannelID            uint
	ModelName            string
	Requests             int64
	InputTokens          int64
	OutputTokens         int64
	CacheReadTokens      int64
	CacheCreateTokens    int64
	OfficialInputUSD     float64
	OfficialOutputUSD    float64
	OfficialCacheUSD     float64
	OfficialTotalCostUSD float64
	CustomerBilledQuota  float64
}

type ohlaoRealPricingCacheEntry struct {
	snapshot ohlaoRealModelPricingSnapshot
	cachedAt time.Time
}

type ohlaoRealPricingFlight struct {
	wg       sync.WaitGroup
	snapshot ohlaoRealModelPricingSnapshot
	err      error
}

var (
	ohlaoRealPricingCacheMu           sync.Mutex
	ohlaoRealPricingCache             = map[string]ohlaoRealPricingCacheEntry{}
	ohlaoRealPricingFlightsMu         sync.Mutex
	ohlaoRealPricingFlights           = map[string]*ohlaoRealPricingFlight{}
	buildOHLaoRealModelPricingSnapshotFn = buildOHLaoRealModelPricingSnapshot
)

func clearOHLaoRealPricingCache() {
	ohlaoRealPricingCacheMu.Lock()
	ohlaoRealPricingCache = map[string]ohlaoRealPricingCacheEntry{}
	ohlaoRealPricingCacheMu.Unlock()
}

type officialModelBasePriceEntry struct {
	pattern   string
	inputUSD  float64
	outputUSD float64
}

var officialModelBasePriceCatalog = []officialModelBasePriceEntry{
	{pattern: "claude-opus-4-6", inputUSD: 5.0, outputUSD: 25.0},
	{pattern: "claude-opus-4-5", inputUSD: 5.0, outputUSD: 25.0},
	{pattern: "claude-opus-4-1", inputUSD: 15.0, outputUSD: 75.0},
	{pattern: "claude-opus-4", inputUSD: 15.0, outputUSD: 75.0},
	{pattern: "claude-sonnet-4-6", inputUSD: 3.0, outputUSD: 15.0},
	{pattern: "claude-sonnet-4-5", inputUSD: 3.0, outputUSD: 15.0},
	{pattern: "claude-sonnet-4", inputUSD: 3.0, outputUSD: 15.0},
	{pattern: "claude-3-7-sonnet", inputUSD: 3.0, outputUSD: 15.0},
	{pattern: "claude-3-5-sonnet", inputUSD: 3.0, outputUSD: 15.0},
	{pattern: "claude-haiku-4-5", inputUSD: 1.0, outputUSD: 5.0},
	{pattern: "claude-3-5-haiku", inputUSD: 0.8, outputUSD: 4.0},
	{pattern: "gpt-5-mini", inputUSD: 0.25, outputUSD: 2.0},
	{pattern: "gpt-5-nano", inputUSD: 0.05, outputUSD: 0.4},
	{pattern: "gpt-5", inputUSD: 1.25, outputUSD: 10.0},
	{pattern: "gpt-4o-mini", inputUSD: 0.15, outputUSD: 0.6},
	{pattern: "gpt-4o", inputUSD: 2.5, outputUSD: 10.0},
	{pattern: "gpt-4.1-mini", inputUSD: 0.4, outputUSD: 1.6},
	{pattern: "gpt-4.1-nano", inputUSD: 0.1, outputUSD: 0.4},
	{pattern: "gpt-4.1", inputUSD: 2.0, outputUSD: 8.0},
	{pattern: "o4-mini", inputUSD: 1.1, outputUSD: 4.4},
	{pattern: "o3-mini", inputUSD: 1.1, outputUSD: 4.4},
	{pattern: "o3", inputUSD: 2.0, outputUSD: 8.0},
	{pattern: "gemini-2.5-pro", inputUSD: 1.25, outputUSD: 10.0},
	{pattern: "gemini-2.5-flash-lite", inputUSD: 0.1, outputUSD: 0.4},
	{pattern: "gemini-2.5-flash", inputUSD: 0.3, outputUSD: 2.5},
	{pattern: "deepseek-reasoner", inputUSD: 0.55, outputUSD: 2.19},
	{pattern: "deepseek-r1", inputUSD: 0.55, outputUSD: 2.19},
	{pattern: "deepseek-chat", inputUSD: 0.27, outputUSD: 1.1},
	{pattern: "deepseek-v3", inputUSD: 0.27, outputUSD: 1.1},
}

var representativeFallbackModels = []string{
	"claude-sonnet-4-5",
	"claude-opus-4-6",
	"gpt-5",
	"gemini-2.5-pro",
	"deepseek-chat",
	"deepseek-reasoner",
}

func ohlaoOfficialModelBasePrice(modelName string) (inputUSDPer1M, outputUSDPer1M float64, ok bool) {
	normalized := strings.ToLower(strings.TrimSpace(modelName))
	if normalized == "" {
		return 0, 0, false
	}
	if slash := strings.LastIndex(normalized, "/"); slash >= 0 && slash+1 < len(normalized) {
		normalized = normalized[slash+1:]
	}
	for _, entry := range officialModelBasePriceCatalog {
		if strings.Contains(normalized, entry.pattern) {
			return entry.inputUSD, entry.outputUSD, true
		}
	}
	return 0, 0, false
}

func roundPricing6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1_000_000) / 1_000_000
}

func floatPtr6(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	rounded := roundPricing6(v)
	return &rounded
}

func parseOptionalFloatQuery(c *gin.Context, key string) (float64, bool, error) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, false, nil
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
		return 0, false, fmt.Errorf("invalid %s", key)
	}
	return parsed, true, nil
}

func ohlaoRealModelPricing(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}

	billingRange := ohlaoBillingRangeFromQuery(c)
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	force := ohlaoRateMonitorForceRefresh(c)

	defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
	usingCustomPreview := false

	if overrideDefault, ok, err := parseOptionalFloatQuery(c, "default_quota_cny"); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	} else if ok {
		defaultQuotaCNY = config.NormalizeQuotaCNYRate(overrideDefault, defaultQuotaCNY)
		usingCustomPreview = true
	}
	if overrideLocal, ok, err := parseOptionalFloatQuery(c, "local_quota_cny"); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	} else if ok {
		localQuotaCNY = config.NormalizeQuotaCNYRate(overrideLocal, localQuotaCNY)
		usingCustomPreview = true
	}
	if overrideUSD, ok, err := parseOptionalFloatQuery(c, "official_usd_cny"); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	} else if ok {
		officialUSDCNY = config.NormalizeOfficialUSDCNYRate(overrideUSD)
		usingCustomPreview = true
	}

	rates := ohlaoRealPricingExchangeRates{
		DefaultQuotaCNYRate: defaultQuotaCNY,
		LocalQuotaCNYRate:   localQuotaCNY,
		OfficialUSDCNYRate:  officialUSDCNY,
		UsingCustomPreview:  usingCustomPreview,
	}

	channelKey := ohlaoRateMonitorChannelKey(channelIDs)
	cacheKey := fmt.Sprintf("real-pricing:%s:%s:%s:%s", billingRange.Key, billingRange.StartLabel, billingRange.EndLabel, channelKey)

	if !force && !usingCustomPreview {
		ohlaoRealPricingCacheMu.Lock()
		entry, ok := ohlaoRealPricingCache[cacheKey]
		ohlaoRealPricingCacheMu.Unlock()
		if ok && time.Since(entry.cachedAt) < ohlaoRealPricingCacheTTL {
			c.JSON(http.StatusOK, gin.H{"data": entry.snapshot})
			return
		}
	}

	if !force && !usingCustomPreview {
		ohlaoRealPricingFlightsMu.Lock()
		if fl, ok := ohlaoRealPricingFlights[cacheKey]; ok {
			ohlaoRealPricingFlightsMu.Unlock()
			doneCh := make(chan struct{})
			go func() {
				fl.wg.Wait()
				close(doneCh)
			}()
			select {
			case <-doneCh:
				if fl.err != nil {
					fail(c, http.StatusInternalServerError, fl.err)
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": fl.snapshot})
				return
			case <-c.Request.Context().Done():
				c.AbortWithStatus(499)
				return
			}
		}
		fl := &ohlaoRealPricingFlight{}
		fl.wg.Add(1)
		ohlaoRealPricingFlights[cacheKey] = fl
		ohlaoRealPricingFlightsMu.Unlock()

		var (
			snapshot ohlaoRealModelPricingSnapshot
			err      error
		)
		func() {
			defer func() {
				if r := recover(); r != nil {
					fl.err = fmt.Errorf("real pricing panic: %v", r)
				} else {
					fl.snapshot = snapshot
					fl.err = err
				}
				ohlaoRealPricingFlightsMu.Lock()
				delete(ohlaoRealPricingFlights, cacheKey)
				ohlaoRealPricingFlightsMu.Unlock()
				fl.wg.Done()
				if fl.err != nil && err == nil {
					panic(fl.err)
				}
			}()
			ctx, cancel := detachedContextWithTimeout(c, 15*time.Second)
			defer cancel()
			snapshot, err = buildOHLaoRealModelPricingSnapshotFn(ctx, d, billingRange, channelIDs, rates, false)
		}()

		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		storeOHLaoRealPricingCache(cacheKey, snapshot)
		c.JSON(http.StatusOK, gin.H{"data": snapshot})
		return
	}

	timeout := 15 * time.Second
	if force {
		timeout = 30 * time.Second
	}
	ctx, cancel := contextWithTimeout(c, timeout)
	defer cancel()

	snapshot, err := buildOHLaoRealModelPricingSnapshotFn(ctx, d, billingRange, channelIDs, rates, force)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if !usingCustomPreview {
		storeOHLaoRealPricingCache(cacheKey, snapshot)
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func storeOHLaoRealPricingCache(cacheKey string, snapshot ohlaoRealModelPricingSnapshot) {
	ohlaoRealPricingCacheMu.Lock()
	if len(ohlaoRealPricingCache) >= 32 {
		now := time.Now()
		for k, v := range ohlaoRealPricingCache {
			if now.Sub(v.cachedAt) >= ohlaoRealPricingCacheTTL || len(ohlaoRealPricingCache) >= 32 {
				delete(ohlaoRealPricingCache, k)
			}
		}
	}
	ohlaoRealPricingCache[cacheKey] = ohlaoRealPricingCacheEntry{
		snapshot: snapshot,
		cachedAt: time.Now(),
	}
	ohlaoRealPricingCacheMu.Unlock()
}

func buildOHLaoRealModelPricingSnapshot(
	ctx context.Context,
	d *Deps,
	billingRange ohlaoBillingRange,
	channelIDs map[uint]bool,
	rates ohlaoRealPricingExchangeRates,
	forceSync bool,
) (ohlaoRealModelPricingSnapshot, error) {
	allChannels, err := d.Channels.List()
	if err != nil {
		return ohlaoRealModelPricingSnapshot{}, err
	}

	channels := make([]storage.Channel, 0, len(allChannels))
	for _, ch := range allChannels {
		if len(channelIDs) > 0 && !channelIDs[ch.ID] {
			continue
		}
		channels = append(channels, ch)
	}

	nominalRatios := loadFallbackNominalChannelRatios(d, channels)
	if forceSync && billingRange.Key != "total" {
		monitored := make([]storage.Channel, 0, len(channels))
		for _, ch := range channels {
			if ch.MonitorEnabled {
				monitored = append(monitored, ch)
			}
		}
		if len(monitored) > 0 {
			_, _ = syncOHLaoChannelCostHistory(ctx, d, billingRange, monitored, channelIDs)
		}
	}

	channelCosts, err := loadOHLaoChannelCostsForBusiness(ctx, d, billingRange, channels, channelIDs)
	if err != nil {
		channelCosts = map[uint]ohlaoChannelCostResult{}
	}

	sub2DB, sub2Err := openSub2DB(ctx)
	if sub2Err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(
			billingRange,
			rates,
			channels,
			channelCosts,
			nominalRatios,
			nil,
		)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = sub2Err.Error()
		return snap, nil
	}

	accounts, err := loadOHLaoAccountKeyBaselines(ctx, sub2DB)
	if err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(
			billingRange,
			rates,
			channels,
			channelCosts,
			nominalRatios,
			nil,
		)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = err.Error()
		return snap, nil
	}

	var rateItems []ohlaoRateMonitorItem
	if d.ChannelSvc != nil {
		rateItems, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, channelIDs)
		for _, item := range rateItems {
			if item.Matched && item.UpstreamRatio != nil && *item.UpstreamRatio > 0 {
				if _, exists := nominalRatios[item.ChannelID]; !exists || item.Schedulable {
					nominalRatios[item.ChannelID] = *item.UpstreamRatio
				}
			}
		}
	}

	accountMeta := scopedRateMonitorAccountMetaFromItems(rateItems, channels, accounts, channelIDs)
	applyManualChannelAttributionsToMeta(ctx, d, accountMeta, channels, accounts, channelIDs)

	accountIDs := sortedRateMonitorAccountIDs(accountMeta)
	modelUsages, err := loadOHLaoChannelModelUsages(ctx, sub2DB, accountMeta, accountIDs, billingRange)
	if err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(
			billingRange,
			rates,
			channels,
			channelCosts,
			nominalRatios,
			nil,
		)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = err.Error()
		return snap, nil
	}

	snap := computeOHLaoRealModelPricingSnapshot(
		billingRange,
		rates,
		channels,
		channelCosts,
		nominalRatios,
		modelUsages,
	)
	snap.Sub2APIConnected = true
	return snap, nil
}

func loadFallbackNominalChannelRatios(d *Deps, channels []storage.Channel) map[uint]float64 {
	ratios := map[uint]float64{}
	if d == nil || d.Rates == nil {
		return ratios
	}
	channelSet := make(map[uint]bool, len(channels))
	for _, ch := range channels {
		channelSet[ch.ID] = true
	}
	allRates, err := d.Rates.List()
	if err != nil {
		return ratios
	}
	for _, snap := range allRates {
		if !channelSet[snap.ChannelID] || snap.Ratio <= 0 {
			continue
		}
		if cur, ok := ratios[snap.ChannelID]; !ok || snap.Ratio < cur {
			ratios[snap.ChannelID] = snap.Ratio
		}
	}
	return ratios
}

func applyManualChannelAttributionsToMeta(
	ctx context.Context,
	d *Deps,
	accountMeta map[int64]ohlaoBusinessAccountMeta,
	channels []storage.Channel,
	accounts []ohlaoAccountKeyBaseline,
	channelIDs map[uint]bool,
) {
	if d == nil || d.DB == nil {
		return
	}
	var attrs []storage.OHLaoBusinessAttribution
	if err := d.DB.WithContext(ctx).Where("attribution_kind = ? AND channel_id IS NOT NULL", "channel").Find(&attrs).Error; err != nil {
		return
	}
	if len(attrs) == 0 {
		return
	}
	channelByID := make(map[uint]storage.Channel, len(channels))
	for _, ch := range channels {
		channelByID[ch.ID] = ch
	}
	accountByID := make(map[int64]ohlaoAccountKeyBaseline, len(accounts))
	for _, acc := range accounts {
		accountByID[acc.ID] = acc
	}
	for _, attr := range attrs {
		if attr.ChannelID == nil || attr.AccountID <= 0 {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[*attr.ChannelID] {
			continue
		}
		ch, ok := channelByID[*attr.ChannelID]
		if !ok {
			continue
		}
		acc := accountByID[attr.AccountID]
		if acc.ID == 0 {
			acc = ohlaoAccountKeyBaseline{
				ID:      attr.AccountID,
				Name:    attr.AccountName,
				BaseURL: attr.BaseURL,
			}
		}
		accountMeta[attr.AccountID] = ohlaoBusinessAccountMeta{
			ChannelID:   ch.ID,
			ChannelName: ch.Name,
			ChannelType: string(ch.Type),
			Account:     acc,
		}
	}
}

func loadOHLaoChannelModelUsages(
	ctx context.Context,
	db *sql.DB,
	meta map[int64]ohlaoBusinessAccountMeta,
	accountIDs []int64,
	r ohlaoBillingRange,
) ([]ohlaoChannelModelUsageAgg, error) {
	if db == nil || len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT
			l.account_id,
			COALESCE(NULLIF(BTRIM(l.requested_model), ''), NULLIF(BTRIM(l.upstream_model), ''), NULLIF(BTRIM(l.model), ''), 'unknown') AS model_name,
			COUNT(*) AS requests,
			COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
			COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
			COALESCE(SUM(l.cache_read_tokens), 0) AS cache_read_tokens,
			COALESCE(SUM(COALESCE(l.cache_creation_tokens, 0) + COALESCE(l.cache_creation_5m_tokens, 0) + COALESCE(l.cache_creation_1h_tokens, 0)), 0) AS cache_create_tokens,
			COALESCE(SUM(l.input_cost), 0)::double precision AS official_input_cost_usd,
			COALESCE(SUM(l.output_cost), 0)::double precision AS official_output_cost_usd,
			COALESCE(SUM(COALESCE(l.cache_creation_cost, 0) + COALESCE(l.cache_read_cost, 0)), 0)::double precision AS official_cache_cost_usd,
			COALESCE(SUM(l.total_cost), 0)::double precision AS official_total_cost_usd,
			COALESCE(SUM(l.actual_cost), 0)::double precision AS customer_billed_quota
		FROM usage_logs l
		WHERE l.account_id = ANY($1)
		  AND l.created_at >= $2
		  AND l.created_at < $3
		GROUP BY l.account_id, 2
	`, pq.Array(accountIDs), r.Start, r.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type chanModelKey struct {
		channelID uint
		modelName string
	}
	grouped := map[chanModelKey]*ohlaoChannelModelUsageAgg{}

	for rows.Next() {
		var accountID int64
		var modelName string
		var reqs int64
		var inTok, outTok, cacheReadTok, cacheCreateTok int64
		var inUSD, outUSD, cacheUSD, totalUSD, billedQuota float64
		if err := rows.Scan(
			&accountID,
			&modelName,
			&reqs,
			&inTok,
			&outTok,
			&cacheReadTok,
			&cacheCreateTok,
			&inUSD,
			&outUSD,
			&cacheUSD,
			&totalUSD,
			&billedQuota,
		); err != nil {
			return nil, err
		}
		m, ok := meta[accountID]
		if !ok || m.ChannelID == 0 {
			continue
		}
		k := chanModelKey{channelID: m.ChannelID, modelName: modelName}
		agg := grouped[k]
		if agg == nil {
			agg = &ohlaoChannelModelUsageAgg{
				ChannelID: m.ChannelID,
				ModelName: modelName,
			}
			grouped[k] = agg
		}
		agg.Requests += reqs
		agg.InputTokens += inTok
		agg.OutputTokens += outTok
		agg.CacheReadTokens += cacheReadTok
		agg.CacheCreateTokens += cacheCreateTok
		agg.OfficialInputUSD += inUSD
		agg.OfficialOutputUSD += outUSD
		agg.OfficialCacheUSD += cacheUSD
		agg.OfficialTotalCostUSD += totalUSD
		agg.CustomerBilledQuota += billedQuota
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]ohlaoChannelModelUsageAgg, 0, len(grouped))
	for _, agg := range grouped {
		out = append(out, *agg)
	}
	return out, nil
}

func computeOHLaoRealModelPricingSnapshot(
	billingRange ohlaoBillingRange,
	rates ohlaoRealPricingExchangeRates,
	channels []storage.Channel,
	channelCosts map[uint]ohlaoChannelCostResult,
	nominalRatios map[uint]float64,
	modelUsages []ohlaoChannelModelUsageAgg,
) ohlaoRealModelPricingSnapshot {
	snap := ohlaoRealModelPricingSnapshot{
		RangeKey:      billingRange.Key,
		RangeLabel:    billingRange.Label,
		RangeStart:    billingRange.StartLabel,
		RangeEnd:      billingRange.EndLabel,
		GeneratedAt:   time.Now(),
		ExchangeRates: rates,
		Channels:      []ohlaoRealChannelPricingSummary{},
		Models:        []ohlaoRealModelPricingRow{},
	}

	usagesByChannel := map[uint][]ohlaoChannelModelUsageAgg{}
	for _, usage := range modelUsages {
		usagesByChannel[usage.ChannelID] = append(usagesByChannel[usage.ChannelID], usage)
	}

	channelSummaries := make([]ohlaoRealChannelPricingSummary, 0, len(channels))
	modelRows := []ohlaoRealModelPricingRow{}

	var totalCapturedQuota float64
	var totalRealCostCNY float64
	var totalOfficialUSD float64
	var totalBilledQuota float64
	var totalBilledCNY float64
	var realCaptureChannels int
	var nominalFallbackChannels int
	var driftAlertChannels int

	for _, ch := range channels {
		baseQuotaCNY := effectiveChannelBaseQuotaCNYRate(ch, rates.DefaultQuotaCNYRate)
		discountRate := effectiveChannelDiscountRate(ch.DiscountRate)
		effectiveQuotaCNY := effectiveChannelQuotaCNYRate(ch, rates.DefaultQuotaCNYRate)

		costResult := channelCosts[ch.ID]
		capturedQuota := math.Max(0, costResult.Cost)

		usages := usagesByChannel[ch.ID]
		var chanOfficialUSD float64
		var chanBilledQuota float64
		var chanRequests int64
		var chanTotalTokens int64
		for _, u := range usages {
			chanOfficialUSD += math.Max(0, u.OfficialTotalCostUSD)
			chanBilledQuota += math.Max(0, u.CustomerBilledQuota)
			chanRequests += u.Requests
			chanTotalTokens += u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheCreateTokens
		}

		var nominalPtr *float64
		if nr, ok := nominalRatios[ch.ID]; ok && nr > 0 {
			nominalPtr = floatPtr6(nr)
		}

		var realRatioPtr *float64
		var driftPctPtr *float64
		var cnyPerOfficialPtr *float64
		var officialDiscountPtr *float64

		pricingSource := "nominal_fallback"
		effectiveRatioForModels := 0.0
		if capturedQuota > 0 && chanOfficialUSD > 0 {
			pricingSource = "real_capture"
			realRatio := capturedQuota / chanOfficialUSD
			effectiveRatioForModels = realRatio
			realRatioPtr = floatPtr6(realRatio)
			cnyPerOfficial := realRatio * effectiveQuotaCNY
			cnyPerOfficialPtr = floatPtr6(cnyPerOfficial)
			if rates.OfficialUSDCNYRate > 0 {
				officialDiscountPtr = floatPtr6(cnyPerOfficial / rates.OfficialUSDCNYRate)
			}
			if nominalPtr != nil && *nominalPtr > 0 {
				drift := ((realRatio - *nominalPtr) / *nominalPtr) * 100
				driftRounded := math.Round(drift*100) / 100
				driftPctPtr = &driftRounded
				if driftRounded > 15 {
					driftAlertChannels++
				}
			}
			realCaptureChannels++
		} else if nominalPtr != nil && *nominalPtr > 0 {
			effectiveRatioForModels = *nominalPtr
			cnyPerOfficial := (*nominalPtr) * effectiveQuotaCNY
			cnyPerOfficialPtr = floatPtr6(cnyPerOfficial)
			if rates.OfficialUSDCNYRate > 0 {
				officialDiscountPtr = floatPtr6(cnyPerOfficial / rates.OfficialUSDCNYRate)
			}
			nominalFallbackChannels++
		} else {
			nominalFallbackChannels++
		}

		realCostCNY := capturedQuota * effectiveQuotaCNY
		billedCNY := chanBilledQuota * rates.LocalQuotaCNYRate
		profitCNY := billedCNY - realCostCNY
		var chanProfitRate *float64
		if billedCNY > 0 {
			chanProfitRate = profitRate(profitCNY, billedCNY)
		}

		totalCapturedQuota += capturedQuota
		totalRealCostCNY += realCostCNY
		totalOfficialUSD += chanOfficialUSD
		totalBilledQuota += chanBilledQuota
		totalBilledCNY += billedCNY

		channelSummaries = append(channelSummaries, ohlaoRealChannelPricingSummary{
			ChannelID:             ch.ID,
			ChannelName:           ch.Name,
			ChannelType:           string(ch.Type),
			QuotaCNYRateCustom:    ch.QuotaCNYRate,
			BaseQuotaCNYRate:      roundPricing6(baseQuotaCNY),
			DiscountRate:          roundPricing6(discountRate),
			EffectiveQuotaCNYRate: roundPricing6(effectiveQuotaCNY),
			CapturedUpstreamQuota: roundPricing6(capturedQuota),
			RealCostCNY:           roundPricing6(realCostCNY),
			OfficialCostUSD:       roundPricing6(chanOfficialUSD),
			CustomerBilledQuota:   roundPricing6(chanBilledQuota),
			CustomerBilledCNY:     roundPricing6(billedCNY),
			ProfitCNY:             roundPricing6(profitCNY),
			ProfitRate:            chanProfitRate,
			NominalUpstreamRatio:  nominalPtr,
			RealUpstreamRatio:     realRatioPtr,
			RatioDriftPct:         driftPctPtr,
			CNYPerOfficialUSD:     cnyPerOfficialPtr,
			OfficialDiscountRatio: officialDiscountPtr,
			PricingSource:         pricingSource,
			CostSource:            costResult.Source,
			CoverageIncomplete:    costResult.CoverageIncomplete,
			Requests:              chanRequests,
			TotalTokens:           chanTotalTokens,
		})

		if len(usages) > 0 {
			for _, u := range usages {
				row := buildRealModelPricingRowFromUsage(
					ch,
					u,
					pricingSource,
					effectiveQuotaCNY,
					rates,
					nominalPtr,
					realRatioPtr,
					driftPctPtr,
					effectiveRatioForModels,
					capturedQuota,
					chanOfficialUSD,
				)
				modelRows = append(modelRows, row)
			}
		} else if effectiveRatioForModels > 0 {
			for _, modelName := range representativeFallbackModels {
				inUSD, outUSD, ok := ohlaoOfficialModelBasePrice(modelName)
				if !ok {
					continue
				}
				realInCNY := inUSD * effectiveRatioForModels * effectiveQuotaCNY
				realOutCNY := outUSD * effectiveRatioForModels * effectiveQuotaCNY
				modelRows = append(modelRows, ohlaoRealModelPricingRow{
					ChannelID:              ch.ID,
					ChannelName:            ch.Name,
					ChannelType:            string(ch.Type),
					ModelName:              modelName,
					PricingSource:          "nominal_fallback",
					EffectiveQuotaCNYRate:  roundPricing6(effectiveQuotaCNY),
					NominalUpstreamRatio:   nominalPtr,
					OfficialInputUSDPer1M:  floatPtr6(inUSD),
					OfficialOutputUSDPer1M: floatPtr6(outUSD),
					RealInputCNYPer1M:      floatPtr6(realInCNY),
					RealOutputCNYPer1M:     floatPtr6(realOutCNY),
					RealInputUSDPer1M:      positiveDivPtr(realInCNY, rates.OfficialUSDCNYRate),
					RealOutputUSDPer1M:     positiveDivPtr(realOutCNY, rates.OfficialUSDCNYRate),
					OfficialDiscountRatio:  positiveDivPtr(effectiveRatioForModels*effectiveQuotaCNY, rates.OfficialUSDCNYRate),
				})
			}
		}
	}

	sort.SliceStable(channelSummaries, func(i, j int) bool {
		if channelSummaries[i].RealCostCNY != channelSummaries[j].RealCostCNY {
			return channelSummaries[i].RealCostCNY > channelSummaries[j].RealCostCNY
		}
		if channelSummaries[i].Requests != channelSummaries[j].Requests {
			return channelSummaries[i].Requests > channelSummaries[j].Requests
		}
		return channelSummaries[i].ChannelID < channelSummaries[j].ChannelID
	})

	sort.SliceStable(modelRows, func(i, j int) bool {
		if (modelRows[i].PricingSource == "real_capture") != (modelRows[j].PricingSource == "real_capture") {
			return modelRows[i].PricingSource == "real_capture"
		}
		if modelRows[i].RealCostCNY != modelRows[j].RealCostCNY {
			return modelRows[i].RealCostCNY > modelRows[j].RealCostCNY
		}
		if modelRows[i].ModelName != modelRows[j].ModelName {
			return modelRows[i].ModelName < modelRows[j].ModelName
		}
		return modelRows[i].ChannelID < modelRows[j].ChannelID
	})

	totalProfitCNY := totalBilledCNY - totalRealCostCNY
	var totalProfitRate *float64
	if totalBilledCNY > 0 {
		totalProfitRate = profitRate(totalProfitCNY, totalBilledCNY)
	}
	var avgCNYPerOfficial *float64
	var avgOfficialDiscount *float64
	if totalRealCostCNY > 0 && totalOfficialUSD > 0 {
		avg := totalRealCostCNY / totalOfficialUSD
		avgCNYPerOfficial = floatPtr6(avg)
		if rates.OfficialUSDCNYRate > 0 {
			avgOfficialDiscount = floatPtr6(avg / rates.OfficialUSDCNYRate)
		}
	}

	snap.Summary = ohlaoRealPricingSummary{
		TotalCapturedUpstreamQuota: roundPricing6(totalCapturedQuota),
		TotalRealCostCNY:           roundPricing6(totalRealCostCNY),
		TotalOfficialCostUSD:       roundPricing6(totalOfficialUSD),
		TotalCustomerBilledQuota:   roundPricing6(totalBilledQuota),
		TotalCustomerBilledCNY:     roundPricing6(totalBilledCNY),
		TotalProfitCNY:             roundPricing6(totalProfitCNY),
		ProfitRate:                 totalProfitRate,
		AvgCNYPerOfficialUSD:       avgCNYPerOfficial,
		AvgOfficialDiscountRatio:   avgOfficialDiscount,
		RealCaptureChannels:        realCaptureChannels,
		NominalFallbackChannels:    nominalFallbackChannels,
		DriftAlertChannels:         driftAlertChannels,
		ModelRowCount:              len(modelRows),
	}
	snap.Channels = channelSummaries
	snap.Models = modelRows
	return snap
}

func buildRealModelPricingRowFromUsage(
	ch storage.Channel,
	u ohlaoChannelModelUsageAgg,
	channelPricingSource string,
	effectiveQuotaCNY float64,
	rates ohlaoRealPricingExchangeRates,
	nominalPtr, realRatioPtr, driftPctPtr *float64,
	effectiveRatio, capturedQuota, chanOfficialUSD float64,
) ohlaoRealModelPricingRow {
	totalTokens := u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheCreateTokens

	fallbackInUSD, fallbackOutUSD, hasCatalog := ohlaoOfficialModelBasePrice(u.ModelName)
	var officialInPtr, officialOutPtr *float64
	if u.InputTokens > 0 && u.OfficialInputUSD > 0 {
		officialInPtr = floatPtr6((u.OfficialInputUSD / float64(u.InputTokens)) * 1_000_000)
	} else if hasCatalog && fallbackInUSD > 0 {
		officialInPtr = floatPtr6(fallbackInUSD)
	}
	if u.OutputTokens > 0 && u.OfficialOutputUSD > 0 {
		officialOutPtr = floatPtr6((u.OfficialOutputUSD / float64(u.OutputTokens)) * 1_000_000)
	} else if hasCatalog && fallbackOutUSD > 0 {
		officialOutPtr = floatPtr6(fallbackOutUSD)
	}

	var allocatedQuota float64
	rowSource := channelPricingSource
	if channelPricingSource == "real_capture" && capturedQuota > 0 && chanOfficialUSD > 0 {
		allocatedQuota = capturedQuota * (math.Max(0, u.OfficialTotalCostUSD) / chanOfficialUSD)
	} else {
		rowSource = "nominal_fallback"
		if effectiveRatio > 0 && u.OfficialTotalCostUSD > 0 {
			allocatedQuota = math.Max(0, u.OfficialTotalCostUSD) * effectiveRatio
		}
	}

	realCostCNY := allocatedQuota * effectiveQuotaCNY
	billedCNY := math.Max(0, u.CustomerBilledQuota) * rates.LocalQuotaCNYRate
	profitCNY := billedCNY - realCostCNY
	var rowProfitRate *float64
	if billedCNY > 0 {
		rowProfitRate = profitRate(profitCNY, billedCNY)
	}

	var realInCNYPtr, realOutCNYPtr, realInUSDPtr, realOutUSDPtr, discountPtr, blendedPtr *float64
	if effectiveRatio > 0 {
		if officialInPtr != nil {
			v := (*officialInPtr) * effectiveRatio * effectiveQuotaCNY
			realInCNYPtr = floatPtr6(v)
			realInUSDPtr = positiveDivPtr(v, rates.OfficialUSDCNYRate)
		}
		if officialOutPtr != nil {
			v := (*officialOutPtr) * effectiveRatio * effectiveQuotaCNY
			realOutCNYPtr = floatPtr6(v)
			realOutUSDPtr = positiveDivPtr(v, rates.OfficialUSDCNYRate)
		}
		discountPtr = positiveDivPtr(effectiveRatio*effectiveQuotaCNY, rates.OfficialUSDCNYRate)
	}
	if totalTokens > 0 && realCostCNY > 0 {
		blendedPtr = floatPtr6((realCostCNY / float64(totalTokens)) * 1_000_000)
	}

	return ohlaoRealModelPricingRow{
		ChannelID:              ch.ID,
		ChannelName:            ch.Name,
		ChannelType:            string(ch.Type),
		ModelName:              u.ModelName,
		PricingSource:          rowSource,
		EffectiveQuotaCNYRate:  roundPricing6(effectiveQuotaCNY),
		NominalUpstreamRatio:   nominalPtr,
		RealUpstreamRatio:      realRatioPtr,
		RatioDriftPct:          driftPctPtr,
		OfficialInputUSDPer1M:  officialInPtr,
		OfficialOutputUSDPer1M: officialOutPtr,
		RealInputCNYPer1M:      realInCNYPtr,
		RealOutputCNYPer1M:     realOutCNYPtr,
		RealInputUSDPer1M:      realInUSDPtr,
		RealOutputUSDPer1M:     realOutUSDPtr,
		OfficialDiscountRatio:  discountPtr,
		BlendedCNYPer1M:        blendedPtr,
		Requests:               u.Requests,
		InputTokens:            u.InputTokens,
		OutputTokens:           u.OutputTokens,
		CacheReadTokens:        u.CacheReadTokens,
		CacheCreateTokens:      u.CacheCreateTokens,
		TotalTokens:            totalTokens,
		AllocatedUpstreamQuota: roundPricing6(allocatedQuota),
		RealCostCNY:            roundPricing6(realCostCNY),
		OfficialTotalCostUSD:   roundPricing6(u.OfficialTotalCostUSD),
		CustomerBilledCNY:      roundPricing6(billedCNY),
		ProfitCNY:              roundPricing6(profitCNY),
		ProfitRate:             rowProfitRate,
	}
}

func positiveDivPtr(numerator, denominator float64) *float64 {
	if denominator <= 0 || math.IsNaN(numerator) || math.IsInf(numerator, 0) {
		return nil
	}
	return floatPtr6(numerator / denominator)
}
