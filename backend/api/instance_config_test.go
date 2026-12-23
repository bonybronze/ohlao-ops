package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/gin-gonic/gin"
)

// Saving a database endpoint changes the process-wide DSN override, even
// when the persisted configuration lives in a test-only directory.
func preserveSub2APIEndpoint(t *testing.T) {
	t.Helper()
	sub2APIEndpointOverride.RLock()
	dsn, host, port := sub2APIEndpointOverride.dsn, sub2APIEndpointOverride.host, sub2APIEndpointOverride.port
	sub2APIEndpointOverride.RUnlock()
	adminURL, adminKey := currentSub2APIAdminCredentials()
	t.Cleanup(func() {
		configureSub2APIDSN(dsn)
		configureSub2APIEndpoint(host, port)
		configureSub2APIAdminCredentials(adminURL, adminKey)
	})
}

func TestMainInstanceConfigDoesNotReturnAdminKey(t *testing.T) {
	preserveSub2APIEndpoint(t)
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_ADMIN_BASE_URL", "")
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("SUB2API_DATABASE_DSN", "")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	put := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{
		"api_base_url":"https://sub2api.example.com/",
		"admin_api_key":"test-admin-key",
		"database_host":"10.0.0.8",
		"database_port":15432
	}`))
	put.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	r.ServeHTTP(putRec, put)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", putRec.Code, putRec.Body.String())
	}
	if strings.Contains(putRec.Body.String(), "test-admin-key") {
		t.Fatal("PUT response leaked the admin API key")
	}

	get := httptest.NewRequest(http.MethodGet, "/api/instances/main/config", nil)
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, get)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "test-admin-key") {
		t.Fatal("GET response leaked the admin API key")
	}
	if !strings.Contains(getRec.Body.String(), `"admin_api_key_configured":true`) {
		t.Fatalf("GET response did not report configured key: %s", getRec.Body.String())
	}
	if !strings.Contains(getRec.Body.String(), `"database_host":"10.0.0.8"`) || !strings.Contains(getRec.Body.String(), `"database_port":15432`) {
		t.Fatalf("GET response did not report database endpoint: %s", getRec.Body.String())
	}

	stored, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("load stored config: %v", err)
	}
	if stored.Instances.Main.APIBaseURL != "https://sub2api.example.com" || stored.Instances.Main.AdminAPIKey != "test-admin-key" || stored.Instances.Main.DatabaseHost != "10.0.0.8" || stored.Instances.Main.DatabasePort != 15432 {
		t.Fatalf("stored main instance config = %#v", stored.Instances.Main)
	}
}

func TestUpdateMainInstanceConfigKeepsKeyWhenBlank(t *testing.T) {
	preserveSub2APIEndpoint(t)
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_ADMIN_BASE_URL", "")
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("SUB2API_DATABASE_DSN", "")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{Instances: config.InstancesConfig{
		Main: config.InstanceConfig{
			APIBaseURL:   "https://old.example.com",
			AdminAPIKey:  "keep-me",
			DatabaseHost: "10.0.0.8",
			DatabasePort: 15432,
		},
	}}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	req := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{
		"api_base_url":"https://new.example.com",
		"admin_api_key":"",
		"database_host":"10.0.0.9",
		"database_port":15433
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	stored, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("load stored config: %v", err)
	}
	if stored.Instances.Main.APIBaseURL != "https://new.example.com" || stored.Instances.Main.AdminAPIKey != "keep-me" || stored.Instances.Main.DatabaseHost != "10.0.0.9" || stored.Instances.Main.DatabasePort != 15433 {
		t.Fatalf("blank key changed stored config = %#v", stored.Instances.Main)
	}
}

func TestUpdateMainInstanceConfigRejectsInvalidURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	req := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{"api_base_url":"not-a-url"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid URL status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateMainInstanceConfigRejectsIncompleteDatabaseEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	req := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{"database_host":"10.0.0.10","database_port":0}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid database endpoint status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateMainInstanceConfigAllowsInstanceCredentialsWithoutDatabaseEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_ADMIN_BASE_URL", "")
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("SUB2API_DATABASE_DSN", "")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	req := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{"api_base_url":"https://sub2api.example.com","admin_api_key":"test-admin-key","database_host":"","database_port":0}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("credentials-only PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestEffectiveMainAccountingSourceConfigPrefersInstance(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "postgresql://user:pass@env-host:5432/sub2api")
	cfg := config.Config{
		Accounting: config.AccountingConfig{Sub2APIHost: "legacy-host", Sub2APIPort: 15432},
		Instances: config.InstancesConfig{Main: config.InstanceConfig{
			DatabaseHost: "instance-host",
			DatabasePort: 25432,
		}},
	}

	got := effectiveMainAccountingSourceConfig(cfg)
	if got.Sub2APIHost != "instance-host" || got.Sub2APIPort != 25432 {
		t.Fatalf("effective main accounting source = %#v", got)
	}
}

func TestMainInstanceConfigPersistsAndHotReloadsDSNAndAdminCredentials(t *testing.T) {
	preserveSub2APIEndpoint(t)
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_ADMIN_BASE_URL", "")
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("SUB2API_DATABASE_DSN", "postgres://envuser:envpass@env-db:5432/sub2api?sslmode=disable")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	secretDSN := "postgres://uiuser:supersecretpass@ui-db:5433/sub2api?sslmode=disable"
	put := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{
		"display_name":"主网关 · SG",
		"api_base_url":"https://ui-sub2.example.com/",
		"admin_api_key":"ui-admin-secret",
		"database_dsn":"`+secretDSN+`"
	}`))
	put.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "supersecretpass") || strings.Contains(rec.Body.String(), "ui-admin-secret") {
		t.Fatalf("PUT response leaked secret: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"database_dsn_configured":true`) || !strings.Contains(rec.Body.String(), `"display_name":"主网关 · SG"`) {
		t.Fatalf("PUT response missing expected metadata: %s", rec.Body.String())
	}

	if gotDSN := effectiveSub2APIDSN(); gotDSN != secretDSN {
		t.Fatalf("effectiveSub2APIDSN() = %q, want UI DSN", gotDSN)
	}
	if gotURL, gotKey := currentSub2APIAdminCredentials(); gotURL != "https://ui-sub2.example.com" || gotKey != "ui-admin-secret" {
		t.Fatalf("currentSub2APIAdminCredentials() = (%q, %q)", gotURL, gotKey)
	}

	// Clearing UI DSN and Admin key falls back cleanly without leaking secrets.
	clearReq := httptest.NewRequest(http.MethodPut, "/api/instances/main/config", strings.NewReader(`{
		"api_base_url":"https://ui-sub2.example.com",
		"clear_database_dsn":true,
		"clear_admin_api_key":true
	}`))
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	r.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear PUT status = %d, body = %s", clearRec.Code, clearRec.Body.String())
	}
	if gotDSN := effectiveSub2APIDSN(); !strings.Contains(gotDSN, "env-db:5432") {
		t.Fatalf("expected fallback to env DSN, got %q", gotDSN)
	}
	if _, gotKey := currentSub2APIAdminCredentials(); gotKey != "" {
		t.Fatalf("expected cleared admin key, got %q", gotKey)
	}
}

func TestMainInstanceTestConnectionValidatesEmptyAndInvalidDraft(t *testing.T) {
	preserveSub2APIEndpoint(t)
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_ADMIN_BASE_URL", "")
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("SUB2API_DATABASE_DSN", "")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(path, &config.Config{}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r := gin.New()
	registerInstanceConfig(r.Group("/api"), &Deps{
		Runtime: runtimeconfig.New(path, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil),
	})

	// Empty draft returns 200 with ok=false and both channels unconfigured.
	emptyReq := httptest.NewRequest(http.MethodPost, "/api/instances/main/test-connection", strings.NewReader(`{}`))
	emptyReq.Header.Set("Content-Type", "application/json")
	emptyRec := httptest.NewRecorder()
	r.ServeHTTP(emptyRec, emptyReq)
	if emptyRec.Code != http.StatusOK {
		t.Fatalf("empty test-connection status = %d, body = %s", emptyRec.Code, emptyRec.Body.String())
	}
	if !strings.Contains(emptyRec.Body.String(), `"ok":false`) || !strings.Contains(emptyRec.Body.String(), `"db_configured":false`) || !strings.Contains(emptyRec.Body.String(), `"api_configured":false`) {
		t.Fatalf("unexpected empty test-connection body: %s", emptyRec.Body.String())
	}

	// Invalid DSN scheme returns 400.
	badReq := httptest.NewRequest(http.MethodPost, "/api/instances/main/test-connection", strings.NewReader(`{"database_dsn":"mysql://user:pass@host/db"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	r.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid DSN test-connection status = %d, body = %s", badRec.Code, badRec.Body.String())
	}
}
