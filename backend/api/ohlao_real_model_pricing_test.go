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
	"github.com/bejix/upstream-ops/backend/connector"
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

func TestComputeOHLaoSamplePricingSeparatesImageAndToleratesTieredContext(t *testing.T) {
	now := time.Now().UTC()
	rates := ohlaoRealPricingExchangeRates{
		DefaultQuotaCNYRate: 1.0,
		LocalQuotaCNYRate:   1.0,
		OfficialUSDCNYRate:  7.25,
	}
	channels := []storage.Channel{
		{
			ID:           10,
			Name:         "HajimiMixed",
			Type:         storage.ChannelTypeSub2API,
			SiteURL:      "https://mixed.example.com",
			DiscountRate: 1.0,
		},
	}
	inputs := ohlaoRealPricingInputs{
		GroupSamples: []ohlaoSampledGroupResult{
			// 混合分组：46 次 token ×0.12 + 4 次按张 $0.07 生图
			{
				ChannelID:             10,
				GroupName:             "grok Ultra",
				NominalRatio:          0.12,
				SampledRequests:       50,
				CapturedUpstreamQuota: 0.2896,
				OfficialCostUSD:       0.32,
				CustomerBilledQuota:   0.316,
				TokenSampledRequests:  46,
				TokenCapturedQuota:    0.0096,
				TokenOfficialCostUSD:  0.08,
				PerUnitRequests:       4,
				PerUnitCapturedQuota:  0.28,
				EarliestAt:            now.Add(-2 * time.Hour),
				LatestAt:              now,
			},
			// 纯生图分组：50 次按张 $0.005 扣费，不套用 token 倍率偏差
			{
				ChannelID:             10,
				GroupName:             "image 1K(高质量超分",
				NominalRatio:          0.005,
				SampledRequests:       50,
				CapturedUpstreamQuota: 0.25,
				OfficialCostUSD:       5.72,
				CustomerBilledQuota:   5.72,
				PerUnitRequests:       50,
				PerUnitCapturedQuota:  0.25,
				EarliestAt:            now.Add(-4 * time.Hour),
				LatestAt:              now,
			},
			// 含 272K 长上下文 / Fast 计费波动 (+45%)：容差内保持 healthy
			{
				ChannelID:                10,
				GroupName:                "GLM【稳定】",
				NominalRatio:             0.06,
				SampledRequests:          25,
				CapturedUpstreamQuota:    0.87,
				OfficialCostUSD:          10.0,
				CustomerBilledQuota:      1.10,
				TokenSampledRequests:     25,
				TokenCapturedQuota:       0.87,
				TokenOfficialCostUSD:     10.0,
				HasPremiumTieredRequests: true,
				EarliestAt:               now.Add(-3 * time.Hour),
				LatestAt:                 now,
			},
			// 微额四舍五入进位噪音 (+22% 但超扣总额仅 $0.004 < $0.05)
			{
				ChannelID:             10,
				GroupName:             "GLM【特惠】",
				NominalRatio:          0.04,
				SampledRequests:       30,
				CapturedUpstreamQuota: 0.0244,
				OfficialCostUSD:       0.50,
				CustomerBilledQuota:   0.045,
				TokenSampledRequests:  30,
				TokenCapturedQuota:    0.0244,
				TokenOfficialCostUSD:  0.50,
				EarliestAt:            now.Add(-1 * time.Hour),
				LatestAt:              now,
			},
		},
	}

	snap := computeOHLaoSamplePricingSnapshot(rates, channels, inputs)
	if len(snap.Channels) != 1 {
		t.Fatalf("channels = %d, want 1", len(snap.Channels))
	}
	ch := snap.Channels[0]
	if ch.HealthStatus != "healthy" {
		t.Fatalf("health_status = %q (reasons=%v), want healthy", ch.HealthStatus, ch.AbnormalReasons)
	}

	var grokGrp, imgGrp *ohlaoRealChannelGroupBreakdown
	for i := range ch.Groups {
		switch ch.Groups[i].GroupName {
		case "grok Ultra":
			grokGrp = &ch.Groups[i]
		case "image 1K(高质量超分":
			imgGrp = &ch.Groups[i]
		}
	}
	if grokGrp == nil || grokGrp.RealUpstreamRatio == nil || math.Abs(*grokGrp.RealUpstreamRatio-0.12) > 1e-6 {
		t.Fatalf("unexpected grok Ultra ratio: %+v", grokGrp)
	}
	if grokGrp.RatioDriftPct == nil || math.Abs(*grokGrp.RatioDriftPct) > 0.01 {
		t.Fatalf("unexpected grok Ultra drift: %+v", grokGrp)
	}
	if grokGrp.PerUnitRequests != 4 || grokGrp.BillingKind != "token" {
		t.Fatalf("unexpected grok Ultra per-unit fields: %+v", grokGrp)
	}
	if imgGrp == nil || imgGrp.BillingKind != "per_unit" || imgGrp.RatioDriftPct != nil {
		t.Fatalf("expected image group to be per_unit with nil drift, got %+v", imgGrp)
	}
	if imgGrp.AvgUnitCost == nil || math.Abs(*imgGrp.AvgUnitCost-0.005) > 1e-6 {
		t.Fatalf("expected image avg unit cost 0.005, got %+v", imgGrp.AvgUnitCost)
	}
}

func TestPairUpstreamWithSub2RowsMatchesByClosestTime(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	upRecs := []connector.UsageRecord{
		{UpstreamID: 3, Cost: 0.30, CreatedAt: base.Add(120 * time.Second)},
		{UpstreamID: 2, Cost: 0.07, CreatedAt: base.Add(60 * time.Second)},
		{UpstreamID: 1, Cost: 0.12, CreatedAt: base},
	}
	// Sub2 侧第 2 条比上游多插了一条不匹配的孤儿记录，测试是否仍能准确按时间戳一一对齐
	subRows := []sub2RecentUsageRow{
		{ModelName: "grok-4.6", TotalCost: 2.5, CreatedAt: base.Add(121 * time.Second)},
		{ModelName: "orphan", TotalCost: 9.9, CreatedAt: base.Add(90 * time.Second)},
		{ModelName: "grok-imagine-image", BillingMode: "image", ImageCount: 1, TotalCost: 0.06, CreatedAt: base.Add(61 * time.Second)},
		{ModelName: "grok-4.6", TotalCost: 1.0, CreatedAt: base.Add(1 * time.Second)},
	}

	pairs := pairUpstreamWithSub2Rows(upRecs, subRows, 25*time.Second)
	if len(pairs) != 3 {
		t.Fatalf("pairs = %d, want 3", len(pairs))
	}
	if pairs[0].up.UpstreamID != 3 || pairs[0].sub.ModelName != "grok-4.6" {
		t.Fatalf("pair[0] mismatch: %+v", pairs[0])
	}
	if pairs[1].up.UpstreamID != 2 || !isNonTokenMeteredRow(pairs[1].sub) {
		t.Fatalf("pair[1] should match grok-imagine-image, got %+v", pairs[1])
	}
	if pairs[2].up.UpstreamID != 1 || math.Abs(pairs[2].sub.TotalCost-1.0) > 1e-6 {
		t.Fatalf("pair[2] mismatch: %+v", pairs[2])
	}
}

func TestPairUpstreamRejectsStaleMissingAndAmbiguousTimes(t *testing.T) {
	base := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		up   []connector.UsageRecord
		sub  []sub2RecentUsageRow
	}{
		{"stale", []connector.UsageRecord{{CreatedAt: base}}, []sub2RecentUsageRow{{CreatedAt: base.Add(time.Hour)}}},
		{"missing", []connector.UsageRecord{{}}, []sub2RecentUsageRow{{}}},
		{"concurrent", []connector.UsageRecord{{CreatedAt: base}, {CreatedAt: base}}, []sub2RecentUsageRow{{CreatedAt: base}, {CreatedAt: base}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if pairs := pairUpstreamWithSub2Rows(tc.up, tc.sub, 25*time.Second); len(pairs) != 0 {
				t.Fatalf("unconfirmed attribution must not produce measured ratios: %+v", pairs)
			}
		})
	}
}

func TestPairUpstreamNonEquidistantCompetition(t *testing.T) {
	base := time.Unix(1000, 0)
	up := []connector.UsageRecord{{UpstreamID: 1, Cost: 10, CreatedAt: base.Add(1800 * time.Millisecond)}, {UpstreamID: 2, Cost: 1, CreatedAt: base.Add(2800 * time.Millisecond)}}
	sub := []sub2RecentUsageRow{{ModelName: "a", TotalCost: 10, CreatedAt: base}, {ModelName: "b", TotalCost: 1, CreatedAt: base.Add(2 * time.Second)}}
	for _, x := range []struct {
		u []connector.UsageRecord
		s []sub2RecentUsageRow
	}{{up, sub}, {up[:1], sub}, {up, sub[:1]}} {
		if pairs := pairUpstreamWithSub2Rows(x.u, x.s, 25*time.Second); len(pairs) != 0 {
			t.Fatalf("ambiguous costs: %+v", pairs)
		}
	}
	sub[0], sub[1] = sub[1], sub[0]
	up[0].RequestID, sub[1].UpstreamRequestID = "b1", "b1"
	up[1].RequestID, sub[0].UpstreamRequestID = "a2", "a2"
	if pairs := pairUpstreamWithSub2Rows(up, sub, 25*time.Second); len(pairs) != 2 || pairs[0].sub.TotalCost != 10 || pairs[1].sub.TotalCost != 1 {
		t.Fatalf("crossed IDs: %+v", pairs)
	}
	if pairs := pairUpstreamWithSub2Rows(up[:1], sub[:1], 25*time.Second); len(pairs) != 0 {
		t.Fatal("conflicting IDs")
	}
	up[0].RequestID, up[1].RequestID = "", ""
	up[0].Model, up[1].Model = "a", "b"
	sub[1].UpstreamModel, sub[0].UpstreamModel = "a", "b"
	if pairs := pairUpstreamWithSub2Rows(up, sub, 25*time.Second); len(pairs) != 2 || pairs[0].sub.TotalCost != 10 {
		t.Fatalf("model match: %+v", pairs)
	}
}

func TestLoadSub2AccountLatestUsageTimesLateralSQLAndDedupe(t *testing.T) {
	for _, token := range []string{
		"unnest($1::bigint[])",
		"CROSS JOIN LATERAL",
		"WHERE account_id = a.id",
		"AND created_at >= $2",
		"AND total_cost > 0",
		"ORDER BY created_at DESC",
		"LIMIT 1",
	} {
		if !strings.Contains(loadSub2AccountLatestUsageTimesSQL, token) {
			t.Fatalf("loadSub2AccountLatestUsageTimesSQL missing %q:\n%s", token, loadSub2AccountLatestUsageTimesSQL)
		}
	}
	gotIDs := dedupePositiveAccountIDs([]int64{0, -3, 42, 7, 42, 19, 7})
	wantIDs := []int64{42, 7, 19}
	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("dedupePositiveAccountIDs = %v, want %v", gotIDs, wantIDs)
	}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Fatalf("dedupePositiveAccountIDs[%d] = %d, want %d", i, gotIDs[i], wantIDs[i])
		}
	}
	if out, err := loadSub2AccountLatestUsageTimes(context.Background(), nil, []int64{1, 2}, time.Now()); err != nil || len(out) != 0 {
		t.Fatalf("expected empty map for nil db, got out=%v err=%v", out, err)
	}
}
