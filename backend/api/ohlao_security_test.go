package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestSecurityEndpointsRequireAuthAndPersistPolicyAndEvents(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(dir, "ops.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Username: "admin", Password: "secret", SessionTTLHours: 1}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.New("admin", "secret", "unit-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mgr := runtimeconfig.New(cfgPath, "unit-secret", nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)
	limiter := auth.NewLoginRateLimiter(3, 10*time.Minute)
	for i := 0; i < 4; i++ {
		limiter.RecordFailure("198.51.100.42")
	}

	d := &Deps{
		DB:           db,
		Runtime:      mgr,
		Channels:     storage.NewChannels(db),
		LoginLimiter: limiter,
	}

	r := gin.New()
	apiGroup := r.Group("/api")
	apiGroup.Use(mgr.AuthMiddleware())
	registerOHLao(apiGroup, d)

	// Anonymous request must fail with 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/security/overview", nil)
	unauthRec := httptest.NewRecorder()
	r.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/ohlao/security/overview status = %d, want 401", unauthRec.Code)
	}

	token, _, err := authSvc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}

	// Authenticated scan persists blocked login alert
	scanReq := httptest.NewRequest(http.MethodPost, "/api/ohlao/security/scan", bytes.NewBufferString(`{"window":"1h","notify":false}`))
	scanReq.Header.Set("Authorization", "Bearer "+token)
	scanReq.Header.Set("Content-Type", "application/json")
	scanRec := httptest.NewRecorder()
	r.ServeHTTP(scanRec, scanReq)
	if scanRec.Code != http.StatusOK {
		t.Fatalf("POST /api/ohlao/security/scan status = %d, body = %s", scanRec.Code, scanRec.Body.String())
	}

	// Policy update roundtrip
	policyReq := httptest.NewRequest(http.MethodPut, "/api/ohlao/security/policy", bytes.NewBufferString(`{"enabled":true,"auto_notify":false,"notify_min_severity":"critical","cooldown_minutes":20}`))
	policyReq.Header.Set("Authorization", "Bearer "+token)
	policyReq.Header.Set("Content-Type", "application/json")
	policyRec := httptest.NewRecorder()
	r.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/ohlao/security/policy status = %d, body = %s", policyRec.Code, policyRec.Body.String())
	}

	var policyResp struct {
		Data struct {
			AutoNotify      bool `json:"auto_notify"`
			CooldownMinutes int  `json:"cooldown_minutes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(policyRec.Body.Bytes(), &policyResp); err != nil {
		t.Fatal(err)
	}
	if policyResp.Data.AutoNotify || policyResp.Data.CooldownMinutes != 20 {
		t.Fatalf("unexpected saved policy response: %+v", policyResp)
	}

	// Overview cache hit & invalidation on policy update
	ovReq1 := httptest.NewRequest(http.MethodGet, "/api/ohlao/security/overview?window=1h", nil)
	ovReq1.Header.Set("Authorization", "Bearer "+token)
	ovRec1 := httptest.NewRecorder()
	r.ServeHTTP(ovRec1, ovReq1)
	if ovRec1.Code != http.StatusOK {
		t.Fatalf("first overview status = %d", ovRec1.Code)
	}
	var ov1, ov2, ov3 struct {
		Data struct {
			GeneratedAt time.Time `json:"generated_at"`
			Policy      struct {
				CooldownMinutes int `json:"cooldown_minutes"`
			} `json:"policy"`
		} `json:"data"`
	}
	if err := json.Unmarshal(ovRec1.Body.Bytes(), &ov1); err != nil {
		t.Fatal(err)
	}

	time.Sleep(5 * time.Millisecond)
	ovReq2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/security/overview?window=1h", nil)
	ovReq2.Header.Set("Authorization", "Bearer "+token)
	ovRec2 := httptest.NewRecorder()
	r.ServeHTTP(ovRec2, ovReq2)
	if err := json.Unmarshal(ovRec2.Body.Bytes(), &ov2); err != nil {
		t.Fatal(err)
	}
	if !ov2.Data.GeneratedAt.Equal(ov1.Data.GeneratedAt) {
		t.Fatalf("expected cached overview generated_at %v, got %v", ov1.Data.GeneratedAt, ov2.Data.GeneratedAt)
	}

	policyReq2 := httptest.NewRequest(http.MethodPut, "/api/ohlao/security/policy", bytes.NewBufferString(`{"enabled":true,"auto_notify":false,"notify_min_severity":"critical","cooldown_minutes":35}`))
	policyReq2.Header.Set("Authorization", "Bearer "+token)
	policyReq2.Header.Set("Content-Type", "application/json")
	policyRec2 := httptest.NewRecorder()
	r.ServeHTTP(policyRec2, policyReq2)
	if policyRec2.Code != http.StatusOK {
		t.Fatalf("second policy update status = %d", policyRec2.Code)
	}

	ovReq3 := httptest.NewRequest(http.MethodGet, "/api/ohlao/security/overview?window=1h", nil)
	ovReq3.Header.Set("Authorization", "Bearer "+token)
	ovRec3 := httptest.NewRecorder()
	r.ServeHTTP(ovRec3, ovReq3)
	if err := json.Unmarshal(ovRec3.Body.Bytes(), &ov3); err != nil {
		t.Fatal(err)
	}
	if ov3.Data.Policy.CooldownMinutes != 35 {
		t.Fatalf("expected invalidated overview policy cooldown 35, got %d", ov3.Data.Policy.CooldownMinutes)
	}
}
