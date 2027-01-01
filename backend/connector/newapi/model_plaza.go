package newapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

type newapiPlazaVendor struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type newapiPlazaItem struct {
	ModelName                string           `json:"model_name"`
	Description              string           `json:"description"`
	Tags                     string           `json:"tags"`
	DisplayCategory          string           `json:"display_category"`
	VendorID                 int              `json:"vendor_id"`
	QuotaType                json.RawMessage  `json:"quota_type"`
	ModelRatio               float64          `json:"model_ratio"`
	ModelPrice               float64          `json:"model_price"`
	CompletionRatio          float64          `json:"completion_ratio"`
	CacheRatio               float64          `json:"cache_ratio"`
	RequestPriceUnits        float64          `json:"request_price_units"`
	RequestPriceDisplayUnit  string           `json:"request_price_display_unit"`
	EnableGroups             []string         `json:"enable_groups"`
	SupportedEndpointTypes   []string         `json:"supported_endpoint_types"`
	BillingMode              string           `json:"billing_mode"`
	BillingExpr              string           `json:"billing_expr"`
	BillingUsageSchema       map[string]any   `json:"billing_usage_schema"`
	DoubaoVideoOutputPricing []map[string]any `json:"doubao_video_output_pricing"`
}

type plazaPage struct {
	Success    *bool `json:"success"`
	Complete   *bool `json:"complete"`
	Partial    bool  `json:"partial"`
	HasMore    bool  `json:"has_more"`
	Page       int   `json:"page"`
	Pages      int   `json:"pages"`
	TotalPages int   `json:"total_pages"`
	Total      int   `json:"total"`
}

func (page plazaPage) incomplete(rows int) bool {
	return (page.Complete != nil && !*page.Complete) || page.Partial || page.HasMore ||
		page.Page > 1 || page.Pages > 1 || page.TotalPages > 1 || page.Total > rows
}

type newapiPlazaPayload struct {
	plazaPage
	Data        []newapiPlazaItem          `json:"data"`
	GroupRatio  map[string]float64         `json:"group_ratio"`
	UsableGroup map[string]json.RawMessage `json:"usable_group"`
	Vendors     []newapiPlazaVendor        `json:"vendors"`
}

// GetModelPlaza 抓取 newapi 的模型广场（GET /api/pricing，公开接口，不需要登录态）。
func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	raw, err := c.getRaw(ctx, site+"/api/pricing", nil)
	if err != nil {
		// 部分站点的 /api/pricing 要求登录态，公开访问返回 401。
		var statusErr *connector.HTTPStatusErr
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusUnauthorized && session != nil &&
			(strings.TrimSpace(session.AccessToken) != "" || strings.TrimSpace(session.Cookie) != "") {
			raw, err = c.getRaw(ctx, site+"/api/pricing", session)
		}
		if err != nil {
			if connector.IsUnsupportedError(err) {
				return nil, fmt.Errorf("newapi pricing (%w): %w", connector.ErrUnsupported, err)
			}
			return nil, fmt.Errorf("newapi pricing: %w", err)
		}
	}

	var root struct {
		Message string `json:"message"`
		newapiPlazaPayload
	}
	var outer plazaPage
	if err := json.Unmarshal(raw, &root); err != nil {
		// 兼容 {success, data:{data:[...], group_ratio:..., vendors:...}} 的包一层结构。
		var nested struct {
			plazaPage
			Message string             `json:"message"`
			Data    newapiPlazaPayload `json:"data"`
		}
		if nestedErr := json.Unmarshal(raw, &nested); nestedErr != nil || nested.Data.Data == nil {
			return nil, fmt.Errorf("newapi pricing decode: %w", err)
		}
		outer, root.Message, root.newapiPlazaPayload = nested.plazaPage, nested.Message, nested.Data
	}
	if (outer.Success != nil && !*outer.Success) || (root.Success != nil && !*root.Success) {
		return nil, fmt.Errorf("newapi pricing: success=false: %s", strings.TrimSpace(root.Message))
	}
	if len(root.Data) == 0 {
		if strings.TrimSpace(root.Message) != "" {
			return nil, fmt.Errorf("newapi pricing: %s", strings.TrimSpace(root.Message))
		}
		return nil, fmt.Errorf("newapi pricing: empty model list")
	}

	vendors := make(map[int]string, len(root.Vendors))
	for _, vendor := range root.Vendors {
		// NewAPI v1.0 内置厂商使用负数 vendor_id（如 -1012），不能用 vendor.ID > 0 过滤。
		if vendor.ID != 0 && strings.TrimSpace(vendor.Name) != "" {
			vendors[vendor.ID] = strings.TrimSpace(vendor.Name)
		}
	}

	complete := !outer.incomplete(len(root.Data)) && !root.incomplete(len(root.Data))
	out := &connector.ModelPlazaResult{Complete: complete, Items: []connector.ModelPlazaModel{}}
	groupSeen := map[string]bool{}
	for _, item := range root.Data {
		name := strings.TrimSpace(item.ModelName)
		if name == "" {
			out.Complete = false
			continue
		}
		groups := normalizePlazaGroups(item.EnableGroups)
		if len(groups) == 0 {
			groups = []string{""}
		}
		for _, group := range groups {
			if group != "" {
				groupSeen[group] = true
			}
			endpoints := make([]string, 0, len(item.SupportedEndpointTypes))
			for _, ep := range item.SupportedEndpointTypes {
				if trimmed := strings.TrimSpace(ep); trimmed != "" {
					endpoints = append(endpoints, trimmed)
				}
			}
			sort.Strings(endpoints)
			entry := connector.ModelPlazaModel{
				GroupName:       group,
				Platform:        "newapi",
				Name:            name,
				Description:     strings.TrimSpace(item.Description),
				Vendor:          vendors[item.VendorID],
				BillingMode:     strings.TrimSpace(item.BillingMode),
				BillingExpr:     strings.TrimSpace(item.BillingExpr),
				Endpoints:       endpoints,
				Groups:          normalizePlazaGroups(item.EnableGroups),
				ModelRatio:      item.ModelRatio,
				CompletionRatio: item.CompletionRatio,
				ModelPrice:      item.ModelPrice,
				QuotaType:       plazaQuotaType(item.QuotaType),
				Raw: map[string]any{
					"model_name":                  name,
					"model_ratio":                 item.ModelRatio,
					"completion_ratio":            item.CompletionRatio,
					"cache_ratio":                 item.CacheRatio,
					"model_price":                 item.ModelPrice,
					"billing_mode":                item.BillingMode,
					"billing_expr":                item.BillingExpr,
					"billing_usage_schema":        item.BillingUsageSchema,
					"doubao_video_output_pricing": item.DoubaoVideoOutputPricing,
					"request_price_units":         item.RequestPriceUnits,
					"request_price_display_unit":  item.RequestPriceDisplayUnit,
					"tags":                        item.Tags,
					"display_category":            item.DisplayCategory,
					"enable_groups":               item.EnableGroups,
					"supported_endpoint_types":    item.SupportedEndpointTypes,
				},
			}
			if group != "" {
				ratio := root.GroupRatio[group]
				metaRatio, desc := newapiGroupMeta(root.UsableGroup[group])
				if ratio == 0 {
					ratio = metaRatio
				}
				if ratio > 0 || desc != "" {
					pricing := map[string]any{}
					if ratio > 0 {
						pricing["group_ratio"] = ratio
					}
					if desc != "" {
						pricing["group_desc"] = desc
					}
					entry.Pricing = pricing
				}
			}
			out.Items = append(out.Items, entry)
		}
	}
	out.Groups = len(groupSeen)
	out.Models = len(out.Items)
	sortPlazaEntries(out.Items)
	return out, nil
}

// newapiGroupMeta 兼容两种 usable_group 结构：
//   - NewAPI 新版：{"group": {"ratio": 0.35, "desc": "只支持720&1080&4k"}}（ratio 可能是 "自动" 字符串）
//   - 旧版/定制版：{"group": "分组说明"}
func newapiGroupMeta(raw json.RawMessage) (float64, string) {
	if len(raw) == 0 {
		return 0, ""
	}
	var obj struct {
		Ratio json.RawMessage `json:"ratio"`
		Desc  string          `json:"desc"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		var ratio float64
		_ = json.Unmarshal(obj.Ratio, &ratio)
		return ratio, strings.TrimSpace(obj.Desc)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return 0, strings.TrimSpace(text)
	}
	return 0, ""
}

func normalizePlazaGroups(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func plazaQuotaType(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var number int
	if err := json.Unmarshal(raw, &number); err == nil {
		return number
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if parsed, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
			return parsed
		}
	}
	return 0
}

func sortPlazaEntries(items []connector.ModelPlazaModel) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].GroupName != items[j].GroupName {
			return items[i].GroupName < items[j].GroupName
		}
		return items[i].Name < items[j].Name
	})
}
