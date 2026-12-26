package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func gunzipAll(t *testing.T, data []byte) string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	out, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gunzip: %v", err)
	}
	return string(out)
}

func TestGzipMiddlewareThresholdAndCompressibleTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	types := []string{
		"application/json",
		"application/json; charset=utf-8",
		"text/html; charset=utf-8",
		"text/css; charset=utf-8",
		"application/javascript",
		"text/javascript; charset=utf-8",
		"text/plain",
		"image/svg+xml",
		"application/xml; charset=utf-8",
	}

	for _, ct := range types {
		t.Run(ct, func(t *testing.T) {
			r := gin.New()
			r.Use(gzipMiddleware())
			payload := strings.Repeat("a", 1024)
			r.GET("/exact", func(c *gin.Context) {
				c.Header("Content-Length", "1024")
				c.Data(http.StatusOK, ct, []byte(payload))
			})
			r.GET("/below", func(c *gin.Context) {
				small := strings.Repeat("b", 1023)
				c.Header("Content-Length", "1023")
				c.Data(http.StatusOK, ct, []byte(small))
			})

			req := httptest.NewRequest(http.MethodGet, "/exact", nil)
			req.Header.Set("Accept-Encoding", "br, gzip;q=0.8")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
				t.Fatalf("Content-Encoding = %q, want gzip", got)
			}
			if got := rec.Header().Get("Content-Length"); got != "" {
				t.Fatalf("Content-Length = %q, want empty", got)
			}
			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Fatalf("Vary = %q, want Accept-Encoding", got)
			}
			if got := gunzipAll(t, rec.Body.Bytes()); got != payload {
				t.Fatalf("decompressed len = %d, want %d", len(got), len(payload))
			}

			reqSmall := httptest.NewRequest(http.MethodGet, "/below", nil)
			reqSmall.Header.Set("Accept-Encoding", "gzip")
			recSmall := httptest.NewRecorder()
			r.ServeHTTP(recSmall, reqSmall)

			if got := recSmall.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("small body Content-Encoding = %q, want empty", got)
			}
			if got := recSmall.Header().Get("Content-Length"); got != "1023" {
				t.Fatalf("small body Content-Length = %q, want 1023", got)
			}
			if recSmall.Body.Len() != 1023 {
				t.Fatalf("small body len = %d, want 1023", recSmall.Body.Len())
			}
		})
	}
}

func TestGzipMiddlewareChunkedWritesAndVaryPreservation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(gzipMiddleware())
	r.GET("/chunked", func(c *gin.Context) {
		c.Header("Vary", "Origin")
		c.Header("Content-Type", "application/json; charset=utf-8")
		c.Status(http.StatusOK)
		_, _ = c.Writer.WriteString(strings.Repeat("x", 500))
		_, _ = c.Writer.WriteString(strings.Repeat("y", 600))
	})
	r.GET("/vary-dup", func(c *gin.Context) {
		c.Header("Vary", "Origin, Accept-Encoding")
		c.Data(http.StatusOK, "text/plain", []byte(strings.Repeat("z", 1200)))
	})

	req := httptest.NewRequest(http.MethodGet, "/chunked", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Vary"); got != "Origin, Accept-Encoding" {
		t.Fatalf("Vary = %q, want Origin, Accept-Encoding", got)
	}
	want := strings.Repeat("x", 500) + strings.Repeat("y", 600)
	if got := gunzipAll(t, rec.Body.Bytes()); got != want {
		t.Fatalf("decoded mismatch: len=%d want=%d", len(got), len(want))
	}

	reqDup := httptest.NewRequest(http.MethodGet, "/vary-dup", nil)
	reqDup.Header.Set("Accept-Encoding", "gzip")
	recDup := httptest.NewRecorder()
	r.ServeHTTP(recDup, reqDup)
	if got := recDup.Header().Get("Vary"); got != "Origin, Accept-Encoding" {
		t.Fatalf("Vary duplicated: %q", got)
	}
}

func TestGzipMiddlewareSkipsInvalidConditions(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(gzipMiddleware())
	largeText := strings.Repeat("hello world ", 150)

	r.Any("/text", func(c *gin.Context) {
		c.String(http.StatusOK, largeText)
	})
	r.GET("/pre-encoded", func(c *gin.Context) {
		c.Header("Content-Encoding", "br")
		c.Data(http.StatusOK, "text/plain", []byte(largeText))
	})
	r.GET("/no-content", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	r.GET("/not-modified", func(c *gin.Context) {
		c.Header("ETag", `W/"1234"`)
		c.Status(http.StatusNotModified)
	})
	r.GET("/empty-ok", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	r.GET("/binary", func(c *gin.Context) {
		c.Data(http.StatusOK, "image/png", bytes.Repeat([]byte{0x89, 0x50, 0x4e, 0x47}, 400))
	})
	r.GET("/sse", func(c *gin.Context) {
		obs := setupSSE(c)
		// Exceed 1024 bytes to ensure SSE never buffers or compresses.
		for i := 0; i < 40; i++ {
			c.Writer.WriteString("data: " + strings.Repeat("e", 40) + "\n\n")
		}
		obs.FlushForTest()
	})
	r.GET("/flush-passthrough", func(c *gin.Context) {
		c.Header("Content-Type", "text/plain")
		_, _ = c.Writer.WriteString("first-")
		http.NewResponseController(c.Writer).Flush()
		_, _ = c.Writer.WriteString(strings.Repeat("second-", 300))
	})

	t.Run("q=0 disables gzip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/text", nil)
		req.Header.Set("Accept-Encoding", "gzip;q=0")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("unexpected Content-Encoding: %q", rec.Header().Get("Content-Encoding"))
		}
		if rec.Body.String() != largeText {
			t.Fatalf("body mismatch")
		}
	})

	t.Run("HEAD never compresses", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, "/text", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("unexpected Content-Encoding on HEAD: %q", rec.Header().Get("Content-Encoding"))
		}
	})

	t.Run("WebSocket upgrade never compresses", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/text", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Upgrade", "websocket")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("unexpected Content-Encoding on websocket upgrade: %q", rec.Header().Get("Content-Encoding"))
		}
	})

	for _, path := range []string{"/pre-encoded", "/no-content", "/not-modified", "/empty-ok", "/binary", "/sse", "/flush-passthrough"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if got := rec.Header().Get("Content-Encoding"); got == "gzip" {
				t.Fatalf("%s unexpectedly compressed with gzip", path)
			}
			if path == "/no-content" || path == "/not-modified" || path == "/empty-ok" {
				if rec.Body.Len() != 0 {
					t.Fatalf("%s wrote unexpected body len=%d", path, rec.Body.Len())
				}
			}
			if path == "/flush-passthrough" && !strings.HasPrefix(rec.Body.String(), "first-") {
				t.Fatalf("flush passthrough lost prefix: %q", rec.Body.String())
			}
		})
	}
}

func (o *sseObserver) FlushForTest() {
	if o.flush != nil {
		o.flush()
	}
}

type mockHijackResponseWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (m *mockHijackResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	m.hijacked = true
	return nil, nil, nil
}

type ginRecorderWrapper struct {
	*mockHijackResponseWriter
}

func (g *ginRecorderWrapper) Unwrap() http.ResponseWriter       { return g.mockHijackResponseWriter }
func (g *ginRecorderWrapper) CloseNotify() <-chan bool          { return nil }
func (g *ginRecorderWrapper) Status() int                       { return g.Code }
func (g *ginRecorderWrapper) Size() int                         { return g.Body.Len() }
func (g *ginRecorderWrapper) WriteString(s string) (int, error) { return g.Write([]byte(s)) }
func (g *ginRecorderWrapper) Written() bool                     { return g.Code != 0 }
func (g *ginRecorderWrapper) WriteHeaderNow()                   {}
func (g *ginRecorderWrapper) Pusher() http.Pusher               { return nil }

func TestGzipResponseWriterHijackAndUnwrap(t *testing.T) {
	base := &mockHijackResponseWriter{ResponseRecorder: httptest.NewRecorder()}
	wrap := &ginRecorderWrapper{mockHijackResponseWriter: base}
	gw := newGzipResponseWriter(wrap)

	if gw.Unwrap() != wrap {
		t.Fatalf("Unwrap did not return underlying ResponseWriter")
	}
	if _, _, err := gw.Hijack(); err != nil {
		t.Fatalf("Hijack returned error: %v", err)
	}
	if !base.hijacked {
		t.Fatalf("Hijack was not delegated")
	}
}

func TestGzipMiddlewareConcurrentRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gzipMiddleware())
	payload := strings.Repeat(`{"ok":true},`, 200)
	r.GET("/data", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", []byte(payload))
	})

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/data", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
				t.Errorf("unexpected response code=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
				return
			}
			if got := gunzipAll(t, rec.Body.Bytes()); got != payload {
				t.Errorf("payload mismatch len=%d want=%d", len(got), len(payload))
			}
		}()
	}
	wg.Wait()
}

func TestSharedOutboundClientUsesPooledTransport(t *testing.T) {
	c1 := sharedOutboundClient(5 * time.Second)
	c2 := sharedOutboundClient(12 * time.Second)

	if c1.Timeout != 5*time.Second || c2.Timeout != 12*time.Second {
		t.Fatalf("unexpected timeouts: %v %v", c1.Timeout, c2.Timeout)
	}
	if c1.Transport != c2.Transport {
		t.Fatalf("expected clients to share pooled Transport")
	}
	tr, ok := c1.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", c1.Transport)
	}
	if tr.MaxIdleConns != 64 || tr.MaxIdleConnsPerHost != 12 || tr.IdleConnTimeout != 90*time.Second || tr.TLSHandshakeTimeout != 8*time.Second {
		t.Fatalf("unexpected transport settings: %+v", tr)
	}
}
