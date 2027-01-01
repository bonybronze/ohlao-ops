package sub2api

import (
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

	"github.com/ohlao/ohlao-ops/backend/connector"
)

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
func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
