package api

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type rateDiscountChannelServiceStub struct {
	apiKeyChannelServiceStub
	pagesByChannel map[uint]*connector.APIKeyPage
}

func (s *rateDiscountChannelServiceStub) ListAPIKeys(ctx context.Context, channelID uint, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	if page, ok := s.pagesByChannel[channelID]; ok {
		return page, nil
	}
	return &connector.APIKeyPage{}, nil
}

func TestBuildOHLaoRateMonitorItemsCalculatesEffectiveDiscount(t *testing.T) {
	stub := &rateDiscountChannelServiceStub{
		pagesByChannel: map[uint]*connector.APIKeyPage{
			1: {
				Items: []connector.APIKey{
					{
						ID:         101,
						Name:       "alpha-key",
						Key:        "sk-test-alpha",
						Group:      "vip",
						GroupRatio: 2.0,
					},
				},
				Total: 1,
			},
			2: {
				Items: []connector.APIKey{
					{
						ID:         102,
						Name:       "beta-key",
						Key:        "sk-test-beta",
						Group:      "vip",
						GroupRatio: 2.0,
					},
				},
				Total: 1,
			},
		},
	}
	channels := []storage.Channel{
		{
			ID:             1,
			Name:           "discount-65",
			Type:           storage.ChannelTypeNewAPI,
			SiteURL:        "https://alpha-one.test",
			MonitorEnabled: true,
			DiscountRate:   0.65,
		},
		{
			ID:             2,
			Name:           "fallback-default",
			Type:           storage.ChannelTypeNewAPI,
			SiteURL:        "https://beta-two.test",
			MonitorEnabled: true,
			DiscountRate:   0,
		},
	}
	accounts := []ohlaoAccountKeyBaseline{
		{
			ID:       10,
			Name:     "acct-1",
			Platform: "openai",
			BaseURL:  "https://alpha-one.test/v1",
			APIKey:   "sk-test-alpha",
			Status:   "active",
			GroupRates: []ohlaoSchedulerGroupRate{
				{ID: 1, Name: "vip-group", RateMultiplier: 1.5},
			},
		},
		{
			ID:       20,
			Name:     "acct-2",
			Platform: "openai",
			BaseURL:  "https://beta-two.test/v1",
			APIKey:   "sk-test-beta",
			Status:   "active",
			GroupRates: []ohlaoSchedulerGroupRate{
				{ID: 1, Name: "vip-group", RateMultiplier: 1.5},
			},
		},
	}

	items, errs := buildOHLaoRateMonitorItems(context.Background(), &Deps{ChannelSvc: stub}, channels, accounts, nil)
	if len(errs) != 0 {
		t.Fatalf("unexpected rate monitor errs: %+v", errs)
	}
	if len(items) != 2 {
		t.Fatalf("items len = %d, want 2", len(items))
	}

	byChannel := map[uint]ohlaoRateMonitorItem{}
	for _, item := range items {
		byChannel[item.ChannelID] = item
	}

	ch1 := byChannel[1]
	if ch1.UpstreamRatio == nil || *ch1.UpstreamRatio != 2.0 {
		t.Fatalf("ch1 upstream_ratio = %v, want 2.0", ch1.UpstreamRatio)
	}
	if ch1.Margin == nil || math.Abs(*ch1.Margin-(-0.5)) > 1e-6 {
		t.Fatalf("ch1 margin = %v, want -0.5", ch1.Margin)
	}
	if ch1.ChannelDiscountRate != 0.65 {
		t.Fatalf("ch1 channel_discount_rate = %v, want 0.65", ch1.ChannelDiscountRate)
	}
	if ch1.EffectiveUpstreamRatio == nil || math.Abs(*ch1.EffectiveUpstreamRatio-1.3) > 1e-6 {
		t.Fatalf("ch1 effective_upstream_ratio = %v, want 1.3", ch1.EffectiveUpstreamRatio)
	}
	if ch1.EffectiveMargin == nil || math.Abs(*ch1.EffectiveMargin-0.2) > 1e-6 {
		t.Fatalf("ch1 effective_margin = %v, want 0.2", ch1.EffectiveMargin)
	}

	ch2 := byChannel[2]
	if ch2.ChannelDiscountRate != 1.0 {
		t.Fatalf("ch2 channel_discount_rate = %v, want 1.0", ch2.ChannelDiscountRate)
	}
	if ch2.EffectiveUpstreamRatio == nil || math.Abs(*ch2.EffectiveUpstreamRatio-2.0) > 1e-6 {
		t.Fatalf("ch2 effective_upstream_ratio = %v, want 2.0", ch2.EffectiveUpstreamRatio)
	}
	if ch2.EffectiveMargin == nil || math.Abs(*ch2.EffectiveMargin-(-0.5)) > 1e-6 {
		t.Fatalf("ch2 effective_margin = %v, want -0.5", ch2.EffectiveMargin)
	}
}

func TestChannelEndpointsPersistAndValidateDiscountRate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	channelsRepo := storage.NewChannels(db)
	svc := channel.NewService(
		channelsRepo,
		storage.NewAuthSessions(db),
		storage.NewCaptchas(db),
		storage.NewRates(db),
		storage.NewMonitorLogs(db),
		cipher,
	)
	d := &Deps{
		DB:         db,
		Channels:   channelsRepo,
		ChannelSvc: svc,
		Cipher:     cipher,
	}
	router := gin.New()
	apiGroup := router.Group("/api")
	registerChannels(apiGroup, d)

	// Invalid discount rate rejected.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/channels", strings.NewReader(`{
		"name":"invalid-discount",
		"type":"newapi",
		"site_url":"https://invalid.example.com",
		"username":"u",
		"password":"p",
		"discount_rate":0
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid discount_rate status = %d, want 400 (%s)", w.Code, w.Body.String())
	}

	// Valid discount rate persisted.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/channels", strings.NewReader(`{
		"name":"valid-discount",
		"type":"newapi",
		"site_url":"https://valid.example.com",
		"username":"u",
		"password":"p",
		"discount_rate":0.72
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("POST valid discount_rate status = %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"discount_rate":0.72`) {
		t.Fatalf("POST response missing discount_rate 0.72: %s", w.Body.String())
	}
}
