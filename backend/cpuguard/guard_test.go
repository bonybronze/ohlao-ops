package cpuguard

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConfigDefaults(t *testing.T) {
	cfg := (Config{}).withDefaults()
	if cfg.IntervalSeconds != 60 || cfg.CPUThreshold != 85 || cfg.LoadThreshold != 3.2 {
		t.Fatalf("unexpected defaults: %#v", cfg)
	}
	if cfg.CooldownSeconds != 300 || cfg.RetentionDays != 7 {
		t.Fatalf("unexpected retention defaults: %#v", cfg)
	}
}

func TestDockerCPUPercent(t *testing.T) {
	var stats dockerStats
	stats.CPUStats.CPUUsage.TotalUsage = 300
	stats.CPUStats.SystemCPUUsage = 1_300
	stats.CPUStats.OnlineCPUs = 1
	stats.PreCPUStats.CPUUsage.TotalUsage = 100
	stats.PreCPUStats.SystemCPUUsage = 900
	if got := dockerCPUPercent(stats); got != 50 {
		t.Fatalf("cpu percent = %v, want 50", got)
	}
}

func TestDockerStatsPathUsesNonStreamingSample(t *testing.T) {
	const want = "/containers/container-id/stats?stream=false"
	if got := dockerStatsPath("container-id"); got != want {
		t.Fatalf("docker stats path = %q, want %q", got, want)
	}
}

func TestPruneRemovesExpiredSnapshots(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "20200101T000000Z")
	newer := filepath.Join(dir, time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newer, 0o755); err != nil {
		t.Fatal(err)
	}
	service := New(Config{RetentionDays: 7}, dir, nil)
	if err := service.prune(time.Now(), service.currentConfig()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old snapshot still exists: %v", err)
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatalf("new snapshot removed: %v", err)
	}
}

func TestUpdateConfigChangesLiveStatus(t *testing.T) {
	service := New(Config{Enabled: false}, t.TempDir(), nil)
	if err := service.UpdateConfig(Config{
		Enabled:         true,
		IntervalSeconds: 120,
		CPUThreshold:    72,
		LoadThreshold:   2.5,
		CooldownSeconds: 600,
		RetentionDays:   14,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Stop)
	status := service.Status()
	if !status.Enabled || !status.Running || status.IntervalSeconds != 120 || status.CPUThreshold != 72 || status.LoadThreshold != 2.5 {
		t.Fatalf("unexpected updated status: %#v", status)
	}
	if err := service.UpdateConfig(Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	status = service.Status()
	if status.Enabled || status.Running {
		t.Fatalf("disabled service still active: %#v", status)
	}
}

func TestServiceLifecycleConcurrent(t *testing.T) {
	service := New(Config{Enabled: true, IntervalSeconds: 60}, t.TempDir(), nil)
	t.Cleanup(service.Stop)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				switch (idx + j) % 3 {
				case 0:
					service.Start()
				case 1:
					_ = service.UpdateConfig(Config{
						Enabled:         (idx+j)%2 == 0,
						IntervalSeconds: 60 + j,
						CPUThreshold:    80,
						LoadThreshold:   3.0,
					})
				case 2:
					_ = service.Status()
				}
			}
		}(i)
	}
	wg.Wait()
	service.Stop()
}
