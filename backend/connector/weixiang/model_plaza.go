package weixiang

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
)

// wxModel 是 GET /api/v1/openapi/models 里的一个型号。
// 微象的一个「型号」就是一档可卖的商品：固定分辨率/时长，配一个单价。
type wxModel struct {
	ID                     string             `json:"id"`
	Name                   string             `json:"name"`
	DisplayName            string             `json:"displayName"`
	CallNumber             string             `json:"callNumber"`
	Kind                   string             `json:"kind"`
	Unit                   string             `json:"unit"`
	Description            string             `json:"description"`
	GroupID                string             `json:"groupId"`
	GroupName              string             `json:"groupName"`
	Currency               string             `json:"currency"`
	Resolution             string             `json:"resolution"`
	Resolutions            []string           `json:"resolutions"`
	Ratios                 []string           `json:"ratios"`
	DurationSeconds        []float64          `json:"durationSeconds"`
	MaxDuration            float64            `json:"maxDuration"`
	UnitPriceFen           json.RawMessage    `json:"unitPriceFen"`
	ReferenceUnitPriceFen  json.RawMessage    `json:"referenceUnitPriceFen"`
	ResolutionUnitPriceFen map[string]float64 `json:"resolutionUnitPriceFen"`
	Pricing                string             `json:"pricing"`
	PricingReady           bool               `json:"pricingReady"`
	ReferenceImageLimit    int                `json:"referenceImageLimit"`
	ReferenceVideoLimit    int                `json:"referenceVideoLimit"`
	ReferenceAudioLimit    int                `json:"referenceAudioLimit"`
}

// fenValue 兼容 unitPriceFen 是数字或对象两种情况，取不到就当 0。
func fenValue(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		return number
	}
	return 0
}

// GetModelPlaza 抓取微象的型号清单。这里没有 NewAPI 的「分组 × 倍率」，
// 一个型号 = 一行，价格就是站点给的单价（分 → 元）。
func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	body, err := c.getJSON(ctx, apiBase(ch)+"/models", session)
	if err != nil {
		return nil, fmt.Errorf("weixiang models: %w", err)
	}
	var payload struct {
		Models []wxModel `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("weixiang models decode: %w", err)
	}
	if len(payload.Models) == 0 {
		return nil, fmt.Errorf("weixiang models: 型号列表为空（密钥可能没有 read 权限）")
	}

	out := &connector.ModelPlazaResult{Complete: true, Items: []connector.ModelPlazaModel{}}
	groups := map[string]bool{}
	for _, model := range payload.Models {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			name = strings.TrimSpace(model.DisplayName)
		}
		if name == "" {
			continue
		}
		group := strings.TrimSpace(model.GroupName)
		if group == "" {
			group = "默认"
		}
		groups[group] = true

		unit := strings.ToLower(strings.TrimSpace(model.Unit))
		billingMode := "per_request"
		if unit == "second" {
			billingMode = "per_second"
		}
		// 单价：分 → 元。分辨率档位单价同理。
		unitPrice := fenValue(model.UnitPriceFen) / 100
		resolutionPrices := map[string]float64{}
		for resolution, fen := range model.ResolutionUnitPriceFen {
			if fen <= 0 {
				continue
			}
			resolutionPrices[strings.ToUpper(strings.TrimSpace(resolution))] = fen / 100
		}
		referencePrice := fenValue(model.ReferenceUnitPriceFen) / 100

		pricing := map[string]any{
			"unit":             unit,
			"unit_price":       unitPrice,
			"currency":         "CNY",
			"call_number":      model.CallNumber,
			"group_name":       group,
			"pricing":          model.Pricing,
			"pricing_ready":    model.PricingReady,
			"resolution":       model.Resolution,
			"resolutions":      model.Resolutions,
			"ratios":           model.Ratios,
			"duration_seconds": model.DurationSeconds,
			"max_duration":     model.MaxDuration,
		}
		if len(resolutionPrices) > 0 {
			pricing["resolution_prices"] = resolutionPrices
		}
		if referencePrice > 0 {
			pricing["reference_unit_price"] = referencePrice
		}

		out.Items = append(out.Items, connector.ModelPlazaModel{
			GroupName:   group,
			Platform:    "weixiang",
			Name:        name,
			Description: strings.TrimSpace(model.Description),
			Vendor:      "微象",
			BillingMode: billingMode,
			Endpoints:   []string{strings.ToLower(strings.TrimSpace(model.Kind))},
			Groups:      []string{group},
			// 微象没有倍率，只有单价：元 / 秒、元 / 条、元 / 张。
			ModelPrice: unitPrice,
			QuotaType:  1,
			Pricing:    pricing,
			Raw: map[string]any{
				"id":                        model.ID,
				"name":                      model.Name,
				"display_name":              model.DisplayName,
				"call_number":               model.CallNumber,
				"kind":                      model.Kind,
				"unit":                      model.Unit,
				"unit_price_fen":            fenValue(model.UnitPriceFen),
				"resolution_unit_price_fen": model.ResolutionUnitPriceFen,
				"reference_unit_price_fen":  fenValue(model.ReferenceUnitPriceFen),
				"resolution":                model.Resolution,
				"resolutions":               model.Resolutions,
				"ratios":                    model.Ratios,
				"duration_seconds":          model.DurationSeconds,
				"max_duration":              model.MaxDuration,
				"group_name":                model.GroupName,
				"pricing":                   model.Pricing,
				"reference_image_limit":     model.ReferenceImageLimit,
				"reference_video_limit":     model.ReferenceVideoLimit,
				"reference_audio_limit":     model.ReferenceAudioLimit,
			},
		})
	}

	out.Groups = len(groups)
	out.Models = len(out.Items)
	sort.SliceStable(out.Items, func(i, j int) bool {
		if out.Items[i].GroupName != out.Items[j].GroupName {
			return out.Items[i].GroupName < out.Items[j].GroupName
		}
		return out.Items[i].Name < out.Items[j].Name
	})
	return out, nil
}