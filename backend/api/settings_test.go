package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/scheduler"
	"github.com/gin-gonic/gin"
)

func TestSettingsReloadPreservesEnvironmentAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for key, value := range map[string]string{
		"AUTH_ENABLED": "true", "ADMIN_USERNAME": "environment-admin",
		"ADMIN_PASSWORD": "environment-password", "AUTH_TOKEN_SECRET": "environment-signing-secret",
		"AUTH_SESSIONTTLHOURS": "12", "AUTH_USERNAME": "", "AUTH_PASSWORD": "", "AUTH_TOKENSECRET": "",
		"UPSTREAM_TIMEOUTSECONDS": "11",
	} {
		t.Setenv(key, value)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	fileAuth := config.AuthConfig{Enabled: false, Username: "file-admin", Password: "file-password", TokenSecret: "file-signing-secret", SessionTTLHours: 48}
	cfg := &config.Config{
		App: config.AppConfig{Title: "Before"}, Auth: fileAuth,
		Upstream: config.UpstreamConfig{TimeoutSeconds: 45},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	startup, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	initialAuth, err := auth.New(startup.Auth.Username, startup.Auth.Password, startup.Auth.TokenSecret, time.Duration(startup.Auth.SessionTTLHours)*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := runtimeconfig.New(path, "app-secret", log, nil, nil, nil, initialAuth, nil, config.ProxyConfig{}, startup.Upstream,
		func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
			// This HTTP regression must not launch real collectors.
			scfg.BalanceCron, scfg.RateCron, scfg.DailyReconcileCron = "", "", ""
			svc := scheduler.New(scfg, nil, nil, nil, nil, nil, nil, nil, pcfg, log)
			t.Cleanup(svc.Stop)
			return svc
		})
	d := &Deps{Runtime: mgr}
	r := gin.New()
	r.Use(mgr.AuthMiddleware())
	group := r.Group("/api")
	registerAuth(group, d)
	registerSettings(group, d)
	registerCapabilities(group, d)
	request := func(method, url, body, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: status=%d, want %d; %s", method, url, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	login := request("POST", "/api/auth/login", `{"username":"environment-admin","password":"environment-password"}`, "", http.StatusOK)
	var session struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.Data.Token == "" {
		t.Fatalf("login failed: %v", err)
	}
	token := session.Data.Token
	request("GET", "/api/auth/me", "", "", http.StatusUnauthorized)

	checkOverview := func(want bool) {
		t.Helper()
		res := request("GET", "/api/system/capabilities", "", token, http.StatusOK)
		var body struct {
			Data systemCapabilitiesResponse `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Data.ShowInstanceOverview != want {
			t.Fatalf("overview setting: got %t want %t: %v", body.Data.ShowInstanceOverview, want, err)
		}
	}
	checkOverview(false)
	// Save unrelated settings through the real endpoint, then apply them.
	saved, err := json.Marshal(settingsConfigInput{App: config.AppConfig{Title: "After", ShowInstanceOverview: true}, Auth: fileAuth, Upstream: cfg.Upstream})
	if err != nil {
		t.Fatal(err)
	}
	request("PUT", "/api/settings/config", string(saved), token, http.StatusOK)
	request("POST", "/api/settings/apply", "", token, http.StatusOK)
	request("GET", "/api/auth/me", "", "", http.StatusUnauthorized)
	request("GET", "/api/auth/me", "", token, http.StatusOK)
	request("POST", "/api/auth/login", `{"username":"file-admin","password":"file-password"}`, "", http.StatusUnauthorized)
	request("POST", "/api/auth/login", `{"username":"environment-admin","password":"environment-password"}`, "", http.StatusOK)
	if mgr.CurrentAuth().TokenTTL() != 12*time.Hour || mgr.CurrentUpstream().TimeoutSeconds != 45 {
		t.Fatal("auth environment must apply without changing other runtime configuration precedence")
	}
	checkOverview(true)
	view := request("GET", "/api/settings/config", "", token, http.StatusOK)
	var response struct {
		Data struct {
			Config          settingsConfigView `json:"config"`
			AuthEnvironment map[string]string  `json:"auth_environment"`
		} `json:"data"`
	}
	if err := json.Unmarshal(view.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Data.Config.Auth.Enabled || response.Data.Config.Auth.Username != "environment-admin" || response.Data.Config.Auth.SessionTTLHours != 12 || len(response.Data.AuthEnvironment) != 5 {
		t.Fatal("settings must show effective auth and environment-controlled fields")
	}
	if strings.Contains(view.Body.String(), "environment-password") || strings.Contains(view.Body.String(), "environment-signing-secret") {
		t.Fatal("settings exposed environment secrets")
	}
	// Saving the displayed form must not copy environment values or blank its stored credentials.
	if !response.Data.Config.App.ShowInstanceOverview {
		t.Fatal("overview setting missing from settings form")
	}
	response.Data.Config.App.ShowInstanceOverview = false
	response.Data.Config.Auth.Enabled = false
	roundTrip, err := json.Marshal(response.Data.Config)
	if err != nil {
		t.Fatal(err)
	}
	request("PUT", "/api/settings/config", string(roundTrip), token, http.StatusOK)
	checkOverview(false)
	onDisk, err := config.LoadFile(path)
	if err != nil || onDisk.Auth != fileAuth || onDisk.App.Title != "After" {
		t.Fatalf("file configuration changed unexpectedly: %v", err)
	}
	// A bad environment value must fail without replacing the working authentication service.
	previousAuth := mgr.CurrentAuth()
	t.Setenv("AUTH_ENABLED", "invalid-boolean")
	request("POST", "/api/settings/apply", "", token, http.StatusInternalServerError)
	if mgr.CurrentAuth() != previousAuth {
		t.Fatal("failed reload replaced working auth")
	}
	request("GET", "/api/auth/me", "", "", http.StatusUnauthorized)
	request("GET", "/api/auth/me", "", token, http.StatusOK)
	t.Setenv("AUTH_ENABLED", "true")
	request("POST", "/api/settings/apply", "", token, http.StatusOK)
	request("GET", "/api/auth/me", "", "", http.StatusUnauthorized)
	request("GET", "/api/auth/me", "", token, http.StatusOK)
}

func TestSaveSettingsKeepsAppVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)

	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{
		App: config.AppConfig{
			Title:              "Old",
			NotificationPrefix: "[Old] ",
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	r := gin.New()
	api := r.Group("/api")
	registerSettings(api, &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	body := `{
		"app":{"title":"New","notificationPrefix":"[New] "},
		"auth":{"enabled":false,"username":"admin","password":"","tokenSecret":"","sessionTTLHours":168},
		"scheduler":{"balanceCron":"37 */15 * * * *","rateCron":"13 */30 * * * *","concurrency":4,"retention":{"cron":"0 17 3 * * *","monitorLogsDays":30,"balanceSnapshotsDays":90,"notificationLogsDays":90,"announcementsDays":90}},
		"notifications":{"batchRateChanges":true,"minChangePct":0,"balanceLowCooldownMinutes":60,"rateMarginInversionCooldownMinutes":10,"subscriptionDailyRemainingThresholdPct":0,"subscriptionWeeklyRemainingThresholdPct":0,"subscriptionMonthlyRemainingThresholdPct":0,"subscriptionExpiryThresholdHours":0,"subscriptionAlertCooldownMinutes":1440,"sendMaxAttempts":3},
		"proxy":{"enabled":true,"versionCheckEnabled":true,"protocol":"socks5","host":"127.0.0.1","port":1080,"username":"u","password":"p"},
		"upstream":{"timeoutSeconds":45,"userAgent":"custom-agent"}
	}`
	req := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	got, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if got.App.Title != "New" {
		t.Fatalf("title = %q", got.App.Title)
	}
	if got.App.NotificationPrefix != "[New] " {
		t.Fatalf("notification prefix = %q", got.App.NotificationPrefix)
	}
	if !got.Proxy.Enabled || !got.Proxy.VersionCheckEnabled || got.Proxy.Protocol != "socks5" || got.Proxy.Host != "127.0.0.1" || got.Proxy.Port != 1080 || got.Proxy.Username != "u" || got.Proxy.Password != "p" {
		t.Fatalf("proxy = %#v", got.Proxy)
	}
	if got.Upstream.TimeoutSeconds != 45 || got.Upstream.UserAgent != "custom-agent" {
		t.Fatalf("upstream = %#v", got.Upstream)
	}
}

func TestSettingsInternalUserEmailsPersistenceAndClear(t *testing.T) {
	gin.SetMode(gin.TestMode)
	configureInternalUserEmails(nil, false)
	t.Cleanup(func() {
		configureInternalUserEmails(nil, false)
	})

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{App: config.AppConfig{Title: "Ops"}}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	api := r.Group("/api")
	registerSettings(api, &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	saveBody := `{
		"app":{"title":"Ops","notificationPrefix":"[Ops] "},
		"accounting":{"internalUserEmails":[" Admin@Example.com, ops@example.com ","admin@example.com"]},
		"auth":{"enabled":false,"username":"admin","password":"","tokenSecret":"","sessionTTLHours":168},
		"scheduler":{"balanceCron":"37 */15 * * * *","rateCron":"13 */30 * * * *","concurrency":4},
		"notifications":{"batchRateChanges":true,"sendMaxAttempts":3},
		"upstream":{"timeoutSeconds":30}
	}`
	req := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save status = %d, body = %s", rec.Code, rec.Body.String())
	}

	got := ohlaoInternalUserEmails()
	if len(got) != 2 || got[0] != "admin@example.com" || got[1] != "ops@example.com" {
		t.Fatalf("ohlaoInternalUserEmails = %#v, want [admin@example.com ops@example.com]", got)
	}

	clearBody := `{
		"app":{"title":"Ops","notificationPrefix":"[Ops] "},
		"accounting":{"internalUserEmails":[],"internalUserEmailsConfigured":true},
		"auth":{"enabled":false,"username":"admin","password":"","tokenSecret":"","sessionTTLHours":168},
		"scheduler":{"balanceCron":"37 */15 * * * *","rateCron":"13 */30 * * * *","concurrency":4},
		"notifications":{"batchRateChanges":true,"sendMaxAttempts":3},
		"upstream":{"timeoutSeconds":30}
	}`
	clearReq := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(clearBody))
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	r.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body = %s", clearRec.Code, clearRec.Body.String())
	}

	cleared := ohlaoInternalUserEmails()
	if len(cleared) != 0 {
		t.Fatalf("cleared ohlaoInternalUserEmails = %#v, want empty slice", cleared)
	}
}

func TestSettingsQuotaExchangeRatesPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	configureQuotaExchangeRates(1.0, 1.0, 7.25)
	t.Cleanup(func() {
		configureQuotaExchangeRates(1.0, 1.0, 7.25)
	})

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{App: config.AppConfig{Title: "Ops"}}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	apiGroup := r.Group("/api")
	registerSettings(apiGroup, &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	saveBody := `{
		"app":{"title":"Ops","notificationPrefix":"[Ops] "},
		"accounting":{"defaultQuotaCNYRate":0.8,"localQuotaCNYRate":1.2,"officialUSDCNYRate":7.2},
		"auth":{"enabled":false,"username":"admin","password":"","tokenSecret":"","sessionTTLHours":168},
		"scheduler":{"balanceCron":"37 */15 * * * *","rateCron":"13 */30 * * * *","concurrency":4},
		"notifications":{"batchRateChanges":true,"sendMaxAttempts":3},
		"upstream":{"timeoutSeconds":30}
	}`
	req := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save status = %d, body = %s", rec.Code, rec.Body.String())
	}

	defQ, locQ, offUSD := ohlaoQuotaExchangeRates()
	if defQ != 0.8 || locQ != 1.2 || offUSD != 7.2 {
		t.Fatalf("ohlaoQuotaExchangeRates = (%v, %v, %v), want (0.8, 1.2, 7.2)", defQ, locQ, offUSD)
	}
}

func TestValidBackupNameRejectsHeaderInjection(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"ohlao-ops-backup-20261204-120000.tar.gz", true},
		{"ohlao-ops-backup-test\".tar.gz", false},
		{"ohlao-ops-backup-test\r\nX-Evil:1.tar.gz", false},
		{"ohlao-ops-backup-test space.tar.gz", false},
		{"../ohlao-ops-backup-20261204.tar.gz", false},
		{"ohlao-ops-backup-20261204.zip", false},
	}
	for _, tc := range cases {
		if got := validBackupName(tc.name); got != tc.want {
			t.Fatalf("validBackupName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSettingsConfigRedactsSecretsAndPreservesOnEmptySave(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, key := range []string{"AUTH_ENABLED", "ADMIN_USERNAME", "ADMIN_PASSWORD", "AUTH_TOKEN_SECRET", "AUTH_SESSIONTTLHOURS", "AUTH_USERNAME", "AUTH_PASSWORD", "AUTH_TOKENSECRET"} {
		t.Setenv(key, "")
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{
		App: config.AppConfig{Title: "SecretCheck"},
		Auth: config.AuthConfig{
			Enabled:         true,
			Username:        "admin",
			Password:        "plain-admin-pass-123",
			TokenSecret:     "plain-token-secret-456",
			SessionTTLHours: 24,
		},
		Proxy: config.ProxyConfig{
			Enabled:  true,
			Protocol: "http",
			Host:     "proxy.example.com",
			Port:     8080,
			Username: "proxy-user",
			Password: "plain-proxy-pass-789",
		},
		Backup: config.BackupConfig{
			ObjectLine: "ops-self",
			Remote: config.BackupRemoteConfig{
				Enabled:         true,
				Provider:        "r2",
				Endpoint:        "https://r2.example.com",
				Bucket:          "ops-backups",
				AccessKeyID:     "AKIA-PUBLIC-ID",
				SecretAccessKey: "plain-r2-secret-000", //gitleaks:allow
			},
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	r := gin.New()
	registerSettings(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, cfg.Proxy, config.UpstreamConfig{}, nil),
	})

	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/settings/config", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET config status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	rawBody := getRec.Body.String()
	for _, secret := range []string{"plain-admin-pass-123", "plain-token-secret-456", "plain-proxy-pass-789", "plain-r2-secret-000"} {
		if strings.Contains(rawBody, secret) {
			t.Fatalf("GET /api/settings/config leaked secret %q", secret)
		}
	}

	var resp struct {
		Data struct {
			Config settingsConfigView `json:"config"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode config view: %v", err)
	}
	gotCfg := resp.Data.Config
	if !gotCfg.Auth.PasswordConfigured || !gotCfg.Auth.TokenSecretConfigured || !gotCfg.Proxy.PasswordConfigured || !gotCfg.Backup.Remote.SecretAccessKeyConfigured {
		t.Fatalf("expected *_configured flags true, got auth=(%v,%v) proxy=%v remote=%v",
			gotCfg.Auth.PasswordConfigured, gotCfg.Auth.TokenSecretConfigured, gotCfg.Proxy.PasswordConfigured, gotCfg.Backup.Remote.SecretAccessKeyConfigured)
	}

	// Saving the redacted view (empty secret fields) must retain original credentials on disk.
	gotCfg.App.Title = "SecretCheckUpdated"
	payload, _ := json.Marshal(gotCfg)
	putReq := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(string(payload)))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	r.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT config status = %d, body = %s", putRec.Code, putRec.Body.String())
	}

	onDisk, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("reload saved config: %v", err)
	}
	if onDisk.App.Title != "SecretCheckUpdated" {
		t.Fatalf("title = %q, want SecretCheckUpdated", onDisk.App.Title)
	}
	if onDisk.Auth.Password != "plain-admin-pass-123" ||
		onDisk.Auth.TokenSecret != "plain-token-secret-456" ||
		onDisk.Proxy.Password != "plain-proxy-pass-789" ||
		onDisk.Backup.Remote.SecretAccessKey != "plain-r2-secret-000" {
		t.Fatalf("empty save wiped stored secrets: auth=(%q,%q) proxy=%q r2=%q",
			onDisk.Auth.Password, onDisk.Auth.TokenSecret, onDisk.Proxy.Password, onDisk.Backup.Remote.SecretAccessKey)
	}

	// Providing explicit new secrets updates them.
	gotCfg.Auth.Password = "new-admin-pass"
	gotCfg.Proxy.Password = "new-proxy-pass"
	payload2, _ := json.Marshal(gotCfg)
	putReq2 := httptest.NewRequest(http.MethodPut, "/api/settings/config", strings.NewReader(string(payload2)))
	putReq2.Header.Set("Content-Type", "application/json")
	putRec2 := httptest.NewRecorder()
	r.ServeHTTP(putRec2, putReq2)
	if putRec2.Code != http.StatusOK {
		t.Fatalf("PUT config update status = %d", putRec2.Code)
	}
	onDisk2, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("reload updated config: %v", err)
	}
	if onDisk2.Auth.Password != "new-admin-pass" || onDisk2.Proxy.Password != "new-proxy-pass" {
		t.Fatalf("explicit secret update failed: auth=%q proxy=%q", onDisk2.Auth.Password, onDisk2.Proxy.Password)
	}
	if onDisk2.Auth.TokenSecret != "plain-token-secret-456" || onDisk2.Backup.Remote.SecretAccessKey != "plain-r2-secret-000" {
		t.Fatalf("unchanged secrets modified unexpectedly")
	}
}
