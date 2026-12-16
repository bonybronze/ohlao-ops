// Package weixiang 实现「微象 / 未象AI」(weixiangapi.com) 的 connector。
//
// 这个站点不是 NewAPI 也不是 Sub2API：前端是自研的 studio，没有「访问令牌」页面，
// /api/pricing、/api/user/*、/api/token/* 全部 404，所以用 newapi 类型永远抓不到东西。
// 它对外只提供一套 Bearer yz_ 密钥的开放 API：
//
//	GET  {base}/me          账号信息（校验密钥是否有效）
//	GET  {base}/models      型号清单：每个型号自带 unit / unitPriceFen / resolutionUnitPriceFen
//	GET  {base}/media/jobs  任务列表：wallet.availableFen 就是余额
//
// 因此 OPS 只从它这里拿三样东西：型号（=模型）、单价、余额。
// 它没有 NewAPI 那套「分组 × 倍率」，分组名只是站点自带的展示分组（SD2.5组 / Kling 4 等）。
package weixiang

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/go-resty/resty/v2"
)

func init() {
	connector.Register(connector.TypeWeixiang, func() connector.Connector { return New() })
}

type Client struct {
	http *resty.Client
}

func New() *Client {
	c := resty.New().
		SetTransport(connector.PooledTransport()).
		SetTimeout(30*time.Second).
		SetHeader("User-Agent", "upstream-ops/0.1").
		SetHeader("Accept", "application/json")
	return &Client{http: c}
}

func (c *Client) SetProxy(proxyURL string) {
	if strings.TrimSpace(proxyURL) == "" {
		return
	}
	c.http.SetTransport(connector.PooledProxyTransport(proxyURL))
}

func (c *Client) SetHTTPConfig(cfg connector.HTTPConfig) {
	if cfg.Timeout > 0 {
		c.http.SetTimeout(cfg.Timeout)
	}
	if strings.TrimSpace(cfg.UserAgent) != "" {
		c.http.SetHeader("User-Agent", cfg.UserAgent)
	}
}

// apiBase 返回开放 API 前缀。渠道里填 https://weixiangapi.com 或直接填到 /api/v1/openapi 都能用。
func apiBase(ch *connector.Channel) string {
	base := strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/")
	if strings.HasSuffix(base, "/api/v1/openapi") {
		return base
	}
	if strings.HasSuffix(base, "/api/v1") {
		return base + "/openapi"
	}
	return base + "/api/v1/openapi"
}

func (c *Client) getJSON(ctx context.Context, url string, session *connector.AuthSession) ([]byte, error) {
	key := ""
	if session != nil {
		key = strings.TrimSpace(session.APIKey)
	}
	if key == "" {
		return nil, errors.New("微象渠道缺少 API Key（yz_ 开头），请在渠道凭据里重新填写")
	}
	backoffs := []time.Duration{2 * time.Second, 6 * time.Second}
	transientRetried := false
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, url)
		if slotErr != nil {
			return nil, slotErr
		}
		resp, err := c.http.R().
			SetContext(ctx).
			SetHeader("Authorization", "Bearer "+key).
			SetHeader("X-Weixiang-Contract", "2").
			Get(url)
		release()
		if err != nil {
			if !transientRetried && connector.IsTransientError(err) && connector.SleepWithContext(ctx, 1*time.Second) {
				transientRetried = true
				continue
			}
			return nil, err
		}
		if resp.StatusCode() == http.StatusTooManyRequests && attempt < len(backoffs) {
			httpErr := connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
			wait := connector.RetryAfterDuration(httpErr)
			if wait <= 0 {
				wait = backoffs[attempt]
			}
			if wait > 30*time.Second {
				wait = 30 * time.Second
			}
			if !connector.SleepWithContext(ctx, wait) {
				return nil, httpErr
			}
			continue
		}
		if !transientRetried && (resp.StatusCode() == http.StatusBadGateway || resp.StatusCode() == http.StatusServiceUnavailable || resp.StatusCode() == http.StatusGatewayTimeout) {
			if connector.SleepWithContext(ctx, 1*time.Second) {
				transientRetried = true
				continue
			}
		}
		if resp.IsError() {
			return nil, connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
		}
		return resp.Body(), nil
	}
	return nil, errors.New("weixiang request exhausted retries")
}

func (c *Client) GetTurnstileSiteKey(context.Context, *connector.Channel) (string, error) {
	// 微象站点没有 Turnstile，且开放 API 不走浏览器登录。
	return "", nil
}

func (c *Client) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	return nil, errors.New("微象站点只支持 API Key（yz_ 开头）免登录模式，请把凭据模式切换为 API Key")
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	if _, err := c.getJSON(ctx, apiBase(ch)+"/me", session); err != nil {
		return fmt.Errorf("weixiang me: %w", err)
	}
	return nil
}

type wxWallet struct {
	AvailableFen float64 `json:"availableFen"`
	CreditedFen  float64 `json:"creditedFen"`
	HeldFen      float64 `json:"heldFen"`
	SpentFen     float64 `json:"spentFen"`
}

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	body, err := c.getJSON(ctx, apiBase(ch)+"/media/jobs?limit=1", session)
	if err != nil {
		return nil, fmt.Errorf("weixiang wallet: %w", err)
	}
	var payload struct {
		Wallet wxWallet `json:"wallet"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("weixiang wallet decode: %w", err)
	}
	// 分 → 元
	balance := payload.Wallet.AvailableFen / 100
	return &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(balance, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		SampledAt: time.Now(),
	}, nil
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	body, err := c.getJSON(ctx, apiBase(ch)+"/media/jobs?limit=200", session)
	if err != nil {
		return nil, fmt.Errorf("weixiang costs: %w", err)
	}
	var payload struct {
		Wallet wxWallet `json:"wallet"`
		Jobs   []struct {
			AmountFen float64 `json:"amountFen"`
			CreatedAt string  `json:"createdAt"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("weixiang costs decode: %w", err)
	}
	// 今日消费按任务创建时间（站点返回 UTC）折算到本地日期。
	now := time.Now()
	today := now.Format("2006-01-02")
	todayFen := 0.0
	for _, job := range payload.Jobs {
		if strings.TrimSpace(job.CreatedAt) == "" {
			continue
		}
		ts, parseErr := time.Parse(time.RFC3339Nano, job.CreatedAt)
		if parseErr != nil {
			continue
		}
		if ts.Local().Format("2006-01-02") == today {
			todayFen += job.AmountFen
		}
	}
	return &connector.CostResult{
		TodayCost: connector.ApplyRechargeMultiplier(todayFen/100, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		TotalCost: connector.ApplyRechargeMultiplier(payload.Wallet.SpentFen/100, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetRates(context.Context, *connector.Channel, *connector.AuthSession) (connector.RateCollection, error) {
	// 微象没有「分组倍率」，价格就是每个型号的单价，倍率快照留空。
	return connector.RateCollection{Items: nil, Complete: true}, nil
}

func (c *Client) GetAnnouncements(context.Context, *connector.Channel, *connector.AuthSession) ([]connector.AnnouncementResult, error) {
	return nil, nil
}

func unsupported(what string) error {
	return fmt.Errorf("微象站点暂不支持%s (%w)", what, connector.ErrUnsupported)
}

func (c *Client) RedeemCode(context.Context, *connector.Channel, *connector.AuthSession, string) (*connector.RedeemResult, error) {
	return nil, unsupported("在线兑换")
}

func (c *Client) GetRechargeInfo(context.Context, *connector.Channel, *connector.AuthSession) (*connector.RechargeInfo, error) {
	return nil, unsupported("读取充值配置")
}

func (c *Client) CreateRecharge(context.Context, *connector.Channel, *connector.AuthSession, connector.RechargeRequest) (*connector.RechargeLaunch, error) {
	return nil, unsupported("在线充值")
}

func (c *Client) GetSubscriptionInfo(context.Context, *connector.Channel, *connector.AuthSession) (*connector.SubscriptionInfo, error) {
	return nil, unsupported("订阅套餐")
}

func (c *Client) CreateSubscription(context.Context, *connector.Channel, *connector.AuthSession, connector.SubscriptionRequest) (*connector.SubscriptionLaunch, error) {
	return nil, unsupported("订阅购买")
}

func (c *Client) GetSubscriptionUsage(context.Context, *connector.Channel, *connector.AuthSession) (*connector.SubscriptionUsageInfo, error) {
	return nil, unsupported("订阅用量")
}

func (c *Client) ListAPIKeys(context.Context, *connector.Channel, *connector.AuthSession, connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	return nil, unsupported("令牌列表")
}

func (c *Client) ListAPIKeyGroups(context.Context, *connector.Channel, *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	return nil, unsupported("令牌分组")
}

func (c *Client) CreateAPIKey(context.Context, *connector.Channel, *connector.AuthSession, connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	return nil, unsupported("创建令牌")
}

func (c *Client) UpdateAPIKey(context.Context, *connector.Channel, *connector.AuthSession, int64, connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	return nil, unsupported("修改令牌")
}

func (c *Client) DeleteAPIKey(context.Context, *connector.Channel, *connector.AuthSession, int64) error {
	return unsupported("删除令牌")
}

func (c *Client) RevealAPIKey(context.Context, *connector.Channel, *connector.AuthSession, int64) (string, error) {
	return "", unsupported("查看令牌明文")
}