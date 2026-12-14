package monitor

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "monitor-test.db"),
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestDailyReconciliationPersistsSnapshotCostOverEmptyUsageCapture(t *testing.T) {
	db := openTestDB(t)
	rates := storage.NewRates(db)
	channelID := uint(6)
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 7, 19, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	if err := db.Create(&storage.ChannelUsageCapture{
		ChannelID:   channelID,
		CostDate:    "2026-07-19",
		RecordCount: 0,
		Cost:        0,
		CapturedAt:  end,
	}).Error; err != nil {
		t.Fatalf("create empty capture: %v", err)
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: channelID,
		CostDate:  "2026-07-19",
		Cost:      0,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  end,
	}).Error; err != nil {
		t.Fatalf("create empty daily cost: %v", err)
	}
	snapshots := []storage.CostSnapshot{
		{ChannelID: channelID, TodayCost: 18, SampledAt: start.Add(-15 * time.Minute)},
		{ChannelID: channelID, TodayCost: 0.5, SampledAt: start.Add(15 * time.Minute)},
		{ChannelID: channelID, TodayCost: 20, SampledAt: start.Add(12 * time.Hour)},
		{ChannelID: channelID, TodayCost: 0, SampledAt: start.Add(13 * time.Hour)},
		{ChannelID: channelID, TodayCost: 6.8312, SampledAt: start.Add(23*time.Hour + 45*time.Minute)},
	}
	if err := db.Create(&snapshots).Error; err != nil {
		t.Fatalf("create cost snapshots: %v", err)
	}

	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/me" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"balance":50}}`))
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer apiSrv.Close()
	channels := storage.NewChannels(db)
	channelSvc := channel.NewService(channels, storage.NewAuthSessions(db), storage.NewCaptchas(db), rates, storage.NewMonitorLogs(db), cipher)
	svc := NewService(channels, nil, rates, nil, channelSvc, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.captureDailyReconciliation(context.Background(), &storage.Channel{
		ID: channelID, Type: storage.ChannelTypeSub2API, SiteURL: apiSrv.URL,
		CredentialMode: storage.CredentialModeToken,
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"isolated-test-token"}`),
	}, "2026-07-19"); err == nil {
		t.Fatal("missing upstream records must remain retryable, even with a retained counter-derived cost")
	}

	var row storage.ChannelCostDaily
	if err := db.Where("channel_id = ? AND cost_date = ?", channelID, "2026-07-19").First(&row).Error; err != nil {
		t.Fatalf("load daily cost: %v", err)
	}
	if row.Cost < 26.8311999 || row.Cost > 26.8312001 || row.Source != storage.ChannelCostSourceBalanceReconciled {
		t.Fatalf("daily cost = %+v", row)
	}
}

func TestRefreshBalancePersistsCostFailureAndClearsItAfterRetry(t *testing.T) {
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var failCost atomic.Bool
	failCost.Store(true)
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			if failCost.Load() {
				http.Error(w, "temporary failure", http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"today_actual_cost":1.25,"total_actual_cost":9.5}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:           "cost-retry",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1})
	svc := NewService(channels, nil, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshBalance(context.Background(), ch); err == nil {
		t.Fatal("first refresh must fail when cost collection fails")
	}
	stored, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("load failed channel: %v", err)
	}
	if stored.LastError == "" {
		t.Fatal("cost collection failure must be persisted on the channel")
	}

	failCost.Store(false)
	if err := svc.RefreshBalance(context.Background(), ch); err != nil {
		t.Fatalf("retry refresh: %v", err)
	}
	stored, err = channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("load retried channel: %v", err)
	}
	if stored.LastError != "" {
		t.Fatalf("successful retry must clear last_error, got %q", stored.LastError)
	}
	var costCount int64
	if err := db.Model(&storage.CostSnapshot{}).Where("channel_id = ?", ch.ID).Count(&costCount).Error; err != nil {
		t.Fatalf("count cost snapshots: %v", err)
	}
	if costCount != 1 {
		t.Fatalf("cost snapshots = %d, want 1", costCount)
	}
}

func TestRefreshBalancePreservesTotalCostWhenUsageStatsFallbackIsUsed(t *testing.T) {
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			http.NotFound(w, r)
		case "/api/v1/usage/stats":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"total_actual_cost":1.25,"total_requests":10}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	todayCost := 9.25
	totalCost := 123.5
	ch := &storage.Channel{
		Name:           "usage-stats-fallback",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
		TodayCost:      &todayCost,
		TotalCost:      &totalCost,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1})
	svc := NewService(channels, nil, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.RefreshBalance(context.Background(), ch); err != nil {
		t.Fatalf("refresh balance: %v", err)
	}

	stored, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if stored.TodayCost == nil || *stored.TodayCost != 1.25 {
		t.Fatalf("today cost = %v", stored.TodayCost)
	}
	if stored.TotalCost == nil || *stored.TotalCost != totalCost {
		t.Fatalf("total cost = %v, want %.4f", stored.TotalCost, totalCost)
	}
}

func TestBalanceRiskMessageDistinguishesLowAndExhausted(t *testing.T) {
	channel := &storage.Channel{ID: 7, Name: "paid-upstream", BalanceThreshold: 10}

	low, ok := balanceRiskMessage(channel, 4.5)
	if !ok || low.Subject != "paid-upstream 余额不足" || !strings.Contains(low.Body, "提醒阈值：10.0000") {
		t.Fatalf("low balance message = %#v, ok = %v", low, ok)
	}

	exhausted, ok := balanceRiskMessage(&storage.Channel{ID: 8, Name: "no-threshold"}, 0)
	if !ok || exhausted.Subject != "no-threshold 可用余额已耗尽" {
		t.Fatalf("exhausted message = %#v, ok = %v", exhausted, ok)
	}

	if _, ok := balanceRiskMessage(channel, 10); ok {
		t.Fatal("balance at threshold must not alert")
	}
}

func TestBalanceAlertStateTransitions(t *testing.T) {
	channel := &storage.Channel{ID: 7, Name: "upstream", BalanceThreshold: 10}
	if got := balanceAlertStateFor(channel, 25); got != "ok" {
		t.Fatalf("balance 25 state = %q, want ok", got)
	}
	if got := balanceAlertStateFor(channel, 5); got != "low" {
		t.Fatalf("balance 5 state = %q, want low", got)
	}
	if got := balanceAlertStateFor(channel, 0); got != "exhausted" {
		t.Fatalf("balance 0 state = %q, want exhausted", got)
	}

	transitions := []struct {
		from, to string
		want     bool
	}{
		{"ok", "low", true},
		{"low", "low", false},
		{"low", "exhausted", true},
		{"exhausted", "low", false},
		{"low", "ok", true},
		{"exhausted", "ok", true},
		{"ok", "ok", false},
	}
	for _, tc := range transitions {
		if got := balanceTransitionNeedsNotify(tc.from, tc.to); got != tc.want {
			t.Fatalf("transition %s->%s notify = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestRefreshRatesSyncAnnouncementsAndNotify(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		var body struct {
			Event string `json:"event"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode webhook: %v", err)
		}
		if body.Event != string(storage.EventAnnouncement) {
			t.Fatalf("webhook event = %q, want announcement", body.Event)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	var statusCalls atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			call := statusCalls.Add(1)
			id := 1
			title := "公告一"
			content := "首次公告"
			if call >= 2 {
				id = 2
				title = "公告二"
				content = "新增公告"
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000,"announcements":[{"id":` +
				jsonNumber(id) + `,"title":"` + title + `","content":"` + content + `","type":"warning","publishDate":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:04:05Z"}]}}`))
		case "/api/user/self":
			if got := r.Header.Get("Cookie"); got != "session=1" {
				t.Fatalf("cookie = %q", got)
			}
			if got := r.Header.Get("New-Api-User"); got != "7" {
				t.Fatalf("New-Api-User = %q", got)
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000,"used_quota":500000}}`))
		case "/api/user/self/groups":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1,"desc":"default"}}}`))
		case "/api/notice":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":""}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:           "demo",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"cookie":"session=1","user_id":"7"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		SendMaxAttempts: 1,
	})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if got := webhookHits.Load(); got != 0 {
		t.Fatalf("first refresh webhook hits = %d, want 0", got)
	}

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if got := webhookHits.Load(); got != 1 {
		t.Fatalf("second refresh webhook hits = %d, want 1", got)
	}

	logs, err := notifies.ListLogs(10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	if len(logs) != 1 || logs[0].Event != storage.EventAnnouncement || !logs[0].Success {
		t.Fatalf("logs = %#v", logs)
	}
}

func TestRefreshRatesSkipsAnnouncementsWhenIgnored(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	var statusCalls atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			statusCalls.Add(1)
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000,"announcements":[{"id":1,"title":"公告一","content":"首次公告","type":"warning","publishDate":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:04:05Z"}]}}`))
		case "/api/user/self":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000,"used_quota":500000}}`))
		case "/api/user/self/groups":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1,"desc":"default"}}}`))
		case "/api/notice":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":""}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:                "demo",
		Type:                storage.ChannelTypeNewAPI,
		SiteURL:             apiSrv.URL,
		Username:            "u",
		PasswordCipher:      mustEncrypt(t, cipher, `{"cookie":"session=1","user_id":"7"}`),
		CredentialMode:      storage.CredentialModeToken,
		MonitorEnabled:      true,
		IgnoreAnnouncements: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{SendMaxAttempts: 1})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	list, total, err := announcements.ListPage(1, 10)
	if err != nil {
		t.Fatalf("list announcements: %v", err)
	}
	if total != 0 || len(list) != 0 {
		t.Fatalf("announcements should be skipped: total=%d list=%#v", total, list)
	}
	if got := statusCalls.Load(); got != 0 {
		t.Fatalf("status calls = %d, want 0", got)
	}
	logs, err := notifies.ListLogs(10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("notification logs = %#v", logs)
	}
}

func TestRefreshRatesEmitsRateAddedAndRemoved(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	var call atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"today_actual_cost":1,"total_actual_cost":2}}`))
		case "/api/v1/groups/available":
			n := call.Add(1)
			if n == 1 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
					{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0},
					{"id":2,"name":"beta","description":"b","rate_multiplier":2.0}
				]}`))
				return
			}
			if n == 2 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
				{"id":1,"name":"alpha-renamed","description":"a","rate_multiplier":1.0},
				{"id":2,"name":"beta","description":"b","rate_multiplier":2.0},
				{"id":3,"name":"gamma","description":"c","rate_multiplier":3.0}
			]}`))
				return
			}
			if n == 3 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
				{"id":2,"name":"beta","description":"b","rate_multiplier":2.0},
				{"id":3,"name":"gamma","description":"c","rate_multiplier":3.0}
			]}`))
				return
			}
			if n == 4 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[]}`))
		case "/api/v1/groups/rates":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{}}`))
		case "/api/v1/announcements":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:                "sub",
		Type:                storage.ChannelTypeSub2API,
		SiteURL:             apiSrv.URL,
		Username:            "u",
		PasswordCipher:      mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode:      storage.CredentialModeToken,
		MonitorEnabled:      true,
		SubscriptionEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		BatchRateChanges: true,
		SendMaxAttempts:  1,
	})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	logs, err := notifies.ListLogs(10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("first refresh logs = %#v", logs)
	}

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	logs, err = notifies.ListLogs(20)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	var structureChanged int
	for _, log := range logs {
		if log.Event == storage.EventRateStructureChanged {
			structureChanged++
			if !strings.Contains(log.Subject, "[分组变动通知]") ||
				!strings.Contains(log.Subject, "新增 1 / 改名 1 / 移除 0") ||
				!strings.Contains(log.Body, "gamma") ||
				!strings.Contains(log.Body, "alpha") ||
				!strings.Contains(log.Body, "alpha-renamed") ||
				strings.Contains(log.Body, "核对这些原名称是否存在") {
				t.Fatalf("unexpected structure change log = %#v", log)
			}
		}
	}
	if structureChanged != 1 {
		t.Fatalf("structureChanged=%d logs=%#v", structureChanged, logs)
	}
	list, err := rates.ListByChannel(ch.ID)
	if err != nil {
		t.Fatalf("list renamed rates: %v", err)
	}
	var renamedSnapshot *storage.RateSnapshot
	for i := range list {
		if list[i].ModelName == "alpha-renamed" {
			renamedSnapshot = &list[i]
		}
	}
	if renamedSnapshot == nil || renamedSnapshot.UpstreamGroupID != 1 {
		t.Fatalf("renamed rate snapshot = %#v", renamedSnapshot)
	}

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("third refresh: %v", err)
	}
	logs, err = notifies.ListLogs(20)
	if err != nil {
		t.Fatalf("list removal logs: %v", err)
	}
	var sawTrueRemoval bool
	for _, log := range logs {
		if log.Event == storage.EventRateStructureChanged &&
			strings.Contains(log.Subject, "移除 1") && strings.Contains(log.Body, "alpha-renamed") {
			sawTrueRemoval = true
		}
	}
	if !sawTrueRemoval {
		t.Fatalf("stable-ID removal was not reported: %#v", logs)
	}
	if got := webhookHits.Load(); got != 2 {
		t.Fatalf("webhook hits = %d, want 2", got)
	}
	if err := svc.RefreshRates(context.Background(), ch); err == nil {
		t.Fatal("invalid upstream response must fail while preserving existing snapshots")
	}

	list, err = rates.ListByChannel(ch.ID)
	if err != nil {
		t.Fatalf("list rates: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("rate snapshots len = %d, want 2", len(list))
	}
	got := map[string]bool{}
	for _, item := range list {
		got[item.ModelName] = true
	}
	if !got["beta"] || !got["gamma"] || got["alpha"] {
		t.Fatalf("rate snapshots = %#v", got)
	}
	var latestLog storage.MonitorLog
	if err := db.Where("channel_id = ? AND job = ?", ch.ID, storage.MonitorJobRates).Order("id desc").First(&latestLog).Error; err != nil {
		t.Fatalf("load latest monitor log: %v", err)
	}
	if latestLog.Success || latestLog.ErrorMessage == "" {
		t.Fatalf("invalid response should be recorded as failure: %+v", latestLog)
	}
	for i := 0; i < 2; i++ {
		if err := svc.RefreshRates(context.Background(), ch); err != nil {
			t.Fatalf("complete empty group list: %v", err)
		}
		if list, err := rates.ListByChannel(ch.ID); err != nil || len(list) != 0 {
			t.Fatalf("expected no remaining groups: %+v %v", list, err)
		}
	}
	if logs, err := notifies.ListLogs(20); err != nil || len(logs) == 0 || !strings.Contains(logs[0].Subject, "移除 2") {
		t.Fatalf("final removals: %+v %v", logs, err)
	}
}

func TestRateIdentityAndLegacyRecovery(t *testing.T) {
	db := openTestDB(t)
	rates := storage.NewRates(db)
	now := time.Now()
	prev := []storage.RateSnapshot{{ChannelID: 7, UpstreamGroupID: 21, ModelName: "one", Ratio: 1}, {ChannelID: 7, UpstreamGroupID: 22, ModelName: "two", Ratio: 2}}
	if err := db.Create(&prev).Error; err != nil {
		t.Fatal(err)
	}
	keys := []storage.OHLaoUpstreamKeySnapshot{
		{ChannelID: 7, UpstreamKeyID: 10, KeyName: "A", UpstreamGroup: "one", UpstreamGroupID: 21, LastSeenAt: now},
		{ChannelID: 7, UpstreamKeyID: 11, KeyName: "B", UpstreamGroup: "two", UpstreamGroupID: 22, LastSeenAt: now},
		{ChannelID: 7, UpstreamKeyID: 12, KeyName: "C", UpstreamGroup: "gone", UpstreamGroupID: 23, LastSeenAt: now},
	}
	if err := db.Create(&keys).Error; err != nil {
		t.Fatal(err)
	}
	alerts := []storage.OHLaoAutopilotAction{
		{ChannelID: 7, Kind: "upstream_removed", Status: "pending", Title: "old", Summary: "在用密钥 A 绑定的上游分组已从渠道列表消失", CreatedAt: now.Add(-time.Hour)},
		{ChannelID: 7, Kind: "upstream_removed", Status: "pending", UpstreamGroupID: 23, UpstreamKeyID: 12},
		{ChannelID: 8, Kind: "upstream_removed", Status: "pending", UpstreamGroupID: 21},
		{ChannelID: 7, Kind: "upstream_removed", Status: "dismissed", UpstreamGroupID: 21},
	}
	if err := db.Create(&alerts).Error; err != nil {
		t.Fatal(err)
	}
	input := connector.RateCollection{Complete: true, Items: []connector.RateResult{{GroupID: 21, ModelName: "two", Ratio: 1}, {GroupID: 22, ModelName: "one", Ratio: 2}}}
	batch, changes, structure, err := planRateSync(7, prev, input, now)
	if err != nil || len(changes) != 0 || len(structure.Removed)+len(structure.Added) != 0 || len(structure.Renamed) != 2 {
		t.Fatalf("swap: %+v %v", structure, err)
	}
	if err := rates.SyncChannelRates(7, batch); err != nil {
		t.Fatal(err)
	}
	var got []storage.OHLaoUpstreamKeySnapshot
	if err := db.Order("id").Find(&got).Error; err != nil || got[0].UpstreamGroup != "two" || got[1].UpstreamGroup != "one" {
		t.Fatalf("keys: %+v %v", got, err)
	}
	var audit []storage.OHLaoAutopilotAction
	if err := db.Order("id").Find(&audit).Error; err != nil || audit[0].Status != "resolved" || !strings.Contains(audit[0].BeforeJSON, "old") || audit[1].Status != "pending" || audit[2].Status != "pending" || audit[3].Status != "dismissed" {
		t.Fatalf("recovery: %+v %v", audit, err)
	}
	input.Items[0].GroupID = 24
	current, err := rates.ListByChannel(7)
	if err != nil {
		t.Fatal(err)
	}
	batch, _, structure, err = planRateSync(7, current, input, now)
	if err != nil || len(structure.Removed) != 1 || structure.Removed[0].GroupID != 21 || len(structure.Added) != 1 || structure.Added[0].GroupID != 24 {
		t.Fatalf("name reuse: %+v %v", structure, err)
	}
	if err := rates.SyncChannelRates(7, batch); err != nil {
		t.Fatal(err)
	}
}

func TestNameOnlyRatesDoNotInventRemovals(t *testing.T) {
	prev := []storage.RateSnapshot{{ID: 1, ModelName: "old"}}
	for _, id := range []int64{0, 44} {
		input := connector.RateCollection{Complete: true, Items: []connector.RateResult{{ModelName: "new", GroupID: id}}}
		batch, _, structure, err := planRateSync(1, prev, input, time.Now())
		if err != nil || len(structure.Removed)+len(structure.Added) != 0 || len(batch.CreateSnapshots) != 1 || len(batch.DeleteModels) != 1 {
			t.Fatalf("legacy: %+v %+v %v", batch, structure, err)
		}
	}
}

func TestRefreshRatesDoesNotDeleteFromPartialAPIKeyRates(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/usage":
			_, _ = w.Write([]byte(`{"mode":"unrestricted","isValid":true,"balance":10,"remaining":10}`))
		case "/v1/sub2api/billing":
			_, _ = w.Write([]byte(`{"object":"sub2api.key_billing","group_id":2,"group_name":"beta","group_rate_multiplier":2}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:           "key-only",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		PasswordCipher: mustEncrypt(t, cipher, `{"api_key":"sk-test"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := db.Create(&[]storage.RateSnapshot{
		{ChannelID: ch.ID, UpstreamGroupID: 1, ModelName: "alpha", Ratio: 1},
		{ChannelID: ch.ID, UpstreamGroupID: 2, ModelName: "beta", Ratio: 2},
	}).Error; err != nil {
		t.Fatalf("create rate snapshots: %v", err)
	}

	channelSvc := channel.NewService(channels, storage.NewAuthSessions(db), storage.NewCaptchas(db), rates, monitorLogs, cipher)
	svc := NewService(channels, nil, rates, monitorLogs, channelSvc, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("refresh rates: %v", err)
	}

	list, err := rates.ListByChannel(ch.ID)
	if err != nil {
		t.Fatalf("list rates: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("partial API-key list deleted unrelated groups: %#v", list)
	}
}

func TestRefreshRatesAfterChannelReuseDoesNotEmitOldStructureChange(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/groups/available":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
				{"id":1,"name":"new","description":"n","rate_multiplier":1.0}
			]}`))
		case "/api/v1/groups/rates":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{}}`))
		case "/api/v1/announcements":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	old := &storage.Channel{
		ID:             1,
		Name:           "old",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(old); err != nil {
		t.Fatalf("create old channel: %v", err)
	}
	if _, err := rates.Upsert(&storage.RateSnapshot{
		ChannelID:  old.ID,
		ModelName:  "old",
		Ratio:      1,
		LastSeenAt: time.Now(),
	}); err != nil {
		t.Fatalf("upsert old snapshot: %v", err)
	}
	if err := channels.Delete(old.ID); err != nil {
		t.Fatalf("delete old channel: %v", err)
	}

	ch := &storage.Channel{
		ID:             old.ID,
		Name:           "new",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create new channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		BatchRateChanges: true,
		SendMaxAttempts:  1,
	})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	logs, err := notifies.ListLogs(10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	for _, log := range logs {
		if log.Event == storage.EventRateStructureChanged {
			t.Fatalf("unexpected structure change log: %#v", log)
		}
	}
	if got := webhookHits.Load(); got != 0 {
		t.Fatalf("webhook hits = %d, want 0", got)
	}
}

func TestRateEventSubscriptionFiltersGroups(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:          "webhook",
		Type:          storage.NotifyWebhook,
		ConfigCipher:  mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
		Subscriptions: `[{"channel_id":1,"mode":"groups","groups":["beta"]}]`,
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	var call atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"today_actual_cost":1,"total_actual_cost":2}}`))
		case "/api/v1/groups/available":
			n := call.Add(1)
			if n == 1 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
					{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0}
				]}`))
				return
			}
			if n == 2 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
					{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0},
					{"id":2,"name":"beta","description":"b","rate_multiplier":2.0},
					{"id":3,"name":"gamma","description":"c","rate_multiplier":3.0}
				]}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
				{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0},
				{"id":3,"name":"gamma","description":"c","rate_multiplier":3.0}
			]}`))
		case "/api/v1/groups/rates":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{}}`))
		case "/api/v1/announcements":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:                "sub",
		Type:                storage.ChannelTypeSub2API,
		SiteURL:             apiSrv.URL,
		Username:            "u",
		PasswordCipher:      mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode:      storage.CredentialModeToken,
		MonitorEnabled:      true,
		SubscriptionEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		BatchRateChanges: true,
		SendMaxAttempts:  1,
	})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("third refresh: %v", err)
	}
	logs, err := notifies.ListLogs(20)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	var foundAddedBeta, foundRemovedBeta bool
	for _, log := range logs {
		if log.Event != storage.EventRateStructureChanged {
			continue
		}
		if strings.Contains(log.Subject, "新增 1 / 移除 0") &&
			strings.Contains(log.Body, "beta") {
			foundAddedBeta = true
		}
		if strings.Contains(log.Subject, "新增 0 / 移除 1") &&
			strings.Contains(log.Body, "beta") {
			foundRemovedBeta = true
		}
	}
	if !foundAddedBeta || !foundRemovedBeta {
		t.Fatalf("logs = %#v", logs)
	}
	if got := webhookHits.Load(); got != 2 {
		t.Fatalf("webhook hits = %d, want 2", got)
	}
}

func TestSubscriptionUsageAlertsAndCooldown(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		var body struct {
			Event string `json:"event"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode webhook: %v", err)
		}
		if body.Event != string(storage.EventSubscriptionDailyLow) &&
			body.Event != string(storage.EventSubscriptionMonthlyLow) &&
			body.Event != string(storage.EventSubscriptionExpiring) {
			t.Fatalf("unexpected event = %q", body.Event)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}

	expiresAt := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"today_actual_cost":1,"total_actual_cost":2}}`))
		case "/api/v1/subscriptions/progress":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"subscription":{"id":9,"group_id":3,"status":"active","starts_at":"2026-01-01T00:00:00Z","expires_at":"` + expiresAt + `","group":{"id":3,"name":"pro"}},"progress":{"id":9,"group_name":"pro","expires_at":"` + expiresAt + `","expires_in_days":0,"daily":{"limit_usd":10,"used_usd":9,"remaining_usd":1,"percentage":90,"window_start":"2026-01-01T00:00:00Z","resets_at":"2026-01-02T00:00:00Z","resets_in_seconds":3600},"weekly":{"limit_usd":0,"used_usd":0,"remaining_usd":0,"percentage":0},"monthly":{"limit_usd":100,"used_usd":96,"remaining_usd":4,"percentage":96,"window_start":"2026-01-01T00:00:00Z","resets_at":"2026-02-01T00:00:00Z","resets_in_seconds":3600}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:                "sub",
		Type:                storage.ChannelTypeSub2API,
		SiteURL:             apiSrv.URL,
		Username:            "u",
		PasswordCipher:      mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode:      storage.CredentialModeToken,
		MonitorEnabled:      true,
		SubscriptionEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		SubscriptionDailyRemainingThresholdPct:   15,
		SubscriptionWeeklyRemainingThresholdPct:  15,
		SubscriptionMonthlyRemainingThresholdPct: 5,
		SubscriptionExpiryThreshold:              3 * time.Hour,
		SubscriptionAlertCooldown:                time.Hour,
		SendMaxAttempts:                          1,
	})
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	svc.ScanAllBalances(context.Background())
	if got := webhookHits.Load(); got != 3 {
		t.Fatalf("webhook hits = %d, want 3", got)
	}
	svc.ScanAllBalances(context.Background())
	if got := webhookHits.Load(); got != 3 {
		t.Fatalf("webhook hits after cooldown = %d, want 3", got)
	}

	logs, err := notifies.ListLogs(10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	seen := map[storage.NotificationEvent]bool{}
	for _, log := range logs {
		seen[log.Event] = true
	}
	if !seen[storage.EventSubscriptionDailyLow] || seen[storage.EventSubscriptionWeeklyLow] || !seen[storage.EventSubscriptionMonthlyLow] || !seen[storage.EventSubscriptionExpiring] {
		t.Fatalf("events = %#v", seen)
	}
}

func TestActiveGroupBalanceRiskRequiresEnabledActiveSubscription(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		var body struct {
			Event   string `json:"event"`
			Subject string `json:"subject"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode webhook: %v", err)
		}
		if body.Event != string(storage.EventActiveGroupBalanceRisk) || !strings.Contains(body.Subject, "已耗尽") {
			t.Fatalf("unexpected alert: %#v", body)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		Enabled:      true,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}
	upstream := &storage.Channel{
		Name:           "active-upstream",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "cipher",
		MonitorEnabled: true,
	}
	if err := channels.Create(upstream); err != nil {
		t.Fatalf("create upstream: %v", err)
	}

	policy := notify.Policy{
		ActiveGroupRemainingThresholdPct: 10,
		BalanceLowCooldown:               time.Hour,
		SendMaxAttempts:                  1,
	}
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), policy)
	svc := NewService(nil, nil, nil, nil, nil, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	active := connector.SubscriptionUsage{
		Status:    "active",
		GroupName: "pro",
		Daily: &connector.SubscriptionUsageWindow{
			LimitUSD:         10,
			RemainingUSD:     0,
			RemainingPercent: 0,
		},
	}
	inactive := active
	inactive.Status = "expired"

	svc.dispatchActiveGroupBalanceRisk(context.Background(), upstream, 10, []connector.SubscriptionUsage{active})
	if got := webhookHits.Load(); got != 0 {
		t.Fatalf("disabled alert hits = %d, want 0", got)
	}
	policy.ActiveGroupBalanceRiskEnabled = true
	dispatcher.UpdatePolicy(policy)
	svc.dispatchActiveGroupBalanceRisk(context.Background(), upstream, 10, []connector.SubscriptionUsage{inactive})
	if got := webhookHits.Load(); got != 0 {
		t.Fatalf("inactive subscription hits = %d, want 0", got)
	}
	svc.dispatchActiveGroupBalanceRisk(context.Background(), upstream, 10, []connector.SubscriptionUsage{active})
	svc.dispatchActiveGroupBalanceRisk(context.Background(), upstream, 10, []connector.SubscriptionUsage{active})
	if got := webhookHits.Load(); got != 1 {
		t.Fatalf("active subscription hits = %d, want 1 after cooldown", got)
	}
}

func TestBalanceBurnRateAlertRequiresEnabledAndUsesCooldown(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)
	notifies := storage.NewNotifications(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var webhookHits atomic.Int32
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		var body struct {
			Event string `json:"event"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode webhook: %v", err)
		}
		if body.Event != string(storage.EventBalanceBurnRateHigh) {
			t.Fatalf("event = %q", body.Event)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	if err := notifies.CreateChannel(&storage.NotificationChannel{
		Name:         "webhook",
		Type:         storage.NotifyWebhook,
		Enabled:      true,
		ConfigCipher: mustEncrypt(t, cipher, `{"url":"`+webhookSrv.URL+`"}`),
	}); err != nil {
		t.Fatalf("create notify channel: %v", err)
	}
	upstream := &storage.Channel{
		Name:           "burn-rate-upstream",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "cipher",
		MonitorEnabled: true,
	}
	if err := channels.Create(upstream); err != nil {
		t.Fatalf("create upstream: %v", err)
	}

	now := time.Now()
	if err := rates.AppendBalance(&storage.BalanceSnapshot{ChannelID: upstream.ID, Balance: 100, SampledAt: now.Add(-31 * time.Minute)}); err != nil {
		t.Fatalf("append old balance: %v", err)
	}
	if err := rates.AppendBalance(&storage.BalanceSnapshot{ChannelID: upstream.ID, Balance: 80, SampledAt: now}); err != nil {
		t.Fatalf("append current balance: %v", err)
	}

	policy := notify.Policy{
		BalanceBurnRateWindow:      30 * time.Minute,
		BalanceBurnRateMinDrop:     10,
		BalanceBurnRateMaxDuration: 24 * time.Hour,
		BalanceLowCooldown:         time.Hour,
		SendMaxAttempts:            1,
	}
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), policy)
	svc := NewService(nil, nil, rates, nil, nil, dispatcher, slog.New(slog.NewTextHandler(io.Discard, nil)))

	svc.checkBalanceBurnRate(context.Background(), upstream, 80, now)
	if got := webhookHits.Load(); got != 0 {
		t.Fatalf("disabled alert hits = %d, want 0", got)
	}
	policy.BalanceBurnRateEnabled = true
	dispatcher.UpdatePolicy(policy)
	svc.checkBalanceBurnRate(context.Background(), upstream, 80, now)
	svc.checkBalanceBurnRate(context.Background(), upstream, 80, now)
	if got := webhookHits.Load(); got != 1 {
		t.Fatalf("enabled alert hits = %d, want 1 after cooldown", got)
	}
}

func mustEncrypt(t *testing.T, cipher *crypto.Cipher, plain string) string {
	t.Helper()
	out, err := cipher.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	return out
}

func jsonNumber(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRefreshRatesBatchesDiffAndHandlesNilDispatcher(t *testing.T) {
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monitorLogs := storage.NewMonitorLogs(db)
	cipher, err := crypto.NewCipher("secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	var call atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"balance":50}}`))
		case "/api/v1/usage/dashboard/stats":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"today_actual_cost":1,"total_actual_cost":2}}`))
		case "/api/v1/groups/available":
			if call.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
					{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0},
					{"id":2,"name":"beta","description":"b","rate_multiplier":2.0},
					{"id":3,"name":"gamma","description":"g","rate_multiplier":3.0}
				]}`))
				return
			}
			// Second scan: alpha unchanged, beta changed description only,
			// gamma duplicated (last wins -> 3.5), alpha/old removed? no, add delta, omit alpha? omit gamma?
			// Wait: keep alpha unchanged, beta description updated, delta added twice (deduped), gamma removed.
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[
				{"id":1,"name":"alpha","description":"a","rate_multiplier":1.0},
				{"id":2,"name":"beta","description":"b-updated","rate_multiplier":2.0},
				{"id":4,"name":"delta","description":"d1","rate_multiplier":4.0},
				{"id":4,"name":"delta","description":"d2","rate_multiplier":4.5}
			]}`))
		case "/api/v1/groups/rates":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{}}`))
		case "/api/v1/announcements":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":1,"title":"Notice","content":"Body"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ch := &storage.Channel{
		Name:           "nil-dispatcher-sub",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        apiSrv.URL,
		Username:       "u",
		PasswordCipher: mustEncrypt(t, cipher, `{"access_token":"token"}`),
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monitorLogs, cipher)
	svc := NewService(channels, announcements, rates, monitorLogs, channelSvc, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := svc.RefreshBalance(context.Background(), ch); err != nil {
		t.Fatalf("RefreshBalance with nil dispatcher: %v", err)
	}
	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("first RefreshRates with nil dispatcher: %v", err)
	}
	if err := svc.RefreshRates(context.Background(), ch); err != nil {
		t.Fatalf("second RefreshRates with nil dispatcher: %v", err)
	}

	list, err := rates.ListByChannel(ch.ID)
	if err != nil {
		t.Fatalf("list rates: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("rates len = %d, want 3", len(list))
	}
	byName := map[string]storage.RateSnapshot{}
	for _, snap := range list {
		byName[snap.ModelName] = snap
	}
	if byName["beta"].Description != "b-updated" {
		t.Fatalf("beta description = %q, want b-updated", byName["beta"].Description)
	}
	if byName["delta"].Ratio != 4.5 || byName["delta"].Description != "d2" {
		t.Fatalf("deduped delta = %+v, want ratio 4.5 desc d2", byName["delta"])
	}
	if _, ok := byName["gamma"]; ok {
		t.Fatal("gamma should be deleted")
	}
}
