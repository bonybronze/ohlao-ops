// Package appserver encapsulates server initialization, background workers,
// and graceful shutdown for the persistent HTTP service.
package appserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	_ "github.com/bejix/upstream-ops/backend/connector/apicompat"
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/ollama"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	_ "github.com/bejix/upstream-ops/backend/connector/thirdpartymedia"
	_ "github.com/bejix/upstream-ops/backend/connector/thirdpartyrelay"
)

type Options struct {
	ConfigPath string
	ListenHost string
}

func Run(ctx context.Context, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}

	cfg, usedConfigPath, err := config.LoadWithPath(opts.ConfigPath)
	if err != nil {
		return fmt.Errorf("load config failed: %w", err)
	}
	driver := strings.ToLower(strings.TrimSpace(cfg.Database.Driver))
	if driver == "" {
		driver = string(storage.DBDriverPostgres)
	}
	switch storage.DBDriver(driver) {
	case storage.DBDriverPostgres, storage.DBDriverSQLite:
	default:
		return fmt.Errorf("unsupported database driver %q; use postgres (recommended) or sqlite", cfg.Database.Driver)
	}
	resolvedConfigPath := config.ResolvePath(opts.ConfigPath, usedConfigPath)

	log := logger.New(cfg.Log.Level, cfg.Log.Format)
	if storage.DBDriver(driver) == storage.DBDriverSQLite {
		log.Warn("running in lightweight SQLite trial mode; PostgreSQL is recommended for production workloads", "path", cfg.Database.ToStorageConfig().SQLitePath())
	}
	log.Info("starting OPS", "title", cfg.App.Title, "version", global.VERSION, "author", global.AUTHOR, "port", cfg.Server.Port, "mode", cfg.Server.Mode, "db_driver", driver)

	if _, err := os.Stat(resolvedConfigPath); errors.Is(err, os.ErrNotExist) {
		if err := config.Save(resolvedConfigPath, cfg); err != nil {
			return fmt.Errorf("create config %q: %w", resolvedConfigPath, err)
		}
		log.Info("config created", "path", resolvedConfigPath)
	}

	cipher, err := crypto.NewCipher(cfg.Security.AppSecret)
	if err != nil {
		return fmt.Errorf("init cipher failed (set APP_SECRET): %w", err)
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
			return fmt.Errorf("init auth failed (set ADMIN_USERNAME / ADMIN_PASSWORD or AUTH_ENABLED=false): %w", err)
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
		return fmt.Errorf("open database: %w", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		return fmt.Errorf("auto migrate: %w", err)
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
	upstreamModels := storage.NewUpstreamModels(db)
	// 历史数据补齐分类 / 计费口径，新增字段后首次启动时执行一次。
	if backfilled, backfillErr := upstreamModels.BackfillClassification(); backfillErr != nil {
		log.Warn("upstream model classification backfill failed", "err", backfillErr)
	} else if backfilled > 0 {
		log.Info("upstream model classification backfilled", "rows", backfilled)
	}
	api.ConfigureModelPlazaAutoSync(cfg.Scheduler.ModelPlazaCron != "", cfg.Scheduler.ModelPlazaCron)

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monLogs, cipher)
	channelSvc.UpdateProxyConfig(cfg.Proxy)
	channelSvc.UpdateUpstreamConfig(cfg.Upstream)
	dispatcher := notify.NewDispatcher(notifies, cipher, log, runtimeconfig.BuildNotifyPolicy(cfg))
	dispatcher.UpdateProxyConfig(cfg.Proxy)
	monitorSvc := monitor.NewService(channels, announcements, rates, monLogs, channelSvc, dispatcher, log)

	var apiDeps *api.Deps
	schedulerFactory := func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
		monitorSvc.ConfigureConcurrency(scfg.Concurrency)
		api.ConfigureModelPlazaAutoSync(strings.TrimSpace(scfg.ModelPlazaCron) != "", scfg.ModelPlazaCron)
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
		sch.ConfigureAutopilot(func(ctx context.Context) error {
			if apiDeps == nil {
				return nil
			}
			_ = api.ForEachChannelInstance(ctx, apiDeps, func(ctx context.Context) error {
				_, err := api.SyncOHLaoUpstreamKeyHub(ctx, apiDeps)
				return err
			})
			_, err := api.RunOHLaoAutopilotCycle(ctx, apiDeps, "cron")
			return err
		})
		sch.ConfigureOwnedSiteProbe(func(ctx context.Context) error {
			if apiDeps == nil {
				return nil
			}
			return api.RunScheduledOwnedSiteProbes(ctx, apiDeps)
		})
		sch.ConfigureModelMappingSync(func(ctx context.Context) error {
			if apiDeps == nil {
				return nil
			}
			result, err := api.RunScheduledModelMappingSync(ctx, apiDeps)
			if result.SkippedReason != "" {
				log.Debug("scheduled model_mapping sync skipped", "reason", result.SkippedReason)
			} else {
				log.Info("scheduled model_mapping sync finished",
					"checked", result.Checked,
					"updated", result.Updated,
					"drifted", result.Drifted,
					"unchanged", result.Unchanged,
					"failed", result.Failed)
			}
			return err
		})
		sch.ConfigureModelPlazaSync(func(ctx context.Context) error {
			if apiDeps == nil {
				return errors.New("model plaza sync dependencies are not ready")
			}
			return api.ForEachChannelInstance(ctx, apiDeps, func(ctx context.Context) error {
				result, err := api.RunOHLaoModelPlazaSync(ctx, apiDeps, nil)
				if result != nil {
					log.Info("model plaza auto sync finished", "ok", result.OK, "failed", result.Failed, "saved", result.Saved, "elapsed", result.Elapsed)
				}
				return err
			})
		})
		sch.ConfigureDigest(cfg.Notifications.MorningDigestCron, cfg.Notifications.EveningDigestCron, func(ctx context.Context, kind string) error {
			if apiDeps == nil {
				return nil
			}
			_, err := api.RunOHLaoAutopilotDigest(ctx, apiDeps, kind, true)
			return err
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
	trustedProxies := effectiveTrustedProxies(cfg.Server.TrustedProxies)
	if err := router.SetTrustedProxies(trustedProxies); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	log.Info("trusted proxies configured", "proxies", strings.Join(trustedProxies, ","))

	var frontendFS fs.FS
	if web.HasFrontend() {
		frontendFS = web.DistFS()
		log.Info("frontend embedded, serving SPA on /")
	} else {
		log.Info("no embedded frontend, run vite dev server separately for UI")
	}

	rootCtx, rootCancel := context.WithCancel(ctx)
	defer rootCancel()

	jobRunner := jobs.NewRunner(log)
	apiDeps = &api.Deps{
		ShutdownCtx:    rootCtx,
		JobRunner:      jobRunner,
		LoginLimiter:   auth.NewLoginRateLimiter(10, 10*time.Minute),
		DB:             db,
		Cipher:         cipher,
		Runtime:        runtimeMgr,
		Channels:       channels,
		OwnedSites:     ownedSites,
		ProxyPools:     proxyPools,
		Sessions:       authSessions,
		Captchas:       captchas,
		Notifies:       notifies,
		Announcements:  announcements,
		Rates:          rates,
		MonLogs:        monLogs,
		UpstreamModels: upstreamModels,
		ChannelSvc:     channelSvc,
		Monitor:        monitorSvc,
		Dispatcher:     dispatcher,
		CPUGuard:       cpuGuard,
		Log:            log,
		Frontend:       frontendFS,
	}
	api.Register(router, apiDeps)
	if err := api.AssignLegacyChannels(apiDeps); err != nil {
		return fmt.Errorf("migrate channel owners: %w", err)
	}
	dispatcher.SetRateImpactEnricher(api.BuildOHLaoRateImpactEnricher(apiDeps))

	var cleanupOnce sync.Once
	cleanup := func(srv *http.Server) {
		cleanupOnce.Do(func() {
			rootCancel()
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer shutdownCancel()
			if srv != nil {
				if err := srv.Shutdown(shutdownCtx); err != nil {
					log.Error("http shutdown error", "err", err)
				}
			}
			if err := jobRunner.Stop(shutdownCtx); err != nil {
				log.Warn("background job runner shutdown timeout", "err", err)
			}
			runtimeMgr.StopScheduler()
			cpuGuard.Stop()
			if err := apiDeps.WaitAsync(shutdownCtx); err != nil {
				log.Warn("async handler tasks shutdown timeout", "err", err)
			}
			api.CloseExternalDatabases()
			if sqlDB, err := db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
	}

	if err := sch.Start(); err != nil {
		cleanup(nil)
		return fmt.Errorf("start scheduler failed: %w", err)
	}
	if err := cpuGuard.Start(); err != nil {
		log.Warn("start cpu guard failed", "err", err)
	}

	jobRunner.RegisterPeriodic("ai_advisor", 15*time.Second, 30*time.Second, func(ctx context.Context) error {
		return api.RunScheduledAIAdvisorTick(ctx, apiDeps)
	})
	api.RegisterRuntimeHotStateJob(jobRunner, log)
	jobRunner.Start(rootCtx)

	listenHost := strings.TrimSpace(opts.ListenHost)
	addr := net.JoinHostPort(listenHost, fmt.Sprintf("%d", cfg.Server.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		cleanup(nil)
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	srv := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
			return
		}
		serveErrCh <- nil
	}()
	log.Info("http server listening", "addr", ln.Addr().String())

	var serveErr error
	select {
	case <-rootCtx.Done():
		log.Info("shutdown signal received")
	case serveErr = <-serveErrCh:
		if serveErr != nil {
			log.Error("http server error", "err", serveErr)
		}
		rootCancel()
	}

	cleanup(srv)
	log.Info("bye")
	return serveErr
}

// DefaultTrustedProxies returns the minimal loopback-only proxy allowlist
// used when server.trustedProxies is not explicitly configured.
func DefaultTrustedProxies() []string {
	return []string{"127.0.0.1/32", "::1/128"}
}
