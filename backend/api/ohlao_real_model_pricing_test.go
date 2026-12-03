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

func TestComputeOHLaoSamplePricingMultiGroupAndDrift(t *testing.T) {
	now := time.Now().UTC()
	changedAt := now.Add(-2 * time.Hour)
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
			Name:         "SingleGroupOvercharge",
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

	inputs := ohlaoRealPricingInputs{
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
		GroupSamples: []ohlaoSampledGroupResult{
			{
				ChannelID:             1,
				GroupName:             "codex",
				NominalRatio:          0.08,
				SampledRequests:       50,
				CapturedUpstreamQuota: 0.80,
				OfficialCostUSD:       10.0,
				CustomerBilledQuota:   1.20,
				SampleRatios:          []float64{0.08, 0.08},
				EarliestAt:            now.Add(-4 * time.Hour),
				LatestAt:              now.Add(-10 * time.Minute),
			},
			{
				ChannelID:             1,
				GroupName:             "claude",
				NominalRatio:          0.30,
				RateChangedAt:         &changedAt,
				SampledRequests:       25,
				CapturedUpstreamQuota: 0.60,
				OfficialCostUSD:       2.0,
				CustomerBilledQuota:   0.85,
				SampleRatios:          []float64{0.30, 0.30},
				EarliestAt:            now.Add(-1 * time.Hour),
				LatestAt:              now.Add(-5 * time.Minute),
			},
			// Channel 2: claude 分组偷加倍率 (+40%)，即使另一个大流量分组正常也要标为 abnormal
			{
				ChannelID:             2,
				GroupName:             "codex",
				NominalRatio:          0.10,
				SampledRequests:       50,
				CapturedUpstreamQuota: 1.00,
				OfficialCostUSD:       10.0,
				CustomerBilledQuota:   1.40,
			},
			{
				ChannelID:             2,
				GroupName:             "claude",
				NominalRatio:          0.50,
				SampledRequests:       20,
				CapturedUpstreamQuota: 1.40,
				OfficialCostUSD:       2.0,
				CustomerBilledQuota:   1.10,
			},
		},
	}

	snap := computeOHLaoSamplePricingSnapshot(rates, channels, inputs)
	if snap.RangeKey != "latest_50" || snap.SampleLimit != 50 {
		t.Fatalf("unexpected sample metadata: %+v", snap)
	}
	if snap.Summary.AbnormalChannels != 1 || snap.Summary.HealthyChannels != 1 {
		t.Fatalf("unexpected summary counts: %+v", snap.Summary)
	}
	if len(snap.Channels) != 3 || snap.Channels[0].ChannelID != 2 {
		t.Fatalf("expected abnormal channel 2 first, got %+v", snap.Channels)
	}

	chBad := snap.Channels[0]
	if chBad.HealthStatus != "abnormal" {
		t.Fatalf("ch2 health_status = %q, want abnormal", chBad.HealthStatus)
	}
	if len(chBad.AbnormalReasons) == 0 || !strings.Contains(chBad.AbnormalReasons[0], "claude") {
		t.Fatalf("expected abnormal reason naming claude group, got %+v", chBad.AbnormalReasons)
	}

	chGood := snap.Channels[1]
	if chGood.ChannelID != 1 || chGood.HealthStatus != "healthy" {
		t.Fatalf("ch1 status = %q, want healthy", chGood.HealthStatus)
	}
	if chGood.Requests != 75 {
		t.Fatalf("ch1 requests = %d, want 75", chGood.Requests)
	}
	if chGood.NominalUpstreamRatio == nil || math.Abs(*chGood.NominalUpstreamRatio-1.40/12.0) > 1e-4 {
		t.Fatalf("ch1 weighted nominal = %v, want %.6f", chGood.NominalUpstreamRatio, 1.40/12.0)
	}
	if len(chGood.Groups) != 3 {
		t.Fatalf("ch1 groups = %d, want 3", len(chGood.Groups))
	}
	if len(chGood.DailyTrend) != 4 {
		t.Fatalf("ch1 trend points = %d, want 4", len(chGood.DailyTrend))
	}

	chIdle := snap.Channels[2]
	if chIdle.HealthStatus != "idle" || len(chIdle.Groups) != 2 {
		t.Fatalf("ch3 status=%q groups=%d, want idle with 2 groups", chIdle.HealthStatus, len(chIdle.Groups))
	}
}

func TestEffectiveGroupSampleSinceRespectsLatestRateChange(t *testing.T) {
	now := time.Now().UTC()
	floor := now.AddDate(0, 0, -14)
	changed := now.Add(-3 * time.Hour)
	staleChange := now.AddDate(0, 0, -20)

	changedMap := map[uint]map[string]time.Time{
		5: {
			"claude": changed,
			"legacy": staleChange,
		},
	}

	sinceRecent, changedPtr := effectiveGroupSampleSince(5, "Claude", floor, changedMap)
	if changedPtr == nil || !sinceRecent.Equal(changed.Add(5*time.Second)) {
		t.Fatalf("expected since after rate change (%v), got %v", changed, sinceRecent)
	}

	sinceStale, stalePtr := effectiveGroupSampleSince(5, "legacy", floor, changedMap)
	if stalePtr != nil || !sinceStale.Equal(floor) {
		t.Fatalf("expected floor fallback for stale change, got since=%v ptr=%v", sinceStale, stalePtr)
	}
}

func TestChannelQuotaCNYRateCRUDAndSampleEndpoint(t *testing.T) {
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
	preq := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing", nil)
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
	if pricingResp.Data.RangeKey != "latest_50" || pricingResp.Data.SampleLimit != 50 {
		t.Fatalf("expected latest_50 snapshot, got %+v", pricingResp.Data)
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
			RangeKey:      "latest_50",
			RangeLabel:    "最新倍率 · 每组近50次",
			SampleLimit:   50,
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
		req1 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing", nil).WithContext(ctx1)
		router.ServeHTTP(w1, req1)
	}()

	<-started

	w2 := httptest.NewRecorder()
	wg.Add(1)
	go func() {
		defer wg.Done()
		req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing", nil)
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
