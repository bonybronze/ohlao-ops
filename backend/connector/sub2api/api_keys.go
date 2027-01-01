package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/ohlao/ohlao-ops/backend/connector"
)

func (c *Client) ListAPIKeys(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	page, pageSize := connector.NormalizeAPIKeyPage(query.Page, query.PageSize)
	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("sort_by", "created_at")
	params.Set("sort_order", "desc")
	if search := strings.TrimSpace(query.Search); search != "" {
		params.Set("search", search)
	}
	if status := strings.TrimSpace(query.Status); status != "" {
		params.Set("status", status)
	}
	if groupID := strings.TrimSpace(query.GroupID); groupID != "" {
		params.Set("group_id", groupID)
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/keys?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("sub2api api keys: %w", err)
	}
	var raw struct {
		Items    []sub2APIKey `json:"items"`
		Total    int64        `json:"total"`
		Page     int          `json:"page"`
		PageSize int          `json:"page_size"`
		Pages    int          `json:"pages"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api api keys decode: %w", err)
	}
	groups, _ := c.sub2APIGroupMap(ctx, ch, session)
	items := make([]connector.APIKey, 0, len(raw.Items))
	for _, item := range raw.Items {
		key := item.toConnector()
		if key.GroupID != nil {
			if g, ok := groups[*key.GroupID]; ok {
				key.GroupName = g.Name
				key.GroupDescription = g.Description
				key.GroupRatio = g.Ratio
				key.GroupRateVerified = g.RateVerified
				key.GroupMaxRatio = g.MaxRatio
			}
		}
		items = append(items, key)
	}
	if raw.Page <= 0 {
		raw.Page = page
	}
	if raw.PageSize <= 0 {
		raw.PageSize = pageSize
	}
	if raw.Pages <= 0 {
		raw.Pages = connector.PagesFromTotal(raw.Total, raw.PageSize)
	}
	return &connector.APIKeyPage{
		Items:    items,
		Total:    raw.Total,
		Page:     raw.Page,
		PageSize: raw.PageSize,
		Pages:    raw.Pages,
	}, nil
}

func (c *Client) ListAPIKeyGroups(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	groups, err := c.sub2APIGroupMap(ctx, ch, session)
	if err != nil {
		return nil, err
	}
	out := make([]connector.APIKeyGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, g)
	}
	return out, nil
}

func (c *Client) CreateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	if err := requireSub2AccountSession(session, "create api key"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("密钥名称不能为空")
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(buildSub2CreateAPIKey(req)).
		Post(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys")
	if err != nil {
		return nil, fmt.Errorf("sub2api create api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api create api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	data, err := decodeSub2WriteData(resp.Body(), "sub2api create api key")
	if err != nil {
		return nil, err
	}
	var raw sub2APIKey
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("sub2api create api key data: %w", err)
	}
	out := raw.toConnector()
	return &out, nil
}

func (c *Client) UpdateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	if err := requireSub2AccountSession(session, "update api key"); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, errors.New("密钥 ID 无效")
	}
	body, err := buildSub2UpdateAPIKey(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(body).
		Put(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys/" + strconv.FormatInt(id, 10))
	if err != nil {
		return nil, fmt.Errorf("sub2api update api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("sub2api update api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	data, err := decodeSub2WriteData(resp.Body(), "sub2api update api key")
	if err != nil {
		return nil, err
	}
	var raw sub2APIKey
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("sub2api update api key data: %w", err)
	}
	out := raw.toConnector()
	return &out, nil
}

func (c *Client) DeleteAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) error {
	if err := requireSub2AccountSession(session, "delete api key"); err != nil {
		return err
	}
	if id <= 0 {
		return errors.New("密钥 ID 无效")
	}
	url := strings.TrimRight(ch.SiteURL, "/") + "/api/v1/keys/" + strconv.FormatInt(id, 10)
	doDelete := func() (*resty.Response, error) {
		return c.http.R().
			SetContext(ctx).
			SetHeader("Authorization", "Bearer "+session.AccessToken).
			Delete(url)
	}
	resp, err := doDelete()
	if err != nil {
		return fmt.Errorf("sub2api delete api key http: %w", err)
	}
	if !resp.IsError() {
		return decodeSub2Write(resp.Body(), "sub2api delete api key")
	}
	lowerBody := strings.ToLower(string(resp.Body()))
	// Some Sub2API deployments refuse to delete/update a key whose group_id no
	// longer resolves (orphan key: the upstream group was deleted). The user
	// endpoint then returns 404 "group not found" even though the key still
	// exists. Unbind the dead group through the admin endpoint and retry once.
	// This is NOT idempotent success: swallowing the error would leave the key
	// alive upstream while the UI reports it deleted.
	if resp.StatusCode() == http.StatusNotFound && (strings.Contains(lowerBody, "group not found") || strings.Contains(lowerBody, "分组不存在")) {
		if uErr := c.adminUpdateAPIKeyGroup(ctx, ch, session, id, 0); uErr != nil {
			if strings.Contains(strings.ToLower(uErr.Error()), "admin access required") || strings.Contains(uErr.Error(), "403") {
				return errors.New("上游站点拒绝操作：该失效密钥所属分组已删除（GROUP_NOT_FOUND），且 OPS 登录账号在上游不是管理员，无法自动解绑后删除；请由上游管理员在后台清理该密钥")
			}
			return fmt.Errorf("sub2api delete api key: %s (自动解绑失效分组失败: %w)", strings.TrimSpace(string(resp.Body())), uErr)
		}
		resp2, err2 := doDelete()
		if err2 != nil {
			return fmt.Errorf("sub2api delete api key after unbind http: %w", err2)
		}
		if !resp2.IsError() {
			return decodeSub2Write(resp2.Body(), "sub2api delete api key")
		}
		return fmt.Errorf("sub2api delete api key after unbind: %w", connector.HTTPStatusError(resp2.StatusCode(), resp2.Body()))
	}
	// A missing API key itself is idempotent: there is nothing left to delete.
	if resp.StatusCode() == http.StatusNotFound && (strings.Contains(lowerBody, "api key not found") || strings.Contains(lowerBody, "key not found") || strings.Contains(lowerBody, "密钥不存在")) {
		return nil
	}
	return fmt.Errorf("sub2api delete api key: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
}

func (c *Client) adminUpdateAPIKeyGroup(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id, groupID int64) error {
	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", "Bearer "+session.AccessToken).
		SetBody(map[string]any{"group_id": groupID}).
		Put(strings.TrimRight(ch.SiteURL, "/") + "/api/v1/admin/api-keys/" + strconv.FormatInt(id, 10))
	if err != nil {
		return fmt.Errorf("sub2api admin update api key group http: %w", err)
	}
	if resp.IsError() {
		return fmt.Errorf("sub2api admin update api key group: %w", connector.HTTPStatusError(resp.StatusCode(), resp.Body()))
	}
	return decodeSub2Write(resp.Body(), "sub2api admin update api key group")
}

func (c *Client) RevealAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) (string, error) {
	if id <= 0 {
		return "", errors.New("密钥 ID 无效")
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/keys/"+strconv.FormatInt(id, 10), session)
	if err != nil {
		return "", fmt.Errorf("sub2api reveal api key: %w", err)
	}
	var raw sub2APIKey
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("sub2api reveal api key data: %w", err)
	}
	if strings.TrimSpace(raw.Key) == "" {
		return "", errors.New("sub2api 未返回完整密钥")
	}
	return raw.Key, nil
}

type sub2APIKey struct {
	GroupFallbackEnabled bool    `json:"group_fallback_enabled,omitempty"`
	FallbackGroupIDs     []int64 `json:"fallback_group_ids,omitempty"`
	ID                   int64   `json:"id"`
	Key                  string  `json:"key"`
	KeyMasked            string  `json:"key_masked"`
	KeyPrefix            string  `json:"key_prefix"`
	HasSealedSecret      bool    `json:"has_sealed_secret"`
	Name                 string  `json:"name"`
	GroupID              *int64  `json:"group_id"`
	Group                *struct {
		ID             int64   `json:"id"`
		Name           string  `json:"name"`
		Description    string  `json:"description"`
		RateMultiplier float64 `json:"rate_multiplier"`
	} `json:"group"`
	Status      string     `json:"status"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   *time.Time `json:"created_at"`
	UpdatedAt   *time.Time `json:"updated_at"`
	RateLimit5h float64    `json:"rate_limit_5h"`
	RateLimit1d float64    `json:"rate_limit_1d"`
	RateLimit7d float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
}

func (k sub2APIKey) toConnector() connector.APIKey {
	out := connector.APIKey{
		GroupFallbackEnabled: k.GroupFallbackEnabled, FallbackGroupIDs: k.FallbackGroupIDs,
		ID:          k.ID,
		Key:         k.Key,
		KeyMasked:   strings.TrimSpace(k.KeyMasked),
		KeyPrefix:   strings.TrimSpace(k.KeyPrefix),
		Name:        k.Name,
		Status:      normalizeSub2APIKeyStatus(k.Status),
		GroupID:     k.GroupID,
		Quota:       k.Quota,
		QuotaUsed:   k.QuotaUsed,
		ExpiresAt:   k.ExpiresAt,
		CreatedAt:   k.CreatedAt,
		UpdatedAt:   k.UpdatedAt,
		LastUsedAt:  k.LastUsedAt,
		IPWhitelist: safeStringSlice(k.IPWhitelist),
		IPBlacklist: safeStringSlice(k.IPBlacklist),
		RateLimit5h: k.RateLimit5h,
		RateLimit1d: k.RateLimit1d,
		RateLimit7d: k.RateLimit7d,
		Usage5h:     k.Usage5h,
		Usage1d:     k.Usage1d,
		Usage7d:     k.Usage7d,
	}
	if k.Group != nil {
		id := k.Group.ID
		if out.GroupID == nil {
			out.GroupID = &id
		}
		out.GroupName = k.Group.Name
		out.GroupDescription = k.Group.Description
		out.GroupRatio = k.Group.RateMultiplier
	}
	return out
}

func buildSub2CreateAPIKey(req connector.APIKeyCreateRequest) map[string]any {
	body := map[string]any{
		"name":         strings.TrimSpace(req.Name),
		"ip_whitelist": safeStringSlice(req.IPWhitelist),
		"ip_blacklist": safeStringSlice(req.IPBlacklist),
	}
	if req.GroupID != nil {
		body["group_id"] = *req.GroupID
	}
	if strings.TrimSpace(req.CustomKey) != "" {
		body["custom_key"] = strings.TrimSpace(req.CustomKey)
	}
	if req.Quota != nil {
		body["quota"] = *req.Quota
	}
	if req.ExpiresInDays != nil {
		body["expires_in_days"] = *req.ExpiresInDays
	}
	if req.RateLimit5h != nil {
		body["rate_limit_5h"] = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		body["rate_limit_1d"] = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		body["rate_limit_7d"] = *req.RateLimit7d
	}
	return body
}

func buildSub2UpdateAPIKey(req connector.APIKeyUpdateRequest) (map[string]any, error) {
	body := map[string]any{}
	if req.IPWhitelist != nil {
		body["ip_whitelist"] = safeStringSlice(req.IPWhitelist)
	}
	if req.IPBlacklist != nil {
		body["ip_blacklist"] = safeStringSlice(req.IPBlacklist)
	}
	if req.Name != nil {
		body["name"] = strings.TrimSpace(*req.Name)
	}
	if req.GroupID != nil {
		body["group_id"] = *req.GroupID
	}
	if req.Status != nil {
		status := normalizeSub2APIKeyStatus(*req.Status)
		if status != "active" && status != "disabled" {
			return nil, errors.New("sub2api 编辑状态仅支持 active 或 disabled")
		}
		body["status"] = sub2APIKeyStatusForUpdate(status)
	}
	if req.Quota != nil {
		body["quota"] = *req.Quota
	}
	if req.ExpiresAt != nil {
		body["expires_at"] = strings.TrimSpace(*req.ExpiresAt)
	}
	if req.ResetQuota != nil {
		body["reset_quota"] = *req.ResetQuota
	}
	if req.RateLimit5h != nil {
		body["rate_limit_5h"] = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		body["rate_limit_1d"] = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		body["rate_limit_7d"] = *req.RateLimit7d
	}
	if req.ResetRateLimitUsage != nil {
		body["reset_rate_limit_usage"] = *req.ResetRateLimitUsage
	}
	return body, nil
}

func decodeSub2Write(body []byte, prefix string) error {
	_, err := decodeSub2WriteData(body, prefix)
	return err
}

func decodeSub2WriteData(body []byte, prefix string) (json.RawMessage, error) {
	var wrapped sub2Resp
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("%s decode: %w", prefix, err)
	}
	if wrapped.Code != 0 {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = prefix + " failed"
		}
		return nil, errors.New(msg)
	}
	return wrapped.Data, nil
}

func normalizeSub2APIKeyStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "inactive":
		return "disabled"
	case "active", "disabled", "quota_exhausted", "expired":
		return strings.TrimSpace(status)
	default:
		return strings.TrimSpace(status)
	}
}

func sub2APIKeyStatusForUpdate(status string) string {
	if status == "disabled" {
		return "inactive"
	}
	return status
}

func safeStringSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func (c *Client) sub2APIGroupMap(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (map[int64]connector.APIKeyGroup, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	body, err := c.getJSON(ctx, site+"/api/v1/groups/available", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api api key groups: %w", err)
	}
	var raw []struct {
		ID                 int64   `json:"id"`
		Name               string  `json:"name"`
		Description        string  `json:"description"`
		RateMultiplier     float64 `json:"rate_multiplier"`
		PeakRateEnabled    bool    `json:"peak_rate_enabled"`
		PeakRateMultiplier float64 `json:"peak_rate_multiplier"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("sub2api api key groups decode: %w", err)
	}
	overrides := map[string]float64{}
	ratesVerified := false
	if ratesBody, err := c.getJSON(ctx, site+"/api/v1/groups/rates", session); err == nil {
		ratesVerified = json.Unmarshal(ratesBody, &overrides) == nil
	}
	out := make(map[int64]connector.APIKeyGroup, len(raw))
	for _, item := range raw {
		id := item.ID
		ratio := item.RateMultiplier
		if v, ok := overrides[strconv.FormatInt(id, 10)]; ok {
			ratio = v
		}
		// Grouping budgets for peak periods without changing the live rate used by
		// billing and the existing rate guard.
		maxRatio := ratio
		if item.PeakRateEnabled && item.PeakRateMultiplier > maxRatio {
			maxRatio = item.PeakRateMultiplier
		}
		out[id] = connector.APIKeyGroup{
			ID:           &id,
			Name:         item.Name,
			Description:  item.Description,
			Ratio:        ratio,
			RateVerified: ratesVerified,
			MaxRatio:     maxRatio,
		}
	}
	return out, nil
}
