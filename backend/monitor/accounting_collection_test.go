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
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/disabled/api/v1/auth/me" {
			disabledCalls.Add(1)
		}
		switch r.URL.Path {
		case "/api/v1/auth/me":
			fmt.Fprint(w, `{"code":0,"data":{"balance":50}}`)
		case "/api/v1/usage/stats":
			switch phase.Load() {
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
			if phase.Load() == 3 {
				fmt.Fprint(w, `{"code":0,"data":{"items":[],"pages":1,"total":0}}`)
			} else if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":901,"api_key_id":1,"created_at":"2026-07-19T10:00:00+08:00","actual_cost":1}],"pages":2,"total":2}}`)
			} else if phase.Load() == 0 {
				http.Error(w, "page two unavailable", http.StatusBadGateway)
			} else if phase.Load() == 2 {
				fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":902,"api_key_id":1,"created_at":"2026-07-19T11:00:00+08:00","actual_cost":2},{"id":903,"api_key_id":1,"created_at":"2026-07-19T12:00:00+08:00","actual_cost":3}],"pages":2,"total":3}}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":902,"api_key_id":1,"created_at":"2026-07-19T11:00:00+08:00","actual_cost":2}],"pages":2,"total":2}}`)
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
	for _, tc := range []struct {
		phase      int32
		wantError  bool
		count      int64
		walletCost float64
	}{
		{0, true, 1, 1}, {1, false, 2, 3}, {1, false, 2, 3}, {2, false, 3, 6}, {3, true, 3, 6}, {4, true, 3, 6},
	} {
		if tc.phase == 4 {
			for _, sample := range []storage.CostSnapshot{
				{ChannelID: active.ID, SampledAt: boundary.Add(-24*time.Hour + time.Minute), TodayCost: 0.1},
				{ChannelID: active.ID, SampledAt: boundary.Add(-15 * time.Minute), TodayCost: 2.4829},
			} {
				if err := rates.AppendCost(&sample); err != nil {
					t.Fatal(err)
				}
			}
		}
		phase.Store(tc.phase)
		err := svc.CaptureDailyReconciliation(context.Background(), boundary)
		if (err != nil) != tc.wantError {
			t.Fatalf("phase %d: error=%v", tc.phase, err)
		}
		capture, err := rates.FindChannelUsageCapture(active.ID, "2026-07-19")
		if err != nil || capture == nil || capture.RecordCount != tc.count || capture.Cost != tc.walletCost {
			t.Fatalf("phase %d: retained capture=%+v err=%v", tc.phase, capture, err)
		}
		if tc.phase > 0 {
			var daily storage.ChannelCostDaily
			if err := db.Where("channel_id = ? AND cost_date = ?", active.ID, "2026-07-19").First(&daily).Error; err != nil {
				t.Fatal(err)
			}
			if daily.Cost != tc.walletCost/2 {
				t.Fatalf("cash cost lost recharge conversion: %+v", daily)
			}
		}
	}
	if disabledCalls.Load() != 0 {
		t.Fatalf("disabled channel was contacted %d times", disabledCalls.Load())
	}
}
