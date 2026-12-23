package sub2api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

// CreateAccountRequest maps directly to Sub2API POST /api/v1/admin/accounts payload.
type CreateAccountRequest struct {
	Name                    string         `json:"name"`
	Notes                   *string        `json:"notes,omitempty"`
	Platform                string         `json:"platform"`
	Type                    string         `json:"type"`
	Credentials             map[string]any `json:"credentials"`
	Extra                   map[string]any `json:"extra,omitempty"`
	ProxyID                 *int64         `json:"proxy_id,omitempty"`
	Concurrency             int            `json:"concurrency"`
	Priority                int            `json:"priority"`
	RateMultiplier          *float64       `json:"rate_multiplier,omitempty"`
	LoadFactor              *int           `json:"load_factor,omitempty"`
	GroupIDs                []int64        `json:"group_ids,omitempty"`
	ExpiresAt               *int64         `json:"expires_at,omitempty"`
	AutoPauseOnExpired      *bool          `json:"auto_pause_on_expired,omitempty"`
	ProbeEnabled            *bool          `json:"upstream_billing_probe_enabled,omitempty"`
	GroupSyncEnabled        *bool          `json:"upstream_billing_group_sync_enabled,omitempty"`
	ConfirmMixedChannelRisk *bool          `json:"confirm_mixed_channel_risk,omitempty"`
}

// AdminAccount captures the Sub2API Admin account summary returned on create/update.
type AdminAccount struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Platform       string   `json:"platform"`
	Type           string   `json:"type"`
	Status         string   `json:"status"`
	Schedulable    bool     `json:"schedulable"`
	ProxyID        *int64   `json:"proxy_id,omitempty"`
	Concurrency    int      `json:"concurrency"`
	Priority       int      `json:"priority"`
	RateMultiplier *float64 `json:"rate_multiplier,omitempty"`
	GroupIDs       []int64  `json:"group_ids,omitempty"`
	Notes          *string  `json:"notes,omitempty"`
}

// MixedChannelConflictError indicates Sub2API returned 409 mixed_channel_warning.
type MixedChannelConflictError struct {
	Code    string
	Message string
}

func (e *MixedChannelConflictError) Error() string {
	if e == nil {
		return "mixed_channel_warning"
	}
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	return "存在混合渠道风险，请确认后再绑定分组"
}

// AccountAdminClient mutates Sub2API accounts exclusively via Sub2API Admin HTTP API.
type AccountAdminClient interface {
	CreateAccount(ctx context.Context, req CreateAccountRequest, idempotencyKey string) (*AdminAccount, error)
	UpdateAccountGroups(ctx context.Context, accountID int64, groupIDs []int64, confirmMixedChannel bool) (*AdminAccount, error)
	RenameAccount(ctx context.Context, accountID int64, name string) (*AdminAccount, error)
	SetAccountStatus(ctx context.Context, accountID int64, status string, groupIDs *[]int64) (*AdminAccount, error)
	DeleteAccount(ctx context.Context, accountID int64) error
}

type httpAccountAdminClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewAccountAdminClient builds a Sub2API HTTP Admin API client for account lifecycle writes.
func NewAccountAdminClient(baseURL, adminAPIKey string, client *http.Client) AccountAdminClient {
	if client == nil {
		client = &http.Client{
			Timeout:   12 * time.Second,
			Transport: connector.PooledTransport(),
		}
	}
	return &httpAccountAdminClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(adminAPIKey),
		client:  client,
	}
}

func (c *httpAccountAdminClient) CreateAccount(ctx context.Context, req CreateAccountRequest, idempotencyKey string) (*AdminAccount, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("账号名称不能为空")
	}
	if strings.TrimSpace(req.Platform) == "" {
		return nil, errors.New("账号平台不能为空")
	}
	if strings.TrimSpace(req.Type) == "" {
		req.Type = "apikey"
	}
	var resp struct {
		Data AdminAccount `json:"data"`
	}
	headers := map[string]string{}
	if trimmedKey := strings.TrimSpace(idempotencyKey); trimmedKey != "" {
		headers["Idempotency-Key"] = trimmedKey
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/admin/accounts", req, headers, &resp); err != nil {
		return nil, err
	}
	out := resp.Data
	return &out, nil
}

func (c *httpAccountAdminClient) UpdateAccountGroups(ctx context.Context, accountID int64, groupIDs []int64, confirmMixedChannel bool) (*AdminAccount, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("账号 ID 无效")
	}
	safeIDs := make([]int64, 0, len(groupIDs))
	seen := make(map[int64]bool, len(groupIDs))
	for _, gid := range groupIDs {
		if gid > 0 && !seen[gid] {
			seen[gid] = true
			safeIDs = append(safeIDs, gid)
		}
	}
	payload := map[string]any{
		"group_ids": safeIDs,
	}
	if confirmMixedChannel {
		payload["confirm_mixed_channel_risk"] = true
	}
	var resp struct {
		Data AdminAccount `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), payload, nil, &resp); err != nil {
		return nil, err
	}
	out := resp.Data
	return &out, nil
}

// RenameAccount updates only the account display name via the admin API.
func (c *httpAccountAdminClient) RenameAccount(ctx context.Context, accountID int64, name string) (*AdminAccount, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("账号 ID 无效")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, errors.New("账号名称不能为空")
	}
	payload := map[string]any{"name": trimmed}
	var resp struct {
		Data AdminAccount `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), payload, nil, &resp); err != nil {
		return nil, err
	}
	out := resp.Data
	return &out, nil
}

func (c *httpAccountAdminClient) SetAccountStatus(ctx context.Context, accountID int64, status string, groupIDs *[]int64) (*AdminAccount, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("账号 ID 无效")
	}
	trimmedStatus := strings.TrimSpace(status)
	if trimmedStatus != "active" && trimmedStatus != "inactive" && trimmedStatus != "error" {
		return nil, errors.New("账号状态无效")
	}
	payload := map[string]any{
		"status": trimmedStatus,
	}
	if groupIDs != nil {
		safeIDs := make([]int64, 0, len(*groupIDs))
		for _, gid := range *groupIDs {
			if gid > 0 {
				safeIDs = append(safeIDs, gid)
			}
		}
		payload["group_ids"] = safeIDs
	}
	var resp struct {
		Data AdminAccount `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), payload, nil, &resp); err != nil {
		return nil, err
	}
	out := resp.Data
	return &out, nil
}

func (c *httpAccountAdminClient) DeleteAccount(ctx context.Context, accountID int64) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if accountID <= 0 {
		return errors.New("账号 ID 无效")
	}
	return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), nil, nil, nil)
}

func (c *httpAccountAdminClient) doJSON(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	if c.baseURL == "" || c.apiKey == "" {
		return errors.New("Sub2API Admin API 端点或密钥未配置")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("sub2api admin api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read sub2api response: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, extractAdminAPIErrorMessage(resp.StatusCode, respBytes))
	}
	if resp.StatusCode == http.StatusConflict {
		var conflict struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(respBytes, &conflict) == nil && (strings.Contains(conflict.Error, "mixed_channel") || strings.Contains(conflict.Message, "mixed_channel")) {
			return &MixedChannelConflictError{
				Code:    conflict.Error,
				Message: conflict.Message,
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("sub2api admin api HTTP %d: %s", resp.StatusCode, extractAdminAPIErrorMessage(resp.StatusCode, respBytes))
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode sub2api response: %w", err)
		}
	}
	return nil
}

func extractAdminAPIErrorMessage(status int, raw []byte) string {
	var parsed struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		if strings.TrimSpace(parsed.Message) != "" {
			return strings.TrimSpace(parsed.Message)
		}
		if strings.TrimSpace(parsed.Error) != "" {
			return strings.TrimSpace(parsed.Error)
		}
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" {
		return trimmed
	}
	return strconv.Itoa(status)
}

// ImportStandby explicitly opts out of the normal default-group binding.
// Never retry via CreateAccount: that endpoint can assign live traffic.
func (c *httpAccountAdminClient) ImportStandby(ctx context.Context, req CreateAccountRequest, id string) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if len(req.GroupIDs) > 0 || id == "" || req.Type != "apikey" {
		return errors.New("invalid standby request")
	}
	body := map[string]any{"skip_default_group_bind": true, "assign_random_proxy": false, "group_ids": []int64{}, "data": map[string]any{"type": "sub2api-data", "version": 1, "exported_at": time.Now().UTC().Format(time.RFC3339), "proxies": []any{}, "accounts": []CreateAccountRequest{req}}}
	var result struct {
		Data struct {
			Created int `json:"account_created"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/admin/accounts/data", body, map[string]string{"Idempotency-Key": id}, &result); err != nil {
		return err
	}
	if result.Data.Created != 1 {
		return errors.New("standby import not confirmed")
	}
	return nil
}
