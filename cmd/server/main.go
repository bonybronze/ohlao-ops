package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/api"
	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/cpuguard"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/bejix/upstream-ops/backend/jobs"
	"github.com/bejix/upstream-ops/backend/logger"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/scheduler"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/web"
	"github.com/gin-gonic/gin"

	// Register connector implementations.
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
)

func main() {
	configPath := flag.String("config", "", "path to config.yaml (optional; env vars also supported)")
	flag.Parse()

	cfg, usedConfigPath, err := config.LoadWithPath(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}
	driver := strings.ToLower(strings.TrimSpace(cfg.Database.Driver))
	if driver == "" {
		driver = string(storage.DBDriverPostgres)
	}
	switch storage.DBDriver(driver) {
	case storage.DBDriverPostgres:
	case storage.DBDriverSQLite:
		// Allow explicit SQLite single-file mode for quick trial & single-node monitoring.
	default:
		fmt.Fprintf(os.Stderr, "unsupported database driver %q; use postgres (recommended) or sqlite\n", cfg.Database.Driver)
		os.Exit(1)
	}
	resolvedConfigPath := config.ResolvePath(*configPath, usedConfigPath)

	log := logger.New(cfg.Log.Level, cfg.Log.Format)
	if storage.DBDriver(driver) == storage.DBDriverSQLite {
		log.Warn("running in lightweight SQLite trial mode; PostgreSQL is recommended for production workloads", "path", cfg.Database.ToStorageConfig().SQLitePath())
	}
	log.Info("starting OHLao Ops", "title", cfg.App.Title, "version", global.VERSION, "author", global.AUTHOR, "port", cfg.Server.Port, "mode", cfg.Server.Mode, "db_driver", driver)

	if _, err := os.Stat(resolvedConfigPath); errors.Is(err, os.ErrNotExist) {
		if err := config.Save(resolvedConfigPath, cfg); err != nil {
			log.Error("create config failed", "path", resolvedConfigPath, "err", err)
			os.Exit(1)
		}
		log.Info("config created", "path", resolvedConfigPath)
	}

	cipher, err := crypto.NewCipher(cfg.Security.AppSecret)
	if err != nil {
		log.Error("init cipher failed (set APP_SECRET)", "err", err)
		os.Exit(1)
	}

	var authSvc *auth.Service
	if cfg.Auth.Enabled {
		tokenSecret := cfg.Auth.TokenSecret
		if tokenSecret == "" {
			tokenSecret = cfg.Security.AppSecret
		}
		authSvc, err = auth.New(
			cfg.Auth.Username,
			cfg.Auth.Password,
			tokenSecret,
			time.Duration(cfg.Auth.SessionTTLHours)*time.Hour,
		)
		if err != nil {
			log.Error("init auth failed (set ADMIN_USERNAME / ADMIN_PASSWORD or AUTH_ENABLED=false)", "err", err)
			os.Exit(1)
		}
		log.Info("auth enabled", "username", cfg.Auth.Username)
	} else {
		log.Warn(
			"built-in auth disabled; keep the app behind loopback/reverse-proxy auth or set AUTH_ENABLED=true before direct exposure",
			"server_base_url", cfg.Server.BaseURL,
			"port", cfg.Server.Port,
		)
	}

	db, err := storage.Open(cfg.Database.ToStorageConfig())
	if err != nil {
		log.Error("open database failed", "err", err)
		os.Exit(1)
	}
	if err := storage.AutoMigrate(db); err != nil {
		log.Error("auto migrate failed", "err", err)
		os.Exit(1)
	}

	channels := storage.NewChannels(db)
	ownedSites := storage.NewOwnedSites(db)
	proxyPools := storage.NewProxyPools(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	notifies := storage.NewNotifications(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monLogs := storage.NewMonitorLogs(db)

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monLogs, cipher)
	channelSvc.UpdateProxyConfig(cfg.Proxy)
	channelSvc.UpdateUpstreamConfig(cfg.Upstream)
	dispatcher := notify.NewDispatcher(notifies, cipher, log, notify.Policy{
		NotificationPrefix:                       cfg.App.NotificationPrefix,
		BatchRateChanges:                         cfg.Notifications.BatchRateChanges,
		MinChangePct:                             cfg.Notifications.MinChangePct,
		BalanceLowEnabled:                        cfg.Notifications.BalanceLowEnabled,
		BalanceLowCooldown:                       time.Duration(cfg.Notifications.BalanceLowCooldownMinutes) * time.Minute,
		BalanceBurnRateEnabled:                   cfg.Notifications.BalanceBurnRateEnabled,
		BalanceBurnRateWindow:                    time.Duration(cfg.Notifications.BalanceBurnRateWindowMinutes) * time.Minute,
		BalanceBurnRateMinDrop:                   cfg.Notifications.BalanceBurnRateMinDrop,
		BalanceBurnRateMaxDuration:               time.Duration(cfg.Notifications.BalanceBurnRateMaxHours) * time.Hour,
		ActiveGroupBalanceRiskEnabled:            cfg.Notifications.ActiveGroupBalanceRiskEnabled,
		ActiveGroupRemainingThresholdPct:         cfg.Notifications.ActiveGroupRemainingThresholdPct,
		SubscriptionDailyRemainingThresholdPct:   cfg.Notifications.SubscriptionDailyRemainingThresholdPct,
		SubscriptionWeeklyRemainingThresholdPct:  cfg.Notifications.SubscriptionWeeklyRemainingThresholdPct,
		SubscriptionMonthlyRemainingThresholdPct: cfg.Notifications.SubscriptionMonthlyRemainingThresholdPct,
		SubscriptionExpiryThreshold:              time.Duration(cfg.Notifications.SubscriptionExpiryThresholdHours) * time.Hour,
		SubscriptionAlertCooldown:                time.Duration(cfg.Notifications.SubscriptionAlertCooldownMinutes) * time.Minute,
		SchedulerKeyErrorRateThreshold:           cfg.Notifications.SchedulerKeyErrorRateThresholdPct / 100,
		SchedulerKeyErrorMinRequests1m:           int64(cfg.Notifications.SchedulerKeyErrorMinRequests1m),
		SchedulerKeyAlertCooldown:                time.Duration(cfg.Notifications.SchedulerKeyAlertCooldownMinutes) * time.Minute,
		SendMaxAttempts:                          cfg.Notifications.SendMaxAttempts,
	})
	dispatcher.UpdateProxyConfig(cfg.Proxy)
	monitorSvc := monitor.NewService(channels, announcements, rates, monLogs, channelSvc, dispatcher, log)

	var apiDeps *api.Deps
	schedulerFactory := func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
		monitorSvc.ConfigureConcurrency(scfg.Concurrency)
		sch := scheduler.New(scfg, monitorSvc, monLogs, rates, notifies, announcements, captchas, cipher, pcfg, log)
		sch.ConfigureAdaptive(db, api.OpenSub2Database, dispatcher)
		sch.ConfigureAdaptiveHooks(api.NewSub2APIWriter(), func(ctx context.Context, accountID int64) (bool, string) {
			subDB, err := api.OpenSub2Database(ctx)
			if err != nil {
				return false, ""
			}
			return api.ProbeSub2APIAccountByID(ctx, subDB, resolvedConfigPath, accountID)
		})
		sch.ConfigureRateGuard(func(ctx context.Context) error {
			if apiDeps == nil {
				return errors.New("rate margin guard dependencies are not ready")
			}
			return api.RunOHLaoRateMarginGuard(ctx, apiDeps)
		})
		sch.ConfigureAdaptiveCostLedger(func(ctx context.Context) error {
			if apiDeps == nil {
				return errors.New("adaptive account cost ledger dependencies are not ready")
			}
			return api.SyncOHLaoAdaptiveAccountCostLedger(ctx, apiDeps)
		})
		sch.ConfigureDailyAccounting(func(ctx context.Context, date time.Time, collectionErr error) error {
			if apiDeps == nil {
				return errors.New("daily accounting dependencies are not ready")
			}
			return api.RunOHLaoDailyAccountingFreeze(ctx, apiDeps, date, collectionErr)
		})
		sch.ConfigureSecurityGuard(func(ctx context.Context) error {
			if apiDeps == nil {
				return nil
			}
			return api.RunScheduledSecurityGuard(ctx, apiDeps)
		})
		return sch
	}
	sch := schedulerFactory(cfg.Scheduler, cfg.Proxy)

	cpuGuard := cpuguard.New(cpuguard.Config{
		Enabled:         cfg.Scheduler.CPUGuard.Enabled,
		IntervalSeconds: cfg.Scheduler.CPUGuard.IntervalSeconds,
		CPUThreshold:    cfg.Scheduler.CPUGuard.CPUThreshold,
		LoadThreshold:   cfg.Scheduler.CPUGuard.LoadThreshold,
		CooldownSeconds: cfg.Scheduler.CPUGuard.CooldownSeconds,
		RetentionDays:   cfg.Scheduler.CPUGuard.RetentionDays,
	}, filepath.Join(filepath.Dir(resolvedConfigPath), "cpu-guard"), log)

	runtimeMgr := runtimeconfig.New(
		resolvedConfigPath,
		cfg.Security.AppSecret,
		log,
		dispatcher,
		channelSvc,
		cpuGuard,
		authSvc,
		sch,
		cfg.Proxy,
		cfg.Upstream,
		schedulerFactory,
	)

	gin.SetMode(cfg.Server.Mode)
	router := gin.New()
	router.Use(gin.Recovery())
	if len(cfg.Server.TrustedProxies) > 0 {
		_ = router.SetTrustedProxies(cfg.Server.TrustedProxies)
	}

	var frontendFS fs.FS
	if web.HasFrontend() {
		frontendFS = web.DistFS()
		log.Info("frontend embedded, serving SPA on /")
	} else {
		log.Info("no embedded frontend, run vite dev server separately for UI")
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	jobRunner := jobs.NewRunner(log)
	apiDeps = &api.Deps{
		ShutdownCtx:   rootCtx,
		JobRunner:     jobRunner,
		LoginLimiter:  auth.NewLoginRateLimiter(10, 10*time.Minute),
		DB:            db,
		Cipher:        cipher,
		Runtime:       runtimeMgr,
		Channels:      channels,
		OwnedSites:    ownedSites,
		ProxyPools:    proxyPools,
		Sessions:      authSessions,
		Captchas:      captchas,
		Notifies:      notifies,
		Announcements: announcements,
		Rates:         rates,
		MonLogs:       monLogs,
		ChannelSvc:    channelSvc,
		Monitor:       monitorSvc,
		Dispatcher:    dispatcher,
		CPUGuard:      cpuGuard,
		Log:           log,
		Frontend:      frontendFS,
	}
	api.Register(router, apiDeps)

	if err := sch.Start(); err != nil {
		log.Error("start scheduler failed", "err", err)
		os.Exit(1)
	}
	if err := cpuGuard.Start(); err != nil {
		log.Warn("start cpu guard failed", "err", err)
	}

	jobRunner.RegisterPeriodic("ai_advisor", 15*time.Second, 30*time.Second, func(ctx context.Context) error {
		return api.RunScheduledAIAdvisorTick(ctx, apiDeps)
	})
	api.RegisterRuntimeHotStateJob(jobRunner, log)
	jobRunner.Start(rootCtx)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()
	log.Info("http server listening", "addr", srv.Addr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Info("shutdown signal received")

	rootCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("http shutdown error", "err", err)
	}
	if err := jobRunner.Stop(ctx); err != nil {
		log.Warn("background job runner shutdown timeout", "err", err)
	}
	sch.Stop()
	cpuGuard.Stop()
	if err := apiDeps.WaitAsync(ctx); err != nil {
		log.Warn("async handler tasks shutdown timeout", "err", err)
	}
	api.CloseExternalDatabases()
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
	log.Info("bye")
}
