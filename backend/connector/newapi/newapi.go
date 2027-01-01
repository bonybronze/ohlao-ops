// Package newapi 实现对 NewAPI 风格上游站点的 connector。
package newapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/ohlao/ohlao-ops/backend/connector"
)

func init() {
	connector.Register(connector.TypeNewAPI, func() connector.Connector { return New() })
}

// Client NewAPI connector 实现。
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

// newapiResp NewAPI 统一响应外壳：{ success, message, data }。
type newapiResp struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) GetTurnstileSiteKey(ctx context.Context, ch *connector.Channel) (string, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/status", nil)
	if err != nil {
		return "", fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		TurnstileCheck   bool   `json:"turnstile_check"`
		TurnstileSiteKey string `json:"turnstile_site_key"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return "", fmt.Errorf("newapi status decode: %w", err)
	}
	if !status.TurnstileCheck {
		return "", nil
	}
	return status.TurnstileSiteKey, nil
}

func (c *Client) Login(ctx context.Context, ch *connector.Channel) (*connector.AuthSession, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	body := map[string]any{
		"username": ch.Username,
		"password": ch.Password,
	}
	for k, v := range ch.LoginExtraParams {
		body[k] = v
	}
	release, slotErr := connector.AcquireHostSlot(ctx, site+"/api/user/login")
	if slotErr != nil {
		return nil, slotErr
	}
	req := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	if ch.TurnstileToken != "" {
		req.SetQueryParam("turnstile", ch.TurnstileToken)
	}

	resp, err := req.Post(site + "/api/user/login")
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi login http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi login: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	if err := rejectWebPage(resp.Body()); err != nil {
		return nil, err
	}
	var wrapped newapiResp
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("newapi login decode: %w", err)
	}
	if !wrapped.Success {
		return nil, fmt.Errorf("newapi login: %s", wrapped.Message)
	}

	var data struct {
		Require2FA      bool   `json:"require_2fa"`
		ID              int64  `json:"id"`
		AccessToken     string `json:"access_token"`
		AccessExpiresAt int64  `json:"access_expires_at"`
		User            *struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(wrapped.Data, &data)
	if data.Require2FA {
		return nil, errors.New("newapi account requires 2FA; please disable it for monitoring accounts")
	}

	userID := data.ID
	if userID == 0 && data.User != nil {
		userID = data.User.ID
	}
	accessToken := strings.TrimSpace(data.AccessToken)
	cookie := joinCookies(resp.Cookies())
	if cookie == "" && accessToken == "" {
		return nil, errors.New("newapi login: no session cookie or access token returned")
	}
	if userID == 0 {
		// 用户 id 是后续 New-Api-User 头的必需值；缺失说明响应格式不对。
		return nil, errors.New("newapi login: missing user id in response")
	}

	expiresAt := time.Now().Add(7 * 24 * time.Hour)
	if data.AccessExpiresAt > 0 {
		expiresAt = time.Unix(data.AccessExpiresAt, 0)
	} else if accessToken != "" {
		expiresAt = time.Now().Add(15 * time.Minute)
	}
	refreshToken := ""
	if accessToken != "" && strings.Contains(cookie, "new_api_refresh=") {
		// NewAPI v1.0 使用 HttpOnly refresh cookie 通过 /api/user/auth/refresh 静默续期 JWT。
		refreshToken = cookie
	}
	return &connector.AuthSession{
		UserID:       strconv.FormatInt(userID, 10),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Cookie:       cookie,
		ExpiresAt:    expiresAt,
	}, nil
}

// RefreshSession 适配 NewAPI v1.0+ 的无感 JWT 续期接口（POST /api/user/auth/refresh）。
func (c *Client) RefreshSession(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.AuthSession, error) {
	if session == nil {
		return nil, errors.New("newapi refresh: empty session")
	}
	refreshCookie := strings.TrimSpace(session.RefreshToken)
	if refreshCookie == "" {
		refreshCookie = strings.TrimSpace(session.Cookie)
	}
	if refreshCookie == "" || !strings.Contains(refreshCookie, "new_api_refresh=") {
		return nil, fmt.Errorf("newapi refresh (%w): no refresh cookie", connector.ErrUnsupported)
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/user/auth/refresh"
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return nil, slotErr
	}
	req := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Cookie", refreshCookie).
		SetBody(map[string]any{})
	if origin := siteOrigin(ch.SiteURL); origin != "" {
		req.SetHeader("Origin", origin)
	}
	if strings.TrimSpace(session.UserID) != "" {
		req.SetHeader("New-Api-User", strings.TrimSpace(session.UserID))
	}
	resp, err := req.Post(endpoint)
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi refresh http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi refresh: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	var wrapped newapiResp
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("newapi refresh decode: %w", err)
	}
	if !wrapped.Success {
		if isNewAPIRefreshAuthRejectedMessage(wrapped.Message) {
			return nil, fmt.Errorf("newapi refresh: %w", connector.HTTPStatusError(http.StatusUnauthorized, resp.Body()))
		}
		return nil, fmt.Errorf("newapi refresh: %s", wrapped.Message)
	}
	var data struct {
		AccessToken     string `json:"access_token"`
		AccessExpiresAt int64  `json:"access_expires_at"`
	}
	if err := json.Unmarshal(wrapped.Data, &data); err != nil || strings.TrimSpace(data.AccessToken) == "" {
		return nil, errors.New("newapi refresh: missing access_token in response")
	}
	nextCookie := joinCookies(resp.Cookies())
	if nextCookie == "" {
		nextCookie = refreshCookie
	}
	expiresAt := time.Now().Add(15 * time.Minute)
	if data.AccessExpiresAt > 0 {
		expiresAt = time.Unix(data.AccessExpiresAt, 0)
	}
	return &connector.AuthSession{
		UserID:       session.UserID,
		AccessToken:  strings.TrimSpace(data.AccessToken),
		RefreshToken: nextCookie,
		Cookie:       nextCookie,
		ExpiresAt:    expiresAt,
	}, nil
}

func siteOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	return scheme + "://" + u.Host
}

func isNewAPIRefreshAuthRejectedMessage(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"unauthorized",
		"unauthenticated",
		"invalid",
		"expired",
		"revoked",
		"未登录",
		"无权",
		"过期",
		"失效",
		"无效",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isNewAPIKeyOnly(session *connector.AuthSession) bool {
	if session == nil {
		return false
	}
	return strings.TrimSpace(session.APIKey) != "" &&
		strings.TrimSpace(session.Cookie) == "" &&
		strings.TrimSpace(session.AccessToken) == ""
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	if session == nil || !newAPIHasAuth(session) {
		return errors.New("missing newapi credential: 需要提供 API Key、Cookie 或系统访问令牌")
	}
	if isNewAPIKeyOnly(session) {
		_, err := c.subscriptionLimit(ctx, strings.TrimRight(ch.SiteURL, "/"), session)
		return err
	}
	_, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/user/self", session)
	return err
}

// newAPIHasAuth 判断 session 是否带有 NewAPI 通过鉴权所必需的凭据。
// NewAPI 支持三种鉴权：
//   - 浏览器 session：Cookie 头（典型值 session=xxxxx; ...）
//   - 系统访问令牌：Authorization 头（user.access_token，32 位字符串）
//   - 网关令牌 API Key：Authorization: Bearer sk-...（免登录、0 会话、无需 UserID）
func newAPIHasAuth(session *connector.AuthSession) bool {
	if session == nil {
		return false
	}
	return strings.TrimSpace(session.Cookie) != "" ||
		strings.TrimSpace(session.AccessToken) != "" ||
		strings.TrimSpace(session.APIKey) != ""
}

// applyNewAPIAuth 把当前 session 的鉴权头挂到 resty 请求上。
// 优先级：
//  1. AccessToken（兼容 NewAPI v1.0 JWT 与传统系统访问令牌，均接受 Bearer 前缀）
//  2. Cookie（传统 session cookie 模式）
//  3. APIKey（Key-Only 网关令牌模式，免 UserID）
func applyNewAPIAuth(req *resty.Request, session *connector.AuthSession) {
	if session == nil {
		return
	}
	if token := strings.TrimSpace(session.AccessToken); token != "" {
		if strings.HasPrefix(strings.ToLower(token), "bearer ") {
			req.SetHeader("Authorization", token)
		} else if session.RefreshToken != "" || strings.Count(token, ".") == 2 || strings.HasPrefix(token, "nap_") {
			req.SetHeader("Authorization", "Bearer "+token)
		} else {
			req.SetHeader("Authorization", token)
		}
	} else if strings.TrimSpace(session.Cookie) != "" {
		req.SetHeader("Cookie", session.Cookie)
	} else if apiKey := strings.TrimSpace(session.APIKey); apiKey != "" {
		req.SetHeader("Authorization", "Bearer "+apiKey)
		return
	}
	if strings.TrimSpace(session.UserID) != "" {
		req.SetHeader("New-Api-User", session.UserID)
	}
}
func (c *Client) getJSON(ctx context.Context, url string, session *connector.AuthSession) ([]byte, error) {
	body, err := c.getRaw(ctx, url, session)
	if err != nil {
		return nil, err
	}
	var wrapped newapiResp
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if !wrapped.Success {
		return nil, errors.New(wrapped.Message)
	}
	return wrapped.Data, nil
}

func (c *Client) subscriptionLimit(ctx context.Context, site string, session *connector.AuthSession) (float64, error) {
	body, err := c.getRaw(ctx, site+"/v1/dashboard/billing/subscription", session)
	if err != nil {
		return 0, fmt.Errorf("newapi billing subscription: %w", err)
	}
	var sub struct {
		HardLimitUSD       *float64 `json:"hard_limit_usd"`
		SystemHardLimitUSD *float64 `json:"system_hard_limit_usd"`
		Success            *bool    `json:"success"`
		Error              any      `json:"error"`
	}
	if json.Unmarshal(body, &sub) != nil || sub.Error != nil || (sub.Success != nil && !*sub.Success) || (sub.HardLimitUSD == nil && sub.SystemHardLimitUSD == nil) {
		return 0, errors.New("NewAPI 余额接口未返回有效额度，请检查站点地址、渠道类型及 API Key 权限")
	}
	if sub.HardLimitUSD != nil && (*sub.HardLimitUSD > 0 || sub.SystemHardLimitUSD == nil) {
		return *sub.HardLimitUSD, nil
	}
	return *sub.SystemHardLimitUSD, nil
}

func rejectWebPage(body []byte) error {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return errors.New("当前地址返回了网页而非 NewAPI 数据，请检查站点地址、渠道类型或登录跳转")
	}
	return nil
}

func (c *Client) getRaw(ctx context.Context, url string, session *connector.AuthSession) ([]byte, error) {
	backoffs := []time.Duration{2 * time.Second, 6 * time.Second}
	transientRetried := false
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, url)
		if slotErr != nil {
			return nil, slotErr
		}
		req := c.http.R().SetContext(ctx)
		applyNewAPIAuth(req, session)
		// NewAPI 即便用 session 鉴权也要求带 New-Api-User 头（"unauthorized, New-Api-User header not provided"）。
		resp, err := req.Get(url)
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
		if err := rejectWebPage(resp.Body()); err != nil {
			return nil, err
		}
		return resp.Body(), nil
	}
	return nil, errors.New("newapi request exhausted retries")
}

func (c *Client) quotaToUSD(quota float64, quotaPerUnit float64) float64 {
	return connector.Round4(quota / quotaPerUnit)
}

func newAPIRechargeMultiplier(ch *connector.Channel, price float64) *float64 {
	if ch.RechargeMultiplier != nil && *ch.RechargeMultiplier > 0 {
		return ch.RechargeMultiplier
	}
	if price <= 0 {
		return nil
	}
	multiplier := 1 / price
	return &multiplier
}

func (c *Client) QuotaCostFactor(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (float64, error) {
	if ch.RechargeMultiplier != nil && *ch.RechargeMultiplier > 0 {
		return connector.RechargeCostFactor(ch.RechargeMultiplier, ch.RechargeMultiplierMode), nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/status", nil)
	if err != nil {
		return 0, err
	}
	var raw struct {
		Price *float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return 0, err
	}
	if raw.Price == nil || *raw.Price <= 0 {
		return 0, errors.New("上游充值价格未确认，请配置渠道充值倍率后重试")
	}
	return connector.RechargeCostFactor(newAPIRechargeMultiplier(ch, *raw.Price), ch.RechargeMultiplierMode), nil
}

func joinCookies(cookies []*http.Cookie) string {
	if len(cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}
func valueOr[T any](ptr *T, fallback T) T {
	if ptr == nil {
		return fallback
	}
	return *ptr
}
