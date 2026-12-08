package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func autopilotJSONBody(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return bytes.NewReader(raw)
}

func openTestSQLiteGorm(t *testing.T) *Deps {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "autopilot_test.db")
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   dbPath,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return &Deps{
		DB:       db,
		Channels: storage.NewChannels(db),
		Rates:    storage.NewRates(db),
	}
}

func TestIsOHLaoRateItemInvertedUsesEffectiveNetMargin(t *testing.T) {
	// Low-multiplier group: sell=0.085, nominal upstream=0.080 (margin=+0.005).
	// Under legacy -0.01 threshold this was NOT caught, even though with 5% seller discount
	// netSell = 0.08075 and net margin is only 0.9%, breaching a 5% min net margin floor.
	up := 0.080
	effUp := 0.080
	margin := 0.005
	effMargin := 0.005
	item := ohlaoRateMonitorItem{
		ChannelID:              1,
		ChannelMonitorEnabled:  true,
		AccountID:              101,
		LocalGroupID:           103,
		LocalGroup:             "ChatGPT 稳定",
		LocalRatio:             0.085,
		Matched:                true,
		UpstreamRatio:          &up,
		EffectiveUpstreamRatio: &effUp,
		Margin:                 &margin,
		EffectiveMargin:        &effMargin,
	}

	// Legacy mode (minNetMarginPct=0, sellerDiscountPct=0) stays backward compatible.
	if isOHLaoRateItemInverted(item, 0, 0) {
		t.Fatal("legacy mode should not invert positive +0.005 margin")
	}
	// Autopilot policy (minNetMargin=5%, sellerDiscount=5%) MUST catch this thin/loss-prone spread.
	if !isOHLaoRateItemInverted(item, 5.0, 5.0) {
		t.Fatal("autopilot net-margin policy must flag 0.080 cost on 0.085 sell (5% seller discount + 5% floor)")
	}

	// Safe cheap account: 0.050 cost on 0.085 sell -> netSell=0.08075, margin=38% -> safe.
	cheap := 0.050
	cheapMargin := 0.035
	item.UpstreamRatio = &cheap
	item.EffectiveUpstreamRatio = &cheap
	item.Margin = &cheapMargin
	item.EffectiveMargin = &cheapMargin
	if isOHLaoRateItemInverted(item, 5.0, 5.0) {
		t.Fatal("safe 38% net margin account must not be flagged as inverted")
	}
}

func TestMergeSafeModelMappingPreservesCustomAliases(t *testing.T) {
	current := map[string]string{
		"gpt-5.6-sol":     "gpt-5.6-sol",
		"deprecated-old":  "deprecated-old",
		"promo-custom-v1": "deepseek-v4-pro", // custom alias: key != value MUST stay!
	}
	upstream := []string{"gpt-5.6-sol", "gpt-6.2-astra", "gpt-6.2-sol"}
	next, added, removed, changed := mergeSafeModelMapping(current, upstream)
	if !changed {
		t.Fatal("expected changed=true")
	}
	if len(added) != 2 {
		t.Fatalf("added=%v, want 2", added)
	}
	if removed != 1 {
		t.Fatalf("removed=%d, want 1", removed)
	}
	if next["promo-custom-v1"] != "deepseek-v4-pro" {
		t.Fatalf("custom alias was lost: %+v", next)
	}
	if _, exists := next["deprecated-old"]; exists {
		t.Fatalf("deprecated 1:1 model should have been removed: %+v", next)
	}
	if next["gpt-6.2-astra"] != "gpt-6.2-astra" {
		t.Fatalf("new upstream model missing: %+v", next)
	}
}

func TestCapabilityTagsInferenceAndMatching(t *testing.T) {
	ufTags := inferCapabilityTags("ChatGPT 免费UltraFast", "全模型不降智，免费 UltraFast")
	if !capabilityTagsCompatible([]string{"ultrafast_free", "no_degrade"}, ufTags) {
		t.Fatalf("expected ultrafast_free + no_degrade tags, got %v", ufTags)
	}
	plainOfficial := inferCapabilityTags("HJM-OAIG-01", "官方 API Key 专线")
	if capabilityTagsCompatible([]string{"ultrafast_free"}, plainOfficial) {
		t.Fatalf("plain official key must NOT match ultrafast_free contract: %v", plainOfficial)
	}
}

func TestAutopilotPolicyPersistenceAndDigestGeneration(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()

	def := loadOHLaoAutopilotPolicy(ctx, d.DB)
	if def.Mode != autopilotModeObserve || def.MinUniqueProviders != 2 || def.BlastRadiusMaxPer10m != 6 {
		t.Fatalf("unexpected default policy: %+v", def)
	}

	def.Mode = autopilotModeStopLoss
	def.MinNetMarginPct = 8.5
	def.SellerDiscountFactorPct = 6.0
	saved, err := saveOHLaoAutopilotPolicy(ctx, d.DB, def)
	if err != nil {
		t.Fatalf("save policy: %v", err)
	}
	if saved.Mode != autopilotModeStopLoss || saved.MinNetMarginPct != 8.5 {
		t.Fatalf("unexpected saved policy: %+v", saved)
	}

	// Insert sample auto_applied & pending actions and verify blast-radius & digest output.
	now := time.Now()
	_, err = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey:    "real_cost_surge:1:6186:168",
		Kind:        autopilotKindRealCostSurge,
		Severity:    notify.SeverityP0,
		Status:      autopilotStatusAutoApplied,
		Title:       "实测暗涨熔断：MD-FAST-01 已自动移出 168 组",
		CanRollback: true,
		AppliedAt:   &now,
	})
	if err != nil {
		t.Fatalf("upsert auto action: %v", err)
	}
	_, err = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey: "single_provider:174",
		Kind:     autopilotKindSingleProviderRisk,
		Severity: notify.SeverityP1,
		Status:   autopilotStatusPending,
		Title:    "单点上游风险：ChatGPT 官Key 仅剩 1/2 家厂商",
	})
	if err != nil {
		t.Fatalf("upsert pending action: %v", err)
	}
	// Duplicate pending DedupKey must update in place rather than duplicate rows.
	created, err := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey: "single_provider:174",
		Kind:     autopilotKindSingleProviderRisk,
		Severity: notify.SeverityP1,
		Status:   autopilotStatusPending,
		Title:    "单点上游风险：ChatGPT 官Key 仅剩 1/2 家厂商（已刷新）",
	})
	if err != nil || created {
		t.Fatalf("duplicate pending action should update in place, created=%v err=%v", created, err)
	}

	used10m, tripped := checkAutopilotBlastRadius(ctx, d.DB, saved)
	if used10m != 1 || tripped {
		t.Fatalf("blast radius = (%d, %v), want (1, false)", used10m, tripped)
	}

	msg, err := RunOHLaoAutopilotDigest(ctx, d, "morning", false)
	if err != nil {
		t.Fatalf("digest error: %v", err)
	}
	if msg.Event != storage.EventDailyAutopilotDigest || msg.DeepLink != "/autopilot" {
		t.Fatalf("unexpected digest msg: %+v", msg)
	}
}

func TestKeyHubOverviewAndStandbyHTTPFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := openTestSQLiteGorm(t)
	now := time.Now()
	if err := d.DB.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            7,
		UpstreamKeyID:        701,
		ChannelName:          "SIX",
		ChannelType:          "newapi",
		KeyName:              "SIX-FAST-01",
		KeyMasked:            "sk-six***01",
		UpstreamGroup:        "ChatGPT-UltraFast",
		InferredPlatform:     "openai",
		UpstreamRatio:        0.12,
		EffectiveRatio:       0.12,
		UpstreamStatus:       1,
		CapabilityTagsJSON:   `["ultrafast_free"]`,
		LinkedAccountIDsJSON: `[]`,
		LinkedGroupIDsJSON:   `[]`,
		HealthFlag:           "arbitrage",
		FirstSeenAt:          now,
		LastSeenAt:           now,
		UpdatedAt:            now,
	}).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}

	r := gin.New()
	r.GET("/api/ohlao/key-hub/overview", func(c *gin.Context) { ohlaoGetKeyHubOverview(c, d) })
	r.POST("/api/ohlao/key-hub/keys/:channel_id/:key_id/standby", func(c *gin.Context) { ohlaoSetKeyHubStandby(c, d) })

	// Approve standby.
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/ohlao/key-hub/keys/7/701/standby",
		autopilotJSONBody(t, map[string]any{"standby_approved": true, "capability_tags": []string{"ultrafast_free"}}))
	req1.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("standby status = %d body=%s", w1.Code, w1.Body.String())
	}

	// Query filtered standby view.
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/key-hub/overview?filter=standby", nil)
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", w2.Code, w2.Body.String())
	}
	var resp struct {
		Data ohlaoKeyHubOverview `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if resp.Data.Summary.StandbyApproved != 1 || resp.Data.Summary.ArbitrageKeys != 1 || len(resp.Data.Items) != 1 {
		t.Fatalf("unexpected key hub overview: %+v", resp.Data)
	}
}
