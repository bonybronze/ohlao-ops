package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/gin-gonic/gin"
)

func TestSystemCapabilitiesWithoutSub2API(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "")
	t.Setenv("OPS_REDIS_HOT_STATE_ENABLED", "false")
	configureSub2APIEndpoint("", 0)

	db := openTestDB(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	d := &Deps{DB: db}
	Register(r, d)

	req := httptest.NewRequest(http.MethodGet, "/api/system/capabilities", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("expected SAMEORIGIN header, got %q", got)
	}

	var parsed struct {
		Data systemCapabilitiesResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal capabilities: %v", err)
	}
	if parsed.Data.Version != global.VERSION {
		t.Fatalf("expected version %q, got %q", global.VERSION, parsed.Data.Version)
	}
	if parsed.Data.DatabaseDriver != "sqlite" {
		t.Fatalf("expected sqlite driver in test DB, got %q", parsed.Data.DatabaseDriver)
	}
	if parsed.Data.Sub2APIConfigured || parsed.Data.Sub2APIConnected {
		t.Fatalf("expected sub2api flags false when DSN is unset, got %+v", parsed.Data)
	}
	if parsed.Data.Sub2APIWriterMode != "db" {
		t.Fatalf("expected default writer mode db, got %q", parsed.Data.Sub2APIWriterMode)
	}
}

func TestLoginRateLimiterIntegration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := auth.NewLoginRateLimiter(2, 0)
	d := &Deps{LoginLimiter: limiter}

	authSvc, err := auth.New("admin", "secret", "test-secret-key", 0)
	if err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.POST("/api/auth/login", func(c *gin.Context) {
		var in loginInput
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		clientIP := c.ClientIP()
		if ok, _ := d.loginLimiter().Allow(clientIP); !ok {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "rate limited"})
			return
		}
		if _, _, err := authSvc.Login(in.Username, in.Password); err != nil {
			d.loginLimiter().RecordFailure(clientIP)
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		d.loginLimiter().Reset(clientIP)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		req.RemoteAddr = "198.51.100.77:1234"
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = req
		d.loginLimiter().RecordFailure("198.51.100.77")
	}
	if ok, _ := d.loginLimiter().Allow("198.51.100.77"); ok {
		t.Fatal("expected 3rd attempt to be blocked after 2 failures")
	}
}
