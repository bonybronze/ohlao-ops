package sub2api

import (
	"fmt"
	"sort"
	"strings"
)

const (
	IgnoreErrorClient4xx    = "client_4xx"
	IgnoreErrorModel404     = "model_404"
	IgnoreErrorRecovered200 = "recovered_200"
	IgnoreErrorRateLimit429 = "rate_limit_429"
)

var defaultIgnoredErrorClasses = []string{
	IgnoreErrorClient4xx,
	IgnoreErrorModel404,
}

var allowedIgnoredErrorOrder = map[string]int{
	IgnoreErrorClient4xx:    1,
	IgnoreErrorModel404:     2,
	IgnoreErrorRecovered200: 3,
	IgnoreErrorRateLimit429: 4,
}

// ParseIgnoredErrorClasses normalizes the ignore_errors query parameter against
// a strict allowlist. When the parameter is absent, Sub2API-aligned defaults
// (client_4xx + model_404) are enabled; "none" or an empty value includes all errors.
func ParseIgnoredErrorClasses(raw string, present bool) ([]string, map[string]bool, string) {
	if !present {
		out := append([]string(nil), defaultIgnoredErrorClasses...)
		m := make(map[string]bool, len(out))
		for _, k := range out {
			m[k] = true
		}
		return out, m, strings.Join(out, ",")
	}
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || trimmed == "none" {
		return []string{}, map[string]bool{}, "none"
	}
	seen := make(map[string]bool, len(allowedIgnoredErrorOrder))
	out := make([]string, 0, len(allowedIgnoredErrorOrder))
	for _, part := range strings.Split(trimmed, ",") {
		key := strings.TrimSpace(part)
		if _, ok := allowedIgnoredErrorOrder[key]; ok && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return allowedIgnoredErrorOrder[out[i]] < allowedIgnoredErrorOrder[out[j]]
	})
	if len(out) == 0 {
		return []string{}, map[string]bool{}, "none"
	}
	return out, seen, strings.Join(out, ",")
}

func opsErrorConditionForClass(colPrefix string, class string) string {
	owner := fmt.Sprintf("lower(coalesce(%serror_owner, ''))", colPrefix)
	source := fmt.Sprintf("lower(coalesce(%serror_source, ''))", colPrefix)
	etype := fmt.Sprintf("lower(coalesce(%serror_type, ''))", colPrefix)
	status := fmt.Sprintf("coalesce(%sstatus_code, 0)", colPrefix)
	upStatus := fmt.Sprintf("coalesce(%supstream_status_code, 0)", colPrefix)
	effStatus := fmt.Sprintf("coalesce(%supstream_status_code, %sstatus_code, 0)", colPrefix, colPrefix)

	switch class {
	case IgnoreErrorClient4xx:
		return fmt.Sprintf("(%s = 'client' or %s = 'client_request' or (%s = 0 and %s in (400, 422, 499) and %s <> 'provider'))",
			owner, source, upStatus, status, owner)
	case IgnoreErrorModel404:
		return fmt.Sprintf("(%s = 'model_not_found' or %s = 404)", etype, effStatus)
	case IgnoreErrorRecovered200:
		return fmt.Sprintf("(%s = 200)", status)
	case IgnoreErrorRateLimit429:
		return fmt.Sprintf("(%s in (429, 529) or %s = 'rate_limit_error')", effStatus, etype)
	default:
		return ""
	}
}

// OpsErrorEffectiveWhereSQL builds a read-only SQL predicate excluding the
// selected noise error classes. Only static column prefixes ("" or "e") are accepted.
func OpsErrorEffectiveWhereSQL(alias string, ignored map[string]bool) string {
	if len(ignored) == 0 {
		return "true"
	}
	prefix := ""
	if alias == "e" {
		prefix = "e."
	}
	var clauses []string
	for _, cls := range []string{
		IgnoreErrorClient4xx,
		IgnoreErrorModel404,
		IgnoreErrorRecovered200,
		IgnoreErrorRateLimit429,
	} {
		if !ignored[cls] {
			continue
		}
		if cond := opsErrorConditionForClass(prefix, cls); cond != "" {
			clauses = append(clauses, cond)
		}
	}
	if len(clauses) == 0 {
		return "true"
	}
	return "not (" + strings.Join(clauses, " or ") + ")"
}

// ClassifyIgnoredErrorRow classifies a single ops_error_logs row and reports
// whether it falls under the caller's ignored error classes.
func ClassifyIgnoredErrorRow(owner, source, errType string, statusCode, upstreamStatusCode int64, ignored map[string]bool) (string, bool) {
	o := strings.ToLower(strings.TrimSpace(owner))
	s := strings.ToLower(strings.TrimSpace(source))
	t := strings.ToLower(strings.TrimSpace(errType))
	eff := upstreamStatusCode
	if eff == 0 {
		eff = statusCode
	}

	isClient := o == "client" || s == "client_request" || (upstreamStatusCode == 0 && (statusCode == 400 || statusCode == 422 || statusCode == 499) && o != "provider")
	isModel := t == "model_not_found" || eff == 404
	isRecovered := statusCode == 200
	isRateLimit := eff == 429 || eff == 529 || t == "rate_limit_error"

	isIgnored := (ignored[IgnoreErrorClient4xx] && isClient) ||
		(ignored[IgnoreErrorModel404] && isModel) ||
		(ignored[IgnoreErrorRecovered200] && isRecovered) ||
		(ignored[IgnoreErrorRateLimit429] && isRateLimit)

	switch {
	case isClient:
		return "client", isIgnored
	case isModel:
		return "model", isIgnored
	case isRateLimit:
		return "rate_limit", isIgnored
	case isRecovered:
		return "recovered", isIgnored
	default:
		return "upstream", isIgnored
	}
}
