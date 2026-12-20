// Package newapi 实现对 NewAPI 风格上游站点的 connector，参考 docs/USER_BALANCE_GROUP_RATE_AUTH_API_CN-newapi.md。
package newapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/go-resty/resty/v2"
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

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		limitUSD, err := c.subscriptionLimit(ctx, site, session)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		usedUSD, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, now.AddDate(0, 0, -90), now.AddDate(0, 0, 1))
		if err != nil {
			return nil, err
		}
		balance := math.Max(0, limitUSD-usedUSD)
		return &connector.BalanceResult{
			Balance:   connector.ApplyRechargeMultiplier(balance, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			SampledAt: now,
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	selfBody, err := c.getJSON(ctx, site+"/api/user/self", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self: %w", err)
	}
	var self struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(selfBody, &self); err != nil {
		return nil, fmt.Errorf("newapi self decode: %w", err)
	}
	balance := c.quotaToUSD(self.Quota, status.QuotaPerUnit)
	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	return &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(balance, multiplier, ch.RechargeMultiplierMode),
		SampledAt: time.Now(),
	}, nil
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		now := time.Now()
		todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		tomorrow := todayStart.AddDate(0, 0, 1)
		todayCost, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, todayStart, tomorrow)
		if err != nil {
			return nil, err
		}
		totalCost, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, todayStart.AddDate(0, 0, -90), tomorrow)
		if err != nil {
			return nil, err
		}
		return &connector.CostResult{
			TodayCost: connector.ApplyRechargeMultiplier(todayCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			TotalCost: connector.ApplyRechargeMultiplier(totalCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	end := now.Unix()
	logBody, err := c.getJSON(ctx, site+newAPIUsageStatsPath(ch)+"?type=0&token_name=&model_name=&start_timestamp="+strconv.FormatInt(start, 10)+"&end_timestamp="+strconv.FormatInt(end, 10)+"&group=", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self stat: %w", err)
	}
	var todayStat struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(logBody, &todayStat); err != nil {
		return nil, fmt.Errorf("newapi self stat decode: %w", err)
	}

	usageBody, err := c.getJSON(ctx, site+"/api/user/self", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self total: %w", err)
	}
	var usage struct {
		UsedQuota float64 `json:"used_quota"`
	}
	if err := json.Unmarshal(usageBody, &usage); err != nil {
		return nil, fmt.Errorf("newapi self total decode: %w", err)
	}

	todayCost := c.quotaToUSD(todayStat.Quota, status.QuotaPerUnit)
	totalCost := c.quotaToUSD(usage.UsedQuota, status.QuotaPerUnit)
	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	return &connector.CostResult{
		TodayCost: connector.ApplyRechargeMultiplier(todayCost, multiplier, ch.RechargeMultiplierMode),
		TotalCost: connector.ApplyRechargeMultiplier(totalCost, multiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetCostForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.CostRangeResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid cost range")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		loc := start.Location()
		dayStart := time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day(), 0, 0, 0, 0, loc)
		endInLoc := end.In(loc)
		daily := []connector.CostDailyPoint{}
		var total float64
		for day := dayStart; day.Before(endInLoc); day = day.AddDate(0, 0, 1) {
			nextDay := day.AddDate(0, 0, 1)
			rawUSD, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, day, nextDay)
			if err != nil {
				return nil, err
			}
			cost := connector.ApplyRechargeMultiplier(rawUSD, ch.RechargeMultiplier, ch.RechargeMultiplierMode)
			total += cost
			daily = append(daily, connector.CostDailyPoint{Date: day.Format("2006-01-02"), Cost: cost, Observed: true})
		}
		return &connector.CostRangeResult{
			Cost:      total,
			Daily:     daily,
			SampledAt: time.Now(),
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	loc := start.Location()
	dayStart := time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day(), 0, 0, 0, 0, loc)
	endInLoc := end.In(loc)
	daily := []connector.CostDailyPoint{}
	var total float64
	for day := dayStart; day.Before(endInLoc); day = day.AddDate(0, 0, 1) {
		dayEnd := day.AddDate(0, 0, 1)
		if dayEnd.After(endInLoc) {
			dayEnd = endInLoc
		}
		quota, err := c.statQuota(ctx, site, newAPIUsageStatsPath(ch), session, day, dayEnd)
		if err != nil {
			return nil, err
		}
		cost := connector.ApplyRechargeMultiplier(c.quotaToUSD(quota, status.QuotaPerUnit), multiplier, ch.RechargeMultiplierMode)
		total += cost
		daily = append(daily, connector.CostDailyPoint{Date: day.Format("2006-01-02"), Cost: cost, Observed: true})
		if dayEnd.Before(endInLoc) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(120 * time.Millisecond):
			}
		}
	}
	return &connector.CostRangeResult{
		Cost:      total,
		Daily:     daily,
		SampledAt: time.Now(),
	}, nil
}

func (c *Client) SampleRecentKeyUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, apiKeyID int64, tokenName string, since time.Time, limit int) ([]connector.UsageRecord, error) {
	if isNewAPIKeyOnly(session) {
		return nil, errors.New("key-only session does not support per-log sampling")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}
	multiplier := newAPIRechargeMultiplier(ch, status.Price)

	params := url.Values{}
	pageSize := min(limit, 100)
	params.Set("size", strconv.Itoa(pageSize))
	params.Set("type", "2")
	if trimmedName := strings.TrimSpace(tokenName); trimmedName != "" {
		params.Set("token_name", trimmedName)
	}
	if !since.IsZero() {
		params.Set("start_timestamp", strconv.FormatInt(since.Unix(), 10))
	}
	records := make([]connector.UsageRecord, 0, limit)
	seen := map[int64]bool{}
	for page := 1; page <= (limit+pageSize-1)/pageSize; page++ {
		params.Set("p", strconv.Itoa(page))
		body, err := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("newapi sample recent usage: %w", err)
		}
		items, _, err := decodeNewAPILogItems(body)
		if err != nil {
			return nil, fmt.Errorf("newapi sample recent usage decode: %w", err)
		}
		newRecords := 0
		for _, item := range items {
			if item.ID <= 0 || item.Quota <= 0 || item.CreatedAt <= 0 || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			newRecords++
			ts := time.Unix(item.CreatedAt, 0)
			if !since.IsZero() && ts.Before(since) {
				continue
			}
			actualUSD := item.Quota / status.QuotaPerUnit
			records = append(records, connector.UsageRecord{
				UpstreamID: item.ID, RequestID: item.RequestID, Model: item.Model,
				APIKeyID:   apiKeyID,
				ActualCost: actualUSD,
				Cost:       actualUSD * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
				CreatedAt:  ts,
			})
		}
		if len(records) >= limit || len(items) < pageSize {
			break
		}
		if newRecords == 0 {
			return nil, errors.New("newapi recent usage pagination repeated a page")
		}
	}
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	if len(records) > limit {
		records = records[:limit]
	}
	return records, nil
}

func newAPIUsageStatsPath(ch *connector.Channel) string {
	if ch != nil {
		if value := strings.TrimSpace(ch.UsageStatsPath); value != "" {
			return value
		}
	}
	return "/api/log/self/stat"
}

func (c *Client) statQuota(ctx context.Context, site, statsPath string, session *connector.AuthSession, start, end time.Time) (float64, error) {
	logURL := site + statsPath + "?type=0&token_name=&model_name=&start_timestamp=" +
		strconv.FormatInt(start.Unix(), 10) + "&end_timestamp=" + strconv.FormatInt(end.Unix(), 10) + "&group="
	var logBody []byte
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			delay := time.Duration(attempt*attempt) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(delay):
			}
		}
		logBody, err = c.getJSON(ctx, logURL, session)
		if err == nil || !isNewAPIRateLimitError(err) {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("newapi self stat: %w", err)
	}
	var stat struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(logBody, &stat); err != nil {
		return 0, fmt.Errorf("newapi self stat decode: %w", err)
	}
	return stat.Quota, nil
}

func isNewAPIRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "status 429")
}

func (c *Client) GetRates(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (connector.RateCollection, error) {
	if isNewAPIKeyOnly(session) {
		rawBody, err := c.getRaw(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/pricing", nil)
		if err != nil {
			return connector.RateCollection{}, fmt.Errorf("newapi pricing: %w", err)
		}
		var top struct {
			Success    *bool              `json:"success"`
			Message    string             `json:"message"`
			GroupRatio map[string]float64 `json:"group_ratio"`
			Data       json.RawMessage    `json:"data"`
		}
		if err := json.Unmarshal(rawBody, &top); err != nil {
			return connector.RateCollection{}, fmt.Errorf("newapi pricing decode: %w", err)
		}
		if top.Success != nil && !*top.Success {
			return connector.RateCollection{}, fmt.Errorf("newapi pricing: %s", strings.TrimSpace(top.Message))
		}
		ratios := top.GroupRatio
		if ratios == nil && len(top.Data) > 0 && top.Data[0] == '{' {
			var nested struct {
				GroupRatio map[string]float64 `json:"group_ratio"`
			}
			if err := json.Unmarshal(top.Data, &nested); err == nil {
				ratios = nested.GroupRatio
			}
		}
		names := make([]string, 0, len(ratios))
		for name := range ratios {
			names = append(names, name)
		}
		sort.Strings(names)
		out := make([]connector.RateResult, 0, len(names))
		for _, name := range names {
			out = append(out, connector.RateResult{
				ModelName: name,
				Ratio:     ratios[name],
			})
		}
		return connector.RateCollection{Items: out, Complete: ratios != nil}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/user/self/groups", session)
	if err != nil {
		return connector.RateCollection{}, fmt.Errorf("newapi groups: %w", err)
	}
	// data: { "default": { "ratio": 1, "desc": "..." }, "auto": { "ratio": "自动", ... } }
	raw := map[string]struct {
		Ratio json.RawMessage `json:"ratio"`
		Desc  string          `json:"desc"`
	}{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return connector.RateCollection{}, fmt.Errorf("newapi groups decode: %w", err)
	}
	out := make([]connector.RateResult, 0, len(raw))
	complete := raw != nil
	for name, v := range raw {
		var ratio float64
		if err := json.Unmarshal(v.Ratio, &ratio); err != nil {
			// "auto" 组的 ratio 是字符串 "自动"，跳过。
			complete = false
			continue
		}
		out = append(out, connector.RateResult{
			ModelName:   name,
			Description: v.Desc,
			Ratio:       ratio,
		})
	}
	return connector.RateCollection{Items: out, Complete: complete}, nil
}

func (c *Client) GetAnnouncements(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.AnnouncementResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	var items []connector.AnnouncementResult

	if body, err := c.getJSON(ctx, site+"/api/status", nil); err == nil {
		var status struct {
			Announcements []struct {
				ID              any             `json:"id"`
				Title           string          `json:"title"`
				Content         string          `json:"content"`
				Type            string          `json:"type"`
				Link            string          `json:"link"`
				PublishDate     string          `json:"publishDate"`
				PublishedAt     string          `json:"published_at"`
				CreatedAt       string          `json:"created_at"`
				UpdatedAt       string          `json:"updated_at"`
				SourceUpdatedAt string          `json:"source_updated_at"`
				Extra           json.RawMessage `json:"extra"`
			} `json:"announcements"`
		}
		if err := json.Unmarshal(body, &status); err == nil {
			for _, a := range status.Announcements {
				publishedAt := parseAnnouncementTime(a.PublishDate, a.PublishedAt, a.CreatedAt)
				updatedAt := parseAnnouncementTime(a.SourceUpdatedAt, a.UpdatedAt)
				items = append(items, connector.AnnouncementResult{
					SourceKey:       newAPIAnnouncementSourceKey(a.ID, a.Title, a.Content, a.Type, a.PublishDate, a.PublishedAt, a.CreatedAt, a.UpdatedAt),
					Title:           strings.TrimSpace(a.Title),
					Content:         strings.TrimSpace(a.Content),
					Type:            strings.TrimSpace(a.Type),
					Link:            strings.TrimSpace(a.Link),
					PublishedAt:     publishedAt,
					SourceUpdatedAt: updatedAt,
				})
			}
		}
	}

	if body, err := c.getRaw(ctx, site+"/api/notice", nil); err == nil {
		var wrapped newapiResp
		if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Success {
			text := strings.TrimSpace(newAPIStringFromRaw(wrapped.Data))
			if text != "" {
				items = append(items, connector.AnnouncementResult{
					SourceKey: hashAnnouncementKey("notice", text),
					Title:     "公告",
					Content:   text,
					Type:      "notice",
				})
			}
		}
	}

	return dedupeAnnouncements(items), nil
}

func (c *Client) RedeemCode(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, code string) (*connector.RedeemResult, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持在线兑换 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	release, slotErr := connector.AcquireHostSlot(ctx, site+"/api/user/topup")
	if slotErr != nil {
		return nil, slotErr
	}
	req := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(map[string]string{"key": code})
	applyNewAPIAuth(req, session)
	resp, err := req.Post(site + "/api/user/topup")
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi redeem http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi redeem: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	var wrapped newapiResp
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("newapi redeem decode: %w", err)
	}
	if !wrapped.Success {
		return nil, fmt.Errorf("newapi redeem: %s", wrapped.Message)
	}

	var quota float64
	if err := json.Unmarshal(wrapped.Data, &quota); err != nil {
		return nil, fmt.Errorf("newapi redeem data: %w", err)
	}
	value := quota / status.QuotaPerUnit
	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	return &connector.RedeemResult{
		Message: "兑换成功",
		Type:    "balance",
		Value:   connector.ApplyRechargeMultiplier(value, multiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetRechargeInfo(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.RechargeInfo, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持在线充值 (%w)", connector.ErrUnsupported)
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/user/topup/info", session)
	if err != nil {
		return nil, fmt.Errorf("newapi topup info: %w", err)
	}
	var raw struct {
		PayMethods    json.RawMessage `json:"pay_methods"`
		MinTopup      float64         `json:"min_topup"`
		AmountOptions json.RawMessage `json:"amount_options"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("newapi topup info decode: %w", err)
	}
	payMethods, err := parseNewAPIPayMethods(raw.PayMethods)
	if err != nil {
		return nil, fmt.Errorf("newapi topup methods decode: %w", err)
	}
	amountOptions, err := parseNewAPIAmountOptions(raw.AmountOptions)
	if err != nil {
		return nil, fmt.Errorf("newapi amount options decode: %w", err)
	}
	methods := make([]connector.RechargeMethod, 0, len(payMethods))
	for _, m := range payMethods {
		t := strings.TrimSpace(m.Type)
		if t != "alipay" && t != "wxpay" {
			continue
		}
		minAmount := raw.MinTopup
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(m.MinTopup), 64); err == nil && parsed > 0 {
			minAmount = parsed
		}
		methods = append(methods, connector.RechargeMethod{
			Type:      t,
			Name:      strings.TrimSpace(m.Name),
			MinAmount: minAmount,
		})
	}
	if len(methods) == 0 {
		return nil, errors.New("上游未配置可用的支付宝/微信支付方式")
	}
	if raw.MinTopup <= 0 {
		raw.MinTopup = methods[0].MinAmount
	}
	if raw.MinTopup <= 0 {
		raw.MinTopup = 1
	}
	if len(amountOptions) == 0 && raw.MinTopup > 0 {
		amountOptions = []float64{raw.MinTopup}
	}
	return &connector.RechargeInfo{
		AmountLabel:   "充值数量",
		AmountStep:    1,
		MinAmount:     raw.MinTopup,
		PresetAmounts: amountOptions,
		Methods:       methods,
	}, nil
}

func (c *Client) CreateRecharge(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.RechargeRequest) (*connector.RechargeLaunch, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持在线充值 (%w)", connector.ErrUnsupported)
	}
	if req.PaymentMethod != "alipay" && req.PaymentMethod != "wxpay" {
		return nil, errors.New("newapi 仅支持 alipay 或 wxpay")
	}
	if req.Amount <= 0 || math.Trunc(req.Amount) != req.Amount {
		return nil, errors.New("newapi 充值数量必须是正整数")
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/user/pay"
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return nil, slotErr
	}
	r := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(map[string]any{
			"amount":         int64(req.Amount),
			"payment_method": req.PaymentMethod,
		})
	applyNewAPIAuth(r, session)
	resp, err := r.Post(endpoint)
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi create recharge http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi create recharge: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	var wrapped struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
		URL     string          `json:"url"`
	}
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("newapi create recharge decode: %w", err)
	}
	if !wrapped.Success && !strings.EqualFold(strings.TrimSpace(wrapped.Message), "success") {
		msg := newAPIStringFromRaw(wrapped.Data)
		if msg == "" || strings.EqualFold(msg, "null") {
			msg = strings.TrimSpace(wrapped.Message)
		}
		if msg == "" {
			msg = "newapi 发起支付失败"
		}
		return nil, errors.New(msg)
	}
	fields := map[string]string{}
	if len(wrapped.Data) > 0 && string(wrapped.Data) != "null" {
		var rawFields map[string]any
		if err := json.Unmarshal(wrapped.Data, &rawFields); err == nil {
			for k, v := range rawFields {
				fields[k] = fmt.Sprint(v)
			}
		}
	}
	action := strings.TrimSpace(wrapped.URL)
	if action == "" {
		action = strings.TrimSpace(fields["url"])
		if action == "" {
			action = strings.TrimSpace(fields["pay_url"])
		}
	}
	if action == "" {
		return nil, errors.New("newapi 返回的支付表单信息不完整")
	}
	if len(fields) == 0 {
		return &connector.RechargeLaunch{
			Mode:   "url",
			PayURL: action,
		}, nil
	}
	return &connector.RechargeLaunch{
		Mode:       "form",
		FormAction: action,
		FormFields: fields,
	}, nil
}

func (c *Client) GetSubscriptionInfo(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.SubscriptionInfo, error) {
	return nil, fmt.Errorf("newapi 不支持订阅购买 (%w)", connector.ErrUnsupported)
}

func (c *Client) CreateSubscription(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.SubscriptionRequest) (*connector.SubscriptionLaunch, error) {
	return nil, fmt.Errorf("newapi 不支持订阅购买 (%w)", connector.ErrUnsupported)
}

func (c *Client) GetSubscriptionUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.SubscriptionUsageInfo, error) {
	return nil, fmt.Errorf("newapi 不支持订阅用量 (%w)", connector.ErrUnsupported)
}

// GetRechargeLedger 实现 connector.RechargeLedgerGetter：
// 通过 /api/log/self?type=1 分页汇总 NewAPI 账号的累计充值/兑换入账记录，打通充值账本与现金流。
func (c *Client) GetRechargeLedger(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.RechargeLedgerResult, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持充值台账 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit, price := c.fetchNewAPIStatusPricing(ctx, site)
	multiplier := newAPIRechargeMultiplier(ch, price)

	const pageSize = 100
	const maxPages = 50
	var totalQuota float64
	var completedOrders int
	var observedItems int
	var firstAt, lastAt *time.Time
	seen := map[int64]bool{}
	complete := true

	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("p", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		params.Set("size", strconv.Itoa(pageSize))
		params.Set("type", "1")
		body, err := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session)
		if err != nil {
			if page == 1 {
				return nil, fmt.Errorf("newapi recharge ledger: %w", err)
			}
			complete = false
			break
		}
		rows, total, err := decodeNewAPILogItems(body)
		if err != nil {
			if page == 1 {
				return nil, fmt.Errorf("newapi recharge ledger decode: %w", err)
			}
			complete = false
			break
		}
		if len(rows) == 0 {
			break
		}
		newCount := 0
		for _, row := range rows {
			if row.ID > 0 {
				if seen[row.ID] {
					continue
				}
				seen[row.ID] = true
			}
			newCount++
			observedItems++
			if row.Quota <= 0 {
				continue
			}
			totalQuota += row.Quota
			completedOrders++
			if row.CreatedAt > 0 {
				ts := time.Unix(row.CreatedAt, 0)
				if firstAt == nil || ts.Before(*firstAt) {
					v := ts
					firstAt = &v
				}
				if lastAt == nil || ts.After(*lastAt) {
					v := ts
					lastAt = &v
				}
			}
		}
		if newCount == 0 || len(rows) < pageSize || (total > 0 && int64(len(seen)) >= total) {
			break
		}
		if page == maxPages {
			complete = false
		}
	}

	totalUSD := connector.ApplyRechargeMultiplier(c.quotaToUSD(totalQuota, quotaPerUnit), multiplier, ch.RechargeMultiplierMode)
	return &connector.RechargeLedgerResult{
		TotalCompletedAmount: round4(totalUSD),
		CompletedOrders:      completedOrders,
		ObservedItems:        observedItems,
		Source:               "newapi_topup_logs",
		Complete:             complete,
		FirstOccurredAt:      firstAt,
		LastOccurredAt:       lastAt,
		SampledAt:            time.Now(),
	}, nil
}

// GetUsagePageStatsForRange 实现 connector.UsagePageStatsGetter：
// 使用 /api/log/self/stat 获取权威消费额度，并补拉 /api/log/self?type=2 首条拿总请求数。
func (c *Client) GetUsagePageStatsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsagePageStatsResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage stats range")
	}
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持用量汇总页统计 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit, price := c.fetchNewAPIStatusPricing(ctx, site)
	multiplier := newAPIRechargeMultiplier(ch, price)

	quota, err := c.statQuota(ctx, site, newAPIUsageStatsPath(ch), session, start, end)
	if err != nil {
		return nil, err
	}
	actualUSD := c.quotaToUSD(quota, quotaPerUnit)
	cost := connector.ApplyRechargeMultiplier(actualUSD, multiplier, ch.RechargeMultiplierMode)

	var requests int64
	params := url.Values{}
	params.Set("p", "1")
	params.Set("page_size", "1")
	params.Set("size", "1")
	params.Set("type", "2")
	params.Set("start_timestamp", strconv.FormatInt(start.Unix(), 10))
	params.Set("end_timestamp", strconv.FormatInt(end.Unix(), 10))
	if logBody, logErr := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session); logErr == nil {
		rows, total, decErr := decodeNewAPILogItems(logBody)
		if decErr == nil {
			if total > 0 {
				requests = total
			} else if len(rows) > 0 {
				requests = int64(len(rows))
			}
		}
	}
	return &connector.UsagePageStatsResult{
		ActualCost: round4(actualUSD),
		Cost:       round4(cost),
		Requests:   requests,
		SampledAt:  time.Now(),
		SourceURL:  site + "/log",
	}, nil
}

// CollectUsageRecordsForRange 实现 connector.UsageRecordCollector：
// 分页拉取 /api/log/self?type=2 消费明细，写入本地 channel_usage_records 缓存供日结与实扣倍率核验复用。
func (c *Client) CollectUsageRecordsForRange(
	ctx context.Context,
	ch *connector.Channel,
	session *connector.AuthSession,
	start, end time.Time,
	onPage func([]connector.UsageRecord) error,
) error {
	if !end.After(start) {
		return errors.New("invalid usage record range")
	}
	if isNewAPIKeyOnly(session) {
		return fmt.Errorf("newapi key-only 模式不支持消费明细分页采集 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit, price := c.fetchNewAPIStatusPricing(ctx, site)
	multiplier := newAPIRechargeMultiplier(ch, price)
	costFactor := connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode)

	const pageSize = 100
	const maxPages = 100
	seen := map[int64]bool{}
	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("p", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		params.Set("size", strconv.Itoa(pageSize))
		params.Set("type", "2")
		params.Set("start_timestamp", strconv.FormatInt(start.Unix(), 10))
		params.Set("end_timestamp", strconv.FormatInt(end.Unix(), 10))
		body, err := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session)
		if err != nil {
			return fmt.Errorf("newapi usage records page %d: %w", page, err)
		}
		rows, total, err := decodeNewAPILogItems(body)
		if err != nil {
			return fmt.Errorf("newapi usage records decode page %d: %w", page, err)
		}
		if len(rows) == 0 {
			break
		}
		batch := make([]connector.UsageRecord, 0, len(rows))
		newCount := 0
		for _, row := range rows {
			if row.ID <= 0 || seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			newCount++
			if row.Quota <= 0 || row.CreatedAt <= 0 {
				continue
			}
			ts := time.Unix(row.CreatedAt, 0)
			if ts.Before(start) || !ts.Before(end) {
				continue
			}
			actualUSD := row.Quota / quotaPerUnit
			batch = append(batch, connector.UsageRecord{
				UpstreamID: row.ID, RequestID: row.RequestID, Model: row.Model,
				APIKeyID:   row.TokenID,
				ActualCost: actualUSD,
				Cost:       actualUSD * costFactor,
				CreatedAt:  ts,
			})
		}
		if len(batch) > 0 && onPage != nil {
			if err := onPage(batch); err != nil {
				return err
			}
		}
		if newCount == 0 || len(rows) < pageSize || (total > 0 && int64(len(seen)) >= total) {
			break
		}
	}
	return nil
}

type newAPILogRow struct {
	RequestID string  `json:"request_id"`
	Model     string  `json:"model_name"`
	ID        int64   `json:"id"`
	Quota     float64 `json:"quota"`
	CreatedAt int64   `json:"created_at"`
	TokenID   int64   `json:"token_id"`
}

func decodeNewAPILogItems(body []byte) ([]newAPILogRow, int64, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "null" {
		return nil, 0, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var rows []newAPILogRow
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, 0, err
		}
		return rows, int64(len(rows)), nil
	}
	var page struct {
		Items []newAPILogRow `json:"items"`
		Total int64          `json:"total"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, 0, err
	}
	return page.Items, page.Total, nil
}

func (c *Client) fetchNewAPIStatusPricing(ctx context.Context, site string) (quotaPerUnit float64, price float64) {
	quotaPerUnit = 500000
	body, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return quotaPerUnit, 0
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &status); err == nil {
		if status.QuotaPerUnit > 0 {
			quotaPerUnit = status.QuotaPerUnit
		}
		price = status.Price
	}
	return quotaPerUnit, price
}

func (c *Client) ListAPIKeys(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持密钥列表 (%w)", connector.ErrUnsupported)
	}
	page, pageSize := normalizeAPIKeyPage(query.Page, query.PageSize)
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("p", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("size", strconv.Itoa(pageSize))
	path := "/api/token/"
	search := strings.TrimSpace(query.Search)
	if search != "" {
		path = "/api/token/search"
		if strings.HasPrefix(strings.ToLower(search), "sk-") {
			params.Set("keyword", "")
			params.Set("token", strings.TrimPrefix(search, "sk-"))
		} else {
			params.Set("keyword", search)
			params.Set("token", "")
		}
	}
	body, err := c.getJSON(ctx, site+path+"?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("newapi api keys: %w", err)
	}
	var raw struct {
		Items    []newAPIToken `json:"items"`
		Total    int64         `json:"total"`
		Page     int           `json:"page"`
		PageSize int           `json:"page_size"`
		Pages    int           `json:"pages"`
	}
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(body, &raw.Items); err != nil {
			return nil, fmt.Errorf("newapi api keys decode array: %w", err)
		}
		raw.Total = int64(len(raw.Items))
	} else if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("newapi api keys decode: %w", err)
	}
	quotaPerUnit, _ := c.fetchNewAPIStatusPricing(ctx, site)
	groups, _ := c.newAPIGroupMap(ctx, ch, session)
	wantStatus := strings.TrimSpace(strings.ToLower(query.Status))
	wantGroup := strings.TrimSpace(query.GroupID)
	items := make([]connector.APIKey, 0, len(raw.Items))
	for _, item := range raw.Items {
		key := item.toConnectorWithUnit(quotaPerUnit)
		if g, ok := groups[key.Group]; ok {
			key.GroupName = g.Name
			key.GroupDescription = g.Description
			key.GroupRatio = g.Ratio
		}
		if wantStatus != "" && !strings.EqualFold(key.Status, wantStatus) {
			continue
		}
		if wantGroup != "" && !strings.EqualFold(key.Group, wantGroup) && !strings.EqualFold(key.GroupName, wantGroup) {
			continue
		}
		items = append(items, key)
	}
	if raw.Page <= 0 {
		raw.Page = page
	}
	if raw.PageSize <= 0 {
		raw.PageSize = pageSize
	}
	total := raw.Total
	if wantStatus != "" || wantGroup != "" {
		total = int64(len(items))
	}
	if raw.Pages <= 0 {
		raw.Pages = pagesFromTotal(total, raw.PageSize)
	}
	return &connector.APIKeyPage{
		Items:    items,
		Total:    total,
		Page:     raw.Page,
		PageSize: raw.PageSize,
		Pages:    raw.Pages,
	}, nil
}

func (c *Client) ListAPIKeyGroups(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持分组列表 (%w)", connector.ErrUnsupported)
	}
	groups, err := c.newAPIGroupMap(ctx, ch, session)
	if err != nil {
		return nil, err
	}
	out := make([]connector.APIKeyGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, g)
	}
	return out, nil
}

func (c *Client) CreateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持创建密钥 (%w)", connector.ErrUnsupported)
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("密钥名称不能为空")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit := 500000.0
	if req.Quota != nil && req.RemainQuota == nil {
		quotaPerUnit, _ = c.fetchNewAPIStatusPricing(ctx, site)
	}
	body := buildNewAPICreateTokenWithUnit(req, quotaPerUnit)
	release, slotErr := connector.AcquireHostSlot(ctx, site+"/api/token/")
	if slotErr != nil {
		return nil, slotErr
	}
	restyReq := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	applyNewAPIAuth(restyReq, session)
	resp, err := restyReq.Post(site + "/api/token/")
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi create api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi create api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	if err := decodeNewAPIWrite(resp.Body(), "newapi create api key"); err != nil {
		return nil, err
	}
	quotaUSD := float64(valueOr(req.RemainQuota, 0)) / quotaPerUnit
	if req.Quota != nil {
		quotaUSD = *req.Quota
	}
	return &connector.APIKey{
		Name:               req.Name,
		Status:             "active",
		Group:              req.Group,
		Quota:              round4(quotaUSD),
		UnlimitedQuota:     valueOr(req.UnlimitedQuota, false),
		ExpiredTime:        valueOr(req.ExpiredTime, int64(-1)),
		ModelLimitsEnabled: valueOr(req.ModelLimitsEnabled, false),
		ModelLimits:        req.ModelLimits,
		AllowIPs:           req.AllowIPs,
		CrossGroupRetry:    valueOr(req.CrossGroupRetry, false),
	}, nil
}

func (c *Client) UpdateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持更新密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return nil, errors.New("密钥 ID 无效")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	statusOnly := isNewAPIStatusOnlyUpdate(req)
	quotaPerUnit := 500000.0
	if !statusOnly && req.Quota != nil && req.RemainQuota == nil {
		quotaPerUnit, _ = c.fetchNewAPIStatusPricing(ctx, site)
	}
	var existing *newAPIToken
	if !statusOnly {
		// 非纯状态修改时先拉取当前 token 补齐未传入字段，防止 NewAPI PUT 覆盖未传字段为零值。
		if rawCur, curErr := c.getJSON(ctx, site+"/api/token/"+strconv.FormatInt(id, 10), session); curErr == nil {
			var cur newAPIToken
			if json.Unmarshal(rawCur, &cur) == nil && cur.ID > 0 {
				existing = &cur
			}
		}
	}
	body := buildNewAPIUpdateTokenMerged(id, req, existing, quotaPerUnit)
	endpoint := site + "/api/token/"
	if statusOnly {
		endpoint += "?status_only=true"
	}
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return nil, slotErr
	}
	restyReq := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	applyNewAPIAuth(restyReq, session)
	resp, err := restyReq.Put(endpoint)
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi update api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi update api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	data, err := decodeNewAPIWriteData(resp.Body(), "newapi update api key")
	if err != nil {
		return nil, err
	}
	var token newAPIToken
	if len(data) > 0 && string(data) != "null" {
		_ = json.Unmarshal(data, &token)
	}
	if token.ID == 0 {
		token.ID = int(id)
		if v, ok := body["name"].(string); ok {
			token.Name = v
		}
		if v, ok := body["status"].(int); ok {
			token.Status = v
		}
	}
	out := token.toConnectorWithUnit(quotaPerUnit)
	return &out, nil
}

func (c *Client) DeleteAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) error {
	if isNewAPIKeyOnly(session) {
		return fmt.Errorf("newapi key-only 模式不支持删除密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return errors.New("密钥 ID 无效")
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/token/" + strconv.FormatInt(id, 10)
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return slotErr
	}
	delReq := c.http.R().SetContext(ctx)
	applyNewAPIAuth(delReq, session)
	resp, err := delReq.Delete(endpoint)
	release()
	if err != nil {
		return fmt.Errorf("newapi delete api key http: %w", err)
	}
	if resp.IsError() {
		return fmt.Errorf("newapi delete api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	return decodeNewAPIWrite(resp.Body(), "newapi delete api key")
}

func (c *Client) RevealAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) (string, error) {
	if isNewAPIKeyOnly(session) {
		return "", fmt.Errorf("newapi key-only 模式不支持查看完整密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return "", errors.New("密钥 ID 无效")
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/token/" + strconv.FormatInt(id, 10) + "/key"
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return "", slotErr
	}
	revealReq := c.http.R().SetContext(ctx)
	applyNewAPIAuth(revealReq, session)
	resp, err := revealReq.Post(endpoint)
	release()
	if err != nil {
		return "", fmt.Errorf("newapi reveal api key http: %w", err)
	}
	if resp.IsError() {
		httpErr := connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
		if connector.IsUnsupportedError(httpErr) {
			return "", fmt.Errorf("newapi reveal api key (%w): %w", connector.ErrUnsupported, httpErr)
		}
		return "", fmt.Errorf("newapi reveal api key: %w", httpErr)
	}
	data, err := decodeNewAPIWriteData(resp.Body(), "newapi reveal api key")
	if err != nil {
		return "", err
	}
	var raw struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("newapi reveal api key data: %w", err)
	}
	key := normalizeNewAPIPlaintextKey(raw.Key)
	if key == "" {
		return "", errors.New("newapi 未返回完整密钥")
	}
	return key, nil
}

type newAPIPayMethod struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	MinTopup string `json:"min_topup"`
}

func parseNewAPIPayMethods(raw json.RawMessage) ([]newAPIPayMethod, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var methods []newAPIPayMethod
	if err := json.Unmarshal(raw, &methods); err == nil {
		return methods, nil
	}
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(encoded), &methods); err != nil {
		return nil, err
	}
	return methods, nil
}

func parseNewAPIAmountOptions(raw json.RawMessage) ([]float64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var options []float64
	if err := json.Unmarshal(raw, &options); err == nil {
		return options, nil
	}
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(encoded), &options); err != nil {
		return nil, err
	}
	return options, nil
}

func newAPIStringFromRaw(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(string(raw))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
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
	return round4(quota / quotaPerUnit)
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

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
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

func parseAnnouncementTime(values ...string) *time.Time {
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "0" {
			continue
		}
		if t, ok := parseFlexibleTime(raw); ok {
			return &t
		}
	}
	return nil
}

func parseFlexibleTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		switch {
		case n > 1e12:
			return time.UnixMilli(n), true
		case n > 1e9:
			return time.Unix(n, 0), true
		}
	}
	return time.Time{}, false
}

func newAPIAnnouncementSourceKey(id any, parts ...string) string {
	if id != nil {
		switch v := id.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return "id:" + s
			}
		case float64:
			if v != 0 {
				return "id:" + strconv.FormatInt(int64(v), 10)
			}
		default:
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" && s != "0" {
				return "id:" + s
			}
		}
	}
	return hashAnnouncementKey(parts...)
}

func hashAnnouncementKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strings.TrimSpace(p)))
		h.Write([]byte{0})
	}
	return "hash:" + hex.EncodeToString(h.Sum(nil))
}

func dedupeAnnouncements(items []connector.AnnouncementResult) []connector.AnnouncementResult {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]connector.AnnouncementResult, 0, len(items))
	for _, item := range items {
		key := strings.TrimSpace(item.SourceKey)
		if key == "" {
			key = hashAnnouncementKey(item.Title, item.Content, item.Type, item.Link)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		item.SourceKey = key
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PublishedAt == nil || out[j].PublishedAt == nil {
			return i < j
		}
		return out[i].PublishedAt.After(*out[j].PublishedAt)
	})
	return out
}

func (c *Client) newAPIGroupMap(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (map[string]connector.APIKeyGroup, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/user/self/groups", session)
	if err != nil {
		return nil, fmt.Errorf("newapi api key groups: %w", err)
	}
	raw := map[string]struct {
		Ratio json.RawMessage `json:"ratio"`
		Desc  string          `json:"desc"`
	}{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("newapi api key groups decode: %w", err)
	}
	out := make(map[string]connector.APIKeyGroup, len(raw))
	for name, v := range raw {
		var ratio float64
		if err := json.Unmarshal(v.Ratio, &ratio); err != nil {
			continue
		}
		out[name] = connector.APIKeyGroup{
			Name:        name,
			Description: v.Desc,
			Ratio:       ratio,
		}
	}
	return out, nil
}

type newAPIToken struct {
	ID                 int     `json:"id"`
	Key                string  `json:"key"`
	Status             int     `json:"status"`
	Name               string  `json:"name"`
	CreatedTime        int64   `json:"created_time"`
	AccessedTime       int64   `json:"accessed_time"`
	ExpiredTime        int64   `json:"expired_time"`
	RemainQuota        int64   `json:"remain_quota"`
	UsedQuota          int64   `json:"used_quota"`
	UnlimitedQuota     bool    `json:"unlimited_quota"`
	ModelLimitsEnabled bool    `json:"model_limits_enabled"`
	ModelLimits        string  `json:"model_limits"`
	AllowIPs           *string `json:"allow_ips"`
	Group              string  `json:"group"`
	CrossGroupRetry    bool    `json:"cross_group_retry"`
}

func isNewAPIMaskedKey(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.Contains(s, "*") || strings.Contains(s, "...") || strings.Contains(s, "…")
}

func normalizeNewAPIPlaintextKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || isNewAPIMaskedKey(s) {
		return ""
	}
	if strings.HasPrefix(s, "sk-") {
		return s
	}
	return "sk-" + s
}

func normalizeNewAPIMaskedKey(raw string) (masked string, prefix string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if !strings.HasPrefix(s, "sk-") {
		s = "sk-" + s
	}
	idx := strings.IndexAny(s, "*…")
	if idx > 0 {
		prefix = s[:idx]
	}
	return s, prefix
}

func (t newAPIToken) toConnector() connector.APIKey {
	return t.toConnectorWithUnit(500000)
}

func (t newAPIToken) toConnectorWithUnit(quotaPerUnit float64) connector.APIKey {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	var createdAt *time.Time
	if t.CreatedTime > 0 {
		v := time.Unix(t.CreatedTime, 0)
		createdAt = &v
	}
	var lastUsedAt *time.Time
	if t.AccessedTime > 0 {
		v := time.Unix(t.AccessedTime, 0)
		lastUsedAt = &v
	}
	allowIPs := ""
	if t.AllowIPs != nil {
		allowIPs = *t.AllowIPs
	}
	rawKey := strings.TrimSpace(t.Key)
	plainKey := ""
	maskedKey := ""
	keyPrefix := ""
	if rawKey != "" {
		if isNewAPIMaskedKey(rawKey) {
			maskedKey, keyPrefix = normalizeNewAPIMaskedKey(rawKey)
		} else {
			plainKey = normalizeNewAPIPlaintextKey(rawKey)
		}
	}
	// 统一转换为与 Sub2API 对齐的 USD 总额/已用口径：
	// NewAPI remain_quota 为剩余额度、used_quota 为已用额度（原始单位为 quota_per_unit，默认 500000=$1）。
	// 总额 = (remain + used) / unit，已用 = used / unit，从而 Remain = Quota - QuotaUsed = remain / unit。
	remainUSD := float64(maxInt64(t.RemainQuota, 0)) / quotaPerUnit
	usedUSD := float64(maxInt64(t.UsedQuota, 0)) / quotaPerUnit
	totalUSD := round4(remainUSD + usedUSD)
	if t.UnlimitedQuota {
		totalUSD = 0
	}
	return connector.APIKey{
		ID:                 int64(t.ID),
		Key:                plainKey,
		KeyMasked:          maskedKey,
		KeyPrefix:          keyPrefix,
		Name:               t.Name,
		Status:             newAPITokenStatusToString(t.Status),
		Group:              t.Group,
		Quota:              totalUSD,
		QuotaUsed:          round4(usedUSD),
		UnlimitedQuota:     t.UnlimitedQuota,
		ExpiredTime:        t.ExpiredTime,
		CreatedAt:          createdAt,
		LastUsedAt:         lastUsedAt,
		AllowIPs:           allowIPs,
		ModelLimitsEnabled: t.ModelLimitsEnabled,
		ModelLimits:        t.ModelLimits,
		CrossGroupRetry:    t.CrossGroupRetry,
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func buildNewAPICreateTokenWithUnit(req connector.APIKeyCreateRequest, quotaPerUnit float64) map[string]any {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	var remainQuota int64
	if req.RemainQuota != nil {
		remainQuota = int64(*req.RemainQuota)
	} else if req.Quota != nil && *req.Quota > 0 {
		remainQuota = int64(math.Round(*req.Quota * quotaPerUnit))
	}
	body := map[string]any{
		"name":                 strings.TrimSpace(req.Name),
		"expired_time":         valueOr(req.ExpiredTime, int64(-1)),
		"remain_quota":         remainQuota,
		"unlimited_quota":      valueOr(req.UnlimitedQuota, false),
		"model_limits_enabled": valueOr(req.ModelLimitsEnabled, false),
		"model_limits":         req.ModelLimits,
		"allow_ips":            req.AllowIPs,
		"group":                req.Group,
		"cross_group_retry":    valueOr(req.CrossGroupRetry, false),
	}
	if strings.TrimSpace(req.CustomKey) != "" {
		body["custom_key"] = strings.TrimSpace(req.CustomKey)
	}
	return body
}

func isNewAPIStatusOnlyUpdate(req connector.APIKeyUpdateRequest) bool {
	return req.Status != nil &&
		req.Name == nil &&
		req.Group == nil &&
		req.GroupID == nil &&
		req.RemainQuota == nil &&
		req.Quota == nil &&
		req.UnlimitedQuota == nil &&
		req.ExpiredTime == nil &&
		req.ExpiresAt == nil &&
		req.ModelLimitsEnabled == nil &&
		req.ModelLimits == nil &&
		req.AllowIPs == nil &&
		req.CrossGroupRetry == nil
}

func buildNewAPIUpdateTokenMerged(id int64, req connector.APIKeyUpdateRequest, existing *newAPIToken, quotaPerUnit float64) map[string]any {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	body := map[string]any{"id": int(id)}
	if existing != nil {
		body["name"] = existing.Name
		body["status"] = existing.Status
		body["group"] = existing.Group
		body["remain_quota"] = existing.RemainQuota
		body["unlimited_quota"] = existing.UnlimitedQuota
		body["expired_time"] = existing.ExpiredTime
		body["model_limits_enabled"] = existing.ModelLimitsEnabled
		body["model_limits"] = existing.ModelLimits
		if existing.AllowIPs != nil {
			body["allow_ips"] = *existing.AllowIPs
		} else {
			body["allow_ips"] = ""
		}
		body["cross_group_retry"] = existing.CrossGroupRetry
	}
	if req.Name != nil {
		body["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Status != nil {
		body["status"] = newAPITokenStatusFromString(*req.Status)
	}
	if req.Group != nil {
		body["group"] = strings.TrimSpace(*req.Group)
	}
	if req.RemainQuota != nil {
		body["remain_quota"] = int64(*req.RemainQuota)
	} else if req.Quota != nil {
		body["remain_quota"] = int64(math.Round(math.Max(0, *req.Quota) * quotaPerUnit))
	}
	if req.UnlimitedQuota != nil {
		body["unlimited_quota"] = *req.UnlimitedQuota
	}
	if req.ExpiredTime != nil {
		body["expired_time"] = *req.ExpiredTime
	}
	if req.ModelLimitsEnabled != nil {
		body["model_limits_enabled"] = *req.ModelLimitsEnabled
	}
	if req.ModelLimits != nil {
		body["model_limits"] = *req.ModelLimits
	}
	if req.AllowIPs != nil {
		body["allow_ips"] = *req.AllowIPs
	}
	if req.CrossGroupRetry != nil {
		body["cross_group_retry"] = *req.CrossGroupRetry
	}
	return body
}

func decodeNewAPIWrite(body []byte, prefix string) error {
	_, err := decodeNewAPIWriteData(body, prefix)
	return err
}

func decodeNewAPIWriteData(body []byte, prefix string) (json.RawMessage, error) {
	var wrapped newapiResp
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("%s decode: %w", prefix, err)
	}
	if !wrapped.Success {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = newAPIStringFromRaw(wrapped.Data)
		}
		if msg == "" {
			msg = prefix + " failed"
		}
		return nil, errors.New(msg)
	}
	return wrapped.Data, nil
}

func newAPITokenStatusToString(status int) string {
	switch status {
	case 1:
		return "active"
	case 2:
		return "disabled"
	case 3:
		return "expired"
	case 4:
		return "quota_exhausted"
	default:
		return "unknown"
	}
}

func newAPITokenStatusFromString(status string) int {
	switch strings.TrimSpace(status) {
	case "active":
		return 1
	case "disabled":
		return 2
	case "expired":
		return 3
	case "quota_exhausted":
		return 4
	default:
		return 0
	}
}

func normalizeAPIKeyPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func pagesFromTotal(total int64, pageSize int) int {
	if pageSize <= 0 {
		pageSize = 20
	}
	pages := int(math.Ceil(float64(total) / float64(pageSize)))
	if pages < 1 {
		return 1
	}
	return pages
}

func (c *Client) fetchNewAPIKeyUsageUSD(ctx context.Context, site string, session *connector.AuthSession, start, end time.Time) (float64, error) {
	u := site + "/v1/dashboard/billing/usage?start_date=" + start.Format("2006-01-02") + "&end_date=" + end.Format("2006-01-02")
	body, err := c.getRaw(ctx, u, session)
	if err != nil {
		return 0, fmt.Errorf("newapi billing usage: %w", err)
	}
	var payload struct {
		TotalUsage float64 `json:"total_usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("newapi billing usage decode: %w", err)
	}
	// NewAPI OpenAI-compatible billing usage returns total_usage in US cents.
	return round4(payload.TotalUsage / 100.0), nil
}

func valueOr[T any](ptr *T, fallback T) T {
	if ptr == nil {
		return fallback
	}
	return *ptr
}
