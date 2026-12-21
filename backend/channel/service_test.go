package channel

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
)

type fakeHTTPConfigConnector struct {
	cfg connector.HTTPConfig
}

func (f *fakeHTTPConfigConnector) SetHTTPConfig(cfg connector.HTTPConfig) {
	f.cfg = cfg
}

func testService(t *testing.T) (*Service, *crypto.Cipher) {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "test.db"),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	svc := NewService(
		storage.NewChannels(db),
		storage.NewAuthSessions(db),
		storage.NewCaptchas(db),
		storage.NewRates(db),
		storage.NewMonitorLogs(db),
		cipher,
	)
	return svc, cipher
}

func TestResolveAppliesProxyOnlyWhenEnabled(t *testing.T) {
	svc, cipher := testService(t)
	svc.UpdateProxyConfig(config.ProxyConfig{
		Enabled:  true,
		Protocol: "socks5",
		Host:     "127.0.0.1",
		Port:     1080,
		Username: "u",
		Password: "p",
	})

	enc, err := cipher.Encrypt("secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	withProxy := &storage.Channel{
		ID:             1,
		Name:           "with-proxy",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		UsageStatsPath: "/custom/usage/stat",
		Username:       "u",
		PasswordCipher: enc,
		ProxyEnabled:   true,
	}
	resolved, err := svc.Resolve(context.Background(), withProxy)
	if err != nil {
		t.Fatalf("resolve with proxy: %v", err)
	}
	if resolved.ProxyURL != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("proxy url = %q", resolved.ProxyURL)
	}
	if resolved.UsageStatsPath != "/custom/usage/stat" {
		t.Fatalf("usage stats path = %q", resolved.UsageStatsPath)
	}

	withoutProxy := *withProxy
	withoutProxy.ProxyEnabled = false
	resolved, err = svc.Resolve(context.Background(), &withoutProxy)
	if err != nil {
		t.Fatalf("resolve without proxy: %v", err)
	}
	if resolved.ProxyURL != "" {
		t.Fatalf("proxy url = %q, want empty", resolved.ProxyURL)
	}
}

func TestNormalizeUsageStatsPath(t *testing.T) {
	got, err := normalizeUsageStatsPath(storage.ChannelTypeNewAPI, "  /api/log/self/stat  ")
	if err != nil {
		t.Fatalf("normalize path: %v", err)
	}
	if got != "/api/log/self/stat" {
		t.Fatalf("path = %q", got)
	}
	for _, value := range []string{"https://example.com/api/log/self/stat", "//example.com/stat", "/stat?type=0"} {
		if _, err := normalizeUsageStatsPath(storage.ChannelTypeNewAPI, value); err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
	}
	if _, err := normalizeUsageStatsPath(storage.ChannelTypeSub2API, "/api/log/self/stat"); err == nil {
		t.Fatal("expected Sub2API path to be rejected")
	}
}

func TestResolveSkipsProxyWhenGlobalProxyDisabled(t *testing.T) {
	svc, cipher := testService(t)
	svc.UpdateProxyConfig(config.ProxyConfig{
		Protocol: "socks5",
		Host:     "127.0.0.1",
		Port:     1080,
	})
	enc, err := cipher.Encrypt("secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	resolved, err := svc.Resolve(context.Background(), &storage.Channel{
		ID:             1,
		Name:           "with-proxy",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: enc,
		ProxyEnabled:   true,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.ProxyURL != "" {
		t.Fatalf("proxy url = %q, want empty", resolved.ProxyURL)
	}
}

func TestApplyHTTPConfigUsesUpstreamConfig(t *testing.T) {
	svc, _ := testService(t)
	svc.UpdateUpstreamConfig(config.UpstreamConfig{
		TimeoutSeconds: 45,
		UserAgent:      "custom-agent",
	})

	conn := &fakeHTTPConfigConnector{}
	svc.ApplyHTTPConfig(conn)

	if conn.cfg.Timeout != 45*time.Second {
		t.Fatalf("timeout = %s", conn.cfg.Timeout)
	}
	if conn.cfg.UserAgent != "custom-agent" {
		t.Fatalf("user agent = %q", conn.cfg.UserAgent)
	}
}

func TestApplyHTTPConfigUsesDefaults(t *testing.T) {
	svc, _ := testService(t)
	conn := &fakeHTTPConfigConnector{}
	svc.ApplyHTTPConfig(conn)

	if conn.cfg.Timeout != time.Duration(config.DefaultUpstreamTimeoutSeconds)*time.Second {
		t.Fatalf("timeout = %s", conn.cfg.Timeout)
	}
	if conn.cfg.UserAgent != config.DefaultUpstreamUserAgent {
		t.Fatalf("user agent = %q", conn.cfg.UserAgent)
	}
}

func TestResolveTestCredentialReusesSavedCredential(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt("saved-password")
	if err != nil {
		t.Fatalf("encrypt credential: %v", err)
	}
	ch := &storage.Channel{
		Name:           "draft-login",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://saved.example.com",
		Username:       "saved-user",
		PasswordCipher: enc,
		CredentialMode: storage.CredentialModePassword,
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	raw, err := svc.resolveTestCredential(CreateInput{
		Type:                     storage.ChannelTypeSub2API,
		CredentialMode:           storage.CredentialModePassword,
		ReuseCredentialChannelID: ch.ID,
	}, storage.CredentialModePassword)
	if err != nil {
		t.Fatalf("resolve test credential: %v", err)
	}
	if raw != "saved-password" {
		t.Fatalf("credential = %q, want saved-password", raw)
	}
}

func TestResolveTestCredentialPrefersDraftCredential(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt("saved-password")
	if err != nil {
		t.Fatalf("encrypt credential: %v", err)
	}
	ch := &storage.Channel{
		Name:           "draft-overrides-saved",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://saved.example.com",
		Username:       "saved-user",
		PasswordCipher: enc,
		CredentialMode: storage.CredentialModePassword,
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	raw, err := svc.resolveTestCredential(CreateInput{
		Type:                     storage.ChannelTypeSub2API,
		CredentialMode:           storage.CredentialModePassword,
		Password:                 "draft-password",
		ReuseCredentialChannelID: ch.ID,
	}, storage.CredentialModePassword)
	if err != nil {
		t.Fatalf("resolve test credential: %v", err)
	}
	if raw != "draft-password" {
		t.Fatalf("credential = %q, want draft-password", raw)
	}
}

func TestResolveTestCredentialRejectsModeChangeWithoutCredential(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt("saved-password")
	if err != nil {
		t.Fatalf("encrypt credential: %v", err)
	}
	ch := &storage.Channel{
		Name:           "draft-mode-change",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://saved.example.com",
		Username:       "saved-user",
		PasswordCipher: enc,
		CredentialMode: storage.CredentialModePassword,
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	_, err = svc.resolveTestCredential(CreateInput{
		Type:                     storage.ChannelTypeSub2API,
		CredentialMode:           storage.CredentialModeToken,
		ReuseCredentialChannelID: ch.ID,
	}, storage.CredentialModeToken)
	if err == nil || !strings.Contains(err.Error(), "credential mode changed") {
		t.Fatalf("error = %v, want credential mode changed", err)
	}
}

func TestBuildSessionFromSub2APITokenCredentialIncludesRefreshToken(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt(`{"access_token":"access","refresh_token":"refresh"}`)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	session, err := svc.buildSessionFromToken(&storage.Channel{
		Type:           storage.ChannelTypeSub2API,
		PasswordCipher: enc,
	})
	if err != nil {
		t.Fatalf("buildSessionFromToken: %v", err)
	}
	if session.AccessToken != "access" {
		t.Fatalf("access token = %q, want access", session.AccessToken)
	}
	if session.RefreshToken != "refresh" {
		t.Fatalf("refresh token = %q, want refresh", session.RefreshToken)
	}
}

func TestPersistSessionStoresRefreshToken(t *testing.T) {
	svc, _ := testService(t)
	session := &connector.AuthSession{
		AccessToken:  "access",
		RefreshToken: "refresh",
		ExpiresAt:    time.Now().Add(time.Hour),
	}
	if err := svc.persistSession(7, session); err != nil {
		t.Fatalf("persistSession: %v", err)
	}

	saved, err := svc.AuthSessions.FindByChannel(7)
	if err != nil {
		t.Fatalf("FindByChannel: %v", err)
	}
	if saved == nil {
		t.Fatal("saved session is nil")
	}
	if saved.RefreshTokenCipher == "" {
		t.Fatal("refresh token cipher is empty")
	}

	decrypted, err := svc.decryptSession(saved)
	if err != nil {
		t.Fatalf("decryptSession: %v", err)
	}
	if decrypted.RefreshToken != "refresh" {
		t.Fatalf("refresh token = %q, want refresh", decrypted.RefreshToken)
	}
}

func TestPersistTokenCredentialStoresSub2APIRefreshToken(t *testing.T) {
	svc, cipher := testService(t)
	oldCred, err := cipher.Encrypt(`{"access_token":"old","refresh_token":"old-refresh"}`)
	if err != nil {
		t.Fatalf("encrypt old credential: %v", err)
	}
	ch := &storage.Channel{
		Name:           "sub",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: oldCred,
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	err = svc.persistTokenCredential(ch, &connector.AuthSession{
		AccessToken:  "new",
		RefreshToken: "new-refresh",
	})
	if err != nil {
		t.Fatalf("persistTokenCredential: %v", err)
	}

	updated, err := svc.Channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	raw, err := cipher.Decrypt(updated.PasswordCipher)
	if err != nil {
		t.Fatalf("decrypt credential: %v", err)
	}
	var cred Sub2APITokenCredential
	if err := json.Unmarshal([]byte(raw), &cred); err != nil {
		t.Fatalf("unmarshal credential: %v", err)
	}
	if cred.AccessToken != "new" {
		t.Fatalf("access token = %q, want new", cred.AccessToken)
	}
	if cred.RefreshToken != "new-refresh" {
		t.Fatalf("refresh token = %q, want new-refresh", cred.RefreshToken)
	}
}

func TestClearLoginInfoClearsTokenCredentialAndSession(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt(`{"cookie":"session=abc","user_id":"1"}`)
	if err != nil {
		t.Fatalf("encrypt credential: %v", err)
	}
	ch := &storage.Channel{
		Name:           "newapi-token",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "memo",
		PasswordCipher: enc,
		CredentialMode: storage.CredentialModeToken,
		MonitorEnabled: true,
		LastError:      "old error",
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := svc.persistSession(ch.ID, &connector.AuthSession{
		AccessToken:  "access",
		RefreshToken: "refresh",
		Cookie:       "session=abc",
		ExpiresAt:    time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("persistSession: %v", err)
	}

	updated, err := svc.ClearLoginInfo(ch.ID)
	if err != nil {
		t.Fatalf("ClearLoginInfo: %v", err)
	}
	if updated.PasswordCipher != "" {
		t.Fatalf("password cipher = %q, want empty", updated.PasswordCipher)
	}
	if updated.LastError != "" {
		t.Fatalf("last error = %q, want empty", updated.LastError)
	}
	saved, err := svc.AuthSessions.FindByChannel(ch.ID)
	if err != nil {
		t.Fatalf("FindByChannel: %v", err)
	}
	if saved != nil {
		t.Fatalf("auth session = %#v, want nil", saved)
	}
	if _, err := svc.buildSessionFromToken(updated); err == nil {
		t.Fatal("buildSessionFromToken after clear succeeded, want error")
	}
}

func TestClearLoginInfoKeepsPasswordCredential(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt("password")
	if err != nil {
		t.Fatalf("encrypt password: %v", err)
	}
	ch := &storage.Channel{
		Name:           "password-channel",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: enc,
		CredentialMode: storage.CredentialModePassword,
		MonitorEnabled: true,
		LastError:      "old error",
	}
	if err := svc.Channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := svc.persistSession(ch.ID, &connector.AuthSession{
		AccessToken:  "access",
		RefreshToken: "refresh",
		ExpiresAt:    time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("persistSession: %v", err)
	}

	updated, err := svc.ClearLoginInfo(ch.ID)
	if err != nil {
		t.Fatalf("ClearLoginInfo: %v", err)
	}
	if updated.PasswordCipher != enc {
		t.Fatal("password credential was cleared in password mode")
	}
	saved, err := svc.AuthSessions.FindByChannel(ch.ID)
	if err != nil {
		t.Fatalf("FindByChannel: %v", err)
	}
	if saved != nil {
		t.Fatalf("auth session = %#v, want nil", saved)
	}
}

func TestChannelDiscountRateValidationAndDefault(t *testing.T) {
	svc, _ := testService(t)

	defaultCh, err := svc.Create(CreateInput{
		Name:           "default-discount",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://default.example.com",
		Username:       "u1",
		Password:       "p1",
		CredentialMode: storage.CredentialModePassword,
	})
	if err != nil {
		t.Fatalf("create default discount channel: %v", err)
	}
	if defaultCh.DiscountRate != 1 {
		t.Fatalf("default discount_rate = %v, want 1", defaultCh.DiscountRate)
	}

	rate65 := 0.65
	discounted, err := svc.Create(CreateInput{
		Name:           "discounted",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://discount.example.com",
		Username:       "u2",
		Password:       "p2",
		CredentialMode: storage.CredentialModePassword,
		DiscountRate:   &rate65,
	})
	if err != nil {
		t.Fatalf("create discounted channel: %v", err)
	}
	if discounted.DiscountRate != 0.65 {
		t.Fatalf("created discount_rate = %v, want 0.65", discounted.DiscountRate)
	}

	for _, invalid := range []float64{0, -0.5, 2.5} {
		v := invalid
		if _, err := svc.Create(CreateInput{
			Name:           "bad-discount",
			Type:           storage.ChannelTypeNewAPI,
			SiteURL:        "https://bad.example.com",
			Username:       "u3",
			Password:       "p3",
			CredentialMode: storage.CredentialModePassword,
			DiscountRate:   &v,
		}); err == nil {
			t.Fatalf("expected error for invalid discount_rate=%v", invalid)
		}
	}

	rate80 := 0.8
	updated, err := svc.Update(discounted.ID, UpdateInput{DiscountRate: &rate80})
	if err != nil {
		t.Fatalf("update discount_rate: %v", err)
	}
	if updated.DiscountRate != 0.8 {
		t.Fatalf("updated discount_rate = %v, want 0.8", updated.DiscountRate)
	}

	keepName := "discounted-renamed"
	kept, err := svc.Update(discounted.ID, UpdateInput{Name: &keepName})
	if err != nil {
		t.Fatalf("update without discount_rate: %v", err)
	}
	if kept.DiscountRate != 0.8 {
		t.Fatalf("discount_rate drifted to %v, want 0.8", kept.DiscountRate)
	}

	tooSmall := 0.005
	if _, err := svc.Update(discounted.ID, UpdateInput{DiscountRate: &tooSmall}); err == nil {
		t.Fatal("expected error for discount_rate < 0.01")
	}
}

func TestCreateChannelAPIKeyAndExternalRechargeURL(t *testing.T) {
	svc, _ := testService(t)

	// Invalid scheme rejected
	if _, err := svc.Create(CreateInput{
		Name:                "xss-link",
		Type:                storage.ChannelTypeNewAPI,
		SiteURL:             "https://newapi.example.com",
		ExternalRechargeURL: "javascript:alert(1)",
		CredentialMode:      storage.CredentialModeToken,
		TokenCredential:     `{"api_key":"sk-demo-newapi"}`,
	}); err == nil {
		t.Fatal("expected invalid scheme error for javascript: URL")
	}

	// NewAPI pure APIKey without UserID + valid external recharge URL succeeds
	newapiCh, err := svc.Create(CreateInput{
		Name:                "newapi-key",
		Type:                storage.ChannelTypeNewAPI,
		SiteURL:             "https://newapi.example.com",
		ExternalRechargeURL: "https://shop.example.com/cards",
		CredentialMode:      storage.CredentialModeToken,
		TokenCredential:     `{"api_key":"sk-demo-newapi"}`,
	})
	if err != nil {
		t.Fatalf("create newapi api_key channel: %v", err)
	}
	if newapiCh.ExternalRechargeURL != "https://shop.example.com/cards" {
		t.Fatalf("external_recharge_url = %q", newapiCh.ExternalRechargeURL)
	}
	if kind := svc.DetectTokenKind(newapiCh); kind != "api_key" {
		t.Fatalf("DetectTokenKind = %q, want api_key", kind)
	}
	session, err := svc.buildSessionFromToken(newapiCh)
	if err != nil || session.APIKey != "sk-demo-newapi" {
		t.Fatalf("buildSessionFromToken newapi api_key = %+v, err=%v", session, err)
	}

	// Sub2API APIKey also succeeds
	sub2Ch, err := svc.Create(CreateInput{
		Name:            "sub2-key",
		Type:            storage.ChannelTypeSub2API,
		SiteURL:         "https://sub2.example.com",
		CredentialMode:  storage.CredentialModeToken,
		TokenCredential: `{"api_key":"sk-demo-sub2"}`,
	})
	if err != nil {
		t.Fatalf("create sub2api api_key channel: %v", err)
	}
	if kind := svc.DetectTokenKind(sub2Ch); kind != "api_key" {
		t.Fatalf("sub2 DetectTokenKind = %q, want api_key", kind)
	}
	sub2Sess, err := svc.buildSessionFromToken(sub2Ch)
	if err != nil || sub2Sess.APIKey != "sk-demo-sub2" {
		t.Fatalf("buildSessionFromToken sub2 api_key = %+v, err=%v", sub2Sess, err)
	}

	// Third-party media token credential & DetectTokenKind + duplicate channel name guard
	mediaCh, err := svc.Create(CreateInput{
		Name:            "third-party-media-main",
		Type:            storage.ChannelTypeThirdPartyMedia,
		SiteURL:         "https://media-vendor.example.com",
		CredentialMode:  storage.CredentialModeToken,
		TokenCredential: `{"api_key":"demo_media_token"}`,
	})
	if err != nil {
		t.Fatalf("create third_party_media channel: %v", err)
	}
	if kind := svc.DetectTokenKind(mediaCh); kind != "api_key" {
		t.Fatalf("third_party_media DetectTokenKind = %q, want api_key", kind)
	}
	if _, err := svc.Create(CreateInput{
		Name:            "third-party-media-main",
		Type:            storage.ChannelTypeThirdPartyMedia,
		SiteURL:         "https://media-vendor.example.com",
		CredentialMode:  storage.CredentialModeToken,
		TokenCredential: `{"api_key":"demo_media_token_2"}`,
	}); !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("expected ErrDuplicateName, got %v", err)
	}
}
