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

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

const (
	ohlaoRealPricingSampleLimit = 50
	ohlaoRealPricingCacheTTL    = 10 * time.Minute
	ohlaoRealPricingLookback    = 14
)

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
	CustomerSamples          []ohlaoCustomerCostSample `json:"customer_samples,omitempty"`
	TokenRequests            int64                     `json:"token_requests"`
	TokenOfficialCostUSD     float64                   `json:"token_official_cost_usd"`
	EffectiveRealRatio       *float64                  `json:"effective_real_ratio,omitempty"`
	HasPremiumTieredRequests bool                      `json:"has_premium_tiered_requests,omitempty"`
	SampledKeyIDs            []int64                   `json:"sampled_key_ids,omitempty"`
	LatestSampleAt           time.Time                 `json:"latest_sample_at,omitempty"`
	GroupName                string                    `json:"group_name"`
	BillingKind              string                    `json:"billing_kind,omitempty"`
	AvgUnitCost              *float64                  `json:"avg_unit_cost,omitempty"`
	PerUnitRequests          int64                     `json:"per_unit_requests,omitempty"`
	UpstreamRatio            float64                   `json:"upstream_ratio"`
	RealUpstreamRatio        *float64                  `json:"real_upstream_ratio,omitempty"`
	RatioDriftPct            *float64                  `json:"ratio_drift_pct,omitempty"`
	CapturedUpstreamQuota    float64                   `json:"captured_upstream_quota"`
	ExpectedUpstreamQuota    float64                   `json:"expected_upstream_quota"`
	OfficialCostUSD          float64                   `json:"official_cost_usd"`
	OfficialDiscountRatio    *float64                  `json:"official_discount_ratio,omitempty"`
	Requests                 int64                     `json:"requests"`
	SampleLimit              int                       `json:"sample_limit"`
	RateChangedAt            *time.Time                `json:"rate_changed_at,omitempty"`
	SharePct                 float64                   `json:"share_pct"`
}

type ohlaoChannelLatestFeed struct {
	ChannelID   uint      `json:"channel_id"`
	ChannelName string    `json:"channel_name"`
	Kind        string    `json:"kind"` // rate_up | rate_down
	Tag         string    `json:"tag"`  // 涨价 | 降价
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
	SampleLimit      int                              `json:"sample_limit"`
	GeneratedAt      time.Time                        `json:"generated_at"`
	Sub2APIConnected bool                             `json:"sub2api_connected"`
	Sub2APIError     string                           `json:"sub2api_error,omitempty"`
	ExchangeRates    ohlaoRealPricingExchangeRates    `json:"exchange_rates"`
	Summary          ohlaoRealPricingSummary          `json:"summary"`
	Channels         []ohlaoRealChannelPricingSummary `json:"channels"`
}

type ohlaoSampledGroupResult struct {
	CustomerSamples          []ohlaoCustomerCostSample
	RawCapturedQuota         float64
	TokenRawQuota            float64
	TokenNominalQuota        float64
	TokenExpectedQuota       float64
	SampledKeyIDs            []int64
	ChannelID                uint
	GroupName                string
	NominalRatio             float64
	RateChangedAt            *time.Time
	SampledRequests          int64
	CapturedUpstreamQuota    float64
	OfficialCostUSD          float64
	CustomerBilledQuota      float64
	TotalTokens              int64
	ModelCount               int
	TokenSampledRequests     int64
	TokenCapturedQuota       float64
	TokenOfficialCostUSD     float64
	PerUnitRequests          int64
	PerUnitCapturedQuota     float64
	HasPremiumTieredRequests bool
	SampleRatios             []float64 // 按时间正序
	EarliestAt               time.Time
	LatestAt                 time.Time
}

type ohlaoRealPricingInputs struct {
	GroupSamples       []ohlaoSampledGroupResult
	SnapshotsByChannel map[uint][]storage.RateSnapshot
	RateChangedByGroup map[uint]map[string]time.Time
	LatestFeeds        map[uint]*ohlaoChannelLatestFeed
}

type ohlaoRealPricingCacheEntry struct {
	snapshot ohlaoRealModelPricingSnapshot
	cachedAt time.Time
}

type ohlaoRealPricingFlight struct {
	done     chan struct{}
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

func init() {
	registerChannelCacheInvalidator(func(_ context.Context, _ *Deps, _ uint) {
		clearOHLaoRealPricingCache()
	})
}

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

func ohlaoRealModelPricing(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}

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
	cacheKey := "real-pricing:v4:" + channelKey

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
			select {
			case <-fl.done:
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
		fl := &ohlaoRealPricingFlight{done: make(chan struct{})}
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
				close(fl.done)
				if fl.err != nil && err == nil {
					panic(fl.err)
				}
			}()
			ctx, cancel := detachedContextWithTimeout(c, 25*time.Second)
			defer cancel()
			snapshot, err = buildOHLaoRealModelPricingSnapshotFn(ctx, d, channelIDs, rates, false)
		}()

		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		storeOHLaoRealPricingCache(cacheKey, snapshot)
		c.JSON(http.StatusOK, gin.H{"data": snapshot})
		return
	}

	timeout := 25 * time.Second
	if force {
		timeout = 45 * time.Second
	}
	ctx, cancel := contextWithTimeout(c, timeout)
	defer cancel()

	snapshot, err := buildOHLaoRealModelPricingSnapshotFn(ctx, d, channelIDs, rates, force)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if !usingCustomPreview {
		storeOHLaoRealPricingCache(cacheKey, snapshot)
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func shouldCacheOHLaoRealPricingSnapshot(snapshot ohlaoRealModelPricingSnapshot, sub2Configured bool) bool {
	errMsg := strings.ToLower(strings.TrimSpace(snapshot.Sub2APIError))
	if strings.Contains(errMsg, "deadline exceeded") || strings.Contains(errMsg, "canceled") {
		return false
	}
	if sub2Configured && (!snapshot.Sub2APIConnected || errMsg != "") {
		return false
	}
	return true
}

func storeOHLaoRealPricingCache(cacheKey string, snapshot ohlaoRealModelPricingSnapshot) {
	if !shouldCacheOHLaoRealPricingSnapshot(snapshot, strings.TrimSpace(effectiveSub2APIDSN()) != "") {
		return
	}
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

type activeGroupKeySource struct {
	ChannelID      uint
	UpstreamKeyID  int64
	KeyName        string
	GroupName      string
	NominalRatio   float64
	AccountIDs     []int64
	LatestActivity time.Time
}

type sub2RecentUsageRow struct {
	UpstreamRequestID  string
	UpstreamModel      string
	AccountID          int64
	GroupID            int64
	InternalUser       bool
	Subscription       bool
	TotalCost          float64
	ActualCost         float64
	Tokens             int64
	ContextTokens      int64
	ModelName          string
	BillingMode        string
	BillingType        int
	ImageCount         int64
	VideoCount         int64
	LongContextApplied bool
	ServiceTier        string
	CreatedAt          time.Time
}

func buildOHLaoRealModelPricingSnapshot(
	ctx context.Context,
	d *Deps,
	channelIDs map[uint]bool,
	rates ohlaoRealPricingExchangeRates,
	forceSync bool,
) (ohlaoRealModelPricingSnapshot, error) {
	allChannels, err := d.Channels.ForInstance("main").List()
	if err != nil {
		return ohlaoRealModelPricingSnapshot{}, err
	}

	channels := make([]storage.Channel, 0, len(allChannels))
	channelByID := make(map[uint]storage.Channel, len(allChannels))
	for _, ch := range allChannels {
		if ch.ArchivedAt != nil {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[ch.ID] {
			continue
		}
		channels = append(channels, ch)
		channelByID[ch.ID] = ch
	}

	var (
		snapshotsByChannel map[uint][]storage.RateSnapshot
		rateChangedByGroup map[uint]map[string]time.Time
		latestFeeds        map[uint]*ohlaoChannelLatestFeed
		sub2DB             *sql.DB
		accounts           []ohlaoAccountKeyBaseline
		sub2LoadErr        error
	)

	var preloadWG sync.WaitGroup
	preloadWG.Add(3)
	go func() {
		defer preloadWG.Done()
		snapshotsByChannel = loadRateSnapshotsByChannel(d, channels)
	}()
	go func() {
		defer preloadWG.Done()
		rateChangedByGroup, latestFeeds = loadLatestGroupRateChangesAndFeeds(ctx, d, channels)
	}()
	go func() {
		defer preloadWG.Done()
		db, err := openSub2DB(ctx)
		if err != nil {
			sub2LoadErr = err
			return
		}
		loadedAccounts, err := loadOHLaoAccountKeyBaselines(ctx, db)
		if err != nil {
			sub2LoadErr = err
			return
		}
		sub2DB = db
		accounts = loadedAccounts
	}()
	preloadWG.Wait()

	inputs := ohlaoRealPricingInputs{
		SnapshotsByChannel: snapshotsByChannel,
		RateChangedByGroup: rateChangedByGroup,
		LatestFeeds:        latestFeeds,
	}

	if sub2LoadErr != nil {
		snap := computeOHLaoSamplePricingSnapshot(rates, channels, inputs)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = sub2LoadErr.Error()
		return snap, nil
	}

	var rateItems []ohlaoRateMonitorItem
	if d.ChannelSvc != nil {
		rateItems, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, channelIDs)
	}

	lookbackStart := time.Now().AddDate(0, 0, -ohlaoRealPricingLookback)
	accountIDs := collectMatchedAccountIDs(rateItems)
	lastUsedByAccount, err := loadSub2AccountLatestUsageTimes(ctx, sub2DB, accountIDs, lookbackStart)
	if err != nil {
		snap := computeOHLaoSamplePricingSnapshot(rates, channels, inputs)
		snap.Sub2APIConnected = false
		snap.Sub2APIError = err.Error()
		return snap, nil
	}

	groupKeySources := buildActiveGroupKeySources(rateItems, lastUsedByAccount)
	inputs.GroupSamples = sampleActiveGroupsLatest50(ctx, d, sub2DB, channelByID, groupKeySources, rateChangedByGroup, lookbackStart, forceSync)

	snap := computeOHLaoSamplePricingSnapshot(rates, channels, inputs)
	snap.Sub2APIConnected = true
	return snap, nil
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

func loadLatestGroupRateChangesAndFeeds(
	ctx context.Context,
	d *Deps,
	channels []storage.Channel,
) (map[uint]map[string]time.Time, map[uint]*ohlaoChannelLatestFeed) {
	changedByGroup := map[uint]map[string]time.Time{}
	latestByChannel := map[uint]*ohlaoChannelLatestFeed{}
	if d == nil || d.DB == nil || len(channels) == 0 {
		return changedByGroup, latestByChannel
	}

	chByID := make(map[uint]string, len(channels))
	ids := make([]uint, 0, len(channels))
	for _, ch := range channels {
		chByID[ch.ID] = ch.Name
		ids = append(ids, ch.ID)
	}

	cutoff := time.Now().AddDate(0, 0, -ohlaoRealPricingLookback)
	var rateLogs []storage.RateChangeLog
	if err := d.DB.WithContext(ctx).
		Where("channel_id IN ? AND changed_at >= ?", ids, cutoff).
		Order("changed_at DESC").
		Limit(400).
		Find(&rateLogs).Error; err != nil {
		return changedByGroup, latestByChannel
	}

	for _, log := range rateLogs {
		if log.OldRatio == nil || *log.OldRatio <= 0 || log.NewRatio == *log.OldRatio {
			continue
		}
		normGroup := strings.ToLower(strings.TrimSpace(log.ModelName))
		if normGroup != "" {
			if changedByGroup[log.ChannelID] == nil {
				changedByGroup[log.ChannelID] = map[string]time.Time{}
			}
			if prev, exists := changedByGroup[log.ChannelID][normGroup]; !exists || log.ChangedAt.After(prev) {
				changedByGroup[log.ChannelID][normGroup] = log.ChangedAt
			}
		}

		if _, exists := latestByChannel[log.ChannelID]; !exists {
			kind := "rate_up"
			tag := "涨价"
			if log.NewRatio < *log.OldRatio {
				kind = "rate_down"
				tag = "降价"
			}
			latestByChannel[log.ChannelID] = &ohlaoChannelLatestFeed{
				ChannelID:   log.ChannelID,
				ChannelName: chByID[log.ChannelID],
				Kind:        kind,
				Tag:         tag,
				Text:        fmt.Sprintf("%s · ×%.4g → ×%.4g", strings.TrimSpace(log.ModelName), *log.OldRatio, log.NewRatio),
				OccurredAt:  log.ChangedAt,
			}
		}
	}

	return changedByGroup, latestByChannel
}

func collectMatchedAccountIDs(items []ohlaoRateMonitorItem) []int64 {
	seen := make(map[int64]bool, len(items))
	out := make([]int64, 0, len(items))
	for _, it := range items {
		if !it.Matched || it.AccountID <= 0 || seen[it.AccountID] {
			continue
		}
		seen[it.AccountID] = true
		out = append(out, it.AccountID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func loadSub2AccountLatestUsageTimes(ctx context.Context, db *sql.DB, accountIDs []int64, since time.Time) (map[int64]time.Time, error) {
	out := map[int64]time.Time{}
	if db == nil || len(accountIDs) == 0 {
		return out, nil
	}
	uniqueIDs := dedupePositiveAccountIDs(accountIDs)
	if len(uniqueIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, loadSub2AccountLatestUsageTimesSQL, pq.Array(uniqueIDs), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var accID int64
		var lastAt time.Time
		if scanErr := rows.Scan(&accID, &lastAt); scanErr == nil && accID > 0 {
			out[accID] = lastAt
		}
	}
	return out, rows.Err()
}

const loadSub2AccountLatestUsageTimesSQL = `
	SELECT a.id AS account_id, u.created_at AS last_used_at
	FROM unnest($1::bigint[]) AS a(id)
	CROSS JOIN LATERAL (
		SELECT created_at
		FROM usage_logs
		WHERE account_id = a.id
		  AND created_at >= $2
		  AND total_cost > 0
		ORDER BY created_at DESC
		LIMIT 1
	) u
`

func dedupePositiveAccountIDs(accountIDs []int64) []int64 {
	seen := make(map[int64]struct{}, len(accountIDs))
	out := make([]int64, 0, len(accountIDs))
	for _, id := range accountIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func buildActiveGroupKeySources(items []ohlaoRateMonitorItem, lastUsedByAccount map[int64]time.Time) map[uint]map[string][]*activeGroupKeySource {
	type keyIdentity struct {
		channelID uint
		group     string
		upKeyID   int64
	}
	merged := map[keyIdentity]*activeGroupKeySource{}
	for _, it := range items {
		if !it.Matched || it.UpstreamRatio == nil || *it.UpstreamRatio <= 0 || it.AccountID <= 0 {
			continue
		}
		if it.UpstreamKeyID <= 0 {
			continue
		}
		lastUsed, active := lastUsedByAccount[it.AccountID]
		if !active {
			continue
		}
		gName := strings.TrimSpace(it.UpstreamGroup)
		if gName == "" {
			gName = "默认分组"
		}
		id := keyIdentity{channelID: it.ChannelID, group: gName, upKeyID: it.UpstreamKeyID}
		entry := merged[id]
		if entry == nil {
			entry = &activeGroupKeySource{
				ChannelID:     it.ChannelID,
				UpstreamKeyID: it.UpstreamKeyID,
				KeyName:       strings.TrimSpace(it.UpstreamKeyName),
				GroupName:     gName,
				NominalRatio:  *it.UpstreamRatio,
			}
			merged[id] = entry
		}
		entry.AccountIDs = appendUniqueInt64(entry.AccountIDs, it.AccountID)
		if lastUsed.After(entry.LatestActivity) {
			entry.LatestActivity = lastUsed
		}
	}

	byChannelGroup := map[uint]map[string][]*activeGroupKeySource{}
	for _, src := range merged {
		if byChannelGroup[src.ChannelID] == nil {
			byChannelGroup[src.ChannelID] = map[string][]*activeGroupKeySource{}
		}
		byChannelGroup[src.ChannelID][src.GroupName] = append(byChannelGroup[src.ChannelID][src.GroupName], src)
	}
	for _, groupMap := range byChannelGroup {
		for gName, list := range groupMap {
			sort.SliceStable(list, func(i, j int) bool {
				return list[i].LatestActivity.After(list[j].LatestActivity)
			})
			groupMap[gName] = list
		}
	}
	return byChannelGroup
}

func effectiveGroupSampleSince(
	channelID uint,
	groupName string,
	lookbackStart time.Time,
	rateChangedByGroup map[uint]map[string]time.Time,
) (time.Time, *time.Time) {
	if grpMap := rateChangedByGroup[channelID]; grpMap != nil {
		if changedAt, ok := grpMap[strings.ToLower(strings.TrimSpace(groupName))]; ok && changedAt.After(lookbackStart) {
			since := changedAt.Add(5 * time.Second)
			cp := changedAt
			return since, &cp
		}
	}
	return lookbackStart, nil
}

func loadLocalChannelUsageSampleFallback(
	ctx context.Context,
	d *Deps,
	channelID uint,
	apiKeyID int64,
	since time.Time,
	limit int,
) []connector.UsageRecord {
	if d == nil || d.DB == nil || apiKeyID <= 0 {
		return nil
	}
	var rows []storage.ChannelUsageRecord
	if err := d.DB.WithContext(ctx).
		Where("channel_id = ? AND api_key_id = ? AND actual_cost > 0 AND occurred_at >= ?", channelID, apiKeyID, since).
		Order("occurred_at DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]connector.UsageRecord, 0, len(rows))
	for _, r := range rows {
		c := r.Cost
		if c <= 0 {
			c = r.ActualCost
		}
		out = append(out, connector.UsageRecord{
			UpstreamID: r.UpstreamUsageID, RequestID: r.RequestID, Model: r.Model,
			APIKeyID:   r.APIKeyID,
			ActualCost: r.ActualCost,
			Cost:       c,
			CreatedAt:  r.OccurredAt,
		})
	}
	return out
}

func loadSub2RecentRowsForAccounts(
	ctx context.Context,
	db *sql.DB,
	accountIDs []int64,
	since time.Time,
	until time.Time,
	limit int,
) ([]sub2RecentUsageRow, error) {
	if db == nil || len(accountIDs) == 0 || limit <= 0 {
		return nil, nil
	}
	reqIDExpr := "''"
	if ulExists, ulReadable, ulTable, ulErr := probeSub2TableColumns(ctx, db, "usage_logs", "upstream_request_id"); ulErr == nil && ulTable && ulExists["upstream_request_id"] {
		if !ulReadable["upstream_request_id"] {
			return nil, errors.New("主站数据库只读权限不足：缺少 usage_logs(upstream_request_id) 的 SELECT 权限")
		}
		reqIDExpr = "COALESCE(upstream_request_id::text, '')"
	}
	rows, err := db.QueryContext(ctx, `
		SELECT
			account_id,
			`+reqIDExpr+`, COALESCE(NULLIF(BTRIM(upstream_model),''),model,''),
			COALESCE(group_id, 0),
			EXISTS (SELECT 1 FROM users u WHERE u.id = usage_logs.user_id AND lower(coalesce(u.email, '')) = ANY($5)),
			subscription_id IS NOT NULL,
			total_cost::double precision,
			actual_cost::double precision,
			COALESCE(
				COALESCE(input_tokens, 0) +
				COALESCE(output_tokens, 0) +
				COALESCE(cache_read_tokens, 0) +
				COALESCE(cache_creation_tokens, 0) +
				COALESCE(cache_creation_5m_tokens, 0) +
				COALESCE(cache_creation_1h_tokens, 0),
				0
			) AS tok,
			COALESCE(input_tokens, 0) + COALESCE(cache_read_tokens, 0) + COALESCE(cache_creation_tokens, 0) AS ctx_tok,
			COALESCE(NULLIF(BTRIM(requested_model), ''), NULLIF(BTRIM(upstream_model), ''), NULLIF(BTRIM(model), ''), 'unknown') AS mdl,
			LOWER(COALESCE(NULLIF(BTRIM(billing_mode), ''), 'token')) AS billing_mode,
			COALESCE(billing_type, 0) AS billing_type,
			COALESCE(image_count, 0) AS image_count,
			COALESCE(video_count, 0) AS video_count,
			COALESCE(long_context_billing_applied, false) AS long_context_billing_applied,
			LOWER(COALESCE(NULLIF(BTRIM(service_tier), ''), '')) AS service_tier,
			created_at
		FROM usage_logs
		WHERE account_id = ANY($1)
		  AND total_cost > 0
		  AND created_at >= $2
		  AND created_at <= $3
		ORDER BY created_at DESC
		LIMIT $4
	`, pq.Array(accountIDs), since, until, limit, pq.Array(ohlaoInternalUserEmails()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]sub2RecentUsageRow, 0, limit)
	for rows.Next() {
		var r sub2RecentUsageRow
		if scanErr := rows.Scan(
			&r.AccountID, &r.UpstreamRequestID, &r.UpstreamModel,
			&r.GroupID,
			&r.InternalUser,
			&r.Subscription,
			&r.TotalCost,
			&r.ActualCost,
			&r.Tokens,
			&r.ContextTokens,
			&r.ModelName,
			&r.BillingMode,
			&r.BillingType,
			&r.ImageCount,
			&r.VideoCount,
			&r.LongContextApplied,
			&r.ServiceTier,
			&r.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type matchedUsagePair struct {
	nominalRatio  float64
	upstreamKeyID int64
	up            connector.UsageRecord
	sub           sub2RecentUsageRow
}

func isNonTokenMeteredRow(s sub2RecentUsageRow) bool {
	switch strings.ToLower(strings.TrimSpace(s.BillingMode)) {
	case "image", "video", "per_request", "per_call":
		return true
	}
	if s.ImageCount > 0 || s.VideoCount > 0 {
		return true
	}
	if s.Tokens == 0 {
		lowerModel := strings.ToLower(strings.TrimSpace(s.ModelName))
		for _, kw := range []string{"image", "imagen", "banana", "flux", "midjourney", "seedream", "sora", "veo", "kling"} {
			if strings.Contains(lowerModel, kw) {
				return true
			}
		}
	}
	return false
}

func isPremiumTieredTokenRow(s sub2RecentUsageRow) bool {
	if s.LongContextApplied || s.ContextTokens >= 128000 {
		return true
	}
	tier := strings.ToLower(strings.TrimSpace(s.ServiceTier))
	if tier != "" && tier != "default" && tier != "standard" {
		return true
	}
	lowerModel := strings.ToLower(strings.TrimSpace(s.ModelName))
	return strings.Contains(lowerModel, "ultrafast") || strings.Contains(lowerModel, "-fast")
}

func looksLikeMediaGroupName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range []string{"image", "生图", "绘画", "视频", "banana", "video", "flux", "midjourney"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func pairUpstreamWithSub2Rows(upRecs []connector.UsageRecord, subRows []sub2RecentUsageRow, maxSkew time.Duration) []matchedUsagePair {
	if len(upRecs) == 0 || len(subRows) == 0 {
		return nil
	}
	// Reserve unique request IDs first. Count both sides of each remaining
	// match before selecting anything: greedy removal hides competition.
	type choice struct{ count, index int }
	picked := make([]int, len(upRecs))
	used := make([]bool, len(subRows))
	for _, exact := range []bool{true, false} {
		up := make([]choice, len(upRecs))
		sub := make([]int, len(subRows))
		for i, u := range upRecs {
			if picked[i] != 0 || u.CreatedAt.IsZero() {
				continue
			}
			for j, s := range subRows {
				if used[j] || s.CreatedAt.IsZero() || u.CreatedAt.Sub(s.CreatedAt).Abs() > maxSkew {
					continue
				}
				uid, sid := strings.TrimSpace(u.RequestID), strings.TrimSpace(s.UpstreamRequestID)
				if uid != "" && sid != "" {
					if !exact || uid != sid {
						continue
					}
				} else if exact || (u.Model != "" && s.UpstreamModel != "" && u.Model != s.UpstreamModel) {
					continue
				}
				up[i].count++
				up[i].index = j
				sub[j]++
			}
		}
		for i, c := range up {
			if c.count == 1 && sub[c.index] == 1 {
				picked[i] = c.index + 1
				used[c.index] = true
			}
		}
	}
	var out []matchedUsagePair
	for i, j := range picked {
		if j > 0 {
			out = append(out, matchedUsagePair{up: upRecs[i], sub: subRows[j-1]})
		}
	}
	return out
}

func sampleActiveGroupsLatest50(
	ctx context.Context,
	d *Deps,
	sub2DB *sql.DB,
	channelByID map[uint]storage.Channel,
	byChannelGroup map[uint]map[string][]*activeGroupKeySource,
	rateChangedByGroup map[uint]map[string]time.Time,
	lookbackStart time.Time,
	forceSync bool,
) []ohlaoSampledGroupResult {
	type groupTask struct {
		channel   storage.Channel
		groupName string
		keys      []*activeGroupKeySource
	}
	var tasks []groupTask
	for chID, gMap := range byChannelGroup {
		ch, ok := channelByID[chID]
		if !ok {
			continue
		}
		for gName, list := range gMap {
			if len(list) == 0 {
				continue
			}

			tasks = append(tasks, groupTask{
				channel:   ch,
				groupName: gName,
				keys:      list,
			})
		}
	}
	if len(tasks) == 0 {
		return nil
	}

	// 按渠道准备连接器会话（复用，避免每个分组重复登录）
	type chanConn struct {
		resolved   *connector.Channel
		sampler    connector.RecentKeyUsageSampler
		session    *connector.AuthSession
		costFactor float64
	}
	connsByChannel := map[uint]*chanConn{}
	var connMu sync.Mutex
	seenChans := make([]storage.Channel, 0, len(channelByID))
	seenMap := map[uint]bool{}
	for _, t := range tasks {
		if !seenMap[t.channel.ID] {
			seenMap[t.channel.ID] = true
			seenChans = append(seenChans, t.channel)
		}
	}

	prepCtx, prepCancel := context.WithTimeout(ctx, 10*time.Second)
	runChannelBatch(prepCtx, d, seenChans, func(ch storage.Channel) {
		if d.ChannelSvc == nil {
			return
		}
		cCtx, cCancel := context.WithTimeout(prepCtx, 5*time.Second)
		defer cCancel()
		resolved, conn, err := channelservice.PrepareConnector(cCtx, d.ChannelSvc, &ch)
		if err != nil {
			return
		}
		sampler, ok := conn.(connector.RecentKeyUsageSampler)
		if !ok {
			return
		}
		session, err := d.ChannelSvc.EnsureSession(cCtx, &ch, resolved, conn)
		if err != nil {
			return
		}
		factor := 0.0
		if provider, ok := conn.(connector.QuotaCostFactorProvider); ok {
			factor, _ = provider.QuotaCostFactor(cCtx, resolved, session)
		}
		connMu.Lock()
		connsByChannel[ch.ID] = &chanConn{resolved: resolved, sampler: sampler, session: session, costFactor: factor}
		connMu.Unlock()
	})
	prepCancel()

	sampleCtx, sampleCancel := context.WithTimeout(ctx, 15*time.Second)
	defer sampleCancel()

	results := make([]ohlaoSampledGroupResult, 0, len(tasks))
	var resMu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	var pendingCostHints []storage.OHLaoAutopilotAction
	d.DB.WithContext(ctx).Where("status = ? AND kind IN ?", autopilotStatusPending, []string{autopilotKindRealCostSurge, autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindMarginObservation}).Find(&pendingCostHints)

	for _, t := range tasks {
		wg.Add(1)
		go func(task groupTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-sampleCtx.Done():
				return
			}

			since, changedAt := effectiveGroupSampleSince(task.channel.ID, task.groupName, lookbackStart, rateChangedByGroup)
			agg := ohlaoSampledGroupResult{
				ChannelID:     task.channel.ID,
				GroupName:     task.groupName,
				NominalRatio:  task.keys[0].NominalRatio,
				RateChangedAt: changedAt,
			}
			modelsSet := map[string]bool{}
			samplePointsDesc := make([]float64, 0, ohlaoRealPricingSampleLimit)

			connMu.Lock()
			cc := connsByChannel[task.channel.ID]
			connMu.Unlock()

			loadPairs := func(limit int) ([]matchedUsagePair, bool) {
				allPairs := make([]matchedUsagePair, 0, limit*len(task.keys))
				complete := true
				for _, src := range task.keys {
					if src.LatestActivity.Before(since) {
						continue
					}

					localRecs := loadLocalChannelUsageSampleFallback(sampleCtx, d, task.channel.ID, src.UpstreamKeyID, since, limit)
					// Historical cache rows contain rounded Cost. Rebuild from raw cost only with a verified conversion.
					if cc != nil && cc.costFactor > 0 {
						for i := range localRecs {
							localRecs[i].Cost = localRecs[i].ActualCost * cc.costFactor
						}
					} else {
						localRecs = nil
					}
					upRecs := localRecs
					needLive := forceSync || len(localRecs) < limit || src.LatestActivity.Sub(localRecs[0].CreatedAt) > 10*time.Minute
					if needLive && cc == nil {
						complete = false
					}
					if needLive && cc != nil {
						pCtx, pCancel := context.WithTimeout(sampleCtx, 4*time.Second)
						liveRecs, err := cc.sampler.SampleRecentKeyUsage(pCtx, cc.resolved, cc.session, src.UpstreamKeyID, src.KeyName, since, limit)
						pCancel()
						if err == nil {
							upRecs = liveRecs
						} else {
							complete = false
						}
					}
					if cc == nil || cc.costFactor <= 0 {
						complete = false
					}
					if len(upRecs) == 0 {
						continue
					}

					tMin, tMax := upRecs[0].CreatedAt, upRecs[0].CreatedAt
					for _, u := range upRecs[1:] {
						if u.CreatedAt.Before(tMin) {
							tMin = u.CreatedAt
						}
						if u.CreatedAt.After(tMax) {
							tMax = u.CreatedAt
						}
					}
					winStart := tMin.Add(-30 * time.Second)
					if sinceFloor := since.Add(-30 * time.Second); sinceFloor.After(winStart) {
						winStart = sinceFloor
					}
					subRows, err := loadSub2RecentRowsForAccounts(sampleCtx, sub2DB, src.AccountIDs, winStart, tMax.Add(30*time.Second), len(upRecs)*2+20)
					if err != nil || len(subRows) == 0 || len(subRows) == len(upRecs)*2+20 { // Truncation prevents proving uniqueness.
						complete = false
						continue
					}

					pairs := pairUpstreamWithSub2Rows(upRecs, subRows, 25*time.Second)
					if len(pairs) != len(upRecs) {
						complete = false
					}
					for _, pair := range pairs {
						// Neither side may precede the current rate-change boundary.
						if pair.up.CreatedAt.Before(since) || pair.sub.CreatedAt.Before(since) {
							continue
						}
						pair.nominalRatio = src.NominalRatio
						pair.upstreamKeyID = src.UpstreamKeyID
						allPairs = append(allPairs, pair)
					}
				}
				sort.SliceStable(allPairs, func(i, j int) bool { return allPairs[i].sub.CreatedAt.After(allPairs[j].sub.CreatedAt) })
				return allPairs, complete
			}
			allPairs, _ := loadPairs(ohlaoRealPricingSampleLimit)
			quickPairs := allPairs
			if len(quickPairs) > ohlaoRealPricingSampleLimit {
				quickPairs = quickPairs[:ohlaoRealPricingSampleLimit]
			}
			agg.CustomerSamples = customerCostSamples(quickPairs)
			needsReview := needsCustomerCostReview(agg.CustomerSamples, effectiveChannelQuotaCNYRate(task.channel, defaultQuotaCNY), localQuotaCNY, policy)
			for _, hint := range pendingCostHints {
				if hint.ChannelID != task.channel.ID {
					continue
				}
				for _, src := range task.keys {
					if hint.UpstreamKeyID == 0 || hint.UpstreamKeyID == src.UpstreamKeyID {
						needsReview = true
					}
				}
			}
			if needsReview {
				reviewPairs, complete := loadPairs(ohlaoCustomerReviewLimit)
				if complete {
					agg.CustomerSamples = customerCostSamples(reviewPairs)
				}
				for i := range agg.CustomerSamples {
					agg.CustomerSamples[i].ReviewRequested = true
					agg.CustomerSamples[i].ReviewComplete = complete
					agg.CustomerSamples[i].SampleLimit = ohlaoCustomerReviewLimit
				}
			}
			if len(allPairs) > ohlaoRealPricingSampleLimit {
				allPairs = allPairs[:ohlaoRealPricingSampleLimit]
			}
			for _, pair := range allPairs {
				u := pair.up
				s := pair.sub
				upCost := math.Max(0, u.Cost)
				rawCost := math.Max(0, u.ActualCost)
				if rawCost <= 0 {
					rawCost = upCost
				}
				agg.RawCapturedQuota += rawCost
				agg.SampledKeyIDs = appendUniqueInt64(agg.SampledKeyIDs, pair.upstreamKeyID)
				subTotal := math.Max(0, s.TotalCost)
				agg.CapturedUpstreamQuota += upCost
				agg.OfficialCostUSD += subTotal
				agg.CustomerBilledQuota += math.Max(0, s.ActualCost)
				agg.TotalTokens += s.Tokens
				agg.SampledRequests++
				if s.ModelName != "" {
					modelsSet[s.ModelName] = true
				}
				if isNonTokenMeteredRow(s) {
					agg.PerUnitRequests++
					agg.PerUnitCapturedQuota += upCost
				} else {
					agg.TokenSampledRequests++
					agg.TokenCapturedQuota += upCost
					agg.TokenRawQuota += rawCost
					agg.TokenNominalQuota += subTotal * pair.nominalRatio
					if rawCost > 0 {
						agg.TokenExpectedQuota += subTotal * pair.nominalRatio * upCost / rawCost
					}
					agg.TokenOfficialCostUSD += subTotal
					if isPremiumTieredTokenRow(s) {
						agg.HasPremiumTieredRequests = true
					}
					if subTotal > 0.0001 && upCost > 0 {
						perRatio := rawCost / subTotal
						if perRatio > 0 && perRatio <= 10 {
							samplePointsDesc = append(samplePointsDesc, perRatio)
						}
					}
				}
				if agg.LatestAt.IsZero() || s.CreatedAt.After(agg.LatestAt) {
					agg.LatestAt = s.CreatedAt
				}
				if agg.EarliestAt.IsZero() || s.CreatedAt.Before(agg.EarliestAt) {
					agg.EarliestAt = s.CreatedAt
				}
			}
			agg.ModelCount = len(modelsSet)
			// 转为时间正序，供迷你折线使用
			for i := len(samplePointsDesc) - 1; i >= 0; i-- {
				agg.SampleRatios = append(agg.SampleRatios, samplePointsDesc[i])
			}
			if agg.SampledRequests > 0 {
				resMu.Lock()
				results = append(results, agg)
				resMu.Unlock()
			}
		}(t)
	}

	wg.Wait()
	return results
}

func computeOHLaoSamplePricingSnapshot(
	rates ohlaoRealPricingExchangeRates,
	channels []storage.Channel,
	inputs ohlaoRealPricingInputs,
) ohlaoRealModelPricingSnapshot {
	todayStr := time.Now().In(ohlaoBillingLocation()).Format("2006-01-02")
	snap := ohlaoRealModelPricingSnapshot{
		RangeKey:      "latest_50",
		RangeLabel:    "最新倍率 · 每组近50次",
		RangeStart:    todayStr,
		RangeEnd:      todayStr,
		SampleLimit:   ohlaoRealPricingSampleLimit,
		GeneratedAt:   time.Now(),
		ExchangeRates: rates,
		Channels:      []ohlaoRealChannelPricingSummary{},
	}

	samplesByChannel := map[uint][]ohlaoSampledGroupResult{}
	var minSampleTime, maxSampleTime time.Time
	for _, gs := range inputs.GroupSamples {
		samplesByChannel[gs.ChannelID] = append(samplesByChannel[gs.ChannelID], gs)
		if !gs.EarliestAt.IsZero() && (minSampleTime.IsZero() || gs.EarliestAt.Before(minSampleTime)) {
			minSampleTime = gs.EarliestAt
		}
		if !gs.LatestAt.IsZero() && (maxSampleTime.IsZero() || gs.LatestAt.After(maxSampleTime)) {
			maxSampleTime = gs.LatestAt
		}
	}
	if !minSampleTime.IsZero() {
		snap.RangeStart = minSampleTime.In(ohlaoBillingLocation()).Format("2006-01-02")
	}
	if !maxSampleTime.IsZero() {
		snap.RangeEnd = maxSampleTime.In(ohlaoBillingLocation()).Format("2006-01-02")
	}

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

		samples := samplesByChannel[ch.ID]
		snaps := inputs.SnapshotsByChannel[ch.ID]
		changedMap := inputs.RateChangedByGroup[ch.ID]

		var (
			capturedQuota    float64
			rawCapturedQuota float64
			rawExpectedQuota float64
			expectedQuota    float64
			chanOfficialUSD  float64
			chanBilledQuota  float64
			chanRequests     int64
			chanTotalTokens  int64
			chanModelCount   int
			trendPoints      []float64
		)

		type sampledGroupMeta struct {
			tokenReqs      int64
			tokenOverQuota float64
			hasPremium     bool
		}
		groupMetaMap := map[string]sampledGroupMeta{}
		seenGroupNames := map[string]bool{}
		groupList := make([]ohlaoRealChannelGroupBreakdown, 0, len(samples)+len(snaps))

		for _, gs := range samples {
			norm := strings.ToLower(strings.TrimSpace(gs.GroupName))
			seenGroupNames[norm] = true
			capturedQuota += math.Max(0, gs.CapturedUpstreamQuota)
			rawCaptured := gs.RawCapturedQuota
			if rawCaptured <= 0 {
				rawCaptured = gs.CapturedUpstreamQuota
			}
			rawCapturedQuota += rawCaptured
			chanOfficialUSD += math.Max(0, gs.OfficialCostUSD)
			chanBilledQuota += math.Max(0, gs.CustomerBilledQuota)
			chanRequests += gs.SampledRequests
			chanTotalTokens += gs.TotalTokens
			chanModelCount += gs.ModelCount

			tokenReqs := gs.TokenSampledRequests
			tokenCap := gs.TokenCapturedQuota
			tokenOff := gs.TokenOfficialCostUSD
			if tokenReqs == 0 && gs.PerUnitRequests == 0 && gs.SampledRequests > 0 {
				tokenReqs = gs.SampledRequests
				tokenCap = gs.CapturedUpstreamQuota
				tokenOff = gs.OfficialCostUSD
			}

			tokenRaw := gs.TokenRawQuota
			if tokenRaw <= 0 {
				tokenRaw = tokenCap
			}
			nominalQuota := gs.TokenNominalQuota
			if nominalQuota <= 0 {
				nominalQuota = tokenOff * gs.NominalRatio
			}
			nominalRatio := gs.NominalRatio
			if tokenOff > 0 {
				nominalRatio = nominalQuota / tokenOff
			}
			rawExpectedQuota += nominalQuota + math.Max(0, rawCaptured-tokenRaw)

			var (
				billingKind    string
				avgUnitCostPtr *float64
				perUnitReqs    int64
				expQ           float64
				grpRealPtr     *float64
				grpDriftPtr    *float64
				grpDiscountPtr *float64
			)

			if tokenReqs == 0 && gs.PerUnitRequests > 0 {
				billingKind = "per_unit"
				avgUnitCostPtr = positiveDivPtr(gs.PerUnitCapturedQuota, float64(gs.PerUnitRequests))
				perUnitReqs = gs.PerUnitRequests
				expQ = math.Max(0, gs.CapturedUpstreamQuota)
			} else {
				billingKind = "token"
				if gs.PerUnitRequests > 0 {
					perUnitReqs = gs.PerUnitRequests
					avgUnitCostPtr = positiveDivPtr(gs.PerUnitCapturedQuota, float64(gs.PerUnitRequests))
				}
				expectedToken := gs.TokenExpectedQuota
				if expectedToken <= 0 {
					expectedToken = nominalQuota
				}
				expQ = expectedToken + math.Max(0, gs.PerUnitCapturedQuota)
				if tokenOff > 0 && tokenCap > 0 {
					rr := tokenRaw / tokenOff
					grpRealPtr = floatPtr6(rr)
					if rates.OfficialUSDCNYRate > 0 {
						grpDiscountPtr = floatPtr6(((tokenCap / tokenOff) * effectiveQuotaCNY) / rates.OfficialUSDCNYRate)
					}
					if gs.NominalRatio > 0 {
						drift := ((rr - nominalRatio) / nominalRatio) * 100
						dRounded := math.Round(drift*100) / 100
						grpDriftPtr = &dRounded
					}
				} else if gs.NominalRatio > 0 && rates.OfficialUSDCNYRate > 0 {
					grpDiscountPtr = floatPtr6((gs.NominalRatio * effectiveQuotaCNY) / rates.OfficialUSDCNYRate)
				}
			}

			expectedQuota += expQ
			groupMetaMap[norm] = sampledGroupMeta{
				tokenReqs:      tokenReqs,
				tokenOverQuota: tokenRaw - nominalQuota,
				hasPremium:     gs.HasPremiumTieredRequests,
			}

			groupList = append(groupList, ohlaoRealChannelGroupBreakdown{
				CustomerSamples:          gs.CustomerSamples,
				GroupName:                gs.GroupName,
				BillingKind:              billingKind,
				AvgUnitCost:              avgUnitCostPtr,
				PerUnitRequests:          perUnitReqs,
				UpstreamRatio:            math.Round(nominalRatio*10000) / 10000,
				TokenRequests:            tokenReqs,
				TokenOfficialCostUSD:     tokenOff,
				EffectiveRealRatio:       positiveDivPtr(tokenCap*effectiveQuotaCNY, tokenOff*rates.LocalQuotaCNYRate),
				HasPremiumTieredRequests: gs.HasPremiumTieredRequests,
				SampledKeyIDs:            gs.SampledKeyIDs,
				LatestSampleAt:           gs.LatestAt,
				RealUpstreamRatio:        grpRealPtr,
				RatioDriftPct:            grpDriftPtr,
				CapturedUpstreamQuota:    roundPricing6(gs.CapturedUpstreamQuota),
				ExpectedUpstreamQuota:    roundPricing6(expQ),
				OfficialCostUSD:          roundPricing6(gs.OfficialCostUSD),
				OfficialDiscountRatio:    grpDiscountPtr,
				Requests:                 gs.SampledRequests,
				SampleLimit:              ohlaoRealPricingSampleLimit,
				RateChangedAt:            gs.RateChangedAt,
			})
			trendPoints = append(trendPoints, gs.SampleRatios...)
		}

		// 补齐该上游当前暂未命中流量的其他分组胶囊
		for _, rs := range snaps {
			gName := strings.TrimSpace(rs.ModelName)
			if gName == "" || rs.Ratio <= 0 {
				continue
			}
			norm := strings.ToLower(gName)
			if seenGroupNames[norm] {
				continue
			}
			seenGroupNames[norm] = true
			var changedAtPtr *time.Time
			if changedMap != nil {
				if tChanged, ok := changedMap[norm]; ok {
					cp := tChanged
					changedAtPtr = &cp
				}
			}
			bKind := "token"
			if looksLikeMediaGroupName(gName) {
				bKind = "per_unit"
			}
			groupList = append(groupList, ohlaoRealChannelGroupBreakdown{
				GroupName:             gName,
				BillingKind:           bKind,
				UpstreamRatio:         math.Round(rs.Ratio*10000) / 10000,
				OfficialDiscountRatio: positiveDivPtr(rs.Ratio*effectiveQuotaCNY, rates.OfficialUSDCNYRate),
				Requests:              0,
				SampleLimit:           ohlaoRealPricingSampleLimit,
				RateChangedAt:         changedAtPtr,
			})
		}

		if chanOfficialUSD > 0 {
			for i := range groupList {
				if groupList[i].OfficialCostUSD > 0 {
					groupList[i].SharePct = math.Round((groupList[i].OfficialCostUSD/chanOfficialUSD)*1000) / 10
				}
			}
		}

		sort.SliceStable(groupList, func(i, j int) bool {
			if (groupList[i].Requests > 0) != (groupList[j].Requests > 0) {
				return groupList[i].Requests > 0
			}
			di := math.Abs(derefFloat(groupList[i].RatioDriftPct))
			dj := math.Abs(derefFloat(groupList[j].RatioDriftPct))
			if groupList[i].Requests >= 5 && groupList[j].Requests >= 5 && math.Abs(di-dj) > 0.1 {
				return di > dj
			}
			if groupList[i].Requests != groupList[j].Requests {
				return groupList[i].Requests > groupList[j].Requests
			}
			if groupList[i].UpstreamRatio != groupList[j].UpstreamRatio {
				return groupList[i].UpstreamRatio < groupList[j].UpstreamRatio
			}
			return groupList[i].GroupName < groupList[j].GroupName
		})

		if len(trendPoints) > 24 {
			trendPoints = trendPoints[len(trendPoints)-24:]
		}
		dailyTrend := make([]float64, 0, len(trendPoints))
		for _, p := range trendPoints {
			dailyTrend = append(dailyTrend, roundPricing6(p))
		}

		var (
			nominalPtr          *float64
			realRatioPtr        *float64
			driftPctPtr         *float64
			cnyPerOfficialPtr   *float64
			officialDiscountPtr *float64
		)
		pricingSource := "nominal_fallback"
		if chanOfficialUSD > 0 && expectedQuota > 0 {
			nominalPtr = floatPtr6(rawExpectedQuota / chanOfficialUSD)
		}
		if capturedQuota > 0 && chanOfficialUSD > 0 {
			pricingSource = "real_capture"
			realRatio := rawCapturedQuota / chanOfficialUSD
			realRatioPtr = floatPtr6(realRatio)
			cnyPerOfficial := capturedQuota / chanOfficialUSD * effectiveQuotaCNY
			cnyPerOfficialPtr = floatPtr6(cnyPerOfficial)
			if rates.OfficialUSDCNYRate > 0 {
				officialDiscountPtr = floatPtr6(cnyPerOfficial / rates.OfficialUSDCNYRate)
			}
			if expectedQuota > 0 {
				drift := ((rawCapturedQuota - rawExpectedQuota) / rawExpectedQuota) * 100
				driftRounded := math.Round(drift*100) / 100
				driftPctPtr = &driftRounded
			}
			realCaptureChannels++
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

		// 判定异常/波动：剥离按次计费，过滤微额进位噪音，兼容 272K 长上下文与 Fast 极速计费波动
		reasons := []string{}
		healthStatus := "healthy"
		if chanRequests == 0 || chanOfficialUSD <= 0 {
			healthStatus = "idle"
		} else {
			var worstOverGroup, worstWarnGroup string
			var worstOverDrift, worstWarnDrift float64
			var channelHasPremium bool
			for _, g := range groupList {
				if g.BillingKind == "per_unit" || g.RatioDriftPct == nil {
					continue
				}
				meta := groupMetaMap[strings.ToLower(strings.TrimSpace(g.GroupName))]
				if meta.hasPremium && g.Requests > 0 {
					channelHasPremium = true
				}
				if meta.tokenReqs < 10 || meta.tokenOverQuota < 0.05 {
					continue
				}
				warnDrift := 25.0
				abnormalDrift := 38.0
				if meta.hasPremium {
					warnDrift = 65.0
					abnormalDrift = 90.0
				}
				if *g.RatioDriftPct > abnormalDrift && *g.RatioDriftPct > worstOverDrift {
					worstOverDrift = *g.RatioDriftPct
					worstOverGroup = g.GroupName
				} else if *g.RatioDriftPct > warnDrift && *g.RatioDriftPct > worstWarnDrift {
					worstWarnDrift = *g.RatioDriftPct
					worstWarnGroup = g.GroupName
				}
			}

			channelOverQuota := capturedQuota - expectedQuota
			chanWarnDrift := 20.0
			chanAbnormalDrift := 35.0
			if channelHasPremium {
				chanWarnDrift = 45.0
				chanAbnormalDrift = 65.0
			}
			if worstOverGroup != "" {
				healthStatus = "abnormal"
				driftAlertChannels++
				reasons = append(reasons, fmt.Sprintf("%s 实测偏高 +%.1f%%", worstOverGroup, worstOverDrift))
			} else if driftPctPtr != nil && *driftPctPtr > chanAbnormalDrift && channelOverQuota >= 0.10 {
				healthStatus = "abnormal"
				driftAlertChannels++
				reasons = append(reasons, fmt.Sprintf("样本实扣偏高 +%.1f%%", *driftPctPtr))
			}
			if chanProfitRate != nil && *chanProfitRate < -0.05 && profitCNY <= -0.50 {
				healthStatus = "abnormal"
				reasons = append(reasons, "样本毛利倒挂")
			}

			if healthStatus != "abnormal" {
				if worstWarnGroup != "" {
					healthStatus = "fluctuating"
					reasons = append(reasons, fmt.Sprintf("%s 实测偏高 +%.1f%%", worstWarnGroup, worstWarnDrift))
				} else if driftPctPtr != nil && *driftPctPtr >= chanWarnDrift && channelOverQuota >= 0.05 {
					healthStatus = "fluctuating"
					reasons = append(reasons, fmt.Sprintf("实测偏差 %+.1f%%", *driftPctPtr))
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
			CostSource:            "recent_50_sample",
			CoverageIncomplete:    false,
			HealthStatus:          healthStatus,
			AbnormalReasons:       reasons,
			Requests:              chanRequests,
			TotalTokens:           chanTotalTokens,
			ModelCount:            chanModelCount,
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
		if channelSummaries[i].Requests != channelSummaries[j].Requests {
			return channelSummaries[i].Requests > channelSummaries[j].Requests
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

func derefFloat(ptr *float64) float64 {
	if ptr == nil {
		return 0
	}
	return *ptr
}
