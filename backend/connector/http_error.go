package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const maxHTTPErrorSummaryRunes = 300

// HTTPStatusErr preserves HTTP status codes across wrapped connector errors so
// session management can distinguish genuine auth failures (401/403) from
// transient 429/5xx upstream issues without triggering extra logins.
type HTTPStatusErr struct {
	StatusCode int
	Summary    string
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
	return &HTTPStatusErr{
		StatusCode: statusCode,
		Summary:    summarizeHTTPErrorBody(body),
	}
}

// IsAuthRejectedError reports whether err indicates expired or rejected
// credentials (HTTP 401/403 or explicit invalid session message). Transient
// 429/5xx/network errors return false so callers never mint duplicate logins.
func IsAuthRejectedError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *HTTPStatusErr
	if errors.As(err, &statusErr) {
		return statusErr.StatusCode == 401 || statusErr.StatusCode == 403
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "status 429") ||
		strings.Contains(lower, "status 5") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "eof") ||
		strings.Contains(lower, "connection reset") {
		return false
	}
	for _, needle := range []string{
		"status 401",
		"status 403",
		"unauthorized",
		"unauthenticated",
		"invalid token",
		"token expired",
		"session expired",
		"token 已失效",
		"登录已过期",
		"未登录",
		"无权访问",
		"invalid api key",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// IsRateLimitError reports whether err represents an upstream HTTP 429 rate limit.
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *HTTPStatusErr
	if errors.As(err, &statusErr) {
		return statusErr.StatusCode == 429
	}
	return strings.Contains(strings.ToLower(err.Error()), "status 429")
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
