package thirdpartymedia

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
)

// mediaModel 是 GET /api/v1/openapi/models 里的一个型号。
// 第三方媒体站的一个「型号」即一档规格：固定分辨率/时长，配一个单价。
type wxModel struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	DisplayName         string          `json:"displayName"`
	CallNumber          string          `json:"callNumber"`
	Kind                string          `json:"kind"`
	Unit                string          `json:"unit"`
	Description         string          `json:"description"`
	GroupID             string          `json:"groupId"`
	GroupName           string          `json:"groupName"`
	Currency            string          `json:"currency"`
	Resolution          string          `json:"resolution"`
	Resolutions         []string        `json:"resolutions"`
	Ratios              []string        `json:"ratios"`
	DurationSeconds     []float64       `json:"durationSeconds"`
	MaxDuration         float64         `json:"maxDuration"`
	MinDuration         float64         `json:"minDuration"`
	PromptMaxLength     int             `json:"promptMaxLength"`
	UnitPriceFen        json.RawMessage `json:"unitPriceFen"`
	ReferenceUnitPriceFen json.RawMessage `json:"referenceUnitPriceFen"`
	ResolutionUnitPriceFen map[string]float64 `json:"resolutionUnitPriceFen"`
	Pricing             string          `json:"pricing"`
	PricingReady        bool            `json:"pricingReady"`
	ReferenceImageLimit int             `json:"referenceImageLimit"`
	ReferenceVideoLimit int             `json:"referenceVideoLimit"`
	ReferenceAudioLimit int             `json:"referenceAudioLimit"`
	// RetailSchedule 是站点自己展示用的逐分辨率零售价目表；按秒型号的 unitPriceFen
	// 可能为 null，价格只在这里。
	RetailSchedule *wxRetailSchedule `json:"retailSchedule"`
	// References 描述各参考素材类型是否支持；limit=0 且 supported=true 表示支持但上限未公布。
	References map[string]wxReference `json:"references"`
}

type wxRetailSchedule struct {
	Unit      string         `json:"unit"`
	InputMode string         `json:"inputMode"`
	Rates     []wxRetailRate `json:"rates"`
}

type wxRetailRate struct {
	Resolution        string `json:"resolution"`
	Denominator       string `json:"denominator"`
	InputFenNumerator  string `json:"inputFenNumerator"`
	OutputFenNumerator string `json:"outputFenNumerator"`
}

type wxReference struct {
	Supported bool     `json:"supported"`
	Limit     int      `json:"limit"`
	Formats   []string `json:"formats"`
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

// retailPrice 把价目表的一行换算成「元 / 计费单位」。
// schedule.unit=millisecond 时 numerator/denominator 是「分 / 毫秒」：
//   - 型号按秒计费：元/秒 = 分/毫秒 × 1000 ÷ 100 = × 10
//   - 型号按条计费：元/条 = 分/毫秒 × 时长毫秒 ÷ 100，站点给的分母已折算成整条，所以直接 ÷ 100
func retailPrice(rate wxRetailRate, scheduleUnit, modelUnit string) (output float64, input float64) {
	denominator, errD := parseFloat(rate.Denominator)
	outNum, errO := parseFloat(rate.OutputFenNumerator)
	inNum, _ := parseFloat(rate.InputFenNumerator)
	if errD != nil || errO != nil || denominator <= 0 {
		return 0, 0
	}
	perMs := func(num float64) float64 { return num / denominator }
	if strings.EqualFold(scheduleUnit, "millisecond") && strings.EqualFold(modelUnit, "second") {
		return perMs(outNum) * 10, perMs(inNum) * 10
	}
	return perMs(outNum) / 100, perMs(inNum) / 100
}

func parseFloat(raw string) (float64, error) {
	var value float64
	err := json.Unmarshal([]byte(raw), &value)
	return value, err
}

// GetModelPlaza 抓取第三方媒体站的型号清单。
// 一个型号 = 一行，价格优先取 retailSchedule（逐分辨率、含输入侧），unitPriceFen 只作兜底。
func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	body, err := c.getJSON(ctx, apiBase(ch)+"/models", session)
	if err != nil {
		return nil, fmt.Errorf("third_party_media models: %w", err)
	}
	var payload struct {
		Models     []wxModel `json:"models"`
		Complete   *bool     `json:"complete"`
		Partial    bool      `json:"partial"`
		HasMore    bool      `json:"hasMore"`
		Page       int       `json:"page"`
		TotalPages int       `json:"totalPages"`
		Total      int       `json:"total"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("third_party_media models decode: %w", err)
	}
	if len(payload.Models) == 0 {
		return nil, fmt.Errorf("third_party_media models: 型号列表为空（密钥可能没有 read 权限）")
	}

	complete := (payload.Complete == nil || *payload.Complete) && !payload.Partial && !payload.HasMore &&
		payload.Page <= 1 && payload.TotalPages <= 1 && payload.Total <= len(payload.Models)
	out := &connector.ModelPlazaResult{Complete: complete, Items: []connector.ModelPlazaModel{}}
	groups := map[string]bool{}
	for _, model := range payload.Models {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			name = strings.TrimSpace(model.DisplayName)
		}
		if name == "" {
			out.Complete = false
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

		// 1) 逐分辨率零售价（输出侧 + 参考输入侧）
		resolutionPrices := map[string]float64{}
		inputResolutionPrices := map[string]float64{}
		lowest := 0.0
		if model.RetailSchedule != nil {
			for _, rate := range model.RetailSchedule.Rates {
				resolution := strings.ToUpper(strings.TrimSpace(rate.Resolution))
				if resolution == "" {
					continue
				}
				output, input := retailPrice(rate, model.RetailSchedule.Unit, unit)
				if output > 0 {
					resolutionPrices[resolution] = output
					if lowest == 0 || output < lowest {
						lowest = output
					}
				}
				if input > 0 {
					inputResolutionPrices[resolution] = input
				}
			}
		}
		// 2) 兼容旧字段 resolutionUnitPriceFen（分 → 元）
		if len(resolutionPrices) == 0 {
			for resolution, fen := range model.ResolutionUnitPriceFen {
				if fen <= 0 {
					continue
				}
				resolutionPrices[strings.ToUpper(strings.TrimSpace(resolution))] = fen / 100
			}
		}
		// 3) 单价：unitPriceFen 兜底，否则取最低分辨率档
		unitPrice := fenValue(model.UnitPriceFen) / 100
		if unitPrice <= 0 && lowest > 0 {
			unitPrice = lowest
		}
		referencePrice := fenValue(model.ReferenceUnitPriceFen) / 100

		// 参考素材：supported 才是「支不支持」，limit=0 可能只是未公布
		referenceSupported := map[string]bool{}
		referenceLimits := map[string]any{}
		for _, kind := range []string{"image", "video", "audio"} {
			ref, ok := model.References[kind]
			if !ok {
				referenceSupported[kind] = false
				referenceLimits[kind] = 0
				continue
			}
			referenceSupported[kind] = ref.Supported
			if !ref.Supported {
				referenceLimits[kind] = 0
			} else if ref.Limit > 0 {
				referenceLimits[kind] = ref.Limit
			} else {
				referenceLimits[kind] = nil
			}
		}

		pricing := map[string]any{
			"unit":               unit,
			"unit_price":         unitPrice,
			"currency":           "CNY",
			"call_number":        model.CallNumber,
			"group_name":         group,
			"pricing":            model.Pricing,
			"pricing_ready":      model.PricingReady,
			"resolution":         model.Resolution,
			"resolutions":        model.Resolutions,
			"ratios":             model.Ratios,
			"duration_seconds":   model.DurationSeconds,
			"min_duration":       model.MinDuration,
			"max_duration":       model.MaxDuration,
			"prompt_max_length":  model.PromptMaxLength,
			"reference_supported": referenceSupported,
			"reference_limits":   referenceLimits,
		}
		if len(resolutionPrices) > 0 {
			pricing["resolution_prices"] = resolutionPrices
		}
		if len(inputResolutionPrices) > 0 {
			pricing["input_resolution_prices"] = inputResolutionPrices
		}
		if referencePrice > 0 {
			pricing["reference_unit_price"] = referencePrice
		}

		raw := map[string]any{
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
			"min_duration":              model.MinDuration,
			"max_duration":              model.MaxDuration,
			"prompt_max_length":         model.PromptMaxLength,
			"group_name":                model.GroupName,
			"pricing":                   model.Pricing,
			"reference_supported":       referenceSupported,
			"reference_limits":          referenceLimits,
		}
		if model.RetailSchedule != nil {
			raw["retail_schedule"] = map[string]any{
				"unit":      model.RetailSchedule.Unit,
				"inputMode": model.RetailSchedule.InputMode,
				"rates":     model.RetailSchedule.Rates,
			}
		}

		out.Items = append(out.Items, connector.ModelPlazaModel{
			GroupName:   group,
			Platform:    "third_party_media",
			Name:        name,
			Description: strings.TrimSpace(model.Description),
			Vendor:      "第三方",
			BillingMode: billingMode,
			Endpoints:   []string{strings.ToLower(strings.TrimSpace(model.Kind))},
			Groups:      []string{group},
			// 第三方媒体开放 API 没有倍率，只有单价：元 / 秒、元 / 条、元 / 张（取最低规格档）。
			ModelPrice: unitPrice,
			QuotaType:  1,
			Pricing:    pricing,
			Raw:        raw,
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
