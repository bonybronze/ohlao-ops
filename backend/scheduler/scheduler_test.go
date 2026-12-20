package scheduler

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "scheduler-test.db"),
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

func TestRunRetentionDeletesAnnouncementsAndOperationalHistory(t *testing.T) {
	db := openTestDB(t)
	announcements := storage.NewUpstreamAnnouncements(db)
	notifies := storage.NewNotifications(db)
	monLogs := storage.NewMonitorLogs(db)
	rates := storage.NewRates(db)
	captchas := storage.NewCaptchas(db)
	dispatchStates := storage.NewAdaptiveDispatchStates(db)

	oldTime := time.Now().AddDate(0, 0, -20)
	if _, err := announcements.Sync(1, []storage.UpstreamAnnouncement{{
		ChannelID:   1,
		SourceKey:   "old",
		Content:     "old",
		FirstSeenAt: oldTime,
	}}); err != nil {
		t.Fatalf("sync announcement: %v", err)
	}
	if err := db.Create(&storage.CaptchaBalanceSnapshot{
		CaptchaConfigID: 1,
		Balance:         10,
		SampledAt:       oldTime,
	}).Error; err != nil {
		t.Fatalf("seed captcha snapshot: %v", err)
	}
	if err := db.Create(&storage.AIAdvisorRun{
		Trigger:   "scheduled",
		Status:    "completed",
		Model:     "gpt-4.1-mini",
		StartedAt: oldTime,
	}).Error; err != nil {
		t.Fatalf("seed old ai run: %v", err)
	}
	if err := db.Create(&storage.AIAdvisorRun{
		Trigger:   "manual",
		Status:    "running",
		Model:     "gpt-4.1-mini",
		StartedAt: time.Now().Add(-3 * time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed stale running ai run: %v", err)
	}
	if err := dispatchStates.RecordEvent(context.Background(), &storage.AdaptiveDispatchEvent{
		AccountID:        1,
		AccountName:      "ACC-OLD",
		Action:           "priority",
		PreviousPriority: 20,
		TargetPriority:   300,
		CreatedAt:        oldTime,
	}); err != nil {
		t.Fatalf("seed dispatch event: %v", err)
	}

	s := New(
		config.SchedulerConfig{
			Retention: config.RetentionConfig{
				AnnouncementsDays:    1,
				AIAdvisorRunsDays:    14,
				DispatchEventsDays:   14,
				CaptchaSnapshotsDays: 14,
			},
		},
		&monitor.Service{},
		monLogs,
		rates,
		notifies,
		announcements,
		captchas,
		nil,
		config.ProxyConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	s.opsDB = db
	s.adaptiveStates = dispatchStates

	s.runRetention()

	list, total, err := announcements.ListPage(1, 10)
	if err != nil {
		t.Fatalf("list announcements: %v", err)
	}
	if total != 0 || len(list) != 0 {
		t.Fatalf("announcements not cleaned: total=%d list=%#v", total, list)
	}
	var snapCount int64
	_ = db.Model(&storage.CaptchaBalanceSnapshot{}).Count(&snapCount).Error
	if snapCount != 0 {
		t.Fatalf("captcha snapshots remaining = %d, want 0", snapCount)
	}
	events, err := dispatchStates.ListEvents(context.Background(), 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("dispatch events remaining = %d (err=%v), want 0", len(events), err)
	}
	var aiRuns []storage.AIAdvisorRun
	_ = db.Find(&aiRuns).Error
	if len(aiRuns) != 1 || aiRuns[0].Status != "failed" {
		t.Fatalf("expected 1 stale run marked failed and old run deleted, got %#v", aiRuns)
	}
}

func TestSchedulerUsesBeijingCronLocation(t *testing.T) {
	s := New(
		config.SchedulerConfig{},
		&monitor.Service{},
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		config.ProxyConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if got := s.cron.Location().String(); got != "Asia/Shanghai" {
		t.Fatalf("cron location = %q", got)
	}
}

func TestSchedulerStopCancelsRunningJobContext(t *testing.T) {
	s := New(
		config.SchedulerConfig{},
		&monitor.Service{},
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		config.ProxyConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	started := make(chan struct{})
	cancelled := make(chan struct{})

	s.ConfigureRateGuard(func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	})
	if err := s.Start(); err != nil {
		t.Fatalf("start scheduler: %v", err)
	}

	go s.runRateGuard()
	<-started

	doneStop := make(chan struct{})
	go func() {
		s.Stop()
		close(doneStop)
	}()

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler.Stop did not cancel running job context promptly")
	}
	select {
	case <-doneStop:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler.Stop did not return promptly")
	}
}

func TestSchedulerDoesNotArmModelPlazaBootTimerOnStartError(t *testing.T) {
	s := New(
		config.SchedulerConfig{
			ModelPlazaCron: "0 41 * * * *",
			RateGuardCron:  "not-a-valid-cron",
		},
		&monitor.Service{},
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		config.ProxyConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	s.ConfigureModelPlazaSync(func(context.Context) error { return nil })
	s.ConfigureRateGuard(func(context.Context) error { return nil })

	if err := s.Start(); err == nil {
		t.Fatal("expected Start to fail on invalid RateGuardCron")
	}
	s.modelPlazaMu.Lock()
	timer := s.modelPlazaBootTimer
	s.modelPlazaMu.Unlock()
	if timer != nil {
		timer.Stop()
		t.Fatal("modelPlazaBootTimer must not be armed when Start fails")
	}
}
