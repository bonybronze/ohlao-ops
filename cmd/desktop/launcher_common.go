package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type windowLaunchMode int

const (
	windowModeDedicatedApp windowLaunchMode = iota
	windowModeFallbackBrowser
	windowModeFailed
)

func launchChromiumAppWindow(baseURL, profileDir string, onWindowClosed func()) windowLaunchMode {
	return launchChromiumAppWindowWith(baseURL, profileDir, onWindowClosed, findChromiumBinary, openFallbackBrowser)
}

func launchChromiumAppWindowWith(
	baseURL, profileDir string,
	onWindowClosed func(),
	findBin func() string,
	openFallback func(string) error,
) windowLaunchMode {
	browserBin := findBin()
	if browserBin != "" {
		_ = os.MkdirAll(profileDir, 0o755)
		args := []string{
			"--app=" + baseURL,
			"--user-data-dir=" + profileDir,
			"--window-size=1440,920",
			"--no-first-run",
			"--no-default-browser-check",
		}
		cmd := exec.Command(browserBin, args...)
		startedAt := time.Now()
		if err := cmd.Start(); err == nil {
			go func() {
				waitErr := cmd.Wait()
				// Chromium immediately hands off and exits (<2s) when another browser
				// process already owns the profile; only trigger shutdown after a real
				// dedicated app window closes or if the child process crashed immediately.
				if onWindowClosed != nil && (time.Since(startedAt) >= 2*time.Second || waitErr != nil) {
					onWindowClosed()
				}
			}()
			return windowModeDedicatedApp
		}
	}
	if err := openFallback(baseURL); err != nil {
		if onWindowClosed != nil {
			onWindowClosed()
		}
		return windowModeFailed
	}
	return windowModeFallbackBrowser
}

func findChromiumBinary() string {
	switch runtime.GOOS {
	case "windows":
		candidates := []string{}
		for _, envName := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			root := strings.TrimSpace(os.Getenv(envName))
			if root == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(root, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(root, "Chromium", "Application", "chrome.exe"),
			)
		}
		for _, path := range candidates {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
		for _, name := range []string{"msedge", "chrome", "chromium"} {
			if path, err := exec.LookPath(name); err == nil {
				return path
			}
		}
	case "darwin":
		appRoots := []string{filepath.Join("/", "Applications")}
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			appRoots = append(appRoots, filepath.Join(home, "Applications"))
		}
		candidates := make([]string, 0, len(appRoots)*4)
		for _, root := range appRoots {
			candidates = append(candidates,
				filepath.Join(root, "Microsoft Edge.app", "Contents", "MacOS", "Microsoft Edge"),
				filepath.Join(root, "Google Chrome.app", "Contents", "MacOS", "Google Chrome"),
				filepath.Join(root, "Brave Browser.app", "Contents", "MacOS", "Brave Browser"),
				filepath.Join(root, "Chromium.app", "Contents", "MacOS", "Chromium"),
			)
		}
		for _, path := range candidates {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
	default:
		for _, name := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser", "brave-browser"} {
			if path, err := exec.LookPath(name); err == nil {
				return path
			}
		}
	}
	return ""
}

func openFallbackBrowser(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	case "darwin":
		cmd = exec.Command("open", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	return cmd.Start()
}
