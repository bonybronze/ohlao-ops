package ollama

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestOllamaGetBalanceModernAndLegacy(t *testing.T) {
	t.Run("modern included and purchased USD", func(t *testing.T) {
		var gotAuth, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"included": {
					"balance_usd": 72.5,
					"allowance_usd": 100.0,
					"period": {"from": "2026-12-01T00:00:00Z", "until": "2027-01-01T00:00:00Z"}
				},
				"purchased": {"balance_usd": 25.0}
			}`))
		}))
		defer srv.Close()

		c := New()
		ch := &connector.Channel{SiteURL: srv.URL + "/api"}
		res, err := c.GetBalance(context.Background(), ch, &connector.AuthSession{APIKey: "ol_test_key"})
		if err != nil {
			t.Fatalf("GetBalance: %v", err)
		}
		if gotPath != "/api/balance" {
			t.Fatalf("path = %q, want /api/balance", gotPath)
		}
		if gotAuth != "Bearer ol_test_key" {
			t.Fatalf("Authorization = %q, want Bearer ol_test_key", gotAuth)
		}
		if res.Balance != 97.5 {
			t.Fatalf("Balance = %v, want 97.5", res.Balance)
		}
		if res.TotalRecharged != nil {
			t.Fatalf("TotalRecharged = %v, want nil (plan reset must never be treated as recharge)", *res.TotalRecharged)
		}
		if res.Detail == nil || res.Detail.IncludedUSD == nil || *res.Detail.IncludedUSD != 72.5 ||
			res.Detail.AllowanceUSD == nil || *res.Detail.AllowanceUSD != 100.0 ||
			res.Detail.PurchasedUSD == nil || *res.Detail.PurchasedUSD != 25.0 {
			t.Fatalf("unexpected Detail: %+v", res.Detail)
		}
	})

	t.Run("legacy percentage quotas with purchased USD", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"included": {
					"session": {"remaining_percent": 75, "resets_at": "2026-12-20T08:00:00Z"},
					"weekly": {"remaining_percent": 40, "resets_at": "2026-12-25T00:00:00Z"}
				},
				"purchased": {"balance_usd": 18.25}
			}`))
		}))
		defer srv.Close()

		c := New()
		res, err := c.GetBalance(context.Background(), &connector.Channel{SiteURL: srv.URL + "/v1"}, &connector.AuthSession{APIKey: "ol_legacy"})
		if err != nil {
			t.Fatalf("GetBalance legacy: %v", err)
		}
		if res.Balance != 18.25 {
			t.Fatalf("Balance = %v, want 18.25", res.Balance)
		}
		if res.Detail == nil || res.Detail.SessionRemainingPct == nil || *res.Detail.SessionRemainingPct != 75 ||
			res.Detail.WeeklyRemainingPct == nil || *res.Detail.WeeklyRemainingPct != 40 {
			t.Fatalf("unexpected legacy Detail: %+v", res.Detail)
		}
	})

	t.Run("429 propagates Retry-After and GetCosts returns ErrUnsupported", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
		}))
		defer srv.Close()

		c := New()
		_, err := c.GetBalance(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{APIKey: "ol_rl"})
		if err == nil {
			t.Fatal("expected 429 error")
		}
		if ra := connector.RetryAfterDuration(err); ra != 120*time.Second {
			t.Fatalf("RetryAfterDuration = %v, want 120s", ra)
		}
		if _, costErr := c.GetCosts(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{APIKey: "ol_rl"}); !errors.Is(costErr, connector.ErrUnsupported) {
			t.Fatalf("GetCosts err = %v, want ErrUnsupported", costErr)
		}
	})
}
