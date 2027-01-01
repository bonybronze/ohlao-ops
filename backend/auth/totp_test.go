package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTOTPGenerateVerifyAndReplayProtection(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) < 26 {
		t.Fatalf("expected >=26 char base32 secret, got %d", len(secret))
	}

	uri := BuildTOTPURI("OPS", "admin", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/OPS:admin?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth uri: %s", uri)
	}

	now := time.Unix(1_798_800_000, 0)
	code, err := GenerateTOTPCode(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("GenerateTOTPCode failed: code=%q err=%v", code, err)
	}

	step, ok := VerifyTOTPCode(secret, code, now, 0)
	if !ok || step <= 0 {
		t.Fatalf("expected valid TOTP code, got step=%d ok=%v", step, ok)
	}
	// Replay in same time step must be rejected.
	if _, ok := VerifyTOTPCode(secret, code, now, step); ok {
		t.Fatalf("expected replay in same step to be rejected")
	}
	// Skew tolerance (+/-30s) works for next step.
	nextCode, err := GenerateTOTPCode(secret, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("next GenerateTOTPCode: %v", err)
	}
	if nextStep, ok := VerifyTOTPCode(secret, nextCode, now, step); !ok || nextStep != step+1 {
		t.Fatalf("expected +1 step code to verify, got step=%d ok=%v", nextStep, ok)
	}
	if _, ok := VerifyTOTPCode(secret, "000000", now.Add(5*time.Minute), 0); ok {
		t.Fatalf("unexpected acceptance of wrong code")
	}
}

func TestRecoveryCodesGenerationAndSingleUse(t *testing.T) {
	plain, hashes, err := GenerateRecoveryCodes(8)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("expected 8 codes/hashes, got %d/%d", len(plain), len(hashes))
	}

	// Normalization (lowercase / no hyphen) must still verify.
	candidate := strings.ToLower(strings.ReplaceAll(plain[3], "-", ""))
	remaining, ok := ConsumeRecoveryCode(hashes, candidate)
	if !ok || len(remaining) != 7 {
		t.Fatalf("expected recovery code to be consumed once, ok=%v rem=%d", ok, len(remaining))
	}
	// Second use must fail.
	if _, ok := ConsumeRecoveryCode(remaining, plain[3]); ok {
		t.Fatalf("expected consumed recovery code to fail on reuse")
	}
}

func TestViewerRoleMiddlewarePermissions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, err := NewWithViewer("admin", "admin-pass-123", "viewer", "viewer-pass-456", "super-secret-key-32-bytes-long!!", time.Hour)
	if err != nil {
		t.Fatalf("NewWithViewer: %v", err)
	}
	if !svc.ViewerConfigured() || svc.ViewerUsername() != "viewer" {
		t.Fatalf("expected viewer to be configured")
	}

	viewerTok, _, err := svc.Login("viewer", "viewer-pass-456")
	if err != nil {
		t.Fatalf("viewer login: %v", err)
	}
	sub, role, err := svc.VerifyWithRole(viewerTok)
	if err != nil || sub != "viewer" || role != RoleViewer {
		t.Fatalf("VerifyWithRole viewer failed: sub=%q role=%q err=%v", sub, role, err)
	}

	r := gin.New()
	api := r.Group("/api")
	api.Use(svc.Middleware())
	api.GET("/channels", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	api.POST("/channels", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	api.GET("/settings/backup/export", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	api.GET("/channels/1/api-keys/2/reveal", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	api.POST("/auth/logout", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })

	cases := []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/channels", http.StatusOK},
		{http.MethodPost, "/api/channels", http.StatusForbidden},
		{http.MethodGet, "/api/settings/backup/export", http.StatusForbidden},
		{http.MethodGet, "/api/channels/1/api-keys/2/reveal", http.StatusForbidden},
		{http.MethodPost, "/api/auth/logout", http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+viewerTok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d want %d (body=%s)", tc.method, tc.path, w.Code, tc.want, w.Body.String())
		}
	}
}
