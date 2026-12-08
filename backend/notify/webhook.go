package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/go-resty/resty/v2"
)

func init() {
	Register(storage.NotifyWebhook, func(raw string) (Notifier, error) { return newWebhook(raw) })
}

type webhookConfig struct {
	URL           string            `json:"url"`
	Method        string            `json:"method,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	PayloadFormat string            `json:"payload_format,omitempty"` // ""|"default" | "ops_bot" | "custom_json"
	BodyTemplate  string            `json:"body_template,omitempty"`
	Source        string            `json:"source,omitempty"`
	Channel       string            `json:"channel,omitempty"`
	Target        string            `json:"target,omitempty"`
	Mode          string            `json:"mode,omitempty"` // "direct" | "persona"
}

type webhook struct {
	cfg  webhookConfig
	http *resty.Client
}

func validateWebhookMethod(raw string) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if method == "" {
		return http.MethodPost, nil
	}
	switch method {
	case http.MethodPost, http.MethodPut:
		return method, nil
	default:
		return "", fmt.Errorf("unsupported webhook method %q: only POST and PUT are allowed", raw)
	}
}

func newWebhook(raw string) (*webhook, error) {
	var cfg webhookConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	if _, err := outbound.ValidateOutboundURL(cfg.URL); err != nil {
		return nil, fmt.Errorf("invalid webhook url: %w", err)
	}
	method, err := validateWebhookMethod(cfg.Method)
	if err != nil {
		return nil, err
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Method = method
	format := strings.ToLower(strings.TrimSpace(cfg.PayloadFormat))
	if format == "custom_json" && strings.TrimSpace(cfg.BodyTemplate) == "" {
		return nil, errors.New("body_template is required when payload_format is custom_json")
	}
	return &webhook{cfg: cfg, http: newNotifyHTTPClient()}, nil
}

func (w *webhook) Type() storage.NotificationChannelType { return storage.NotifyWebhook }

func (w *webhook) SetProxy(proxyURL string) {
	setNotifyClientProxy(w.http, proxyURL)
}

func inferSeverity(msg Message) string {
	switch strings.ToLower(strings.TrimSpace(msg.Severity)) {
	case SeverityP0:
		return "critical"
	case SeverityP1:
		return "warning"
	case SeverityP2:
		return "info"
	}
	if msg.Extra != nil {
		if raw, ok := msg.Extra["severity"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(raw)) {
			case "critical", "high", "error":
				return "critical"
			case "warning", "warn":
				return "warning"
			case "info":
				return "info"
			}
		}
	}
	switch msg.Event {
	case storage.EventSecurityTrafficAttack,
		storage.EventSecurityFundAnomaly,
		storage.EventRateMarginInverted,
		storage.EventActiveGroupBalanceRisk,
		storage.EventRealCostSurgePaused,
		storage.EventAutopilotBlastBreaker,
		storage.EventRateGuardPaused:
		return "critical"
	case storage.EventSecurityAlert,
		storage.EventBalanceLow,
		storage.EventBalanceBurnRateHigh,
		storage.EventSchedulerKeyErrorRateHigh,
		storage.EventUpstreamKeyInvalidated,
		storage.EventGroupRedundancyDegraded,
		storage.EventModelCatalogDrift,
		storage.EventArbitrageOpportunity,
		storage.EventAutopilotStandbyPromoted,
		storage.EventLoginFailed,
		storage.EventCaptchaFailed,
		storage.EventMonitorFailed,
		storage.EventSubscriptionDailyLow,
		storage.EventSubscriptionWeeklyLow,
		storage.EventSubscriptionMonthlyLow,
		storage.EventSubscriptionExpiring:
		return "warning"
	default:
		return "info"
	}
}

func jsonStringContent(s string) string {
	b, _ := json.Marshal(s)
	if len(b) >= 2 {
		return string(b[1 : len(b)-1])
	}
	return ""
}

func (w *webhook) buildPayload(msg Message) (any, error) {
	format := strings.ToLower(strings.TrimSpace(w.cfg.PayloadFormat))
	source := strings.TrimSpace(w.cfg.Source)
	if source == "" {
		source = "ohlao-ops"
	}
	severity := inferSeverity(msg)

	switch format {
	case "ops_bot":
		mode := strings.ToLower(strings.TrimSpace(w.cfg.Mode))
		if mode != "persona" {
			mode = "direct"
		}
		payload := map[string]any{
			"severity": severity,
			"title":    msg.Subject,
			"body":     msg.Body,
			"source":   source,
			"mode":     mode,
		}
		if ch := strings.TrimSpace(w.cfg.Channel); ch != "" {
			payload["channel"] = ch
		}
		if tgt := strings.TrimSpace(w.cfg.Target); tgt != "" {
			payload["target"] = tgt
		}
		return payload, nil
	case "custom_json":
		tpl := strings.TrimSpace(w.cfg.BodyTemplate)
		if tpl == "" {
			return nil, errors.New("webhook body_template is empty")
		}
		replacer := strings.NewReplacer(
			"{{event}}", jsonStringContent(string(msg.Event)),
			"{{severity}}", jsonStringContent(severity),
			"{{title}}", jsonStringContent(msg.Subject),
			"{{subject}}", jsonStringContent(msg.Subject),
			"{{body}}", jsonStringContent(msg.Body),
			"{{source}}", jsonStringContent(source),
		)
		rendered := replacer.Replace(tpl)
		if !json.Valid([]byte(rendered)) {
			return nil, fmt.Errorf("rendered webhook custom_json is not valid JSON")
		}
		return json.RawMessage(rendered), nil
	default:
		return map[string]any{
			"event":   msg.Event,
			"subject": msg.Subject,
			"body":    msg.Body,
			"extra":   msg.Extra,
		}, nil
	}
}

func (w *webhook) Send(ctx context.Context, msg Message) error {
	if _, err := outbound.ValidateOutboundURL(w.cfg.URL); err != nil {
		return WrapPermanentError(err)
	}
	method, err := validateWebhookMethod(w.cfg.Method)
	if err != nil {
		return WrapPermanentError(err)
	}
	payload, err := w.buildPayload(msg)
	if err != nil {
		return err
	}
	req := w.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(payload)
	for k, v := range w.cfg.Headers {
		req.SetHeader(k, v)
	}
	resp, err := req.Execute(method, w.cfg.URL)
	if err != nil {
		return err
	}
	if resp.IsError() {
		err := errors.New("webhook returned " + resp.Status())
		code := resp.StatusCode()
		if code >= 400 && code < 500 && code != http.StatusRequestTimeout && code != http.StatusTooManyRequests {
			return WrapPermanentError(err)
		}
		return err
	}
	return nil
}
