// Package ollama implements the official Ollama Cloud connector.
//
// Official API reference (https://docs.ollama.com/api/balance):
//
//	GET {base}/api/balance
//	Authorization: Bearer <API Key>
//
// Response supports both:
//   - Modern USD allowance + purchased credit accounts:
//     {"included":{"balance_usd":72.5,"allowance_usd":100,"period":{"from":"...","until":"..."}},"purchased":{"balance_usd":25}}
//   - Legacy percentage window accounts:
//     {"included":{"session":{"remaining_percent":75,"resets_at":"..."},"weekly":{"remaining_percent":40,"resets_at":"..."}},"purchased":{"balance_usd":25}}
//
// Ollama Cloud exposes balance only (no usage/cost breakdown, no group rates,
// no recharge/redeem/key-management API). Plan resets are never treated as
// recharges (TotalRecharged is always nil) and unsupported cost collection
// returns connector.ErrUnsupported so OPS never fabricates 0 spend.
package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/go-resty/resty/v2"
)

const defaultBaseURL = "https://ollama.com"

func init() {
	connector.Register(connector.TypeOllama, func() connector.Connector { return New() })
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

// apiBase normalizes https://ollama.com, https://ollama.com/api, or https://ollama.com/v1
// to the root host prefix so /api/balance always resolves cleanly.
func apiBase(ch *connector.Channel) string {
	base := ""
	if ch != nil {
		base = strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/")
	}
	if base == "" {
		return defaultBaseURL
	}
	for _, suffix := range []string{"/api/balance", "/api/v1", "/api", "/v1"} {
		if strings.HasSuffix(strings.ToLower(base), suffix) {
			base = strings.TrimRight(base[:len(base)-len(suffix)], "/")
			break
		}
	}
	if base == "" {
		return defaultBaseURL
	}
	return base
}

func (c *Client) getJSON(ctx context.Context, endpoint string, session *connector.AuthSession) ([]byte, error) {
	apiKey := ""
	if session != nil {
		apiKey = strings.TrimSpace(session.APIKey)
	}
	if apiKey == "" {
		return nil, errors.New("Ollama Cloud 渠道缺少 API Key，请在渠道凭据里填写官方 API Key")
	}
	backoffs := []time.Duration{2 * time.Second, 6 * time.Second}
	transientRetried := false
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
		if slotErr != nil {
			return nil, slotErr
		}
		resp, err := c.http.R().
			SetContext(ctx).
			SetHeader("Authorization", "Bearer "+apiKey).
			Get(endpoint)
		release()
		if err != nil {
			if !transientRetried && connector.IsTransientError(err) && connector.SleepWithContext(ctx, 1*time.Second) {
				transientRetried = true
				continue
			}
			return nil, err
		}
		if resp.StatusCode() == http.StatusTooManyRequests {
			httpErr := connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
			wait := connector.RetryAfterDuration(httpErr)
			if attempt < len(backoffs) && wait <= 30*time.Second {
				if wait <= 0 {
					wait = backoffs[attempt]
				}
				if !connector.SleepWithContext(ctx, wait) {
					return nil, httpErr
				}
				continue
			}
			return nil, httpErr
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
	return nil, errors.New("ollama request exhausted retries")
}

type balanceResponse struct {
	Included *struct {
		BalanceUSD   *float64 `json:"balance_usd"`
		AllowanceUSD *float64 `json:"allowance_usd"`
		Period       *struct {
			From  string `json:"from"`
			Until string `json:"until"`
		} `json:"period"`
		Session *struct {
			RemainingPercent *float64 `json:"remaining_percent"`
			ResetsAt         string   `json:"resets_at"`
		} `json:"session"`
		Weekly *struct {
			RemainingPercent *float64 `json:"remaining_percent"`
			ResetsAt         string   `json:"resets_at"`
		} `json:"weekly"`
	} `json:"included"`
	Purchased *struct {
		BalanceUSD *float64 `json:"balance_usd"`
	} `json:"purchased"`
}

func finitePtr(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	copied := *v
	return &copied
}

func (c *Client) GetTurnstileSiteKey(context.Context, *connector.Channel) (string, error) {
	return "", nil
}

func (c *Client) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	return nil, errors.New("Ollama Cloud 仅支持官方 API Key 免登录模式，请将凭据类型切换为 API Key")
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	res, err := c.GetBalance(ctx, ch, session)
	if err == nil && session != nil {
		// Keep the balance so RefreshBalance reuses it instead of querying
		// /api/balance a second time (issue #49).
		session.VerifiedBalance = res
	}
	return err
}

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	body, err := c.getJSON(ctx, apiBase(ch)+"/api/balance", session)
	if err != nil {
		return nil, fmt.Errorf("ollama balance: %w", err)
	}
	var payload balanceResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("ollama balance decode: %w", err)
	}
	if payload.Included == nil && payload.Purchased == nil {
		return nil, errors.New("ollama balance: missing included and purchased fields")
	}

	detail := &connector.BalanceDetail{}
	totalUSD := 0.0
	hasUSD := false

	if payload.Purchased != nil {
		if p := finitePtr(payload.Purchased.BalanceUSD); p != nil {
			detail.PurchasedUSD = p
			totalUSD += math.Max(*p, 0)
			hasUSD = true
		}
	}
	if payload.Included != nil {
		if inc := finitePtr(payload.Included.BalanceUSD); inc != nil {
			detail.IncludedUSD = inc
			totalUSD += math.Max(*inc, 0)
			hasUSD = true
		}
		if allow := finitePtr(payload.Included.AllowanceUSD); allow != nil {
			detail.AllowanceUSD = allow
		}
		if payload.Included.Period != nil {
			detail.PeriodFrom = strings.TrimSpace(payload.Included.Period.From)
			detail.PeriodUntil = strings.TrimSpace(payload.Included.Period.Until)
		}
		if payload.Included.Session != nil {
			detail.SessionRemainingPct = finitePtr(payload.Included.Session.RemainingPercent)
			detail.SessionResetsAt = strings.TrimSpace(payload.Included.Session.ResetsAt)
		}
		if payload.Included.Weekly != nil {
			detail.WeeklyRemainingPct = finitePtr(payload.Included.Weekly.RemainingPercent)
			detail.WeeklyResetsAt = strings.TrimSpace(payload.Included.Weekly.ResetsAt)
		}
	}
	if !hasUSD && detail.SessionRemainingPct == nil && detail.WeeklyRemainingPct == nil {
		return nil, errors.New("ollama balance: response contains neither USD balance nor quota percentages")
	}

	var mult *float64
	mode := ""
	if ch != nil {
		mult = ch.RechargeMultiplier
		mode = ch.RechargeMultiplierMode
	}
	return &connector.BalanceResult{
		Balance:        connector.ApplyRechargeMultiplier(totalUSD, mult, mode),
		TotalRecharged: nil,
		Detail:         detail,
		SampledAt:      time.Now(),
	}, nil
}

func unsupported(what string) error {
	return fmt.Errorf("Ollama Cloud 暂不支持%s (%w)", what, connector.ErrUnsupported)
}

func (c *Client) GetCosts(context.Context, *connector.Channel, *connector.AuthSession) (*connector.CostResult, error) {
	return nil, unsupported("消费明细")
}

func (c *Client) GetRates(context.Context, *connector.Channel, *connector.AuthSession) (connector.RateCollection, error) {
	return connector.RateCollection{Items: nil, Complete: true}, nil
}

func (c *Client) GetAnnouncements(context.Context, *connector.Channel, *connector.AuthSession) ([]connector.AnnouncementResult, error) {
	return nil, nil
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
