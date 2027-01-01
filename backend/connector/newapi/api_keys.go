package newapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

func (c *Client) ListAPIKeys(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持密钥列表 (%w)", connector.ErrUnsupported)
	}
	page, pageSize := connector.NormalizeAPIKeyPage(query.Page, query.PageSize)
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("p", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("size", strconv.Itoa(pageSize))
	path := "/api/token/"
	search := strings.TrimSpace(query.Search)
	if search != "" {
		path = "/api/token/search"
		if strings.HasPrefix(strings.ToLower(search), "sk-") {
			params.Set("keyword", "")
			params.Set("token", strings.TrimPrefix(search, "sk-"))
		} else {
			params.Set("keyword", search)
			params.Set("token", "")
		}
	}
	body, err := c.getJSON(ctx, site+path+"?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("newapi api keys: %w", err)
	}
	var raw struct {
		Items    []newAPIToken `json:"items"`
		Total    int64         `json:"total"`
		Page     int           `json:"page"`
		PageSize int           `json:"page_size"`
		Pages    int           `json:"pages"`
	}
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(body, &raw.Items); err != nil {
			return nil, fmt.Errorf("newapi api keys decode array: %w", err)
		}
		raw.Total = int64(len(raw.Items))
	} else if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("newapi api keys decode: %w", err)
	}
	quotaPerUnit, _ := c.fetchNewAPIStatusPricing(ctx, site)
	groups, _ := c.newAPIGroupMap(ctx, ch, session)
	wantStatus := strings.TrimSpace(strings.ToLower(query.Status))
	wantGroup := strings.TrimSpace(query.GroupID)
	items := make([]connector.APIKey, 0, len(raw.Items))
	for _, item := range raw.Items {
		key := item.toConnectorWithUnit(quotaPerUnit)
		if g, ok := groups[key.Group]; ok {
			key.GroupName = g.Name
			key.GroupDescription = g.Description
			key.GroupRatio = g.Ratio
		}
		if wantStatus != "" && !strings.EqualFold(key.Status, wantStatus) {
			continue
		}
		if wantGroup != "" && !strings.EqualFold(key.Group, wantGroup) && !strings.EqualFold(key.GroupName, wantGroup) {
			continue
		}
		items = append(items, key)
	}
	if raw.Page <= 0 {
		raw.Page = page
	}
	if raw.PageSize <= 0 {
		raw.PageSize = pageSize
	}
	total := raw.Total
	if wantStatus != "" || wantGroup != "" {
		total = int64(len(items))
	}
	if raw.Pages <= 0 {
		raw.Pages = connector.PagesFromTotal(total, raw.PageSize)
	}
	return &connector.APIKeyPage{
		Items:    items,
		Total:    total,
		Page:     raw.Page,
		PageSize: raw.PageSize,
		Pages:    raw.Pages,
	}, nil
}

func (c *Client) ListAPIKeyGroups(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]connector.APIKeyGroup, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持分组列表 (%w)", connector.ErrUnsupported)
	}
	groups, err := c.newAPIGroupMap(ctx, ch, session)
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
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持创建密钥 (%w)", connector.ErrUnsupported)
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("密钥名称不能为空")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit := 500000.0
	if req.Quota != nil && req.RemainQuota == nil {
		quotaPerUnit, _ = c.fetchNewAPIStatusPricing(ctx, site)
	}
	body := buildNewAPICreateTokenWithUnit(req, quotaPerUnit)
	release, slotErr := connector.AcquireHostSlot(ctx, site+"/api/token/")
	if slotErr != nil {
		return nil, slotErr
	}
	restyReq := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	applyNewAPIAuth(restyReq, session)
	resp, err := restyReq.Post(site + "/api/token/")
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi create api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi create api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	if err := decodeNewAPIWrite(resp.Body(), "newapi create api key"); err != nil {
		return nil, err
	}
	quotaUSD := float64(valueOr(req.RemainQuota, 0)) / quotaPerUnit
	if req.Quota != nil {
		quotaUSD = *req.Quota
	}
	return &connector.APIKey{
		Name:               req.Name,
		Status:             "active",
		Group:              req.Group,
		Quota:              connector.Round4(quotaUSD),
		UnlimitedQuota:     valueOr(req.UnlimitedQuota, false),
		ExpiredTime:        valueOr(req.ExpiredTime, int64(-1)),
		ModelLimitsEnabled: valueOr(req.ModelLimitsEnabled, false),
		ModelLimits:        req.ModelLimits,
		AllowIPs:           req.AllowIPs,
		CrossGroupRetry:    valueOr(req.CrossGroupRetry, false),
	}, nil
}

func (c *Client) UpdateAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持更新密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return nil, errors.New("密钥 ID 无效")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	statusOnly := isNewAPIStatusOnlyUpdate(req)
	quotaPerUnit := 500000.0
	if !statusOnly && req.Quota != nil && req.RemainQuota == nil {
		quotaPerUnit, _ = c.fetchNewAPIStatusPricing(ctx, site)
	}
	var existing *newAPIToken
	if !statusOnly {
		// 非纯状态修改时先拉取当前 token 补齐未传入字段，防止 NewAPI PUT 覆盖未传字段为零值。
		if rawCur, curErr := c.getJSON(ctx, site+"/api/token/"+strconv.FormatInt(id, 10), session); curErr == nil {
			var cur newAPIToken
			if json.Unmarshal(rawCur, &cur) == nil && cur.ID > 0 {
				existing = &cur
			}
		}
	}
	body := buildNewAPIUpdateTokenMerged(id, req, existing, quotaPerUnit)
	endpoint := site + "/api/token/"
	if statusOnly {
		endpoint += "?status_only=true"
	}
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return nil, slotErr
	}
	restyReq := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(body)
	applyNewAPIAuth(restyReq, session)
	resp, err := restyReq.Put(endpoint)
	release()
	if err != nil {
		return nil, fmt.Errorf("newapi update api key http: %w", err)
	}
	if resp.IsError() {
		return nil, fmt.Errorf("newapi update api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	data, err := decodeNewAPIWriteData(resp.Body(), "newapi update api key")
	if err != nil {
		return nil, err
	}
	var token newAPIToken
	if len(data) > 0 && string(data) != "null" {
		_ = json.Unmarshal(data, &token)
	}
	if token.ID == 0 {
		token.ID = int(id)
		if v, ok := body["name"].(string); ok {
			token.Name = v
		}
		if v, ok := body["status"].(int); ok {
			token.Status = v
		}
	}
	out := token.toConnectorWithUnit(quotaPerUnit)
	return &out, nil
}

func (c *Client) DeleteAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) error {
	if isNewAPIKeyOnly(session) {
		return fmt.Errorf("newapi key-only 模式不支持删除密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return errors.New("密钥 ID 无效")
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/token/" + strconv.FormatInt(id, 10)
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return slotErr
	}
	delReq := c.http.R().SetContext(ctx)
	applyNewAPIAuth(delReq, session)
	resp, err := delReq.Delete(endpoint)
	release()
	if err != nil {
		return fmt.Errorf("newapi delete api key http: %w", err)
	}
	if resp.IsError() {
		return fmt.Errorf("newapi delete api key: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header()))
	}
	return decodeNewAPIWrite(resp.Body(), "newapi delete api key")
}

func (c *Client) RevealAPIKey(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, id int64) (string, error) {
	if isNewAPIKeyOnly(session) {
		return "", fmt.Errorf("newapi key-only 模式不支持查看完整密钥 (%w)", connector.ErrUnsupported)
	}
	if id <= 0 {
		return "", errors.New("密钥 ID 无效")
	}
	endpoint := strings.TrimRight(ch.SiteURL, "/") + "/api/token/" + strconv.FormatInt(id, 10) + "/key"
	release, slotErr := connector.AcquireHostSlot(ctx, endpoint)
	if slotErr != nil {
		return "", slotErr
	}
	revealReq := c.http.R().SetContext(ctx)
	applyNewAPIAuth(revealReq, session)
	resp, err := revealReq.Post(endpoint)
	release()
	if err != nil {
		return "", fmt.Errorf("newapi reveal api key http: %w", err)
	}
	if resp.IsError() {
		httpErr := connector.HTTPStatusErrorWithHeaders(resp.StatusCode(), resp.Body(), resp.Header())
		if connector.IsUnsupportedError(httpErr) {
			return "", fmt.Errorf("newapi reveal api key (%w): %w", connector.ErrUnsupported, httpErr)
		}
		return "", fmt.Errorf("newapi reveal api key: %w", httpErr)
	}
	data, err := decodeNewAPIWriteData(resp.Body(), "newapi reveal api key")
	if err != nil {
		return "", err
	}
	var raw struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("newapi reveal api key data: %w", err)
	}
	key := normalizeNewAPIPlaintextKey(raw.Key)
	if key == "" {
		return "", errors.New("newapi 未返回完整密钥")
	}
	return key, nil
}
func (c *Client) newAPIGroupMap(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (map[string]connector.APIKeyGroup, error) {
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/user/self/groups", session)
	if err != nil {
		return nil, fmt.Errorf("newapi api key groups: %w", err)
	}
	raw := map[string]struct {
		Ratio json.RawMessage `json:"ratio"`
		Desc  string          `json:"desc"`
	}{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("newapi api key groups decode: %w", err)
	}
	out := make(map[string]connector.APIKeyGroup, len(raw))
	for name, v := range raw {
		var ratio float64
		if err := json.Unmarshal(v.Ratio, &ratio); err != nil {
			continue
		}
		out[name] = connector.APIKeyGroup{
			Name:        name,
			Description: v.Desc,
			Ratio:       ratio,
		}
	}
	return out, nil
}

type newAPIToken struct {
	ID                 int     `json:"id"`
	Key                string  `json:"key"`
	Status             int     `json:"status"`
	Name               string  `json:"name"`
	CreatedTime        int64   `json:"created_time"`
	AccessedTime       int64   `json:"accessed_time"`
	ExpiredTime        int64   `json:"expired_time"`
	RemainQuota        int64   `json:"remain_quota"`
	UsedQuota          int64   `json:"used_quota"`
	UnlimitedQuota     bool    `json:"unlimited_quota"`
	ModelLimitsEnabled bool    `json:"model_limits_enabled"`
	ModelLimits        string  `json:"model_limits"`
	AllowIPs           *string `json:"allow_ips"`
	Group              string  `json:"group"`
	CrossGroupRetry    bool    `json:"cross_group_retry"`
}

func isNewAPIMaskedKey(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.Contains(s, "*") || strings.Contains(s, "...") || strings.Contains(s, "…")
}

func normalizeNewAPIPlaintextKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || isNewAPIMaskedKey(s) {
		return ""
	}
	if strings.HasPrefix(s, "sk-") {
		return s
	}
	return "sk-" + s
}

func normalizeNewAPIMaskedKey(raw string) (masked string, prefix string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if !strings.HasPrefix(s, "sk-") {
		s = "sk-" + s
	}
	idx := strings.IndexAny(s, "*…")
	if idx > 0 {
		prefix = s[:idx]
	}
	return s, prefix
}

func (t newAPIToken) toConnectorWithUnit(quotaPerUnit float64) connector.APIKey {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	var createdAt *time.Time
	if t.CreatedTime > 0 {
		v := time.Unix(t.CreatedTime, 0)
		createdAt = &v
	}
	var lastUsedAt *time.Time
	if t.AccessedTime > 0 {
		v := time.Unix(t.AccessedTime, 0)
		lastUsedAt = &v
	}
	allowIPs := ""
	if t.AllowIPs != nil {
		allowIPs = *t.AllowIPs
	}
	rawKey := strings.TrimSpace(t.Key)
	plainKey := ""
	maskedKey := ""
	keyPrefix := ""
	if rawKey != "" {
		if isNewAPIMaskedKey(rawKey) {
			maskedKey, keyPrefix = normalizeNewAPIMaskedKey(rawKey)
		} else {
			plainKey = normalizeNewAPIPlaintextKey(rawKey)
		}
	}
	// 统一转换为与 Sub2API 对齐的 USD 总额/已用口径：
	// NewAPI remain_quota 为剩余额度、used_quota 为已用额度（原始单位为 quota_per_unit，默认 500000=$1）。
	// 总额 = (remain + used) / unit，已用 = used / unit，从而 Remain = Quota - QuotaUsed = remain / unit。
	remainUSD := float64(max(t.RemainQuota, 0)) / quotaPerUnit
	usedUSD := float64(max(t.UsedQuota, 0)) / quotaPerUnit
	totalUSD := connector.Round4(remainUSD + usedUSD)
	if t.UnlimitedQuota {
		totalUSD = 0
	}
	return connector.APIKey{
		ID:                 int64(t.ID),
		Key:                plainKey,
		KeyMasked:          maskedKey,
		KeyPrefix:          keyPrefix,
		Name:               t.Name,
		Status:             newAPITokenStatusToString(t.Status),
		Group:              t.Group,
		Quota:              totalUSD,
		QuotaUsed:          connector.Round4(usedUSD),
		UnlimitedQuota:     t.UnlimitedQuota,
		ExpiredTime:        t.ExpiredTime,
		CreatedAt:          createdAt,
		LastUsedAt:         lastUsedAt,
		AllowIPs:           allowIPs,
		ModelLimitsEnabled: t.ModelLimitsEnabled,
		ModelLimits:        t.ModelLimits,
		CrossGroupRetry:    t.CrossGroupRetry,
	}
}

func buildNewAPICreateTokenWithUnit(req connector.APIKeyCreateRequest, quotaPerUnit float64) map[string]any {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	var remainQuota int64
	if req.RemainQuota != nil {
		remainQuota = int64(*req.RemainQuota)
	} else if req.Quota != nil && *req.Quota > 0 {
		remainQuota = int64(math.Round(*req.Quota * quotaPerUnit))
	}
	body := map[string]any{
		"name":                 strings.TrimSpace(req.Name),
		"expired_time":         valueOr(req.ExpiredTime, int64(-1)),
		"remain_quota":         remainQuota,
		"unlimited_quota":      valueOr(req.UnlimitedQuota, false),
		"model_limits_enabled": valueOr(req.ModelLimitsEnabled, false),
		"model_limits":         req.ModelLimits,
		"allow_ips":            req.AllowIPs,
		"group":                req.Group,
		"cross_group_retry":    valueOr(req.CrossGroupRetry, false),
	}
	if strings.TrimSpace(req.CustomKey) != "" {
		body["custom_key"] = strings.TrimSpace(req.CustomKey)
	}
	return body
}

func isNewAPIStatusOnlyUpdate(req connector.APIKeyUpdateRequest) bool {
	return req.Status != nil &&
		req.Name == nil &&
		req.Group == nil &&
		req.GroupID == nil &&
		req.RemainQuota == nil &&
		req.Quota == nil &&
		req.UnlimitedQuota == nil &&
		req.ExpiredTime == nil &&
		req.ExpiresAt == nil &&
		req.ModelLimitsEnabled == nil &&
		req.ModelLimits == nil &&
		req.AllowIPs == nil &&
		req.CrossGroupRetry == nil
}

func buildNewAPIUpdateTokenMerged(id int64, req connector.APIKeyUpdateRequest, existing *newAPIToken, quotaPerUnit float64) map[string]any {
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	body := map[string]any{"id": int(id)}
	if existing != nil {
		body["name"] = existing.Name
		body["status"] = existing.Status
		body["group"] = existing.Group
		body["remain_quota"] = existing.RemainQuota
		body["unlimited_quota"] = existing.UnlimitedQuota
		body["expired_time"] = existing.ExpiredTime
		body["model_limits_enabled"] = existing.ModelLimitsEnabled
		body["model_limits"] = existing.ModelLimits
		if existing.AllowIPs != nil {
			body["allow_ips"] = *existing.AllowIPs
		} else {
			body["allow_ips"] = ""
		}
		body["cross_group_retry"] = existing.CrossGroupRetry
	}
	if req.Name != nil {
		body["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Status != nil {
		body["status"] = newAPITokenStatusFromString(*req.Status)
	}
	if req.Group != nil {
		body["group"] = strings.TrimSpace(*req.Group)
	}
	if req.RemainQuota != nil {
		body["remain_quota"] = int64(*req.RemainQuota)
	} else if req.Quota != nil {
		body["remain_quota"] = int64(math.Round(math.Max(0, *req.Quota) * quotaPerUnit))
	}
	if req.UnlimitedQuota != nil {
		body["unlimited_quota"] = *req.UnlimitedQuota
	}
	if req.ExpiredTime != nil {
		body["expired_time"] = *req.ExpiredTime
	}
	if req.ModelLimitsEnabled != nil {
		body["model_limits_enabled"] = *req.ModelLimitsEnabled
	}
	if req.ModelLimits != nil {
		body["model_limits"] = *req.ModelLimits
	}
	if req.AllowIPs != nil {
		body["allow_ips"] = *req.AllowIPs
	}
	if req.CrossGroupRetry != nil {
		body["cross_group_retry"] = *req.CrossGroupRetry
	}
	return body
}

func decodeNewAPIWrite(body []byte, prefix string) error {
	_, err := decodeNewAPIWriteData(body, prefix)
	return err
}

func decodeNewAPIWriteData(body []byte, prefix string) (json.RawMessage, error) {
	var wrapped newapiResp
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("%s decode: %w", prefix, err)
	}
	if !wrapped.Success {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = newAPIStringFromRaw(wrapped.Data)
		}
		if msg == "" {
			msg = prefix + " failed"
		}
		return nil, errors.New(msg)
	}
	return wrapped.Data, nil
}

func newAPITokenStatusToString(status int) string {
	switch status {
	case 1:
		return "active"
	case 2:
		return "disabled"
	case 3:
		return "expired"
	case 4:
		return "quota_exhausted"
	default:
		return "unknown"
	}
}

func newAPITokenStatusFromString(status string) int {
	switch strings.TrimSpace(status) {
	case "active":
		return 1
	case "disabled":
		return 2
	case "expired":
		return 3
	case "quota_exhausted":
		return 4
	default:
		return 0
	}
}
