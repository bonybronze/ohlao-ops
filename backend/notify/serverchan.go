package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/go-resty/resty/v2"
)

func init() {
	Register(storage.NotifyServerChan, func(raw string) (Notifier, error) { return newServerChan(raw) })
}

type serverChanConfig struct {
	SendKey string `json:"sendkey"`
}

type serverChan struct {
	cfg  serverChanConfig
	http *resty.Client
}

func isValidServerChanSendKey(sendKey string) bool {
	if len(sendKey) < 4 || len(sendKey) > 128 {
		return false
	}
	for i := 0; i < len(sendKey); i++ {
		c := sendKey[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func serverChanEndpoint(sendKey string) string {
	return "https://sctapi.ftqq.com/" + url.PathEscape(sendKey) + ".send"
}

func newServerChan(raw string) (*serverChan, error) {
	var cfg serverChanConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	cfg.SendKey = strings.TrimSpace(cfg.SendKey)
	if cfg.SendKey == "" {
		return nil, errors.New("serverchan sendkey is required")
	}
	if !isValidServerChanSendKey(cfg.SendKey) {
		return nil, WrapPermanentError(errors.New("serverchan sendkey contains invalid characters"))
	}
	if _, err := outbound.ValidateOutboundURL(serverChanEndpoint(cfg.SendKey)); err != nil {
		return nil, WrapPermanentError(fmt.Errorf("invalid serverchan endpoint: %w", err))
	}
	return &serverChan{cfg: cfg, http: newNotifyHTTPClient()}, nil
}

func (s *serverChan) Type() storage.NotificationChannelType { return storage.NotifyServerChan }

func (s *serverChan) SetProxy(proxyURL string) {
	setNotifyClientProxy(s.http, proxyURL)
}

func (s *serverChan) Send(ctx context.Context, msg Message) error {
	if !isValidServerChanSendKey(s.cfg.SendKey) {
		return WrapPermanentError(errors.New("serverchan sendkey contains invalid characters"))
	}
	endpoint := serverChanEndpoint(s.cfg.SendKey)
	if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
		return WrapPermanentError(err)
	}
	resp, err := s.http.R().
		SetContext(ctx).
		SetFormData(map[string]string{
			"title": msg.Subject,
			"desp":  msg.Body,
		}).
		Post(endpoint)
	if err != nil {
		return err
	}
	if resp.IsError() {
		return errors.New("serverchan returned " + resp.Status())
	}

	var result struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return errors.New("serverchan returned invalid response")
	}
	if result.Code == nil || *result.Code != 0 {
		if result.Code != nil {
			if result.Message != "" {
				return fmt.Errorf("serverchan returned %s: %s", fmt.Sprint(*result.Code), result.Message)
			}
			return fmt.Errorf("serverchan returned code %d", *result.Code)
		}
		return errors.New("serverchan returned invalid response")
	}
	return nil
}
