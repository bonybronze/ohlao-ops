package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errInstanceAlreadyRunning = errors.New("another OHLao Ops desktop instance is already running")

type desktopInstanceState struct {
	PID       int       `json:"pid"`
	BaseURL   string    `json:"base_url"`
	Port      int       `json:"port"`
	UpdatedAt time.Time `json:"updated_at"`
}

func desktopLockPath(dataDir string) string {
	return filepath.Join(dataDir, "desktop.lock")
}

func desktopStatePath(dataDir string) string {
	return filepath.Join(dataDir, "desktop.state.json")
}

func writeDesktopInstanceState(dataDir, baseURL string) error {
	if strings.TrimSpace(dataDir) == "" || strings.TrimSpace(baseURL) == "" {
		return nil
	}
	port := 0
	if u, err := url.Parse(baseURL); err == nil {
		if _, p, err := net.SplitHostPort(u.Host); err == nil {
			if parsedPort, err := strconv.Atoi(p); err == nil {
				port = parsedPort
			}
		}
	}
	payload, err := json.Marshal(desktopInstanceState{
		PID:       os.Getpid(),
		BaseURL:   strings.TrimRight(baseURL, "/"),
		Port:      port,
		UpdatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	statePath := desktopStatePath(dataDir)
	tmpPath := statePath + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, statePath); err != nil {
		_ = os.Remove(tmpPath)
		return os.WriteFile(statePath, payload, 0o600)
	}
	return nil
}

func readDesktopInstanceState(dataDir string) (*desktopInstanceState, error) {
	raw, err := os.ReadFile(desktopStatePath(dataDir))
	if err != nil {
		return nil, err
	}
	var st desktopInstanceState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func clearDesktopInstanceState(dataDir string) {
	if strings.TrimSpace(dataDir) == "" {
		return
	}
	_ = os.Remove(desktopStatePath(dataDir))
}

// waitForExistingInstanceURL resolves the active instance's HTTP base URL from
// the state file (handling random fallback ports and startup migrations) or the
// configured fallback URL within the given timeout.
func waitForExistingInstanceURL(dataDir, fallbackURL string, timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if st, err := readDesktopInstanceState(dataDir); err == nil && strings.TrimSpace(st.BaseURL) != "" {
			if isExistingOHLaoInstance(st.BaseURL) {
				return st.BaseURL, true
			}
		}
		if strings.TrimSpace(fallbackURL) != "" && isExistingOHLaoInstance(fallbackURL) {
			return strings.TrimRight(fallbackURL, "/"), true
		}
		if !time.Now().Before(deadline) {
			return "", false
		}
		time.Sleep(150 * time.Millisecond)
	}
}
