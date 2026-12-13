package sub2api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
)

// GetModelPlaza 抓取 sub2api 的模型广场（GET /api/v1/model-plaza）。
func (c *Client) GetModelPlaza(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.ModelPlazaResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	body, err := c.getJSON(ctx, site+"/api/v1/model-plaza", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api model plaza: %w", err)
	}
	var plaza struct {
		Description string `json:"description"`
		Groups      []struct {
			ID             int64   `json:"id"`
			Name           string  `json:"name"`
			Description    string  `json:"description"`
			Platform       string  `json:"platform"`
			RateMultiplier float64 `json:"rate_multiplier"`
			Models         []struct {
				Name            string          `json:"name"`
				Platform        string          `json:"platform"`
				Pricing         json.RawMessage `json:"pricing"`
				OfficialPricing json.RawMessage `json:"official_pricing"`
			} `json:"models"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(body, &plaza); err != nil {
		return nil, fmt.Errorf("sub2api model plaza decode: %w", err)
	}
	out := &connector.ModelPlazaResult{Complete: true, Items: []connector.ModelPlazaModel{}}
	out.Groups = len(plaza.Groups)
	for _, g := range plaza.Groups {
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
				continue
			}
			applySub2Pricing(&entry)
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
