package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func stubJSONResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestPushPlusConfigValidation(t *testing.T) {
	p, err := newPushPlus(`{"token":"  abc123  "}`)
	if err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
	if p.cfg.Token != "abc123" {
		t.Fatalf("token not trimmed: %q", p.cfg.Token)
	}
	if p.Type() != "pushplus" {
		t.Fatalf("unexpected type %q", p.Type())
	}

	for _, raw := range []string{`{}`, `{"token":"   "}`, `{"token":"abc 123"}`} {
		if _, err := newPushPlus(raw); err == nil {
			t.Fatalf("expected invalid config for %s", raw)
		}
	}
}

func TestPushPlusSend(t *testing.T) {
	p, err := newPushPlus(`{"token":"token-123"}`)
	if err != nil {
		t.Fatalf("newPushPlus: %v", err)
	}
	p.http = resty.New().SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != pushPlusEndpoint {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		var payload map[string]string
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		if payload["token"] != "token-123" || payload["title"] != "告警" || payload["content"] != "正文" || payload["template"] != "markdown" {
			t.Fatalf("unexpected payload: %#v", payload)
		}
		return stubJSONResponse(http.StatusOK, `{"code":200,"msg":"请求成功","data":"ok"}`), nil
	}))

	if err := p.Send(context.Background(), Message{Subject: "告警", Body: "正文"}); err != nil {
		t.Fatalf("send: %v", err)
	}

	p.http.SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return stubJSONResponse(http.StatusOK, `{"code":900,"msg":"token无效"}`), nil
	}))
	if err := p.Send(context.Background(), Message{Subject: "告警", Body: "正文"}); err == nil || !strings.Contains(err.Error(), "900") || !strings.Contains(err.Error(), "token无效") {
		t.Fatalf("expected provider error, got %v", err)
	}

	p.http.SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return stubJSONResponse(http.StatusOK, `not-json`), nil
	}))
	if err := p.Send(context.Background(), Message{Subject: "告警", Body: "正文"}); err == nil {
		t.Fatalf("expected invalid response error")
	}
}

func TestServerChanConfigValidation(t *testing.T) {
	s, err := newServerChan(`{"sendkey":" SCT123456Tabcdef "}`)
	if err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
	if s.cfg.SendKey != "SCT123456Tabcdef" {
		t.Fatalf("sendkey not trimmed: %q", s.cfg.SendKey)
	}
	if s.Type() != "serverchan" {
		t.Fatalf("unexpected type %q", s.Type())
	}
	if got := serverChanEndpoint("SCT123456Tabcdef"); got != "https://sctapi.ftqq.com/SCT123456Tabcdef.send" {
		t.Fatalf("unexpected endpoint %q", got)
	}

	for _, raw := range []string{`{}`, `{"sendkey":"   "}`, `{"sendkey":"abc"}`, `{"sendkey":"../evil"}`, `{"sendkey":"SCT 1234"}`} {
		if _, err := newServerChan(raw); err == nil {
			t.Fatalf("expected invalid config for %s", raw)
		}
	}
}

func TestServerChanSend(t *testing.T) {
	s, err := newServerChan(`{"sendkey":"SCT123456Tabcdef"}`)
	if err != nil {
		t.Fatalf("newServerChan: %v", err)
	}
	s.http = resty.New().SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://sctapi.ftqq.com/SCT123456Tabcdef.send" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			t.Fatalf("parse form: %v", err)
		}
		if form.Get("title") != "告警" || form.Get("desp") != "正文" {
			t.Fatalf("unexpected form: %#v", form)
		}
		return stubJSONResponse(http.StatusOK, `{"code":0,"message":"","data":{"pushid":"1"}}`), nil
	}))

	if err := s.Send(context.Background(), Message{Subject: "告警", Body: "正文"}); err != nil {
		t.Fatalf("send: %v", err)
	}

	s.http.SetTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return stubJSONResponse(http.StatusOK, `{"code":40001,"message":"bad key"}`), nil
	}))
	if err := s.Send(context.Background(), Message{Subject: "告警", Body: "正文"}); err == nil || !strings.Contains(err.Error(), "40001") || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("expected provider error, got %v", err)
	}
}
