package api

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestComputeOHLaoRealModelPricingMultiGroupAggregation(t *testing.T) {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{
		Key:        "7d",
		Label:      "近7天",
		Start:      dayStart.AddDate(0, 0, -7),
		End:        dayStart,
		StartLabel: dayStart.AddDate(0, 0, -7).Format("2006-01-02"),
		EndLabel:   dayStart.AddDate(0, 0, -1).Format("2006-01-02"),
	}
	day1 := dayStart.AddDate(0, 0, -2).Format("2006-01-02")
	day2 := dayStart.AddDate(0, 0, -1).Format("2006-01-02")

	rates := ohlaoRealPricingExchangeRates{
		DefaultQuotaCNYRate: config.DefaultQuotaCNYRateDefault, // 1.0 RMB
		LocalQuotaCNYRate:   config.LocalQuotaCNYRateDefault,   // 1.0 RMB
		OfficialUSDCNYRate:  config.OfficialUSDCNYRateDefault,  // 7.25 RMB
	}

	customCNY := 0.80
	channels := []storage.Channel{
		{
			ID:           1,
			Name:         "Z-API",
			Type:         storage.ChannelTypeNewAPI,
			SiteURL:      "https://api.z.example.com",
			DiscountRate: 1.0,
		},
		{
			ID:           2,
			Name:         "InflatedUpstream",
			Type:         storage.ChannelTypeSub2API,
			SiteURL:      "https://bad.example.com",
			DiscountRate: 1.0,
			QuotaCNYRate: &customCNY,
		},
		{
			ID:           3,
			Name:         "IdleMultiGroup",
			Type:         storage.ChannelTypeSub2API,
			SiteURL:      "https://idle.example.com",
			DiscountRate: 1.0,
		},
	}

	// Z-API: codex(0.08)*$10 + claude(0.30)*$2 = 理论应扣 1.40，实扣 1.40 -> 0% 偏差 (healthy)
	// InflatedUpstream: 0.50*$4 = 理论应扣 2.00，实扣 2.80 -> +40% 超标 -> abnormal
	channelCosts := map[uint]ohlaoChannelCostResult{
		1: {Cost: 1.40, Source: "usage_records_local"},
		2: {Cost: 2.80, Source: "channel_snapshot"},
	}

	inputs := ohlaoChannelTrendInputs{
		DailyCapturedQuota: map[uint]map[string]float64{
			1: {day1: 0.80, day2: 0.60},
			2: {day1: 1.40, day2: 1.40},
		},
		SnapshotsByChannel: map[uint][]storage.RateSnapshot{
			1: {
				{ChannelID: 1, ModelName: "codex", Ratio: 0.08},
				{ChannelID: 1, ModelName: "claude", Ratio: 0.30},
				{ChannelID: 1, ModelName: "default", Ratio: 1.00},
			},
			3: {
				{ChannelID: 3, ModelName: "codex", Ratio: 0.09},
				{ChannelID: 3, ModelName: "gemini", Ratio: 0.35},
			},
		},
		ModelCounts: map[uint]int{1: 10, 2: 3},
		DailyAccounts: []ohlaoChannelAccountDailyAgg{
			{
				ChannelID:            1,
				AccountID:            101,
				Day:                  day1,
				UpstreamGroup:        "codex",
				UpstreamRatio:        0.08,
				Requests:             100,
				TotalTokens:          1_000_000,
				OfficialTotalCostUSD: 10.0,
				CustomerBilledQuota:  1.20,
			},
			{
				ChannelID:            1,
				AccountID:            102,
				Day:                  day2,
				UpstreamGroup:        "claude",
				UpstreamRatio:        0.30,
				Requests:             40,
				TotalTokens:          300_000,
				OfficialTotalCostUSD: 2.0,
				CustomerBilledQuota:  0.80,
			},
			{
				ChannelID:            2,
				AccountID:            201,
				Day:                  day1,
				UpstreamGroup:        "default",
				UpstreamRatio:        0.50,
				Requests:             50,
				TotalTokens:          500_000,
				OfficialTotalCostUSD: 4.0,
				CustomerBilledQuota:  2.00,
			},
		},
	}

	snap := computeOHLaoRealModelPricingSnapshot(r, r, rates, channels, channelCosts, inputs)
	if snap.Summary.AbnormalChannels != 1 {
		t.Fatalf("abnormal_channels = %d, want 1", snap.Summary.AbnormalChannels)
	}
	if snap.Summary.HealthyChannels != 1 {
		t.Fatalf("healthy_channels = %d, want 1", snap.Summary.HealthyChannels)
	}
	if snap.Summary.DriftAlertChannels != 1 {
		t.Fatalf("drift_alert_channels = %d, want 1", snap.Summary.DriftAlertChannels)
	}
	// abnormal 置顶排序：Channels[0] 应该是 InflatedUpstream
	if len(snap.Channels) != 3 || snap.Channels[0].ChannelID != 2 {
		t.Fatalf("expected abnormal channel 2 sorted first, got %+v", snap.Channels)
	}

	chBad := snap.Channels[0]
	if chBad.HealthStatus != "abnormal" {
		t.Fatalf("ch2 health_status = %q, want abnormal", chBad.HealthStatus)
	}
	if chBad.RatioDriftPct == nil || math.Abs(*chBad.RatioDriftPct-40.0) > 0.1 {
		t.Fatalf("ch2 drift = %v, want +40.0", chBad.RatioDriftPct)
	}

	chGood := snap.Channels[1]
	if chGood.ChannelID != 1 || chGood.HealthStatus != "healthy" {
		t.Fatalf("ch1 status = %q, want healthy", chGood.HealthStatus)
	}
	// 1.40 / 12.0 = 0.116667，不会错误取成 default=1.00
	if chGood.NominalUpstreamRatio == nil || math.Abs(*chGood.NominalUpstreamRatio-1.40/12.0) > 1e-4 {
		t.Fatalf("ch1 weighted nominal = %v, want %.6f", chGood.NominalUpstreamRatio, 1.40/12.0)
	}
	if chGood.RatioDriftPct == nil || math.Abs(*chGood.RatioDriftPct) > 0.1 {
		t.Fatalf("ch1 drift = %v, want 0", chGood.RatioDriftPct)
	}
	if len(chGood.Groups) != 3 {
		t.Fatalf("ch1 groups = %d, want 3 (codex, claude, default)", len(chGood.Groups))
	}
	if len(chGood.DailyTrend) != 2 {
		t.Fatalf("ch1 daily_trend len = %d, want 2", len(chGood.DailyTrend))
	}

	chIdle := snap.Channels[2]
	if chIdle.HealthStatus != "idle" || len(chIdle.Groups) != 2 {
		t.Fatalf("ch3 status=%q groups=%d, want idle with 2 groups", chIdle.HealthStatus, len(chIdle.Groups))
	}
}

func TestChannelQuotaCNYRateCRUDAndClosedRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	channelsRepo := storage.NewChannels(db)
	ratesRepo := storage.NewRates(db)
	svc := channel.NewService(
		channelsRepo,
		storage.NewAuthSessions(db),
		storage.NewCaptchas(db),
		ratesRepo,
		storage.NewMonitorLogs(db),
		cipher,
	)
	d := &Deps{
		DB:         db,
		Channels:   channelsRepo,
		Rates:      ratesRepo,
		ChannelSvc: svc,
		Cipher:     cipher,
	}

	router := gin.New()
	apiGroup := router.Group("/api")
	registerChannels(apiGroup, d)
	registerOHLao(apiGroup, d)

	// Invalid negative quota_cny_rate rejected.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/channels", strings.NewReader(`{
		"name":"bad-cny-rate",
		"type":"sub2api",
		"site_url":"https://bad-cny.example.com",
		"username":"u",
		"password":"p",
		"quota_cny_rate":-0.5
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("POST negative quota_cny_rate status = %d, want 400", w.Code)
	}

	// Create channel with custom quota_cny_rate 0.78.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/channels", strings.NewReader(`{
		"name":"custom-cny-channel",
		"type":"sub2api",
		"site_url":"https://good-cny.example.com",
		"username":"u",
		"password":"p",
		"quota_cny_rate":0.78
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("POST custom quota_cny_rate status = %d (%s)", w.Code, w.Body.String())
	}
	var createResp struct {
		Data struct {
			ID           uint     `json:"id"`
			QuotaCNYRate *float64 `json:"quota_cny_rate"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil || createResp.Data.ID == 0 {
		t.Fatalf("decode create response: %v (%s)", err, w.Body.String())
	}

	_, _ = ratesRepo.Upsert(&storage.RateSnapshot{
		ChannelID:  createResp.Data.ID,
		ModelName:  "vip-group",
		Ratio:      1.2,
		LastSeenAt: time.Now(),
	})

	clearOHLaoRealPricingCache()
	pw := httptest.NewRecorder()
	// 默认与传 today 都强制落到已闭合日，不走实时窗口
	preq := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing?range=today", nil)
	router.ServeHTTP(pw, preq)
	if pw.Code != http.StatusOK {
		t.Fatalf("GET /api/ohlao/real-model-pricing status = %d (%s)", pw.Code, pw.Body.String())
	}
	var pricingResp struct {
		Data ohlaoRealModelPricingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(pw.Body.Bytes(), &pricingResp); err != nil {
		t.Fatalf("decode pricing response: %v", err)
	}
	if pricingResp.Data.RangeKey != "yesterday" {
		t.Fatalf("range=today should normalize to closed yesterday, got %q", pricingResp.Data.RangeKey)
	}
	if len(pricingResp.Data.Channels) != 1 || len(pricingResp.Data.Channels[0].Groups) != 1 {
		t.Fatalf("expected 1 channel with 1 group snapshot, got %+v", pricingResp.Data.Channels)
	}
}

func TestRealModelPricingSingleflightSurvivesFirstRequestCancel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	d := &Deps{
		DB:       db,
		Channels: storage.NewChannels(db),
	}
	clearOHLaoRealPricingCache()

	origBuilder := buildOHLaoRealModelPricingSnapshotFn
	defer func() {
		buildOHLaoRealModelPricingSnapshotFn = origBuilder
		clearOHLaoRealPricingCache()
	}()

	started := make(chan struct{})
	release := make(chan struct{})
	buildOHLaoRealModelPricingSnapshotFn = func(
		ctx context.Context,
		_ *Deps,
		billingRange ohlaoBillingRange,
		_ map[uint]bool,
		rates ohlaoRealPricingExchangeRates,
		_ bool,
	) (ohlaoRealModelPricingSnapshot, error) {
		close(started)
		<-release
		if err := ctx.Err(); err != nil {
			return ohlaoRealModelPricingSnapshot{}, err
		}
		return ohlaoRealModelPricingSnapshot{
			RangeKey:      billingRange.Key,
			RangeLabel:    billingRange.Label,
			ExchangeRates: rates,
		}, nil
	}

	router := gin.New()
	registerOHLao(router.Group("/api"), d)

	var wg sync.WaitGroup
	ctx1, cancel1 := context.WithCancel(context.Background())
	wg.Add(1)
	go func() {
		defer wg.Done()
		w1 := httptest.NewRecorder()
		req1 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing?range=7d", nil).WithContext(ctx1)
		router.ServeHTTP(w1, req1)
	}()

	<-started

	w2 := httptest.NewRecorder()
	wg.Add(1)
	go func() {
		defer wg.Done()
		req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing?range=7d", nil)
		router.ServeHTTP(w2, req2)
	}()

	time.Sleep(30 * time.Millisecond)
	cancel1()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if w2.Code != http.StatusOK {
		t.Fatalf("second request status = %d, want 200 (%s)", w2.Code, w2.Body.String())
	}
}

func TestShouldCacheOHLaoRealPricingSnapshot(t *testing.T) {
	okSnap := ohlaoRealModelPricingSnapshot{Sub2APIConnected: true}
	if !shouldCacheOHLaoRealPricingSnapshot(okSnap, true) {
		t.Fatalf("expected connected snapshot to be cached")
	}

	degradedSnap := ohlaoRealModelPricingSnapshot{
		Sub2APIConnected: false,
		Sub2APIError:     "context deadline exceeded",
	}
	if shouldCacheOHLaoRealPricingSnapshot(degradedSnap, true) {
		t.Fatalf("expected sub2api timeout snapshot NOT to be cached when sub2api is configured")
	}
	if shouldCacheOHLaoRealPricingSnapshot(degradedSnap, false) {
		t.Fatalf("expected deadline exceeded error snapshot NOT to be cached")
	}

	upstreamOnlySnap := ohlaoRealModelPricingSnapshot{Sub2APIConnected: false}
	if !shouldCacheOHLaoRealPricingSnapshot(upstreamOnlySnap, false) {
		t.Fatalf("expected clean upstream-only snapshot to be cached")
	}
}
