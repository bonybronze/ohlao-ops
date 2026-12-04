package appserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/gin-gonic/gin"
)

func TestDefaultTrustedProxiesRestrictsRFC1918(t *testing.T) {
	proxies := DefaultTrustedProxies()
	if len(proxies) != 2 || proxies[0] != "127.0.0.1/32" || proxies[1] != "::1/128" {
		t.Fatalf("DefaultTrustedProxies = %v, want [127.0.0.1/32 ::1/128]", proxies)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := r.SetTrustedProxies(proxies); err != nil {
		t.Fatal(err)
	}
	var gotIP string
	r.GET("/ip", func(c *gin.Context) {
		gotIP = c.ClientIP()
		c.Status(http.StatusOK)
	})

	// Untrusted RFC1918 peer must NOT spoof X-Forwarded-For.
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "10.0.0.55:12345"
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	r.ServeHTTP(httptest.NewRecorder(), req)
	if gotIP != "10.0.0.55" {
		t.Fatalf("untrusted RFC1918 peer spoofed ClientIP=%q, want 10.0.0.55", gotIP)
	}

	// Local loopback proxy is trusted.
	req2 := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req2.RemoteAddr = "127.0.0.1:12345"
	req2.Header.Set("X-Forwarded-For", "198.51.100.77")
	r.ServeHTTP(httptest.NewRecorder(), req2)
	if gotIP != "198.51.100.77" {
		t.Fatalf("loopback proxy ClientIP=%q, want 198.51.100.77", gotIP)
	}
}

func TestRunCleansUpResourcesWhenListenFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := &config.Config{
		App: config.AppConfig{Title: "ListenFail"},
		Server: config.ServerConfig{
			Port: port,
			Mode: "test",
		},
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			Path:   dbPath,
		},
		Security: config.SecurityConfig{
			AppSecret: "0123456789abcdef0123456789abcdef",
		},
		Scheduler: config.SchedulerConfig{}.WithDefaults(),
		Upstream:  config.UpstreamConfig{}.WithDefaults(),
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	err = Run(context.Background(), Options{
		ConfigPath:         cfgPath,
		ListenHost:         "127.0.0.1",
		FallbackRandomPort: false,
		DesktopMode:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("expected listen error, got %v", err)
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatalf("expected sqlite DB handle to be closed on listen failure, remove failed: %v", err)
	}
}
