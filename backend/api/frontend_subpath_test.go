package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

	t.Run("SPA index precompile cache returns weak ETag and handles 304", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "")
		t.Setenv("SERVER_BASE_URL", "")

		largeHTML := `<!doctype html><html><head><title>OHLao Ops</title><script type="module" src="./assets/app-123.js"></script></head><body>` +
			strings.Repeat("<div>ohlao-ops</div>", 80) + `</body></html>`
		largeDist := fstest.MapFS{
			"index.html":        {Data: []byte(largeHTML)},
			"assets/app-123.js": {Data: []byte(`console.log("ok");`)},
		}

		r := gin.New()
		Register(r, &Deps{Frontend: largeDist})

		// First GET returns 200 with Cache-Control: no-cache, weak ETag, and gzip when requested.
		req1 := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
		req1.Header.Set("Accept-Encoding", "gzip")
		rec1 := httptest.NewRecorder()
		r.ServeHTTP(rec1, req1)

		if rec1.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec1.Code)
		}
		if got := rec1.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("Cache-Control = %q, want no-cache", got)
		}
		etag := rec1.Header().Get("ETag")
		if !strings.HasPrefix(etag, `W/"`) || !strings.HasSuffix(etag, `"`) || len(etag) != 36 {
			t.Fatalf("unexpected weak ETag format: %q", etag)
		}
		if got := rec1.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("expected gzip for large SPA HTML, got %q", got)
		}

		// Matching If-None-Match (GET and HEAD) returns 304 without body or gzip header.
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			req304 := httptest.NewRequest(method, "/dashboard", nil)
			req304.Header.Set("Accept-Encoding", "gzip")
			req304.Header.Set("If-None-Match", `"other", `+etag)
			rec304 := httptest.NewRecorder()
			r.ServeHTTP(rec304, req304)

			if rec304.Code != http.StatusNotModified {
				t.Fatalf("%s status = %d, want 304", method, rec304.Code)
			}
			if rec304.Body.Len() != 0 {
				t.Fatalf("%s 304 response unexpectedly wrote body len=%d", method, rec304.Body.Len())
			}
			if got := rec304.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("%s 304 unexpectedly set Content-Encoding=%q", method, got)
			}
			if got := rec304.Header().Get("ETag"); got != etag {
				t.Fatalf("%s 304 ETag=%q, want %q", method, got, etag)
			}
		}

		// Mismatched If-None-Match returns 200.
		reqMiss := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
		reqMiss.Header.Set("If-None-Match", `W/"deadbeef"`)
		recMiss := httptest.NewRecorder()
		r.ServeHTTP(recMiss, reqMiss)
		if recMiss.Code != http.StatusOK {
			t.Fatalf("mismatch status = %d, want 200", recMiss.Code)
		}
	})

	t.Run("SPA index cache is bounded to 16 prefixes and thread-safe", func(t *testing.T) {
		t.Setenv("OPS_BASE_PATH", "")
		t.Setenv("SERVER_BASE_URL", "")

		cache := newSPAIndexCache(dist)
		var wg sync.WaitGroup
		for i := 0; i < 24; i++ {
			i := i
			wg.Add(1)
			go func() {
				defer wg.Done()
				prefix := fmt.Sprintf("/tenant-%d", i)
				entry, ok := cache.getOrCompile(prefix)
				if !ok {
					t.Errorf("getOrCompile(%q) failed", prefix)
					return
				}
				if !strings.Contains(string(entry.html), fmt.Sprintf(`window.__OPS_BASE_PATH__=%q;`, prefix)) {
					t.Errorf("prefix %q missing in compiled html", prefix)
				}
			}()
		}
		wg.Wait()

		cache.mu.RLock()
		n := len(cache.entries)
		cache.mu.RUnlock()
		if n > maxSPAIndexCacheEntries {
			t.Fatalf("cache size = %d, exceeds bound %d", n, maxSPAIndexCacheEntries)
		}
		if n != maxSPAIndexCacheEntries {
			t.Fatalf("cache size = %d, want %d", n, maxSPAIndexCacheEntries)
		}
	})
}
