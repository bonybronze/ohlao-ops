package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

func setupModelPricingSyncTestDeps(t *testing.T, groupState *sub2api.LocalGroup) (*Deps, *[]sub2api.GroupModelPricing) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "pricing_sync_test.db"),
	})
	if err != nil {
		t.Fatalf("open storage db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	channels := storage.NewChannels(db)
	models := storage.NewUpstreamModels(db)
	ch := &storage.Channel{
		Name:           "Acme Relay",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://acme.example",
		DiscountRate:   0.8,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	seedRows := []storage.UpstreamModel{
		{
			ChannelID:       ch.ID,
			ChannelName:     ch.Name,
			GroupName:       "claude-pro",
			ModelName:       "claude-sonnet-4-5",
			Platform:        "anthropic",
			Category:        storage.CategoryText,
			BillingKind:     storage.BillingKindToken,
			GroupRatio:      0.5,
			InputPrice:      0.000003,   // $3 / 1M
			OutputPrice:     0.000015,   // $15 / 1M
			CacheReadPrice:  0.0000003,  // $0.3 / 1M
			CacheWritePrice: 0.00000375, // $3.75 / 1M
		},
		{
			ChannelID:       ch.ID,
			ChannelName:     ch.Name,
			GroupName:       "claude-pro",
			ModelName:       "deepseek-v4-custom",
			Platform:        "openai",
			Category:        storage.CategoryText,
			BillingKind:     storage.BillingKindToken,
			GroupRatio:      0.5,
			ModelRatio:      1.5, // NewAPI style -> $3 / 1M input
			CompletionRatio: 4.0, // -> $12 / 1M output
		},
		{
			ChannelID:       ch.ID,
			ChannelName:     ch.Name,
			GroupName:       "claude-pro",
			ModelName:       "gpt-image-1",
			Platform:        "openai",
			Category:        storage.CategoryImage,
			BillingKind:     storage.BillingKindPerRequest,
			GroupRatio:      0.5,
			PerRequestPrice: 0.04,
		},
		{
			ChannelID:   ch.ID,
			ChannelName: ch.Name,
			GroupName:   "claude-pro",
			ModelName:   "default-official-only",
			Platform:    "openai",
			Category:    storage.CategoryText,
			BillingKind: storage.BillingKindToken,
			GroupRatio:  0.5,
		},
	}
	if _, err := models.ReplaceChannelWithDiff(ch.ID, seedRows); err != nil {
		t.Fatalf("seed upstream models: %v", err)
	}

	var lastPutPricing []sub2api.GroupModelPricing
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/groups/10":
			_ = json.NewEncoder(w).Encode(gin.H{"data": groupState})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/admin/groups/10":
			var body struct {
				ModelPricing []sub2api.GroupModelPricing `json:"model_pricing"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			lastPutPricing = body.ModelPricing
			groupState.ModelPricing = body.ModelPricing
			_ = json.NewEncoder(w).Encode(gin.H{"data": groupState})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	origResolver := resolveModelPricingGroupClient
	resolveModelPricingGroupClient = func(context.Context, *Deps) (*sub2api.LocalGroupAdminClient, error) {
		return sub2api.NewLocalGroupAdminClientWithConfig(srv.URL, "sk-admin-test", srv.Client()), nil
	}
	t.Cleanup(func() { resolveModelPricingGroupClient = origResolver })

	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	return &Deps{
		DB:             db,
		Channels:       channels,
		UpstreamModels: models,
	}, &lastPutPricing
}

func TestModelPricingSyncPreviewAndApplyIncrementalMerge(t *testing.T) {
	inOld := 0.000002
	outOld := 0.000010
	keepIn := 0.000005
	keepOut := 0.000025

	groupState := &sub2api.LocalGroup{
		ID:             10,
		Name:           "Claude-Pro",
		Platform:       "anthropic",
		RateMultiplier: 0.85,
		ModelPricing: []sub2api.GroupModelPricing{
			// Multi-model entry: claude-sonnet-4-5 will be split out while claude-opus-4 MUST stay intact!
			{
				Platform:    "anthropic",
				Models:      []string{"claude-sonnet-4-5", "claude-opus-4"},
				BillingMode: "token",
				InputPrice:  &inOld,
				OutputPrice: &outOld,
				Intervals:   json.RawMessage(`[{"min_tokens":200000,"input_multiplier":2}]`),
			},
			// Completely untouched model entry
			{
				Platform:    "anthropic",
				Models:      []string{"claude-haiku-4"},
				BillingMode: "token",
				InputPrice:  &keepIn,
				OutputPrice: &keepOut,
			},
		},
	}

	deps, lastPut := setupModelPricingSyncTestDeps(t, groupState)
	r := gin.New()
	r.POST("/ohlao/upstream-models/pricing-sync/preview", func(c *gin.Context) { ohlaoPreviewModelPricingSync(c, deps) })
	r.POST("/ohlao/upstream-models/pricing-sync/apply", func(c *gin.Context) { ohlaoApplyModelPricingSync(c, deps) })

	// 1. Preview in standard mode (default)
	body, _ := json.Marshal(modelPricingSyncRequest{
		TargetGroupID: 10,
		ChannelID:     1,
		UpstreamGroup: "claude-pro",
		PriceMode:     "standard",
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ohlao/upstream-models/pricing-sync/preview", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var prevEnv struct {
		Data modelPricingSyncPreviewResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prevEnv); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if prevEnv.Data.Summary.Add != 2 || prevEnv.Data.Summary.Update != 1 || prevEnv.Data.Summary.Skipped != 1 {
		t.Fatalf("unexpected standard preview summary: %+v", prevEnv.Data.Summary)
	}
	if prevEnv.Data.Summary.PreservedExisting != 2 {
		t.Fatalf("expected 2 untouched existing models preserved (opus + haiku), got %d", prevEnv.Data.Summary.PreservedExisting)
	}

	// 2. Preview in effective mode should emit warning when target group rate != 1 and scale by gr * discount (0.5 * 0.8 = 0.4)
	effBody, _ := json.Marshal(modelPricingSyncRequest{
		TargetGroupID: 10,
		ChannelID:     1,
		UpstreamGroup: "claude-pro",
		PriceMode:     "effective",
	})
	recEff := httptest.NewRecorder()
	r.ServeHTTP(recEff, httptest.NewRequest(http.MethodPost, "/ohlao/upstream-models/pricing-sync/preview", bytes.NewReader(effBody)))
	if recEff.Code != http.StatusOK {
		t.Fatalf("effective preview status = %d", recEff.Code)
	}
	var effEnv struct {
		Data modelPricingSyncPreviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recEff.Body.Bytes(), &effEnv)
	if len(effEnv.Data.Warnings) == 0 {
		t.Fatalf("expected rate multiplier warning in effective mode when group rate = 0.85")
	}
	for _, it := range effEnv.Data.Items {
		if it.ModelName == "claude-sonnet-4-5" {
			// $3 * 0.5 * 0.8 = $1.2 / 1M
			if it.Proposed == nil || it.Proposed.InputPer1M == nil || *it.Proposed.InputPer1M != 1.2 {
				t.Fatalf("expected effective input 1.2/1M, got %+v", it.Proposed)
			}
		}
	}

	// 3. Apply standard sync for claude-sonnet-4-5 and deepseek-v4-custom only
	applyBody, _ := json.Marshal(modelPricingSyncRequest{
		TargetGroupID: 10,
		ChannelID:     1,
		UpstreamGroup: "claude-pro",
		PriceMode:     "standard",
		Models:        []string{"claude-sonnet-4-5", "deepseek-v4-custom"},
	})
	recApply := httptest.NewRecorder()
	r.ServeHTTP(recApply, httptest.NewRequest(http.MethodPost, "/ohlao/upstream-models/pricing-sync/apply", bytes.NewReader(applyBody)))
	if recApply.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body = %s", recApply.Code, recApply.Body.String())
	}

	// Verify incremental merge: claude-opus-4 preserved with its intervals, claude-haiku-4 preserved,
	// and claude-sonnet-4-5 + deepseek-v4-custom added without duplicate model conflicts!
	seen := map[string]int{}
	opusHadIntervals := false
	for _, entry := range *lastPut {
		for _, m := range entry.Models {
			seen[m]++
			if m == "claude-opus-4" && len(entry.Intervals) > 0 {
				opusHadIntervals = true
			}
		}
	}
	if seen["claude-opus-4"] != 1 || !opusHadIntervals {
		t.Fatalf("expected claude-opus-4 preserved with intervals, got entries=%+v", *lastPut)
	}
	if seen["claude-haiku-4"] != 1 || seen["claude-sonnet-4-5"] != 1 || seen["deepseek-v4-custom"] != 1 {
		t.Fatalf("unexpected model counts after merge: %+v", seen)
	}
}

func TestModelPricingSyncRespectsWriteDisabled(t *testing.T) {
	groupState := &sub2api.LocalGroup{ID: 10, Name: "Claude-Pro", Platform: "anthropic", RateMultiplier: 1}
	deps, _ := setupModelPricingSyncTestDeps(t, groupState)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")

	r := gin.New()
	r.POST("/ohlao/upstream-models/pricing-sync/apply", func(c *gin.Context) { ohlaoApplyModelPricingSync(c, deps) })
	body, _ := json.Marshal(modelPricingSyncRequest{TargetGroupID: 10, ChannelID: 1, UpstreamGroup: "claude-pro"})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ohlao/upstream-models/pricing-sync/apply", bytes.NewReader(body)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when write disabled, got %d (%s)", rec.Code, rec.Body.String())
	}
}
