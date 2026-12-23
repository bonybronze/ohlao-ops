// Package sub2api 实现 sub2api 风格上游站点的 connector，参考 docs/USER_BALANCE_GROUP_RATE_AUTH_API_CN-sub2api.md。
package sub2api

import (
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
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/go-resty/resty/v2"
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

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	if isSub2APIKeyOnly(session) {
		usage, err := c.fetchAPIKeyUsage(ctx, ch, session)
		if err != nil {
			return nil, fmt.Errorf("sub2api api key usage: %w", err)
		}
		balance := usage.extractBalance()
		return &connector.BalanceResult{
			Balance:   connector.ApplyRechargeMultiplier(balance, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			SampledAt: time.Now(),
		}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/auth/me", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api me: %w", err)
	}
	var me struct {
		Balance        float64  `json:"balance"`
		TotalRecharged *float64 `json:"total_recharged"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		return nil, fmt.Errorf("sub2api me decode: %w", err)
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	result := &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(me.Balance, multiplier, ch.RechargeMultiplierMode),
		SampledAt: time.Now(),
	}
	if me.TotalRecharged != nil && *me.TotalRecharged >= 0 && !math.IsNaN(*me.TotalRecharged) && !math.IsInf(*me.TotalRecharged, 0) {
		total := connector.ApplyRechargeMultiplier(*me.TotalRecharged, multiplier, ch.RechargeMultiplierMode)
		result.TotalRecharged = &total
	}
	return result, nil
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	if isSub2APIKeyOnly(session) {
		usage, err := c.fetchAPIKeyUsage(ctx, ch, session)
		if err != nil {
			return nil, fmt.Errorf("sub2api api key costs: %w", err)
		}
		todayCost, totalCost := usage.extractCosts()
		return &connector.CostResult{
			TodayCost: connector.ApplyRechargeMultiplier(todayCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			TotalCost: connector.ApplyRechargeMultiplier(totalCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/usage/dashboard/stats", session)
	if err != nil {
		now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60))
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		stats, statsErr := c.GetUsagePageStatsForRange(ctx, ch, session, start, start.AddDate(0, 0, 1))
		if statsErr != nil {
			return nil, fmt.Errorf("sub2api dashboard stats: %v; usage page stats: %w", err, statsErr)
		}
		return &connector.CostResult{
			TodayCost:         stats.Cost,
			PreserveTotalCost: true,
		}, nil
	}
	var stats struct {
		TodayActualCost float64 `json:"today_actual_cost"`
		TotalActualCost float64 `json:"total_actual_cost"`
	}
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("sub2api dashboard stats decode: %w", err)
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	return &connector.CostResult{
		TodayCost: connector.ApplyRechargeMultiplier(stats.TodayActualCost, multiplier, ch.RechargeMultiplierMode),
		TotalCost: connector.ApplyRechargeMultiplier(stats.TotalActualCost, multiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetCostForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.CostRangeResult, error) {
	result, err := c.GetUsageRecordsForRange(ctx, ch, session, start, end)
	if err != nil {
		return nil, err
	}
	byDate := make(map[string]float64)
	loc := start.Location()
	for _, record := range result.Records {
		byDate[record.CreatedAt.In(loc).Format("2006-01-02")] += record.Cost
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)

	var total float64
	daily := make([]connector.CostDailyPoint, 0, len(dates))
	for _, date := range dates {
		cost := byDate[date]
		total += cost
		daily = append(daily, connector.CostDailyPoint{Date: date, Cost: cost, Observed: true})
	}
	return &connector.CostRangeResult{
		Cost:      total,
		Daily:     daily,
		SampledAt: result.SampledAt,
	}, nil
}

func (c *Client) GetUsagePageStatsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsagePageStatsResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage page stats range")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("start_date", start.In(start.Location()).Format("2006-01-02"))
	params.Set("end_date", inclusiveRangeEndDate(start, end))
	params.Set("timezone", "Asia/Shanghai")
	body, err := c.getJSON(ctx, site+"/api/v1/usage/stats?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("sub2api usage page stats: %w", err)
	}
	var stats struct {
		TotalActualCost float64 `json:"total_actual_cost"`
		TotalRequests   int64   `json:"total_requests"`
	}
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("sub2api usage page stats decode: %w", err)
	}
	if stats.TotalActualCost < 0 || math.IsNaN(stats.TotalActualCost) || math.IsInf(stats.TotalActualCost, 0) || stats.TotalRequests < 0 {
		return nil, errors.New("sub2api usage page stats returned invalid totals")
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	return &connector.UsagePageStatsResult{
		ActualCost: stats.TotalActualCost,
		Cost:       connector.ApplyRechargeMultiplier(stats.TotalActualCost, multiplier, ch.RechargeMultiplierMode),
		Requests:   stats.TotalRequests,
		SampledAt:  time.Now(),
		SourceURL:  site + "/usage",
	}, nil
}

func (c *Client) GetUsageRecordsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsageRecordResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage record range")
	}
	audit, err := c.listSub2UsageRecords(ctx, ch, session, nil, start, end)
	if err != nil {
		return nil, err
	}
	auditCosts := sub2UsageCostsByKey(audit, start.Location())
	keyIDs, err := c.listUsageAPIKeyIDs(ctx, ch, session)
	if err != nil {
		return nil, err
	}
	for _, keyID := range keyIDs {
		perKey, err := c.listSub2UsageRecords(ctx, ch, session, &keyID, start, end)
		if err != nil {
			return nil, err
		}
		if !sameSub2UsageCosts(auditCosts[keyID], sub2UsageCostsByKey(perKey, start.Location())[keyID]) {
			return nil, fmt.Errorf("sub2api usage records do not match key %d audit", keyID)
		}
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	records := make([]connector.UsageRecord, 0, len(audit))
	for _, record := range audit {
		records = append(records, connector.UsageRecord{
			UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model,
			APIKeyID:   record.APIKeyID,
			ActualCost: record.ActualCost,
			Cost:       record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
			CreatedAt:  record.CreatedAt,
		})
	}
	return &connector.UsageRecordResult{Records: records, SampledAt: time.Now()}, nil
}

const sub2UsagePageSize = 1000

type sub2UsageRecord struct {
	RequestID  string    `json:"request_id"`
	Model      string    `json:"model"`
	ID         int64     `json:"id"`
	ActualCost float64   `json:"actual_cost"`
	APIKeyID   int64     `json:"api_key_id"`
	CreatedAt  time.Time `json:"created_at"`
	Inflight   bool      `json:"inflight"`
}

func (r sub2UsageRecord) isTransientInflight() bool {
	return r.Inflight || (r.ID < 0 && r.ActualCost == 0)
}

func (c *Client) listSub2UsageRecords(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID *int64, start, end time.Time) ([]sub2UsageRecord, error) {
	return c.walkSub2UsageRecords(ctx, ch, session, keyID, start, end, nil)
}

func (c *Client) SampleRecentKeyUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, apiKeyID int64, _ string, since time.Time, limit int) ([]connector.UsageRecord, error) {
	if apiKeyID <= 0 || isSub2APIKeyOnly(session) {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Now().In(loc)
	start := since
	if start.IsZero() {
		start = now.AddDate(0, 0, -14)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("api_key_id", strconv.FormatInt(apiKeyID, 10))
	params.Set("start_date", start.In(loc).Format("2006-01-02"))
	params.Set("end_date", now.Format("2006-01-02"))
	params.Set("timezone", "Asia/Shanghai")
	pageSize := min(limit, 100)
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("sort_by", "created_at")
	params.Set("sort_order", "desc")
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	records := make([]connector.UsageRecord, 0, limit)
	seen := map[int64]bool{}
	for page := 1; page <= (limit+pageSize-1)/pageSize; page++ {
		params.Set("page", strconv.Itoa(page))
		body, err := c.getJSON(ctx, site+"/api/v1/usage?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api sample recent usage: %w", err)
		}
		var raw sub2UsagePage
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api sample recent usage decode: %w", err)
		}
		newRecords := 0
		for _, record := range raw.Items {
			if record.isTransientInflight() {
				continue
			}
			if record.ID <= 0 || record.APIKeyID != apiKeyID || record.ActualCost <= 0 || record.CreatedAt.IsZero() || seen[record.ID] {
				continue
			}
			seen[record.ID] = true
			newRecords++
			if !since.IsZero() && record.CreatedAt.Before(since) {
				continue
			}
			records = append(records, connector.UsageRecord{
				UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model,
				APIKeyID:   record.APIKeyID,
				ActualCost: record.ActualCost,
				Cost:       record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
				CreatedAt:  record.CreatedAt,
			})
		}
		if len(records) >= limit || len(raw.Items) < pageSize || (raw.Pages > 0 && page >= raw.Pages) {
			break
		}
		if newRecords == 0 {
			return nil, errors.New("sub2api recent usage pagination repeated a page")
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

func (c *Client) CollectUsageRecordsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time, consume func([]connector.UsageRecord) error) error {
	if !end.After(start) {
		return errors.New("invalid usage record range")
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	_, err := c.walkSub2UsageRecords(ctx, ch, session, nil, start, end, func(page []sub2UsageRecord) error {
		records := make([]connector.UsageRecord, 0, len(page))
		for _, record := range page {
			records = append(records, connector.UsageRecord{UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model, APIKeyID: record.APIKeyID, CreatedAt: record.CreatedAt, ActualCost: record.ActualCost, Cost: record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode)})
		}
		return consume(records)
	})
	return err
}

func (c *Client) walkSub2UsageRecords(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID *int64, start, end time.Time, consume func([]sub2UsageRecord) error) ([]sub2UsageRecord, error) {
	if keyID != nil && *keyID <= 0 {
		return nil, errors.New("invalid sub2api api key id")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	loc := start.Location()
	startLabel := start.In(loc).Format("2006-01-02")
	endLabel := inclusiveRangeEndDate(start, end)
	records := []sub2UsageRecord{}
	resumeOffset := int64(0)
	if keyID == nil {
		resumeOffset = connector.UsageRecordResumeOffsetFromContext(ctx)
	}
	jumped := false
	for page := 1; page <= 10000; page++ {
		params := url.Values{}
		if keyID != nil {
			params.Set("api_key_id", strconv.FormatInt(*keyID, 10))
		}
		params.Set("start_date", startLabel)
		params.Set("end_date", endLabel)
		params.Set("timezone", "Asia/Shanghai")
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(sub2UsagePageSize))
		params.Set("sort_by", "created_at")
		params.Set("sort_order", "asc")
		body, err := c.getJSON(ctx, site+"/api/v1/usage?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api usage records: %w", err)
		}
		var raw sub2UsagePage
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api usage records decode: %w", err)
		}
		settled := make([]sub2UsageRecord, 0, len(raw.Items))
		for _, record := range raw.Items {
			// Newer sub2api deployments prepend synthetic negative-ID in-flight
			// rows (inflight=true, actual_cost=0) to page 1. Skip them because
			// they are unsettled and will appear with a positive immutable ID
			// once finalized.
			if record.isTransientInflight() {
				continue
			}
			if record.ID <= 0 || record.APIKeyID < 0 || record.CreatedAt.IsZero() {
				return nil, fmt.Errorf("sub2api usage record is missing an immutable identifier (page=%d id=%d api_key_id=%d created_at=%q)", page, record.ID, record.APIKeyID, record.CreatedAt.Format(time.RFC3339))
			}
			if keyID != nil && record.APIKeyID != *keyID {
				return nil, fmt.Errorf("sub2api usage record has unexpected api key %d", record.APIKeyID)
			}
			date := record.CreatedAt.In(loc).Format("2006-01-02")
			if date < startLabel || date > endLabel {
				return nil, fmt.Errorf("sub2api usage record for key %d is outside requested date range", record.APIKeyID)
			}
			settled = append(settled, record)
		}
		if consume != nil {
			if len(settled) > 0 {
				if err := consume(settled); err != nil {
					return nil, err
				}
			}
		} else {
			records = append(records, settled...)
		}
		effectivePageSize := raw.PageSize
		if effectivePageSize <= 0 {
			effectivePageSize = len(raw.Items)
		}
		if effectivePageSize <= 0 {
			effectivePageSize = sub2UsagePageSize
		}
		if raw.Pages > 0 {
			if page >= raw.Pages {
				break
			}
			if len(raw.Items) == 0 {
				return nil, fmt.Errorf("sub2api usage page %d is empty before page %d", page, raw.Pages)
			}
			if !jumped && page == 1 && resumeOffset >= int64(effectivePageSize) {
				// Overlap by one full page to guard against boundary shifts while
				// skipping already-persisted head pages on rate-limited upstreams.
				jumpTo := int(resumeOffset / int64(effectivePageSize))
				if jumpTo > raw.Pages {
					jumpTo = raw.Pages
				}
				if jumpTo > 2 {
					page = jumpTo - 1 // loop post-statement increments to jumpTo
				}
				jumped = true
			}
			continue
		}
		if raw.Total <= int64(page*effectivePageSize) || len(raw.Items) == 0 {
			break
		}
		if !jumped && page == 1 && resumeOffset >= int64(effectivePageSize) {
			jumpTo := int(resumeOffset / int64(effectivePageSize))
			if jumpTo > 2 {
				page = jumpTo - 1
			}
			jumped = true
		}
	}
	return records, nil
}

func sub2UsageCostsByKey(records []sub2UsageRecord, loc *time.Location) map[int64]map[string]float64 {
	byKey := make(map[int64]map[string]float64)
	for _, record := range records {
		date := record.CreatedAt.In(loc).Format("2006-01-02")
		if byKey[record.APIKeyID] == nil {
			byKey[record.APIKeyID] = make(map[string]float64)
		}
		byKey[record.APIKeyID][date] += record.ActualCost
	}
	return byKey
}

type sub2UsagePage struct {
	Items    []sub2UsageRecord `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Pages    int               `json:"pages"`
}

// listUsageAPIKeyIDs intentionally avoids the dashboard aggregate. Each key is
// queried separately so an upstream key-to-group mapping remains auditable.
func (c *Client) listUsageAPIKeyIDs(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]int64, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	seen := make(map[int64]struct{})
	for page := 1; page <= 10000; page++ {
		params := url.Values{}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(sub2UsagePageSize))
		params.Set("sort_by", "created_at")
		params.Set("sort_order", "desc")
		body, err := c.getJSON(ctx, site+"/api/v1/keys?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api list api keys: %w", err)
		}
		var raw struct {
			Items []sub2APIKey `json:"items"`
			Total int64        `json:"total"`
			Pages int          `json:"pages"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api api keys decode: %w", err)
		}
		for _, key := range raw.Items {
			if key.ID > 0 {
				seen[key.ID] = struct{}{}
			}
		}
		if raw.Pages > 0 {
			if page >= raw.Pages {
				break
			}
			if len(raw.Items) == 0 {
				return nil, fmt.Errorf("sub2api api keys page %d is empty before page %d", page, raw.Pages)
			}
			continue
		}
		if raw.Total <= int64(page*sub2UsagePageSize) || len(raw.Items) == 0 {
			break
		}
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func sameSub2UsageCosts(left, right map[string]float64) bool {
	if len(left) != len(right) {
		return false
	}
	for date, leftCost := range left {
		if math.Abs(leftCost-right[date]) > 0.0000001 {
			return false
		}
	}
	return true
}

func inclusiveRangeEndDate(start, end time.Time) string {
	end = end.In(start.Location())
	if end.Hour() == 0 && end.Minute() == 0 && end.Second() == 0 && end.Nanosecond() == 0 {
		end = end.AddDate(0, 0, -1)
	}
	return end.Format("2006-01-02")
}

type cachedSub2CheckoutMultiplier struct {
	value     float64
	expiresAt time.Time
}

var (
	sub2CheckoutMultiplierMu    sync.RWMutex
	sub2CheckoutMultiplierCache = map[string]cachedSub2CheckoutMultiplier{}
)

const sub2CheckoutMultiplierTTL = 10 * time.Minute

func (c *Client) rechargeMultiplier(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) *float64 {
	if ch.RechargeMultiplier != nil && *ch.RechargeMultiplier > 0 {
		return ch.RechargeMultiplier
	}
	siteKey := strings.ToLower(strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/"))
	if siteKey != "" {
		sub2CheckoutMultiplierMu.RLock()
		cached, ok := sub2CheckoutMultiplierCache[siteKey]
		sub2CheckoutMultiplierMu.RUnlock()
		if ok && time.Now().Before(cached.expiresAt) && cached.value > 0 {
			v := cached.value
			return &v
		}
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/payment/checkout-info", session)
	if err != nil {
		return nil
	}
	var raw struct {
		BalanceRechargeMultiplier float64 `json:"balance_recharge_multiplier"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || raw.BalanceRechargeMultiplier <= 0 {
		return nil
	}
	if siteKey != "" {
		sub2CheckoutMultiplierMu.Lock()
		sub2CheckoutMultiplierCache[siteKey] = cachedSub2CheckoutMultiplier{
			value:     raw.BalanceRechargeMultiplier,
			expiresAt: time.Now().Add(sub2CheckoutMultiplierTTL),
		}
		sub2CheckoutMultiplierMu.Unlock()
	}
	return &raw.BalanceRechargeMultiplier
}

func (c *Client) QuotaCostFactor(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (float64, error) {
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	if multiplier == nil {
		return 0, errors.New("上游充值换算倍率未确认，请配置渠道充值倍率后重试")
	}
	return connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode), nil
}

func (c *Client) GetRates(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (connector.RateCollection, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	if isSub2APIKeyOnly(session) {
		body, err := c.getPlainJSON(ctx, site+"/v1/sub2api/billing?include=group", session)
		if err != nil {
			var statusErr *connector.HTTPStatusErr
			if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound {
				return connector.RateCollection{}, nil
			}
			return connector.RateCollection{}, fmt.Errorf("sub2api api key billing: %w", err)
		}
		var billing struct {
			GroupID                 int64   `json:"group_id"`
			GroupName               string  `json:"group_name"`
			GroupDescription        string  `json:"group_description"`
			GroupRateMultiplier     float64 `json:"group_rate_multiplier"`
			ResolvedRateMultiplier  float64 `json:"resolved_rate_multiplier"`
			EffectiveRateMultiplier float64 `json:"effective_rate_multiplier"`
		}
		if err := json.Unmarshal(body, &billing); err != nil {
			return connector.RateCollection{}, fmt.Errorf("sub2api api key billing decode: %w", err)
		}
		name := strings.TrimSpace(billing.GroupName)
		if name == "" {
			name = "default"
		}
		rate := billing.EffectiveRateMultiplier
		if rate <= 0 {
			rate = billing.ResolvedRateMultiplier
		}
		if rate <= 0 {
			rate = billing.GroupRateMultiplier
		}
		return connector.RateCollection{Items: []connector.RateResult{{
			GroupID:     billing.GroupID,
			ModelName:   name,
			Description: strings.TrimSpace(billing.GroupDescription),
			Ratio:       rate,
		}}, Complete: false}, nil
	}

	availBody, err := c.getJSON(ctx, site+"/api/v1/groups/available", session)
	if err != nil {
		return connector.RateCollection{}, fmt.Errorf("sub2api groups available: %w", err)
	}
	var groups []struct {
		ID             uint64  `json:"id"`
		Name           string  `json:"name"`
		Description    string  `json:"description"`
		RateMultiplier float64 `json:"rate_multiplier"`
	}
	if err := json.Unmarshal(availBody, &groups); err != nil {
		return connector.RateCollection{}, fmt.Errorf("sub2api groups available decode: %w", err)
	}
	if groups == nil {
		return connector.RateCollection{}, errors.New("sub2api groups available: expected an array")
	}

	overrides := map[string]float64{}
	if ratesBody, err := c.getJSON(ctx, site+"/api/v1/groups/rates", session); err == nil {
		_ = json.Unmarshal(ratesBody, &overrides)
	}

	out := make([]connector.RateResult, 0, len(groups))
	for _, g := range groups {
		rate := g.RateMultiplier
		if v, ok := overrides[strconv.FormatUint(g.ID, 10)]; ok {
			rate = v
		}
		out = append(out, connector.RateResult{
			GroupID:     int64(g.ID),
			ModelName:   g.Name,
			Description: g.Description,
			Ratio:       rate,
		})
	}
	return connector.RateCollection{Items: out, Complete: true}, nil
}

func (c *Client) GetAnnouncements(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.AnnouncementResult, error) {
	if isSub2APIKeyOnly(session) {
		return []connector.AnnouncementResult{}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/announcements", session)
	if err != nil {
		if connector.IsUnsupportedError(err) {
			return []connector.AnnouncementResult{}, nil
		}
		return nil, fmt.Errorf("sub2api announcements: %w", err)
	}
	var raw []struct {
		ID         int64  `json:"id"`
		Title      string `json:"title"`
		Content    string `json:"content"`
		NotifyMode string `json:"notify_mode"`
		StartsAt   string `json:"starts_at"`
		EndsAt     string `json:"ends_at"`
		CreatedAt  string `json:"created_at"`
		UpdatedAt  string `json:"updated_at"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api announcements decode: %w", err)
	}
	out := make([]connector.AnnouncementResult, 0, len(raw))
	for _, a := range raw {
		if a.ID == 0 && strings.TrimSpace(a.Content) == "" && strings.TrimSpace(a.Title) == "" {
			continue
		}
		publishedAt := parseAnnouncementTime(a.StartsAt, a.CreatedAt)
		updatedAt := parseAnnouncementTime(a.UpdatedAt)
		sourceKey := strconv.FormatInt(a.ID, 10)
		if a.ID == 0 {
			sourceKey = hashAnnouncementKey(a.Title, a.Content, a.CreatedAt, a.UpdatedAt)
		}
		out = append(out, connector.AnnouncementResult{
			SourceKey:       sourceKey,
			Title:           strings.TrimSpace(a.Title),
			Content:         strings.TrimSpace(a.Content),
			Type:            strings.TrimSpace(a.NotifyMode),
			PublishedAt:     publishedAt,
			SourceUpdatedAt: updatedAt,
		})
	}
	return out, nil
}

func (c *Client) RedeemCode(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, code string) (*connector.RedeemResult, error) {
	if isSub2APIKeyOnly(session) {
		return nil, errors.New("sub2api redeem: 仅填写普通 API Key 不支持在线兑换；请编辑渠道改用「账密登录」，或在免登录模式改填网页登录 JWT（access_token + refresh_token）")
	}
	if session == nil || strings.TrimSpace(session.AccessToken) == "" {
		return nil, errors.New("sub2api redeem: 缺少有效登录会话令牌，请先测试登录或更新凭据")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Accept-Language", "zh-CN,zh;q=0.9").
		SetHeader("X-User-UI-Request", "1").
		SetHeader("Origin", site).
		SetHeader("Referer", site+"/redeem").
		SetHeader("Authorization", "Bearer "+strings.TrimSpace(session.AccessToken)).
		SetBody(map[string]string{"code": code}).
		Post(site + "/api/v1/redeem")
	if err != nil {
		return nil, fmt.Errorf("sub2api redeem http: %w", err)
	}
	if resp.IsError() {
		httpErr := connector.HTTPStatusError(resp.StatusCode(), resp.Body())
		if resp.StatusCode() == http.StatusForbidden && isPersonalAPIKeyWriteDenied(resp.Body()) {
			return nil, fmt.Errorf("上游禁止使用 Personal API Key（个人只读令牌）执行在线兑换；请编辑渠道改用「账密登录」，或在免登录模式中改填网页登录 JWT（access_token + refresh_token）（%w）", httpErr)
		}
		return nil, fmt.Errorf("sub2api redeem: %w", httpErr)
	}
	var wrapped struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Detail  string          `json:"detail"`
		Reason  string          `json:"reason"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(resp.Body(), &wrapped); err != nil {
		return nil, fmt.Errorf("兑换结果未确认，请先核对上游兑换记录和余额，勿重复提交：%w", err)
	}
	if wrapped.Code == nil {
		return nil, errors.New("兑换结果未确认：上游缺少业务状态，请先核对上游兑换记录和余额，勿重复提交")
	}
	if *wrapped.Code != 0 {
		errMsg := strings.TrimSpace(wrapped.Detail)
		if errMsg == "" {
			errMsg = strings.TrimSpace(wrapped.Message)
		}
		if errMsg == "" {
			errMsg = strings.TrimSpace(wrapped.Reason)
		}
		if errMsg == "" {
			errMsg = fmt.Sprintf("code %d", *wrapped.Code)
		}
		return nil, fmt.Errorf("sub2api redeem: %s", errMsg)
	}

	var raw struct {
		Message                string   `json:"message"`
		Type                   string   `json:"type"`
		Value                  *float64 `json:"value"`
		NewBalance             *float64 `json:"new_balance"`
		NewBonusBalance        *float64 `json:"new_bonus_balance"`
		NewSubsiteBonusBalance *float64 `json:"new_subsite_bonus_balance"`
		NewConcurrency         *int     `json:"new_concurrency"`
		GroupName              *string  `json:"group_name"`
		ValidityDays           *int     `json:"validity_days"`
		Group                  *struct {
			Name string `json:"name"`
		} `json:"group"`
	}
	if err := json.Unmarshal(wrapped.Data, &raw); err != nil {
		return nil, fmt.Errorf("兑换结果未确认，请先核对上游兑换记录和余额，勿重复提交：%w", err)
	}
	if strings.TrimSpace(raw.Type) == "" && raw.Value == nil && raw.NewBalance == nil && raw.NewBonusBalance == nil && raw.NewSubsiteBonusBalance == nil && raw.NewConcurrency == nil && raw.GroupName == nil && raw.Group == nil {
		return nil, errors.New("兑换结果未确认：上游缺少兑换回执，请先核对上游兑换记录和余额，勿重复提交")
	}

	res := &connector.RedeemResult{
		Message:        strings.TrimSpace(raw.Message),
		Type:           strings.TrimSpace(raw.Type),
		NewBalance:     raw.NewBalance,
		NewConcurrency: raw.NewConcurrency,
		GroupName:      raw.GroupName,
		ValidityDays:   raw.ValidityDays,
	}
	if raw.Value != nil {
		res.Value = *raw.Value
	}
	if res.GroupName == nil && raw.Group != nil && raw.Group.Name != "" {
		name := raw.Group.Name
		res.GroupName = &name
	}
	if res.Type == "" {
		if raw.Group != nil && raw.ValidityDays != nil {
			res.Type = "subscription"
		} else if raw.NewConcurrency != nil {
			res.Type = "concurrency"
		} else if raw.NewBonusBalance != nil || raw.NewSubsiteBonusBalance != nil {
			res.Type = "bonus"
		} else {
			res.Type = "balance"
		}
	}
	if res.Message == "" {
		if res.Type == "bonus" || res.Type == "subsite_bonus" {
			res.Message = "赠金兑换成功"
		} else {
			res.Message = "兑换成功"
		}
	}
	if res.Type == "balance" || res.Type == "bonus" || res.Type == "subsite_bonus" {
		multiplier := c.rechargeMultiplier(ctx, ch, session)
		res.Value = connector.ApplyRechargeMultiplier(res.Value, multiplier, ch.RechargeMultiplierMode)
		if res.NewBalance != nil {
			balance := connector.ApplyRechargeMultiplier(*res.NewBalance, multiplier, ch.RechargeMultiplierMode)
			res.NewBalance = &balance
		}
	}
	return res, nil
}

func isPersonalAPIKeyWriteDenied(body []byte) bool {
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "personal api key") &&
		(strings.Contains(lower, "write") || strings.Contains(lower, "does not permit") || strings.Contains(lower, "read-only") || strings.Contains(lower, "readonly"))
}

func (c *Client) GetRechargeInfo(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.RechargeInfo, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/payment/checkout-info", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api checkout info: %w", err)
	}
	var raw struct {
		Methods           map[string]sub2MethodLimit `json:"methods"`
		GlobalMin         float64                    `json:"global_min"`
		GlobalMax         float64                    `json:"global_max"`
		HelpText          string                     `json:"help_text"`
		HelpImageURL      string                     `json:"help_image_url"`
		AlipayForceQRCode bool                       `json:"alipay_force_qrcode"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api checkout info decode: %w", err)
	}
	methods := make([]connector.RechargeMethod, 0, 2)
	addMethod := func(visibleType, name string) {
		best, ok := pickVisibleMethodLimit(raw.Methods, visibleType)
		if !ok || (best.Available != nil && !*best.Available) {
			return
		}
		methods = append(methods, connector.RechargeMethod{
			Type:      visibleType,
			Name:      name,
			MinAmount: best.SingleMin,
			MaxAmount: best.SingleMax,
		})
	}
	addMethod("alipay", "支付宝")
	addMethod("wxpay", "微信支付")
	if len(methods) == 0 {
		return nil, errors.New("上游未配置可用的支付宝/微信支付方式")
	}
	return &connector.RechargeInfo{
		AmountLabel:       "充值金额",
		AmountStep:        0.01,
		MinAmount:         raw.GlobalMin,
		MaxAmount:         raw.GlobalMax,
		PresetAmounts:     []float64{},
		HelpText:          raw.HelpText,
		HelpImageURL:      raw.HelpImageURL,
		AlipayForceQRCode: raw.AlipayForceQRCode,
		Methods:           methods,
	}, nil
}

func (c *Client) GetRechargeLedger(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.RechargeLedgerResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	if body, err := c.getJSON(ctx, site+"/api/v1/auth/me", session); err == nil {
		var me struct {
			TotalRecharged float64 `json:"total_recharged"`
		}
		if err := json.Unmarshal(body, &me); err != nil {
			return nil, fmt.Errorf("sub2api me recharge total decode: %w", err)
		}
		if me.TotalRecharged > 0 {
			return c.normalizeRechargeLedger(ctx, ch, session, &connector.RechargeLedgerResult{
				TotalCompletedAmount: me.TotalRecharged,
				ObservedItems:        1,
				Source:               "user_profile_total",
				Complete:             true,
				SampledAt:            time.Now(),
			}), nil
		}
	}
	if body, err := c.getJSON(ctx, site+"/api/v1/redeem/history", session); err == nil {
		var history []sub2RedeemHistoryItem
		if err := json.Unmarshal(body, &history); err != nil {
			return nil, fmt.Errorf("sub2api redeem history decode: %w", err)
		}
		out := &connector.RechargeLedgerResult{
			ObservedItems: len(history),
			Source:        "redeem_history",
			Complete:      len(history) < 25,
			SampledAt:     time.Now(),
		}
		for _, item := range history {
			codeType := strings.ToLower(strings.TrimSpace(item.Type))
			if (codeType != "balance" && codeType != "admin_balance") || item.Value <= 0 {
				continue
			}
			out.TotalCompletedAmount += item.Value
			out.CompletedOrders++
			updateRechargeLedgerBounds(out, firstSub2Time(item.UsedAt, item.CreatedAt))
		}
		if out.CompletedOrders > 0 {
			return c.normalizeRechargeLedger(ctx, ch, session, out), nil
		}
	}

	const pageSize = 100
	const maxPages = 200
	out := &connector.RechargeLedgerResult{Source: "payment_orders", Complete: true, SampledAt: time.Now()}
	reachedEOF := false

	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		body, err := c.getJSON(ctx, site+"/api/v1/payment/orders/my?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api payment orders: %w", err)
		}
		var raw sub2OrderListPage
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api payment orders decode: %w", err)
		}
		if len(raw.Items) == 0 {
			reachedEOF = true
			break
		}
		out.ObservedItems += len(raw.Items)
		for _, order := range raw.Items {
			if !order.completedBalanceOrder() {
				continue
			}
			amount := order.Amount
			if amount <= 0 {
				amount = order.PayAmount
			}
			if amount <= 0 {
				continue
			}
			out.TotalCompletedAmount += amount
			out.CompletedOrders++
			updateRechargeLedgerBounds(out, firstSub2Time(order.CompletedAt, order.PaidAt, order.CreatedAt))
		}
		if raw.Total > 0 {
			if page*pageSize >= raw.Total {
				reachedEOF = true
				break
			}
		} else if len(raw.Items) < pageSize {
			reachedEOF = true
			break
		}
	}
	if !reachedEOF {
		out.Complete = false
	}
	return c.normalizeRechargeLedger(ctx, ch, session, out), nil
}

func (c *Client) normalizeRechargeLedger(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, out *connector.RechargeLedgerResult) *connector.RechargeLedgerResult {
	if out == nil {
		return nil
	}
	out.TotalCompletedAmount = connector.ApplyRechargeMultiplier(out.TotalCompletedAmount, c.rechargeMultiplier(ctx, ch, session), ch.RechargeMultiplierMode)
	return out
}

func (c *Client) GetSubscriptionInfo(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.SubscriptionInfo, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/payment/checkout-info", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api checkout info: %w", err)
	}
	var raw struct {
		Methods map[string]sub2MethodLimit     `json:"methods"`
		Plans   []sub2SubscriptionCheckoutPlan `json:"plans"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api checkout info decode: %w", err)
	}

	methods := make([]connector.SubscriptionMethod, 0, 2)
	availableTypes := map[string]bool{}
	addMethod := func(visibleType, name string) {
		best, ok := pickVisibleMethodLimit(raw.Methods, visibleType)
		if !ok || (best.Available != nil && !*best.Available) {
			return
		}
		availableTypes[visibleType] = true
		methods = append(methods, connector.SubscriptionMethod{
			Type: visibleType,
			Name: name,
		})
	}
	addMethod("alipay", "支付宝")
	addMethod("wxpay", "微信支付")

	plans := make([]connector.SubscriptionPlan, 0, len(raw.Plans))
	for _, plan := range raw.Plans {
		if plan.ID <= 0 {
			continue
		}
		paymentMethods := make([]string, 0, len(methods))
		for _, method := range methods {
			if availableTypes[method.Type] {
				paymentMethods = append(paymentMethods, method.Type)
			}
		}
		plans = append(plans, connector.SubscriptionPlan{
			ID:              strconv.FormatInt(plan.ID, 10),
			Name:            strings.TrimSpace(plan.Name),
			Description:     strings.TrimSpace(plan.Description),
			Price:           plan.Price,
			Currency:        "CNY",
			Validity:        formatSub2SubscriptionValidity(plan.ValidityDays, plan.ValidityUnit),
			GroupName:       strings.TrimSpace(plan.GroupName),
			DailyLimitUSD:   plan.DailyLimitUSD,
			WeeklyLimitUSD:  plan.WeeklyLimitUSD,
			MonthlyLimitUSD: plan.MonthlyLimitUSD,
			Features:        safeStringSlice(plan.Features),
			PaymentMethods:  paymentMethods,
		})
	}
	return &connector.SubscriptionInfo{Plans: plans, Methods: methods}, nil
}

func (c *Client) CreateRecharge(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.RechargeRequest) (*connector.RechargeLaunch, error) {
	if err := requireSub2AccountSession(session, "create recharge"); err != nil {
		return nil, err
	}
	if req.PaymentMethod != "alipay" && req.PaymentMethod != "wxpay" {
		return nil, errors.New("sub2api 仅支持 alipay 或 wxpay")
	}
	if req.Amount <= 0 {
		return nil, errors.New("充值金额必须大于 0")
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(map[string]any{
			"amount":         round2(req.Amount),
			"payment_type":   req.PaymentMethod,
			"order_type":     "balance",
			"is_mobile":      req.IsMobile,
			"payment_source": "hosted_redirect",
		}).
		Post(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/payment/orders")
	if err != nil {
		return nil, fmt.Errorf("sub2api create recharge http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api create recharge: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	raw, err := decodeSub2OrderPaymentResult(resp.Body(), "sub2api create recharge")
	if err != nil {
		return nil, err
	}
	return raw.toLaunch(req.IsMobile)
}

func (c *Client) CreateSubscription(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.SubscriptionRequest) (*connector.SubscriptionLaunch, error) {
	if err := requireSub2AccountSession(session, "create subscription"); err != nil {
		return nil, err
	}
	planID, err := strconv.ParseInt(strings.TrimSpace(req.PlanID), 10, 64)
	if err != nil || planID <= 0 {
		return nil, errors.New("sub2api 订阅套餐 ID 无效")
	}
	method := strings.TrimSpace(req.PaymentMethod)
	if method != "alipay" && method != "wxpay" {
		return nil, errors.New("sub2api 订阅仅支持 alipay 或 wxpay")
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(map[string]any{
			"payment_type":   method,
			"order_type":     "subscription",
			"plan_id":        planID,
			"is_mobile":      req.IsMobile,
			"payment_source": "hosted_redirect",
		}).
		Post(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/payment/orders")
	if err != nil {
		return nil, fmt.Errorf("sub2api create subscription http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api create subscription: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	raw, err := decodeSub2OrderPaymentResult(resp.Body(), "sub2api create subscription")
	if err != nil {
		return nil, err
	}
	return raw.toLaunch(req.IsMobile)
}

func (c *Client) GetSubscriptionUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.SubscriptionUsageInfo, error) {
	if isSub2APIKeyOnly(session) {
		return &connector.SubscriptionUsageInfo{Items: []connector.SubscriptionUsage{}}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/subscriptions/progress", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api subscription progress: %w", err)
	}
	var raw []sub2SubscriptionProgressItem
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api subscription progress decode: %w", err)
	}
	items := make([]connector.SubscriptionUsage, 0, len(raw))
	for _, item := range raw {
		usage := item.toConnector()
		if usage.ID <= 0 {
			continue
		}
		items = append(items, usage)
	}
	return &connector.SubscriptionUsageInfo{Items: items}, nil
}

func (c *Client) ListAPIKeys(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	page, pageSize := normalizeAPIKeyPage(query.Page, query.PageSize)
	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("sort_by", "created_at")
	params.Set("sort_order", "desc")
	if search := strings.TrimSpace(query.Search); search != "" {
		params.Set("search", search)
	}
	if status := strings.TrimSpace(query.Status); status != "" {
		params.Set("status", status)
	}
	if groupID := strings.TrimSpace(query.GroupID); groupID != "" {
		params.Set("group_id", groupID)
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/keys?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("sub2api api keys: %w", err)
	}
	var raw struct {
		Items    []sub2APIKey `json:"items"`
		Total    int64        `json:"total"`
		Page     int          `json:"page"`
		PageSize int          `json:"page_size"`
		Pages    int          `json:"pages"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api api keys decode: %w", err)
	}
	groups, _ := c.sub2APIGroupMap(ctx, ch, session)
	items := make([]connector.APIKey, 0, len(raw.Items))
	for _, item := range raw.Items {
		key := item.toConnector()
		if key.GroupID != nil {
			if g, ok := groups[*key.GroupID]; ok {
				key.GroupName = g.Name
				key.GroupDescription = g.Description
				key.GroupRatio = g.Ratio
				key.GroupRateVerified = g.RateVerified
				key.GroupMaxRatio = g.MaxRatio
			}
		}
		items = append(items, key)
	}
	if raw.Page <= 0 {
		raw.Page = page
	}
	if raw.PageSize <= 0 {
		raw.PageSize = pageSize
	}
	if raw.Pages <= 0 {
		raw.Pages = pagesFromTotal(raw.Total, raw.PageSize)
	}
	return &connector.APIKeyPage{
		Items:    items,
		Total:    raw.Total,
		Page:     raw.Page,
		PageSize: raw.PageSize,
		Pages:    raw.Pages,
	}, nil
}

func (c *Client) ListAPIKeyGroups(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	groups, err := c.sub2APIGroupMap(ctx, ch, session)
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
	if err := requireSub2AccountSession(session, "create api key"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("密钥名称不能为空")
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(buildSub2CreateAPIKey(req)).
		Post(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys")
	if err != nil {
		return nil, fmt.Errorf("sub2api create api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api create api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	data, err := decodeSub2WriteData(resp.Body(), "sub2api create api key")
	if err != nil {
		return nil, err
	}
	var raw sub2APIKey
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("sub2api create api key data: %w", err)
	}
	out := raw.toConnector()
	return &out, nil
}

func (c *Client) UpdateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	if err := requireSub2AccountSession(session, "update api key"); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, errors.New("密钥 ID 无效")
	}
	body, err := buildSub2UpdateAPIKey(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(body).
		Put(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys/" + strconv.FormatInt(id, 10))
	if err != nil {
		return nil, fmt.Errorf("sub2api update api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api update api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	data, err := decodeSub2WriteData(resp.Body(), "sub2api update api key")
	if err != nil {
		return nil, err
	}
	var raw sub2APIKey
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("sub2api update api key data: %w", err)
	}
	out := raw.toConnector()
	return &out, nil
}

func (c *Client) DeleteAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) error {
	if err := requireSub2AccountSession(session, "delete api key"); err != nil {
		return err
	}
	if id <= 0 {
		return errors.New("密钥 ID 无效")
	}
	url := strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys/" + strconv.FormatInt(id, 10)
	doDelete := func() (*resty.Response, error) {
		return c.http.R().
			SetContext(ctx).
			SetHeader("Authorization", "Bearer "+session.AccessToken).
			Delete(url)
	}
	resp, err := doDelete()
	if err != nil {
		return fmt.Errorf("sub2api delete api key http: %w", err)
	}
	if !resp.IsError() {
		return decodeSub2Write(resp.Body(), "sub2api delete api key")
	}
	lowerBody := strings.ToLower(string(resp.Body()))
	// Some Sub2API deployments refuse to delete/update a key whose group_id no
	// longer resolves (orphan key: the upstream group was deleted). The user
	// endpoint then returns 404 "group not found" even though the key still
	// exists. Unbind the dead group through the admin endpoint and retry once.
	// This is NOT idempotent success: swallowing the error would leave the key
	// alive upstream while the UI reports it deleted.
	if resp.StatusCode() == http.StatusNotFound && (strings.Contains(lowerBody, "group not found") || strings.Contains(lowerBody, "分组不存在")) {
		if uErr := c.adminUpdateAPIKeyGroup(ctx, ch, session, id, 0); uErr != nil {
			if strings.Contains(strings.ToLower(uErr.Error()), "admin access required") || strings.Contains(uErr.Error(), "403") {
				return errors.New("上游站点拒绝操作：该失效密钥所属分组已删除（GROUP_NOT_FOUND），且 OPS 登录账号在上游不是管理员，无法自动解绑后删除；请由上游管理员在后台清理该密钥")
			}
			return fmt.Errorf("sub2api delete api key: %s (自动解绑失效分组失败: %w)", strings.TrimSpace(string(resp.Body())), uErr)
		}
		resp2, err2 := doDelete()
		if err2 != nil {
			return fmt.Errorf("sub2api delete api key after unbind http: %w", err2)
		}
		if !resp2.IsError() {
			return decodeSub2Write(resp2.Body(), "sub2api delete api key")
		}
		return fmt.Errorf("sub2api delete api key after unbind: %w", connector.HTTPStatusError(resp2.StatusCode(), resp2.Body()))
	}
	// A missing API key itself is idempotent: there is nothing left to delete.
	if resp.StatusCode() == http.StatusNotFound && (strings.Contains(lowerBody, "api key not found") || strings.Contains(lowerBody, "key not found") || strings.Contains(lowerBody, "密钥不存在")) {
		return nil
	}
	return fmt.Errorf("sub2api delete api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
}

func (c *Client) adminUpdateAPIKeyGroup(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id, groupID int64) error {
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(map[string]any{"group_id": groupID}).
		Put(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/admin/api-keys/" + strconv.FormatInt(id, 10))
	if err != nil {
		return fmt.Errorf("sub2api admin update api key group http: %w", err)
	}
	if resp.IsError() {
		return fmt.Errorf("sub2api admin update api key group: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	return decodeSub2Write(resp.Body(), "sub2api admin update api key group")
}

func (c *Client) RevealAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) (string, error) {
	if id <= 0 {
		return "", errors.New("密钥 ID 无效")
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/keys/"+strconv.FormatInt(id, 10), session)
	if err != nil {
		return "", fmt.Errorf("sub2api reveal api key: %w", err)
	}
	var raw sub2APIKey
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("sub2api reveal api key data: %w", err)
	}
	if strings.TrimSpace(raw.Key) == "" {
		return "", errors.New("sub2api 未返回完整密钥")
	}
	return raw.Key, nil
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

type sub2MethodLimit struct {
	PaymentType string  `json:"payment_type"`
	Currency    string  `json:"currency"`
	FeeRate     float64 `json:"fee_rate"`
	DailyLimit  float64 `json:"daily_limit"`
	SingleMin   float64 `json:"single_min"`
	SingleMax   float64 `json:"single_max"`
	Available   *bool   `json:"available"`
}

type sub2SubscriptionCheckoutPlan struct {
	ID              int64    `json:"id"`
	GroupID         int64    `json:"group_id"`
	GroupName       string   `json:"group_name"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Price           float64  `json:"price"`
	OriginalPrice   *float64 `json:"original_price"`
	DailyLimitUSD   *float64 `json:"daily_limit_usd"`
	WeeklyLimitUSD  *float64 `json:"weekly_limit_usd"`
	MonthlyLimitUSD *float64 `json:"monthly_limit_usd"`
	ValidityDays    int      `json:"validity_days"`
	ValidityUnit    string   `json:"validity_unit"`
	Features        []string `json:"features"`
}

type sub2OrderPaymentResult struct {
	PayURL       string          `json:"pay_url"`
	QRCode       string          `json:"qr_code"`
	ExpiresAt    string          `json:"expires_at"`
	ResultType   string          `json:"result_type"`
	PaymentMode  string          `json:"payment_mode"`
	PaymentEnv   string          `json:"payment_env"`
	ClientSecret string          `json:"client_secret"`
	IntentID     string          `json:"intent_id"`
	OAuth        json.RawMessage `json:"oauth"`
	JSAPI        json.RawMessage `json:"jsapi"`
	JSAPIPayload json.RawMessage `json:"jsapi_payload"`
}

type sub2OrderListPage struct {
	Items []sub2PaymentOrder `json:"items"`
	Total int                `json:"total"`
}

type sub2PaymentOrder struct {
	Status      string  `json:"status"`
	OrderType   string  `json:"order_type"`
	Amount      float64 `json:"amount"`
	PayAmount   float64 `json:"pay_amount"`
	CreatedAt   string  `json:"created_at"`
	PaidAt      string  `json:"paid_at"`
	CompletedAt string  `json:"completed_at"`
}

type sub2RedeemHistoryItem struct {
	ID        int64   `json:"id"`
	Type      string  `json:"type"`
	Value     float64 `json:"value"`
	Status    string  `json:"status"`
	UsedAt    string  `json:"used_at"`
	CreatedAt string  `json:"created_at"`
}

func firstSub2Time(values ...string) time.Time {
	for _, value := range values {
		if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value)); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func updateRechargeLedgerBounds(out *connector.RechargeLedgerResult, occurredAt time.Time) {
	if out == nil || occurredAt.IsZero() {
		return
	}
	if out.FirstOccurredAt == nil || occurredAt.Before(*out.FirstOccurredAt) {
		first := occurredAt
		out.FirstOccurredAt = &first
	}
	if out.LastOccurredAt == nil || occurredAt.After(*out.LastOccurredAt) {
		last := occurredAt
		out.LastOccurredAt = &last
	}
}

func (o sub2PaymentOrder) completedBalanceOrder() bool {
	status := strings.ToUpper(strings.TrimSpace(o.Status))
	orderType := strings.ToLower(strings.TrimSpace(o.OrderType))
	return status == "COMPLETED" && orderType == "balance"
}

type sub2SubscriptionProgressItem struct {
	Subscription sub2UserSubscription   `json:"subscription"`
	Progress     sub2Progress           `json:"progress"`
	ID           int64                  `json:"id"`
	GroupID      int64                  `json:"group_id"`
	Status       string                 `json:"status"`
	StartsAt     *time.Time             `json:"starts_at"`
	ExpiresAt    *time.Time             `json:"expires_at"`
	DailyStart   *time.Time             `json:"daily_window_start"`
	WeeklyStart  *time.Time             `json:"weekly_window_start"`
	MonthlyStart *time.Time             `json:"monthly_window_start"`
	DailyUsage   float64                `json:"daily_usage_usd"`
	WeeklyUsage  float64                `json:"weekly_usage_usd"`
	MonthlyUsage float64                `json:"monthly_usage_usd"`
	Group        *sub2SubscriptionGroup `json:"group"`
}

type sub2UserSubscription struct {
	ID              int64                  `json:"id"`
	GroupID         int64                  `json:"group_id"`
	Status          string                 `json:"status"`
	StartsAt        *time.Time             `json:"starts_at"`
	ExpiresAt       *time.Time             `json:"expires_at"`
	DailyStart      *time.Time             `json:"daily_window_start"`
	WeeklyStart     *time.Time             `json:"weekly_window_start"`
	MonthlyStart    *time.Time             `json:"monthly_window_start"`
	DailyUsageUSD   float64                `json:"daily_usage_usd"`
	WeeklyUsageUSD  float64                `json:"weekly_usage_usd"`
	MonthlyUsageUSD float64                `json:"monthly_usage_usd"`
	Group           *sub2SubscriptionGroup `json:"group"`
}

type sub2SubscriptionGroup struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	DailyLimitUSD   float64 `json:"daily_limit_usd"`
	WeeklyLimitUSD  float64 `json:"weekly_limit_usd"`
	MonthlyLimitUSD float64 `json:"monthly_limit_usd"`
}

type sub2Progress struct {
	ID            int64            `json:"id"`
	GroupName     string           `json:"group_name"`
	ExpiresAt     *time.Time       `json:"expires_at"`
	ExpiresInDays int              `json:"expires_in_days"`
	Daily         *sub2UsageWindow `json:"daily"`
	Weekly        *sub2UsageWindow `json:"weekly"`
	Monthly       *sub2UsageWindow `json:"monthly"`
}

type sub2UsageWindow struct {
	LimitUSD        float64    `json:"limit_usd"`
	UsedUSD         float64    `json:"used_usd"`
	RemainingUSD    float64    `json:"remaining_usd"`
	Percentage      float64    `json:"percentage"`
	WindowStart     *time.Time `json:"window_start"`
	ResetsAt        *time.Time `json:"resets_at"`
	ResetsInSeconds int64      `json:"resets_in_seconds"`
}

func pickVisibleMethodLimit(methods map[string]sub2MethodLimit, visibleType string) (sub2MethodLimit, bool) {
	var first sub2MethodLimit
	found := false
	for _, key := range []string{visibleType, visibleType + "_direct"} {
		v, ok := methods[key]
		if !ok {
			continue
		}
		if !found {
			first = v
			found = true
		}
		if v.Available == nil || *v.Available {
			return v, true
		}
	}
	return first, found
}

func decodeSub2OrderPaymentResult(body []byte, prefix string) (*sub2OrderPaymentResult, error) {
	data, err := decodeSub2WriteData(body, prefix)
	if err != nil {
		return nil, err
	}
	var raw sub2OrderPaymentResult
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s data: %w", prefix, err)
	}
	if raw.ResultType == "oauth_required" || raw.ResultType == "jsapi_ready" || strings.TrimSpace(raw.ClientSecret) != "" || hasJSONValue(raw.OAuth) || hasJSONValue(raw.JSAPI) || hasJSONValue(raw.JSAPIPayload) {
		return nil, errors.New("当前支付方式需要复杂支付流程，暂不支持")
	}
	return &raw, nil
}

func (r sub2OrderPaymentResult) toLaunch(isMobile bool) (*connector.RechargeLaunch, error) {
	var expiresAt *time.Time
	if r.ExpiresAt != "" {
		if parsed, err := time.Parse(time.RFC3339, r.ExpiresAt); err == nil {
			expiresAt = &parsed
		}
	}
	payURL := strings.TrimSpace(r.PayURL)
	qrCode := strings.TrimSpace(r.QRCode)
	switch strings.ToLower(strings.TrimSpace(r.PaymentMode)) {
	case "redirect", "popup":
		if payURL != "" {
			return &connector.RechargeLaunch{
				Mode:      "redirect",
				PayURL:    payURL,
				ExpiresAt: expiresAt,
			}, nil
		}
	case "qrcode", "native":
		if qrCode != "" {
			return &connector.RechargeLaunch{
				Mode:      "qrcode",
				QRCode:    qrCode,
				ExpiresAt: expiresAt,
			}, nil
		}
	}
	if qrCode != "" && !isMobile {
		return &connector.RechargeLaunch{
			Mode:      "qrcode",
			QRCode:    qrCode,
			ExpiresAt: expiresAt,
		}, nil
	}
	if payURL != "" {
		return &connector.RechargeLaunch{
			Mode:      "redirect",
			PayURL:    payURL,
			ExpiresAt: expiresAt,
		}, nil
	}
	if qrCode != "" {
		return &connector.RechargeLaunch{
			Mode:      "qrcode",
			QRCode:    qrCode,
			ExpiresAt: expiresAt,
		}, nil
	}
	return nil, errors.New("sub2api 未返回可用的支付二维码或跳转地址")
}

func (p sub2SubscriptionProgressItem) toConnector() connector.SubscriptionUsage {
	if p.Subscription.ID == 0 && p.ID > 0 {
		return p.directSubscriptionToConnector()
	}
	sub := p.Subscription
	progress := p.Progress
	groupID := sub.GroupID
	if groupID == 0 && sub.Group != nil {
		groupID = sub.Group.ID
	}
	groupName := strings.TrimSpace(progress.GroupName)
	if groupName == "" && sub.Group != nil {
		groupName = strings.TrimSpace(sub.Group.Name)
	}
	expiresAt := progress.ExpiresAt
	if expiresAt == nil {
		expiresAt = sub.ExpiresAt
	}
	daily := sub2WindowToConnector(progress.Daily)
	weekly := sub2WindowToConnector(progress.Weekly)
	monthly := sub2WindowToConnector(progress.Monthly)
	if sub.Group != nil {
		if daily == nil {
			daily = directSubscriptionWindow(sub.Group.DailyLimitUSD, sub.DailyUsageUSD, sub.DailyStart, nil)
		}
		if weekly == nil {
			weekly = directSubscriptionWindow(sub.Group.WeeklyLimitUSD, sub.WeeklyUsageUSD, sub.WeeklyStart, nil)
		}
		if monthly == nil {
			monthly = directSubscriptionWindow(sub.Group.MonthlyLimitUSD, sub.MonthlyUsageUSD, sub.MonthlyStart, nil)
		}
	}
	return connector.SubscriptionUsage{
		ID:            firstPositiveInt64(progress.ID, sub.ID),
		GroupID:       groupID,
		GroupName:     groupName,
		Status:        strings.TrimSpace(sub.Status),
		StartsAt:      sub.StartsAt,
		ExpiresAt:     expiresAt,
		ExpiresInDays: progress.ExpiresInDays,
		Daily:         daily,
		Weekly:        weekly,
		Monthly:       monthly,
	}
}

func (p sub2SubscriptionProgressItem) directSubscriptionToConnector() connector.SubscriptionUsage {
	groupID := p.GroupID
	groupName := ""
	if p.Group != nil {
		if groupID == 0 {
			groupID = p.Group.ID
		}
		groupName = strings.TrimSpace(p.Group.Name)
	}
	var daily, weekly, monthly *connector.SubscriptionUsageWindow
	if p.Group != nil {
		daily = directSubscriptionWindow(p.Group.DailyLimitUSD, p.DailyUsage, p.DailyStart, nil)
		weekly = directSubscriptionWindow(p.Group.WeeklyLimitUSD, p.WeeklyUsage, p.WeeklyStart, nil)
		monthly = directSubscriptionWindow(p.Group.MonthlyLimitUSD, p.MonthlyUsage, p.MonthlyStart, nil)
	}
	return connector.SubscriptionUsage{
		ID:        p.ID,
		GroupID:   groupID,
		GroupName: groupName,
		Status:    strings.TrimSpace(p.Status),
		StartsAt:  p.StartsAt,
		ExpiresAt: p.ExpiresAt,
		Daily:     daily,
		Weekly:    weekly,
		Monthly:   monthly,
	}
}

func directSubscriptionWindow(limit, used float64, windowStart, resetsAt *time.Time) *connector.SubscriptionUsageWindow {
	if limit <= 0 {
		return nil
	}
	if used < 0 {
		used = 0
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	usedPct := 0.0
	if limit > 0 {
		usedPct = used / limit * 100
	}
	if usedPct < 0 {
		usedPct = 0
	}
	if usedPct > 100 {
		usedPct = 100
	}
	return &connector.SubscriptionUsageWindow{
		LimitUSD:         limit,
		UsedUSD:          used,
		RemainingUSD:     remaining,
		RemainingPercent: 100 - usedPct,
		UsedPercent:      usedPct,
		WindowStart:      windowStart,
		ResetsAt:         resetsAt,
	}
}

func sub2WindowToConnector(w *sub2UsageWindow) *connector.SubscriptionUsageWindow {
	if w == nil || w.LimitUSD <= 0 {
		return nil
	}
	remaining := w.RemainingUSD
	if remaining < 0 {
		remaining = 0
	}
	usedPct := w.Percentage
	if usedPct < 0 {
		usedPct = 0
	}
	if usedPct > 100 {
		usedPct = 100
	}
	remainingPct := 100 - usedPct
	if remainingPct < 0 {
		remainingPct = 0
	}
	if remainingPct > 100 {
		remainingPct = 100
	}
	return &connector.SubscriptionUsageWindow{
		LimitUSD:         w.LimitUSD,
		UsedUSD:          w.UsedUSD,
		RemainingUSD:     remaining,
		RemainingPercent: remainingPct,
		UsedPercent:      usedPct,
		WindowStart:      w.WindowStart,
		ResetsAt:         w.ResetsAt,
		ResetsInSeconds:  w.ResetsInSeconds,
	}
}

func firstPositiveInt64(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func hasJSONValue(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null" && s != "{}"
}

func formatSub2SubscriptionValidity(days int, unit string) string {
	unit = strings.TrimSpace(unit)
	if days <= 0 {
		return unit
	}
	if unit == "" || unit == "day" || unit == "days" {
		return fmt.Sprintf("%d 天", days)
	}
	return fmt.Sprintf("%d %s", days, unit)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

type sub2APIKey struct {
	GroupFallbackEnabled bool    `json:"group_fallback_enabled,omitempty"`
	FallbackGroupIDs     []int64 `json:"fallback_group_ids,omitempty"`
	ID                   int64   `json:"id"`
	Key                  string  `json:"key"`
	KeyMasked            string  `json:"key_masked"`
	KeyPrefix            string  `json:"key_prefix"`
	HasSealedSecret      bool    `json:"has_sealed_secret"`
	Name                 string  `json:"name"`
	GroupID              *int64  `json:"group_id"`
	Group                *struct {
		ID             int64   `json:"id"`
		Name           string  `json:"name"`
		Description    string  `json:"description"`
		RateMultiplier float64 `json:"rate_multiplier"`
	} `json:"group"`
	Status      string     `json:"status"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   *time.Time `json:"created_at"`
	UpdatedAt   *time.Time `json:"updated_at"`
	RateLimit5h float64    `json:"rate_limit_5h"`
	RateLimit1d float64    `json:"rate_limit_1d"`
	RateLimit7d float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
}

func (k sub2APIKey) toConnector() connector.APIKey {
	out := connector.APIKey{
		GroupFallbackEnabled: k.GroupFallbackEnabled, FallbackGroupIDs: k.FallbackGroupIDs,
		ID:          k.ID,
		Key:         k.Key,
		KeyMasked:   strings.TrimSpace(k.KeyMasked),
		KeyPrefix:   strings.TrimSpace(k.KeyPrefix),
		Name:        k.Name,
		Status:      normalizeSub2APIKeyStatus(k.Status),
		GroupID:     k.GroupID,
		Quota:       k.Quota,
		QuotaUsed:   k.QuotaUsed,
		ExpiresAt:   k.ExpiresAt,
		CreatedAt:   k.CreatedAt,
		UpdatedAt:   k.UpdatedAt,
		LastUsedAt:  k.LastUsedAt,
		IPWhitelist: safeStringSlice(k.IPWhitelist),
		IPBlacklist: safeStringSlice(k.IPBlacklist),
		RateLimit5h: k.RateLimit5h,
		RateLimit1d: k.RateLimit1d,
		RateLimit7d: k.RateLimit7d,
		Usage5h:     k.Usage5h,
		Usage1d:     k.Usage1d,
		Usage7d:     k.Usage7d,
	}
	if k.Group != nil {
		id := k.Group.ID
		if out.GroupID == nil {
			out.GroupID = &id
		}
		out.GroupName = k.Group.Name
		out.GroupDescription = k.Group.Description
		out.GroupRatio = k.Group.RateMultiplier
	}
	return out
}

func buildSub2CreateAPIKey(req connector.APIKeyCreateRequest) map[string]any {
	body := map[string]any{
		"name":         strings.TrimSpace(req.Name),
		"ip_whitelist": safeStringSlice(req.IPWhitelist),
		"ip_blacklist": safeStringSlice(req.IPBlacklist),
	}
	if req.GroupID != nil {
		body["group_id"] = *req.GroupID
	}
	if strings.TrimSpace(req.CustomKey) != "" {
		body["custom_key"] = strings.TrimSpace(req.CustomKey)
	}
	if req.Quota != nil {
		body["quota"] = *req.Quota
	}
	if req.ExpiresInDays != nil {
		body["expires_in_days"] = *req.ExpiresInDays
	}
	if req.RateLimit5h != nil {
		body["rate_limit_5h"] = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		body["rate_limit_1d"] = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		body["rate_limit_7d"] = *req.RateLimit7d
	}
	return body
}

func buildSub2UpdateAPIKey(req connector.APIKeyUpdateRequest) (map[string]any, error) {
	body := map[string]any{}
	if req.IPWhitelist != nil {
		body["ip_whitelist"] = safeStringSlice(req.IPWhitelist)
	}
	if req.IPBlacklist != nil {
		body["ip_blacklist"] = safeStringSlice(req.IPBlacklist)
	}
	if req.Name != nil {
		body["name"] = strings.TrimSpace(*req.Name)
	}
	if req.GroupID != nil {
		body["group_id"] = *req.GroupID
	}
	if req.Status != nil {
		status := normalizeSub2APIKeyStatus(*req.Status)
		if status != "active" && status != "disabled" {
			return nil, errors.New("sub2api 编辑状态仅支持 active 或 disabled")
		}
		body["status"] = sub2APIKeyStatusForUpdate(status)
	}
	if req.Quota != nil {
		body["quota"] = *req.Quota
	}
	if req.ExpiresAt != nil {
		body["expires_at"] = strings.TrimSpace(*req.ExpiresAt)
	}
	if req.ResetQuota != nil {
		body["reset_quota"] = *req.ResetQuota
	}
	if req.RateLimit5h != nil {
		body["rate_limit_5h"] = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		body["rate_limit_1d"] = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		body["rate_limit_7d"] = *req.RateLimit7d
	}
	if req.ResetRateLimitUsage != nil {
		body["reset_rate_limit_usage"] = *req.ResetRateLimitUsage
	}
	return body, nil
}

func decodeSub2Write(body []byte, prefix string) error {
	_, err := decodeSub2WriteData(body, prefix)
	return err
}

func decodeSub2WriteData(body []byte, prefix string) (json.RawMessage, error) {
	var wrapped sub2Resp
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("%s decode: %w", prefix, err)
	}
	if wrapped.Code != 0 {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = prefix + " failed"
		}
		return nil, errors.New(msg)
	}
	return wrapped.Data, nil
}

func normalizeSub2APIKeyStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "inactive":
		return "disabled"
	case "active", "disabled", "quota_exhausted", "expired":
		return strings.TrimSpace(status)
	default:
		return strings.TrimSpace(status)
	}
}

func sub2APIKeyStatusForUpdate(status string) string {
	if status == "disabled" {
		return "inactive"
	}
	return status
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

func safeStringSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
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

func hashAnnouncementKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strings.TrimSpace(p)))
		h.Write([]byte{0})
	}
	return "hash:" + hex.EncodeToString(h.Sum(nil))
}

func (c *Client) sub2APIGroupMap(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (map[int64]connector.APIKeyGroup, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	body, err := c.getJSON(ctx, site+"/api/v1/groups/available", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api api key groups: %w", err)
	}
	var raw []struct {
		ID                 int64   `json:"id"`
		Name               string  `json:"name"`
		Description        string  `json:"description"`
		RateMultiplier     float64 `json:"rate_multiplier"`
		PeakRateEnabled    bool    `json:"peak_rate_enabled"`
		PeakRateMultiplier float64 `json:"peak_rate_multiplier"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api api key groups decode: %w", err)
	}
	overrides := map[string]float64{}
	ratesVerified := false
	if ratesBody, err := c.getJSON(ctx, site+"/api/v1/groups/rates", session); err == nil {
		ratesVerified = json.Unmarshal(ratesBody, &overrides) == nil
	}
	out := make(map[int64]connector.APIKeyGroup, len(raw))
	for _, item := range raw {
		id := item.ID
		ratio := item.RateMultiplier
		if v, ok := overrides[strconv.FormatInt(id, 10)]; ok {
			ratio = v
		}
		// Grouping budgets for peak periods without changing the live rate used by
		// billing and the existing rate guard.
		maxRatio := ratio
		if item.PeakRateEnabled && item.PeakRateMultiplier > maxRatio {
			maxRatio = item.PeakRateMultiplier
		}
		out[id] = connector.APIKeyGroup{
			ID:           &id,
			Name:         item.Name,
			Description:  item.Description,
			Ratio:        ratio,
			RateVerified: ratesVerified,
			MaxRatio:     maxRatio,
		}
	}
	return out, nil
}
