package api

import "github.com/bejix/upstream-ops/backend/sub2api"

const (
	IgnoreErrorClient4xx    = sub2api.IgnoreErrorClient4xx
	IgnoreErrorModel404     = sub2api.IgnoreErrorModel404
	IgnoreErrorRecovered200 = sub2api.IgnoreErrorRecovered200
	IgnoreErrorRateLimit429 = sub2api.IgnoreErrorRateLimit429
)

func parseIgnoredErrorClasses(raw string, present bool) ([]string, map[string]bool, string) {
	return sub2api.ParseIgnoredErrorClasses(raw, present)
}

func opsErrorEffectiveWhereSQL(alias string, ignored map[string]bool) string {
	return sub2api.OpsErrorEffectiveWhereSQL(alias, ignored)
}

func classifyIgnoredErrorRow(owner, source, errType string, statusCode, upstreamStatusCode int64, ignored map[string]bool) (string, bool) {
	return sub2api.ClassifyIgnoredErrorRow(owner, source, errType, statusCode, upstreamStatusCode, ignored)
}
