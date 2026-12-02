package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bejix/upstream-ops/backend/channel"
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type quickBootstrapMonitorStub struct {
	mu           sync.Mutex
	balanceCalls []uint
	rateCalls    []uint
}

func (m *quickBootstrapMonitorStub) RefreshBalance(_ context.Context, c *storage.Channel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c != nil {
		m.balanceCalls = append(m.balanceCalls, c.ID)
	}
	return nil
}

func (m *quickBootstrapMonitorStub) RefreshRates(_ context.Context, c *storage.Channel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c != nil {
		m.rateCalls = append(m.rateCalls, c.ID)
	}
	return nil
}

func (m *quickBootstrapMonitorStub) CheckSubscriptionUsageAlerts(context.Context, *storage.Channel) error {
	return nil
}

func newQuickBootstrapTestDeps(t *testing.T) (*Deps, *quickBootstrapMonitorStub, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	channelsRepo := storage.NewChannels(db)
	ownedSitesRepo := storage.NewOwnedSites(db)
	sessionsRepo := storage.NewAuthSessions(db)
	captchasRepo := storage.NewCaptchas(db)
	ratesRepo := storage.NewRates(db)
	monLogsRepo := storage.NewMonitorLogs(db)
	svc := channel.NewService(channelsRepo, sessionsRepo, captchasRepo, ratesRepo, monLogsRepo, cipher)
	mon := &quickBootstrapMonitorStub{}
	d := &Deps{
		DB:         db,
		Cipher:     cipher,
		Channels:   channelsRepo,
		OwnedSites: ownedSitesRepo,
		Sessions:   sessionsRepo,
		Captchas:   captchasRepo,
		Rates:      ratesRepo,
		MonLogs:    monLogsRepo,
		ChannelSvc: svc,
		Monitor:    mon,
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), d)
	return d, mon, router
}

func TestQuickBootstrapSub2APIAdminImportAndOfficialFilter(t *testing.T) {
	mockSub2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/public-settings":
			_, _ = w.Write([]byte(`{"code":0,"data":{"site_name":"Demo Sub2"}}`))
		case "/api/v1/auth/login":
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"jwt-admin-token","refresh_token":"jwt-refresh","expires_in":3600}}`))
		case "/api/v1/admin/accounts/data":
			if r.Header.Get("Authorization") != "Bearer jwt-admin-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"accounts": [
						{
							"name": "official-openai",
							"credentials": {"base_url": "https://api.openai.com/v1", "api_key": "sk-official"}
						},
						{
							"name": "alpha-relay",
							"credentials": {"base_url": "https://alpha-relay.example.com/v1", "api_key": "sk-alpha-relay-123"}
						}
					]
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSub2.Close()

	d, mon, router := newQuickBootstrapTestDeps(t)

	body := `{
		"site_url": "` + mockSub2.URL + `/login",
		"username": "admin@example.com",
		"password": "secret-password",
		"quota_cny_rate": 0.85
	}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/ohlao/quick-bootstrap", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("quick-bootstrap status = %d, want 200 (%s)", w.Code, w.Body.String())
	}

	var resp struct {
		Data quickBootstrapResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	got := resp.Data
	if got.DetectedPlatform != "sub2api" || got.Mode != "admin_import" {
		t.Fatalf("platform/mode = %s/%s, want sub2api/admin_import", got.DetectedPlatform, got.Mode)
	}
	if got.OfficialOrLocalSkipped != 1 {
		t.Fatalf("official_or_local_skipped = %d, want 1", got.OfficialOrLocalSkipped)
	}
	if len(got.CreatedChannels) != 1 {
		t.Fatalf("created_channels len = %d, want 1 (%+v)", len(got.CreatedChannels), got.CreatedChannels)
	}
	if got.CreatedChannels[0].SiteURL != "https://alpha-relay.example.com" {
		t.Fatalf("created site_url = %q, want https://alpha-relay.example.com", got.CreatedChannels[0].SiteURL)
	}
	if got.SyncedCount != 1 || len(mon.balanceCalls) != 1 || len(mon.rateCalls) != 1 {
		t.Fatalf("expected 1 channel synced, got synced=%d balanceCalls=%d rateCalls=%d", got.SyncedCount, len(mon.balanceCalls), len(mon.rateCalls))
	}
	if strings.Contains(w.Body.String(), "secret-password") || strings.Contains(w.Body.String(), "sk-alpha-relay-123") {
		t.Fatal("quick-bootstrap response exposed password or api key")
	}

	sites, err := d.OwnedSites.List()
	if err != nil || len(sites) != 1 || sites[0].SiteKind != "sub2api" {
		t.Fatalf("expected 1 sub2api owned site created, got %+v (err=%v)", sites, err)
	}
}

func TestQuickBootstrapFallsBackToSingleChannelForNonAdmin(t *testing.T) {
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/public-settings":
			_, _ = w.Write([]byte(`{"code":0,"data":{"site_name":"Customer Portal"}}`))
		case "/api/v1/auth/login":
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"user-jwt","expires_in":3600}}`))
		case "/api/v1/admin/accounts/data":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":403,"message":"forbidden"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSite.Close()

	_, mon, router := newQuickBootstrapTestDeps(t)

	body := `{
		"site_url": "` + mockSite.URL + `",
		"username": "customer@example.com",
		"password": "user-pass"
	}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/ohlao/quick-bootstrap", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data quickBootstrapResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data.Mode != "single_channel" || len(resp.Data.CreatedChannels) != 1 {
		t.Fatalf("unexpected result: %+v", resp.Data)
	}
	if resp.Data.CreatedChannels[0].CredentialMode != "password" || resp.Data.SyncedCount != 1 {
		t.Fatalf("expected password channel & synced=1, got %+v", resp.Data)
	}
	if len(mon.balanceCalls) != 1 || len(mon.rateCalls) != 1 {
		t.Fatalf("expected monitor sync called once, got bal=%d rate=%d", len(mon.balanceCalls), len(mon.rateCalls))
	}
}

func TestQuickBootstrapSkipsTailscaleAndContainerHosts(t *testing.T) {
	mockSub2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/public-settings":
			_, _ = w.Write([]byte(`{"code":0,"data":{"site_name":"Demo Sub2"}}`))
		case "/api/v1/auth/login":
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"jwt-admin-token","refresh_token":"jwt-refresh","expires_in":3600}}`))
		case "/api/v1/admin/accounts/data":
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"accounts": [
						{"name": "ts-cgnat", "credentials": {"base_url": "http://100.64.0.10:8080/v1", "api_key": "sk-ts-ip"}},
						{"name": "ts-magic", "credentials": {"base_url": "https://pool.example.ts.net/v1", "api_key": "sk-ts-dns"}},
						{"name": "docker-svc", "credentials": {"base_url": "http://cliproxy:8317/v1", "api_key": "sk-docker"}},
						{"name": "public-relay", "credentials": {"base_url": "https://public-relay.example.com/v1", "api_key": "sk-public"}}
					]
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSub2.Close()

	_, _, router := newQuickBootstrapTestDeps(t)
	body := `{
		"site_url": "` + mockSub2.URL + `",
		"username": "admin@example.com",
		"password": "secret-password"
	}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/ohlao/quick-bootstrap", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data quickBootstrapResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Data.OfficialOrLocalSkipped != 3 {
		t.Fatalf("official_or_local_skipped = %d, want 3", resp.Data.OfficialOrLocalSkipped)
	}
	if len(resp.Data.CreatedChannels) != 1 || resp.Data.CreatedChannels[0].SiteURL != "https://public-relay.example.com" {
		t.Fatalf("unexpected created_channels: %+v", resp.Data.CreatedChannels)
	}
}
