package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/security"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

const (
	sub2APIAdminKeySetting = "admin_api_key"
	sub2APIBaseURLSetting  = "api_base_url"
)

var sub2DBPool = sub2api.NewDBPool(func(oldDB *sql.DB) {
	security.ClearSub2TableCache(oldDB)
})

func openSub2DB(ctx context.Context) (*sql.DB, error) {
	return sub2DBPool.Open(ctx, effectiveSub2APIDSN())
}

// OpenSub2Database exposes the shared, health-checked connection opener to
// OPS background services without making those services depend on this API
// package's handlers.
func OpenSub2Database(ctx context.Context) (*sql.DB, error) {
	return openSub2DB(ctx)
}

// CloseExternalDatabases closes cached external PostgreSQL pools during shutdown.
func CloseExternalDatabases() {
	sub2DBPool.Close()
	security.ClearSub2TableCache(nil)

	newAPIDBCache.Lock()
	for k, db := range newAPIDBCache.pools {
		if db != nil {
			_ = db.Close()
		}
		delete(newAPIDBCache.pools, k)
	}
	newAPIDBCache.Unlock()

	newAPISiteSessionCache.Lock()
	for k := range newAPISiteSessionCache.items {
		delete(newAPISiteSessionCache.items, k)
	}
	newAPISiteSessionCache.Unlock()
}

// NewSub2APIWriter constructs the Sub2API account/group writer respecting
// API vs DB mode configuration.
func NewSub2APIWriter() sub2api.Writer {
	return newSub2APIWriter()
}

func newSub2APIWriter() sub2api.Writer {
	cfg := sub2api.WriterConfigFromEnv(openSub2DB, func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error {
		return enqueueOHLaoSchedulerAccountChanged(ctx, tx, accountID, payload)
	})
	uiURL, uiKey := currentSub2APIAdminCredentials()
	if cfg.AdminURL == "" && uiURL != "" {
		cfg.AdminURL = uiURL
	}
	if cfg.AdminAPIKey == "" && uiKey != "" {
		cfg.AdminAPIKey = uiKey
	}
	cfg.FullRebuildOutbox = func(ctx context.Context, tx *sql.Tx, payload any) error {
		return enqueueOHLaoSchedulerFullRebuild(ctx, tx, payload)
	}
	return sub2api.NewWriter(cfg)
}

// rejectIfSub2WriteDisabled enforces the Sub2API read-only protection lock and
// responds with a unified 403 Forbidden error when writes are disabled.
func rejectIfSub2WriteDisabled(c *gin.Context) bool {
	if !sub2api.WriteDisabled() {
		return false
	}
	fail(c, http.StatusForbidden, sub2api.ErrWriteDisabled)
	return true
}

func loadSub2APIAdminSettings(ctx context.Context, db *sql.DB) (map[string]string, error) {
	values := map[string]string{}
	rows, err := db.QueryContext(ctx, `
		select key, coalesce(value, '')
		from settings
		where key in ($1, $2)
	`, sub2APIAdminKeySetting, sub2APIBaseURLSetting)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = strings.TrimSpace(value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func loadSub2APIAdminTestConfig(ctx context.Context, db *sql.DB, configPath string) (string, string, error) {
	values, err := loadSub2APIAdminSettings(ctx, db)
	if err != nil {
		return "", "", err
	}

	configured := config.InstanceConfig{}
	if strings.TrimSpace(configPath) != "" {
		cfg, loadErr := config.LoadFile(configPath)
		if loadErr != nil {
			return "", "", loadErr
		}
		configured = cfg.Instances.Main
	}

	baseURL := strings.TrimSpace(configured.APIBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL"))
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	if baseURL == "" {
		baseURL = values[sub2APIBaseURLSetting]
	}
	adminKey := strings.TrimSpace(configured.AdminAPIKey)
	if adminKey == "" {
		adminKey = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY"))
	}
	if adminKey == "" {
		adminKey = values[sub2APIAdminKeySetting]
	}
	if baseURL == "" {
		return "", "", errors.New("Sub2API API 端点未配置，请先在 Sub2API 设置中填写 API 端点")
	}
	if adminKey == "" {
		return "", "", errors.New("Sub2API Admin API Key 未配置，请先在 Sub2API 管理后台生成")
	}
	if _, err := sub2APIAccountTestURL(baseURL, 1); err != nil {
		return "", "", err
	}
	return baseURL, adminKey, nil
}

func sub2APIAccountTestURL(baseURL string, accountID int64) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("Sub2API API 端点不是有效的 HTTP 地址")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("Sub2API API 端点只支持 HTTP 或 HTTPS")
	}
	if parsed.User != nil {
		return "", errors.New("Sub2API API 端点不能包含用户名或密码")
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{"/api/v1", "/v1"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	parsed.Path = path + fmt.Sprintf("/api/v1/admin/accounts/%d/test", accountID)
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}
