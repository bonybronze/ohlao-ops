// Package scheduler 用 robfig/cron 触发周期性扫描。
package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/captcha"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/dispatch"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

type Scheduler struct {
	cfg                 config.SchedulerConfig
	log                 *slog.Logger
	cron                *cron.Cron
	monitor             *monitor.Service
	monLogs             *storage.MonitorLogs
	rates               *storage.Rates
	notifies            *storage.Notifications
	announcements       *storage.UpstreamAnnouncements
	captchas            *storage.Captchas
	cipher              *crypto.Cipher
	proxy               config.ProxyConfig
	opsDB               *gorm.DB
	adaptiveStates      *storage.AdaptiveDispatchStates
	adaptive            *dispatch.Service
	adaptiveMu          sync.Mutex
	adaptiveWriter      sub2api.Writer
	adaptiveProber      dispatch.AccountProber
	dispatcher          *notify.Dispatcher
	rateGuard           func(context.Context) error
	rateGuardMu         sync.Mutex
	rateGuardRunning    bool
	securityGuard       func(context.Context) error
	securityGuardMu     sync.Mutex
	securityGuardBusy   bool
	modelPlazaSync      func(context.Context) error
	modelPlazaMu        sync.Mutex
	modelPlazaRunning   bool
	modelPlazaBootTimer *time.Timer
	modelSync           func(context.Context) error
	modelSyncMu         sync.Mutex
	autopilot           func(context.Context) error
	autopilotMu         sync.Mutex
	autopilotBusy       bool
	ownedSiteProbe      func(context.Context) error
	ownedSiteProbeMu    sync.Mutex
	ownedSiteProbeBusy  bool
	digestFn            func(context.Context, string) error
	morningDigestCron   string
	eveningDigestCron   string
	costLedger          func(context.Context) error
	dailyAccounting     func(context.Context, time.Time, error) error
	dailyAccountingMu   sync.Mutex
	runCtxMu            sync.Mutex
	runCtx              context.Context
	runCancel           context.CancelFunc
}

func New(
	cfg config.SchedulerConfig,
	m *monitor.Service,
	monLogs *storage.MonitorLogs,
	rates *storage.Rates,
	notifies *storage.Notifications,
	announcements *storage.UpstreamAnnouncements,
	captchas *storage.Captchas,
	cipher *crypto.Cipher,
	proxy config.ProxyConfig,
	log *slog.Logger,
) *Scheduler {
	loc := loadSchedulerLocation()
	runCtx, runCancel := context.WithCancel(context.Background())
	return &Scheduler{
		cfg:           cfg.WithDefaults(),
		log:           log,
		cron:          cron.New(cron.WithSeconds(), cron.WithLocation(loc)),
		monitor:       m,
		monLogs:       monLogs,
		rates:         rates,
		notifies:      notifies,
		announcements: announcements,
		captchas:      captchas,
		cipher:        cipher,
		proxy:         proxy,
		runCtx:        runCtx,
		runCancel:     runCancel,
	}
}

// ConfigureAdaptive wires the OPS-owned health policy without coupling the
// scheduler package to the HTTP API's Sub2API connection cache.
func (s *Scheduler) ConfigureAdaptive(opsDB *gorm.DB, provider dispatch.DBProvider, dispatchers ...*notify.Dispatcher) {
	if s == nil || opsDB == nil || provider == nil {
		return
	}
	s.opsDB = opsDB
	s.adaptiveStates = storage.NewAdaptiveDispatchStates(opsDB)
	if len(dispatchers) > 0 {
		s.dispatcher = dispatchers[0]
	}
	s.adaptive = dispatch.NewService(s.cfg.Adaptive, opsDB, provider, s.log, s.dispatcher)
	if s.adaptiveWriter != nil {
		s.adaptive.SetWriter(s.adaptiveWriter)
	}
	if s.adaptiveProber != nil {
		s.adaptive.SetProber(s.adaptiveProber)
	}
}

// ConfigureAdaptiveHooks injects the Sub2API mutation writer and active model
// prober into the adaptive dispatch service.
func (s *Scheduler) ConfigureAdaptiveHooks(writer sub2api.Writer, prober dispatch.AccountProber) {
	if s == nil {
		return
	}
	s.adaptiveWriter = writer
	s.adaptiveProber = prober
	if s.adaptive != nil {
		if writer != nil {
			s.adaptive.SetWriter(writer)
		}
		if prober != nil {
			s.adaptive.SetProber(prober)
		}
	}
}

// ConfigureRateGuard wires the account-level margin protection without
// coupling the scheduler package to the API package.
func (s *Scheduler) ConfigureRateGuard(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.rateGuard = fn
}

// ConfigureSecurityGuard registers periodic read-only security scanning and alerting.
func (s *Scheduler) ConfigureSecurityGuard(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.securityGuard = fn
}

// ConfigureAutopilot registers periodic unified Key Hub diff + unmanned stop-loss reconciliation.
func (s *Scheduler) ConfigureAutopilot(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.autopilot = fn
}

// ConfigureOwnedSiteProbe registers periodic health probing for enabled OwnedSites.
func (s *Scheduler) ConfigureOwnedSiteProbe(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.ownedSiteProbe = fn
}

// ConfigureDigest registers scheduled morning duty digest and evening business digest dispatches.
func (s *Scheduler) ConfigureDigest(morningCron, eveningCron string, fn func(context.Context, string) error) {
	if s == nil {
		return
	}
	s.morningDigestCron = morningCron
	s.eveningDigestCron = eveningCron
	s.digestFn = fn
}

// ConfigureAdaptiveCostLedger refreshes the OPS-only account cost ledger used
// by adaptive profit scoring. It does not modify Sub2API data or scheduling.
func (s *Scheduler) ConfigureAdaptiveCostLedger(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.costLedger = fn
}

// ConfigureDailyAccounting closes only after the corresponding day's collection.
func (s *Scheduler) ConfigureDailyAccounting(fn func(context.Context, time.Time, error) error) {
	if s == nil {
		return
	}
	s.dailyAccounting = fn
}

// ConfigureModelPlazaSync registers the periodic upstream model plaza scrape.
func (s *Scheduler) ConfigureModelPlazaSync(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.modelPlazaSync = fn
}

// ConfigureModelMappingSync registers the periodic Sub2API account model_mapping sync.
func (s *Scheduler) ConfigureModelMappingSync(fn func(context.Context) error) {
	if s == nil {
		return
	}
	s.modelSync = fn
}

func (s *Scheduler) Start() error {
	if s.cfg.BalanceCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.BalanceCron, s.runBalance); err != nil {
			return err
		}
	}
	if s.cfg.RateCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.RateCron, s.runRates); err != nil {
			return err
		}
	}
	armModelPlazaBoot := false
	if s.modelPlazaSync != nil && s.cfg.ModelPlazaCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.ModelPlazaCron, s.runModelPlazaSync); err != nil {
			return err
		}
		armModelPlazaBoot = true
	}
	if s.rateGuard != nil && s.cfg.RateGuardCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.RateGuardCron, s.runRateGuard); err != nil {
			return err
		}
	}
	if s.modelSync != nil && s.cfg.ModelSyncCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.ModelSyncCron, s.runModelMappingSync); err != nil {
			return err
		}
	}
	if s.dailyAccounting != nil && s.cfg.DailyAccountingCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.DailyAccountingCron, s.runDailyAccounting); err != nil {
			return err
		}
	}
	if s.cfg.Retention.Cron != "" && s.hasRetention() {
		if _, err := s.cron.AddFunc(s.cfg.Retention.Cron, s.runRetention); err != nil {
			return err
		}
	}
	if s.rates != nil && s.cfg.Retention.UsageRecordsCleanupCron != "" && s.cfg.Retention.UsageRecordsDays > 0 {
		if _, err := s.cron.AddFunc(s.cfg.Retention.UsageRecordsCleanupCron, s.runUsageRecordsRetention); err != nil {
			return err
		}
	}
	if s.adaptive != nil && s.cfg.Adaptive.Enabled && s.cfg.Adaptive.Cron != "" {
		if _, err := s.cron.AddFunc(s.cfg.Adaptive.Cron, s.runAdaptive); err != nil {
			return err
		}
	}
	if s.securityGuard != nil {
		if _, err := s.cron.AddFunc("10 */2 * * * *", s.runSecurityGuard); err != nil {
			return err
		}
	}
	if s.autopilot != nil {
		if _, err := s.cron.AddFunc("25 */10 * * * *", s.runAutopilot); err != nil {
			return err
		}
	}
	if s.ownedSiteProbe != nil {
		if _, err := s.cron.AddFunc("40 */5 * * * *", s.runOwnedSiteProbe); err != nil {
			return err
		}
	}
	if s.digestFn != nil {
		if s.morningDigestCron != "" {
			if _, err := s.cron.AddFunc(s.morningDigestCron, func() { s.runDigest("morning") }); err != nil {
				return err
			}
		}
		if s.eveningDigestCron != "" {
			if _, err := s.cron.AddFunc(s.eveningDigestCron, func() { s.runDigest("evening") }); err != nil {
				return err
			}
		}
	}
	if armModelPlazaBoot {
		// 启动后先补跑一次，避免刚重启的实例要等到下一个周期才有数据。
		s.modelPlazaMu.Lock()
		if s.modelPlazaBootTimer != nil {
			s.modelPlazaBootTimer.Stop()
		}
		s.modelPlazaBootTimer = time.AfterFunc(45*time.Second, s.runModelPlazaSync)
		s.modelPlazaMu.Unlock()
	}
	s.cron.Start()
	s.log.Info("scheduler started",
		"balanceCron", s.cfg.BalanceCron,
		"rateCron", s.cfg.RateCron,
		"rateGuardCron", s.cfg.RateGuardCron,
		"modelSyncCron", s.cfg.ModelSyncCron,
		"modelPlazaCron", s.cfg.ModelPlazaCron,
		"dailyAccountingCron", s.cfg.DailyAccountingCron,
		"retentionCron", s.cfg.Retention.Cron,
		"usageRecordsCleanupCron", s.cfg.Retention.UsageRecordsCleanupCron,
		"usageRecordsDays", s.cfg.Retention.UsageRecordsDays,
		"adaptiveCron", s.cfg.Adaptive.Cron,
		"adaptiveMode", s.cfg.Adaptive.Mode,
		"adaptiveEnabled", s.cfg.Adaptive.Enabled,
		"concurrency", s.cfg.Concurrency,
	)
	return nil
}

func (s *Scheduler) newJobContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	s.runCtxMu.Lock()
	base := s.runCtx
	if base == nil {
		base = context.Background()
	}
	s.runCtxMu.Unlock()
	if timeout > 0 {
		return context.WithTimeout(base, timeout)
	}
	return context.WithCancel(base)
}

func (s *Scheduler) runAdaptive() {
	if s.adaptive == nil || !s.cfg.Adaptive.Enabled {
		return
	}
	if !s.adaptiveMu.TryLock() {
		return
	}
	defer s.adaptiveMu.Unlock()

	timeout := time.Duration(s.cfg.Adaptive.RunTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	if s.cfg.Adaptive.HalfOpenProbeEnabled && timeout < 25*time.Second {
		timeout = 25 * time.Second
	}
	ctx, cancel := s.newJobContext(timeout)
	defer cancel()
	if err := s.adaptive.Run(ctx); err != nil && s.log != nil {
		s.log.Warn("adaptive scheduler run failed", "err", err)
	}
}

func (s *Scheduler) runModelMappingSync() {
	if s.modelSync == nil {
		return
	}
	if !s.modelSyncMu.TryLock() {
		return
	}
	defer s.modelSyncMu.Unlock()
	ctx, cancel := s.newJobContext(2 * time.Minute)
	defer cancel()
	if err := s.modelSync(ctx); err != nil && s.log != nil {
		s.log.Warn("scheduled model_mapping sync failed", "err", err)
	}
}

func (s *Scheduler) runAutopilot() {
	if s.autopilot == nil {
		return
	}
	s.autopilotMu.Lock()
	if s.autopilotBusy {
		s.autopilotMu.Unlock()
		return
	}
	s.autopilotBusy = true
	s.autopilotMu.Unlock()
	defer func() {
		s.autopilotMu.Lock()
		s.autopilotBusy = false
		s.autopilotMu.Unlock()
	}()
	ctx, cancel := s.newJobContext(90 * time.Second)
	defer cancel()
	if err := s.autopilot(ctx); err != nil && s.log != nil {
		s.log.Warn("autopilot scheduled run failed", "err", err)
	}
}

func (s *Scheduler) runOwnedSiteProbe() {
	if s.ownedSiteProbe == nil {
		return
	}
	s.ownedSiteProbeMu.Lock()
	if s.ownedSiteProbeBusy {
		s.ownedSiteProbeMu.Unlock()
		return
	}
	s.ownedSiteProbeBusy = true
	s.ownedSiteProbeMu.Unlock()
	defer func() {
		s.ownedSiteProbeMu.Lock()
		s.ownedSiteProbeBusy = false
		s.ownedSiteProbeMu.Unlock()
	}()
	ctx, cancel := s.newJobContext(30 * time.Second)
	defer cancel()
	if err := s.ownedSiteProbe(ctx); err != nil && s.log != nil {
		s.log.Warn("owned site probe scheduled run failed", "err", err)
	}
}

func (s *Scheduler) runDigest(kind string) {
	if s.digestFn == nil {
		return
	}
	ctx, cancel := s.newJobContext(30 * time.Second)
	defer cancel()
	if err := s.digestFn(ctx, kind); err != nil && s.log != nil {
		s.log.Warn("scheduled digest dispatch failed", "kind", kind, "err", err)
	}
}

func (s *Scheduler) Stop() {
	if s == nil {
		return
	}
	s.modelPlazaMu.Lock()
	if s.modelPlazaBootTimer != nil {
		s.modelPlazaBootTimer.Stop()
		s.modelPlazaBootTimer = nil
	}
	s.modelPlazaMu.Unlock()
	s.runCtxMu.Lock()
	cancel := s.runCancel
	s.runCtxMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s.cron != nil {
		<-s.cron.Stop().Done()
	}
}

// Stopped reports whether Stop has been called on this scheduler.
func (s *Scheduler) Stopped() bool {
	if s == nil {
		return true
	}
	s.runCtxMu.Lock()
	ctx := s.runCtx
	s.runCtxMu.Unlock()
	return ctx == nil || ctx.Err() != nil
}

func (s *Scheduler) runSecurityGuard() {
	if s.securityGuard == nil {
		return
	}
	s.securityGuardMu.Lock()
	if s.securityGuardBusy {
		s.securityGuardMu.Unlock()
		return
	}
	s.securityGuardBusy = true
	s.securityGuardMu.Unlock()
	defer func() {
		s.securityGuardMu.Lock()
		s.securityGuardBusy = false
		s.securityGuardMu.Unlock()
	}()

	ctx, cancel := s.newJobContext(20 * time.Second)
	defer cancel()
	if err := s.securityGuard(ctx); err != nil && s.log != nil {
		s.log.Warn("security guard scan failed", "err", err)
	}
}

func (s *Scheduler) runBalance() {
	ctx, cancel := s.newJobContext(5 * time.Minute)
	defer cancel()
	s.monitor.ScanAllBalances(ctx)
	if ctx.Err() != nil {
		return
	}
	if s.captchas != nil && s.cipher != nil {
		if _, err := captcha.RefreshAllBalancesWithProxy(ctx, s.captchas, s.cipher, s.log, s.proxy); err != nil {
			s.log.Warn("refresh captcha balances failed", "err", err)
		}
	}
}

func (s *Scheduler) runRates() {
	ctx, cancel := s.newJobContext(5 * time.Minute)
	defer cancel()
	s.monitor.ScanAllRates(ctx)
	if ctx.Err() != nil {
		return
	}
	if s.costLedger != nil {
		if err := s.costLedger(ctx); err != nil && s.log != nil {
			s.log.Warn("refresh adaptive account cost ledger failed", "err", err)
		}
	}
}

func (s *Scheduler) runRateGuard() {
	if s.rateGuard == nil {
		return
	}
	s.rateGuardMu.Lock()
	if s.rateGuardRunning {
		s.rateGuardMu.Unlock()
		if s.log != nil {
			s.log.Debug("rate margin guard skipped because the previous run is still active")
		}
		return
	}
	s.rateGuardRunning = true
	s.rateGuardMu.Unlock()
	defer func() {
		s.rateGuardMu.Lock()
		s.rateGuardRunning = false
		s.rateGuardMu.Unlock()
	}()

	ctx, cancel := s.newJobContext(75 * time.Second)
	defer cancel()
	if err := s.rateGuard(ctx); err != nil && s.log != nil {
		s.log.Warn("rate margin guard run failed", "err", err)
	}
}

func (s *Scheduler) runModelPlazaSync() {
	if s.modelPlazaSync == nil || s.Stopped() {
		return
	}
	s.modelPlazaMu.Lock()
	if s.modelPlazaRunning {
		s.modelPlazaMu.Unlock()
		if s.log != nil {
			s.log.Debug("model plaza sync skipped because the previous run is still active")
		}
		return
	}
	s.modelPlazaRunning = true
	s.modelPlazaMu.Unlock()
	defer func() {
		s.modelPlazaMu.Lock()
		s.modelPlazaRunning = false
		s.modelPlazaMu.Unlock()
	}()

	// 8 个上游串行抓取，每个最长 2 分钟，整体给足 10 分钟。
	ctx, cancel := s.newJobContext(10 * time.Minute)
	defer cancel()
	if ctx.Err() != nil {
		return
	}
	if err := s.modelPlazaSync(ctx); err != nil && s.log != nil {
		s.log.Warn("model plaza sync run failed", "err", err)
	}
}

func (s *Scheduler) runDailyAccounting() {
	if s.dailyAccounting == nil || !s.dailyAccountingMu.TryLock() {
		return
	}
	defer s.dailyAccountingMu.Unlock()
	ctx, cancel := s.newJobContext(15 * time.Minute)
	defer cancel()
	date, due, err := s.rates.PendingDailyFreeze(ctx, time.Now())
	if err != nil {
		s.log.Warn("check daily freeze failed", "err", err)
		return
	}
	if !due || ctx.Err() != nil {
		return
	}
	collectionErr := s.monitor.CaptureDailyReconciliation(ctx, date.AddDate(0, 0, 1))
	if err := s.dailyAccounting(ctx, date, collectionErr); err != nil {
		s.log.Warn("daily accounting capture failed", "date", date, "err", err)
	}
}

func (s *Scheduler) hasRetention() bool {
	r := s.cfg.Retention
	return r.MonitorLogsDays > 0 ||
		r.BalanceSnapshotsDays > 0 ||
		r.NotificationLogsDays > 0 ||
		r.AnnouncementsDays > 0 ||
		r.AIAdvisorRunsDays > 0 ||
		r.DispatchEventsDays > 0 ||
		r.CaptchaSnapshotsDays > 0
}

// runRetention 按配置删除过期历史。任一表失败不影响其它，全部错误写日志。
func (s *Scheduler) runRetention() {
	r := s.cfg.Retention
	now := time.Now()

	if r.MonitorLogsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.MonitorLogsDays)
		n, err := s.monLogs.DeleteBefore(cutoff)
		if err != nil {
			s.log.Warn("retention monitor_logs failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention monitor_logs deleted", "rows", n, "before", cutoff)
		}
	}

	if r.BalanceSnapshotsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.BalanceSnapshotsDays)
		n, err := s.rates.DeleteBalanceSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention balance_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention balance_snapshots deleted", "rows", n, "before", cutoff)
		}

		n, err = s.rates.DeleteCostSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention cost_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention cost_snapshots deleted", "rows", n, "before", cutoff)
		}

		n, err = s.rates.DeleteChannelReconciliationSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention channel_reconciliation_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention channel_reconciliation_snapshots deleted", "rows", n, "before", cutoff)
		}
	}

	if r.NotificationLogsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.NotificationLogsDays)
		n, err := s.notifies.DeleteLogsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention notification_logs failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention notification_logs deleted", "rows", n, "before", cutoff)
		}
	}

	if r.AnnouncementsDays > 0 && s.announcements != nil {
		cutoff := now.AddDate(0, 0, -r.AnnouncementsDays)
		n, err := s.announcements.DeleteBefore(cutoff)
		if err != nil {
			s.log.Warn("retention announcements failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention announcements deleted", "rows", n, "before", cutoff)
		}
	}

	if r.CaptchaSnapshotsDays > 0 && s.captchas != nil {
		cutoff := now.AddDate(0, 0, -r.CaptchaSnapshotsDays)
		n, err := s.captchas.DeleteBalanceSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention captcha_balance_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention captcha_balance_snapshots deleted", "rows", n, "before", cutoff)
		}
	}

	if r.AIAdvisorRunsDays > 0 && s.opsDB != nil {
		if staleCount, err := storage.FailStaleAIAdvisorRuns(s.opsDB, now.Add(-2*time.Hour)); err != nil {
			s.log.Warn("fail stale ai_advisor_runs failed", "err", err)
		} else if staleCount > 0 {
			s.log.Info("marked stale ai_advisor_runs failed", "rows", staleCount)
		}
		cutoff := now.AddDate(0, 0, -r.AIAdvisorRunsDays)
		if n, err := storage.DeleteAIAdvisorRunsBefore(s.opsDB, cutoff); err != nil {
			s.log.Warn("retention ai_advisor_runs failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention ai_advisor_runs deleted", "rows", n, "before", cutoff)
		}
	}

	if r.DispatchEventsDays > 0 && s.adaptiveStates != nil {
		cutoff := now.AddDate(0, 0, -r.DispatchEventsDays)
		ctx, cancel := s.newJobContext(2 * time.Minute)
		n, err := s.adaptiveStates.DeleteEventsBefore(ctx, cutoff)
		cancel()
		if err != nil {
			s.log.Warn("retention adaptive_dispatch_events failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention adaptive_dispatch_events deleted", "rows", n, "before", cutoff)
		}
	}

	if s.opsDB != nil {
		ctx, cancel := s.newJobContext(3 * time.Minute)
		deleted, err := storage.RunRetentionMaintenance(ctx, s.opsDB, now)
		cancel()
		if err != nil {
			s.log.Warn("retention operational maintenance partial failure", "err", err)
		}
		if len(deleted) > 0 {
			s.log.Info("retention operational maintenance completed", "deleted", deleted)
		}
	}
}

// runUsageRecordsRetention removes only detailed usage rows whose business
// date already has an operator-confirmed daily closure. The aggregate capture
// and closure tables remain the long-term accounting record.
func (s *Scheduler) runUsageRecordsRetention() {
	if s.rates == nil || s.cfg.Retention.UsageRecordsDays <= 0 {
		return
	}
	cutoff := time.Now().In(loadSchedulerLocation()).AddDate(0, 0, -s.cfg.Retention.UsageRecordsDays).Format("2006-01-02")
	n, err := s.rates.DeleteArchivedUsageRecordsBefore(cutoff)
	if err != nil {
		s.log.Warn("retention channel_usage_records failed", "err", err, "cutoff", cutoff)
		return
	}
	if n > 0 {
		s.log.Info("retention channel_usage_records deleted", "rows", n, "before", cutoff)
	}
}

func loadSchedulerLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return loc
}
