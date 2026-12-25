package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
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
	adminHTTPClient
}

func NewAccountOpsClient() *AccountOpsClient {
	return NewAccountOpsClientWithConfig(envAdminBaseURL(), envAdminAPIKey(), nil)
}

func NewAccountOpsClientWithConfig(baseURL, apiKey string, client *http.Client) *AccountOpsClient {
	return &AccountOpsClient{
		adminHTTPClient: newAdminHTTPClient(baseURL, apiKey, client, 20*time.Second, 4<<20, ""),
	}
}

func (c *AccountOpsClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	if c == nil {
		return errors.New("Sub2API Admin API 端点或密钥未配置")
	}
	return c.adminHTTPClient.doJSON(ctx, method, path, body, nil, out)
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
	if status, _, err := c.doRaw(ctx, http.MethodGet, "/api/v1/admin/accounts?page=1&page_size=1", nil, nil); err == nil && status >= 200 && status < 300 {
		caps.AccountsRead = true
	}
	if status, _, err := c.doRaw(ctx, http.MethodGet, "/api/v1/admin/account-health", nil, nil); err == nil && status >= 200 && status < 300 {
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
