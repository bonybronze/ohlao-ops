package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ohlao/ohlao-ops/backend/auth"
	"github.com/ohlao/ohlao-ops/backend/config"
	"github.com/ohlao/ohlao-ops/backend/crypto"
	"github.com/ohlao/ohlao-ops/backend/runtimeconfig"
	"github.com/ohlao/ohlao-ops/backend/storage"
)

func TestAdminTOTPLoginAuditAndViewerRestrictions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbPath := filepath.Join(t.TempDir(), "ops-sec.db")
	db, err := storage.Open(storage.DBConfig{Driver: storage.DBDriverSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("storage.AutoMigrate: %v", err)
	}
	secret := "test-app-secret-for-totp-and-audit-32bytes"
	cipher, err := crypto.NewCipher(secret)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	authSvc, err := auth.NewWithViewer("admin", "AdminPass!123", "viewer", "ViewerPass!456", secret, time.Hour)
	if err != nil {
		t.Fatalf("NewWithViewer: %v", err)
	}
	mgr := runtimeconfig.New("", secret, nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)

	deps := &Deps{
		DB:       db,
		Cipher:   cipher,
		Runtime:  mgr,
		AdminSec: storage.NewAdminSecurityStore(db),
	}

	r := gin.New()
	apiGroup := r.Group("/api")
	apiGroup.Use(mgr.AuthMiddleware(), operationAuditMiddleware(deps))
	registerAuth(apiGroup, deps)
	registerAuditLogs(apiGroup, deps)

	doJSON := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. Admin login before TOTP is enabled succeeds immediately.
	w := doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username": "admin",
		"password": "AdminPass!123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("initial admin login got %d: %s", w.Code, w.Body.String())
	}
	var loginResp struct {
		Data struct {
			Token       string `json:"token"`
			Role        string `json:"role"`
			TOTPEnabled bool   `json:"totp_enabled"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	if loginResp.Data.Token == "" || loginResp.Data.Role != auth.RoleAdmin || loginResp.Data.TOTPEnabled {
		t.Fatalf("unexpected initial login resp: %+v", loginResp.Data)
	}
	adminTok := loginResp.Data.Token

	// 2. Setup TOTP -> returns secret & otpauth_uri.
	w = doJSON(http.MethodPost, "/api/auth/totp/setup", adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("totp setup got %d: %s", w.Code, w.Body.String())
	}
	var setupResp struct {
		Data struct {
			Secret     string `json:"secret"`
			OTPAuthURI string `json:"otpauth_uri"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &setupResp)
	if setupResp.Data.Secret == "" || setupResp.Data.OTPAuthURI == "" {
		t.Fatalf("expected totp secret and uri, got %+v", setupResp.Data)
	}

	// 3. Enable TOTP with valid admin password + current TOTP code -> returns 8 recovery codes.
	codeNow, err := auth.GenerateTOTPCode(setupResp.Data.Secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	w = doJSON(http.MethodPost, "/api/auth/totp/enable", adminTok, map[string]any{
		"password": "AdminPass!123",
		"code":     codeNow,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("totp enable got %d: %s", w.Code, w.Body.String())
	}
	var enableResp struct {
		Data struct {
			Enabled       bool     `json:"enabled"`
			RecoveryCodes []string `json:"recovery_codes"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &enableResp)
	if !enableResp.Data.Enabled || len(enableResp.Data.RecoveryCodes) != 8 {
		t.Fatalf("unexpected enable resp: %+v", enableResp.Data)
	}

	// 4. Subsequent admin password-only login asks for TOTP (requires_totp: true).
	w = doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username": "admin",
		"password": "AdminPass!123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("step-1 totp login got %d: %s", w.Code, w.Body.String())
	}
	var step1 struct {
		Data struct {
			RequiresTOTP bool   `json:"requires_totp"`
			Token        string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &step1)
	if !step1.Data.RequiresTOTP || step1.Data.Token != "" {
		t.Fatalf("expected requires_totp without token, got %+v", step1.Data)
	}

	// 5. Wrong TOTP code rejected (401).
	w = doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username":  "admin",
		"password":  "AdminPass!123",
		"totp_code": "000000",
	})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad totp, got %d", w.Code)
	}

	// 6. Login with recovery code succeeds once and fails on replay.
	recCode := enableResp.Data.RecoveryCodes[0]
	w = doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username":      "admin",
		"password":      "AdminPass!123",
		"recovery_code": recCode,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("recovery code login got %d: %s", w.Code, w.Body.String())
	}
	w = doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username":      "admin",
		"password":      "AdminPass!123",
		"recovery_code": recCode,
	})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("replayed recovery code should return 401, got %d", w.Code)
	}

	// 7. Viewer can login without admin TOTP, read audit logs, but is blocked (403) from TOTP endpoints.
	w = doJSON(http.MethodPost, "/api/auth/login", "", map[string]any{
		"username": "viewer",
		"password": "ViewerPass!456",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("viewer login got %d: %s", w.Code, w.Body.String())
	}
	var viewerLogin struct {
		Data struct {
			Token string `json:"token"`
			Role  string `json:"role"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &viewerLogin)
	if viewerLogin.Data.Role != auth.RoleViewer || viewerLogin.Data.Token == "" {
		t.Fatalf("unexpected viewer login: %+v", viewerLogin.Data)
	}
	w = doJSON(http.MethodGet, "/api/auth/totp/status", viewerLogin.Data.Token, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer should be blocked from /auth/totp/status, got %d", w.Code)
	}

	// 8. Audit logs captured logins, failures, setup, and enable (without leaking secrets).
	w = doJSON(http.MethodGet, "/api/security/audit-logs?page=1&page_size=20", viewerLogin.Data.Token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list audit logs got %d: %s", w.Code, w.Body.String())
	}
	var auditResp struct {
		Data struct {
			Total int64                       `json:"total"`
			Items []storage.OperationAuditLog `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &auditResp)
	if auditResp.Data.Total < 5 {
		t.Fatalf("expected >=5 audit log entries, got %d", auditResp.Data.Total)
	}
	if bytes.Contains(w.Body.Bytes(), []byte(setupResp.Data.Secret)) || bytes.Contains(w.Body.Bytes(), []byte("AdminPass!123")) {
		t.Fatalf("audit logs must never leak TOTP secret or password")
	}
}
