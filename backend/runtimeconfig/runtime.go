package runtimeconfig

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ohlao/ohlao-ops/backend/auth"
	"github.com/ohlao/ohlao-ops/backend/channel"
	"github.com/ohlao/ohlao-ops/backend/config"
	"github.com/ohlao/ohlao-ops/backend/cpuguard"
	"github.com/ohlao/ohlao-ops/backend/notify"
	"github.com/ohlao/ohlao-ops/backend/scheduler"
	"github.com/gin-gonic/gin"
)

type SchedulerFactory func(config.SchedulerConfig, config.ProxyConfig) *scheduler.Scheduler

type Manager struct {
	mu               sync.RWMutex
	applyMu          sync.Mutex
	configPath       string
	securitySecret   string
	log              *slog.Logger
	dispatcher       *notify.Dispatcher
	channelSvc       *channel.Service
	cpuGuard         *cpuguard.Service
	schedulerFactory SchedulerFactory
	auth             *auth.Service
	scheduler        *scheduler.Scheduler
	stopped          bool
	proxyConfig      config.ProxyConfig
	upstreamConfig   config.UpstreamConfig
}

type ApplyResult struct {
	AppliedSections []string `json:"applied_sections"`
	Message         string   `json:"message"`
}

func New(
	configPath string,
	securitySecret string,
	log *slog.Logger,
	dispatcher *notify.Dispatcher,
	channelSvc *channel.Service,
	cpuGuard *cpuguard.Service,
	authSvc *auth.Service,
	schedulerSvc *scheduler.Scheduler,
	proxyConfig config.ProxyConfig,
	upstreamConfig config.UpstreamConfig,
	schedulerFactory SchedulerFactory,
) *Manager {
	return &Manager{
		configPath:       configPath,
		securitySecret:   securitySecret,
		log:              log,
		dispatcher:       dispatcher,
		channelSvc:       channelSvc,
		cpuGuard:         cpuGuard,
		schedulerFactory: schedulerFactory,
		auth:             authSvc,
		scheduler:        schedulerSvc,
		proxyConfig:      proxyConfig,
		upstreamConfig:   upstreamConfig.WithDefaults(),
	}
}

func (m *Manager) ConfigPath() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configPath
}

func (m *Manager) CurrentAuth() *auth.Service {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.auth
}

func (m *Manager) CurrentProxy() config.ProxyConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.proxyConfig
}

func (m *Manager) CurrentUpstream() config.UpstreamConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.upstreamConfig
}

// StopScheduler stops the currently active scheduler owned by the manager and
// marks the manager stopped so subsequent reloads cannot spawn new schedulers.
func (m *Manager) StopScheduler() {
	if m == nil {
		return
	}
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	m.stopped = true
	sch := m.scheduler
	m.scheduler = nil
	m.mu.Unlock()

	if sch != nil {
		sch.Stop()
	}
}

func (m *Manager) AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if auth.IsPublicPath(c.FullPath(), c.Request.URL.Path) {
			c.Next()
			return
		}
		svc := m.CurrentAuth()
		if svc == nil {
			c.Next()
			return
		}
		svc.Middleware()(c)
	}
}

func (m *Manager) ApplyFromFile() (*ApplyResult, error) {
	// Serialize reload operations so concurrent calls cannot leak orphaned
	// schedulers or overwrite newer configuration with stale reads.
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.RLock()
	if m.stopped {
		m.mu.RUnlock()
		return nil, errors.New("runtime manager is stopped")
	}
	path := m.configPath
	secret := m.securitySecret
	dispatcher := m.dispatcher
	channelSvc := m.channelSvc
	cpuGuard := m.cpuGuard
	factory := m.schedulerFactory
	oldScheduler := m.scheduler
	m.mu.RUnlock()

	cfg, err := config.LoadRuntime(path)
	if err != nil {
		return nil, err
	}

	authSvc, err := buildAuth(cfg.Auth, secret)
	if err != nil {
		return nil, err
	}

	if dispatcher != nil {
		dispatcher.UpdatePolicy(BuildNotifyPolicy(cfg))
		dispatcher.UpdateProxyConfig(cfg.Proxy)
	}
	if channelSvc != nil {
		channelSvc.UpdateProxyConfig(cfg.Proxy)
		channelSvc.UpdateUpstreamConfig(cfg.Upstream)
	}

	var newScheduler *scheduler.Scheduler
	if factory != nil {
		newScheduler = factory(cfg.Scheduler, cfg.Proxy)
		if err := newScheduler.Start(); err != nil {
			return nil, err
		}
	}
	if cpuGuard != nil {
		guard := cfg.Scheduler.CPUGuard
		if err := cpuGuard.UpdateConfig(cpuguard.Config{
			Enabled:         guard.Enabled,
			IntervalSeconds: guard.IntervalSeconds,
			CPUThreshold:    guard.CPUThreshold,
			LoadThreshold:   guard.LoadThreshold,
			CooldownSeconds: guard.CooldownSeconds,
			RetentionDays:   guard.RetentionDays,
		}); err != nil {
			if newScheduler != nil {
				newScheduler.Stop()
			}
			return nil, err
		}
	}

	m.mu.Lock()
	m.auth = authSvc
	if newScheduler != nil {
		m.scheduler = newScheduler
	}
	m.proxyConfig = cfg.Proxy
	m.upstreamConfig = cfg.Upstream.WithDefaults()
	m.mu.Unlock()

	if newScheduler != nil && oldScheduler != nil {
		oldScheduler.Stop()
	}

	if m.log != nil {
		m.log.Info("runtime config applied",
			"sections", []string{"app", "auth", "scheduler", "cpu_guard", "notifications", "retention", "proxy", "upstream"},
			"config_path", path,
		)
	}

	return &ApplyResult{
		AppliedSections: []string{"app", "auth", "scheduler", "cpu_guard", "notifications", "retention", "proxy", "upstream"},
		Message:         "app、auth、scheduler、cpu_guard、notifications、retention、proxy、upstream 已立即生效",
	}, nil
}

// BuildNotifyPolicy converts application config into a normalized notify.Policy
// shared by startup wiring and hot-reload application.
func BuildNotifyPolicy(cfg *config.Config) notify.Policy {
	if cfg == nil {
		return notify.Policy{}
	}
	return notify.Policy{
		NotificationPrefix:                       cfg.App.NotificationPrefix,
		BatchRateChanges:                         cfg.Notifications.BatchRateChanges,
		MinChangePct:                             cfg.Notifications.MinChangePct,
		BalanceLowEnabled:                        cfg.Notifications.BalanceLowEnabled,
		BalanceLowCooldown:                       time.Duration(cfg.Notifications.BalanceLowCooldownMinutes) * time.Minute,
		RateMarginInversionCooldown:              time.Duration(cfg.Notifications.RateMarginInversionCooldownMinutes) * time.Minute,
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
		SecurityAlertCooldown:                    time.Duration(cfg.Notifications.SecurityAlertCooldownMinutes) * time.Minute,
		AutopilotAlertCooldown:                   time.Duration(cfg.Notifications.AutopilotAlertCooldownMinutes) * time.Minute,
		QuietHoursEnabled:                        cfg.Notifications.QuietHoursEnabled,
		QuietHoursStart:                          cfg.Notifications.QuietHoursStart,
		QuietHoursEnd:                            cfg.Notifications.QuietHoursEnd,
		RelevanceFilterEnabled:                   cfg.Notifications.RelevanceFilterEnabled,
		PublicBaseURL:                            cfg.Server.BaseURL,
		SendMaxAttempts:                          cfg.Notifications.SendMaxAttempts,
	}
}

func buildAuth(cfg config.AuthConfig, securitySecret string) (*auth.Service, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	tokenSecret := cfg.TokenSecret
	if tokenSecret == "" {
		tokenSecret = securitySecret
	}
	svc, err := auth.NewWithViewer(
		cfg.Username,
		cfg.Password,
		cfg.ViewerUsername,
		cfg.ViewerPassword,
		tokenSecret,
		time.Duration(cfg.SessionTTLHours)*time.Hour,
	)
	if err != nil {
		return nil, fmt.Errorf("init auth: %w", err)
	}
	return svc, nil
}
