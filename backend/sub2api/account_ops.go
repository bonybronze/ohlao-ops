package sub2api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

var (
	// ErrForbidden indicates the configured Sub2API Admin API Key lacks permission
	// for the requested route (for example, a restricted Scoped Admin Key).
	ErrForbidden = errors.New("sub2api admin api forbidden")
)

// AdminKeyCapabilities summarizes which read-only Admin API capabilities were
// verified for the configured Sub2API Admin API Key.
type AdminKeyCapabilities struct {
	ScopedKey         bool   `json:"scoped_key"`
	GroupsRead        bool   `json:"groups_read"`
	AccountsRead      bool   `json:"accounts_read"`
	AccountHealthRead bool   `json:"account_health_read"`
	Summary           string `json:"summary,omitempty"`
}

// AccountOpsClient calls Sub2API Admin API endpoints for account recovery,
// health snapshots, anti-ban doctor checks, and key capability probing.
type AccountOpsClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func NewAccountOpsClient() *AccountOpsClient {
	baseURL := strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	return NewAccountOpsClientWithConfig(baseURL, os.Getenv("SUB2API_ADMIN_API_KEY"), nil)
}

func NewAccountOpsClientWithConfig(baseURL, apiKey string, client *http.Client) *AccountOpsClient {
	if client == nil {
		client = &http.Client{
			Timeout:   20 * time.Second,
			Transport: connector.PooledTransport(),
		}
	}
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	for _, suffix := range []string{"/api/v1", "/v1"} {
		if strings.HasSuffix(trimmed, suffix) {
			trimmed = strings.TrimSuffix(trimmed, suffix)
			break
		}
	}
	return &AccountOpsClient{
		baseURL: trimmed,
		apiKey:  strings.TrimSpace(apiKey),
		client:  client,
	}
}

func (c *AccountOpsClient) doRaw(ctx context.Context, method, path string, body any) (int, []byte, error) {
	if c == nil || c.baseURL == "" || c.apiKey == "" {
		return 0, nil, errors.New("Sub2API Admin API 端点或密钥未配置")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("sub2api admin api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read sub2api response: %w", err)
	}
	return resp.StatusCode, raw, nil
}

func (c *AccountOpsClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	status, raw, err := c.doRaw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, strings.TrimSpace(string(raw)))
	}
	if status == http.StatusForbidden {
		return fmt.Errorf("%w: %s", ErrForbidden, extractAdminAPIErrorMessage(status, raw))
	}
	if status < 200 || status >= 300 {
		msg := extractAdminAPIErrorMessage(status, raw)
		if msg == "" {
			msg = strconv.Itoa(status)
		}
		return fmt.Errorf("sub2api admin api HTTP %d: %s", status, msg)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode sub2api response: %w", err)
		}
	}
	return nil
}

func (c *AccountOpsClient) ClearAccountError(ctx context.Context, accountID int64) (json.RawMessage, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("invalid account id")
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/clear-error", accountID), map[string]any{}, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func (c *AccountOpsClient) ClearAccountRateLimit(ctx context.Context, accountID int64) (json.RawMessage, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("invalid account id")
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/clear-rate-limit", accountID), map[string]any{}, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func (c *AccountOpsClient) RecoverAccountState(ctx context.Context, accountID int64) (json.RawMessage, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, errors.New("invalid account id")
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/recover-state", accountID), map[string]any{}, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func (c *AccountOpsClient) ClearTempUnschedulable(ctx context.Context, accountID int64) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if accountID <= 0 {
		return errors.New("invalid account id")
	}
	return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/admin/accounts/%d/temp-unschedulable", accountID), nil, nil)
}

func (c *AccountOpsClient) GetAccountHealthSnapshot(ctx context.Context) (json.RawMessage, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/admin/account-health", nil, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func (c *AccountOpsClient) GetAntiBanDoctor(ctx context.Context) (json.RawMessage, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/admin/account-health/anti-ban-doctor", nil, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

func (c *AccountOpsClient) IsolateAccountHealth(ctx context.Context, accountID int64) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if accountID <= 0 {
		return errors.New("invalid account id")
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/account-health/%d/isolate", accountID), map[string]any{}, nil)
}

func (c *AccountOpsClient) ResumeAccountHealth(ctx context.Context, accountID int64) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if accountID <= 0 {
		return errors.New("invalid account id")
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/account-health/%d/resume", accountID), map[string]any{}, nil)
}

// ProbeAdminKeyCapabilities performs read-only checks to determine whether the
// key is a restricted Scoped Admin Key and which OPS capabilities are unlocked.
func (c *AccountOpsClient) ProbeAdminKeyCapabilities(ctx context.Context, groupsReadOK bool) AdminKeyCapabilities {
	caps := AdminKeyCapabilities{
		ScopedKey:  strings.HasPrefix(c.apiKey, "adm_sc_"),
		GroupsRead: groupsReadOK,
	}
	if status, _, err := c.doRaw(ctx, http.MethodGet, "/api/v1/admin/accounts?page=1&page_size=1", nil); err == nil && status >= 200 && status < 300 {
		caps.AccountsRead = true
	}
	if status, _, err := c.doRaw(ctx, http.MethodGet, "/api/v1/admin/account-health", nil); err == nil && status >= 200 && status < 300 {
		caps.AccountHealthRead = true
	}
	switch {
	case caps.ScopedKey && !caps.AccountHealthRead:
		caps.Summary = "检测到受限 Scope Key（adm_sc_）：账号运维/只读监控可用；本地分组改倍率、自动调价、测活与防封体检需全局 Admin Key 或开启 FullAccess 的受限 Key"
	case caps.ScopedKey && caps.AccountHealthRead:
		caps.Summary = "检测到全权受限 Key（adm_sc_ FullAccess）：已覆盖账号自愈、健康分体检与分组运维能力"
	case !caps.AccountHealthRead && caps.AccountsRead:
		caps.Summary = "Admin API 已连通；当前 Sub2API 版本未开启账号健康分接口（基础推送与调度均不受影响）"
	case caps.GroupsRead && caps.AccountsRead && caps.AccountHealthRead:
		caps.Summary = "全功能权限就绪（含分组管理、账号自愈与健康分体检）"
	}
	return caps
}
