// Package thirdpartyrelay 实现第三方中转站 Open API（/v1/skills + /v1/keys）连接器。
//
// 认证方式：
//   - 普通 API Key（sk-...）：Authorization: Bearer <api_key>，用于余额、消费、模型目录与完整定价
//   - 管理密钥（sk-mgmt-...，选填）：Authorization: Bearer <management_key>，用于 /v1/keys* 密钥管理
//
// 对接接口：
//   - GET  {base}/v1/skills/balance                            账户余额与密钥额度
//   - GET  {base}/v1/skills/usage                              今日消费汇总（支持 user/key 作用域回退）
//   - GET  {base}/v1/skills/models (+ /v1/models 兜底)          全站模型目录
//   - GET  {base}/v1/skills/models/-/pricing?model=...         按渠道分组提取按次 / 按秒 / 按 token 定价
//   - GET/POST/DELETE {base}/v1/keys*                          密钥列表、分组、创建、修改、删除（需管理密钥）
package thirdpartyrelay

import (
	"bytes"
	"context"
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

const (
	maxPricingWorkers = 6
)

var shanghaiLoc = time.FixedZone("Asia/Shanghai", 8*3600)

func init() {
	connector.Register(connector.TypeThirdPartyRelay, func() connector.Connector { return New() })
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

func apiBase(ch *connector.Channel) (string, error) {
	raw := ""
	if ch != nil {
		raw = strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/")
	}
	if raw == "" {
		return "", errors.New("第三方站点地址不能为空，请填写有效的 http:// 或 https:// API 地址")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("第三方站点地址必须是有效的 http:// 或 https:// 地址")
	}
	for _, suffix := range []string{"/v1/skills", "/v1"} {
		if strings.HasSuffix(strings.ToLower(raw), suffix) {
			raw = strings.TrimRight(raw[:len(raw)-len(suffix)], "/")
			break
		}
	}
	if raw == "" {
		return "", errors.New("第三方站点地址必须是有效的 http:// 或 https:// 地址")
	}
	return raw, nil
}

func rejectHTML(body []byte) error {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return errors.New("当前地址返回了网页而非第三方 Open API 数据，请确认填写 API 接口地址")
	}
	return nil
}

func (c *Client) requestJSON(ctx context.Context, method, endpoint, bearer string, payload any, extraHeaders map[string]string) ([]byte, error) {
	bearer = strings.TrimSpace(bearer)
	if bearer == "" {
		return nil, errors.New("第三方中转渠道缺少 API Key")
	}
	backoffs := []time.Duration{2 * time.Second, 6 * time.Second}
	transientRetried := false
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
		if slotErr != nil {
			return nil, slotErr
		}
		req := c.http.R().
			SetContext(ctx).
			SetHeader("Authorization", "Bearer "+bearer)
		for k, v := range extraHeaders {
			if strings.TrimSpace(k) != "" && v != "" {
				req.SetHeader(k, v)
			}
		}
		if payload != nil {
			req.SetHeader("Content-Type", "application/json").SetBody(payload)
		}
		var (
			resp *resty.Response
			err  error
		)
		switch strings.ToUpper(method) {
		case http.MethodPost:
			resp, err = req.Post(endpoint)
		case http.MethodDelete:
			resp, err = req.Delete(endpoint)
		default:
			resp, err = req.Get(endpoint)
		}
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
		if err := rejectHTML(resp.Body()); err != nil {
			return nil, err
		}
		return resp.Body(), nil
	}
	return nil, errors.New("third_party_relay request exhausted retries")
}

func (c *Client) GetTurnstileSiteKey(context.Context, *connector.Channel) (string, error) {
	return "", nil
}

func (c *Client) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	return nil, unsupported("账号密码登录，请使用 API Key 免登录模式")
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	balance, err := c.GetBalance(ctx, ch, session)
	if err != nil {
		return err
	}
	if session != nil && strings.TrimSpace(session.AccessToken) != "" {
		base, err := apiBase(ch)
		if err != nil {
			return err
		}
		if _, err := c.requestJSON(ctx, http.MethodGet, base+"/v1/keys?page=1&page_size=1", session.AccessToken, nil, nil); err != nil {
			return fmt.Errorf("API Key 校验通过，但管理密钥（sk-mgmt）无效：%w", err)
		}
	}
	if session != nil {
		session.VerifiedBalance = balance
	}
	return nil
}

type lkBalanceResp struct {
	Balance     *float64 `json:"balance"`
	Unit        string   `json:"unit"`
	APIKeyQuota *struct {
		Limit     float64  `json:"limit"`
		Remaining *float64 `json:"remaining"`
		Used      float64  `json:"used"`
	} `json:"api_key_quota"`
	Error any `json:"error"`
}

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	if session == nil || strings.TrimSpace(session.APIKey) == "" {
		return nil, errors.New("第三方中转渠道缺少 API Key")
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	body, err := c.requestJSON(ctx, http.MethodGet, base+"/v1/skills/balance", session.APIKey, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("third_party_relay balance: %w", err)
	}
	var payload lkBalanceResp
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("third_party_relay balance decode: %w", err)
	}
	if payload.Error != nil || payload.Balance == nil || math.IsNaN(*payload.Balance) || math.IsInf(*payload.Balance, 0) {
		return nil, errors.New("第三方中转余额接口未返回有效 balance 字段")
	}

	var mult *float64
	mode := ""
	if ch != nil {
		mult = ch.RechargeMultiplier
		mode = ch.RechargeMultiplierMode
	}
	var detail *connector.BalanceDetail
	if payload.APIKeyQuota != nil && payload.APIKeyQuota.Limit > 0 {
		allowance := connector.ApplyRechargeMultiplier(payload.APIKeyQuota.Limit, mult, mode)
		remVal := payload.APIKeyQuota.Limit - payload.APIKeyQuota.Used
		if payload.APIKeyQuota.Remaining != nil {
			remVal = *payload.APIKeyQuota.Remaining
		}
		if remVal < 0 {
			remVal = 0
		}
		remaining := connector.ApplyRechargeMultiplier(remVal, mult, mode)
		detail = &connector.BalanceDetail{
			AllowanceUSD: &allowance,
			IncludedUSD:  &remaining,
		}
	}
	return &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(*payload.Balance, mult, mode),
		Detail:    detail,
		SampledAt: time.Now(),
	}, nil
}

type lkUsageResp struct {
	GrandTotal struct {
		Cost         float64 `json:"cost"`
		Count        int64   `json:"count"`
		SuccessCount int64   `json:"success_count"`
		FailedCount  int64   `json:"failed_count"`
		RefundedCost float64 `json:"refunded_cost"`
	} `json:"grand_total"`
	Unit  string `json:"unit"`
	Error any    `json:"error"`
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	if session == nil || strings.TrimSpace(session.APIKey) == "" {
		return nil, errors.New("第三方中转渠道缺少 API Key")
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(shanghaiLoc)
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, shanghaiLoc)

	fetchScope := func(scope string) (*lkUsageResp, error) {
		q := url.Values{}
		q.Set("scope", scope)
		q.Set("start_time", startOfDay.Format(time.RFC3339))
		q.Set("end_time", now.Format(time.RFC3339))
		body, reqErr := c.requestJSON(ctx, http.MethodGet, base+"/v1/skills/usage?"+q.Encode(), session.APIKey, nil, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		var resp lkUsageResp
		if decErr := json.Unmarshal(body, &resp); decErr != nil {
			return nil, decErr
		}
		if resp.Error != nil {
			return nil, errors.New("third_party_relay usage returned error")
		}
		return &resp, nil
	}

	usage, err := fetchScope("user")
	if err != nil {
		// 部分受限密钥不支持 user 作用域，回退到 key 作用域。
		usage, err = fetchScope("key")
		if err != nil {
			return nil, fmt.Errorf("third_party_relay usage: %w", err)
		}
	}
	var mult *float64
	mode := ""
	if ch != nil {
		mult = ch.RechargeMultiplier
		mode = ch.RechargeMultiplierMode
	}
	today := usage.GrandTotal.Cost
	if math.IsNaN(today) || math.IsInf(today, 0) || today < 0 {
		today = 0
	}
	return &connector.CostResult{
		TodayCost:         connector.ApplyRechargeMultiplier(today, mult, mode),
		PreserveTotalCost: true,
	}, nil
}

type lkSkillModel struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	APIFormat   string   `json:"api_format"`
	APIEndpoint string   `json:"api_endpoint"`
	Tags        []string `json:"tags"`
}

type lkPricingGroup struct {
	GroupID                int64   `json:"group_id"`
	GroupName              string  `json:"group_name"`
	BasePrice              float64 `json:"base_price"`
	MinPrice               float64 `json:"min_price"`
	BillingMethod          string  `json:"billing_method"`
	CurrentTimeDiscount    float64 `json:"current_time_discount"`
	IsActive               bool    `json:"is_active"`
	InputTokenPrice        float64 `json:"input_token_price"`
	OutputTokenPrice       float64 `json:"output_token_price"`
	FinalInputTokenPrice   float64 `json:"final_input_token_price"`
	FinalOutputTokenPrice  float64 `json:"final_output_token_price"`
	SuccessRate24h         float64 `json:"success_rate_24h"`
	AvgResponseSeconds     float64 `json:"avg_response_seconds"`
	OptionPrices           []map[string]any `json:"option_prices"`
}

type lkPricingResp struct {
	Name          string           `json:"name"`
	DisplayName   string           `json:"display_name"`
	Type          string           `json:"type"`
	PricingNote   string           `json:"pricing_note"`
	ChannelGroups []lkPricingGroup `json:"channel_groups"`
}

func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	if session == nil || strings.TrimSpace(session.APIKey) == "" {
		return nil, errors.New("第三方中转渠道缺少 API Key")
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	models, err := c.listSkillModels(ctx, base, session.APIKey)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("第三方中转模型目录为空，已保留原目录")
	}

	// 并发拉取各模型活跃渠道分组定价（单模型失败降级保留目录，不中断整批）。
	pricingMap := make(map[string]*lkPricingResp, len(models))
	var mu sync.Mutex
	sem := make(chan struct{}, maxPricingWorkers)
	var wg sync.WaitGroup
	for _, m := range models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		wg.Add(1)
		go func(modelName string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			q := url.Values{}
			q.Set("model", modelName)
			q.Set("status", "active")
			body, pErr := c.requestJSON(ctx, http.MethodGet, base+"/v1/skills/models/-/pricing?"+q.Encode(), session.APIKey, nil, map[string]string{
				"Accept-Language": "zh-CN",
			})
			if pErr != nil {
				return
			}
			var pr lkPricingResp
			if json.Unmarshal(body, &pr) == nil && len(pr.ChannelGroups) > 0 {
				mu.Lock()
				pricingMap[modelName] = &pr
				mu.Unlock()
			}
		}(name)
	}
	wg.Wait()

	out := &connector.ModelPlazaResult{Complete: true, Items: make([]connector.ModelPlazaModel, 0, len(models))}
	groupSet := map[string]bool{}
	seenRow := map[string]bool{}

	for _, m := range models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		desc := strings.TrimSpace(m.Description)
		if dn := strings.TrimSpace(m.DisplayName); dn != "" && !strings.EqualFold(dn, name) {
			if desc != "" {
				desc = dn + " · " + desc
			} else {
				desc = dn
			}
		}
		platform := strings.TrimSpace(m.APIFormat)
		if platform == "" {
			platform = "third_party_relay"
		}
		var endpoints []string
		if ep := strings.TrimSpace(m.APIEndpoint); ep != "" {
			endpoints = []string{ep}
		}

		pr := pricingMap[name]
		if pr == nil || len(pr.ChannelGroups) == 0 {
			key := "\x00" + name
			if seenRow[key] {
				continue
			}
			seenRow[key] = true
			out.Items = append(out.Items, connector.ModelPlazaModel{
				Name:        name,
				Platform:    platform,
				Description: desc,
				BillingMode: "unknown",
				Endpoints:   endpoints,
				Pricing:     map[string]any{"available": false, "unit": "算力", "type": m.Type},
				Raw:         map[string]any{"name": name, "display_name": m.DisplayName, "type": m.Type, "tags": m.Tags},
			})
			continue
		}

		for _, g := range pr.ChannelGroups {
			groupName := strings.TrimSpace(g.GroupName)
			if groupName == "" {
				groupName = fmt.Sprintf("分组 #%d", g.GroupID)
			}
			key := groupName + "\x00" + name
			if seenRow[key] {
				continue
			}
			seenRow[key] = true
			groupSet[groupName] = true

			item := buildModelFromPricingGroup(m, desc, platform, endpoints, pr.PricingNote, g)
			out.Items = append(out.Items, item)
		}
	}

	if len(out.Items) == 0 {
		return nil, errors.New("第三方中转模型目录无有效记录，已保留原目录")
	}
	out.Groups = len(groupSet)
	out.Models = len(out.Items)
	return out, nil
}

func (c *Client) listSkillModels(ctx context.Context, base, apiKey string) ([]lkSkillModel, error) {
	body, err := c.requestJSON(ctx, http.MethodGet, base+"/v1/skills/models", apiKey, nil, map[string]string{
		"Accept-Language": "zh-CN",
	})
	if err == nil {
		var resp struct {
			Models []lkSkillModel `json:"models"`
			Error  any            `json:"error"`
		}
		if json.Unmarshal(body, &resp) == nil && resp.Error == nil && len(resp.Models) > 0 {
			return resp.Models, nil
		}
	}
	// 兜底：若 /v1/skills/models 不可用，回退到 OpenAI 兼容 /v1/models。
	fallbackBody, fbErr := c.requestJSON(ctx, http.MethodGet, base+"/v1/models", apiKey, nil, nil)
	if fbErr != nil {
		if err != nil {
			return nil, fmt.Errorf("third_party_relay models: %w", err)
		}
		return nil, fmt.Errorf("third_party_relay fallback /v1/models: %w", fbErr)
	}
	var oai struct {
		Data []struct {
			ID          string `json:"id"`
			OwnedBy     string `json:"owned_by"`
			Description string `json:"description"`
		} `json:"data"`
	}
	if decErr := json.Unmarshal(fallbackBody, &oai); decErr != nil {
		return nil, fmt.Errorf("third_party_relay /v1/models decode: %w", decErr)
	}
	out := make([]lkSkillModel, 0, len(oai.Data))
	for _, m := range oai.Data {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		out = append(out, lkSkillModel{
			Name:        strings.TrimSpace(m.ID),
			Description: strings.TrimSpace(m.Description),
			APIFormat:   "openai",
		})
	}
	return out, nil
}

func buildModelFromPricingGroup(
	m lkSkillModel,
	desc, platform string,
	endpoints []string,
	pricingNote string,
	g lkPricingGroup,
) connector.ModelPlazaModel {
	groupName := strings.TrimSpace(g.GroupName)
	if groupName == "" {
		groupName = fmt.Sprintf("分组 #%d", g.GroupID)
	}

	method := strings.TrimSpace(g.BillingMethod)
	billingMode := "per_request"
	billingExpr := ""
	var inputPrice, outputPrice, perReqPrice, modelPrice float64

	switch {
	case strings.Contains(strings.ToLower(method), "token"):
		billingMode = "token"
		inputPrice = g.FinalInputTokenPrice
		if inputPrice <= 0 {
			inputPrice = g.InputTokenPrice
		}
		outputPrice = g.FinalOutputTokenPrice
		if outputPrice <= 0 {
			outputPrice = g.OutputTokenPrice
		}
		if inputPrice > 0 || outputPrice > 0 {
			billingExpr = fmt.Sprintf("入 %.4g / 出 %.4g 算力", inputPrice, outputPrice)
		}
	case strings.Contains(method, "秒"):
		billingMode = "per_second"
		perReqPrice = g.BasePrice
		if perReqPrice <= 0 {
			perReqPrice = g.MinPrice
		}
		modelPrice = perReqPrice
		if perReqPrice > 0 {
			billingExpr = fmt.Sprintf("%.4g 算力/秒", perReqPrice)
		}
	default:
		billingMode = "per_request"
		perReqPrice = g.BasePrice
		if perReqPrice <= 0 {
			perReqPrice = g.MinPrice
		}
		modelPrice = perReqPrice
		if perReqPrice > 0 {
			billingExpr = fmt.Sprintf("%.4g 算力/次", perReqPrice)
		}
	}

	pricing := map[string]any{
		"available":             true,
		"unit":                  "算力",
		"type":                  m.Type,
		"group_name":            groupName,
		"billing_method":        method,
		"base_price":            g.BasePrice,
		"min_price":             g.MinPrice,
		"current_time_discount": g.CurrentTimeDiscount,
		"success_rate_24h":      g.SuccessRate24h,
		"avg_response_seconds":  g.AvgResponseSeconds,
	}
	if len(g.OptionPrices) > 0 {
		pricing["option_prices"] = g.OptionPrices
	}
	if pricingNote != "" {
		pricing["pricing_note"] = pricingNote
	}

	return connector.ModelPlazaModel{
		GroupName:       groupName,
		GroupID:         g.GroupID,
		Name:            strings.TrimSpace(m.Name),
		Platform:        platform,
		Description:     desc,
		BillingMode:     billingMode,
		BillingExpr:     billingExpr,
		Endpoints:       endpoints,
		Groups:          []string{groupName},
		InputPrice:      inputPrice,
		OutputPrice:     outputPrice,
		PerRequestPrice: perReqPrice,
		ModelPrice:      modelPrice,
		Pricing:         pricing,
		Raw: map[string]any{
			"name":           m.Name,
			"display_name":   m.DisplayName,
			"type":           m.Type,
			"tags":           m.Tags,
			"group_id":       g.GroupID,
			"group_name":     groupName,
			"billing_method": method,
		},
	}
}

func (c *Client) GetRates(context.Context, *connector.Channel, *connector.AuthSession) (connector.RateCollection, error) {
	return connector.RateCollection{Items: nil, Complete: true}, nil
}

func (c *Client) GetAnnouncements(context.Context, *connector.Channel, *connector.AuthSession) ([]connector.AnnouncementResult, error) {
	return nil, nil
}

func managementKey(session *connector.AuthSession) (string, error) {
	if session == nil || strings.TrimSpace(session.AccessToken) == "" {
		return "", unsupported("密钥管理（请在渠道凭据中填写管理密钥 sk-mgmt-...）")
	}
	return strings.TrimSpace(session.AccessToken), nil
}

type lkKeyItem struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	APIKey      string   `json:"api_key"`
	Key         string   `json:"key"`
	Status      string   `json:"status"`
	Strategy    string   `json:"strategy"`
	Limit       float64  `json:"limit"`
	Used        float64  `json:"used"`
	IPWhitelist []string `json:"ip_whitelist"`
	CreatedAt   string   `json:"created_at"`
	LastUsedAt  string   `json:"last_used_at"`
}

func (k lkKeyItem) toConnectorKey() connector.APIKey {
	rawKey := strings.TrimSpace(k.Key)
	masked := strings.TrimSpace(k.APIKey)
	if rawKey == "" && masked != "" && !strings.Contains(masked, "*") {
		rawKey = masked
	}
	status := strings.ToLower(strings.TrimSpace(k.Status))
	if status == "" || status == "enabled" {
		status = "active"
	}
	out := connector.APIKey{
		ID:             k.ID,
		Name:           strings.TrimSpace(k.Name),
		Key:            rawKey,
		KeyMasked:      masked,
		Status:         status,
		GroupName:      strings.TrimSpace(k.Strategy),
		Quota:          k.Limit,
		QuotaUsed:      k.Used,
		UnlimitedQuota: k.Limit <= 0,
		IPWhitelist:    k.IPWhitelist,
		AllowIPs:       strings.Join(k.IPWhitelist, ","),
	}
	if ts := parseTimePtr(k.CreatedAt); ts != nil {
		out.CreatedAt = ts
	}
	if ts := parseTimePtr(k.LastUsedAt); ts != nil {
		out.LastUsedAt = ts
	}
	return out
}

func parseTimePtr(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func (c *Client) ListAPIKeys(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	mgmtKey, err := managementKey(session)
	if err != nil {
		return nil, err
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("page_size", strconv.Itoa(pageSize))
	if s := strings.TrimSpace(query.Search); s != "" {
		q.Set("keyword", s)
	}
	if st := strings.TrimSpace(query.Status); st != "" {
		q.Set("status", st)
	}
	body, err := c.requestJSON(ctx, http.MethodGet, base+"/v1/keys?"+q.Encode(), mgmtKey, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("third_party_relay list keys: %w", err)
	}
	var resp struct {
		Keys     []lkKeyItem `json:"keys"`
		Total    int64       `json:"total"`
		Page     int         `json:"page"`
		PageSize int         `json:"page_size"`
		HasMore  bool        `json:"has_more"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("third_party_relay list keys decode: %w", err)
	}
	items := make([]connector.APIKey, 0, len(resp.Keys))
	for _, k := range resp.Keys {
		items = append(items, k.toConnectorKey())
	}
	if resp.PageSize > 0 {
		pageSize = resp.PageSize
	}
	if resp.Page > 0 {
		page = resp.Page
	}
	pages := int((resp.Total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		pages = 1
	}
	return &connector.APIKeyPage{
		Items:    items,
		Total:    resp.Total,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	}, nil
}

func (c *Client) ListAPIKeyGroups(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	mgmtKey, err := managementKey(session)
	if err != nil {
		return nil, err
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	body, err := c.requestJSON(ctx, http.MethodGet, base+"/v1/keys/available-groups", mgmtKey, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("third_party_relay key groups: %w", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("third_party_relay key groups decode: %w", err)
	}
	seen := map[string]bool{}
	var out []connector.APIKeyGroup
	addGroup := func(id int64, name, desc string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		var gid *int64
		if id > 0 {
			v := id
			gid = &v
		}
		out = append(out, connector.APIKeyGroup{
			ID:          gid,
			Name:        name,
			Description: strings.TrimSpace(desc),
			Ratio:       1,
		})
	}
	if groups, ok := raw["groups"].([]any); ok {
		for _, g := range groups {
			if m, ok := g.(map[string]any); ok {
				id, _ := m["id"].(float64)
				name, _ := m["name"].(string)
				desc, _ := m["description"].(string)
				addGroup(int64(id), name, desc)
			}
		}
	}
	if models, ok := raw["models"].([]any); ok {
		for _, item := range models {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			cg, _ := m["channel_groups"].([]any)
			for _, g := range cg {
				if gm, ok := g.(map[string]any); ok {
					id, _ := gm["group_id"].(float64)
					name, _ := gm["group_name"].(string)
					addGroup(int64(id), name, "")
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *Client) CreateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	mgmtKey, err := managementKey(session)
	if err != nil {
		return nil, err
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"name": strings.TrimSpace(req.Name),
	}
	if req.Quota != nil && (req.UnlimitedQuota == nil || !*req.UnlimitedQuota) {
		payload["limit"] = *req.Quota
	} else if req.UnlimitedQuota != nil && *req.UnlimitedQuota {
		payload["limit"] = 0
	}
	if len(req.IPWhitelist) > 0 {
		payload["ip_whitelist"] = req.IPWhitelist
	} else if ips := splitCSV(req.AllowIPs); len(ips) > 0 {
		payload["ip_whitelist"] = ips
	}
	body, err := c.requestJSON(ctx, http.MethodPost, base+"/v1/keys", mgmtKey, payload, nil)
	if err != nil {
		return nil, fmt.Errorf("third_party_relay create key: %w", err)
	}
	var item lkKeyItem
	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("third_party_relay create key decode: %w", err)
	}
	key := item.toConnectorKey()
	return &key, nil
}

func (c *Client) UpdateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	mgmtKey, err := managementKey(session)
	if err != nil {
		return nil, err
	}
	base, err := apiBase(ch)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{}
	if req.Name != nil {
		payload["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Status != nil {
		payload["status"] = strings.TrimSpace(*req.Status)
	}
	if req.UnlimitedQuota != nil && *req.UnlimitedQuota {
		payload["limit"] = 0
	} else if req.Quota != nil {
		payload["limit"] = *req.Quota
	}
	if req.IPWhitelist != nil {
		payload["ip_whitelist"] = req.IPWhitelist
	} else if req.AllowIPs != nil {
		payload["ip_whitelist"] = splitCSV(*req.AllowIPs)
	}
	body, err := c.requestJSON(ctx, http.MethodPost, fmt.Sprintf("%s/v1/keys/%d", base, keyID), mgmtKey, payload, nil)
	if err != nil {
		return nil, fmt.Errorf("third_party_relay update key: %w", err)
	}
	var item lkKeyItem
	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("third_party_relay update key decode: %w", err)
	}
	if item.ID == 0 {
		item.ID = keyID
	}
	key := item.toConnectorKey()
	return &key, nil
}

func (c *Client) DeleteAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID int64) error {
	mgmtKey, err := managementKey(session)
	if err != nil {
		return err
	}
	base, err := apiBase(ch)
	if err != nil {
		return err
	}
	if _, err := c.requestJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/v1/keys/%d", base, keyID), mgmtKey, nil, nil); err != nil {
		return fmt.Errorf("third_party_relay delete key: %w", err)
	}
	return nil
}

func (c *Client) RevealAPIKey(context.Context, *connector.Channel, *connector.AuthSession, int64) (string, error) {
	return "", unsupported("查看已有密钥明文（仅创建时返回一次）")
}

func splitCSV(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == ' ' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func unsupported(what string) error {
	return fmt.Errorf("第三方中转渠道暂不支持%s (%w)", what, connector.ErrUnsupported)
}

func (c *Client) RedeemCode(context.Context, *connector.Channel, *connector.AuthSession, string) (*connector.RedeemResult, error) {
	return nil, unsupported("在线兑换")
}

func (c *Client) GetRechargeInfo(context.Context, *connector.Channel, *connector.AuthSession) (*connector.RechargeInfo, error) {
	return nil, unsupported("在线直充（可在渠道配置中填写外部充值地址）")
}

func (c *Client) CreateRecharge(context.Context, *connector.Channel, *connector.AuthSession, connector.RechargeRequest) (*connector.RechargeLaunch, error) {
	return nil, unsupported("在线直充")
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
