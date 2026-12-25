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

// GroupModelPricing mirrors Sub2API's ChannelModelPricing JSON payload stored on groups.
// Advanced nested fields (intervals / time_pricing) are kept as raw JSON so untouched
// entries survive incremental merges without losing custom tiered or time-based rules.
type GroupModelPricing struct {
	ID                         int64              `json:"id,omitempty"`
	ChannelID                  int64              `json:"channel_id,omitempty"`
	Platform                   string             `json:"platform,omitempty"`
	Models                     []string           `json:"models"`
	BillingMode                string             `json:"billing_mode,omitempty"`
	InputPrice                 *float64           `json:"input_price,omitempty"`
	OutputPrice                *float64           `json:"output_price,omitempty"`
	CacheWritePrice            *float64           `json:"cache_write_price,omitempty"`
	CacheWrite1hPrice          *float64           `json:"cache_write_1h_price,omitempty"`
	CacheWrite12hPrice         *float64           `json:"cache_write_12h_price,omitempty"`
	CacheReadPrice             *float64           `json:"cache_read_price,omitempty"`
	FastMultiplier             *float64           `json:"fast_multiplier,omitempty"`
	FlexMultiplier             *float64           `json:"flex_multiplier,omitempty"`
	UltrafastMultiplier        *float64           `json:"ultrafast_multiplier,omitempty"`
	ReasoningEffortMultipliers map[string]float64 `json:"reasoning_effort_multipliers,omitempty"`
	ImageInputPrice            *float64           `json:"image_input_price,omitempty"`
	ImageOutputPrice           *float64           `json:"image_output_price,omitempty"`
	PerRequestPrice            *float64           `json:"per_request_price,omitempty"`
	Intervals                  json.RawMessage    `json:"intervals,omitempty"`
	TimePricing                json.RawMessage    `json:"time_pricing,omitempty"`
}

// LocalGroup summarizes one local Sub2API sales group managed from OPS.
type LocalGroup struct {
	ID               int64               `json:"id"`
	Name             string              `json:"name"`
	Description      string              `json:"description,omitempty"`
	Platform         string              `json:"platform,omitempty"`
	RateMultiplier   float64             `json:"rate_multiplier"`
	IsExclusive      bool                `json:"is_exclusive,omitempty"`
	Status           string              `json:"status,omitempty"`
	SubscriptionType string              `json:"subscription_type,omitempty"`
	ModelPricing     []GroupModelPricing `json:"model_pricing,omitempty"`
}

// LocalGroupAdminClient performs local Sub2API group CRUD over the Admin API.
type LocalGroupAdminClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func NewLocalGroupAdminClient() *LocalGroupAdminClient {
	baseURL := strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	return NewLocalGroupAdminClientWithConfig(baseURL, os.Getenv("SUB2API_ADMIN_API_KEY"), nil)
}

func NewLocalGroupAdminClientWithConfig(baseURL, apiKey string, client *http.Client) *LocalGroupAdminClient {
	if client == nil {
		client = &http.Client{
			Timeout:   15 * time.Second,
			Transport: connector.PooledTransport(),
		}
	}
	return &LocalGroupAdminClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		client:  client,
	}
}

func (c *LocalGroupAdminClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	if c == nil || c.baseURL == "" || c.apiKey == "" {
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
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("sub2api admin api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("read sub2api response: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = strconv.Itoa(resp.StatusCode)
		}
		return fmt.Errorf("sub2api admin api HTTP %d: %s", resp.StatusCode, msg)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode sub2api response: %w", err)
		}
	}
	return nil
}

func (c *LocalGroupAdminClient) ListLocalGroups(ctx context.Context) ([]LocalGroup, error) {
	var resp struct {
		Data []LocalGroup `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/admin/groups/all?include_inactive=true", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return []LocalGroup{}, nil
	}
	return resp.Data, nil
}

func (c *LocalGroupAdminClient) GetLocalGroup(ctx context.Context, id int64) (*LocalGroup, error) {
	if id <= 0 {
		return nil, errors.New("invalid local group id")
	}
	var resp struct {
		Data LocalGroup `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/groups/%d", id), nil, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

func (c *LocalGroupAdminClient) UpdateLocalGroupModelPricing(ctx context.Context, id int64, pricing []GroupModelPricing) (*LocalGroup, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if id <= 0 {
		return nil, errors.New("invalid local group id")
	}
	if pricing == nil {
		pricing = []GroupModelPricing{}
	}
	return c.UpdateLocalGroup(ctx, id, map[string]any{
		"model_pricing": pricing,
	})
}

func (c *LocalGroupAdminClient) CreateLocalGroup(ctx context.Context, payload map[string]any) (*LocalGroup, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	var resp struct {
		Data LocalGroup `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/admin/groups", payload, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

func (c *LocalGroupAdminClient) UpdateLocalGroup(ctx context.Context, id int64, payload map[string]any) (*LocalGroup, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if id <= 0 {
		return nil, errors.New("invalid local group id")
	}
	var resp struct {
		Data LocalGroup `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d", id), payload, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

func (c *LocalGroupAdminClient) DeleteLocalGroup(ctx context.Context, id int64) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	if id <= 0 {
		return errors.New("invalid local group id")
	}
	return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/admin/groups/%d", id), nil, nil)
}
