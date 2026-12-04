package api

import (
	"bufio"
	"compress/gzip"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const gzipMinSize = 1024

type gzipMode uint8

const (
	gzipModePending gzipMode = iota
	gzipModePassthrough
	gzipModeGzip
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

var compressibleMediaTypes = map[string]bool{
	"application/json":       true,
	"text/html":              true,
	"text/css":               true,
	"application/javascript": true,
	"text/javascript":        true,
	"text/plain":             true,
	"image/svg+xml":          true,
	"application/xml":        true,
}

func gzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil ||
			c.Request.Method == http.MethodHead ||
			strings.TrimSpace(c.GetHeader("Upgrade")) != "" ||
			!acceptsGzip(c.GetHeader("Accept-Encoding")) {
			c.Next()
			return
		}

		origWriter := c.Writer
		gw := newGzipResponseWriter(origWriter)
		c.Writer = gw
		defer func() {
			c.Writer = origWriter
			gw.finish()
		}()
		c.Next()
	}
}

func acceptsGzip(header string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segments := strings.Split(part, ";")
		coding := strings.TrimSpace(segments[0])
		if !strings.EqualFold(coding, "gzip") {
			continue
		}
		qValid := true
		for _, param := range segments[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) != 2 || !strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				continue
			}
			q, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64)
			if err != nil || q <= 0 {
				qValid = false
				break
			}
		}
		if qValid {
			return true
		}
	}
	return false
}

func parseMediaTypeLower(contentType string) string {
	trimmed := strings.TrimSpace(contentType)
	if trimmed == "" {
		return ""
	}
	if mediaType, _, err := mime.ParseMediaType(trimmed); err == nil {
		return strings.ToLower(mediaType)
	}
	if idx := strings.IndexByte(trimmed, ';'); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.ToLower(strings.TrimSpace(trimmed))
}

func isEventStreamContentType(contentType string) bool {
	return parseMediaTypeLower(contentType) == "text/event-stream"
}

func isCompressibleContentType(contentType string) bool {
	mediaType := parseMediaTypeLower(contentType)
	if mediaType == "" {
		return false
	}
	return compressibleMediaTypes[mediaType]
}

func appendVaryHeader(h http.Header, token string) {
	existingValues := h.Values("Vary")
	var parts []string
	for _, v := range existingValues {
		for _, item := range strings.Split(v, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			if strings.EqualFold(trimmed, token) {
				return
			}
			parts = append(parts, trimmed)
		}
	}
	parts = append(parts, token)
	h.Set("Vary", strings.Join(parts, ", "))
}

type gzipResponseWriter struct {
	gin.ResponseWriter
	mode        gzipMode
	statusCode  int
	wroteHeader bool
	size        int
	buf         []byte
	gz          *gzip.Writer
}

var _ gin.ResponseWriter = (*gzipResponseWriter)(nil)

func newGzipResponseWriter(w gin.ResponseWriter) *gzipResponseWriter {
	return &gzipResponseWriter{
		ResponseWriter: w,
		mode:           gzipModePending,
		statusCode:     http.StatusOK,
		size:           -1,
	}
}

func (w *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *gzipResponseWriter) Status() int {
	if w.wroteHeader {
		return w.statusCode
	}
	return w.ResponseWriter.Status()
}

func (w *gzipResponseWriter) Size() int {
	if w.size >= 0 {
		return w.size
	}
	return w.ResponseWriter.Size()
}

func (w *gzipResponseWriter) Written() bool {
	return w.wroteHeader || w.size >= 0 || w.ResponseWriter.Written()
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.mode != gzipModePending {
		w.statusCode = code
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.wroteHeader && code == w.statusCode {
		return
	}
	w.statusCode = code
	w.wroteHeader = true

	if w.mustPassthroughForHeaders(code) {
		w.switchToPassthrough(true)
	}
}

func (w *gzipResponseWriter) WriteHeaderNow() {
	if w.mode != gzipModePending {
		w.ResponseWriter.WriteHeaderNow()
		return
	}
	if w.mustPassthroughForHeaders(w.statusCode) {
		w.switchToPassthrough(true)
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *gzipResponseWriter) mustPassthroughForHeaders(code int) bool {
	if code < http.StatusOK || code == http.StatusNoContent || code == http.StatusNotModified {
		return true
	}
	h := w.Header()
	if h.Get("Content-Encoding") != "" {
		return true
	}
	ct := h.Get("Content-Type")
	if isEventStreamContentType(ct) {
		return true
	}
	if ct != "" && !isCompressibleContentType(ct) {
		return true
	}
	return false
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if w.size < 0 {
		w.size = 0
	}
	switch w.mode {
	case gzipModePassthrough:
		n, err := w.ResponseWriter.Write(p)
		w.size += n
		return n, err
	case gzipModeGzip:
		n, err := w.gz.Write(p)
		w.size += n
		return n, err
	}

	if w.mustPassthroughForHeaders(w.statusCode) {
		w.switchToPassthrough(w.wroteHeader || len(w.buf) > 0 || len(p) > 0)
		n, err := w.ResponseWriter.Write(p)
		w.size += n
		return n, err
	}

	if len(p) == 0 {
		return 0, nil
	}

	if len(w.buf)+len(p) < gzipMinSize {
		w.buf = append(w.buf, p...)
		w.size += len(p)
		return len(p), nil
	}

	// Fill up to gzipMinSize to sniff Content-Type when missing without copying huge payloads.
	need := gzipMinSize - len(w.buf)
	if need > 0 {
		if need > len(p) {
			need = len(p)
		}
		w.buf = append(w.buf, p[:need]...)
		p = p[need:]
		w.size += need
	}

	ct := w.Header().Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(w.buf)
		if isCompressibleContentType(ct) {
			w.Header().Set("Content-Type", ct)
		}
	}

	if !isCompressibleContentType(ct) {
		w.switchToPassthrough(true)
		if len(p) > 0 {
			n, err := w.ResponseWriter.Write(p)
			w.size += n
			return need + n, err
		}
		return need, nil
	}

	if err := w.switchToGzip(); err != nil {
		return 0, err
	}
	if len(p) > 0 {
		n, err := w.gz.Write(p)
		w.size += n
		return need + n, err
	}
	return need, nil
}

func (w *gzipResponseWriter) WriteString(s string) (int, error) {
	if w.mode == gzipModePassthrough {
		if w.size < 0 {
			w.size = 0
		}
		n, err := w.ResponseWriter.WriteString(s)
		w.size += n
		return n, err
	}
	return w.Write([]byte(s))
}

func (w *gzipResponseWriter) Flush() {
	if w.mode == gzipModePending {
		w.switchToPassthrough(true)
	} else if w.mode == gzipModeGzip && w.gz != nil {
		_ = w.gz.Flush()
	}
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.mode == gzipModePending {
		w.mode = gzipModePassthrough
		w.buf = nil
	}
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (w *gzipResponseWriter) switchToPassthrough(writeHeader bool) {
	if w.mode != gzipModePending {
		return
	}
	w.mode = gzipModePassthrough
	if writeHeader || w.wroteHeader || len(w.buf) > 0 {
		w.ResponseWriter.WriteHeader(w.statusCode)
	}
	if len(w.buf) > 0 {
		_, _ = w.ResponseWriter.Write(w.buf)
		w.buf = nil
	}
}

func (w *gzipResponseWriter) switchToGzip() error {
	w.mode = gzipModeGzip
	h := w.Header()
	h.Del("Content-Length")
	appendVaryHeader(h, "Accept-Encoding")
	h.Set("Content-Encoding", "gzip")
	w.ResponseWriter.WriteHeader(w.statusCode)

	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(w.ResponseWriter)
	w.gz = gw

	if len(w.buf) > 0 {
		buf := w.buf
		w.buf = nil
		_, err := gw.Write(buf)
		return err
	}
	return nil
}

func (w *gzipResponseWriter) finish() {
	switch w.mode {
	case gzipModePending:
		if w.wroteHeader || len(w.buf) > 0 {
			w.switchToPassthrough(true)
		}
	case gzipModeGzip:
		if w.gz != nil {
			_ = w.gz.Close()
			w.gz.Reset(io.Discard)
			gzipWriterPool.Put(w.gz)
			w.gz = nil
		}
	}
}
