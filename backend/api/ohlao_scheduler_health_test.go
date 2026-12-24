package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSub2APIAccountTestURL(t *testing.T) {
	got, err := sub2APIAccountTestURL("https://example.com/sub2api/api/v1/", 42)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://example.com/sub2api/api/v1/admin/accounts/42/test"; got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestSub2APIAccountCheckUsesGroupModelAndAccount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/admin/accounts/42/test" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "admin-secret" {
			t.Errorf("x-api-key = %q", got)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if got := body["model_id"]; got != "gpt-5.4" {
			t.Errorf("model_id = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"test_start\",\"model\":\"gpt-5.4\"}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"test_complete\",\"success\":true}\n\n"))
	}))
	defer server.Close()

	result := testSub2APIAccount(
		context.Background(), server.Client(), server.URL, "admin-secret",
		ohlaoSchedulerGroup{ID: 7, Name: "高并发", DefaultMappedModel: "gpt-5.4"},
		ohlaoSchedulerGroupHealthAccount{ID: 42, Name: "key-42", Platform: "openai", Schedulable: true},
	)
	if !result.OK || result.Status != "healthy" || result.AccountID != 42 || result.GroupID != 7 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestSub2APIAccountCheckReturnsStreamError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"error\",\"error\":\"invalid api key\"}\n\n"))
	}))
	defer server.Close()

	result := testSub2APIAccount(
		context.Background(), server.Client(), server.URL, "admin-secret",
		ohlaoSchedulerGroup{ID: 7, Name: "高并发", DefaultMappedModel: "gpt-5.4"},
		ohlaoSchedulerGroupHealthAccount{ID: 42, Name: "key-42"},
	)
	if result.OK || result.Status != "failed" || result.Error != "invalid api key" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestPickPreferredSub2APIProbeModel(t *testing.T) {
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"*":"x","deepseek-v4-pro":"deepseek-v4-pro","deepseek-v4.1-flash":"deepseek-v4.1-flash"}}`), ""); got != "deepseek-v4.1-flash" {
		t.Fatalf("deepseek model = %q, want deepseek-v4.1-flash", got)
	}
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"kimi-k3.1-pro":"kimi-k3.1-pro","kimi-k3":"kimi-k3"}}`), "gpt-5.4"); got != "kimi-k3" {
		t.Fatalf("kimi model with mismatched groupDefault = %q, want kimi-k3", got)
	}
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"glm-5.3":"glm-5.3","glm-5.3-flash":"glm-5.3-flash"}}`), ""); got != "glm-5.3-flash" {
		t.Fatalf("zhipu model = %q, want glm-5.3-flash", got)
	}
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"gemini-4-neon":"gemini-4-neon","gemini-3.5-flash-lite":"gemini-3.5-flash-lite"}}`), ""); got != "gemini-3.5-flash-lite" {
		t.Fatalf("gemini model = %q, want gemini-3.5-flash-lite", got)
	}
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"gpt-5.4":"gpt-5.4","gpt-5.4-mini":"gpt-5.4-mini"}}`), "gpt-5.4"); got != "gpt-5.4" {
		t.Fatalf("openai model matching groupDefault = %q, want gpt-5.4", got)
	}
	if got := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(`{"model_mapping":{"*":"*"}}`), ""); got != "" {
		t.Fatalf("wildcard-only model_mapping = %q, want empty", got)
	}
}

func TestSub2APIAccountCheckSkipsHTTPWhenModelEmpty(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	result := testSub2APIAccount(
		context.Background(), server.Client(), server.URL, "admin-secret",
		ohlaoSchedulerGroup{ID: 7, Name: "未设默认模型"},
		ohlaoSchedulerGroupHealthAccount{ID: 42, Name: "no-model-key"},
	)
	if hits != 0 {
		t.Fatalf("expected 0 HTTP requests when model is empty, got %d", hits)
	}
	if result.OK || result.Status != "failed" || result.Error == "" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestSplitGroupRatesParsesIDAndLegacyFormat(t *testing.T) {
	got := splitGroupRates("136\t Kimi \t0.15\nLegacyGroup\t0.4\n")
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %#v", len(got), got)
	}
	if got[0].ID != 136 || got[0].Name != "Kimi" || got[0].RateMultiplier != 0.15 {
		t.Fatalf("first = %#v, want ID=136 Name=Kimi Rate=0.15", got[0])
	}
	if got[1].ID != 0 || got[1].Name != "LegacyGroup" || got[1].RateMultiplier != 0.4 {
		t.Fatalf("second = %#v, want ID=0 Name=LegacyGroup Rate=0.4", got[1])
	}
}
