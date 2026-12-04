package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/appserver"
	"github.com/bejix/upstream-ops/backend/config"
)

const (
	defaultDesktopPort  = 18418
	defaultDesktopTitle = "OHLao Ops"
)

func main() {
	os.Exit(runDesktopMain())
}

func runDesktopMain() int {
	runtime.LockOSThread()

	configFlag := flag.String("config", "", "path to config.yaml")
	dataDirFlag := flag.String("data-dir", "", "directory for desktop config and SQLite database")
	portableFlag := flag.Bool("portable", false, "store desktop data beside executable")
	portFlag := flag.Int("port", defaultDesktopPort, "local loopback port for desktop server")
	noWindowFlag := flag.Bool("no-window", false, "start backend without launching desktop window")
	flag.Parse()

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)

	dataDir, configPath := resolveDesktopPaths(*configFlag, *dataDirFlag, *portableFlag, exeDir)
	port := *portFlag
	if port <= 0 || port > 65535 {
		port = defaultDesktopPort
	}

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create desktop data dir failed: %v\n", err)
		return 1
	}

	lock, err := acquireInstanceLock(dataDir)
	if err != nil {
		if errors.Is(err, errInstanceAlreadyRunning) {
			if !*noWindowFlag {
				fallbackURL := fmt.Sprintf("http://127.0.0.1:%d", configuredServerPort(configPath, port))
				if existingURL, ok := waitForExistingInstanceURL(dataDir, fallbackURL, 5*time.Second); ok {
					if !focusExistingDesktopWindow(existingURL) {
						_ = openFallbackBrowser(existingURL)
					}
					return 0
				}
				fmt.Fprintln(os.Stderr, "another OHLao Ops desktop instance is already running for this data directory")
				return 1
			}
			return 0
		}
		fmt.Fprintf(os.Stderr, "acquire desktop single-instance lock failed: %v\n", err)
		return 1
	}
	defer lock.Release()
	clearDesktopInstanceState(dataDir)
	defer clearDesktopInstanceState(dataDir)

	if err := ensureDesktopConfig(configPath, dataDir, port); err != nil {
		fmt.Fprintf(os.Stderr, "init desktop config failed: %v\n", err)
		return 1
	}

	// Secondary check in case an externally launched instance is already serving
	// on the configured port without holding this dataDir lock.
	existingURL := fmt.Sprintf("http://127.0.0.1:%d", configuredServerPort(configPath, port))
	if isExistingOHLaoInstance(existingURL) {
		if !*noWindowFlag {
			if !focusExistingDesktopWindow(existingURL) {
				_ = openFallbackBrowser(existingURL)
			}
		}
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *noWindowFlag {
		err := appserver.Run(ctx, appserver.Options{
			ConfigPath:         configPath,
			ListenHost:         "127.0.0.1",
			FallbackRandomPort: true,
			DesktopMode:        true,
			OnListening: func(_listenAddr, baseURL string) {
				_ = writeDesktopInstanceState(dataDir, baseURL)
			},
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "ohlao-ops desktop failed: %v\n", err)
			return 1
		}
		return 0
	}

	profileDir := filepath.Join(dataDir, "webview-profile")
	readyURLCh := make(chan string, 1)
	serverErrCh := make(chan error, 1)

	go func() {
		serverErrCh <- appserver.Run(ctx, appserver.Options{
			ConfigPath:         configPath,
			ListenHost:         "127.0.0.1",
			FallbackRandomPort: true,
			DesktopMode:        true,
			OnListening: func(_listenAddr, baseURL string) {
				_ = writeDesktopInstanceState(dataDir, baseURL)
				select {
				case readyURLCh <- baseURL:
				default:
				}
			},
		})
	}()

	var baseURL string
	select {
	case baseURL = <-readyURLCh:
	case err := <-serverErrCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "ohlao-ops desktop failed: %v\n", err)
			return 1
		}
		return 0
	case <-ctx.Done():
		return 0
	}

	runDesktopWindow(ctx, baseURL, profileDir, stop, serverErrCh)
	stop()

	select {
	case err := <-serverErrCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "ohlao-ops desktop failed: %v\n", err)
			return 1
		}
	case <-time.After(3 * time.Second):
	}
	return 0
}

func resolvePortableBaseDir(exeDir string) string {
	cleaned := filepath.Clean(exeDir)
	slashed := filepath.ToSlash(cleaned)
	if strings.HasSuffix(slashed, ".app/Contents/MacOS") {
		return filepath.Dir(filepath.Dir(filepath.Dir(cleaned)))
	}
	return cleaned
}

func resolveDesktopPaths(configFlag, dataDirFlag string, portable bool, exeDir string) (dataDir string, configPath string) {
	if trimmedCfg := strings.TrimSpace(configFlag); trimmedCfg != "" {
		absCfg, err := filepath.Abs(trimmedCfg)
		if err != nil {
			absCfg = trimmedCfg
		}
		if trimmedDir := strings.TrimSpace(dataDirFlag); trimmedDir != "" {
			return trimmedDir, absCfg
		}
		return filepath.Dir(absCfg), absCfg
	}

	if trimmedDir := strings.TrimSpace(dataDirFlag); trimmedDir != "" {
		return trimmedDir, filepath.Join(trimmedDir, "config.yaml")
	}

	portableBase := resolvePortableBaseDir(exeDir)
	if !portable && portableBase != "" {
		if _, err := os.Stat(filepath.Join(portableBase, ".portable")); err == nil {
			portable = true
		}
	}
	if portable && portableBase != "" {
		dir := filepath.Join(portableBase, "data")
		return dir, filepath.Join(dir, "config.yaml")
	}

	if cfgBase, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgBase) != "" {
		dir := filepath.Join(cfgBase, "OHLaoOps")
		return dir, filepath.Join(dir, "config.yaml")
	}

	dir := filepath.Join(".", "data")
	return dir, filepath.Join(dir, "config.yaml")
}

func ensureDesktopConfig(configPath, dataDir string, port int) error {
	if _, err := os.Stat(configPath); err == nil {
		// Migrate legacy "OHLao Ops Desktop" title so sidebar brand renders without truncation.
		if existing, loadErr := config.LoadFile(configPath); loadErr == nil {
			if strings.TrimSpace(existing.App.Title) == "OHLao Ops Desktop" {
				existing.App.Title = defaultDesktopTitle
				_ = config.Save(configPath, existing)
			}
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	secret, err := randomHexSecret(32)
	if err != nil {
		return err
	}

	cfg := &config.Config{
		App: config.AppConfig{
			Title:              defaultDesktopTitle,
			NotificationPrefix: "[OHLao Ops] ",
			RepoURL:            "https://github.com/margetrp-hub/ohlao-ops",
			LatestReleaseURL:   "https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest",
		},
		Server: config.ServerConfig{
			Port:           port,
			Mode:           "release",
			BaseURL:        fmt.Sprintf("http://127.0.0.1:%d", port),
			TrustedProxies: []string{"127.0.0.1", "::1"},
		},
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			Path:   filepath.Join(dataDir, "ohlao-ops.db"),
		},
		Security: config.SecurityConfig{
			AppSecret: secret,
		},
		Accounting: config.AccountingConfig{}.WithDefaults(),
		Auth: config.AuthConfig{
			Enabled:         false,
			Username:        "admin",
			SessionTTLHours: 168,
		},
		Scheduler: config.SchedulerConfig{}.WithDefaults(),
		Upstream:  config.UpstreamConfig{}.WithDefaults(),
		Backup:    config.BackupConfig{}.WithDefaults(),
		Log: config.LogConfig{
			Level:  "info",
			Format: "text",
		},
	}
	cfg.Scheduler.Adaptive.Mode = "observe"
	return config.Save(configPath, cfg)
}

func randomHexSecret(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func configuredServerPort(configPath string, fallback int) int {
	cfg, err := config.LoadFile(configPath)
	if err != nil || cfg.Server.Port <= 0 {
		return fallback
	}
	return cfg.Server.Port
}

func isExistingOHLaoInstance(baseURL string) bool {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/version")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Author string `json:"author"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(payload.Author), "ohlao")
}
