package main

import (
	"path/filepath"
	"testing"

	"github.com/bejix/upstream-ops/backend/config"
)

func TestEnsureDesktopConfigCreatesSecureSQLiteDefaults(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")

	if err := ensureDesktopConfig(cfgPath, dir, 18418); err != nil {
		t.Fatalf("ensureDesktopConfig: %v", err)
	}

	cfg, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.App.Title != "OHLao Ops" {
		t.Fatalf("app.title = %q, want %q", cfg.App.Title, "OHLao Ops")
	}
	if cfg.Database.Driver != "sqlite" {
		t.Fatalf("database.driver = %q, want sqlite", cfg.Database.Driver)
	}
	if cfg.Auth.Enabled {
		t.Fatal("expected auth.enabled = false for loopback desktop mode")
	}
	if len(cfg.Security.AppSecret) != 64 {
		t.Fatalf("appSecret len = %d, want 64 hex chars", len(cfg.Security.AppSecret))
	}
	if cfg.Scheduler.Adaptive.Mode != "observe" {
		t.Fatalf("adaptive.mode = %q, want observe", cfg.Scheduler.Adaptive.Mode)
	}
	if cfg.Accounting.DefaultQuotaCNYRate != 1.0 || cfg.Accounting.LocalQuotaCNYRate != 1.0 || cfg.Accounting.OfficialUSDCNYRate != 7.25 {
		t.Fatalf("unexpected accounting defaults: %+v", cfg.Accounting)
	}

	// Verify legacy "OHLao Ops Desktop" title auto-migrates to "OHLao Ops".
	cfg.App.Title = "OHLao Ops Desktop"
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save legacy config: %v", err)
	}
	if err := ensureDesktopConfig(cfgPath, dir, 18418); err != nil {
		t.Fatalf("ensureDesktopConfig migrate: %v", err)
	}
	migrated, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile migrated: %v", err)
	}
	if migrated.App.Title != "OHLao Ops" {
		t.Fatalf("migrated app.title = %q, want %q", migrated.App.Title, "OHLao Ops")
	}
}

func TestResolveDesktopPathsPortableAndCustomDataDir(t *testing.T) {
	dir, cfg := resolveDesktopPaths("", "", true, filepath.Join("opt", "ohlao"))
	if dir != filepath.Join("opt", "ohlao", "data") || cfg != filepath.Join("opt", "ohlao", "data", "config.yaml") {
		t.Fatalf("portable paths mismatch: dir=%q cfg=%q", dir, cfg)
	}

	customDir, customCfg := resolveDesktopPaths("", filepath.Join("tmp", "ops-desktop"), false, "")
	if customDir != filepath.Join("tmp", "ops-desktop") || customCfg != filepath.Join("tmp", "ops-desktop", "config.yaml") {
		t.Fatalf("custom dir mismatch: dir=%q cfg=%q", customDir, customCfg)
	}
}

func TestResolveDesktopPathsMacOSAppBundlePortable(t *testing.T) {
	bundleExecDir := filepath.Join("/opt", "apps", "OHLao Ops.app", "Contents", "MacOS")
	dir, cfg := resolveDesktopPaths("", "", true, bundleExecDir)
	wantDir := filepath.Join("/opt", "apps", "data")
	wantCfg := filepath.Join(wantDir, "config.yaml")
	if dir != wantDir || cfg != wantCfg {
		t.Fatalf("macOS bundle portable mismatch: dir=%q cfg=%q, want dir=%q cfg=%q", dir, cfg, wantDir, wantCfg)
	}
}
