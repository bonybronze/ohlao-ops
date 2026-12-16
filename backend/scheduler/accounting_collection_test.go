package scheduler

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
	"github.com/bejix/upstream-ops/backend/config"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/robfig/cron/v3"
)

func TestDailyAccountingRegistersOnlyShanghaiFreezeCron(t *testing.T) {
	loc := loadSchedulerLocation()
	s := &Scheduler{
		cfg:             config.SchedulerConfig{DailyAccountingCron: "0 1 0 * * *", DailyReconcileCron: "0 1 3 * * *"},
		cron:            cron.New(cron.WithSeconds(), cron.WithLocation(loc)),
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		dailyAccounting: func(context.Context, time.Time, error) error { return nil },
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.cron.Stop()
	entries := s.cron.Entries()
	if len(entries) != 1 {
		t.Fatalf("expected only freeze cron, got %d jobs", len(entries))
	}
	now := time.Date(2026, 12, 13, 16, 0, 42, 0, time.UTC)
	next := entries[0].Schedule.Next(now.In(loc))
	if next.Format(time.RFC3339) != "2026-12-14T00:01:00+08:00" {
		t.Fatalf("unexpected freeze time %s", next.Format(time.RFC3339))
	}
}

func TestDailyAccountingRunsAfterDurableCollectionAndReceivesFailure(t *testing.T) {
	db := openTestDB(t)
	rates, channels := storage.NewRates(db), storage.NewChannels(db)
	cipher, err := crypto.NewCipher("scheduler-test")
	if err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	day := time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	var failPage atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			fmt.Fprint(w, `{"code":0,"data":{"balance":50}}`)
		case "/api/v1/usage/dashboard/stats":
			fmt.Fprint(w, `{"code":0,"data":{"today_actual_cost":0,"total_actual_cost":5}}`)
		case "/api/v1/payment/orders/my":
			fmt.Fprint(w, `{"code":0,"data":{"items":[],"total":0}}`)
		case "/api/v1/usage/stats":
			if failPage.Load() {
				http.Error(w, "unavailable", http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"total_actual_cost":5,"total_requests":1}}`)
		case "/api/v1/usage":
			if failPage.Load() {
				http.Error(w, "unavailable", http.StatusBadGateway)
				return
			}
			fmt.Fprintf(w, `{"code":0,"data":{"items":[{"id":1,"api_key_id":1,"created_at":"%sT12:00:00+08:00","actual_cost":5}],"pages":1,"total":1}}`, day)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	password, err := cipher.Encrypt(`{"access_token":"test"}`)
	if err != nil {
		t.Fatal(err)
	}
	multiplier := 1.0
	ch := storage.Channel{Name: "upstream", Type: storage.ChannelTypeSub2API, SiteURL: upstream.URL, MonitorEnabled: true, RechargeMultiplier: &multiplier, CredentialMode: storage.CredentialModeToken, PasswordCipher: password}
	if err := channels.Create(&ch); err != nil {
		t.Fatal(err)
	}
	logs := storage.NewMonitorLogs(db)
	channelSvc := channel.NewService(channels, storage.NewAuthSessions(db), storage.NewCaptchas(db), rates, logs, cipher)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dispatcher := notify.NewDispatcher(storage.NewNotifications(db), cipher, log, notify.Policy{SendMaxAttempts: 1})
	svc := monitor.NewService(channels, nil, rates, logs, channelSvc, dispatcher, log)
	s := &Scheduler{monitor: svc, rates: rates, log: log}
	calls := 0
	s.ConfigureDailyAccounting(func(ctx context.Context, date time.Time, collectionErr error) error {
		calls++
		daily, err := rates.FindChannelCostDaily(ch.ID, day)
		if err != nil || daily == nil || daily.Cost != 5 || date.Format("2006-01-02") != day {
			t.Fatalf("closed before saved collection: %+v %v", daily, err)
		}
		if (collectionErr != nil) != failPage.Load() {
			t.Fatalf("collection failure not propagated: %v", collectionErr)
		}
		return nil
	})
	s.runBalance()
	if calls != 0 {
		t.Fatal("balance scan started daily accounting")
	}
	s.runDailyAccounting()
	failPage.Store(true)
	s.runDailyAccounting()
	if err := db.Create(&storage.OHLaoDailyAccountingRawSnapshot{BusinessDate: day, CollectionStatus: "partial"}).Error; err != nil {
		t.Fatal(err)
	}
	s.runDailyAccounting()
	if calls != 2 {
		t.Fatalf("closure calls = %d", calls)
	}
}
