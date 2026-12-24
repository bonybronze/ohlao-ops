// Package apicompat 实现通用标准协议渠道连接器（api_compat）。
//
// 不绑定特定域名或厂商，通过标准协议拉取上游模型目录，并可选接入自定义 JSON 余额接口：
//   - OpenAI 兼容：GET {base}/v1/models + Authorization: Bearer <API Key>
//   - Anthropic 兼容：GET {base}/v1/models + x-api-key + anthropic-version（自动翻页）
//   - Google Gemini 兼容：GET {base}/v1beta/models + x-goog-api-key（自动翻页、自动去 models/ 前缀）
//   - 自动探测（auto）：依次尝试 OpenAI → Anthropic → Gemini
//   - 可选自定义 JSON 余额接口：支持 GET/POST、自定义 Header/Cookie、点分 JSON 路径提取数字余额
package apicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/go-resty/resty/v2"
)

const (
	ProtocolAuto      = "auto"
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"
	ProtocolGemini    = "gemini"

	anthropicVersion = "2023-06-01"
	maxCatalogPages  = 20
)

func init() {
	connector.Register(connector.TypeAPICompat, func() connector.Connector { return New() })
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

// NormalizeProtocol 归一化协议标识；未知值返回空串。
func NormalizeProtocol(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ProtocolAuto:
		return ProtocolAuto
	case ProtocolOpenAI:
		return ProtocolOpenAI
	case ProtocolAnthropic, "claude":
		return ProtocolAnthropic
	case ProtocolGemini, "google":
		return ProtocolGemini
	default:
		return ""
	}
}

func normalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("站点地址不能为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("站点地址必须是有效的 http:// 或 https:// 地址")
	}
	return trimmed, nil
}

func rejectHTML(body []byte) error {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return errors.New("目标地址返回了网页而非 JSON 接口，请检查站点地址、协议类型或接口路径")
	}
	return nil
}

func buildModelsEndpoint(base, protocol, customPath string) (string, error) {
	custom := strings.TrimSpace(customPath)
	if custom != "" {
		if !strings.HasPrefix(custom, "/") || strings.Contains(custom, "://") || strings.ContainsAny(custom, " \t\r\n") {
			return "", errors.New("自定义模型目录路径必须以 / 开头且不能包含空白或协议头")
		}
		return base + custom, nil
	}
	lower := strings.ToLower(base)
	switch protocol {
	case ProtocolGemini:
		if strings.HasSuffix(lower, "/v1beta") || strings.HasSuffix(lower, "/v1") {
			return base + "/models", nil
		}
		return base + "/v1beta/models", nil
	default:
		if strings.HasSuffix(lower, "/v1") {
			return base + "/models", nil
		}
		return base + "/v1/models", nil
	}
}

func buildBalanceEndpoint(base, rawPath string) (string, error) {
	target := strings.TrimSpace(rawPath)
	if target == "" {
		return "", errors.New("未配置余额接口路径")
	}
	if strings.ContainsAny(target, " \t\r\n") {
		return "", errors.New("余额接口路径不能包含空白字符")
	}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		parsed, err := url.Parse(target)
		if err != nil || strings.TrimSpace(parsed.Host) == "" {
			return "", errors.New("余额接口地址无效")
		}
		return target, nil
	}
	if !strings.HasPrefix(target, "/") {
		return "", errors.New("余额接口路径必须以 / 开头，或填写完整 https:// 地址")
	}
	return base + target, nil
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, headers map[string]string, body string) ([]byte, error) {
	backoffs := []time.Duration{2 * time.Second, 6 * time.Second}
	transientRetried := false
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
		if slotErr != nil {
			return nil, slotErr
		}
		req := c.http.R().SetContext(ctx)
		for k, v := range headers {
			if strings.TrimSpace(k) != "" && v != "" {
				req.SetHeader(k, v)
			}
		}
		var (
			resp *resty.Response
			err  error
		)
		if strings.EqualFold(method, http.MethodPost) {
			if _, hasCT := headers["Content-Type"]; !hasCT {
				req.SetHeader("Content-Type", "application/json")
			}
			payload := strings.TrimSpace(body)
			if payload == "" {
				payload = "{}"
			}
			req.SetBody(payload)
			resp, err = req.Post(endpoint)
		} else {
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
	return nil, errors.New("api_compat request exhausted retries")
}

func (c *Client) GetTurnstileSiteKey(context.Context, *connector.Channel) (string, error) {
	return "", nil
}

func (c *Client) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	return nil, unsupported("账号密码登录，请使用 API Key 免登录模式")
}

func (c *Client) CheckAuth(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) error {
	if _, err := c.GetModelPlaza(ctx, ch, session); err != nil {
		return err
	}
	if session != nil && strings.TrimSpace(session.BalancePath) != "" {
		res, err := c.GetBalance(ctx, ch, session)
		if err != nil {
			return fmt.Errorf("模型目录校验通过，但自定义余额接口失败：%w", err)
		}
		session.VerifiedBalance = res
	}
	return nil
}

func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	if ch == nil {
		return nil, errors.New("缺少渠道配置")
	}
	if session == nil || strings.TrimSpace(session.APIKey) == "" {
		return nil, errors.New("通用协议渠道缺少 API Key")
	}
	base, err := normalizeBaseURL(ch.SiteURL)
	if err != nil {
		return nil, err
	}
	protocol := NormalizeProtocol(session.Protocol)
	if protocol == "" {
		return nil, fmt.Errorf("不支持的协议类型：%s", session.Protocol)
	}
	apiKey := strings.TrimSpace(session.APIKey)
	customPath := strings.TrimSpace(session.ModelsPath)

	switch protocol {
	case ProtocolOpenAI:
		return c.fetchOpenAIModels(ctx, base, customPath, apiKey)
	case ProtocolAnthropic:
		return c.fetchAnthropicModels(ctx, base, customPath, apiKey)
	case ProtocolGemini:
		return c.fetchGeminiModels(ctx, base, customPath, apiKey)
	default:
		// ProtocolAuto: 按行业通用度依次尝试 OpenAI → Anthropic → Gemini。
		attempts := []struct {
			label string
			fn    func() (*connector.ModelPlazaResult, error)
		}{
			{"OpenAI", func() (*connector.ModelPlazaResult, error) { return c.fetchOpenAIModels(ctx, base, customPath, apiKey) }},
			{"Anthropic", func() (*connector.ModelPlazaResult, error) { return c.fetchAnthropicModels(ctx, base, customPath, apiKey) }},
			{"Gemini", func() (*connector.ModelPlazaResult, error) { return c.fetchGeminiModels(ctx, base, customPath, apiKey) }},
		}
		var errs []string
		for _, attempt := range attempts {
			res, fetchErr := attempt.fn()
			if fetchErr == nil && res != nil && len(res.Items) > 0 {
				return res, nil
			}
			if fetchErr != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", attempt.label, fetchErr))
			}
		}
		return nil, fmt.Errorf("通用协议自动探测失败（%s）", strings.Join(errs, "；"))
	}
}

func (c *Client) fetchOpenAIModels(ctx context.Context, base, customPath, apiKey string) (*connector.ModelPlazaResult, error) {
	endpoint, err := buildModelsEndpoint(base, ProtocolOpenAI, customPath)
	if err != nil {
		return nil, err
	}
	body, err := c.doJSON(ctx, http.MethodGet, endpoint, map[string]string{
		"Authorization": "Bearer " + apiKey,
	}, "")
	if err != nil {
		return nil, err
	}
	return parseOpenAIModels(body)
}

func parseOpenAIModels(body []byte) (*connector.ModelPlazaResult, error) {
	type openAIModel struct {
		ID          string `json:"id"`
		OwnedBy     string `json:"owned_by"`
		Description string `json:"description"`
	}
	var envelope struct {
		Data  []openAIModel `json:"data"`
		Error any           `json:"error"`
	}
	var list []openAIModel
	if err := json.Unmarshal(body, &envelope); err == nil {
		if envelope.Error != nil {
			return nil, errors.New("上游返回错误响应，未获取到有效 OpenAI 模型列表")
		}
		list = envelope.Data
	} else {
		// 少数兼容站点直接返回顶层模型数组。
		if arrErr := json.Unmarshal(body, &list); arrErr != nil {
			return nil, fmt.Errorf("解析 OpenAI 模型目录 JSON 失败：%w", err)
		}
	}
	out := &connector.ModelPlazaResult{Complete: true}
	seen := make(map[string]bool, len(list))
	for _, m := range list {
		name := strings.TrimSpace(m.ID)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out.Items = append(out.Items, connector.ModelPlazaModel{
			Name:        name,
			Platform:    ProtocolOpenAI,
			Vendor:      strings.TrimSpace(m.OwnedBy),
			Description: strings.TrimSpace(m.Description),
			BillingMode: "unknown",
			Pricing:     map[string]any{"available": false, "protocol": ProtocolOpenAI},
			Raw:         map[string]any{"id": name, "owned_by": strings.TrimSpace(m.OwnedBy)},
		})
	}
	if len(out.Items) == 0 {
		return nil, errors.New("OpenAI 模型目录为空，已保留原目录")
	}
	out.Models = len(out.Items)
	return out, nil
}

func (c *Client) fetchAnthropicModels(ctx context.Context, base, customPath, apiKey string) (*connector.ModelPlazaResult, error) {
	endpoint, err := buildModelsEndpoint(base, ProtocolAnthropic, customPath)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": anthropicVersion,
	}
	out := &connector.ModelPlazaResult{Complete: true}
	seen := map[string]bool{}
	afterID := ""
	for page := 0; page < maxCatalogPages; page++ {
		pageURL, err := withQueryParams(endpoint, map[string]string{
			"limit":    "100",
			"after_id": afterID,
		})
		if err != nil {
			return nil, err
		}
		body, err := c.doJSON(ctx, http.MethodGet, pageURL, headers, "")
		if err != nil {
			return nil, err
		}
		var resp struct {
			Data []struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
				Type        string `json:"type"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
			Error   any    `json:"error"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("解析 Anthropic 模型目录 JSON 失败：%w", err)
		}
		if resp.Error != nil {
			return nil, errors.New("Anthropic 模型接口返回错误")
		}
		for _, m := range resp.Data {
			name := strings.TrimSpace(m.ID)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out.Items = append(out.Items, connector.ModelPlazaModel{
				Name:        name,
				Platform:    ProtocolAnthropic,
				Vendor:      "Anthropic",
				Description: strings.TrimSpace(m.DisplayName),
				BillingMode: "unknown",
				Pricing:     map[string]any{"available": false, "protocol": ProtocolAnthropic},
				Raw:         map[string]any{"id": name, "display_name": strings.TrimSpace(m.DisplayName)},
			})
		}
		next := strings.TrimSpace(resp.LastID)
		if !resp.HasMore || next == "" || next == afterID {
			break
		}
		afterID = next
	}
	if len(out.Items) == 0 {
		return nil, errors.New("Anthropic 模型目录为空，已保留原目录")
	}
	out.Models = len(out.Items)
	return out, nil
}

func (c *Client) fetchGeminiModels(ctx context.Context, base, customPath, apiKey string) (*connector.ModelPlazaResult, error) {
	endpoint, err := buildModelsEndpoint(base, ProtocolGemini, customPath)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"x-goog-api-key": apiKey,
	}
	out := &connector.ModelPlazaResult{Complete: true}
	seen := map[string]bool{}
	pageToken := ""
	for page := 0; page < maxCatalogPages; page++ {
		pageURL, err := withQueryParams(endpoint, map[string]string{
			"pageSize":  "100",
			"pageToken": pageToken,
		})
		if err != nil {
			return nil, err
		}
		body, err := c.doJSON(ctx, http.MethodGet, pageURL, headers, "")
		if err != nil {
			return nil, err
		}
		var resp struct {
			Models []struct {
				Name        string `json:"name"`
				DisplayName string `json:"displayName"`
				Description string `json:"description"`
			} `json:"models"`
			NextPageToken string `json:"nextPageToken"`
			Error         any    `json:"error"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("解析 Gemini 模型目录 JSON 失败：%w", err)
		}
		if resp.Error != nil {
			return nil, errors.New("Gemini 模型接口返回错误")
		}
		for _, m := range resp.Models {
			rawName := strings.TrimSpace(m.Name)
			name := strings.TrimPrefix(rawName, "models/")
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			desc := strings.TrimSpace(m.DisplayName)
			if d := strings.TrimSpace(m.Description); d != "" {
				if desc != "" && !strings.EqualFold(desc, d) {
					desc = desc + " — " + d
				} else if desc == "" {
					desc = d
				}
			}
			out.Items = append(out.Items, connector.ModelPlazaModel{
				Name:        name,
				Platform:    ProtocolGemini,
				Vendor:      "Google",
				Description: desc,
				BillingMode: "unknown",
				Pricing:     map[string]any{"available": false, "protocol": ProtocolGemini},
				Raw:         map[string]any{"name": rawName, "displayName": strings.TrimSpace(m.DisplayName)},
			})
		}
		next := strings.TrimSpace(resp.NextPageToken)
		if next == "" || next == pageToken {
			break
		}
		pageToken = next
	}
	if len(out.Items) == 0 {
		return nil, errors.New("Gemini 模型目录为空，已保留原目录")
	}
	out.Models = len(out.Items)
	return out, nil
}

func withQueryParams(rawURL string, params map[string]string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := parsed.Query()
	for k, v := range params {
		if strings.TrimSpace(v) != "" {
			q.Set(k, v)
		}
	}
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

// GetBalance 在用户配置了自定义 JSON 余额接口时抓取并提取数字余额；未配置时返回 ErrUnsupported。
func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	if session == nil || strings.TrimSpace(session.BalancePath) == "" {
		return nil, unsupported("余额查询（未配置自定义余额接口）")
	}
	if ch == nil {
		return nil, errors.New("缺少渠道配置")
	}
	base, err := normalizeBaseURL(ch.SiteURL)
	if err != nil {
		return nil, err
	}
	endpoint, err := buildBalanceEndpoint(base, session.BalancePath)
	if err != nil {
		return nil, err
	}
	jsonPath := strings.TrimSpace(session.BalanceJSONPath)
	if jsonPath == "" {
		return nil, errors.New("已配置自定义余额接口，但缺少余额字段路径（例如 data.balance）")
	}

	headers := map[string]string{}
	customAuth := strings.TrimSpace(session.BalanceAuthHeader)
	customCookie := strings.TrimSpace(session.BalanceCookie)
	if customCookie != "" {
		headers["Cookie"] = customCookie
	}
	if customAuth != "" {
		if idx := strings.Index(customAuth, ":"); idx > 0 {
			name := strings.TrimSpace(customAuth[:idx])
			val := strings.TrimSpace(customAuth[idx+1:])
			if name != "" && val != "" {
				headers[name] = val
			}
		} else {
			headers["Authorization"] = customAuth
		}
	} else if customCookie == "" && strings.TrimSpace(session.APIKey) != "" {
		apiKey := strings.TrimSpace(session.APIKey)
		switch NormalizeProtocol(session.Protocol) {
		case ProtocolAnthropic:
			headers["x-api-key"] = apiKey
			headers["anthropic-version"] = anthropicVersion
		case ProtocolGemini:
			headers["x-goog-api-key"] = apiKey
		default:
			headers["Authorization"] = "Bearer " + apiKey
		}
	}

	method := strings.ToUpper(strings.TrimSpace(session.BalanceMethod))
	if method == "" {
		method = http.MethodGet
	}
	body, err := c.doJSON(ctx, method, endpoint, headers, session.BalanceBody)
	if err != nil {
		return nil, fmt.Errorf("自定义余额接口请求失败：%w", err)
	}
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("解析自定义余额 JSON 失败：%w", err)
	}
	val, err := ExtractJSONNumber(decoded, jsonPath)
	if err != nil {
		return nil, err
	}

	var mult *float64
	mode := ""
	if ch != nil {
		mult = ch.RechargeMultiplier
		mode = ch.RechargeMultiplierMode
	}
	return &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(val, mult, mode),
		SampledAt: time.Now(),
	}, nil
}

// ExtractJSONNumber 按点分路径（支持 $. 前缀、中文键名、数组数字下标与带货币符号的字符串数字）提取数值。
func ExtractJSONNumber(root any, path string) (float64, error) {
	cleaned := strings.TrimSpace(path)
	cleaned = strings.TrimPrefix(cleaned, "$.")
	cleaned = strings.TrimPrefix(cleaned, "$")
	cleaned = strings.TrimPrefix(cleaned, ".")
	if cleaned == "" {
		return 0, errors.New("余额 JSON 路径不能为空")
	}
	segments := strings.Split(cleaned, ".")
	cur := root
	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return 0, fmt.Errorf("余额响应中未找到字段路径 %q（缺失 %q）", path, seg)
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return 0, fmt.Errorf("余额响应数组下标无效：%q（路径 %q）", seg, path)
			}
			cur = node[idx]
		default:
			return 0, fmt.Errorf("余额响应路径 %q 在 %q 处不可继续展开", path, seg)
		}
	}
	return parseFlexibleNumber(cur, path)
}

func parseFlexibleNumber(v any, path string) (float64, error) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("余额字段 %q 不是有限数字", path)
		}
		return n, nil
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("余额字段 %q 不是有效数字", path)
		}
		return f, nil
	case string:
		s := strings.TrimSpace(n)
		s = strings.TrimLeft(s, "$¥￥€£ ")
		s = strings.ReplaceAll(s, ",", "")
		s = strings.TrimSpace(s)
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("余额字段 %q 的值 %q 无法解析为数字", path, n)
		}
		return f, nil
	default:
		return 0, fmt.Errorf("余额字段 %q 不是数字类型", path)
	}
}

func unsupported(what string) error {
	return fmt.Errorf("通用协议渠道暂不支持%s (%w)", what, connector.ErrUnsupported)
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
