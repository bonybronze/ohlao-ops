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
