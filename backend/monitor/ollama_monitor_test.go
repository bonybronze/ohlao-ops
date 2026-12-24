package monitor

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bejix/upstream-ops/backend/channel"
	_ "github.com/bejix/upstream-ops/backend/connector/ollama"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestRefreshBalanceOllamaPersistsDetailAndSkipsUnsupportedCosts(t *testing.T) {
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret-key-for-ollama-monitor")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/balance" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"included":{"balance_usd":60.0,"allowance_usd":100.0},"purchased":{"balance_usd":15.5}}`))
	}))
	defer srv.Close()

	ch := &storage.Channel{
		Name:           "ollama-prod",
		Type:           storage.ChannelTypeOllama,
		SiteURL:        srv.URL,
		CredentialMode: storage.CredentialModeToken,
		PasswordCipher: mustEncrypt(t, cipher, `{"api_key":"ol_live_123"}`),
		MonitorEnabled: true,
		LastError:      "previous transient error",
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1})
	svc := NewService(channels, nil, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshBalance(context.Background(), ch); err != nil {
		t.Fatalf("RefreshBalance ollama: %v", err)
	}
	stored, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if stored.LastBalance == nil || *stored.LastBalance != 75.5 {
		t.Fatalf("LastBalance = %v, want 75.5", stored.LastBalance)
	}
	if !strings.Contains(stored.LastBalanceDetail, `"included_usd":60`) || !strings.Contains(stored.LastBalanceDetail, `"purchased_usd":15.5`) {
		t.Fatalf("unexpected LastBalanceDetail: %q", stored.LastBalanceDetail)
	}
	if stored.TodayCost != nil || stored.TotalCost != nil {
		t.Fatalf("Ollama unsupported costs must remain nil (not 0), got today=%v total=%v", stored.TodayCost, stored.TotalCost)
	}
	if stored.LastError != "" {
		t.Fatalf("expected LastError cleared after Ollama sync, got %q", stored.LastError)
	}
	var costSnapCount int64
	if err := db.Model(&storage.CostSnapshot{}).Count(&costSnapCount).Error; err != nil {
		t.Fatal(err)
	}
	if costSnapCount != 0 {
		t.Fatalf("expected 0 cost snapshots written for Ollama, got %d", costSnapCount)
	}
}

// Regression for issue #49: on a cold start (no recently-verified credential)
// CheckAuth already fetched /api/balance once. RefreshBalance must reuse that
// result instead of querying again, so a rate limit on the second request
// cannot discard the first success.
func TestRefreshBalanceOllamaColdStartReusesCheckAuthBalance(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rateLimit bool // only the first /api/balance request succeeds
	}{
		{name: "all requests succeed", rateLimit: false},
		{name: "rate limited after first success", rateLimit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			cipher, err := crypto.NewCipher("test-secret-key-for-ollama-monitor")
			if err != nil {
				t.Fatalf("cipher: %v", err)
			}
			channels := storage.NewChannels(db)
			authSessions := storage.NewAuthSessions(db)
			captchas := storage.NewCaptchas(db)
			rates := storage.NewRates(db)
			monitorLogs := storage.NewMonitorLogs(db)
			notifies := storage.NewNotifications(db)

			var balanceRequests atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/balance" {
					http.NotFound(w, r)
					return
				}
				n := balanceRequests.Add(1)
				if tc.rateLimit && n > 1 {
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"included":{"balance_usd":60.0,"allowance_usd":100.0},"purchased":{"balance_usd":15.5}}`))
			}))
			defer srv.Close()

			ch := &storage.Channel{
				Name:           "ollama-cold-start",
				Type:           storage.ChannelTypeOllama,
				SiteURL:        srv.URL,
				CredentialMode: storage.CredentialModeToken,
				PasswordCipher: mustEncrypt(t, cipher, `{"api_key":"ol_live_123"}`),
				MonitorEnabled: true,
			}
			if err := channels.Create(ch); err != nil {
				t.Fatalf("create channel: %v", err)
			}

			channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
			dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1})
			svc := NewService(channels, nil, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

			if err := svc.RefreshBalance(context.Background(), ch); err != nil {
				t.Fatalf("RefreshBalance ollama cold start: %v", err)
			}
			if got := balanceRequests.Load(); got != 1 {
				t.Fatalf("/api/balance requests = %d, want exactly 1 (reuse CheckAuth result)", got)
			}
			stored, err := channels.FindByID(ch.ID)
			if err != nil {
				t.Fatalf("FindByID: %v", err)
			}
			if stored.LastBalance == nil || *stored.LastBalance != 75.5 {
				t.Fatalf("LastBalance = %v, want 75.5", stored.LastBalance)
			}
			if !strings.Contains(stored.LastBalanceDetail, `"included_usd":60`) || !strings.Contains(stored.LastBalanceDetail, `"purchased_usd":15.5`) {
				t.Fatalf("unexpected LastBalanceDetail: %q", stored.LastBalanceDetail)
			}
		})
	}
}
