package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/go-resty/resty/v2"
)

func init() {
	Register(storage.NotifyDingTalk, func(raw string) (Notifier, error) { return newDingTalk(raw) })
}

type dingTalkConfig struct {
	WebhookURL string `json:"webhook_url"`
	Secret     string `json:"secret,omitempty"`
}

type dingTalk struct {
	cfg  dingTalkConfig
	http *resty.Client
}

func newDingTalk(raw string) (*dingTalk, error) {
	var cfg dingTalkConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	cfg.WebhookURL = strings.TrimSpace(cfg.WebhookURL)
	if cfg.WebhookURL == "" {
		return nil, errors.New("dingtalk webhook_url is required")
	}
	if _, err := outbound.ValidateOutboundURL(cfg.WebhookURL); err != nil {
		return nil, WrapPermanentError(fmt.Errorf("invalid dingtalk webhook_url: %w", err))
	}
	return &dingTalk{cfg: cfg, http: newNotifyHTTPClient()}, nil
}

func (d *dingTalk) Type() storage.NotificationChannelType { return storage.NotifyDingTalk }

func (d *dingTalk) SetProxy(proxyURL string) {
	setNotifyClientProxy(d.http, proxyURL)
}

func (d *dingTalk) Send(ctx context.Context, msg Message) error {
	if _, err := outbound.ValidateOutboundURL(d.cfg.WebhookURL); err != nil {
		return WrapPermanentError(err)
	}
	endpoint := d.cfg.WebhookURL
	if d.cfg.Secret != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return WrapPermanentError(fmt.Errorf("invalid dingtalk webhook_url: %w", err))
		}
		ts := time.Now().UnixMilli()
		stringToSign := fmt.Sprintf("%d\n%s", ts, d.cfg.Secret)
		mac := hmac.New(sha256.New, []byte(d.cfg.Secret))
		mac.Write([]byte(stringToSign))
		sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		q := parsed.Query()
		q.Set("timestamp", strconv.FormatInt(ts, 10))
		q.Set("sign", sign)
		parsed.RawQuery = q.Encode()
		endpoint = parsed.String()
	}
	resp, err := d.http.R().
		SetContext(ctx).
		SetBody(map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"title": msg.Subject,
				"text":  "### " + msg.Subject + "\n" + msg.Body,
			},
		}).
		Post(endpoint)
	if err != nil {
		return err
	}
	if resp.IsError() {
		return errors.New("dingtalk returned " + resp.Status())
	}
	return nil
}
