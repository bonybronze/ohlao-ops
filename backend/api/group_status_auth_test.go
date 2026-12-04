package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/gin-gonic/gin"
)

func TestGroupStatusAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Username: "admin", Password: "secret", SessionTTLHours: 1}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.New("admin", "secret", "unit-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mgr := runtimeconfig.New(cfgPath, "unit-secret", nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)
	d := &Deps{Runtime: mgr}

	newRouter := func() *gin.Engine {
		r := gin.New()
		r.Use(mgr.AuthMiddleware())
		r.GET("/api/ohlao/group-status", func(c *gin.Context) { ohlaoGroupStatuses(c, d) })
		return r
	}

	// Without shared token env: public IP rejected (403), loopback/tailscale passes auth check
	// (reaches DB probe -> 503 since Sub2API DB is not configured in unit test).
	t.Setenv("OPS_STATUS_TOKEN", "")
	t.Setenv("OPS_AFFILIATE_TOKEN", "")

	r := newRouter()
	pubReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
	pubReq.RemoteAddr = "192.0.2.10:12345"
	pubRec := httptest.NewRecorder()
	r.ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusForbidden {
		t.Fatalf("public unauthenticated status = %d, want 403", pubRec.Code)
	}

	for _, addr := range []string{"127.0.0.1:4321", "100.89.170.4:5555"} {
		req := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
			t.Fatalf("internal addr %s rejected with %d", addr, rec.Code)
		}
	}

	// Behind a reverse proxy: RemoteAddr=127.0.0.1 MUST be rejected when any forwarding header is present.
	for _, hdr := range []struct {
		name  string
		value string
	}{
		{"X-Forwarded-For", "203.0.113.9"},
		{"X-Real-IP", "203.0.113.9"},
		{"Forwarded", "for=203.0.113.9;proto=https"},
		{"CF-Connecting-IP", "203.0.113.9"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
		req.RemoteAddr = "127.0.0.1:4321"
		req.Header.Set(hdr.name, hdr.value)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("proxied loopback with %s got %d, want 403", hdr.name, rec.Code)
		}
	}

	// Admin Bearer token still passes even behind a reverse proxy.
	adminTokDirect, _, err := authSvc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	proxiedAdminReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
	proxiedAdminReq.RemoteAddr = "127.0.0.1:4321"
	proxiedAdminReq.Header.Set("X-Forwarded-For", "203.0.113.9")
	proxiedAdminReq.Header.Set("Authorization", "Bearer "+adminTokDirect)
	proxiedAdminRec := httptest.NewRecorder()
	r.ServeHTTP(proxiedAdminRec, proxiedAdminReq)
	if proxiedAdminRec.Code == http.StatusForbidden || proxiedAdminRec.Code == http.StatusUnauthorized {
		t.Fatalf("proxied admin request rejected with %d", proxiedAdminRec.Code)
	}

	// With OPS_AFFILIATE_TOKEN set: unauthenticated loopback rejected, matching ?token= or admin Bearer allowed.
	t.Setenv("OPS_AFFILIATE_TOKEN", "bot-secret-token")

	noTokReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
	noTokReq.RemoteAddr = "127.0.0.1:4321"
	noTokRec := httptest.NewRecorder()
	r.ServeHTTP(noTokRec, noTokReq)
	if noTokRec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated request with token configured got %d, want 403", noTokRec.Code)
	}

	okBotReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status?token=bot-secret-token", nil)
	okBotReq.RemoteAddr = "192.0.2.10:12345"
	okBotRec := httptest.NewRecorder()
	r.ServeHTTP(okBotRec, okBotReq)
	if okBotRec.Code == http.StatusForbidden || okBotRec.Code == http.StatusUnauthorized {
		t.Fatalf("bot token request rejected with %d", okBotRec.Code)
	}

	adminTok, _, err := authSvc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	okAdminReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil)
	okAdminReq.RemoteAddr = "192.0.2.10:12345"
	okAdminReq.Header.Set("Authorization", "Bearer "+adminTok)
	okAdminRec := httptest.NewRecorder()
	r.ServeHTTP(okAdminRec, okAdminReq)
	if okAdminRec.Code == http.StatusForbidden || okAdminRec.Code == http.StatusUnauthorized {
		t.Fatalf("admin token request rejected with %d", okAdminRec.Code)
	}
}

func TestParseOHLaoGroupStatusWindowAndBucketStatus(t *testing.T) {
	if _, ok := parseOHLaoGroupStatusWindow(""); ok {
		t.Fatal("empty window must preserve legacy non-windowed path")
	}
	for _, tc := range []struct {
		raw      string
		wantKey  string
		wantCnt  int
		wantMins int
	}{
		{"1h", "1h", 20, 60},
		{"6h", "6h", 24, 360},
		{"24h", "24h", 24, 1440},
		{"unknown", "1h", 20, 60},
	} {
		spec, ok := parseOHLaoGroupStatusWindow(tc.raw)
		if !ok || spec.Key != tc.wantKey || spec.BucketCount != tc.wantCnt || int(spec.Duration.Minutes()) != tc.wantMins {
			t.Fatalf("window %q => (%+v, %v), want key=%s count=%d mins=%d", tc.raw, spec, ok, tc.wantKey, tc.wantCnt, tc.wantMins)
		}
	}

	if got := groupBucketStatus(0, 0); got != "idle" {
		t.Fatalf("idle status = %q", got)
	}
	if got := groupBucketStatus(100, 1); got != "operational" {
		t.Fatalf("operational status = %q", got)
	}
	if got := groupBucketStatus(100, 8); got != "degraded" {
		t.Fatalf("degraded status = %q", got)
	}
	if got := groupBucketStatus(20, 5); got != "unavailable" {
		t.Fatalf("unavailable status = %q", got)
	}
}

func TestAdminGroupStatusRequiresAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Username: "admin", Password: "secret", SessionTTLHours: 1}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.New("admin", "secret", "unit-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mgr := runtimeconfig.New(cfgPath, "unit-secret", nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)
	d := &Deps{Runtime: mgr}

	r := gin.New()
	r.Use(mgr.AuthMiddleware())
	r.GET("/api/ohlao/admin/group-status", func(c *gin.Context) { ohlaoAdminGroupStatuses(c, d) })

	anonReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/admin/group-status?window=6h", nil)
	anonReq.RemoteAddr = "127.0.0.1:4321"
	anonRec := httptest.NewRecorder()
	r.ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/ohlao/admin/group-status status = %d, want 401", anonRec.Code)
	}

	adminTok, _, err := authSvc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	adminReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/admin/group-status?window=6h", nil)
	adminReq.RemoteAddr = "192.0.2.10:12345"
	adminReq.Header.Set("Authorization", "Bearer "+adminTok)
	adminRec := httptest.NewRecorder()
	r.ServeHTTP(adminRec, adminReq)
	if adminRec.Code == http.StatusUnauthorized || adminRec.Code == http.StatusForbidden {
		t.Fatalf("authenticated /api/ohlao/admin/group-status rejected with %d", adminRec.Code)
	}
}
