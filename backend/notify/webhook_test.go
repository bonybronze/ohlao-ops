package notify

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestWebhookOpsBotFormatAndHeaders(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	var gotHeader string
	var gotPayload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Ops-Notify-Token")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfgJSON := `{"url":"` + srv.URL + `","headers":{"X-Ops-Notify-Token":"secret-ops-token"},"payload_format":"ops_bot","source":"ohlao-ops-test","mode":"persona","channel":"qq","target":"12345"}`
	wh, err := newWebhook(cfgJSON)
	if err != nil {
		t.Fatalf("newWebhook: %v", err)
	}

	err = wh.Send(context.Background(), Message{
		Event:   storage.EventSecurityTrafficAttack,
		Subject: "高频暴刷告警",
		Body:    "第一行\n第二行 \"测试\"",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotHeader != "secret-ops-token" {
		t.Fatalf("expected X-Ops-Notify-Token header, got %q", gotHeader)
	}
	if gotPayload["severity"] != "critical" || gotPayload["title"] != "高频暴刷告警" || gotPayload["mode"] != "persona" || gotPayload["channel"] != "qq" || gotPayload["target"] != "12345" || gotPayload["source"] != "ohlao-ops-test" {
		t.Fatalf("unexpected ops_bot payload: %+v", gotPayload)
	}
}

func TestWebhookCustomJSONEscaping(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	var gotPayload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotPayload); err != nil {
			t.Fatalf("invalid json sent: %v (%s)", err, string(body))
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfgJSON := `{"url":"` + srv.URL + `","payload_format":"custom_json","body_template":"{\"evt\":\"{{event}}\",\"lvl\":\"{{severity}}\",\"msg\":\"{{body}}\"}"}`
	wh, err := newWebhook(cfgJSON)
	if err != nil {
		t.Fatalf("newWebhook: %v", err)
	}
	err = wh.Send(context.Background(), Message{
		Event:   storage.EventBalanceLow,
		Subject: "余额不足",
		Body:    "Line1\nLine2 with \"quotes\"",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotPayload["evt"] != "balance_low" || gotPayload["lvl"] != "warning" || gotPayload["msg"] != "Line1\nLine2 with \"quotes\"" {
		t.Fatalf("unexpected custom json payload: %+v", gotPayload)
	}
}

func TestWebhookPermanent4xxDoesNotRetryAnd5xxRetries(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	dispatcher := NewDispatcher(nil, nil, nil, Policy{SendMaxAttempts: 3})

	t.Run("412 skips retry", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusPreconditionFailed)
		}))
		defer srv.Close()

		wh, err := newWebhook(`{"url":"` + srv.URL + `"}`)
		if err != nil {
			t.Fatalf("newWebhook: %v", err)
		}
		err = dispatcher.sendWithRetry(context.Background(), "webhook", wh, Message{
			Event:   storage.EventBalanceLow,
			Subject: "test",
			Body:    "body",
		})
		if err == nil {
			t.Fatal("expected error for 412")
		}
		if hits.Load() != 1 {
			t.Fatalf("412 hit count = %d, want 1 (no retry)", hits.Load())
		}
	})

	t.Run("502 retries up to max attempts", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer srv.Close()

		wh, err := newWebhook(`{"url":"` + srv.URL + `"}`)
		if err != nil {
			t.Fatalf("newWebhook: %v", err)
		}
		err = dispatcher.sendWithRetry(context.Background(), "webhook", wh, Message{
			Event:   storage.EventBalanceLow,
			Subject: "test",
			Body:    "body",
		})
		if err == nil {
			t.Fatal("expected error for 502")
		}
		if hits.Load() != 3 {
			t.Fatalf("502 hit count = %d, want 3", hits.Load())
		}
	})
}

func TestEmailHeaderSanitizationAndCancelPromptly(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()
	body := buildEmailBody("from@example.com\r\nBcc: evil@example.com", []string{"a@example.com\nCc: b@example.com"}, "subj\r\nX-Injected: 1", "hello\r\nworld")
	headerPart := strings.Split(body, "\r\n\r\n")[0]
	headerLines := strings.Split(headerPart, "\r\n")
	if len(headerLines) != 5 {
		t.Fatalf("expected exactly 5 header lines after sanitization, got %d:\n%s", len(headerLines), headerPart)
	}
	for _, line := range headerLines {
		if strings.HasPrefix(line, "Bcc:") || strings.HasPrefix(line, "Cc:") || strings.HasPrefix(line, "X-Injected:") {
			t.Fatalf("injected header line survived sanitization: %q", line)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			defer conn.Close()
			// Hold open without SMTP banner until closed.
			buf := make([]byte, 1)
			_, _ = conn.Read(buf)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = sendSMTP(ctx, ln.Addr().String(), "127.0.0.1", nil, "from@example.com", []string{"to@example.com"}, []byte(body), false)
	if err == nil {
		t.Fatal("expected error from silent SMTP peer after context deadline")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("sendSMTP ignored context cancellation, took %v", elapsed)
	}
}

func TestNotifyHTTPClientHasTimeouts(t *testing.T) {
	client := newNotifyHTTPClient()
	httpClient := client.GetClient()
	if httpClient.Timeout <= 0 {
		t.Fatalf("http client timeout = %v, want > 0", httpClient.Timeout)
	}
	tr, ok := httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected transport type %T", httpClient.Transport)
	}
	if tr.TLSHandshakeTimeout <= 0 || tr.ResponseHeaderTimeout <= 0 || tr.IdleConnTimeout <= 0 {
		t.Fatalf("expected bounded transport timeouts, got %+v", tr)
	}
}

func TestWebhookBlocksSSRFTargetsAndUnsafeMethods(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(false)()

	blockedURLs := []string{
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.1/hook",
		"http://[::1]:8080/hook",
		"http://localhost/hook",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/_INFO",
	}
	for _, u := range blockedURLs {
		if _, err := newWebhook(`{"url":"` + u + `"}`); err == nil {
			t.Fatalf("expected SSRF/scheme block for webhook URL %q", u)
		}
	}

	for _, badMethod := range []string{"GET", "DELETE", "CONNECT", "TRACE"} {
		if _, err := newWebhook(`{"url":"https://hooks.example.com/notify","method":"` + badMethod + `"}`); err == nil {
			t.Fatalf("expected method %q to be rejected", badMethod)
		}
	}
	if _, err := newWebhook(`{"url":"https://hooks.example.com/notify","method":"put"}`); err != nil {
		t.Fatalf("expected PUT method to be allowed, got %v", err)
	}
}

func TestSendSMTPBlocksSSRFTargets(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(false)()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	for _, target := range []struct {
		addr string
		host string
	}{
		{"127.0.0.1:25", "127.0.0.1"},
		{"169.254.169.254:25", "169.254.169.254"},
		{"10.0.0.1:25", "10.0.0.1"},
		{"localhost:25", "localhost"},
	} {
		err := sendSMTP(ctx, target.addr, target.host, nil, "from@example.com", []string{"to@example.com"}, []byte("test"), false)
		if err == nil || !strings.Contains(err.Error(), "SSRF") {
			t.Fatalf("expected SSRF error for SMTP target %s, got %v", target.addr, err)
		}
	}
}
