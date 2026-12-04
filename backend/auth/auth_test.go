package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRememberedLoginLifetimeAndCredentials(t *testing.T) {
	service, err := New("admin", "test-password", "test-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		remember bool
		ttl      time.Duration
	}{
		{"normal", false, 7 * 24 * time.Hour},
		{"remembered", true, 30 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := time.Now()
			token, expiry, err := service.LoginWithRememberMe("admin", "test-password", tc.remember)
			if err != nil {
				t.Fatal(err)
			}
			if expiry.Before(before.Add(tc.ttl)) || expiry.After(time.Now().Add(tc.ttl)) {
				t.Fatalf("unexpected expiry: %s", expiry)
			}
			if subject, err := service.Verify(token); err != nil || subject != "admin" {
				t.Fatalf("valid login rejected: subject=%q err=%v", subject, err)
			}
			if token, _, err := service.LoginWithRememberMe("admin", "wrong-password", tc.remember); err == nil || token != "" {
				t.Fatal("invalid password issued a token")
			}
		})
	}
	// Legacy callers retain the configured lifetime.
	_, expiry, err := service.Login("admin", "test-password")
	if err != nil || time.Until(expiry) > 7*24*time.Hour || time.Until(expiry) < 7*24*time.Hour-time.Second {
		t.Fatalf("legacy login lifetime changed: expiry=%s err=%v", expiry, err)
	}
	for _, expiry := range []time.Time{time.Now().Add(-time.Second), time.Now().Add(-30 * 24 * time.Hour)} {
		token, err := service.sign(claims{Sub: "admin", Exp: expiry.Unix()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Verify(token); err == nil {
			t.Fatal("expired token accepted")
		}
	}
}

func TestPasswordChangeInvalidatesExistingTokens(t *testing.T) {
	oldSvc, err := New("admin", "old-password", "shared-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := oldSvc.Login("admin", "old-password")
	if err != nil {
		t.Fatal(err)
	}
	if sub, err := oldSvc.Verify(tok); err != nil || sub != "admin" {
		t.Fatalf("verify before password change failed: sub=%q err=%v", sub, err)
	}

	newSvc, err := New("admin", "new-password", "shared-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newSvc.Verify(tok); err == nil {
		t.Fatal("token issued before password change must be rejected")
	}
}

func TestExtractTokenIgnoresQueryParam(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary?token=query-secret-token", nil)
	if tok := ExtractToken(req); tok != "" {
		t.Fatalf("expected empty token for ?token= query param, got %q", tok)
	}

	reqBearer := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary?token=ignored", nil)
	reqBearer.Header.Set("Authorization", "Bearer header-token")
	tok, src := ExtractTokenWithSource(reqBearer)
	if tok != "header-token" || src != "bearer" {
		t.Fatalf("ExtractTokenWithSource bearer = (%q, %q), want (header-token, bearer)", tok, src)
	}

	reqCookie := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary", nil)
	reqCookie.AddCookie(&http.Cookie{Name: "uh_token", Value: "cookie-token"})
	tok, src = ExtractTokenWithSource(reqCookie)
	if tok != "cookie-token" || src != "cookie" {
		t.Fatalf("ExtractTokenWithSource cookie = (%q, %q), want (cookie-token, cookie)", tok, src)
	}
}

func TestCookieAuthCSRFProtection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, err := New("admin", "secret", "csrf-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := svc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.Use(svc.Middleware())
	r.GET("/api/read", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/write", func(c *gin.Context) { c.Status(http.StatusOK) })

	// Query ?token= must be rejected with 401.
	qReq := httptest.NewRequest(http.MethodGet, "/api/read?token="+token, nil)
	qRec := httptest.NewRecorder()
	r.ServeHTTP(qRec, qReq)
	if qRec.Code != http.StatusUnauthorized {
		t.Fatalf("query token GET status = %d, want 401", qRec.Code)
	}

	// Cookie-authenticated GET succeeds without Origin.
	getReq := httptest.NewRequest(http.MethodGet, "https://ops.example.com/api/read", nil)
	getReq.AddCookie(&http.Cookie{Name: "uh_token", Value: token})
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("cookie GET status = %d, want 200", getRec.Code)
	}

	// Cookie-authenticated POST without Origin/Referer must be blocked with 403.
	noOriginReq := httptest.NewRequest(http.MethodPost, "https://ops.example.com/api/write", nil)
	noOriginReq.Host = "ops.example.com"
	noOriginReq.AddCookie(&http.Cookie{Name: "uh_token", Value: token})
	noOriginRec := httptest.NewRecorder()
	r.ServeHTTP(noOriginRec, noOriginReq)
	if noOriginRec.Code != http.StatusForbidden {
		t.Fatalf("cookie POST without Origin status = %d, want 403", noOriginRec.Code)
	}

	// Cookie-authenticated POST with cross-site Origin must be blocked with 403.
	crossReq := httptest.NewRequest(http.MethodPost, "https://ops.example.com/api/write", nil)
	crossReq.Host = "ops.example.com"
	crossReq.Header.Set("Origin", "https://evil.example.com")
	crossReq.AddCookie(&http.Cookie{Name: "uh_token", Value: token})
	crossRec := httptest.NewRecorder()
	r.ServeHTTP(crossRec, crossReq)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cookie POST cross-origin status = %d, want 403", crossRec.Code)
	}

	// Cookie-authenticated POST with same-origin Origin succeeds.
	sameReq := httptest.NewRequest(http.MethodPost, "https://ops.example.com/api/write", nil)
	sameReq.Host = "ops.example.com"
	sameReq.Header.Set("Origin", "https://ops.example.com")
	sameReq.AddCookie(&http.Cookie{Name: "uh_token", Value: token})
	sameRec := httptest.NewRecorder()
	r.ServeHTTP(sameRec, sameReq)
	if sameRec.Code != http.StatusOK {
		t.Fatalf("cookie POST same-origin status = %d, want 200", sameRec.Code)
	}

	// Bearer-authenticated POST succeeds without Origin.
	bearerReq := httptest.NewRequest(http.MethodPost, "https://ops.example.com/api/write", nil)
	bearerReq.Header.Set("Authorization", "Bearer "+token)
	bearerRec := httptest.NewRecorder()
	r.ServeHTTP(bearerRec, bearerReq)
	if bearerRec.Code != http.StatusOK {
		t.Fatalf("bearer POST status = %d, want 200", bearerRec.Code)
	}
}
