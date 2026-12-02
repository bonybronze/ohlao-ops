package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/bejix/upstream-ops/backend/jobs"
	"github.com/gin-gonic/gin"
)

type systemCapabilitiesResponse struct {
	AppTitle             string              `json:"app_title"`
	Version              string              `json:"version"`
	DatabaseDriver       string              `json:"database_driver"`
	AuthEnabled          bool                `json:"auth_enabled"`
	Sub2APIConfigured    bool                `json:"sub2api_configured"`
	Sub2APIConnected     bool                `json:"sub2api_connected"`
	Sub2APIError         string              `json:"sub2api_error,omitempty"`
	Sub2APIWriterMode    string              `json:"sub2api_writer_mode"`
	RedisHotStateEnabled bool                `json:"redis_hot_state_enabled"`
	DesktopMode          bool                `json:"desktop_mode"`
	Jobs                 []jobs.Heartbeat    `json:"jobs"`
}

func registerCapabilities(api *gin.RouterGroup, d *Deps) {
	api.GET("/system/capabilities", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"data": buildSystemCapabilities(c.Request.Context(), d)})
	})
}

func buildSystemCapabilities(ctx context.Context, d *Deps) systemCapabilitiesResponse {
	resp := systemCapabilitiesResponse{
		AppTitle:             "OHLao Ops",
		Version:              global.VERSION,
		DatabaseDriver:       "postgres",
		Sub2APIWriterMode:    newSub2APIWriter().Mode(),
		RedisHotStateEnabled: ohlaoRuntimeHotStateRedisConfigFromEnv("").Enabled,
		Jobs:                 []jobs.Heartbeat{},
	}

	if d != nil {
		resp.DesktopMode = d.DesktopMode
		if d.Runtime != nil {
			if cfg, err := config.LoadRuntime(d.Runtime.ConfigPath()); err == nil {
				if title := strings.TrimSpace(cfg.App.Title); title != "" {
					resp.AppTitle = title
				}
				if drv := strings.ToLower(strings.TrimSpace(cfg.Database.Driver)); drv != "" {
					resp.DatabaseDriver = drv
				}
			}
			resp.AuthEnabled = d.Runtime.CurrentAuth() != nil
		}
		if d.DB != nil && d.DB.Dialector != nil {
			if name := strings.ToLower(strings.TrimSpace(d.DB.Dialector.Name())); name != "" {
				resp.DatabaseDriver = name
			}
		}
		if d.JobRunner != nil {
			if hbs := d.JobRunner.Heartbeats(); len(hbs) > 0 {
				resp.Jobs = hbs
			}
		}
	}

	if strings.TrimSpace(effectiveSub2APIDSN()) != "" {
		resp.Sub2APIConfigured = true
		probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		if _, err := openSub2DB(probeCtx); err != nil {
			resp.Sub2APIError = "主站数据库连接不可用"
		} else {
			resp.Sub2APIConnected = true
		}
	}

	return resp
}
