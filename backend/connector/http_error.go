package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxHTTPErrorSummaryRunes = 300

// ErrUnsupported marks upstream features that are intentionally disabled or
// unsupported by a given channel (e.g. 404 "Model plaza is not enabled",
// missing announcements endpoint, or key-only/third-party token list endpoints).
var ErrUnsupported = errors.New("upstream feature not supported or disabled")

// ErrorKind classifies upstream failures for clean retry, alert suppression,
// and UI degradation without false auth-failure or noisy WARN spam.
type ErrorKind string

const (
	ErrorKindUnsupported ErrorKind = "unsupported"
	ErrorKindWAF         ErrorKind = "waf_challenge"
	ErrorKindPermission  ErrorKind = "permission_denied"
	ErrorKindAuth        ErrorKind = "auth_rejected"
	ErrorKindRateLimit   ErrorKind = "rate_limit"
	ErrorKindTransient   ErrorKind = "transient"
	ErrorKindOther       ErrorKind = "other"
)

// HTTPStatusErr preserves HTTP status codes and response metadata across wrapped
// connector errors so session management and collectors can distinguish genuine
// auth failures from WAF challenges, read-only key 403s, 404 unsupported features,
// and transient 429/5xx upstream issues.
type HTTPStatusErr struct {
	StatusCode int
	Summary    string
	RetryAfter time.Duration
	IsHTML     bool
	WAFSignal  string
}

func (e *HTTPStatusErr) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Summary) == "" {
		return fmt.Sprintf("status %d", e.StatusCode)
	}
	return fmt.Sprintf("status %d: %s", e.StatusCode, e.Summary)
}

func HTTPStatusError(statusCode int, body []byte) error {
	return HTTPStatusErrorWithHeaders(statusCode, body, nil)
}

func HTTPStatusErrorWithHeaders(statusCode int, body []byte, hdr http.Header) error {
	err := &HTTPStatusErr{
		StatusCode: statusCode,
		Summary:    summarizeHTTPErrorBody(body),
	}
	if hdr != nil {
		if ra := parseRetryAfterHeader(hdr.Get("Retry-After")); ra > 0 {
			err.RetryAfter = ra
		}
		ct := strings.ToLower(strings.TrimSpace(hdr.Get("Content-Type")))
		if strings.Contains(ct, "text/html") {
			err.IsHTML = true
		}
		server := strings.ToLower(strings.TrimSpace(hdr.Get("Server")))
		if hdr.Get("CF-Ray") != "" || strings.Contains(server, "cloudflare") {
			err.WAFSignal = "cloudflare"
		}
	}
	if !err.IsHTML {
		lowerBody := strings.ToLower(strings.TrimSpace(string(body)))
		if strings.HasPrefix(lowerBody, "<!doctype html") || strings.HasPrefix(lowerBody, "<html") {
			err.IsHTML = true
		}
	}
	if err.WAFSignal == "" && looksLikeWAFBody(statusCode, string(body), err.Summary, err.IsHTML) {
		err.WAFSignal = "waf"
	}
	return err
}

func parseRetryAfterHeader(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		if d := time.Until(at); d > 0 {
			return d
		}
	}
	return 0
}

func looksLikeWAFBody(statusCode int, rawBody, summary string, isHTML bool) bool {
	if statusCode >= 520 && statusCode <= 526 {
		return true
	}
	if statusCode != http.StatusForbidden && statusCode != http.StatusServiceUnavailable && statusCode != http.StatusTooManyRequests {
		return false
	}
	hay := strings.ToLower(summary + " " + rawBody)
	for _, sig := range []string{
		"just a moment",
		"attention required",
		"checking your browser",
		"cf-browser-verification",
		"cloudflare",
		"challenge-platform",
		"enable javascript and cookies",
		"ddos-guard",
		"access denied |",
		"ray id",
	} {
		if strings.Contains(hay, sig) {
			return true
		}
	}
	if statusCode == http.StatusForbidden && isHTML && strings.Contains(hay, "forbidden") {
		return true
	}
	return false
}

func isPermissionDeniedSummary(lower string) bool {
	for _, needle := range []string{
		"does not permit",
		"personal api key",
		"read-only",
		"readonly",
		"insufficient permission",
		"permission denied",
		"not permitted",
		"not allowed on this endpoint",
		"write operations",
		"无操作权限",
		"只读",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// ClassifyError maps an upstream connector error into a structured ErrorKind.
func ClassifyError(err error) ErrorKind {
	if err == nil {
		return ErrorKindOther
	}
	if errors.Is(err, ErrUnsupported) {
		return ErrorKindUnsupported
	}
	var statusErr *HTTPStatusErr
	if errors.As(err, &statusErr) {
		lowerSummary := strings.ToLower(statusErr.Summary)
		switch {
		case statusErr.StatusCode == http.StatusTooManyRequests:
			return ErrorKindRateLimit
		case statusErr.WAFSignal != "" && (statusErr.StatusCode == http.StatusForbidden || statusErr.StatusCode == http.StatusServiceUnavailable || (statusErr.StatusCode >= 520 && statusErr.StatusCode <= 526)):
			return ErrorKindWAF
		case statusErr.StatusCode == http.StatusNotImplemented:
			return ErrorKindUnsupported
		case statusErr.StatusCode == http.StatusNotFound:
			if strings.Contains(lowerSummary, "not enabled") ||
				strings.Contains(lowerSummary, "disabled") ||
				strings.Contains(lowerSummary, "not found") ||
				strings.Contains(lowerSummary, "not supported") ||
				strings.Contains(lowerSummary, "unsupported") ||
				strings.TrimSpace(lowerSummary) == "" {
				return ErrorKindUnsupported
			}
			return ErrorKindOther
		case statusErr.StatusCode == http.StatusForbidden:
			if isPermissionDeniedSummary(lowerSummary) {
				return ErrorKindPermission
			}
			if statusErr.IsHTML {
				return ErrorKindWAF
			}
			return ErrorKindAuth
		case statusErr.StatusCode == http.StatusUnauthorized:
			return ErrorKindAuth
		case statusErr.StatusCode >= 500:
			return ErrorKindTransient
		}
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "status 429") || strings.Contains(lower, "too many requests") {
		return ErrorKindRateLimit
	}
	if strings.Contains(lower, "just a moment") || strings.Contains(lower, "attention required") || strings.Contains(lower, "cloudflare") {
		return ErrorKindWAF
	}
	if strings.Contains(lower, "model plaza is not enabled") || strings.Contains(lower, "does not support") {
		return ErrorKindUnsupported
	}
	if isPermissionDeniedSummary(lower) {
		return ErrorKindPermission
	}
	for _, needle := range []string{
		"status 500", "status 502", "status 503", "status 504",
		"timeout", "deadline exceeded", "eof", "connection reset",
		"broken pipe", "tls handshake", "no such host", "connection refused",
	} {
		if strings.Contains(lower, needle) {
			return ErrorKindTransient
		}
	}
	for _, needle := range []string{
		"status 401", "unauthorized", "unauthenticated",
		"invalid token", "token expired", "session expired",
		"token 已失效", "登录已过期", "未登录", "invalid api key",
	} {
		if strings.Contains(lower, needle) {
			return ErrorKindAuth
		}
	}
	return ErrorKindOther
}

// IsUnsupportedError reports whether the upstream feature is disabled or unsupported.
func IsUnsupportedError(err error) bool {
	return ClassifyError(err) == ErrorKindUnsupported
}

// IsWAFError reports whether err was caused by a Cloudflare/WAF challenge.
func IsWAFError(err error) bool {
	return ClassifyError(err) == ErrorKindWAF
}

// IsPermissionError reports whether err is a read-only/insufficient-scope 403.
func IsPermissionError(err error) bool {
	return ClassifyError(err) == ErrorKindPermission
}

// IsTransientError reports whether err is a transient network/5xx error suitable for retry or debounce.
func IsTransientError(err error) bool {
	return ClassifyError(err) == ErrorKindTransient
}

// RetryAfterDuration extracts an upstream Retry-After hint when present.
func RetryAfterDuration(err error) time.Duration {
	var statusErr *HTTPStatusErr
	if errors.As(err, &statusErr) && statusErr.RetryAfter > 0 {
		return statusErr.RetryAfter
	}
	return 0
}

// IsAuthRejectedError reports whether err indicates expired or rejected
// credentials (HTTP 401 or genuine auth-rejected 403). WAF challenges,
// read-only key permission 403s, unsupported 404s, and transient 429/5xx/network
// errors return false so callers never mint duplicate logins or waste captcha.
func IsAuthRejectedError(err error) bool {
	if err == nil {
		return false
	}
	kind := ClassifyError(err)
	if kind == ErrorKindWAF || kind == ErrorKindPermission || kind == ErrorKindUnsupported || kind == ErrorKindRateLimit || kind == ErrorKindTransient {
		return false
	}
	if kind == ErrorKindAuth {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"status 403",
		"无权访问",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// IsRateLimitError reports whether err represents an upstream HTTP 429 rate limit.
func IsRateLimitError(err error) bool {
	return ClassifyError(err) == ErrorKindRateLimit
}

func summarizeHTTPErrorBody(body []byte) string {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return ""
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err == nil {
		for _, key := range []string{"message", "error", "detail", "msg"} {
			if value, ok := payload[key]; ok {
				msg := strings.TrimSpace(fmt.Sprint(value))
				if msg != "" {
					return truncateHTTPErrorSummary(collapseHTTPErrorWhitespace(msg))
				}
			}
		}
	}

	if title := htmlTagText(text, "title"); title != "" {
		return truncateHTTPErrorSummary(collapseHTTPErrorWhitespace(title))
	}
	if h1 := htmlTagText(text, "h1"); h1 != "" {
		return truncateHTTPErrorSummary(collapseHTTPErrorWhitespace(h1))
	}

	return truncateHTTPErrorSummary(collapseHTTPErrorWhitespace(text))
}

func htmlTagText(text string, tag string) string {
	lower := strings.ToLower(text)
	open := "<" + tag
	start := strings.Index(lower, open)
	if start < 0 {
		return ""
	}
	gt := strings.Index(lower[start:], ">")
	if gt < 0 {
		return ""
	}
	contentStart := start + gt + 1
	closeTag := "</" + tag + ">"
	end := strings.Index(lower[contentStart:], closeTag)
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(text[contentStart : contentStart+end])
}

func collapseHTTPErrorWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateHTTPErrorSummary(s string) string {
	runes := []rune(s)
	if len(runes) <= maxHTTPErrorSummaryRunes {
		return s
	}
	return string(runes[:maxHTTPErrorSummaryRunes]) + "..."
}
