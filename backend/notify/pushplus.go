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
	Register(storage.NotifyPushPlus, func(raw string) (Notifier, error) { return newPushPlus(raw) })
}

const pushPlusEndpoint = "https://www.pushplus.plus/send"

type pushPlusConfig struct {
	Token string `json:"token"`
}

type pushPlus struct {
	cfg  pushPlusConfig
	http *resty.Client
}

func isValidPushPlusToken(token string) bool {
	if token == "" || len(token) > 256 {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

func newPushPlus(raw string) (*pushPlus, error) {
	var cfg pushPlusConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	cfg.Token = strings.TrimSpace(cfg.Token)
	if cfg.Token == "" {
		return nil, errors.New("pushplus token is required")
	}
	if !isValidPushPlusToken(cfg.Token) {
		return nil, WrapPermanentError(errors.New("pushplus token contains invalid characters"))
	}
	if _, err := outbound.ValidateOutboundURL(pushPlusEndpoint); err != nil {
		return nil, WrapPermanentError(fmt.Errorf("invalid pushplus endpoint: %w", err))
	}
	return &pushPlus{cfg: cfg, http: newNotifyHTTPClient()}, nil
}

func (p *pushPlus) Type() storage.NotificationChannelType { return storage.NotifyPushPlus }

func (p *pushPlus) SetProxy(proxyURL string) {
	setNotifyClientProxy(p.http, proxyURL)
}

func (p *pushPlus) Send(ctx context.Context, msg Message) error {
	if !isValidPushPlusToken(p.cfg.Token) {
		return WrapPermanentError(errors.New("pushplus token contains invalid characters"))
	}
	if _, err := outbound.ValidateOutboundURL(pushPlusEndpoint); err != nil {
		return WrapPermanentError(err)
	}
	resp, err := p.http.R().
		SetContext(ctx).
		SetBody(map[string]string{
			"token":    p.cfg.Token,
			"title":    msg.Subject,
			"content":  msg.Body,
			"template": "markdown",
		}).
		Post(pushPlusEndpoint)
	if err != nil {
		return err
	}
	if resp.IsError() {
		return errors.New("pushplus returned " + resp.Status())
	}

	var result struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return errors.New("pushplus returned invalid response")
	}
	if result.Code == nil || *result.Code != 200 {
		if result.Code != nil {
			if result.Msg != "" {
				return fmt.Errorf("pushplus returned %s: %s", fmt.Sprint(*result.Code), result.Msg)
			}
			return fmt.Errorf("pushplus returned code %d", *result.Code)
		}
		return errors.New("pushplus returned invalid response")
	}
	return nil
}
