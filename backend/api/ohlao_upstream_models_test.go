package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestUpstreamModelsAggregatedAndKeyLinkage(t *testing.T) {
	gin.SetMode(gin.TestMode)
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
	balXT := 12.0
	chSix := &storage.Channel{Name: "SIX", Type: storage.ChannelTypeSub2API, SiteURL: "https://six.example", Username: "u1", PasswordCipher: "p", DiscountRate: 1, LastBalance: &balSix}
	chXT := &storage.Channel{Name: "XT", Type: storage.ChannelTypeSub2API, SiteURL: "https://xt.example", Username: "u2", PasswordCipher: "p", DiscountRate: 0.8, LastBalance: &balXT}
	if err := channels.Create(chSix); err != nil {
		t.Fatalf("create SIX: %v", err)
	}
	if err := channels.Create(chXT); err != nil {
		t.Fatalf("create XT: %v", err)
	}

	// 插入全网密钥池快照：SIX GPT-Pro 已接入，SIX GPT-002 未建 Key（形成最优价未接入机会）
	now := time.Now()
	if err := db.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            chSix.ID,
		UpstreamKeyID:        1001,
		ChannelName:          chSix.Name,
		ChannelType:          string(chSix.Type),
		KeyName:              "SIX-PRO-01",
		KeyMasked:            "sk-six***01",
		UpstreamGroup:        "ChatGPT-Pro",
		UpstreamGroupID:      192,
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

	// 写入两家渠道共 3 条同模型报价（大小写混写验证大小写不敏感聚合）
	_, err = models.ReplaceChannelWithDiff(chSix.ID, []storage.UpstreamModel{
		{
			ChannelID:   chSix.ID,
			ChannelName: chSix.Name,
			GroupID:     302,
			GroupName:   "GPT 002",
			ModelName:   "gpt-6-astra",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.00001,
			OutputPrice: 0.00005,
			RawJSON:     `{"group":{"id":302,"name":"GPT 002","rate_multiplier":0.035}}`,
		},
		{
			ChannelID:   chSix.ID,
			ChannelName: chSix.Name,
			GroupID:     192,
			GroupName:   "ChatGPT-Pro",
			ModelName:   "gpt-6-astra",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.00001,
			OutputPrice: 0.00005,
			RawJSON:     `{"group":{"id":192,"name":"ChatGPT-Pro","rate_multiplier":0.25}}`,
		},
	})
	if err != nil {
		t.Fatalf("seed SIX models: %v", err)
	}
	_, err = models.ReplaceChannelWithDiff(chXT.ID, []storage.UpstreamModel{
		{
			ChannelID:   chXT.ID,
			ChannelName: chXT.Name,
			GroupID:     7,
			GroupName:   "ChatGPT-VIP",
			ModelName:   "GPT-6-Astra",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.00001,
			OutputPrice: 0.00005,
			RawJSON:     `{"group":{"id":7,"name":"ChatGPT-VIP","rate_multiplier":0.1}}`,
		},
	})
	if err != nil {
		t.Fatalf("seed XT models: %v", err)
	}

	deps := &Deps{DB: db, Channels: channels, UpstreamModels: models}
	r := gin.New()
	registerUpstreamModels(r.Group("/api"), deps)

	// 1. 聚合查询验证：3 条合并成 1 个模型，折后排序应为 SIX GPT 002 ($0.35/$1.75) < XT 8折×0.1 ($0.80/$4.00) < SIX Pro ($2.50/$12.50)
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
	if aggResp.Data.Total != 1 || len(aggResp.Data.Items) != 1 {
		t.Fatalf("expected 1 aggregated model, got %+v", aggResp.Data)
	}
	item := aggResp.Data.Items[0]
	if item.ChannelCount != 2 || item.OfferCount != 3 || item.Vendor != "OpenAI" {
		t.Fatalf("unexpected aggregated summary: %+v", item)
	}
	if item.LinkageStatus != "linked" || !item.BestOfferUnlinked {
		t.Fatalf("expected linked overall + best_offer_unlinked=true, got status=%s unlinked=%v", item.LinkageStatus, item.BestOfferUnlinked)
	}
	if item.Offers[0].GroupName != "GPT 002" || !item.Offers[0].IsCheapest {
		t.Fatalf("expected cheapest offer to be GPT 002, got %+v", item.Offers[0])
	}
	if math.Abs(item.Offers[0].EffectiveInputPer1M-0.35) > 1e-4 {
		t.Fatalf("expected SIX GPT 002 effective input $0.35/1M, got %v", item.Offers[0].EffectiveInputPer1M)
	}
	if item.Offers[1].ChannelName != "XT" || math.Abs(item.Offers[1].EffectiveInputPer1M-0.80) > 1e-4 {
		t.Fatalf("expected 2nd offer to be XT @ $0.80/1M (0.1x * 0.8 discount), got %s @ %v", item.Offers[1].ChannelName, item.Offers[1].EffectiveInputPer1M)
	}
	if item.Offers[2].KeyStatus != "linked" || item.Offers[2].LinkedAccountCount != 2 {
		t.Fatalf("expected SIX ChatGPT-Pro to link 2 Sub2API accounts, got status=%s count=%d", item.Offers[2].KeyStatus, item.Offers[2].LinkedAccountCount)
	}

	// 2. 分组统计接口验证 distinctModels / linkedModels / opportunityModels / vendors
	req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/upstream-models/groups", nil)
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("groups status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	var grpResp struct {
		Data struct {
			DistinctModels    int `json:"distinctModels"`
			TotalOffers       int `json:"totalOffers"`
			LinkedModels      int `json:"linkedModels"`
			OpportunityModels int `json:"opportunityModels"`
			Vendors           []struct {
				Vendor string `json:"vendor"`
			} `json:"vendors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &grpResp); err != nil {
		t.Fatalf("decode groups: %v", err)
	}
	if grpResp.Data.DistinctModels != 1 || grpResp.Data.TotalOffers != 3 || grpResp.Data.LinkedModels != 1 || grpResp.Data.OpportunityModels != 1 || len(grpResp.Data.Vendors) != 1 {
		t.Fatalf("unexpected groups summary: %+v", grpResp.Data)
	}
}
