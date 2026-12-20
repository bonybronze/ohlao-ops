package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/captcha"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerCaptchas(g *gin.RouterGroup, d *Deps) {
	gp := g.Group("/captcha-configs")
	gp.GET("", func(c *gin.Context) {
		list, err := d.Captchas.List()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		ids := make([]uint, len(list))
		for i := range list {
			ids[i] = list[i].ID
		}
		statsMap, err := d.Captchas.SpendStatsBatch(ids, time.Now())
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		out := make([]captchaConfigResponse, 0, len(list))
		for i := range list {
			out = append(out, captchaConfigResponse{CaptchaConfig: list[i], Spend: statsMap[list[i].ID]})
		}
		c.JSON(http.StatusOK, gin.H{"data": out})
	})
	gp.POST("", func(c *gin.Context) { createCaptcha(c, d) })
	gp.PUT("/:id", func(c *gin.Context) { updateCaptcha(c, d) })
	gp.POST("/:id/refresh-balance", func(c *gin.Context) { refreshCaptchaBalance(c, d) })
	gp.DELETE("/:id", func(c *gin.Context) {
		id, err := uintParam(c, "id")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := d.Captchas.Delete(id); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}

type captchaConfigResponse struct {
	storage.CaptchaConfig
	Spend *storage.CaptchaSpendStats `json:"spend,omitempty"`
}

type captchaInput struct {
	Name         string                      `json:"name" binding:"required"`
	Type         storage.CaptchaProviderType `json:"type" binding:"required"`
	APIKey       string                      `json:"api_key"`
	Endpoint     string                      `json:"endpoint"`
	Extra        string                      `json:"extra"`
	Currency     string                      `json:"currency"`
	Enabled      bool                        `json:"enabled"`
	ProxyEnabled bool                        `json:"proxy_enabled"`
}

func createCaptcha(c *gin.Context, d *Deps) {
	var in captchaInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint != "" {
		if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	key, err := d.Cipher.Encrypt(in.APIKey)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	currency := storage.NormalizeCaptchaCurrency(in.Currency, in.Type, "")
	cfg := &storage.CaptchaConfig{
		Name:         in.Name,
		Type:         in.Type,
		APIKeyCipher: key,
		Endpoint:     endpoint,
		Extra:        in.Extra,
		Currency:     currency,
		BalanceUnit:  currency,
		Enabled:      in.Enabled,
		ProxyEnabled: in.ProxyEnabled,
	}
	if err := d.Captchas.Create(cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func refreshCaptchaBalance(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cfg, err := d.Captchas.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	proxyCfg := config.ProxyConfig{}
	if d.Runtime != nil {
		proxyCfg = d.Runtime.CurrentProxy()
	}
	updated, err := captcha.RefreshBalanceWithProxy(c.Request.Context(), d.Captchas, d.Cipher, cfg, proxyCfg)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func updateCaptcha(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cfg, err := d.Captchas.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in captchaInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint != "" {
		if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	prevUnit := storage.NormalizeCaptchaCurrency(cfg.Currency, cfg.Type, cfg.BalanceUnit)
	nextCurrency := storage.NormalizeCaptchaCurrency(in.Currency, in.Type, firstNonEmpty(cfg.Currency, cfg.BalanceUnit))
	cfg.Name = in.Name
	cfg.Type = in.Type
	cfg.Endpoint = endpoint
	cfg.Extra = in.Extra
	cfg.Currency = nextCurrency
	cfg.BalanceUnit = nextCurrency
	cfg.Enabled = in.Enabled
	cfg.ProxyEnabled = in.ProxyEnabled
	if in.APIKey != "" {
		key, err := d.Cipher.Encrypt(in.APIKey)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		cfg.APIKeyCipher = key
	}
	if err := d.Captchas.Update(cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if nextCurrency != prevUnit {
		if err := d.Captchas.ReassignSnapshotUnits(cfg.ID, nextCurrency); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}
