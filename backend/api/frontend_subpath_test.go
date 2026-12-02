package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestRegisterFrontendRuntimeSubpath(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dist := fstest.MapFS{
		"index.html": {
			Data: []byte(`<!doctype html><html><head><title>OHLao Ops</title><link rel="icon" href="./icon.svg" /><script type="module" src="./assets/app-123.js"></script><link rel="stylesheet" href="./assets/app-123.css"></head><body><div id="root"></div></body></html>`),
		},
		"assets/app-123.js": {
			Data: []byte(`console.log("ok");`),
		},
		"assets/app-123.css": {
			Data: []byte(`body{margin:0}`),
		},
		"icon.svg": {
			Data: []byte(`<svg></svg>`),
		},
	}

	t.Run("root base path rewrites index and sets asset cache header", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "")
		t.Setenv("SERVER_BASE_URL", "")
		r := gin.New()
		Register(r, &Deps{Frontend: dist})

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ledger/subscriptions", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `window.__OPS_BASE_PATH__="";`) {
			t.Fatalf("missing injected root base path in html: %s", body)
		}
		if !strings.Contains(body, `src="/assets/app-123.js"`) || !strings.Contains(body, `href="/icon.svg"`) {
			t.Fatalf("asset links not rewritten to root paths: %s", body)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("html Cache-Control = %q, want no-cache", got)
		}

		assetRec := httptest.NewRecorder()
		r.ServeHTTP(assetRec, httptest.NewRequest(http.MethodGet, "/assets/app-123.js", nil))
		if assetRec.Code != http.StatusOK {
			t.Fatalf("asset status = %d", assetRec.Code)
		}
		if got := assetRec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
			t.Fatalf("asset Cache-Control = %q, want immutable", got)
		}
	})

	t.Run("subpath deployment via OPS_BASE_PATH", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "/ops/")
		r := gin.New()
		Register(r, &Deps{Frontend: dist})

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ops/ledger/subscriptions", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `window.__OPS_BASE_PATH__="/ops";`) {
			t.Fatalf("missing injected /ops base path: %s", body)
		}
		if !strings.Contains(body, `src="/ops/assets/app-123.js"`) || !strings.Contains(body, `href="/ops/assets/app-123.css"`) || !strings.Contains(body, `href="/ops/icon.svg"`) {
			t.Fatalf("subpath assets not rewritten correctly: %s", body)
		}

		assetRec := httptest.NewRecorder()
		r.ServeHTTP(assetRec, httptest.NewRequest(http.MethodGet, "/ops/assets/app-123.js", nil))
		if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), `console.log("ok")`) {
			t.Fatalf("subpath asset fetch failed: code=%d body=%q", assetRec.Code, assetRec.Body.String())
		}
	})

	t.Run("rejects unsafe X-Forwarded-Prefix", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "")
		t.Setenv("SERVER_BASE_URL", "")
		r := gin.New()
		Register(r, &Deps{Frontend: dist})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Forwarded-Prefix", `/ops"><script>alert(1)</script>`)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "alert(1)") {
			t.Fatalf("XSS payload reflected into html: %s", rec.Body.String())
		}
	})

	t.Run("subpath healthz does not hit SPA fallback", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "/ops")
		r := gin.New()
		Register(r, &Deps{Frontend: dist})

		for _, target := range []string{"/ops/healthz", "/monitor/healthz"} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
			if strings.Contains(rec.Body.String(), "<html") {
				t.Fatalf("%s returned SPA HTML instead of health handler: %s", target, rec.Body.String())
			}
		}
	})
}
