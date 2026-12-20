// Package captcha 提供 Cloudflare Turnstile 打码统一接口与 CapSolver / 2Captcha / AntiCaptcha / YesCaptcha 四种实现。
//
// 后续若要拆为子包，仅需把每种实现迁出，通过 init() 调用 Register 即可。
package captcha

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/go-resty/resty/v2"
)

// Provider 打码平台抽象。所有实现都返回可作为 Turnstile token 的字符串。
//
// 字段含义与 CLAUDE.md 中给出的接口一致：
//
//	SolveTurnstile(siteKey, pageURL) (token, error)
type Provider interface {
	SolveTurnstile(ctx context.Context, siteKey, pageURL string) (string, error)
}

type ProxySetter interface {
	SetProxy(proxyURL string)
}

// Config 构造 Provider 所需的配置参数。APIKey 来自 storage.CaptchaConfig 解密后填入。
type Config struct {
	APIKey   string
	Endpoint string
	Extra    string // JSON
	ProxyURL string
}

// Factory 用 Config 构造一个 Provider。
type Factory func(Config) Provider

var (
	mu                             sync.RWMutex
	registry                       = map[storage.CaptchaProviderType]Factory{}
	captchaDirectSafeTransportOnce sync.Once
	captchaDirectSafeTransport     *http.Transport
)

func captchaDirectTransport() *http.Transport {
	captchaDirectSafeTransportOnce.Do(func() {
		captchaDirectSafeTransport = outbound.NewSafeTransport(10*time.Second, 10*time.Second, 20*time.Second)
	})
	return captchaDirectSafeTransport
}

func newCaptchaHTTPClient(proxyURL string, timeout time.Duration) *resty.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := captchaDirectTransport()
	if trimmed := strings.TrimSpace(proxyURL); trimmed != "" {
		transport = connector.PooledProxyTransport(trimmed)
	}
	return resty.NewWithClient(&http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: outbound.SafeRedirectCheck,
	})
}

func setCaptchaClientProxy(client *resty.Client, proxyURL string) {
	if client == nil {
		return
	}
	if trimmed := strings.TrimSpace(proxyURL); trimmed != "" {
		client.SetTransport(connector.PooledProxyTransport(trimmed))
		return
	}
	client.SetTransport(captchaDirectTransport())
}

// Register 在 init() 中注册具体的打码 provider。
func Register(t storage.CaptchaProviderType, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	registry[t] = f
}

// Build 根据 CaptchaConfig + 已解密的 APIKey 构造 Provider。
func Build(cfg *storage.CaptchaConfig, apiKey string) (Provider, error) {
	return BuildWithProxy(cfg, apiKey, "")
}

func BuildWithProxy(cfg *storage.CaptchaConfig, apiKey string, proxyURL string) (Provider, error) {
	if cfg == nil {
		return nil, errors.New("captcha config is nil")
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint != "" {
		if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
			return nil, fmt.Errorf("invalid captcha endpoint: %w", err)
		}
	}
	mu.RLock()
	defer mu.RUnlock()
	f, ok := registry[cfg.Type]
	if !ok {
		return nil, fmt.Errorf("unknown captcha provider: %s", cfg.Type)
	}
	p := f(Config{APIKey: apiKey, Endpoint: endpoint, Extra: cfg.Extra, ProxyURL: proxyURL})
	if proxyURL != "" {
		if setter, ok := p.(ProxySetter); ok {
			setter.SetProxy(proxyURL)
		}
	}
	return p, nil
}
