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

const ohlaoRealPricingCacheTTL = 5 * time.Minute

type ohlaoRealPricingExchangeRates struct {
	DefaultQuotaCNYRate float64 `json:"default_quota_cny_rate"`
	LocalQuotaCNYRate   float64 `json:"local_quota_cny_rate"`
	OfficialUSDCNYRate  float64 `json:"official_usd_cny_rate"`
	UsingCustomPreview  bool    `json:"using_custom_preview"`
}

type ohlaoRealPricingSummary struct {
	TotalCapturedUpstreamQuota float64  `json:"total_captured_upstream_quota"`
	TotalExpectedUpstreamQuota float64  `json:"total_expected_upstream_quota"`
	TotalRealCostCNY           float64  `json:"total_real_cost_cny"`
	TotalExpectedCostCNY       float64  `json:"total_expected_cost_cny"`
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
	AbnormalChannels           int      `json:"abnormal_channels"`
	FluctuatingChannels        int      `json:"fluctuating_channels"`
	HealthyChannels            int      `json:"healthy_channels"`
}

type ohlaoRealChannelGroupBreakdown struct {
	GroupName             string   `json:"group_name"`
	UpstreamRatio         float64  `json:"upstream_ratio"`
	OfficialCostUSD       float64  `json:"official_cost_usd"`
	ExpectedUpstreamQuota float64  `json:"expected_upstream_quota"`
	OfficialDiscountRatio *float64 `json:"official_discount_ratio,omitempty"`
	Requests              int64    `json:"requests"`
	SharePct              float64  `json:"share_pct"`
}

type ohlaoChannelLatestFeed struct {
	ChannelID   uint      `json:"channel_id"`
	ChannelName string    `json:"channel_name"`
	Kind        string    `json:"kind"` // rate_up | rate_down | notice
	Tag         string    `json:"tag"`  // 涨价 | 降价 | 通知
	Text        string    `json:"text"`
	OccurredAt  time.Time `json:"occurred_at"`
}

type ohlaoRealChannelPricingSummary struct {
	ChannelID             uint                             `json:"channel_id"`
	ChannelName           string                           `json:"channel_name"`
	ChannelType           string                           `json:"channel_type"`
	SiteHost              string                           `json:"site_host,omitempty"`
	ExternalRechargeURL   string                           `json:"external_recharge_url,omitempty"`
	LastBalance           *float64                         `json:"last_balance,omitempty"`
	QuotaCNYRateCustom    *float64                         `json:"quota_cny_rate_custom,omitempty"`
	BaseQuotaCNYRate      float64                          `json:"base_quota_cny_rate"`
	DiscountRate          float64                          `json:"discount_rate"`
	EffectiveQuotaCNYRate float64                          `json:"effective_quota_cny_rate"`
	CapturedUpstreamQuota float64                          `json:"captured_upstream_quota"`
	ExpectedUpstreamQuota float64                          `json:"expected_upstream_quota"`
	RealCostCNY           float64                          `json:"real_cost_cny"`
	ExpectedCostCNY       float64                          `json:"expected_cost_cny"`
	OfficialCostUSD       float64                          `json:"official_cost_usd"`
	UnmatchedOfficialUSD  float64                          `json:"unmatched_official_usd,omitempty"`
	CustomerBilledQuota   float64                          `json:"customer_billed_quota"`
	CustomerBilledCNY     float64                          `json:"customer_billed_cny"`
	ProfitCNY             float64                          `json:"profit_cny"`
	ProfitRate            *float64                         `json:"profit_rate,omitempty"`
	NominalUpstreamRatio  *float64                         `json:"nominal_upstream_ratio,omitempty"`
	RealUpstreamRatio     *float64                         `json:"real_upstream_ratio,omitempty"`
	RatioDriftPct         *float64                         `json:"ratio_drift_pct,omitempty"`
	CNYPerOfficialUSD     *float64                         `json:"cny_per_official_usd,omitempty"`
	OfficialDiscountRatio *float64                         `json:"official_discount_ratio,omitempty"`
	PricingSource         string                           `json:"pricing_source"`
	CostSource            string                           `json:"cost_source,omitempty"`
	CoverageIncomplete    bool                             `json:"coverage_incomplete"`
	HealthStatus          string                           `json:"health_status"` // abnormal | fluctuating | healthy | idle
	AbnormalReasons       []string                         `json:"abnormal_reasons,omitempty"`
	Requests              int64                            `json:"requests"`
	TotalTokens           int64                            `json:"total_tokens"`
	ModelCount            int                              `json:"model_count"`
	GroupCount            int                              `json:"group_count"`
	Groups                []ohlaoRealChannelGroupBreakdown `json:"groups"`
	DailyTrend            []float64                        `json:"daily_trend,omitempty"`
	LatestFeed            *ohlaoChannelLatestFeed          `json:"latest_feed,omitempty"`
}

type ohlaoRealModelPricingSnapshot struct {
	RangeKey         string                           `json:"range_key"`
	RangeLabel       string                           `json:"range_label"`
	RangeStart       string                           `json:"range_start"`
	RangeEnd         string                           `json:"range_end"`
	GeneratedAt      time.Time                        `json:"generated_at"`
	Sub2APIConnected bool                             `json:"sub2api_connected"`
	Sub2APIError     string                           `json:"sub2api_error,omitempty"`
	ExchangeRates    ohlaoRealPricingExchangeRates    `json:"exchange_rates"`
	Summary          ohlaoRealPricingSummary          `json:"summary"`
	Channels         []ohlaoRealChannelPricingSummary `json:"channels"`
	RecentFeeds      []ohlaoChannelLatestFeed         `json:"recent_feeds,omitempty"`
}

type ohlaoChannelAccountDailyAgg struct {
	ChannelID            uint
	AccountID            int64
	Day                  string
	UpstreamGroup        string
	UpstreamRatio        float64
	Requests             int64
	TotalTokens          int64
	OfficialTotalCostUSD float64
	CustomerBilledQuota  float64
}

type ohlaoChannelTrendInputs struct {
	DailyCapturedQuota map[uint]map[string]float64
	DailyAccounts      []ohlaoChannelAccountDailyAgg
	ModelCounts        map[uint]int
	SnapshotsByChannel map[uint][]storage.RateSnapshot
	LatestFeeds        map[uint]*ohlaoChannelLatestFeed
	RecentFeeds        []ohlaoChannelLatestFeed
}

type ohlaoAccountUpstreamMatch struct {
	GroupName string
	Ratio     float64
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
	ohlaoRealPricingCacheMu              sync.Mutex
	ohlaoRealPricingCache                = map[string]ohlaoRealPricingCacheEntry{}
	ohlaoRealPricingFlightsMu            sync.Mutex
	ohlaoRealPricingFlights              = map[string]*ohlaoRealPricingFlight{}
	buildOHLaoRealModelPricingSnapshotFn = buildOHLaoRealModelPricingSnapshot
)

func clearOHLaoRealPricingCache() {
	ohlaoRealPricingCacheMu.Lock()
	ohlaoRealPricingCache = map[string]ohlaoRealPricingCacheEntry{}
	ohlaoRealPricingCacheMu.Unlock()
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

func positiveDivPtr(numerator, denominator float64) *float64 {
	if denominator <= 0 || math.IsNaN(numerator) || math.IsInf(numerator, 0) {
		return nil
	}
	return floatPtr6(numerator / denominator)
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

// ohlaoRealPricingRangeFromQuery 仅使用已结束的完整自然日，默认近 7 天，避免当日实时未闭合窗口导致假偏差。
func ohlaoRealPricingRangeFromQuery(c *gin.Context) ohlaoBillingRange {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	key := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", "7d")))
	if key == "" || key == "today" {
		if key == "today" {
			key = "yesterday"
		} else {
			key = "7d"
		}
	}

	r := ohlaoBillingRange{
		Key:   "7d",
		Label: "近7天",
		Start: dayStart.AddDate(0, 0, -7),
		End:   dayStart,
	}
	switch key {
	case "yesterday":
		r = ohlaoBillingRange{
			Key:   "yesterday",
			Label: "昨日",
			Start: dayStart.AddDate(0, 0, -1),
			End:   dayStart,
		}
	case "7d":
		// default
	case "30d":
		r = ohlaoBillingRange{
			Key:   "30d",
			Label: "近30天",
			Start: dayStart.AddDate(0, 0, -30),
			End:   dayStart,
		}
	case "last_month":
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		r = ohlaoBillingRange{
			Key:   "last_month",
			Label: "上月",
			Start: monthStart.AddDate(0, -1, 0),
			End:   monthStart,
		}
	case "custom":
		start, startOK := parseOHLaoBillingDate(c.Query("start"), loc)
		end, endOK := parseOHLaoBillingDate(c.Query("end"), loc)
		if startOK && endOK && !end.Before(start) {
			endExclusive := end.AddDate(0, 0, 1)
			if endExclusive.After(dayStart) {
				endExclusive = dayStart
			}
			if endExclusive.After(start) {
				r = ohlaoBillingRange{
					Key:   "custom",
					Label: "自定义",
					Start: start,
					End:   endExclusive,
				}
			}
		}
	}
	r.StartLabel = r.Start.Format("2006-01-02")
	r.EndLabel = r.End.AddDate(0, 0, -1).Format("2006-01-02")
	return r
}

func ohlaoRealModelPricing(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}

	billingRange := ohlaoRealPricingRangeFromQuery(c)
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
	cacheKey := fmt.Sprintf("real-pricing:v2:%s:%s:%s:%s", billingRange.Key, billingRange.StartLabel, billingRange.EndLabel, channelKey)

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
			ctx, cancel := detachedContextWithTimeout(c, 20*time.Second)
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

	timeout := 20 * time.Second
	if force {
		timeout = 35 * time.Second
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
		if ch.ArchivedAt != nil {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[ch.ID] {
			continue
		}
		channels = append(channels, ch)
	}

	if forceSync {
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

	trendRange := ohlaoRealPricingTrendRange(billingRange)
	snapshotsByChannel := loadRateSnapshotsByChannel(d, channels)
	latestFeeds, recentFeeds := loadChannelRecentFeeds(ctx, d, channels)
	dailyCaptured := loadChannelDailyCostMap(ctx, d, trendRange, channels)

	inputs := ohlaoChannelTrendInputs{
		DailyCapturedQuota: dailyCaptured,
		SnapshotsByChannel: snapshotsByChannel,
		LatestFeeds:        latestFeeds,
		RecentFeeds:        recentFeeds,
	}

	sub2DB, sub2Err := openSub2DB(ctx)
	if sub2Err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(billingRange, trendRange, rates, channels, channelCosts, inputs)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = sub2Err.Error()
		return snap, nil
	}

	accounts, err := loadOHLaoAccountKeyBaselines(ctx, sub2DB)
	if err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(billingRange, trendRange, rates, channels, channelCosts, inputs)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = err.Error()
		return snap, nil
	}

	var rateItems []ohlaoRateMonitorItem
	if d.ChannelSvc != nil {
		rateItems, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, channelIDs)
	}

	accountMatchMap := map[int64]ohlaoAccountUpstreamMatch{}
	for _, item := range rateItems {
		if !item.Matched || item.UpstreamRatio == nil || *item.UpstreamRatio <= 0 || item.AccountID <= 0 {
			continue
		}
		if _, exists := accountMatchMap[item.AccountID]; !exists {
			groupName := strings.TrimSpace(item.UpstreamGroup)
			if groupName == "" {
				groupName = "默认分组"
			}
			accountMatchMap[item.AccountID] = ohlaoAccountUpstreamMatch{
				GroupName: groupName,
				Ratio:     *item.UpstreamRatio,
			}
		}
	}

	accountMeta := scopedRateMonitorAccountMetaFromItems(rateItems, channels, accounts, channelIDs)
	applyManualChannelAttributionsToMeta(ctx, d, accountMeta, channels, accounts, channelIDs)

	accountIDs := sortedRateMonitorAccountIDs(accountMeta)
	queryRange := unionBillingRange(billingRange, trendRange)
	dailyAccounts, modelCounts, err := loadOHLaoChannelAccountDailyUsages(ctx, sub2DB, accountMeta, accountMatchMap, accountIDs, queryRange)
	if err != nil {
		snap := computeOHLaoRealModelPricingSnapshot(billingRange, trendRange, rates, channels, channelCosts, inputs)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = err.Error()
		return snap, nil
	}

	inputs.DailyAccounts = dailyAccounts
	inputs.ModelCounts = modelCounts

	snap := computeOHLaoRealModelPricingSnapshot(billingRange, trendRange, rates, channels, channelCosts, inputs)
	snap.Sub2APIConnected = true
	return snap, nil
}

func ohlaoRealPricingTrendRange(r ohlaoBillingRange) ohlaoBillingRange {
	days := ohlaoBillingDayCount(r)
	if days >= 7 && days <= 14 {
		return r
	}
	if days > 14 {
		start := r.End.AddDate(0, 0, -14)
		return ohlaoBillingRange{
			Key:        r.Key,
			Label:      r.Label,
			Start:      start,
			End:        r.End,
			StartLabel: start.Format("2006-01-02"),
			EndLabel:   r.EndLabel,
		}
	}
	start := r.End.AddDate(0, 0, -7)
	return ohlaoBillingRange{
		Key:        r.Key,
		Label:      r.Label,
		Start:      start,
		End:        r.End,
		StartLabel: start.Format("2006-01-02"),
		EndLabel:   r.EndLabel,
	}
}

func unionBillingRange(a, b ohlaoBillingRange) ohlaoBillingRange {
	start := a.Start
	if b.Start.Before(start) {
		start = b.Start
	}
	end := a.End
	if b.End.After(end) {
		end = b.End
	}
	return ohlaoBillingRange{
		Key:        a.Key,
		Label:      a.Label,
		Start:      start,
		End:        end,
		StartLabel: start.Format("2006-01-02"),
		EndLabel:   end.AddDate(0, 0, -1).Format("2006-01-02"),
	}
}

func loadRateSnapshotsByChannel(d *Deps, channels []storage.Channel) map[uint][]storage.RateSnapshot {
	out := map[uint][]storage.RateSnapshot{}
	if d == nil || d.Rates == nil {
		return out
	}
	allowed := make(map[uint]bool, len(channels))
	for _, ch := range channels {
		allowed[ch.ID] = true
	}
	rows, err := d.Rates.List()
	if err != nil {
		return out
	}
	for _, row := range rows {
		if !allowed[row.ChannelID] || row.Ratio <= 0 {
			continue
		}
		out[row.ChannelID] = append(out[row.ChannelID], row)
	}
	return out
}

func loadChannelDailyCostMap(ctx context.Context, d *Deps, r ohlaoBillingRange, channels []storage.Channel) map[uint]map[string]float64 {
	out := map[uint]map[string]float64{}
	if d == nil || d.DB == nil || len(channels) == 0 {
		return out
	}
	ids := make([]uint, 0, len(channels))
	for _, ch := range channels {
		ids = append(ids, ch.ID)
	}
	var rows []struct {
		ChannelID uint
		CostDate  string
		Cost      float64
	}
	if err := d.DB.WithContext(ctx).
		Table("channel_cost_daily").
		Select("channel_id, cost_date, cost").
		Where("channel_id IN ? AND cost_date >= ? AND cost_date <= ?", ids, r.StartLabel, r.EndLabel).
		Scan(&rows).Error; err != nil {
		return out
	}
	for _, row := range rows {
		if out[row.ChannelID] == nil {
			out[row.ChannelID] = map[string]float64{}
		}
		out[row.ChannelID][row.CostDate] = row.Cost
	}
	return out
}

func loadChannelRecentFeeds(ctx context.Context, d *Deps, channels []storage.Channel) (map[uint]*ohlaoChannelLatestFeed, []ohlaoChannelLatestFeed) {
	latestByChannel := map[uint]*ohlaoChannelLatestFeed{}
	if d == nil || d.DB == nil || len(channels) == 0 {
		return latestByChannel, nil
	}
	chByID := make(map[uint]string, len(channels))
	ids := make([]uint, 0, len(channels))
	for _, ch := range channels {
		chByID[ch.ID] = ch.Name
		ids = append(ids, ch.ID)
	}
	cutoff := time.Now().AddDate(0, 0, -14)
	all := []ohlaoChannelLatestFeed{}

	var rateLogs []storage.RateChangeLog
	if err := d.DB.WithContext(ctx).
		Where("channel_id IN ? AND changed_at >= ?", ids, cutoff).
		Order("changed_at DESC").
		Limit(60).
		Find(&rateLogs).Error; err == nil {
		for _, log := range rateLogs {
			kind := "notice"
			tag := "调价"
			var text string
			if log.OldRatio != nil && *log.OldRatio > 0 {
				if log.NewRatio > *log.OldRatio {
					kind = "rate_up"
					tag = "涨价"
				} else if log.NewRatio < *log.OldRatio {
					kind = "rate_down"
					tag = "降价"
				}
				text = fmt.Sprintf("%s · ×%.4g → ×%.4g", strings.TrimSpace(log.ModelName), *log.OldRatio, log.NewRatio)
			} else {
				text = fmt.Sprintf("%s · ×%.4g", strings.TrimSpace(log.ModelName), log.NewRatio)
			}
			all = append(all, ohlaoChannelLatestFeed{
				ChannelID:   log.ChannelID,
				ChannelName: chByID[log.ChannelID],
				Kind:        kind,
				Tag:         tag,
				Text:        text,
				OccurredAt:  log.ChangedAt,
			})
		}
	}

	var announcements []storage.UpstreamAnnouncement
	if err := d.DB.WithContext(ctx).
		Where("channel_id IN ? AND first_seen_at >= ?", ids, cutoff).
		Order("first_seen_at DESC").
		Limit(40).
		Find(&announcements).Error; err == nil {
		for _, ann := range announcements {
			msg := strings.TrimSpace(ann.Title)
			if msg == "" {
				msg = strings.TrimSpace(ann.Content)
			}
			msg = strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " ")
			if len([]rune(msg)) > 48 {
				msg = string([]rune(msg)[:48]) + "…"
			}
			if msg == "" {
				continue
			}
			ts := ann.FirstSeenAt
			if ann.PublishedAt != nil && !ann.PublishedAt.IsZero() {
				ts = *ann.PublishedAt
			}
			all = append(all, ohlaoChannelLatestFeed{
				ChannelID:   ann.ChannelID,
				ChannelName: chByID[ann.ChannelID],
				Kind:        "notice",
				Tag:         "通知",
				Text:        msg,
				OccurredAt:  ts,
			})
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].OccurredAt.After(all[j].OccurredAt)
	})
	for i := range all {
		item := all[i]
		if _, exists := latestByChannel[item.ChannelID]; !exists {
			copyItem := item
			latestByChannel[item.ChannelID] = &copyItem
		}
	}
	if len(all) > 6 {
		all = all[:6]
	}
	return latestByChannel, all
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

func loadOHLaoChannelAccountDailyUsages(
	ctx context.Context,
	db *sql.DB,
	meta map[int64]ohlaoBusinessAccountMeta,
	accountMatches map[int64]ohlaoAccountUpstreamMatch,
	accountIDs []int64,
	r ohlaoBillingRange,
) ([]ohlaoChannelAccountDailyAgg, map[uint]int, error) {
	if db == nil || len(accountIDs) == 0 {
		return nil, map[uint]int{}, nil
	}

	rows, err := db.QueryContext(ctx, `
		SELECT
			l.account_id,
			TO_CHAR(l.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS day_label,
			COUNT(*) AS requests,
			COALESCE(SUM(
				COALESCE(l.input_tokens, 0) +
				COALESCE(l.output_tokens, 0) +
				COALESCE(l.cache_read_tokens, 0) +
				COALESCE(l.cache_creation_tokens, 0) +
				COALESCE(l.cache_creation_5m_tokens, 0) +
				COALESCE(l.cache_creation_1h_tokens, 0)
			), 0) AS total_tokens,
			COALESCE(SUM(l.total_cost), 0)::double precision AS official_total_cost_usd,
			COALESCE(SUM(l.actual_cost), 0)::double precision AS customer_billed_quota,
			COALESCE(AVG(NULLIF(l.account_rate_multiplier, 0)), 0)::double precision AS avg_account_rate
		FROM usage_logs l
		WHERE l.account_id = ANY($1)
		  AND l.created_at >= $2
		  AND l.created_at < $3
		GROUP BY l.account_id, 2
	`, pq.Array(accountIDs), r.Start, r.End)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	out := []ohlaoChannelAccountDailyAgg{}
	for rows.Next() {
		var accountID int64
		var dayLabel string
		var reqs, totalTok int64
		var officialUSD, billedQuota, avgAccountRate float64
		if err := rows.Scan(&accountID, &dayLabel, &reqs, &totalTok, &officialUSD, &billedQuota, &avgAccountRate); err != nil {
			return nil, nil, err
		}
		m, ok := meta[accountID]
		if !ok || m.ChannelID == 0 {
			continue
		}
		match, matched := accountMatches[accountID]
		upGroup := ""
		upRatio := 0.0
		if matched && match.Ratio > 0 {
			upGroup = match.GroupName
			upRatio = match.Ratio
		} else if avgAccountRate > 0 && math.Abs(avgAccountRate-1.0) > 1e-6 {
			upGroup = "账号倍率"
			upRatio = math.Round(avgAccountRate*10000) / 10000
		}
		out = append(out, ohlaoChannelAccountDailyAgg{
			ChannelID:            m.ChannelID,
			AccountID:            accountID,
			Day:                  dayLabel,
			UpstreamGroup:        upGroup,
			UpstreamRatio:        upRatio,
			Requests:             reqs,
			TotalTokens:          totalTok,
			OfficialTotalCostUSD: officialUSD,
			CustomerBilledQuota:  billedQuota,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	modelCounts := map[uint]int{}
	modelRows, err := db.QueryContext(ctx, `
		SELECT
			l.account_id,
			COALESCE(NULLIF(BTRIM(l.requested_model), ''), NULLIF(BTRIM(l.upstream_model), ''), NULLIF(BTRIM(l.model), ''), 'unknown') AS model_name
		FROM usage_logs l
		WHERE l.account_id = ANY($1)
		  AND l.created_at >= $2
		  AND l.created_at < $3
		GROUP BY l.account_id, 2
	`, pq.Array(accountIDs), r.Start, r.End)
	if err == nil {
		defer modelRows.Close()
		modelsByChannel := map[uint]map[string]bool{}
		for modelRows.Next() {
			var accountID int64
			var modelName string
			if scanErr := modelRows.Scan(&accountID, &modelName); scanErr == nil {
				if m, ok := meta[accountID]; ok && m.ChannelID > 0 {
					if modelsByChannel[m.ChannelID] == nil {
						modelsByChannel[m.ChannelID] = map[string]bool{}
					}
					modelsByChannel[m.ChannelID][modelName] = true
				}
			}
		}
		for cid, set := range modelsByChannel {
			modelCounts[cid] = len(set)
		}
	}

	return out, modelCounts, nil
}

func computeOHLaoRealModelPricingSnapshot(
	billingRange ohlaoBillingRange,
	trendRange ohlaoBillingRange,
	rates ohlaoRealPricingExchangeRates,
	channels []storage.Channel,
	channelCosts map[uint]ohlaoChannelCostResult,
	inputs ohlaoChannelTrendInputs,
) ohlaoRealModelPricingSnapshot {
	snap := ohlaoRealModelPricingSnapshot{
		RangeKey:      billingRange.Key,
		RangeLabel:    billingRange.Label,
		RangeStart:    billingRange.StartLabel,
		RangeEnd:      billingRange.EndLabel,
		GeneratedAt:   time.Now(),
		ExchangeRates: rates,
		Channels:      []ohlaoRealChannelPricingSummary{},
		RecentFeeds:   inputs.RecentFeeds,
	}

	type groupKey struct {
		name  string
		ratio float64
	}
	type groupAgg struct {
		name        string
		ratio       float64
		officialUSD float64
		expectedQ   float64
		requests    int64
	}
	type dayAgg struct {
		officialUSD  float64
		knownUSD     float64
		knownExpectQ float64
	}

	rangeRowsByChannel := map[uint][]ohlaoChannelAccountDailyAgg{}
	trendByChannelDay := map[uint]map[string]*dayAgg{}
	for _, row := range inputs.DailyAccounts {
		if row.Day >= billingRange.StartLabel && row.Day <= billingRange.EndLabel {
			rangeRowsByChannel[row.ChannelID] = append(rangeRowsByChannel[row.ChannelID], row)
		}
		if row.Day >= trendRange.StartLabel && row.Day <= trendRange.EndLabel {
			if trendByChannelDay[row.ChannelID] == nil {
				trendByChannelDay[row.ChannelID] = map[string]*dayAgg{}
			}
			dAgg := trendByChannelDay[row.ChannelID][row.Day]
			if dAgg == nil {
				dAgg = &dayAgg{}
				trendByChannelDay[row.ChannelID][row.Day] = dAgg
			}
			dAgg.officialUSD += math.Max(0, row.OfficialTotalCostUSD)
			if row.UpstreamRatio > 0 && row.OfficialTotalCostUSD > 0 {
				dAgg.knownUSD += row.OfficialTotalCostUSD
				dAgg.knownExpectQ += row.OfficialTotalCostUSD * row.UpstreamRatio
			}
		}
	}

	trendDays := enumerateBillingDays(trendRange)
	channelSummaries := make([]ohlaoRealChannelPricingSummary, 0, len(channels))

	var (
		totalCapturedQuota      float64
		totalExpectedQuota      float64
		totalRealCostCNY        float64
		totalExpectedCostCNY    float64
		totalOfficialUSD        float64
		totalBilledQuota        float64
		totalBilledCNY          float64
		realCaptureChannels     int
		nominalFallbackChannels int
		driftAlertChannels      int
		abnormalChannels        int
		fluctuatingChannels     int
		healthyChannels         int
	)

	for _, ch := range channels {
		baseQuotaCNY := effectiveChannelBaseQuotaCNYRate(ch, rates.DefaultQuotaCNYRate)
		discountRate := effectiveChannelDiscountRate(ch.DiscountRate)
		effectiveQuotaCNY := effectiveChannelQuotaCNYRate(ch, rates.DefaultQuotaCNYRate)

		costResult := channelCosts[ch.ID]
		capturedQuota := math.Max(0, costResult.Cost)

		rows := rangeRowsByChannel[ch.ID]
		var (
			chanOfficialUSD float64
			chanBilledQuota float64
			chanRequests    int64
			chanTotalTokens int64
			knownUSD        float64
			knownExpectedQ  float64
			unmatchedUSD    float64
		)

		snaps := inputs.SnapshotsByChannel[ch.ID]
		var singleSnapRatio float64
		var singleSnapName string
		if len(snaps) == 1 && snaps[0].Ratio > 0 {
			singleSnapRatio = snaps[0].Ratio
			singleSnapName = strings.TrimSpace(snaps[0].ModelName)
			if singleSnapName == "" {
				singleSnapName = "默认分组"
			}
		}

		groupMap := map[groupKey]*groupAgg{}
		addToGroup := func(name string, ratio, offUSD float64, reqs int64) {
			k := groupKey{name: name, ratio: math.Round(ratio*10000) / 10000}
			g := groupMap[k]
			if g == nil {
				g = &groupAgg{name: name, ratio: k.ratio}
				groupMap[k] = g
			}
			g.officialUSD += math.Max(0, offUSD)
			g.expectedQ += math.Max(0, offUSD) * k.ratio
			g.requests += reqs
		}

		for _, u := range rows {
			offUSD := math.Max(0, u.OfficialTotalCostUSD)
			chanOfficialUSD += offUSD
			chanBilledQuota += math.Max(0, u.CustomerBilledQuota)
			chanRequests += u.Requests
			chanTotalTokens += u.TotalTokens

			if u.UpstreamRatio > 0 {
				name := strings.TrimSpace(u.UpstreamGroup)
				if name == "" {
					name = "已匹配分组"
				}
				knownUSD += offUSD
				knownExpectedQ += offUSD * u.UpstreamRatio
				addToGroup(name, u.UpstreamRatio, offUSD, u.Requests)
			} else if singleSnapRatio > 0 {
				knownUSD += offUSD
				knownExpectedQ += offUSD * singleSnapRatio
				addToGroup(singleSnapName, singleSnapRatio, offUSD, u.Requests)
			} else {
				unmatchedUSD += offUSD
			}
		}

		// 补全该上游已采集但本周期未走流量的分组倍率胶囊，让站长一眼看到“不同分组倍率不同”
		seenNames := map[string]bool{}
		for _, g := range groupMap {
			seenNames[strings.ToLower(g.name)] = true
		}
		for _, rs := range snaps {
			gName := strings.TrimSpace(rs.ModelName)
			if gName == "" || rs.Ratio <= 0 || seenNames[strings.ToLower(gName)] {
				continue
			}
			addToGroup(gName, rs.Ratio, 0, 0)
			seenNames[strings.ToLower(gName)] = true
		}

		groupList := make([]ohlaoRealChannelGroupBreakdown, 0, len(groupMap))
		for _, g := range groupMap {
			share := 0.0
			if chanOfficialUSD > 0 && g.officialUSD > 0 {
				share = math.Round((g.officialUSD/chanOfficialUSD)*1000) / 10
			}
			groupList = append(groupList, ohlaoRealChannelGroupBreakdown{
				GroupName:             g.name,
				UpstreamRatio:         g.ratio,
				OfficialCostUSD:       roundPricing6(g.officialUSD),
				ExpectedUpstreamQuota: roundPricing6(g.expectedQ),
				OfficialDiscountRatio: positiveDivPtr(g.ratio*effectiveQuotaCNY, rates.OfficialUSDCNYRate),
				Requests:              g.requests,
				SharePct:              share,
			})
		}
		sort.SliceStable(groupList, func(i, j int) bool {
			if (groupList[i].OfficialCostUSD > 0) != (groupList[j].OfficialCostUSD > 0) {
				return groupList[i].OfficialCostUSD > 0
			}
			if groupList[i].OfficialCostUSD != groupList[j].OfficialCostUSD {
				return groupList[i].OfficialCostUSD > groupList[j].OfficialCostUSD
			}
			if groupList[i].UpstreamRatio != groupList[j].UpstreamRatio {
				return groupList[i].UpstreamRatio < groupList[j].UpstreamRatio
			}
			return groupList[i].GroupName < groupList[j].GroupName
		})

		var nominalPtr *float64
		expectedQuota := 0.0
		if knownUSD > 0 {
			weightedNominal := knownExpectedQ / knownUSD
			nominalPtr = floatPtr6(weightedNominal)
			expectedQuota = knownExpectedQ
			if unmatchedUSD > 0 {
				expectedQuota = weightedNominal * chanOfficialUSD
			}
		} else if singleSnapRatio > 0 && chanOfficialUSD > 0 {
			nominalPtr = floatPtr6(singleSnapRatio)
			expectedQuota = singleSnapRatio * chanOfficialUSD
		}

		var realRatioPtr *float64
		var driftPctPtr *float64
		var cnyPerOfficialPtr *float64
		var officialDiscountPtr *float64

		pricingSource := "nominal_fallback"
		if capturedQuota > 0 && chanOfficialUSD > 0 {
			pricingSource = "real_capture"
			realRatio := capturedQuota / chanOfficialUSD
			realRatioPtr = floatPtr6(realRatio)
			cnyPerOfficial := realRatio * effectiveQuotaCNY
			cnyPerOfficialPtr = floatPtr6(cnyPerOfficial)
			if rates.OfficialUSDCNYRate > 0 {
				officialDiscountPtr = floatPtr6(cnyPerOfficial / rates.OfficialUSDCNYRate)
			}
			if expectedQuota > 0 {
				drift := ((capturedQuota - expectedQuota) / expectedQuota) * 100
				driftRounded := math.Round(drift*100) / 100
				driftPctPtr = &driftRounded
				if driftRounded > 15 && (capturedQuota-expectedQuota) >= 0.05 {
					driftAlertChannels++
				}
			}
			realCaptureChannels++
		} else if nominalPtr != nil && *nominalPtr > 0 {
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
		expectedCostCNY := expectedQuota * effectiveQuotaCNY
		billedCNY := chanBilledQuota * rates.LocalQuotaCNYRate
		profitCNY := billedCNY - realCostCNY
		var chanProfitRate *float64
		if billedCNY > 0 {
			chanProfitRate = profitRate(profitCNY, billedCNY)
		}

		latestFeed := inputs.LatestFeeds[ch.ID]

		// 判定单个上游整体健康与异常聚焦状态
		reasons := []string{}
		healthStatus := "healthy"
		if chanOfficialUSD <= 0 && capturedQuota <= 0 {
			healthStatus = "idle"
		} else {
			if driftPctPtr != nil && *driftPctPtr > 15 && (capturedQuota-expectedQuota) >= 0.05 {
				healthStatus = "abnormal"
				reasons = append(reasons, fmt.Sprintf("实扣超标 +%.1f%%", *driftPctPtr))
			}
			if chanOfficialUSD > 0 && profitCNY < -0.05 && !costResult.CoverageIncomplete && capturedQuota > 0 {
				healthStatus = "abnormal"
				reasons = append(reasons, "毛利倒挂")
			}
			if healthStatus != "abnormal" {
				if driftPctPtr != nil && *driftPctPtr > 5 && (capturedQuota-expectedQuota) >= 0.02 {
					healthStatus = "fluctuating"
					reasons = append(reasons, fmt.Sprintf("实扣偏高 +%.1f%%", *driftPctPtr))
				}
				if chanOfficialUSD > 0.05 && (costResult.CoverageIncomplete || capturedQuota <= 0) {
					healthStatus = "fluctuating"
					reasons = append(reasons, "账单待补齐")
				}
				if latestFeed != nil && latestFeed.Kind == "rate_up" && time.Since(latestFeed.OccurredAt) <= 7*24*time.Hour {
					if healthStatus != "fluctuating" {
						healthStatus = "fluctuating"
					}
					reasons = append(reasons, "近期涨价")
				}
			}
		}
		switch healthStatus {
		case "abnormal":
			abnormalChannels++
		case "fluctuating":
			fluctuatingChannels++
		case "healthy":
			healthyChannels++
		}

		// 计算多日迷你折线序列（优先画每天实测比值实扣/应扣，若无应扣则画实测综合倍率）
		dailyTrend := make([]float64, 0, len(trendDays))
		dayCapturedMap := inputs.DailyCapturedQuota[ch.ID]
		dayAggMap := trendByChannelDay[ch.ID]
		for _, day := range trendDays {
			capDay := dayCapturedMap[day]
			aggDay := dayAggMap[day]
			if capDay > 0 && aggDay != nil && aggDay.officialUSD > 0 {
				if aggDay.knownUSD > 0 && aggDay.knownExpectQ > 0 {
					dayNom := aggDay.knownExpectQ / aggDay.knownUSD
					dayExpect := dayNom * aggDay.officialUSD
					if dayExpect > 0 {
						dailyTrend = append(dailyTrend, roundPricing6(capDay/dayExpect))
						continue
					}
				}
				dailyTrend = append(dailyTrend, roundPricing6(capDay/aggDay.officialUSD))
			}
		}

		totalCapturedQuota += capturedQuota
		totalExpectedQuota += expectedQuota
		totalRealCostCNY += realCostCNY
		totalExpectedCostCNY += expectedCostCNY
		totalOfficialUSD += chanOfficialUSD
		totalBilledQuota += chanBilledQuota
		totalBilledCNY += billedCNY

		channelSummaries = append(channelSummaries, ohlaoRealChannelPricingSummary{
			ChannelID:             ch.ID,
			ChannelName:           ch.Name,
			ChannelType:           string(ch.Type),
			SiteHost:              normalizeOHLaoHost(extractOHLaoHost(ch.SiteURL)),
			ExternalRechargeURL:   ch.ExternalRechargeURL,
			LastBalance:           ch.LastBalance,
			QuotaCNYRateCustom:    ch.QuotaCNYRate,
			BaseQuotaCNYRate:      roundPricing6(baseQuotaCNY),
			DiscountRate:          roundPricing6(discountRate),
			EffectiveQuotaCNYRate: roundPricing6(effectiveQuotaCNY),
			CapturedUpstreamQuota: roundPricing6(capturedQuota),
			ExpectedUpstreamQuota: roundPricing6(expectedQuota),
			RealCostCNY:           roundPricing6(realCostCNY),
			ExpectedCostCNY:       roundPricing6(expectedCostCNY),
			OfficialCostUSD:       roundPricing6(chanOfficialUSD),
			UnmatchedOfficialUSD:  roundPricing6(unmatchedUSD),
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
			HealthStatus:          healthStatus,
			AbnormalReasons:       reasons,
			Requests:              chanRequests,
			TotalTokens:           chanTotalTokens,
			ModelCount:            inputs.ModelCounts[ch.ID],
			GroupCount:            len(groupList),
			Groups:                groupList,
			DailyTrend:            dailyTrend,
			LatestFeed:            latestFeed,
		})
	}

	statusRank := func(s string) int {
		switch s {
		case "abnormal":
			return 0
		case "fluctuating":
			return 1
		case "healthy":
			return 2
		default:
			return 3
		}
	}

	sort.SliceStable(channelSummaries, func(i, j int) bool {
		ri, rj := statusRank(channelSummaries[i].HealthStatus), statusRank(channelSummaries[j].HealthStatus)
		if ri != rj {
			return ri < rj
		}
		if channelSummaries[i].RealCostCNY != channelSummaries[j].RealCostCNY {
			return channelSummaries[i].RealCostCNY > channelSummaries[j].RealCostCNY
		}
		if channelSummaries[i].OfficialCostUSD != channelSummaries[j].OfficialCostUSD {
			return channelSummaries[i].OfficialCostUSD > channelSummaries[j].OfficialCostUSD
		}
		return channelSummaries[i].ChannelID < channelSummaries[j].ChannelID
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
		TotalExpectedUpstreamQuota: roundPricing6(totalExpectedQuota),
		TotalRealCostCNY:           roundPricing6(totalRealCostCNY),
		TotalExpectedCostCNY:       roundPricing6(totalExpectedCostCNY),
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
		AbnormalChannels:           abnormalChannels,
		FluctuatingChannels:        fluctuatingChannels,
		HealthyChannels:            healthyChannels,
	}
	snap.Channels = channelSummaries
	return snap
}

func enumerateBillingDays(r ohlaoBillingRange) []string {
	start, end := ohlaoBillingLabelRange(r)
	if end.Before(start) {
		return nil
	}
	days := make([]string, 0, 16)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d.Format("2006-01-02"))
	}
	return days
}
