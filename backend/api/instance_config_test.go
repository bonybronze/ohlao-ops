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
	host, port := sub2APIEndpointOverride.host, sub2APIEndpointOverride.port
	sub2APIEndpointOverride.RUnlock()
	t.Cleanup(func() { configureSub2APIEndpoint(host, port) })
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
