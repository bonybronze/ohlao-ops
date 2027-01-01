package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

type plazaPage struct {
	Complete   *bool `json:"complete"`
	Partial    bool  `json:"partial"`
	HasMore    bool  `json:"has_more"`
	Page       int   `json:"page"`
	Pages      int   `json:"pages"`
	TotalPages int   `json:"total_pages"`
}

func (page plazaPage) incomplete() bool {
	return (page.Complete != nil && !*page.Complete) || page.Partial || page.HasMore ||
		page.Page > 1 || page.Pages > 1 || page.TotalPages > 1
}

// GetModelPlaza 抓取 sub2api 的模型广场（GET /api/v1/model-plaza）。
func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	var auth connector.AuthSession
	if session != nil {
		auth.AccessToken = session.AccessToken
	}
	endpoint := site + "/api/v1/model-plaza"
	body, err := c.getPlainJSON(ctx, endpoint, &auth)
	if err != nil {
		var statusErr *connector.HTTPStatusErr
		if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusUnauthorized || statusErr.StatusCode == http.StatusForbidden) {
			if session != nil && strings.TrimSpace(session.AccessToken) != "" {
				if retryBody, retryErr := c.getPlainJSON(ctx, endpoint, nil); retryErr == nil {
					body, err = retryBody, nil
				}
			} else if session != nil && strings.TrimSpace(session.AccessToken) == "" && strings.TrimSpace(session.APIKey) != "" {
				if retryBody, retryErr := c.getPlainJSON(ctx, endpoint, &connector.AuthSession{AccessToken: strings.TrimSpace(session.APIKey)}); retryErr == nil {
					body, err = retryBody, nil
				}
			}
		}
	}
	if err != nil {
		if connector.IsUnsupportedError(err) {
			return nil, fmt.Errorf("sub2api model plaza (%w): %w", connector.ErrUnsupported, err)
		}
		return nil, fmt.Errorf("sub2api model plaza: %w", err)
	}
	var envelope struct {
		plazaPage
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("sub2api model plaza envelope: %w", err)
	}
	if envelope.Code == nil {
		return nil, fmt.Errorf("sub2api model plaza: missing business code")
	}
	if *envelope.Code != 0 {
		return nil, fmt.Errorf("sub2api model plaza: code %d: %s", *envelope.Code, envelope.Message)
	}
	var plaza struct {
		plazaPage
		Description string `json:"description"`
		Groups      []struct {
			plazaPage
			ID                        int64   `json:"id"`
			Name                      string  `json:"name"`
			Description               string  `json:"description"`
			Platform                  string  `json:"platform"`
			RateMultiplier            float64 `json:"rate_multiplier"`
			SubscriptionType          string  `json:"subscription_type"`
			PeakRateEnabled           bool    `json:"peak_rate_enabled"`
			PeakStart                 string  `json:"peak_start"`
			PeakEnd                   string  `json:"peak_end"`
			PeakRateMultiplier        float64 `json:"peak_rate_multiplier"`
			IsExclusive               bool    `json:"is_exclusive"`
			ImageRateIndependent      bool    `json:"image_rate_independent"`
			ImageRateMultiplier       float64 `json:"image_rate_multiplier"`
			VideoRateIndependent      bool    `json:"video_rate_independent"`
			VideoRateMultiplier       float64 `json:"video_rate_multiplier"`
			LongContextPricingEnabled bool    `json:"long_context_pricing_enabled"`
			Models                    []struct {
				Name            string          `json:"name"`
				Platform        string          `json:"platform"`
				Pricing         json.RawMessage `json:"pricing"`
				OfficialPricing json.RawMessage `json:"official_pricing"`
			} `json:"models"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(envelope.Data, &plaza); err != nil {
		return nil, fmt.Errorf("sub2api model plaza decode: %w", err)
	}
	out := &connector.ModelPlazaResult{Complete: !envelope.incomplete() && !plaza.incomplete() && plaza.Groups != nil, Items: []connector.ModelPlazaModel{}}
	out.Groups = len(plaza.Groups)
	for _, g := range plaza.Groups {
		if g.incomplete() || (g.Models == nil && g.ID == 0 && strings.TrimSpace(g.Name) == "") {
			out.Complete = false
		}
		groupDescription := strings.TrimSpace(g.Description)
		for _, m := range g.Models {
			entry := connector.ModelPlazaModel{
				GroupID:     g.ID,
				GroupName:   g.Name,
				Platform:    plazaPick(m.Platform, g.Platform),
				Name:        strings.TrimSpace(m.Name),
				Description: groupDescription,
				Groups:      []string{g.Name},
				Pricing:     plazaDecodeObject(m.Pricing),
				Official:    plazaDecodeObject(m.OfficialPricing),
				Raw:         plazaDecodeObject(m.Pricing),
			}
			if entry.Name == "" {
				out.Complete = false
				continue
			}
			applySub2Pricing(&entry)
			groupRatio := g.RateMultiplier
			if groupRatio <= 0 {
				groupRatio = 1
			}
			if entry.Pricing == nil {
				entry.Pricing = map[string]any{}
			}
			entry.Pricing["group_ratio"] = groupRatio
			if g.ImageRateIndependent && g.ImageRateMultiplier > 0 {
				entry.Pricing["image_rate_multiplier"] = g.ImageRateMultiplier
			}
			if g.VideoRateIndependent && g.VideoRateMultiplier > 0 {
				entry.Pricing["video_rate_multiplier"] = g.VideoRateMultiplier
			}
			if g.PeakRateEnabled && g.PeakRateMultiplier > 0 {
				entry.Pricing["peak_rate_multiplier"] = g.PeakRateMultiplier
			}
			entry.Raw = map[string]any{
				"pricing":          entry.Pricing,
				"official_pricing": entry.Official,
				"group": map[string]any{
					"id":                           g.ID,
					"name":                         g.Name,
					"description":                  g.Description,
					"platform":                     g.Platform,
					"rate_multiplier":              g.RateMultiplier,
					"subscription_type":            g.SubscriptionType,
					"peak_rate_enabled":            g.PeakRateEnabled,
					"peak_start":                   g.PeakStart,
					"peak_end":                     g.PeakEnd,
					"peak_rate_multiplier":         g.PeakRateMultiplier,
					"is_exclusive":                 g.IsExclusive,
					"image_rate_independent":       g.ImageRateIndependent,
					"image_rate_multiplier":        g.ImageRateMultiplier,
					"video_rate_independent":       g.VideoRateIndependent,
					"video_rate_multiplier":        g.VideoRateMultiplier,
					"long_context_pricing_enabled": g.LongContextPricingEnabled,
				},
			}
			out.Items = append(out.Items, entry)
		}
	}
	out.Models = len(out.Items)
	if out.Models == 0 {
		out.Complete = false
	}
	return out, nil
}

func applySub2Pricing(entry *connector.ModelPlazaModel) {
	if entry.Pricing == nil {
		return
	}
	entry.BillingMode = plazaString(entry.Pricing["billing_mode"])
	entry.InputPrice = plazaFloat(entry.Pricing["input_price"])
	entry.OutputPrice = plazaFloat(entry.Pricing["output_price"])
	entry.CacheReadPrice = plazaFloat(entry.Pricing["cache_read_price"])
	entry.CacheWritePrice = plazaFloat(entry.Pricing["cache_write_price"])
	entry.PerRequestPrice = plazaFloat(entry.Pricing["per_request_price"])
}

func plazaDecodeObject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func plazaPick(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func plazaString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func plazaFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0
		}
		return parsed
	}
	return 0
}
