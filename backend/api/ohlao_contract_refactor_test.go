package api

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type failingMonitorStub struct {
	err error
}

func (m *failingMonitorStub) RefreshBalance(context.Context, *storage.Channel) error { return m.err }
func (m *failingMonitorStub) RefreshRates(context.Context, *storage.Channel) error   { return m.err }
func (m *failingMonitorStub) CheckSubscriptionUsageAlerts(context.Context, *storage.Channel) error {
	return nil
}

type clearLoginChannelSvcStub struct {
	*channel.Service
	cleared *storage.Channel
}

func (s *clearLoginChannelSvcStub) ClearLoginInfo(id uint) (*storage.Channel, error) {
	if s.cleared != nil {
		return s.cleared, nil
	}
	return &storage.Channel{ID: id, Name: "cleared", Type: storage.ChannelTypeNewAPI, SiteURL: "https://example.com"}, nil
}

func TestP04ResponseUnwrappingContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	if err := channels.Create(&storage.Channel{
		Name:           "ch-contract",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://ch.example.com",
		Username:       "u",
		PasswordCipher: "enc",
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:          "broken-notify",
		Type:          storage.NotificationChannelType("unsupported"),
		ConfigCipher:  "bad",
		Subscriptions: "[]",
		Enabled:       true,
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	d := &Deps{
		DB:         db,
		Cipher:     cipher,
		Channels:   channels,
		Notifies:   notifies,
		ChannelSvc: &clearLoginChannelSvcStub{cleared: &storage.Channel{ID: 1, Name: "ch-contract", Type: storage.ChannelTypeNewAPI, SiteURL: "https://ch.example.com"}},
		Monitor:    &failingMonitorStub{err: errors.New("upstream unreachable")},
		Dispatcher: notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1}),
	}
	r := gin.New()
	apiGroup := r.Group("/api")
	registerOHLao(apiGroup, d)
	registerChannels(apiGroup, d)
	registerNotifications(apiGroup, d)

	t.Run("auto pricing run wraps applied and overview inside data", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/ohlao/auto-pricing/run", bytes.NewBufferString(`{"apply":false}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
			t.Fatalf("decode top: %v", err)
		}
		if _, hasApplied := top["applied"]; hasApplied {
			t.Fatalf("unexpected top-level applied key: %s", rec.Body.String())
		}
		if _, hasOK := top["ok"]; hasOK {
			t.Fatalf("unexpected top-level ok key: %s", rec.Body.String())
		}
		var wrapped struct {
			Data struct {
				Applied  int                      `json:"applied"`
				Overview OHLaoAutoPricingOverview `json:"overview"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &wrapped); err != nil {
			t.Fatalf("decode data: %v", err)
		}
		if wrapped.Data.Applied != 0 || wrapped.Data.Overview.Policy.Mode != "observe" {
			t.Fatalf("unexpected wrapped payload: %+v", wrapped.Data)
		}
	})

	t.Run("clear login info returns only data without top-level ok", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/channels/1/clear-login-info", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
			t.Fatalf("decode top: %v", err)
		}
		if _, hasOK := top["ok"]; hasOK {
			t.Fatalf("unexpected top-level ok key: %s", rec.Body.String())
		}
		if _, hasData := top["data"]; !hasData {
			t.Fatalf("missing data key: %s", rec.Body.String())
		}
	})

	t.Run("refresh-balance, refresh-rates and notify test return 502 on error", func(t *testing.T) {
		for _, path := range []string{
			"/api/channels/1/refresh-balance",
			"/api/channels/1/refresh-rates",
			"/api/notifications/channels/1/test",
		} {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("%s status = %d, want 502; body = %s", path, rec.Code, rec.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("%s decode error body: %v", path, err)
			}
			if strings.TrimSpace(body["error"]) == "" {
				t.Fatalf("%s missing error field: %s", path, rec.Body.String())
			}
		}
	})
}

func TestGroupStatusWrapsItemsAndGeneratedAtInsideData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(resetOHLaoRuntimeCachesForTest)
	resetOHLaoRuntimeCachesForTest()

	recSQL := &mockSQLRecorder{
		handler: func(query string, _ []driver.NamedValue) mockSQLResponse {
			if strings.Contains(query, "from groups g") {
				return mockSQLResponse{
					columns: []string{"group_id", "group_name", "platform", "rate_multiplier", "total_accounts", "available_accounts", "checked_status", "checked_at", "monitor_window_minutes", "default_mapped_model"},
					rows:    [][]driver.Value{{int64(1), "g1", "claude", float64(1.0), int64(2), int64(2), nil, nil, nil, nil}},
				}
			}
			return mockSQLResponse{}
		},
	}
	subDB := openMockSQLDB(t, recSQL)
	openOHLaoRuntimeDBFn = func(context.Context) (*sql.DB, error) { return subDB, nil }

	d := &Deps{}
	r := gin.New()
	r.GET("/api/ohlao/admin/group-status", func(c *gin.Context) { ohlaoAdminGroupStatuses(c, d) })

	// Call twice to exercise both fresh flight and cached response paths.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/ohlao/admin/group-status", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d status = %d, body = %s", i, rec.Code, rec.Body.String())
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
			t.Fatalf("call %d decode top: %v", i, err)
		}
		if _, hasGenAt := top["generated_at"]; hasGenAt {
			t.Fatalf("call %d has top-level generated_at: %s", i, rec.Body.String())
		}
		var payload struct {
			Data struct {
				Items       []ohlaoGroupStatus `json:"items"`
				GeneratedAt time.Time          `json:"generated_at"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("call %d decode payload: %v", i, err)
		}
		if len(payload.Data.Items) != 1 || payload.Data.GeneratedAt.IsZero() {
			t.Fatalf("call %d unexpected data: %+v", i, payload.Data)
		}
	}
}

func TestSub2WriteDisabledReturnsUnified403Forbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")

	db := openTestDB(t)
	channels := storage.NewChannels(db)
	if err := channels.Create(&storage.Channel{
		Name:           "ch-lock",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://ch.example.com",
		Username:       "u",
		PasswordCipher: "enc",
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	d := &Deps{
		DB:         db,
		Channels:   channels,
		ChannelSvc: &clearLoginChannelSvcStub{},
	}
	r := gin.New()
	apiGroup := r.Group("/api")
	registerOHLao(apiGroup, d)
	registerChannels(apiGroup, d)

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/ohlao/scheduler/adaptive/run", `{}`},
		{http.MethodPost, "/api/ohlao/scheduler/adaptive/rollback", `{}`},
		{http.MethodPost, "/api/ohlao/scheduler/ai-advisor/apply", `{"account_id":1,"action":"pause_candidate"}`},
		{http.MethodPost, "/api/ohlao/auto-pricing/run", `{"apply":true}`},
		{http.MethodPost, "/api/ohlao/auto-pricing/groups/1/restore-baseline", `{}`},
		{http.MethodPatch, "/api/ohlao/scheduler/strategy", `{"fast_policy_force_priority":true}`},
		{http.MethodPost, "/api/ohlao/scheduler/accounts/1/pause", `{}`},
		{http.MethodPost, "/api/ohlao/scheduler/accounts/1/resume", `{}`},
		{http.MethodPatch, "/api/ohlao/scheduler/accounts/1/active", `{"active":false}`},
		{http.MethodPatch, "/api/ohlao/scheduler/accounts/1/priority", `{"priority":10}`},
		{http.MethodPatch, "/api/ohlao/groups/rate", `{"group_name":"g1","rate_multiplier":1.0}`},
		{http.MethodPatch, "/api/ohlao/scheduler/accounts/1/rate-guard-exemption", `{"exempt":true}`},
		{http.MethodPost, "/api/channels/1/keys-workspace/provision", `{"name":"k","sync_to_sub2api":true}`},
		{http.MethodPost, "/api/channels/1/api-keys/10/sync-to-sub2api", `{"platform":"openai","base_url":"https://api.example.com"}`},
		{http.MethodPut, "/api/channels/1/keys-workspace/accounts/20/groups", `{"group_ids":[1]}`},
		{http.MethodPost, "/api/channels/1/api-keys/10/delete", `{"sub2api_action":"delete_account","account_ids":[20]}`},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s status = %d, want 403; body = %s", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestApplyGroupRateAdjustmentsDoesNotMutateInputSlice(t *testing.T) {
	upstream := 0.50
	effUpstream := 0.40
	origMargin := -0.10
	origEffMargin := 0.00
	original := []ohlaoRateMonitorItem{
		{
			ChannelID:              1,
			LocalGroupID:           10,
			LocalRatio:             0.40,
			UpstreamRatio:          &upstream,
			Margin:                 &origMargin,
			EffectiveUpstreamRatio: &effUpstream,
			EffectiveMargin:        &origEffMargin,
		},
		{
			ChannelID:    2,
			LocalGroupID: 20,
			LocalRatio:   0.80,
		},
	}

	updated := applyGroupRateAdjustmentsToMonitorItems(original, map[int64]float64{10: 0.65})
	if original[0].LocalRatio != 0.40 || *original[0].Margin != -0.10 || *original[0].EffectiveMargin != 0.00 {
		t.Fatalf("input slice was mutated in place: %+v", original[0])
	}
	if updated[0].LocalRatio != 0.65 {
		t.Fatalf("updated[0].LocalRatio = %v, want 0.65", updated[0].LocalRatio)
	}
	if updated[0].Margin == nil || *updated[0].Margin < 0.1499 || *updated[0].Margin > 0.1501 {
		t.Fatalf("updated[0].Margin = %v, want 0.15", updated[0].Margin)
	}
	if updated[0].EffectiveMargin == nil || *updated[0].EffectiveMargin < 0.2499 || *updated[0].EffectiveMargin > 0.2501 {
		t.Fatalf("updated[0].EffectiveMargin = %v, want 0.25", updated[0].EffectiveMargin)
	}
	if updated[1].LocalRatio != 0.80 {
		t.Fatalf("unrelated group modified: %+v", updated[1])
	}
}

func TestInvalidateChannelRelatedCachesClearsRegisteredCaches(t *testing.T) {
	db := openTestDB(t)
	d := &Deps{
		DB: db,
		cashflowCache: map[string]ohlaoCashflowCacheEntry{
			"today": {cachedAt: time.Now()},
		},
	}

	ohlaoRealPricingCacheMu.Lock()
	ohlaoRealPricingCache["k"] = ohlaoRealPricingCacheEntry{}
	ohlaoRealPricingCacheMu.Unlock()

	ohlaoBusinessCacheMu.Lock()
	ohlaoBusinessCache["k"] = ohlaoBusinessCacheEntry{}
	ohlaoBusinessCacheMu.Unlock()

	if err := db.Create(&storage.OHLaoRateMonitorCache{
		CacheKey:    "today:all",
		RangeKey:    "today",
		RangeStart:  "2026-12-06",
		RangeEnd:    "2026-12-06",
		ChannelKey:  "all",
		PayloadJSON: "{}",
	}).Error; err != nil {
		t.Fatalf("seed rate monitor cache: %v", err)
	}

	invalidateChannelRelatedCaches(context.Background(), d, 1)

	ohlaoRealPricingCacheMu.Lock()
	realLen := len(ohlaoRealPricingCache)
	ohlaoRealPricingCacheMu.Unlock()
	if realLen != 0 {
		t.Fatalf("ohlaoRealPricingCache not cleared: len=%d", realLen)
	}

	ohlaoBusinessCacheMu.Lock()
	bizLen := len(ohlaoBusinessCache)
	ohlaoBusinessCacheMu.Unlock()
	if bizLen != 0 {
		t.Fatalf("ohlaoBusinessCache not cleared: len=%d", bizLen)
	}

	d.cashflowMu.Lock()
	cashflowNil := d.cashflowCache == nil
	d.cashflowMu.Unlock()
	if !cashflowNil {
		t.Fatal("cashflowCache not cleared")
	}

	var count int64
	if err := db.Model(&storage.OHLaoRateMonitorCache{}).Count(&count).Error; err != nil {
		t.Fatalf("count rate monitor cache: %v", err)
	}
	if count != 0 {
		t.Fatalf("rate monitor cache not cleared: count=%d", count)
	}
}
