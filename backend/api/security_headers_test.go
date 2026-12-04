package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestSecurityHeadersAndSPACSP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dist := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte(`<!doctype html><html><head><script>window.fouc=1;</script></head><body><div id="root"></div><script type="module" src="./assets/app.js"></script></body></html>`),
		},
		"assets/app.js": &fstest.MapFile{
			Data: []byte(`console.log("ok");`),
		},
	}

	r := gin.New()
	Register(r, &Deps{Frontend: dist})

	// API response gets strict default CSP and security headers.
	apiRec := httptest.NewRecorder()
	r.ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if got := apiRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := apiRec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	apiCSP := apiRec.Header().Get("Content-Security-Policy")
	if !strings.Contains(apiCSP, "default-src 'self'") || !strings.Contains(apiCSP, "script-src 'self'") || !strings.Contains(apiCSP, "object-src 'none'") {
		t.Fatalf("unexpected API CSP: %q", apiCSP)
	}

	// SPA index response allows exact SHA-256 hashes of inline scripts (anti-FOUC + __OPS_BASE_PATH__) without unsafe-inline.
	spaRec := httptest.NewRecorder()
	r.ServeHTTP(spaRec, httptest.NewRequest(http.MethodGet, "/ops/", nil))
	if spaRec.Code != http.StatusOK {
		t.Fatalf("SPA status = %d, want 200", spaRec.Code)
	}
	spaCSP := spaRec.Header().Get("Content-Security-Policy")
	if strings.Contains(strings.Split(spaCSP, "style-src")[0], "unsafe-inline") {
		t.Fatalf("script-src must not allow unsafe-inline: %q", spaCSP)
	}
	if strings.Count(spaCSP, "'sha256-") != 2 {
		t.Fatalf("expected 2 inline script sha256 hashes in SPA CSP, got %q", spaCSP)
	}
	if spaRec.Header().Get("ETag") == "" {
		t.Fatal("expected ETag header preserved on SPA response")
	}
}
