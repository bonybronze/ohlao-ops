package monitor

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestDailyCollectionRetainsPagesRetriesAndDetectsDeletedHistory(t *testing.T) {
	db := openTestDB(t)
	rates := storage.NewRates(db)
	channels := storage.NewChannels(db)
	cipher, err := crypto.NewCipher("collection-test")
	if err != nil {
		t.Fatal(err)
	}
	var phase atomic.Int32
	var disabledCalls atomic.Int32
	var usagePageCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/disabled/api/v1/auth/me" {
			disabledCalls.Add(1)
		}
		switch r.URL.Path {
		case "/api/v1/auth/me":
			fmt.Fprint(w, `{"code":0,"data":{"balance":50}}`)
		case "/api/v1/usage/stats":
			switch phase.Load() {
			case 0:
				http.Error(w, "stats temporarily unavailable", http.StatusBadGateway)
			case 5:
				fmt.Fprint(w, `{"code":0,"data":{"total_actual_cost":2,"total_requests":1}}`)
			case 4:
				http.Error(w, "rate limited", http.StatusTooManyRequests)
			case 2:
				fmt.Fprint(w, `{"code":0,"data":{"total_actual_cost":6,"total_requests":3}}`)
			case 3:
				fmt.Fprint(w, `{"code":0,"data":{"total_actual_cost":0,"total_requests":0}}`)
			default:
				fmt.Fprint(w, `{"code":0,"data":{"total_actual_cost":3,"total_requests":2}}`)
			}
		case "/api/v1/usage":
			usagePageCalls.Add(1)
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":901,"api_key_id":1,"created_at":"2026-07-19T10:00:00+08:00","actual_cost":1}],"pages":2,"total":2}}`)
			} else {
				http.Error(w, "page two unavailable", http.StatusBadGateway)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	multiplier := 2.0
	active := storage.Channel{Name: "active", Type: storage.ChannelTypeSub2API, SiteURL: upstream.URL, MonitorEnabled: true, CredentialMode: storage.CredentialModeToken, PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"test-token"}`), RechargeMultiplier: &multiplier}
	if err := channels.Create(&active); err != nil {
		t.Fatal(err)
	}
	disabled := active
	disabled.ID, disabled.Name, disabled.SiteURL = 0, "disabled", upstream.URL+"/disabled"
	if err := channels.Create(&disabled); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&disabled).Update("monitor_enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	channelSvc := channel.NewService(channels, storage.NewAuthSessions(db), storage.NewCaptchas(db), rates, storage.NewMonitorLogs(db), cipher)
	svc := NewService(channels, nil, rates, nil, channelSvc, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.ConfigureConcurrency(2)
	boundary := time.Date(2026, 7, 20, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))

	// Phase 0: stats 502 falls back to paged capture and retains page 1 on page 2 failure.
	phase.Store(0)
	if err := svc.CaptureDailyReconciliation(context.Background(), boundary); err == nil {
		t.Fatal("phase 0: expected error when both stats and page 2 fail")
	}
	if usagePageCalls.Load() == 0 {
		t.Fatal("phase 0: expected paged fallback when stats returns 502")
	}

	// Phase 1 & 2: stats succeeds -> writes converted daily cost WITHOUT calling /api/v1/usage.
	usagePageCalls.Store(0)
	for _, tc := range []struct {
		phase         int32
		wantDailyCost float64
	}{
		{1, 1.5},
		{2, 3.0},
	} {
		phase.Store(tc.phase)
		if err := svc.CaptureDailyReconciliation(context.Background(), boundary); err != nil {
			t.Fatalf("phase %d: unexpected error=%v", tc.phase, err)
		}
		var daily storage.ChannelCostDaily
		if err := db.Where("channel_id = ? AND cost_date = ?", active.ID, "2026-07-19").First(&daily).Error; err != nil {
			t.Fatal(err)
		}
		if daily.Cost != tc.wantDailyCost {
			t.Fatalf("phase %d: daily cost = %v, want %v", tc.phase, daily.Cost, tc.wantDailyCost)
		}
	}
	if usagePageCalls.Load() != 0 {
		t.Fatalf("expected 0 paged /api/v1/usage calls when /api/v1/usage/stats succeeds, got %d", usagePageCalls.Load())
	}

	// Phase 3: upstream suddenly returns zero after non-zero capture -> rejected and local cost preserved.
	phase.Store(3)
	if err := svc.CaptureDailyReconciliation(context.Background(), boundary); err == nil {
		t.Fatal("phase 3: expected error when upstream deletes history to zero")
	}
	var preserved storage.ChannelCostDaily
	if err := db.Where("channel_id = ? AND cost_date = ?", active.ID, "2026-07-19").First(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved.Cost != 3.0 {
		t.Fatalf("phase 3: local daily cost was overwritten: %+v", preserved)
	}

	// Phase 4: stats returns 429 -> must NOT fall back to hammering /api/v1/usage and must preserve daily cost.
	for _, sample := range []storage.CostSnapshot{
		{ChannelID: active.ID, SampledAt: boundary.Add(-24*time.Hour + time.Minute), TodayCost: 0.1},
		{ChannelID: active.ID, SampledAt: boundary.Add(-15 * time.Minute), TodayCost: 2.4829},
	} {
		if err := rates.AppendCost(&sample); err != nil {
			t.Fatal(err)
		}
	}
	phase.Store(4)
	ctx429, cancel429 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel429()
	if err := svc.CaptureDailyReconciliation(ctx429, boundary); err == nil {
		t.Fatal("phase 4: expected error on HTTP 429")
	}
	if usagePageCalls.Load() != 0 {
		t.Fatalf("phase 4: must not fall back to paged /api/v1/usage on 429, got %d calls", usagePageCalls.Load())
	}
	if err := db.Where("channel_id = ? AND cost_date = ?", active.ID, "2026-07-19").First(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved.Cost != 3.0 {
		t.Fatalf("phase 4: local daily cost was overwritten: %+v", preserved)
	}
	if disabledCalls.Load() != 0 {
		t.Fatalf("disabled channel was contacted %d times", disabledCalls.Load())
	}

	// Phase 5: upstream truncates historical logs (cost drops from 3.0 to 1.0) -> rejected and local cost preserved.
	phase.Store(5)
	if err := svc.CaptureDailyReconciliation(context.Background(), boundary); err == nil {
		t.Fatal("phase 5: expected error when upstream truncates historical cost")
	}
	if err := db.Where("channel_id = ? AND cost_date = ?", active.ID, "2026-07-19").First(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved.Cost != 3.0 {
		t.Fatalf("phase 5: truncated upstream cost overwrote local daily cost: %+v", preserved)
	}
}
