package connector

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

// Round4 rounds a floating-point value to 4 decimal places.
func Round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// NormalizeAPIKeyPage clamps pagination parameters to [1, ∞) and [1, 100].
func NormalizeAPIKeyPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// PagesFromTotal computes total pages (>= 1) for a paginated upstream response.
func PagesFromTotal(total int64, pageSize int) int {
	if pageSize <= 0 {
		pageSize = 20
	}
	pages := int(math.Ceil(float64(total) / float64(pageSize)))
	if pages < 1 {
		return 1
	}
	return pages
}

// ParseAnnouncementTime parses the first non-empty timestamp among candidate fields.
func ParseAnnouncementTime(values ...string) *time.Time {
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "0" {
			continue
		}
		if t, ok := ParseFlexibleTime(raw); ok {
			return &t
		}
	}
	return nil
}

// ParseFlexibleTime parses RFC3339, common SQL datetime strings, or Unix seconds/ms.
func ParseFlexibleTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		switch {
		case n > 1e12:
			return time.UnixMilli(n), true
		case n > 1e9:
			return time.Unix(n, 0), true
		}
	}
	return time.Time{}, false
}

// HashAnnouncementKey builds a deterministic deduplication key for announcements without an upstream ID.
func HashAnnouncementKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strings.TrimSpace(p)))
		h.Write([]byte{0})
	}
	return "hash:" + hex.EncodeToString(h.Sum(nil))
}

// RejectHTML returns an error with msg when body starts with an HTML tag (after optional UTF-8 BOM).
func RejectHTML(body []byte, msg string) error {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return errors.New(msg)
	}
	return nil
}
