package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestCompletePlazaRows(t *testing.T) {
	items := []connector.ModelPlazaModel{{GroupName: "standard", Name: "demo"}}
	for _, invalid := range []*connector.ModelPlazaResult{
		nil,
		{Complete: true},
		{Models: 1, Items: items},
		{Complete: true, Models: 2, Items: items},
	} {
		if rows, err := completePlazaRows(storage.Channel{}, invalid); err == nil || rows != nil {
			t.Fatalf("unsafe replacement: %+v", invalid)
		}
	}
	rows, err := completePlazaRows(storage.Channel{}, &connector.ModelPlazaResult{Complete: true, Models: 1, Items: items})
	if err != nil || len(rows) != 1 {
		t.Fatalf("complete response rejected: %v", err)
	}
	dupItems := []connector.ModelPlazaModel{items[0], items[0]}
	dedupRows, err := completePlazaRows(storage.Channel{}, &connector.ModelPlazaResult{Complete: true, Models: 2, Items: dupItems})
	if err != nil || len(dedupRows) != 1 {
		t.Fatalf("expected idempotent dedup for duplicate items, got len=%d err=%v", len(dedupRows), err)
	}
}

func TestUpstreamModelsAggregatedOfficialMismatchAndCNConversion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Mock 我方主站 Sub2API /api/v1/model-plaza 作为基准官价尺（含海外模型与国模 1:1 基准）
	localPlaza := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/model-plaza" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"code": 0,
			"data": {
				"groups": [
					{
						"platform": "gemini",
						"models": [
							{
								"name": "gemini-4-neon",
								"platform": "gemini",
								"pricing": {"input_price": 0.000003, "output_price": 0.000015},
								"official_pricing": {"input_price": 0.000003, "output_price": 0.000015}
							}
						]
					},
					{
						"platform": "openai",
						"models": [
							{
								"name": "kimi-k3",
								"platform": "openai",
								"pricing": {"input_price": 0.00002, "output_price": 0.0001},
								"official_pricing": {"input_price": 0.000003, "output_price": 0.000015}
							},
							{
								"name": "deepseek-v4.1-flash",
								"platform": "openai",
								"pricing": {"input_price": 0.000002, "output_price": 0.000008},
								"official_pricing": {"input_price": 0.00000015, "output_price": 0.0000006}
							}
						]
					}
				]
			}
		}`))
	}))
	defer localPlaza.Close()
	t.Setenv("SUB2API_ADMIN_BASE_URL", localPlaza.URL)
	invalidateLocalSub2StandardPricingCache()
	t.Cleanup(invalidateLocalSub2StandardPricingCache)

	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "plaza.db"),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	channels := storage.NewChannels(db)
	models := storage.NewUpstreamModels(db)

	balSix := 137.5
	balGet := 12.0
	balXT := 6.5
	chA := &storage.Channel{Name: "Upstream-A", Type: storage.ChannelTypeSub2API, SiteURL: "https://upstream-a.example", Username: "u1", PasswordCipher: "p", DiscountRate: 1, LastBalance: &balSix}
	chB := &storage.Channel{Name: "Upstream-B", Type: storage.ChannelTypeSub2API, SiteURL: "https://upstream-b.example", Username: "u2", PasswordCipher: "p", DiscountRate: 1, LastBalance: &balGet}
	chC := &storage.Channel{Name: "Upstream-C", Type: storage.ChannelTypeSub2API, SiteURL: "https://upstream-c.example", Username: "u3", PasswordCipher: "p", DiscountRate: 1, LastBalance: &balXT}
	for _, ch := range []*storage.Channel{chA, chB, chC} {
		if err := channels.Create(ch); err != nil {
			t.Fatalf("create channel %s: %v", ch.Name, err)
		}
	}

	now := time.Now()
	if err := db.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            chA.ID,
		UpstreamKeyID:        1001,
		ChannelName:          chA.Name,
		ChannelType:          string(chA.Type),
		KeyName:              "UPA-GEM-01",
		KeyMasked:            "sk-upa***01",
		UpstreamGroup:        "Gemini企业",
		UpstreamGroupID:      101,
		UpstreamStatus:       1,
		LinkedAccountIDsJSON: `[501,502]`,
		LinkedGroupIDsJSON:   `[10]`,
		HealthFlag:           "ok",
		FirstSeenAt:          now,
		LastSeenAt:           now,
		UpdatedAt:            now,
	}).Error; err != nil {
		t.Fatalf("seed key snapshot: %v", err)
	}

	// 1. Upstream-A: gemini-4-neon 标准价 $4/$20（高于官价 $3/$15 -> 1.3333x，分组 0.5x 折合 0.6667x）
	//                kimi-k3 标准价 20/100（国模 1:1 与我方基准一致，即使 official_json 填了美元价 3/15 也不能误标红！）
	_, err = models.ReplaceChannelWithDiff(chA.ID, []storage.UpstreamModel{
		{
			ChannelID:    chA.ID,
			ChannelName:  chA.Name,
			GroupID:      101,
			GroupName:    "Gemini企业",
			ModelName:    "gemini-4-neon",
			Platform:     "gemini",
			BillingMode:  "token",
			InputPrice:   0.000004,
			OutputPrice:  0.00002,
			OfficialJSON: `{"input_price":0.000004,"output_price":0.00002}`,
			RawJSON:      `{"group":{"id":101,"name":"Gemini企业","rate_multiplier":0.5}}`,
		},
		{
			ChannelID:    chA.ID,
			ChannelName:  chA.Name,
			GroupID:      102,
			GroupName:    "Kimi 官key",
			ModelName:    "kimi-k3",
			Platform:     "openai",
			BillingMode:  "token",
			InputPrice:   0.00002,
			OutputPrice:  0.0001,
			OfficialJSON: `{"input_price":0.000003,"output_price":0.000015}`,
			RawJSON:      `{"group":{"id":102,"name":"Kimi 官key","rate_multiplier":0.3}}`,
		},
	})
	if err != nil {
		t.Fatalf("seed Upstream-A models: %v", err)
	}

	// 2. Upstream-B: 未标单价（默认官价！）但分组倍率 0.25x -> 应排在 gemini-4-neon 第一位（最低等效 0.25x）
	_, err = models.ReplaceChannelWithDiff(chB.ID, []storage.UpstreamModel{
		{
			ChannelID:   chB.ID,
			ChannelName: chB.Name,
			GroupID:     201,
			GroupName:   "【G】gemini-逆向",
			ModelName:   "gemini-4-neon",
			Platform:    "gemini",
			BillingMode: "token",
			RawJSON:     `{"group":{"id":201,"name":"【G】gemini-逆向","rate_multiplier":0.25}}`,
		},
	})
	if err != nil {
		t.Fatalf("seed Upstream-B models: %v", err)
	}

	// 3. Upstream-C: deepseek-v4.1-flash 标 1/4（低于我方 1:1 基准 2/8 -> 0.5x，分组 0.05x 折合 0.025x）
	//                另加一条按美元汇率折算 0.3/1.2（0.15x -> 识别为 fx_usd）
	_, err = models.ReplaceChannelWithDiff(chC.ID, []storage.UpstreamModel{
		{
			ChannelID:   chC.ID,
			ChannelName: chC.Name,
			GroupID:     301,
			GroupName:   "国模-oai",
			ModelName:   "deepseek-v4.1-flash",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.000001,
			OutputPrice: 0.000004,
			RawJSON:     `{"group":{"id":301,"name":"国模-oai","rate_multiplier":0.05}}`,
		},
		{
			ChannelID:   chC.ID,
			ChannelName: chC.Name,
			GroupID:     302,
			GroupName:   "国模-美元折算",
			ModelName:   "deepseek-v4.1-flash",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.0000003,
			OutputPrice: 0.0000012,
			RawJSON:     `{"group":{"id":302,"name":"国模-美元折算","rate_multiplier":0.5}}`,
		},
	})
	if err != nil {
		t.Fatalf("seed Upstream-C models: %v", err)
	}

	deps := &Deps{DB: db, Channels: channels, UpstreamModels: models}
	r := gin.New()
	registerUpstreamModels(r.Group("/api"), deps)

	// 验证聚合查询
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/upstream-models/aggregated", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("aggregated status=%d body=%s", rec.Code, rec.Body.String())
	}
	var aggResp struct {
		Data struct {
			Items []AggregatedUpstreamModel `json:"items"`
			Total int                       `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &aggResp); err != nil {
		t.Fatalf("decode aggregated: %v", err)
	}
	byKey := map[string]AggregatedUpstreamModel{}
	for _, it := range aggResp.Data.Items {
		byKey[it.ModelKey] = it
	}

	// 检查 gemini-4-neon：Upstream-B 默认官价 0.25x 排第 1，Upstream-A $4/$20 标红高于官价 1.3333x 折合 0.6667x 排第 2
	gem := byKey["gemini-4-neon"]
	if !gem.HasPriceMismatch || gem.MismatchOfferCount != 1 || gem.ReferenceSource != RefSourceLocalSub2 {
		t.Fatalf("unexpected gemini-4-neon agg: %+v", gem)
	}
	if gem.Offers[0].ChannelName != "Upstream-B" || !gem.Offers[0].IsDefaultOfficial || gem.Offers[0].PriceVsOfficialStatus != PriceVsOfficialDefault || math.Abs(gem.Offers[0].EffectiveOfficialRatio-0.25) > 1e-4 {
		t.Fatalf("expected Upstream-B default_official @ 0.25x first, got %+v", gem.Offers[0])
	}
	upAGem := gem.Offers[1]
	if upAGem.ChannelName != "Upstream-A" || upAGem.PriceVsOfficialStatus != PriceVsOfficialHigh || math.Abs(upAGem.StandardInputPer1M-4) > 1e-4 || math.Abs(upAGem.StandardPriceMultiplier-1.3333) > 1e-3 || math.Abs(upAGem.EffectiveOfficialRatio-0.6667) > 1e-3 {
		t.Fatalf("expected Upstream-A gemini mismatch_high 1.3333x eff=0.6667x, got %+v", upAGem)
	}
	if upAGem.KeyStatus != "linked" || upAGem.LinkedAccountCount != 2 {
		t.Fatalf("expected Upstream-A linked 2 accounts, got %+v", upAGem)
	}

	// 检查 kimi-k3：国模 1:1 一致，不误报偏离官价
	kimi := byKey["kimi-k3"]
	if !kimi.IsCNModel || kimi.HasPriceMismatch || kimi.Offers[0].PriceVsOfficialStatus != PriceVsOfficialMatch || kimi.Offers[0].CNConversionMode != CNConversion1To1 {
		t.Fatalf("expected kimi-k3 CN 1:1 match without mismatch, got agg.mismatch=%v offer=%+v", kimi.HasPriceMismatch, kimi.Offers[0])
	}

	// 检查 deepseek-v4.1-flash：1/4 判 mismatch_low (0.5x)，0.3/1.2 判 fx_usd (0.15x)
	ds := byKey["deepseek-v4.1-flash"]
	if !ds.IsCNModel || !ds.HasPriceMismatch || ds.MismatchOfferCount != 2 {
		t.Fatalf("expected deepseek-v4.1-flash 2 mismatched offers, got %+v", ds)
	}
	foundFX := false
	foundHalf := false
	for _, off := range ds.Offers {
		if off.GroupName == "国模-oai" && off.PriceVsOfficialStatus == PriceVsOfficialLow && math.Abs(off.EffectiveOfficialRatio-0.025) < 1e-4 {
			foundHalf = true
		}
		if off.GroupName == "国模-美元折算" && off.CNConversionMode == CNConversionFXUSD && off.PriceVsOfficialStatus == PriceVsOfficialLow {
			foundFX = true
		}
	}
	if !foundHalf || !foundFX {
		t.Fatalf("expected both half-price (0.025x) and fx_usd offers, got %+v", ds.Offers)
	}

	// 检查 price_check=mismatch 筛选 & groups KPI
	reqM := httptest.NewRequest(http.MethodGet, "/api/ohlao/upstream-models/aggregated?price_check=mismatch", nil)
	recM := httptest.NewRecorder()
	r.ServeHTTP(recM, reqM)
	var misResp struct {
		Data struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recM.Body.Bytes(), &misResp)
	if misResp.Data.Total != 2 {
		t.Fatalf("expected 2 mismatch models (gemini + deepseek), got %d", misResp.Data.Total)
	}

	reqG := httptest.NewRequest(http.MethodGet, "/api/ohlao/upstream-models/groups", nil)
	recG := httptest.NewRecorder()
	r.ServeHTTP(recG, reqG)
	var grpResp struct {
		Data struct {
			MismatchModels int `json:"mismatchModels"`
			MismatchOffers int `json:"mismatchOffers"`
			LocalRefCount  int `json:"localRefCount"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recG.Body.Bytes(), &grpResp)
	if grpResp.Data.MismatchModels != 2 || grpResp.Data.MismatchOffers != 3 || grpResp.Data.LocalRefCount != 3 {
		t.Fatalf("unexpected groups mismatch stats: %+v", grpResp.Data)
	}
}

func TestUpstreamModelsPeakValleyMissingOutputAndNormalization(t *testing.T) {
	// 1. 主站存在高低峰两档（DeepSeek 2/8 + DeepSeek 官Key 1/4），上游报 1/4 应识别为 peak_valley 而非标红误报
	plazaJSON := []byte(`{
		"data": {
			"groups": [
				{
					"name": "DeepSeek",
					"platform": "openai",
					"models": [{"name": "deepseek-v4.1-flash", "pricing": {"input_price": 2e-6, "output_price": 8e-6}}]
				},
				{
					"name": "DeepSeek 官Key",
					"platform": "openai",
					"models": [{"name": "deepseek-v4.1-flash", "pricing": {"input_price": 1e-6, "output_price": 4e-6}}]
				},
				{
					"name": "Claude",
					"platform": "anthropic",
					"models": [{"name": "claude-sonnet-4", "pricing": {"input_price": 3e-6, "output_price": 15e-6}}]
				}
			]
		}
	}`)
	refs, err := parseSub2PlazaReferenceJSON(plazaJSON)
	if err != nil {
		t.Fatalf("parseSub2PlazaReferenceJSON: %v", err)
	}
	dsRef := refs["deepseek-v4.1-flash"]
	if len(dsRef.AltTiers) != 1 || dsRef.AltTiers[0].TierKind != "peak_valley" {
		t.Fatalf("expected 1 peak_valley alt tier, got %+v", dsRef)
	}

	valleyOffer := EnrichedUpstreamModelOffer{
		UpstreamModel: storage.UpstreamModel{
			ModelName:   "deepseek-v4.1-flash",
			Vendor:      "DeepSeek",
			GroupName:   "deepseek 官key",
			Description: "和官方一样峰谷计费",
			GroupRatio:  0.3,
		},
		EffectiveGroupRatio: 0.3,
		StandardInputPer1M:  1,
		StandardOutputPer1M: 4,
	}
	evaluateOfferAgainstReference(&valleyOffer, &dsRef)
	if valleyOffer.PriceVsOfficialStatus != PriceVsOfficialPeakValley || isOfferPriceMismatch(valleyOffer.PriceVsOfficialStatus) {
		t.Fatalf("expected peak_valley without red mismatch, got %+v", valleyOffer)
	}
	if math.Abs(valleyOffer.EffectiveOfficialRatio-0.15) > 1e-4 {
		t.Fatalf("expected effective ratio 0.15x (0.3 * 0.5), got %v", valleyOffer.EffectiveOfficialRatio)
	}

	// 2. 单边缺失输出价（stdIn=3, stdOut=0 vs ref 3/15）不得误判 match 且不得虚低 mult=0.1667 抢占最低价
	claudeRef := refs["claude-sonnet-4"]
	halfOffer := EnrichedUpstreamModelOffer{
		UpstreamModel: storage.UpstreamModel{
			ModelName:  "claude-sonnet-4",
			Vendor:     "Anthropic",
			GroupRatio: 0.5,
		},
		EffectiveGroupRatio: 0.5,
		StandardInputPer1M:  3,
		StandardOutputPer1M: 0,
	}
	evaluateOfferAgainstReference(&halfOffer, &claudeRef)
	if halfOffer.PriceVsOfficialStatus == PriceVsOfficialMatch {
		t.Fatalf("missing output price must not be marked match: %+v", halfOffer)
	}
	if math.Abs(halfOffer.StandardPriceMultiplier-1.0) > 1e-4 || math.Abs(halfOffer.EffectiveOfficialRatio-0.5) > 1e-4 {
		t.Fatalf("missing output price must not deflate multiplier, got mult=%v eff=%v", halfOffer.StandardPriceMultiplier, halfOffer.EffectiveOfficialRatio)
	}

	// 3. 命名空间前缀归一化
	if got := storage.CanonicalUpstreamModelKey("MiniMaxAI/MiniMax-M2.5"); got != "minimax-m2.5" {
		t.Fatalf("CanonicalUpstreamModelKey(MiniMaxAI/MiniMax-M2.5) = %q", got)
	}
	if got := storage.CanonicalUpstreamModelKey("Qwen/Qwen3-14B"); got != "qwen3-14b" {
		t.Fatalf("CanonicalUpstreamModelKey(Qwen/Qwen3-14B) = %q", got)
	}
}

func TestUpstreamModelsGroupsEmptySlicesAreNotNull(t *testing.T) {
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "empty-plaza.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerUpstreamModels(r.Group("/api"), &Deps{
		DB:             db,
		Channels:       storage.NewChannels(db),
		UpstreamModels: storage.NewUpstreamModels(db),
	})
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/upstream-models/groups", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, field := range []string{`"groups":[]`, `"vendors":[]`, `"categories":[]`, `"billings":[]`} {
		if !strings.Contains(body, field) {
			t.Fatalf("expected non-null empty array %s in response: %s", field, body)
		}
	}
}

func TestConnectorErrorClassification(t *testing.T) {
	notEnabled := connector.HTTPStatusError(http.StatusNotFound, []byte(`{"message":"Model plaza is not enabled"}`))
	if !connector.IsUnsupportedError(notEnabled) || connector.IsAuthRejectedError(notEnabled) {
		t.Fatalf("expected unsupported & non-auth for 404 not enabled, kind=%s", connector.ClassifyError(notEnabled))
	}

	wafHdr := http.Header{"Content-Type": []string{"text/html"}, "CF-Ray": []string{"abc-SJC"}}
	wafErr := connector.HTTPStatusErrorWithHeaders(http.StatusForbidden, []byte(`<html><title>Just a moment...</title></html>`), wafHdr)
	if !connector.IsWAFError(wafErr) || connector.IsAuthRejectedError(wafErr) {
		t.Fatalf("WAF 403 must not trigger auth rejection, kind=%s", connector.ClassifyError(wafErr))
	}

	permErr := connector.HTTPStatusError(http.StatusForbidden, []byte(`{"message":"Personal API key does not permit write operations on this endpoint"}`))
	if !connector.IsPermissionError(permErr) || connector.IsAuthRejectedError(permErr) {
		t.Fatalf("read-only key 403 must not trigger auth rejection, kind=%s", connector.ClassifyError(permErr))
	}

	authErr := connector.HTTPStatusError(http.StatusUnauthorized, []byte(`{"message":"token expired"}`))
	if !connector.IsAuthRejectedError(authErr) {
		t.Fatalf("401 must trigger auth rejection")
	}
}
