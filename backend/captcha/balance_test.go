package captcha

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestFetchBalance(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"errorId":0,"balance":12.3456}`))
	}))
	t.Cleanup(srv.Close)

	res, err := FetchBalanceWithProxy(context.Background(), &storage.CaptchaConfig{
		Type:     storage.CaptchaTwoCaptcha,
		Endpoint: srv.URL,
	}, "key", "")
	if err != nil {
		t.Fatalf("fetch balance: %v", err)
	}
	if gotPath != "/getBalance" {
		t.Fatalf("path = %q, want /getBalance", gotPath)
	}
	if res.Balance != 12.3456 || res.Unit != "usd" {
		t.Fatalf("result = %#v", res)
	}
}

func TestFetchBalanceYesCaptchaUnit(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errorId":0,"balance":1071810}`))
	}))
	t.Cleanup(srv.Close)

	res, err := FetchBalanceWithProxy(context.Background(), &storage.CaptchaConfig{
		Type:     storage.CaptchaYesCaptcha,
		Endpoint: srv.URL,
	}, "key", "")
	if err != nil {
		t.Fatalf("fetch balance: %v", err)
	}
	if res.Balance != 1071810 || res.Unit != "points" {
		t.Fatalf("result = %#v", res)
	}
}

func TestFetchBalanceReturnsProviderError(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errorId":1,"errorCode":"ERROR_KEY_DOES_NOT_EXIST","errorDescription":"bad key"}`))
	}))
	t.Cleanup(srv.Close)

	_, err := FetchBalanceWithProxy(context.Background(), &storage.CaptchaConfig{
		Type:     storage.CaptchaAntiCaptcha,
		Endpoint: srv.URL,
	}, "key", "")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRefreshAllBalancesWithProxySkipsDisabled(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"errorId":0,"balance":9.5}`))
	}))
	defer srv.Close()

	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "captcha-balance.db"),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatal(err)
	}
	encKey, err := cipher.Encrypt("api-key")
	if err != nil {
		t.Fatal(err)
	}

	repo := storage.NewCaptchas(db)
	if err := repo.Create(&storage.CaptchaConfig{
		Name:         "disabled-solver",
		Type:         storage.CaptchaTwoCaptcha,
		APIKeyCipher: encKey,
		Endpoint:     srv.URL,
		Enabled:      true,
	}); err != nil {
		t.Fatal(err)
	}
	// Explicitly set Enabled=false because GORM default:true overrides zero bool on Create.
	if err := db.Model(&storage.CaptchaConfig{}).Where("name = ?", "disabled-solver").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(&storage.CaptchaConfig{
		Name:         "enabled-solver",
		Type:         storage.CaptchaTwoCaptcha,
		APIKeyCipher: encKey,
		Endpoint:     srv.URL,
		Enabled:      true,
	}); err != nil {
		t.Fatal(err)
	}

	results, err := RefreshAllBalancesWithProxy(
		context.Background(),
		repo,
		cipher,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		config.ProxyConfig{},
	)
	if err != nil {
		t.Fatalf("RefreshAllBalancesWithProxy: %v", err)
	}
	if hits.Load() != 1 || len(results) != 1 || results[0].Config.Name != "enabled-solver" {
		t.Fatalf("expected only enabled-solver refreshed once, got hits=%d results=%+v", hits.Load(), results)
	}
}

func TestCaptchaEndpointBlocksSSRFWhenProxyDisabled(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(false)()

	for _, bad := range []string{
		"http://127.0.0.1:8080",
		"http://169.254.169.254/latest/meta-data",
		"http://localhost:9000",
		"file:///etc/passwd",
	} {
		cfg := &storage.CaptchaConfig{
			Type:     storage.CaptchaTwoCaptcha,
			Endpoint: bad,
		}
		if _, err := BuildWithProxy(cfg, "key", ""); err == nil {
			t.Fatalf("BuildWithProxy unexpectedly allowed SSRF endpoint %q", bad)
		}
		if _, err := FetchBalanceWithProxy(context.Background(), cfg, "key", ""); err == nil {
			t.Fatalf("FetchBalanceWithProxy unexpectedly allowed SSRF endpoint %q", bad)
		}
	}
}
