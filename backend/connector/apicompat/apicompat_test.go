package apicompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestOpenAIModelsAndDeduplication(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"gpt-5","owned_by":"openai"},{"id":"gpt-5","owned_by":"openai"},{"id":"deepseek-r1","owned_by":"deepseek"}]}`)
	}))
	defer srv.Close()

	c := New()
	// Verify both base URL and /v1-suffixed base URL resolve cleanly without /v1/v1.
	for _, site := range []string{srv.URL, srv.URL + "/v1"} {
		res, err := c.GetModelPlaza(context.Background(), &connector.Channel{SiteURL: site}, &connector.AuthSession{
			APIKey:   "sk-test",
			Protocol: ProtocolOpenAI,
		})
		if err != nil {
			t.Fatalf("site %s failed: %v", site, err)
		}
		if !res.Complete || res.Models != 2 || res.Items[0].Name != "gpt-5" || res.Items[1].Name != "deepseek-r1" {
			t.Fatalf("unexpected openai result: %+v", res)
		}
	}
}

func TestAnthropicPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "anth-key" || r.Header.Get("anthropic-version") == "" {
			http.Error(w, "forbidden", http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("after_id") == "" {
			_, _ = io.WriteString(w, `{"data":[{"id":"claude-sonnet-4","display_name":"Claude Sonnet 4"}],"has_more":true,"last_id":"claude-sonnet-4"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-opus-4","display_name":"Claude Opus 4"}],"has_more":false,"last_id":"claude-opus-4"}`)
	}))
	defer srv.Close()

	c := New()
	res, err := c.GetModelPlaza(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		APIKey:   "anth-key",
		Protocol: ProtocolAnthropic,
	})
	if err != nil {
		t.Fatalf("anthropic failed: %v", err)
	}
	if res.Models != 2 || res.Items[0].Vendor != "Anthropic" || res.Items[1].Name != "claude-opus-4" {
		t.Fatalf("unexpected anthropic result: %+v", res)
	}
}

func TestGeminiPaginationAndAutoDetect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "gem-key" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = io.WriteString(w, `{"models":[{"name":"models/gemini-2.5-pro","displayName":"Gemini 2.5 Pro"}],"nextPageToken":"p2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"models":[{"name":"models/gemini-2.5-flash","displayName":"Gemini 2.5 Flash"}]}`)
	}))
	defer srv.Close()

	c := New()
	res, err := c.GetModelPlaza(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		APIKey:   "gem-key",
		Protocol: ProtocolAuto,
	})
	if err != nil {
		t.Fatalf("auto-detect gemini failed: %v", err)
	}
	if res.Models != 2 || res.Items[0].Name != "gemini-2.5-pro" || res.Items[0].Vendor != "Google" || res.Items[1].Name != "gemini-2.5-flash" {
		t.Fatalf("unexpected gemini result: %+v", res)
	}
}

func TestCustomJSONBalanceProbeAndMultiplier(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"demo-model"}]}`)
		case "/houduan/user/wallet":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if r.Header.Get("X-Token") != "tok-123" || r.Header.Get("Cookie") != "sid=abc" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["scope"] != "api" {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"data":{"钱包":{"余额":"¥72.00"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New()
	mult := 7.2
	ch := &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplier:     &mult,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}

	// Without custom balance path -> ErrUnsupported.
	if _, err := c.GetBalance(context.Background(), ch, &connector.AuthSession{APIKey: "sk-1"}); !connector.IsUnsupportedError(err) {
		t.Fatalf("expected ErrUnsupported when balance path empty, got %v", err)
	}

	// With custom POST JSON balance probe + Chinese key path + currency symbol + multiplier.
	sess := &connector.AuthSession{
		APIKey:            "sk-1",
		Protocol:          ProtocolOpenAI,
		BalancePath:       "/houduan/user/wallet",
		BalanceMethod:     "POST",
		BalanceJSONPath:   "$.data.钱包.余额",
		BalanceAuthHeader: "X-Token: tok-123",
		BalanceCookie:     "sid=abc",
		BalanceBody:       `{"scope":"api"}`,
	}
	if err := c.CheckAuth(context.Background(), ch, sess); err != nil {
		t.Fatalf("CheckAuth with custom balance failed: %v", err)
	}
	bal, err := c.GetBalance(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("GetBalance failed: %v", err)
	}
	if bal.Balance != 10 {
		t.Fatalf("expected balance 10 (72 / 7.2), got %v", bal.Balance)
	}
}

func TestRejectHTMLPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><html><body>Login</body></html>")
	}))
	defer srv.Close()

	c := New()
	_, err := c.GetModelPlaza(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		APIKey:   "sk-1",
		Protocol: ProtocolOpenAI,
	})
	if err == nil || !strings.Contains(err.Error(), "网页") {
		t.Fatalf("expected HTML rejection error, got %v", err)
	}
}
