package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/go-resty/resty/v2"
)

func init() {
	Register(storage.NotifyWecom, func(raw string) (Notifier, error) { return newWecom(raw) })
}

type wecomConfig struct {
	WebhookURL string `json:"webhook_url"`
}

type wecom struct {
	cfg  wecomConfig
	http *resty.Client
}

func newWecom(raw string) (*wecom, error) {
	var cfg wecomConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	cfg.WebhookURL = strings.TrimSpace(cfg.WebhookURL)
	if cfg.WebhookURL == "" {
		return nil, errors.New("wecom webhook_url is required")
	}
	if _, err := outbound.ValidateOutboundURL(cfg.WebhookURL); err != nil {
		return nil, WrapPermanentError(fmt.Errorf("invalid wecom webhook_url: %w", err))
	}
	return &wecom{cfg: cfg, http: newNotifyHTTPClient()}, nil
}

func (w *wecom) Type() storage.NotificationChannelType { return storage.NotifyWecom }

func (w *wecom) SetProxy(proxyURL string) {
	setNotifyClientProxy(w.http, proxyURL)
}

func (w *wecom) Send(ctx context.Context, msg Message) error {
	if _, err := outbound.ValidateOutboundURL(w.cfg.WebhookURL); err != nil {
		return WrapPermanentError(err)
	}
	resp, err := w.http.R().
		SetContext(ctx).
		SetBody(map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"content": "**" + msg.Subject + "**\n" + msg.Body,
			},
		}).
		Post(w.cfg.WebhookURL)
	if err != nil {
		return err
	}
	if resp.IsError() {
		return errors.New("wecom returned " + resp.Status())
	}
	return nil
}
