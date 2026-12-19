package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
)

func registerProxyPools(g *gin.RouterGroup, d *Deps) {
	gp := g.Group("/proxy-pools")
	gp.GET("", func(c *gin.Context) { listProxyPools(c, d) })
	gp.POST("", func(c *gin.Context) { createProxyPool(c, d) })
	gp.PUT("/:id", func(c *gin.Context) { updateProxyPool(c, d) })
	gp.DELETE("/:id", func(c *gin.Context) { deleteProxyPool(c, d) })
	gp.POST("/:id/outlets", func(c *gin.Context) { createProxyOutlet(c, d) })

	g.POST("/proxy-outlets/:id", func(c *gin.Context) { updateProxyOutlet(c, d) })
	g.PUT("/proxy-outlets/:id", func(c *gin.Context) { updateProxyOutlet(c, d) })
	g.DELETE("/proxy-outlets/:id", func(c *gin.Context) { deleteProxyOutlet(c, d) })
	g.POST("/proxy-outlets/:id/check", func(c *gin.Context) { checkProxyOutlet(c, d) })
}

type proxyPoolInput struct {
	Name        string `json:"name" binding:"required"`
	Provider    string `json:"provider"`
	BaseURL     string `json:"base_url"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	SortOrder   int    `json:"sort_order"`
}

type proxyPoolUpdateInput struct {
	Name        *string `json:"name"`
	Provider    *string `json:"provider"`
	BaseURL     *string `json:"base_url"`
	Description *string `json:"description"`
	Enabled     *bool   `json:"enabled"`
	SortOrder   *int    `json:"sort_order"`
}

type proxyOutletInput struct {
	Name             string `json:"name" binding:"required"`
	Protocol         string `json:"protocol"`
	Host             string `json:"host" binding:"required"`
	Port             int    `json:"port" binding:"required"`
	Username         string `json:"username"`
	Password         string `json:"password"`
	Tags             string `json:"tags"`
	QualityScore     int    `json:"quality_score"`
	FraudScore       int    `json:"fraud_score"`
	UsedAccountCount int    `json:"used_account_count"`
	Enabled          bool   `json:"enabled"`
}

type proxyOutletUpdateInput struct {
	Name             *string `json:"name"`
	Protocol         *string `json:"protocol"`
	Host             *string `json:"host"`
	Port             *int    `json:"port"`
	Username         *string `json:"username"`
	Password         *string `json:"password"`
	Tags             *string `json:"tags"`
	QualityScore     *int    `json:"quality_score"`
	FraudScore       *int    `json:"fraud_score"`
	UsedAccountCount *int    `json:"used_account_count"`
	Enabled          *bool   `json:"enabled"`
}

func listProxyPools(c *gin.Context, d *Deps) {
	list, err := d.ProxyPools.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func createProxyPool(c *gin.Context, d *Deps) {
	var in proxyPoolInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	pool := &storage.ProxyPool{
		Name:        strings.TrimSpace(in.Name),
		Provider:    normalizeProxyProvider(in.Provider),
		BaseURL:     strings.TrimSpace(in.BaseURL),
		Description: strings.TrimSpace(in.Description),
		Enabled:     in.Enabled,
		SortOrder:   in.SortOrder,
	}
	if pool.Name == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	if err := d.ProxyPools.Create(pool); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": pool})
}

func updateProxyPool(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	pool, err := d.ProxyPools.FindPoolByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in proxyPoolUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Name != nil {
		pool.Name = strings.TrimSpace(*in.Name)
	}
	if in.Provider != nil {
		pool.Provider = normalizeProxyProvider(*in.Provider)
	}
	if in.BaseURL != nil {
		pool.BaseURL = strings.TrimSpace(*in.BaseURL)
	}
	if in.Description != nil {
		pool.Description = strings.TrimSpace(*in.Description)
	}
	if in.Enabled != nil {
		pool.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		pool.SortOrder = *in.SortOrder
	}
	if pool.Name == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	if err := d.ProxyPools.Update(pool); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": pool})
}

func deleteProxyPool(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.ProxyPools.Delete(id); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}

func createProxyOutlet(c *gin.Context, d *Deps) {
	poolID, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if _, err := d.ProxyPools.FindPoolByID(poolID); err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in proxyOutletInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	outlet, err := buildProxyOutlet(poolID, in, d)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.ProxyPools.CreateOutlet(outlet); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": outlet})
}

func updateProxyOutlet(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	outlet, err := d.ProxyPools.FindOutletByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in proxyOutletUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := applyProxyOutletUpdate(outlet, in, d); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.ProxyPools.UpdateOutlet(outlet); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": outlet})
}

func deleteProxyOutlet(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.ProxyPools.DeleteOutlet(id); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}

func checkProxyOutlet(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	outlet, err := d.ProxyPools.FindOutletByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	ip, latency, checkErr := probeProxyOutlet(c.Request.Context(), outlet, d)
	now := time.Now()
	errText := ""
	if checkErr != nil {
		errText = checkErr.Error()
	}
	if err := d.ProxyPools.UpdateOutletCheck(outlet.ID, ip, latency, now, errText); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	outlet.LastIP = ip
	outlet.LastLatencyMS = latency
	outlet.LastCheckedAt = &now
	outlet.LastError = errText
	c.JSON(http.StatusOK, gin.H{"data": outlet})
}

func buildProxyOutlet(poolID uint, in proxyOutletInput, d *Deps) (*storage.ProxyOutlet, error) {
	outlet := &storage.ProxyOutlet{
		PoolID:           poolID,
		Name:             strings.TrimSpace(in.Name),
		Protocol:         normalizeProxyProtocol(in.Protocol),
		Host:             strings.TrimSpace(in.Host),
		Port:             in.Port,
		Username:         strings.TrimSpace(in.Username),
		Tags:             strings.TrimSpace(in.Tags),
		QualityScore:     clampScore(in.QualityScore),
		FraudScore:       clampScore(in.FraudScore),
		UsedAccountCount: maxInt(in.UsedAccountCount, 0),
		Enabled:          in.Enabled,
	}
	if outlet.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if outlet.Host == "" || outlet.Port <= 0 {
		return nil, fmt.Errorf("host and port are required")
	}
	if strings.TrimSpace(in.Password) != "" {
		enc, err := d.Cipher.Encrypt(in.Password)
		if err != nil {
			return nil, err
		}
		outlet.PasswordCipher = enc
	}
	return outlet, nil
}

func applyProxyOutletUpdate(outlet *storage.ProxyOutlet, in proxyOutletUpdateInput, d *Deps) error {
	if in.Name != nil {
		outlet.Name = strings.TrimSpace(*in.Name)
	}
	if in.Protocol != nil {
		outlet.Protocol = normalizeProxyProtocol(*in.Protocol)
	}
	if in.Host != nil {
		outlet.Host = strings.TrimSpace(*in.Host)
	}
	if in.Port != nil {
		outlet.Port = *in.Port
	}
	if in.Username != nil {
		outlet.Username = strings.TrimSpace(*in.Username)
	}
	if in.Password != nil {
		if strings.TrimSpace(*in.Password) == "" {
			outlet.PasswordCipher = ""
		} else {
			enc, err := d.Cipher.Encrypt(*in.Password)
			if err != nil {
				return err
			}
			outlet.PasswordCipher = enc
		}
	}
	if in.Tags != nil {
		outlet.Tags = strings.TrimSpace(*in.Tags)
	}
	if in.QualityScore != nil {
		outlet.QualityScore = clampScore(*in.QualityScore)
	}
	if in.FraudScore != nil {
		outlet.FraudScore = clampScore(*in.FraudScore)
	}
	if in.UsedAccountCount != nil {
		outlet.UsedAccountCount = maxInt(*in.UsedAccountCount, 0)
	}
	if in.Enabled != nil {
		outlet.Enabled = *in.Enabled
	}
	if outlet.Name == "" {
		return fmt.Errorf("name is required")
	}
	if outlet.Host == "" || outlet.Port <= 0 {
		return fmt.Errorf("host and port are required")
	}
	return nil
}

func probeProxyOutlet(ctx context.Context, outlet *storage.ProxyOutlet, d *Deps) (string, *int64, error) {
	proxyURL, err := proxyOutletURL(outlet, d)
	if err != nil {
		return "", nil, err
	}
	client := resty.NewWithClient(&http.Client{
		Timeout:   15 * time.Second,
		Transport: connector.PooledProxyTransport(proxyURL),
	}).SetHeader("Accept", "application/json")

	providers := make([]proxyIPProvider, len(proxyIPProviders))
	copy(providers, proxyIPProviders)
	for i := range providers {
		provider := providers[i]
		started := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		resp, err := client.R().SetContext(reqCtx).Get(provider.url)
		cancel()
		latency := time.Since(started).Milliseconds()
		if err != nil {
			providers[i].lastErr = err
			continue
		}
		if resp.IsError() {
			providers[i].lastErr = fmt.Errorf("HTTP %d", resp.StatusCode())
			continue
		}
		ip := provider.parseIP(resp.Body())
		if ip == "" {
			providers[i].lastErr = fmt.Errorf("%s 未返回 IP", provider.name)
			continue
		}
		return ip, &latency, nil
	}
	for i := len(providers) - 1; i >= 0; i-- {
		if providers[i].lastErr != nil {
			return "", nil, providers[i].lastErr
		}
	}
	return "", nil, fmt.Errorf("代理检测失败")
}

func proxyOutletURL(outlet *storage.ProxyOutlet, d *Deps) (string, error) {
	if outlet.Host == "" || outlet.Port <= 0 {
		return "", fmt.Errorf("host and port are required")
	}
	u := &url.URL{
		Scheme: normalizeProxyProtocol(outlet.Protocol),
		Host:   fmt.Sprintf("%s:%d", outlet.Host, outlet.Port),
	}
	if outlet.Username != "" {
		password := ""
		if outlet.PasswordCipher != "" {
			raw, err := d.Cipher.Decrypt(outlet.PasswordCipher)
			if err != nil {
				return "", err
			}
			password = raw
		}
		u.User = url.UserPassword(outlet.Username, password)
	}
	return u.String(), nil
}

func normalizeProxyProvider(provider string) string {
	value := strings.ToLower(strings.TrimSpace(provider))
	if value == "" {
		return "custom"
	}
	return value
}

func normalizeProxyProtocol(protocol string) string {
	value := strings.ToLower(strings.TrimSpace(protocol))
	switch value {
	case "http", "https", "socks5":
		return value
	default:
		return "socks5"
	}
}

func clampScore(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
