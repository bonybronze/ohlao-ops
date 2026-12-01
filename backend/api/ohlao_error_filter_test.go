package api

import (
	"strings"
	"testing"
)

func TestParseIgnoredErrorClasses(t *testing.T) {
	list, m, key := parseIgnoredErrorClasses("", false)
	if key != "client_4xx,model_404" || len(list) != 2 || !m[IgnoreErrorClient4xx] || !m[IgnoreErrorModel404] {
		t.Fatalf("absent param default = (%v, %q), want client_4xx,model_404", list, key)
	}

	listNone, mNone, keyNone := parseIgnoredErrorClasses("none", true)
	if keyNone != "none" || len(listNone) != 0 || len(mNone) != 0 {
		t.Fatalf("none param = (%v, %q), want empty", listNone, keyNone)
	}

	listEmpty, mEmpty, keyEmpty := parseIgnoredErrorClasses("   ", true)
	if keyEmpty != "none" || len(listEmpty) != 0 || len(mEmpty) != 0 {
		t.Fatalf("empty present param = (%v, %q), want empty", listEmpty, keyEmpty)
	}

	listCustom, mCustom, keyCustom := parseIgnoredErrorClasses("rate_limit_429,bad_sql,recovered_200,rate_limit_429", true)
	if keyCustom != "recovered_200,rate_limit_429" || len(listCustom) != 2 || !mCustom[IgnoreErrorRecovered200] || !mCustom[IgnoreErrorRateLimit429] {
		t.Fatalf("custom param = (%v, %q), want recovered_200,rate_limit_429", listCustom, keyCustom)
	}
	if strings.Contains(opsErrorEffectiveWhereSQL("e", mCustom), "bad_sql") {
		t.Fatal("allowlist leaked invalid class")
	}
}

func TestOpsErrorEffectiveWhereSQLAndClassify(t *testing.T) {
	if got := opsErrorEffectiveWhereSQL("", nil); got != "true" {
		t.Fatalf("empty filter SQL = %q, want true", got)
	}
	_, m, _ := parseIgnoredErrorClasses("", false)
	sqlExpr := opsErrorEffectiveWhereSQL("e", m)
	if !strings.HasPrefix(sqlExpr, "not (") || !strings.Contains(sqlExpr, "e.error_owner") || !strings.Contains(sqlExpr, "model_not_found") {
		t.Fatalf("unexpected effective SQL: %s", sqlExpr)
	}

	cat, ignored := classifyIgnoredErrorRow("platform", "gateway", "model_not_found", 404, 0, m)
	if cat != "model" || !ignored {
		t.Fatalf("model_not_found => (%q, %v), want (model, true)", cat, ignored)
	}
	cat, ignored = classifyIgnoredErrorRow("provider", "upstream_http", "rate_limit_error", 429, 429, m)
	if cat != "rate_limit" || ignored {
		t.Fatalf("429 default => (%q, %v), want (rate_limit, false)", cat, ignored)
	}
	cat, ignored = classifyIgnoredErrorRow("provider", "upstream_http", "api_error", 502, 503, m)
	if cat != "upstream" || ignored {
		t.Fatalf("502/503 default => (%q, %v), want (upstream, false)", cat, ignored)
	}
}
