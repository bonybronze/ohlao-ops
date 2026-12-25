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

type adminHTTPClient struct {
	baseURL       string
	apiKey        string
	client        *http.Client
	maxBodyBytes  int64
	missingCfgErr string
}

func envAdminBaseURL() string {
	if u := strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL")); u != "" {
		return u
	}
	return strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
}

func envAdminAPIKey() string {
	return strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY"))
}

func normalizeAdminBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, suffix := range []string{"/api/v1", "/v1"} {
		if strings.HasSuffix(trimmed, suffix) {
			return strings.TrimSuffix(trimmed, suffix)
		}
	}
	return trimmed
}

func newAdminHTTPClient(baseURL, apiKey string, client *http.Client, defaultTimeout time.Duration, maxBodyBytes int64, missingCfgErr string) adminHTTPClient {
	if client == nil {
		client = &http.Client{
			Timeout:   defaultTimeout,
			Transport: connector.PooledTransport(),
		}
	}
	if maxBodyBytes <= 0 {
		maxBodyBytes = 2 << 20
	}
	if missingCfgErr == "" {
		missingCfgErr = "Sub2API Admin API 端点或密钥未配置"
	}
	return adminHTTPClient{
		baseURL:       normalizeAdminBaseURL(baseURL),
		apiKey:        strings.TrimSpace(apiKey),
		client:        client,
		maxBodyBytes:  maxBodyBytes,
		missingCfgErr: missingCfgErr,
	}
}

func (c *adminHTTPClient) doRaw(ctx context.Context, method, path string, body any, headers map[string]string) (int, []byte, error) {
	if c == nil || c.baseURL == "" || c.apiKey == "" {
		msg := "Sub2API Admin API 端点或密钥未配置"
		if c != nil && c.missingCfgErr != "" {
			msg = c.missingCfgErr
		}
		return 0, nil, errors.New(msg)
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
	for k, v := range headers {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("sub2api admin api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBodyBytes))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read sub2api response: %w", err)
	}
	return resp.StatusCode, raw, nil
}

func (c *adminHTTPClient) doJSON(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	status, raw, err := c.doRaw(ctx, method, path, body, headers)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, extractAdminAPIErrorMessage(status, raw))
	}
	if status == http.StatusForbidden {
		return fmt.Errorf("%w: %s", ErrForbidden, extractAdminAPIErrorMessage(status, raw))
	}
	if status == http.StatusConflict {
		var conflict struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &conflict) == nil && (strings.Contains(conflict.Error, "mixed_channel") || strings.Contains(conflict.Message, "mixed_channel")) {
			return &MixedChannelConflictError{
				Code:    conflict.Error,
				Message: conflict.Message,
			}
		}
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("sub2api admin api HTTP %d: %s", status, extractAdminAPIErrorMessage(status, raw))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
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
