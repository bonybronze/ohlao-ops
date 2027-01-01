package newapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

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
				publishedAt := connector.ParseAnnouncementTime(a.PublishDate, a.PublishedAt, a.CreatedAt)
				updatedAt := connector.ParseAnnouncementTime(a.SourceUpdatedAt, a.UpdatedAt)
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
					SourceKey: connector.HashAnnouncementKey("notice", text),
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
		TotalCompletedAmount: connector.Round4(totalUSD),
		CompletedOrders:      completedOrders,
		ObservedItems:        observedItems,
		Source:               "newapi_topup_logs",
		Complete:             complete,
		FirstOccurredAt:      firstAt,
		LastOccurredAt:       lastAt,
		SampledAt:            time.Now(),
	}, nil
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
	return connector.HashAnnouncementKey(parts...)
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
			key = connector.HashAnnouncementKey(item.Title, item.Content, item.Type, item.Link)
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
