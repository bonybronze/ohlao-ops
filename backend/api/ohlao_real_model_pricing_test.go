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

func TestComputeOHLaoRealModelPricingSnapshot(t *testing.T) {
	now := time.Now()
	r := ohlaoBillingRange{
		Key:        "today",
		Label:      "今日",
		Start:      now.Add(-time.Hour),
		End:        now,
		StartLabel: now.Format("2006-01-02"),
		EndLabel:   now.Format("2006-01-02"),
	}
	rates := ohlaoRealPricingExchangeRates{
		DefaultQuotaCNYRate: config.DefaultQuotaCNYRateDefault, // 1.0 RMB
		LocalQuotaCNYRate:   config.LocalQuotaCNYRateDefault,   // 1.0 RMB
		OfficialUSDCNYRate:  config.OfficialUSDCNYRateDefault,  // 7.25 RMB
	}

	customCNY := 0.65
	channels := []storage.Channel{
		{
			ID:           1,
			Name:         "default-1rmb",
			Type:         storage.ChannelTypeNewAPI,
			DiscountRate: 1.0,
		},
		{
			ID:           2,
			Name:         "custom-065rmb",
			Type:         storage.ChannelTypeSub2API,
			DiscountRate: 1.0,
			QuotaCNYRate: &customCNY,
		},
		{
			ID:           3,
			Name:         "nominal-only",
			Type:         storage.ChannelTypeSub2API,
			DiscountRate: 1.0,
		},
	}

	channelCosts := map[uint]ohlaoChannelCostResult{
		1: {Cost: 6.60, Source: "channel_snapshot"},
		2: {Cost: 1.125, Source: "usage_records_local"},
	}
	nominalRatios := map[uint]float64{
		1: 0.80,
		2: 0.50,
		3: 0.40,
	}
	usages := []ohlaoChannelModelUsageAgg{
		{
			ChannelID:            1,
			ModelName:            "claude-sonnet-4-5",
			Requests:             10,
			InputTokens:          1_000_000,
			OutputTokens:         200_000,
			OfficialInputUSD:     3.00,
			OfficialOutputUSD:    3.00,
			OfficialTotalCostUSD: 6.00,
			CustomerBilledQuota:  8.00,
		},
		{
			ChannelID:            2,
			ModelName:            "gpt-5",
			Requests:             5,
			InputTokens:          1_000_000,
			OutputTokens:         100_000,
			OfficialInputUSD:     1.25,
			OfficialOutputUSD:    1.00,
			OfficialTotalCostUSD: 2.25,
			CustomerBilledQuota:  2.00,
		},
	}

	snap := computeOHLaoRealModelPricingSnapshot(r, rates, channels, channelCosts, nominalRatios, usages)
	if snap.Summary.RealCaptureChannels != 2 {
		t.Fatalf("real_capture_channels = %d, want 2", snap.Summary.RealCaptureChannels)
	}
	if snap.Summary.DriftAlertChannels != 1 {
		t.Fatalf("drift_alert_channels = %d, want 1", snap.Summary.DriftAlertChannels)
	}
	if math.Abs(snap.Summary.TotalRealCostCNY-7.33125) > 1e-4 {
		t.Fatalf("total_real_cost_cny = %v, want 7.33125", snap.Summary.TotalRealCostCNY)
	}
	if math.Abs(snap.Summary.TotalCustomerBilledCNY-10.0) > 1e-4 {
		t.Fatalf("total_customer_billed_cny = %v, want 10.0", snap.Summary.TotalCustomerBilledCNY)
	}

	var ch1Row *ohlaoRealModelPricingRow
	var ch2Row *ohlaoRealModelPricingRow
	var ch3Rows int
	for i := range snap.Models {
		row := &snap.Models[i]
		if row.ChannelID == 1 && row.ModelName == "claude-sonnet-4-5" {
			ch1Row = row
		}
		if row.ChannelID == 2 && row.ModelName == "gpt-5" {
			ch2Row = row
		}
		if row.ChannelID == 3 {
			ch3Rows++
			if row.PricingSource != "nominal_fallback" {
				t.Fatalf("channel 3 fallback source = %q, want nominal_fallback", row.PricingSource)
			}
		}
	}
	if ch1Row == nil {
		t.Fatal("missing channel 1 claude-sonnet-4-5 row")
	}
	if ch1Row.RealUpstreamRatio == nil || math.Abs(*ch1Row.RealUpstreamRatio-1.10) > 1e-4 {
		t.Fatalf("ch1 real_upstream_ratio = %v, want 1.10", ch1Row.RealUpstreamRatio)
	}
	if ch1Row.RatioDriftPct == nil || math.Abs(*ch1Row.RatioDriftPct-37.5) > 1e-2 {
		t.Fatalf("ch1 ratio_drift_pct = %v, want +37.5", ch1Row.RatioDriftPct)
	}
	if ch1Row.RealInputCNYPer1M == nil || math.Abs(*ch1Row.RealInputCNYPer1M-3.30) > 1e-4 {
		t.Fatalf("ch1 real_input_cny_per_1m = %v, want 3.30", ch1Row.RealInputCNYPer1M)
	}
	if ch1Row.RealOutputCNYPer1M == nil || math.Abs(*ch1Row.RealOutputCNYPer1M-16.50) > 1e-4 {
		t.Fatalf("ch1 real_output_cny_per_1m = %v, want 16.50", ch1Row.RealOutputCNYPer1M)
	}
	wantDiscount := 1.10 / 7.25
	if ch1Row.OfficialDiscountRatio == nil || math.Abs(*ch1Row.OfficialDiscountRatio-wantDiscount) > 1e-4 {
		t.Fatalf("ch1 official_discount_ratio = %v, want %.6f", ch1Row.OfficialDiscountRatio, wantDiscount)
	}

	if ch2Row == nil {
		t.Fatal("missing channel 2 gpt-5 row")
	}
	if math.Abs(ch2Row.EffectiveQuotaCNYRate-0.65) > 1e-4 {
		t.Fatalf("ch2 effective_quota_cny_rate = %v, want 0.65", ch2Row.EffectiveQuotaCNYRate)
	}
	if math.Abs(ch2Row.RealCostCNY-0.73125) > 1e-4 {
		t.Fatalf("ch2 real_cost_cny = %v, want 0.73125", ch2Row.RealCostCNY)
	}
	if ch3Rows == 0 {
		t.Fatal("expected nominal_fallback rows for channel 3")
	}
}

func TestChannelQuotaCNYRateCRUDAndEndpoint(t *testing.T) {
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
	if createResp.Data.QuotaCNYRate == nil || math.Abs(*createResp.Data.QuotaCNYRate-0.78) > 1e-6 {
		t.Fatalf("created quota_cny_rate = %v, want 0.78", createResp.Data.QuotaCNYRate)
	}

	// Save a nominal rate snapshot and call real-model-pricing without Sub2API DB (standalone fallback).
	_, _ = ratesRepo.Upsert(&storage.RateSnapshot{
		ChannelID:  createResp.Data.ID,
		ModelName:  "vip-group",
		Ratio:      1.2,
		LastSeenAt: time.Now(),
	})

	clearOHLaoRealPricingCache()
	pw := httptest.NewRecorder()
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
	if pricingResp.Data.ExchangeRates.DefaultQuotaCNYRate != 1.0 {
		t.Fatalf("default_quota_cny_rate = %v, want 1.0", pricingResp.Data.ExchangeRates.DefaultQuotaCNYRate)
	}
	if len(pricingResp.Data.Channels) != 1 || len(pricingResp.Data.Models) == 0 {
		t.Fatalf("expected non-empty standalone pricing channels/models, got channels=%d models=%d", len(pricingResp.Data.Channels), len(pricingResp.Data.Models))
	}

	// Reset quota_cny_rate to nil via 0.
	uw := httptest.NewRecorder()
	ureq := httptest.NewRequest(http.MethodPut, "/api/channels/"+strings.TrimSpace(strconvUint(createResp.Data.ID)), strings.NewReader(`{
		"quota_cny_rate":0
	}`))
	ureq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(uw, ureq)
	if uw.Code != http.StatusOK {
		t.Fatalf("PUT reset quota_cny_rate status = %d (%s)", uw.Code, uw.Body.String())
	}
	chReloaded, err := channelsRepo.FindByID(createResp.Data.ID)
	if err != nil {
		t.Fatalf("find channel: %v", err)
	}
	if chReloaded.QuotaCNYRate != nil {
		t.Fatalf("expected QuotaCNYRate to reset to nil, got %v", *chReloaded.QuotaCNYRate)
	}
}

func strconvUint(v uint) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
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
		req1 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing?range=today", nil).WithContext(ctx1)
		router.ServeHTTP(w1, req1)
	}()

	<-started

	w2 := httptest.NewRecorder()
	wg.Add(1)
	go func() {
		defer wg.Done()
		req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/real-model-pricing?range=today", nil)
		router.ServeHTTP(w2, req2)
	}()

	// 确保第 2 个请求已进入 singleflight 等待后再取消第 1 个请求。
	time.Sleep(30 * time.Millisecond)
	cancel1()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if w2.Code != http.StatusOK {
		t.Fatalf("second request status = %d, want 200 (%s)", w2.Code, w2.Body.String())
	}
}
