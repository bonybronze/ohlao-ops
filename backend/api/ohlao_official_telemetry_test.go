package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOHLaoOfficialStatusCacheParsesProviders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/openai":
			_, _ = w.Write([]byte(`{"status":{"indicator":"minor","description":"Elevated API error rates"}}`))
		case "/anthropic":
			_, _ = w.Write([]byte(`{"status":{"indicator":"none","description":"All Systems Operational"}}`))
		case "/gcp":
			_, _ = w.Write([]byte(`[
				{"end":"2026-01-01T00:00:00Z","severity":"high","service_name":"Vertex AI","external_desc":"Old resolved incident"},
				{"end":null,"severity":"high","service_name":"Cloud Storage","external_desc":"Unrelated storage issue"},
				{"end":null,"severity":"high","service_name":"Vertex AI","external_desc":"Gemini API elevated 5xx","affected_products":[{"title":"Gemini API"}]}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cache := newOHLaoOfficialStatusCache(srv.Client())
	cache.urls = map[string]string{
		"openai":    srv.URL + "/openai",
		"anthropic": srv.URL + "/anthropic",
		"gemini":    srv.URL + "/gcp",
	}

	got := cache.Get(context.Background(), true)
	if got["openai"].Status != "degraded" {
		t.Fatalf("expected openai degraded, got %+v", got["openai"])
	}
	if got["anthropic"].Status != "operational" {
		t.Fatalf("expected anthropic operational, got %+v", got["anthropic"])
	}
	if got["gemini"].Status != "major_outage" {
		t.Fatalf("expected gemini major_outage, got %+v", got["gemini"])
	}

	bundle := ohlaoTelemetryFingerprintBundle{
		ByProvider: map[string]fingerprintRawAgg{
			"openai":    {SampleCount: 100, TTFTMsSum: 45000, TTFTCount: 100, OutputTokensSum: 20000, DurationMsSum: 245000},
			"anthropic": {SampleCount: 80, TTFTMsSum: 40000, TTFTCount: 80, OutputTokensSum: 16000, DurationMsSum: 240000},
			"gemini":    {SampleCount: 10, TTFTMsSum: 8000, TTFTCount: 10, OutputTokensSum: 2000, DurationMsSum: 38000},
		},
		ErrorsByProvider: map[string]int64{
			"openai":    1,  // ~99% local healthy while official degraded => official_issue_routed
			"anthropic": 20, // 80% local outage while official operational => local_degraded
			"gemini":    10, // 50% local outage while official major_outage => official_issue_impacted
		},
	}
	items, guards := buildOfficialProviderComparisons(got, bundle, time.Now().UTC())
	if len(items) != 3 {
		t.Fatalf("expected 3 provider comparisons, got %d", len(items))
	}
	if len(guards) != 2 {
		t.Fatalf("expected 2 guard-active vendors (openai, gemini), got %v", guards)
	}
	byProv := map[string]OHLaoOfficialProviderStatus{}
	for _, it := range items {
		byProv[it.Provider] = it
	}
	if byProv["openai"].Verdict != "official_issue_routed" || !byProv["openai"].AutopilotGuardActive {
		t.Fatalf("unexpected openai verdict: %+v", byProv["openai"])
	}
	if byProv["anthropic"].Verdict != "local_degraded" || byProv["anthropic"].AutopilotGuardActive {
		t.Fatalf("unexpected anthropic verdict: %+v", byProv["anthropic"])
	}
	if byProv["gemini"].Verdict != "official_issue_impacted" || !byProv["gemini"].AutopilotGuardActive {
		t.Fatalf("unexpected gemini verdict: %+v", byProv["gemini"])
	}
}

func TestFinalizeOHLaoFingerprintClassification(t *testing.T) {
	idle := finalizeOHLaoFingerprint(fingerprintRawAgg{})
	if idle.Status != "idle" || !idle.Verified {
		t.Fatalf("expected idle verified, got %+v", idle)
	}

	verified := finalizeOHLaoFingerprint(fingerprintRawAgg{
		SampleCount: 40, CheckedCount: 40, MismatchCount: 0,
		CacheHitCount: 30, UltraFastCount: 20, NonEmptyOutCnt: 40,
		TTFTMsSum: 16000, TTFTCount: 40, OutputTokensSum: 12000, DurationMsSum: 116000,
	})
	if verified.Status != "verified" || !verified.Verified || verified.AvgTPS <= 0 || verified.CacheHitRate != 75.0 {
		t.Fatalf("unexpected verified fingerprint: %+v", verified)
	}

	mismatch := finalizeOHLaoFingerprint(fingerprintRawAgg{
		SampleCount: 20, CheckedCount: 20, MismatchCount: 5,
		NonEmptyOutCnt: 20, TTFTMsSum: 10000, TTFTCount: 20, OutputTokensSum: 4000, DurationMsSum: 60000,
	})
	if mismatch.Status != "mismatch" || mismatch.Verified || mismatch.ModelMatchRate != 75.0 || len(mismatch.Issues) == 0 {
		t.Fatalf("expected mismatch fingerprint, got %+v", mismatch)
	}

	slow := finalizeOHLaoFingerprint(fingerprintRawAgg{
		SampleCount: 15, CheckedCount: 15, MismatchCount: 0,
		NonEmptyOutCnt: 15, TTFTMsSum: 15000, TTFTCount: 15, OutputTokensSum: 800, DurationMsSum: 115000,
	})
	if slow.Status != "degraded" || len(slow.Issues) == 0 {
		t.Fatalf("expected degraded slow fingerprint, got %+v", slow)
	}
}
