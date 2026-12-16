package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/gin-gonic/gin"
)

type mainInstanceConfigView struct {
	APIBaseURL            string `json:"api_base_url"`
	AdminAPIKeyConfigured bool   `json:"admin_api_key_configured"`
	DatabaseHost          string `json:"database_host"`
	DatabasePort          int    `json:"database_port"`
}

type mainInstanceConfigInput struct {
	APIBaseURL   *string `json:"api_base_url"`
	AdminAPIKey  *string `json:"admin_api_key"`
	DatabaseHost *string `json:"database_host"`
	DatabasePort *int    `json:"database_port"`
}

func registerInstanceConfig(g *gin.RouterGroup, d *Deps) {
	g.GET("/instances/main/config", func(c *gin.Context) { getMainInstanceConfig(c, d) })
	g.PUT("/instances/main/config", func(c *gin.Context) { updateMainInstanceConfig(c, d) })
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

	c.JSON(http.StatusOK, gin.H{"data": mainInstanceConfigView{
		APIBaseURL:            baseURL,
		AdminAPIKeyConfigured: adminKeyConfigured,
		DatabaseHost:          database.Sub2APIHost,
		DatabasePort:          database.Sub2APIPort,
	}})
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
	databaseChangeRequested := (in.DatabaseHost != nil && strings.TrimSpace(*in.DatabaseHost) != "") ||
		(in.DatabasePort != nil && *in.DatabasePort != 0)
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
	// An empty Key deliberately means "keep the current value". There is no
	// destructive clear action in this form, so a mistyped blank cannot disable
	// account checks accidentally.
	if in.AdminAPIKey != nil && strings.TrimSpace(*in.AdminAPIKey) != "" {
		cfg.Instances.Main.AdminAPIKey = strings.TrimSpace(*in.AdminAPIKey)
	}

	if err := config.Save(path, cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if cfg.Instances.Main.DatabaseHost != "" && cfg.Instances.Main.DatabasePort > 0 {
		configureSub2APIEndpoint(cfg.Instances.Main.DatabaseHost, cfg.Instances.Main.DatabasePort)
	}

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"message": "主实例配置已保存",
		"config": mainInstanceConfigView{
			APIBaseURL:            cfg.Instances.Main.APIBaseURL,
			AdminAPIKeyConfigured: strings.TrimSpace(cfg.Instances.Main.AdminAPIKey) != "" || strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY")) != "",
			DatabaseHost:          cfg.Instances.Main.DatabaseHost,
			DatabasePort:          cfg.Instances.Main.DatabasePort,
		},
	}})
}

func validateSub2APIBaseURL(raw string) error {
	if _, err := sub2APIAccountTestURL(raw, 1); err != nil {
		return err
	}
	return nil
}
