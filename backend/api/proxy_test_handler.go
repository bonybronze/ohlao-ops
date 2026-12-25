package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
)

type proxyTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	IP        string `json:"ip"`
	Provider  string `json:"provider"`
	Error     string `json:"error,omitempty"`
}

type proxyIPProvider struct {
	name    string
	url     string
	parseIP func([]byte) string
	lastErr error
}

var proxyIPProviders = []proxyIPProvider{
	{
		name: "ipify",
		url:  "https://api.ipify.org?format=json",
		parseIP: func(body []byte) string {
			var out struct {
				IP string `json:"ip"`
			}
			_ = json.Unmarshal(body, &out)
			return out.IP
		},
	},
	{
		name: "ipinfo",
		url:  "https://ipinfo.io/json",
		parseIP: func(body []byte) string {
			var out struct {
				IP string `json:"ip"`
			}
			_ = json.Unmarshal(body, &out)
			return out.IP
		},
	},
}

// probeProxyURL 通过统一的安全重定向校验探活代理出口并返回出口 IP、命中源和耗时。
func probeProxyURL(ctx context.Context, proxyURL string) (ip string, providerName string, latencyMS int64, err error) {
	providers := make([]proxyIPProvider, len(proxyIPProviders))
	copy(providers, proxyIPProviders)

	client := resty.NewWithClient(&http.Client{
		Timeout:       15 * time.Second,
		Transport:     connector.PooledProxyTransport(proxyURL),
		CheckRedirect: outbound.SafeRedirectCheck,
	}).SetHeader("Accept", "application/json")

	for i := range providers {
		provider := providers[i]
		started := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		resp, reqErr := client.R().SetContext(reqCtx).Get(provider.url)
		cancel()
		latency := time.Since(started).Milliseconds()
		if reqErr != nil {
			providers[i].lastErr = reqErr
			continue
		}
		if resp.IsError() {
			providers[i].lastErr = fmt.Errorf("HTTP %d", resp.StatusCode())
			continue
		}
		parsedIP := provider.parseIP(resp.Body())
		if parsedIP == "" {
			providers[i].lastErr = fmt.Errorf("%s 未返回 IP", provider.name)
			continue
		}
		return parsedIP, provider.name, latency, nil
	}

	for i := len(providers) - 1; i >= 0; i-- {
		if providers[i].lastErr != nil {
			return "", "", 0, fmt.Errorf("%s: %w", providers[i].name, providers[i].lastErr)
		}
	}
	return "", "", 0, fmt.Errorf("代理检测失败")
}

func testProxy(c *gin.Context, d *Deps) {
	var in config.ProxyConfig
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Password == "" && d != nil && d.Runtime != nil {
		if cfg, err := config.LoadRuntime(d.Runtime.ConfigPath()); err == nil {
			if strings.EqualFold(strings.TrimSpace(in.Protocol), strings.TrimSpace(cfg.Proxy.Protocol)) &&
				strings.EqualFold(strings.TrimSpace(in.Host), strings.TrimSpace(cfg.Proxy.Host)) &&
				in.Port == cfg.Proxy.Port &&
				in.Username == cfg.Proxy.Username {
				in.Password = cfg.Proxy.Password
			}
		}
	}
	proxyURL, err := in.URL()
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	ip, provider, latency, err := probeProxyURL(c.Request.Context(), proxyURL)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": proxyTestResult{OK: false, Error: err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": proxyTestResult{
		OK:        true,
		LatencyMS: latency,
		IP:        ip,
		Provider:  provider,
	}})
}
