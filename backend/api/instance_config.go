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
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
)

type mainInstanceConfigView struct {
	DisplayName           string `json:"display_name"`
	APIBaseURL            string `json:"api_base_url"`
	AdminAPIKeyConfigured bool   `json:"admin_api_key_configured"`
	DatabaseDSNConfigured bool   `json:"database_dsn_configured"`
	DatabaseDSNFromEnv    bool   `json:"database_dsn_from_env"`
	DatabaseHost          string `json:"database_host"`
	DatabasePort          int    `json:"database_port"`
	WriteDisabled         bool   `json:"write_disabled"`
}

type mainInstanceConfigInput struct {
	DisplayName      *string `json:"display_name"`
	APIBaseURL       *string `json:"api_base_url"`
	AdminAPIKey      *string `json:"admin_api_key"`
	ClearAdminAPIKey bool    `json:"clear_admin_api_key"`
	DatabaseDSN      *string `json:"database_dsn"`
	ClearDatabaseDSN bool    `json:"clear_database_dsn"`
	DatabaseHost     *string `json:"database_host"`
	DatabasePort     *int    `json:"database_port"`
}

type mainInstanceTestResult struct {
	OK            bool                          `json:"ok"`
	DBConfigured  bool                          `json:"db_configured"`
	DBOK          bool                          `json:"db_ok"`
	DBError       string                        `json:"db_error,omitempty"`
	DBTablesOK    bool                          `json:"db_tables_ok"`
	MissingTables []string                      `json:"missing_tables,omitempty"`
	APIConfigured bool                          `json:"api_configured"`
	APIOK         bool                          `json:"api_ok"`
	APIError      string                        `json:"api_error,omitempty"`
	GroupCount    int                           `json:"group_count,omitempty"`
	WriteDisabled bool                          `json:"write_disabled"`
	Capabilities  *sub2api.AdminKeyCapabilities `json:"capabilities,omitempty"`
}

func registerInstanceConfig(g *gin.RouterGroup, d *Deps) {
	g.GET("/instances/main/config", func(c *gin.Context) { getMainInstanceConfig(c, d) })
	g.PUT("/instances/main/config", func(c *gin.Context) { updateMainInstanceConfig(c, d) })
	g.POST("/instances/main/test-connection", func(c *gin.Context) { testMainInstanceConnection(c, d) })
}

func buildMainInstanceConfigView(cfg config.Config, baseURL string, adminKeyConfigured bool, database config.AccountingConfig) mainInstanceConfigView {
	uiDSN := strings.TrimSpace(cfg.Instances.Main.DatabaseDSN)
	envDSN := strings.TrimSpace(os.Getenv("SUB2API_DATABASE_DSN"))
	if database.Sub2APIHost == "" && uiDSN != "" {
		parsed := accountingSourceFromDSN(uiDSN)
		if parsed.Sub2APIHost != "" {
			database.Sub2APIHost = parsed.Sub2APIHost
			database.Sub2APIPort = parsed.Sub2APIPort
		}
	}
	return mainInstanceConfigView{
		DisplayName:           strings.TrimSpace(cfg.Instances.Main.DisplayName),
		APIBaseURL:            baseURL,
		AdminAPIKeyConfigured: adminKeyConfigured,
		DatabaseDSNConfigured: uiDSN != "" || envDSN != "",
		DatabaseDSNFromEnv:    uiDSN == "" && envDSN != "",
		DatabaseHost:          database.Sub2APIHost,
		DatabasePort:          database.Sub2APIPort,
		WriteDisabled:         sub2api.WriteDisabled(),
	}
}

func getMainInstanceConfig(c *gin.Context, d *Deps) {
	cfg, err := config.LoadFile(d.Runtime.ConfigPath())
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	baseURL := strings.TrimSpace(cfg.Instances.Main.APIBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL"))
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	database := effectiveMainAccountingSourceConfig(*cfg)
	adminKeyConfigured := strings.TrimSpace(cfg.Instances.Main.AdminAPIKey) != "" || strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY")) != ""

	// Keep the existing Sub2API settings-table deployment working while the
	// instance-level configuration is being adopted.
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	if baseURL == "" || !adminKeyConfigured {
		if db, dbErr := openSub2DB(ctx); dbErr == nil {
			values, settingsErr := loadSub2APIAdminSettings(ctx, db)
			if settingsErr == nil {
				if baseURL == "" {
					baseURL = values[sub2APIBaseURLSetting]
				}
				if strings.TrimSpace(cfg.Instances.Main.DatabaseHost) == "" || cfg.Instances.Main.DatabasePort <= 0 {
					database = effectiveAccountingSourceConfig(cfg.Accounting)
				}
				if !adminKeyConfigured {
					adminKeyConfigured = values[sub2APIAdminKeySetting] != ""
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": buildMainInstanceConfigView(*cfg, baseURL, adminKeyConfigured, database)})
}

func validateSub2APIPostgresDSN(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return errors.New("Sub2API PostgreSQL DSN 格式无效")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "postgres" && scheme != "postgresql" {
		return errors.New("Sub2API 数据库连接串仅支持 postgres:// 或 postgresql://")
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return errors.New("Sub2API 数据库连接串缺少主机地址")
	}
	return nil
}

func updateMainInstanceConfig(c *gin.Context, d *Deps) {
	var in mainInstanceConfigInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	path := d.Runtime.ConfigPath()
	cfg, err := config.LoadFile(path)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	if in.DisplayName != nil {
		cfg.Instances.Main.DisplayName = strings.TrimSpace(*in.DisplayName)
	}
	if in.APIBaseURL != nil {
		raw := strings.TrimSpace(*in.APIBaseURL)
		if raw != "" {
			if err := validateSub2APIBaseURL(raw); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
		}
		cfg.Instances.Main.APIBaseURL = strings.TrimRight(raw, "/")
	}
	if in.ClearDatabaseDSN {
		cfg.Instances.Main.DatabaseDSN = ""
		cfg.Instances.Main.DatabaseHost = ""
		cfg.Instances.Main.DatabasePort = 0
	} else if in.DatabaseDSN != nil && strings.TrimSpace(*in.DatabaseDSN) != "" {
		rawDSN := strings.TrimSpace(*in.DatabaseDSN)
		if err := validateSub2APIPostgresDSN(rawDSN); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		cfg.Instances.Main.DatabaseDSN = rawDSN
		parsed := accountingSourceFromDSN(rawDSN)
		if parsed.Sub2APIHost != "" && parsed.Sub2APIPort > 0 {
			cfg.Instances.Main.DatabaseHost = parsed.Sub2APIHost
			cfg.Instances.Main.DatabasePort = parsed.Sub2APIPort
		}
	}
	databaseChangeRequested := !in.ClearDatabaseDSN && (in.DatabaseDSN == nil || strings.TrimSpace(*in.DatabaseDSN) == "") &&
		((in.DatabaseHost != nil && strings.TrimSpace(*in.DatabaseHost) != "") ||
			(in.DatabasePort != nil && *in.DatabasePort != 0))
	if databaseChangeRequested {
		host := cfg.Instances.Main.DatabaseHost
		port := cfg.Instances.Main.DatabasePort
		if in.DatabaseHost != nil {
			host = strings.TrimSpace(*in.DatabaseHost)
		}
		if in.DatabasePort != nil {
			port = *in.DatabasePort
		}
		if host == "" || port <= 0 || port > 65535 {
			fail(c, http.StatusBadRequest, errors.New("数据库主机和端口必须完整且有效"))
			return
		}
		cfg.Instances.Main.DatabaseHost = host
		cfg.Instances.Main.DatabasePort = port
	}
	if in.ClearAdminAPIKey {
		cfg.Instances.Main.AdminAPIKey = ""
	} else if in.AdminAPIKey != nil && strings.TrimSpace(*in.AdminAPIKey) != "" {
		cfg.Instances.Main.AdminAPIKey = strings.TrimSpace(*in.AdminAPIKey)
	}

	if err := config.Save(path, cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	configureSub2APIDSN(cfg.Instances.Main.DatabaseDSN)
	if cfg.Instances.Main.DatabaseHost != "" && cfg.Instances.Main.DatabasePort > 0 {
		configureSub2APIEndpoint(cfg.Instances.Main.DatabaseHost, cfg.Instances.Main.DatabasePort)
	} else if in.ClearDatabaseDSN {
		configureSub2APIEndpoint("", 0)
	}
	configureSub2APIAdminCredentials(cfg.Instances.Main.APIBaseURL, cfg.Instances.Main.AdminAPIKey)
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)

	adminKeyConfigured := strings.TrimSpace(cfg.Instances.Main.AdminAPIKey) != "" || strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY")) != ""
	database := effectiveMainAccountingSourceConfig(*cfg)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"message": "主实例配置已保存并立即生效",
		"config":  buildMainInstanceConfigView(*cfg, cfg.Instances.Main.APIBaseURL, adminKeyConfigured, database),
	}})
}

func testMainInstanceConnection(c *gin.Context, d *Deps) {
	var in mainInstanceConfigInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	cfg := &config.Config{}
	if d != nil && d.Runtime != nil {
		if loaded, err := config.LoadFile(d.Runtime.ConfigPath()); err == nil && loaded != nil {
			cfg = loaded
		}
	}

	// Resolve effective DSN for test (draft > stored UI DSN > env DSN).
	dsn := strings.TrimSpace(cfg.Instances.Main.DatabaseDSN)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("SUB2API_DATABASE_DSN"))
	}
	if in.ClearDatabaseDSN {
		dsn = strings.TrimSpace(os.Getenv("SUB2API_DATABASE_DSN"))
	} else if in.DatabaseDSN != nil && strings.TrimSpace(*in.DatabaseDSN) != "" {
		dsn = strings.TrimSpace(*in.DatabaseDSN)
		if err := validateSub2APIPostgresDSN(dsn); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	} else if dsn != "" {
		host := cfg.Instances.Main.DatabaseHost
		port := cfg.Instances.Main.DatabasePort
		if in.DatabaseHost != nil && strings.TrimSpace(*in.DatabaseHost) != "" {
			host = strings.TrimSpace(*in.DatabaseHost)
		}
		if in.DatabasePort != nil && *in.DatabasePort > 0 {
			port = *in.DatabasePort
		}
		if host != "" && port > 0 && port <= 65535 {
			if u, uErr := url.Parse(dsn); uErr == nil && u.Hostname() != "" {
				u.Host = fmt.Sprintf("%s:%d", host, port)
				dsn = u.String()
			}
		}
	}

	baseURL := strings.TrimSpace(cfg.Instances.Main.APIBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL"))
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	if in.APIBaseURL != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(*in.APIBaseURL), "/")
	}
	adminKey := strings.TrimSpace(cfg.Instances.Main.AdminAPIKey)
	if adminKey == "" {
		adminKey = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY"))
	}
	if in.ClearAdminAPIKey {
		adminKey = ""
	} else if in.AdminAPIKey != nil && strings.TrimSpace(*in.AdminAPIKey) != "" {
		adminKey = strings.TrimSpace(*in.AdminAPIKey)
	}

	res := mainInstanceTestResult{
		DBConfigured:  dsn != "",
		APIConfigured: baseURL != "" && adminKey != "",
		WriteDisabled: sub2api.WriteDisabled(),
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()

	if res.DBConfigured {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			res.DBError = err.Error()
		} else {
			defer db.Close()
			if err := db.PingContext(ctx); err != nil {
				res.DBError = err.Error()
			} else {
				res.DBOK = true
				required := []string{"accounts", "groups", "usage_logs", "users"}
				missing := []string{}
				for _, tbl := range required {
					var exists bool
					if qErr := db.QueryRowContext(
						ctx,
						`select to_regclass($1) is not null`,
						"public."+tbl,
					).Scan(&exists); qErr != nil || !exists {
						missing = append(missing, tbl)
					}
				}
				res.MissingTables = missing
				res.DBTablesOK = len(missing) == 0
			}
		}
	}

	if res.APIConfigured {
		if err := validateSub2APIBaseURL(baseURL); err != nil {
			res.APIError = err.Error()
		} else {
			client := sub2api.NewLocalGroupAdminClientWithConfig(baseURL, adminKey, nil)
			groups, err := client.ListLocalGroups(ctx)
			if err != nil {
				res.APIError = err.Error()
			} else {
				res.APIOK = true
				res.GroupCount = len(groups)
				opsClient := sub2api.NewAccountOpsClientWithConfig(baseURL, adminKey, nil)
				caps := opsClient.ProbeAdminKeyCapabilities(ctx, true)
				res.Capabilities = &caps
			}
		}
	}

	res.OK = (!res.DBConfigured || res.DBOK) && (!res.APIConfigured || res.APIOK) && (res.DBConfigured || res.APIConfigured)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func validateSub2APIBaseURL(raw string) error {
	if _, err := sub2APIAccountTestURL(raw, 1); err != nil {
		return err
	}
	return nil
}
