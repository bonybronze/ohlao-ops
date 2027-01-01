// Package sub2api 实现 Sub2API 风格上游站点的 connector。
package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/ohlao/ohlao-ops/backend/connector"
)

func init() {
	connector.Register(connector.TypeSub2API, func() connector.Connector { return New() })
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

// sub2Resp sub2api 统一响应外壳：{ code, message, data }。code 0 = 成功。
type sub2Resp struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) GetTurnstileSiteKey(ctx context.Context, ch *connector.Channel) (string, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/settings/public", nil)
	if err != nil {
		return "", fmt.Errorf("sub2api public settings: %w", err)
	}
	var settings struct {
		TurnstileEnabled bool   `json:"turnstile_enabled"`
		TurnstileSiteKey string `json:"turnstile_site_key"`
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		return "", fmt.Errorf("sub2api public settings decode: %w", err)
	}
	if !settings.TurnstileEnabled {
		return "", nil
	}
	return settings.TurnstileSiteKey, nil
}

func (c *Client) Login(ctx context.Context, ch *connector.Channel) (*connector.AuthSession, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	body := map[string]any{
		"email":    ch.Username,
		"password": ch.Password,
	}
	for k, v := range ch.LoginExtraParams {
		body[k] = v
	}
	if ch.TurnstileToken != "" {
		body["turnstile_token"] = ch.TurnstileToken
	}

	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body).
		Post(site + "/api/v1/auth/login")
	if err != nil {
		return nil, fmt.Errorf("sub2api login http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api login: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	var wrapped sub2Resp
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("sub2api login decode: %w", err)
	}
	if wrapped.Code != 0 {
		return nil, fmt.Errorf("sub2api login: %s", wrapped.Message)
	}

	var data struct {
		Requires2FA  bool   `json:"requires_2fa"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(wrapped.Data, &data); err != nil {
		return nil, fmt.Errorf("sub2api login data: %w", err)
	}
	if data.Requires2FA {
		return nil, errors.New("sub2api account requires 2FA; please disable it for monitoring accounts")
	}
	if data.AccessToken == "" {
		return nil, errors.New("sub2api login: empty access_token")
	}

	expires := time.Now().Add(time.Duration(data.ExpiresIn) * time.Second)
	if data.ExpiresIn <= 0 {
		expires = time.Now().Add(time.Hour)
	}
	return &connector.AuthSession{
		AccessToken:  data.AccessToken,
		RefreshToken: data.RefreshToken,
		ExpiresAt:    expires,
	}, nil
}

func (c *Client) RefreshSession(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.AuthSession, error) {
	if session == nil || strings.TrimSpace(session.RefreshToken) == "" {
		return nil, errors.New("missing sub2api refresh_token")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(map[string]string{"refresh_token": strings.TrimSpace(session.RefreshToken)}).
		Post(site + "/api/v1/auth/refresh")
	if err != nil {
		return nil, fmt.Errorf("sub2api refresh token http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api refresh token: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	var wrapped sub2Resp
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("sub2api refresh token decode: %w", err)
	}
	if wrapped.Code != 0 {
		return nil, fmt.Errorf("sub2api refresh token: %s", wrapped.Message)
	}
	var data struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(wrapped.Data, &data); err != nil {
		return nil, fmt.Errorf("sub2api refresh token data: %w", err)
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return nil, errors.New("sub2api refresh token: empty access_token")
	}
	expires := time.Now().Add(time.Duration(data.ExpiresIn) * time.Second)
	if data.ExpiresIn <= 0 {
		expires = time.Now().Add(time.Hour)
	}
	refreshToken := strings.TrimSpace(data.RefreshToken)
	if refreshToken == "" {
		refreshToken = strings.TrimSpace(session.RefreshToken)
	}
	return &connector.AuthSession{
		AccessToken:  strings.TrimSpace(data.AccessToken),
		RefreshToken: refreshToken,
		ExpiresAt:    expires,
	}, nil
}

func isSub2APIKeyOnly(session *connector.AuthSession) bool {
	if session == nil {
		return false
	}
	return strings.TrimSpace(session.APIKey) != "" && strings.TrimSpace(session.AccessToken) == ""
}

func requireSub2AccountSession(session *connector.AuthSession, action string) error {
	if session == nil {
		return fmt.Errorf("sub2api %s: 缺少登录会话", action)
	}
	if isSub2APIKeyOnly(session) {
		return fmt.Errorf("sub2api %s: 当前渠道为 API Key 免登录模式，不支持账户级操作", action)
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return fmt.Errorf("sub2api %s: 缺少 access_token", action)
	}
	return nil
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	if session == nil || (strings.TrimSpace(session.AccessToken) == "" && strings.TrimSpace(session.APIKey) == "") {
		return errors.New("missing sub2api credential: 需要提供 API Key 或 access_token")
	}
	if isSub2APIKeyOnly(session) {
		usage, err := c.fetchAPIKeyUsage(ctx, ch, session)
		if err != nil {
			return err
		}
		if usage.HasIsValid && !usage.IsValid {
			return &connector.HTTPStatusErr{StatusCode: http.StatusUnauthorized, Summary: "Sub2API API Key 已失效或不可用"}
		}
		return nil
	}
	_, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/auth/me", session)
	return err
}

var sub2RateLimitBackoffs = []time.Duration{
	3 * time.Second,
	8 * time.Second,
	18 * time.Second,
	35 * time.Second,
}

func parseSub2RetryAfter(header string, fallback time.Duration) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return fallback
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d > 65*time.Second {
			d = 65 * time.Second
		}
		return d
	}
	if t, err := http.ParseTime(header); err == nil {
		d := time.Until(t)
		if d > 0 {
			if d > 65*time.Second {
				d = 65 * time.Second
			}
			return d
		}
	}
	return fallback
}

func (c *Client) getJSON(ctx context.Context, url string, session *connector.AuthSession) ([]byte, error) {
	maxAttempts := len(sub2RateLimitBackoffs) + 1
	transientRetried := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, url)
		if slotErr != nil {
			return nil, slotErr
		}
		req := c.http.R().SetContext(ctx)
		if session != nil && session.AccessToken != "" {
			req.SetHeader("Authorization", "Bearer "+session.AccessToken)
		}
		resp, err := req.Get(url)
		release()
		if err != nil {
			if !transientRetried && connector.IsTransientError(err) && connector.SleepWithContext(ctx, 1*time.Second) {
				transientRetried = true
				continue
			}
			return nil, err
		}
		if resp.StatusCode() == http.StatusTooManyRequests && attempt < len(sub2RateLimitBackoffs) {
			wait := parseSub2RetryAfter(resp.Header().Get("Retry-After"), sub2RateLimitBackoffs[attempt])
			if !connector.SleepWithContext(ctx, wait) {
				return nil, connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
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
		var wrapped sub2Resp
		if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
			return nil, fmt.Errorf("decode: %w", err)
		}
		if wrapped.Code != 0 {
			return nil, errors.New(wrapped.Message)
		}
		return wrapped.Data, nil
	}
	return nil, errors.New("sub2api request exhausted rate-limit retries")
}

type sub2APIKeyUsagePayload struct {
	IsValid    bool     `json:"isValid"`
	HasIsValid bool     `json:"-"`
	Balance    *float64 `json:"balance"`
	Remaining  *float64 `json:"remaining"`
	Quota      *struct {
		Remaining *float64 `json:"remaining"`
	} `json:"quota"`
	Usage *struct {
		Today *struct {
			Cost       *float64 `json:"cost"`
			ActualCost *float64 `json:"actual_cost"`
		} `json:"today"`
		Total *struct {
			Cost       *float64 `json:"cost"`
			ActualCost *float64 `json:"actual_cost"`
		} `json:"total"`
	} `json:"usage"`
}

func (p sub2APIKeyUsagePayload) extractBalance() float64 {
	if p.Balance != nil {
		return *p.Balance
	}
	if p.Remaining != nil {
		return *p.Remaining
	}
	if p.Quota != nil && p.Quota.Remaining != nil {
		return *p.Quota.Remaining
	}
	return 0
}

func (p sub2APIKeyUsagePayload) extractCosts() (today, total float64) {
	if p.Usage == nil {
		return 0, 0
	}
	if p.Usage.Today != nil {
		if p.Usage.Today.ActualCost != nil {
			today = *p.Usage.Today.ActualCost
		} else if p.Usage.Today.Cost != nil {
			today = *p.Usage.Today.Cost
		}
	}
	if p.Usage.Total != nil {
		if p.Usage.Total.ActualCost != nil {
			total = *p.Usage.Total.ActualCost
		} else if p.Usage.Total.Cost != nil {
			total = *p.Usage.Total.Cost
		}
	}
	return today, total
}

func (c *Client) fetchAPIKeyUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*sub2APIKeyUsagePayload, error) {
	body, err := c.getPlainJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/v1/usage", session)
	if err != nil {
		return nil, err
	}
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal(body, &rawMap)
	var parsed sub2APIKeyUsagePayload
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("sub2api usage decode: %w", err)
	}
	_, parsed.HasIsValid = rawMap["isValid"]
	return &parsed, nil
}

func (c *Client) getPlainJSON(ctx context.Context, url string, session *connector.AuthSession) ([]byte, error) {
	transientRetried := false
	for attempt := 0; attempt < 3; attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, url)
		if slotErr != nil {
			return nil, slotErr
		}
		req := c.http.R().SetContext(ctx)
		if session != nil && strings.TrimSpace(session.APIKey) != "" {
			req.SetHeader("Authorization", "Bearer "+strings.TrimSpace(session.APIKey))
		} else if session != nil && strings.TrimSpace(session.AccessToken) != "" {
			req.SetHeader("Authorization", "Bearer "+strings.TrimSpace(session.AccessToken))
		}
		resp, err := req.Get(url)
		release()
		if err != nil {
			if !transientRetried && connector.IsTransientError(err) && connector.SleepWithContext(ctx, 1*time.Second) {
				transientRetried = true
				continue
			}
			return nil, err
		}
		if resp.StatusCode() == http.StatusTooManyRequests && attempt < 2 {
			wait := parseSub2RetryAfter(resp.Header().Get("Retry-After"), sub2RateLimitBackoffs[attempt])
			if !connector.SleepWithContext(ctx, wait) {
				return nil, connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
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
	return nil, errors.New("sub2api plain request exhausted retries")
}
