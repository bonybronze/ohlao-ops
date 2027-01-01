package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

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
		publishedAt := connector.ParseAnnouncementTime(a.StartsAt, a.CreatedAt)
		updatedAt := connector.ParseAnnouncementTime(a.UpdatedAt)
		sourceKey := strconv.FormatInt(a.ID, 10)
		if a.ID == 0 {
			sourceKey = connector.HashAnnouncementKey(a.Title, a.Content, a.CreatedAt, a.UpdatedAt)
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
