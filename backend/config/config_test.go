package config

import (
	"path/filepath"
	"testing"
)

func TestAuthEnvironmentPrecedence(t *testing.T) {
	for _, key := range []string{"AUTH_ENABLED", "ADMIN_USERNAME", "ADMIN_PASSWORD", "AUTH_TOKEN_SECRET", "AUTH_SESSIONTTLHOURS", "AUTH_USERNAME", "AUTH_PASSWORD", "AUTH_TOKENSECRET"} {
		t.Setenv(key, "")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	fileAuth := AuthConfig{Enabled: true, Username: "file-user", Password: "file-password", TokenSecret: "file-secret", SessionTTLHours: 24}
	if err := Save(path, &Config{Auth: fileAuth}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		env  map[string]string
		want AuthConfig
	}{
		{name: "file only", want: fileAuth},
		{name: "explicit environment disable", env: map[string]string{"AUTH_ENABLED": "false"}, want: AuthConfig{Enabled: false, Username: "file-user", Password: "file-password", TokenSecret: "file-secret", SessionTTLHours: 24}},
		{name: "legacy aliases retain precedence", env: map[string]string{"AUTH_USERNAME": "alias-user", "ADMIN_USERNAME": "admin-user", "AUTH_PASSWORD": "alias-password", "ADMIN_PASSWORD": "admin-password", "AUTH_TOKENSECRET": "alias-secret", "AUTH_TOKEN_SECRET": "admin-secret"}, want: AuthConfig{Enabled: true, Username: "alias-user", Password: "alias-password", TokenSecret: "alias-secret", SessionTTLHours: 24}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			for name, loader := range map[string]func(string) (*Config, error){"startup": Load, "runtime": LoadRuntime} {
				cfg, err := loader(path)
				if err != nil || cfg.Auth != tc.want {
					t.Fatalf("%s auth differs from expected ownership: %v", name, err)
				}
			}
			stored, err := LoadFile(path)
			if err != nil || stored.Auth != fileAuth {
				t.Fatalf("file view must remain independent of environment: %v", err)
			}
		})
	}
}

func TestLoadAppliesUpstreamDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Upstream.TimeoutSeconds != DefaultUpstreamTimeoutSeconds {
		t.Fatalf("timeout seconds = %d", cfg.Upstream.TimeoutSeconds)
	}
	if cfg.Upstream.UserAgent != DefaultUpstreamUserAgent {
		t.Fatalf("user agent = %q", cfg.Upstream.UserAgent)
	}
}

func TestLoadEnablesAdminAuthByDefault(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if !cfg.Auth.Enabled {
		t.Fatal("admin authentication must be enabled by default")
	}
}

func TestUpstreamConfigWithDefaultsKeepsCustomUserAgent(t *testing.T) {
	cfg := UpstreamConfig{
		TimeoutSeconds: 0,
		UserAgent:      "custom-agent",
	}.WithDefaults()
	if cfg.TimeoutSeconds != DefaultUpstreamTimeoutSeconds {
		t.Fatalf("timeout seconds = %d", cfg.TimeoutSeconds)
	}
	if cfg.UserAgent != "custom-agent" {
		t.Fatalf("user agent = %q", cfg.UserAgent)
	}
}

func TestLoadAppliesAdaptiveDispatchDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	adaptive := cfg.Scheduler.Adaptive
	if !adaptive.Enabled || adaptive.Mode != "observe" || adaptive.Preset != "balanced" || adaptive.Cron != "*/30 * * * * *" || adaptive.ConfirmationSeconds != 60 {
		t.Fatalf("unexpected adaptive defaults: %#v", adaptive)
	}
	if !adaptive.AutoPriority || !adaptive.AutoPause || !adaptive.AutoRecover || !adaptive.BalanceGuardEnabled {
		t.Fatalf("adaptive automation defaults are disabled: %#v", adaptive)
	}
	if adaptive.HalfOpenProbeEnabled {
		t.Fatalf("halfOpenProbeEnabled should default to false, got true: %#v", adaptive)
	}
	if adaptive.MinAvailablePerGroup != 2 || !adaptive.QueueGuardEnabled || adaptive.QueueDepthThreshold != 100 {
		t.Fatalf("adaptive capacity guard defaults are invalid: %#v", adaptive)
	}
	if adaptive.GuardRecoveryMargin != 0.01 {
		t.Fatalf("rate guard recovery margin = %g", adaptive.GuardRecoveryMargin)
	}
}

func TestAdaptiveDispatchKeepsRateGuardRecoveryMargin(t *testing.T) {
	adaptive := AdaptiveDispatchConfig{GuardRecoveryMargin: 0.025}.WithDefaults()
	if adaptive.GuardRecoveryMargin != 0.025 {
		t.Fatalf("rate guard recovery margin = %g", adaptive.GuardRecoveryMargin)
	}
}

func TestAdaptiveDispatchLegacyShadowModeDowngradesToObserve(t *testing.T) {
	adaptive := AdaptiveDispatchConfig{Mode: "shadow"}.WithDefaults()
	if adaptive.Mode != "observe" {
		t.Fatalf("mode = %q, want observe", adaptive.Mode)
	}
}

func TestAdaptiveDispatchProfitProfileIsPreserved(t *testing.T) {
	adaptive := AdaptiveDispatchConfig{PriorityProfile: "profit"}.WithDefaults()
	if adaptive.PriorityProfile != "profit" {
		t.Fatalf("priority profile = %q, want profit", adaptive.PriorityProfile)
	}
}

func TestAdaptiveDispatchDefaultsToProfitProfile(t *testing.T) {
	adaptive := AdaptiveDispatchConfig{}.WithDefaults()
	if adaptive.PriorityProfile != "profit" {
		t.Fatalf("priority profile = %q, want profit", adaptive.PriorityProfile)
	}
}

func TestLoadAppliesCPUGuardDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	guard := cfg.Scheduler.CPUGuard
	if !guard.Enabled || guard.IntervalSeconds != 60 || guard.CPUThreshold != 85 || guard.LoadThreshold != 3.2 {
		t.Fatalf("unexpected cpu guard defaults: %#v", guard)
	}
	if guard.CooldownSeconds != 300 || guard.RetentionDays != 7 {
		t.Fatalf("unexpected cpu guard retention defaults: %#v", guard)
	}
}

func TestLoadAppliesBeijingDailyReconciliationDefault(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Scheduler.DailyReconcileCron != "0 1 3 * * *" {
		t.Fatalf("daily reconcile cron = %q", cfg.Scheduler.DailyReconcileCron)
	}
	if cfg.Scheduler.DailyAccountingCron != "0 1 0 * * *" {
		t.Fatalf("daily accounting cron = %q", cfg.Scheduler.DailyAccountingCron)
	}
	if cfg.Scheduler.Retention.UsageRecordsCleanupCron != "0 25 4 * * *" || cfg.Scheduler.Retention.UsageRecordsDays != 7 {
		t.Fatalf("usage record retention defaults = %#v", cfg.Scheduler.Retention)
	}
	if cfg.Scheduler.Retention.AIAdvisorRunsDays != 14 || cfg.Scheduler.Retention.DispatchEventsDays != 14 || cfg.Scheduler.Retention.CaptchaSnapshotsDays != 30 {
		t.Fatalf("extended retention defaults = %#v", cfg.Scheduler.Retention)
	}
}

func TestLoadAppliesNotificationRiskDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if !cfg.Notifications.BalanceLowEnabled {
		t.Fatal("balance low alerts should remain enabled by default")
	}
	if cfg.Notifications.BalanceBurnRateEnabled || cfg.Notifications.ActiveGroupBalanceRiskEnabled {
		t.Fatalf("new paid-channel risk alerts must require explicit enablement: %#v", cfg.Notifications)
	}
	if cfg.Notifications.SecurityAlertCooldownMinutes != 15 {
		t.Fatalf("SecurityAlertCooldownMinutes = %d, want 15", cfg.Notifications.SecurityAlertCooldownMinutes)
	}
}

func TestModelSyncCronDefaultAndExplicitDisable(t *testing.T) {
	cfgDefault, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile default: %v", err)
	}
	if cfgDefault.Scheduler.ModelSyncCron != "0 23 */6 * * *" {
		t.Fatalf("default ModelSyncCron = %q, want 0 23 */6 * * *", cfgDefault.Scheduler.ModelSyncCron)
	}
	path := filepath.Join(t.TempDir(), "disabled-model-sync.yaml")
	cfgDefault.Scheduler.ModelSyncCron = ""
	if err := Save(path, cfgDefault); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile disabled: %v", err)
	}
	if loaded.Scheduler.ModelSyncCron != "" {
		t.Fatalf("explicit empty ModelSyncCron was clobbered to %q", loaded.Scheduler.ModelSyncCron)
	}
}

func TestModelPlazaCronDefaultAndExplicitDisable(t *testing.T) {
	// Unset modelPlazaCron defaults to hourly schedule.
	cfgDefault, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile default: %v", err)
	}
	if cfgDefault.Scheduler.ModelPlazaCron != "0 41 * * * *" {
		t.Fatalf("default ModelPlazaCron = %q, want 0 41 * * * *", cfgDefault.Scheduler.ModelPlazaCron)
	}

	// Explicit empty string disables automatic model plaza sync and survives Save + LoadFile.
	path := filepath.Join(t.TempDir(), "disabled.yaml")
	cfgDefault.Scheduler.ModelPlazaCron = ""
	if err := Save(path, cfgDefault); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile disabled: %v", err)
	}
	if loaded.Scheduler.ModelPlazaCron != "" {
		t.Fatalf("explicit empty ModelPlazaCron was clobbered to %q", loaded.Scheduler.ModelPlazaCron)
	}
}
