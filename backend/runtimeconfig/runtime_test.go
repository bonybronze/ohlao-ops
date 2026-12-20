package runtimeconfig

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/scheduler"
	"github.com/gin-gonic/gin"
)

type fakeHTTPConfigConnector struct {
	cfg connector.HTTPConfig
}

func (f *fakeHTTPConfigConnector) SetHTTPConfig(cfg connector.HTTPConfig) {
	f.cfg = cfg
}

func TestApplyFromFileUpdatesUpstreamConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{
		Scheduler: config.SchedulerConfig{
			BalanceCron: "",
			RateCron:    "",
			Retention:   config.RetentionConfig{Cron: ""},
		},
		Upstream: config.UpstreamConfig{
			TimeoutSeconds: 45,
			UserAgent:      "custom-agent",
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	channelSvc := channel.NewService(nil, nil, nil, nil, nil, nil)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := New(
		path,
		"",
		log,
		nil,
		channelSvc,
		nil,
		nil,
		nil,
		config.ProxyConfig{},
		config.UpstreamConfig{},
		func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
			return scheduler.New(scfg, nil, nil, nil, nil, nil, nil, nil, pcfg, log)
		},
	)

	result, err := mgr.ApplyFromFile()
	if err != nil {
		t.Fatalf("ApplyFromFile: %v", err)
	}
	if len(result.AppliedSections) == 0 {
		t.Fatalf("applied sections empty")
	}
	if got := mgr.CurrentUpstream(); got.TimeoutSeconds != 45 || got.UserAgent != "custom-agent" {
		t.Fatalf("current upstream = %#v", got)
	}

	conn := &fakeHTTPConfigConnector{}
	channelSvc.ApplyHTTPConfig(conn)
	if conn.cfg.Timeout != 45*time.Second {
		t.Fatalf("timeout = %s", conn.cfg.Timeout)
	}
	if conn.cfg.UserAgent != "custom-agent" {
		t.Fatalf("user agent = %q", conn.cfg.UserAgent)
	}
}

func TestAuthMiddlewareKeepsMachineReadOnlyPathsReachable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authSvc, err := auth.New("admin", "secret-password", "token-secret", time.Hour)
	if err != nil {
		t.Fatalf("new auth service: %v", err)
	}
	mgr := &Manager{auth: authSvc}
	router := gin.New()
	router.Use(mgr.AuthMiddleware())
	router.GET("/api/ohlao/group-status", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/ohlao/affiliate/summary", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/ohlao/runtime", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	groupStatus := httptest.NewRecorder()
	router.ServeHTTP(groupStatus, httptest.NewRequest(http.MethodGet, "/api/ohlao/group-status", nil))
	if groupStatus.Code != http.StatusNoContent {
		t.Fatalf("group status code = %d, want %d", groupStatus.Code, http.StatusNoContent)
	}
	affiliateSummary := httptest.NewRecorder()
	router.ServeHTTP(affiliateSummary, httptest.NewRequest(http.MethodGet, "/api/ohlao/affiliate/summary", nil))
	if affiliateSummary.Code != http.StatusNoContent {
		t.Fatalf("affiliate summary code = %d, want %d", affiliateSummary.Code, http.StatusNoContent)
	}

	runtime := httptest.NewRecorder()
	router.ServeHTTP(runtime, httptest.NewRequest(http.MethodGet, "/api/ohlao/runtime", nil))
	if runtime.Code != http.StatusUnauthorized {
		t.Fatalf("runtime code = %d, want %d", runtime.Code, http.StatusUnauthorized)
	}
}

func TestApplyFromFileAuthFailureAndRecovery(t *testing.T) {
	for _, key := range []string{"AUTH_ENABLED", "ADMIN_USERNAME", "ADMIN_PASSWORD", "AUTH_TOKEN_SECRET", "AUTH_SESSIONTTLHOURS", "AUTH_USERNAME", "AUTH_PASSWORD", "AUTH_TOKENSECRET"} {
		t.Setenv(key, "")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Username: "admin", Password: "file-password", SessionTTLHours: 24}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := New(path, "app-secret", log, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{},
		func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
			scfg.BalanceCron, scfg.RateCron, scfg.DailyReconcileCron = "", "", ""
			svc := scheduler.New(scfg, nil, nil, nil, nil, nil, nil, nil, pcfg, log)
			t.Cleanup(svc.Stop)
			return svc
		})
	for _, step := range []struct {
		name     string
		enabled  bool
		password string
		wantErr  bool
	}{
		{"enable from file", true, "file-password", false},
		{"incomplete credentials retain active auth", true, "", true},
		{"repair credentials", true, "file-password", false},
		{"explicit file disable without environment", false, "file-password", false},
	} {
		t.Run(step.name, func(t *testing.T) {
			cfg.Auth.Enabled, cfg.Auth.Password = step.enabled, step.password
			if err := config.Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			previous := mgr.CurrentAuth()
			_, err := mgr.ApplyFromFile()
			if (err != nil) != step.wantErr {
				t.Fatalf("ApplyFromFile: %v", err)
			}
			if step.wantErr {
				if mgr.CurrentAuth() != previous || previous == nil {
					t.Fatal("invalid credentials replaced working auth")
				}
			} else if (mgr.CurrentAuth() != nil) != step.enabled {
				t.Fatal("file-owned auth did not take effect")
			}
		})
	}
}

func TestBuildNotifyPolicyIncludesRateMarginInversionCooldown(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{NotificationPrefix: "OPS"},
		Notifications: config.NotificationsConfig{
			RateMarginInversionCooldownMinutes: 45,
			BalanceLowCooldownMinutes:          60,
			SecurityAlertCooldownMinutes:       25,
			SendMaxAttempts:                    3,
		},
	}
	policy := BuildNotifyPolicy(cfg)
	if policy.RateMarginInversionCooldown != 45*time.Minute {
		t.Fatalf("RateMarginInversionCooldown = %v, want 45m", policy.RateMarginInversionCooldown)
	}
	if policy.SecurityAlertCooldown != 25*time.Minute {
		t.Fatalf("SecurityAlertCooldown = %v, want 25m", policy.SecurityAlertCooldown)
	}
	if policy.BalanceLowCooldown != 60*time.Minute || policy.NotificationPrefix != "OPS" || policy.SendMaxAttempts != 3 {
		t.Fatalf("unexpected built policy: %+v", policy)
	}
}

func TestApplyFromFileConcurrent(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(cfgPath, &config.Config{
		App: config.AppConfig{Title: "Concurrent"},
		Scheduler: config.SchedulerConfig{
			BalanceCron: "0 */15 * * * *",
			RateCron:    "0 */30 * * * *",
		},
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	var mu sync.Mutex
	var created []*scheduler.Scheduler
	factory := func(sc config.SchedulerConfig, pc config.ProxyConfig) *scheduler.Scheduler {
		s := scheduler.New(sc, nil, nil, nil, nil, nil, nil, nil, pc, slog.New(slog.NewTextHandler(io.Discard, nil)))
		mu.Lock()
		created = append(created, s)
		mu.Unlock()
		return s
	}

	mgr := New(cfgPath, "unit-secret", slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, factory)
	t.Cleanup(func() {
		mu.Lock()
		list := append([]*scheduler.Scheduler(nil), created...)
		mu.Unlock()
		for _, s := range list {
			s.Stop()
		}
	})

	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := mgr.ApplyFromFile()
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ApplyFromFile error: %v", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(created) != callers {
		t.Fatalf("created schedulers = %d, want %d", len(created), callers)
	}
}

func TestStopSchedulerStopsReloadedSchedulerAndBlocksFurtherReloads(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(cfgPath, &config.Config{
		App: config.AppConfig{Title: "ReloadStop"},
		Scheduler: config.SchedulerConfig{
			BalanceCron: "0 */15 * * * *",
			RateCron:    "0 */30 * * * *",
		},
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	initial := scheduler.New(config.SchedulerConfig{BalanceCron: "0 */15 * * * *"}, nil, nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, log)
	if err := initial.Start(); err != nil {
		t.Fatalf("start initial scheduler: %v", err)
	}

	var reloaded *scheduler.Scheduler
	factory := func(sc config.SchedulerConfig, pc config.ProxyConfig) *scheduler.Scheduler {
		s := scheduler.New(sc, nil, nil, nil, nil, nil, nil, nil, pc, log)
		reloaded = s
		return s
	}

	mgr := New(cfgPath, "unit-secret", log, nil, nil, nil, nil, initial, config.ProxyConfig{}, config.UpstreamConfig{}, factory)
	if _, err := mgr.ApplyFromFile(); err != nil {
		t.Fatalf("ApplyFromFile: %v", err)
	}
	if reloaded == nil || reloaded == initial {
		t.Fatal("expected reloaded scheduler to be created")
	}
	if !initial.Stopped() {
		t.Fatal("expected initial scheduler to be stopped after reload")
	}
	if reloaded.Stopped() {
		t.Fatal("expected reloaded scheduler to still be running before StopScheduler")
	}

	mgr.StopScheduler()
	if !reloaded.Stopped() {
		t.Fatal("expected StopScheduler to stop the reloaded scheduler")
	}
	if _, err := mgr.ApplyFromFile(); err == nil {
		t.Fatal("expected ApplyFromFile after StopScheduler to fail")
	}
}
