package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/bejix/upstream-ops/backend/outbound"
)

func TestNotifyHTTPClientReusesSafeTransportAndIsolatesProxy(t *testing.T) {
	c1 := newNotifyHTTPClient()
	c2 := newNotifyHTTPClient()
	tr1, ok1 := c1.GetClient().Transport.(*http.Transport)
	tr2, ok2 := c2.GetClient().Transport.(*http.Transport)
	if !ok1 || !ok2 || tr1 == nil || tr1 != tr2 {
		t.Fatalf("expected pooled direct *http.Transport reuse, got %p vs %p", tr1, tr2)
	}

	setNotifyClientProxy(c1, "http://127.0.0.1:17890")
	proxyTr1 := c1.GetClient().Transport.(*http.Transport)
	if proxyTr1 == tr1 {
		t.Fatal("expected SetProxy to assign a proxy-specific transport without mutating shared direct transport")
	}
	if tr1.Proxy != nil {
		t.Fatal("shared direct transport Proxy was unexpectedly mutated")
	}

	c3 := newNotifyHTTPClient()
	setNotifyClientProxy(c3, "http://127.0.0.1:17890")
	proxyTr3 := c3.GetClient().Transport.(*http.Transport)
	if proxyTr1 != proxyTr3 {
		t.Fatalf("expected same proxyURL to reuse cached transport, got %p vs %p", proxyTr1, proxyTr3)
	}
}

func TestNotifyChannelURLPrecheckBlocksSSRF(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(false)()

	cases := []struct {
		name string
		ctor func() error
	}{
		{
			name: "feishu",
			ctor: func() error {
				_, err := newFeishu(`{"webhook_url":"http://127.0.0.1:8080/hook"}`)
				return err
			},
		},
		{
			name: "dingtalk",
			ctor: func() error {
				_, err := newDingTalk(`{"webhook_url":"http://169.254.169.254/latest/meta-data"}`)
				return err
			},
		},
		{
			name: "wecom",
			ctor: func() error {
				_, err := newWecom(`{"webhook_url":"http://localhost/cgi-bin/webhook/send"}`)
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.ctor()
			if err == nil {
				t.Fatalf("%s accepted blocked SSRF URL", tc.name)
			}
			if !IsPermanentError(err) {
				t.Fatalf("%s URL validation error should be permanent, got %v", tc.name, err)
			}
		})
	}
}

func TestDingTalkSigningUsesURLParse(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()

	for _, tc := range []struct {
		name      string
		suffix    string
		wantToken string
	}{
		{name: "without query string", suffix: "/robot/send", wantToken: ""},
		{name: "with existing query string", suffix: "/robot/send?access_token=tok123", wantToken: "tok123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotQuery url.Values
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.Query()
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			dt, err := newDingTalk(`{"webhook_url":"` + srv.URL + tc.suffix + `","secret":"SEC-test"}`)
			if err != nil {
				t.Fatalf("newDingTalk: %v", err)
			}
			if err := dt.Send(context.Background(), Message{Subject: "hello", Body: "world"}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if gotQuery.Get("timestamp") == "" || gotQuery.Get("sign") == "" {
				t.Fatalf("expected timestamp & sign query params, got %v", gotQuery)
			}
			if gotQuery.Get("access_token") != tc.wantToken {
				t.Fatalf("access_token = %q, want %q", gotQuery.Get("access_token"), tc.wantToken)
			}
		})
	}
}

func TestServerChan3UIDValidation(t *testing.T) {
	badUIDs := []string{
		"123.evil.com",
		"abc/def",
		"user@host",
		"uid?x=1",
		"uid#frag",
		"-leadingdash",
		"trailingdash-",
	}
	for _, uid := range badUIDs {
		_, err := newServerChan3(`{"uid":"` + uid + `","sendkey":"sctp-key"}`)
		if err == nil {
			t.Fatalf("expected invalid UID %q to be rejected", uid)
		}
		if !IsPermanentError(err) {
			t.Fatalf("expected permanent error for UID %q, got %v", uid, err)
		}
	}

	if _, err := newServerChan3(`{"uid":"sctp12345_test-1","sendkey":"sctp-key"}`); err != nil {
		t.Fatalf("expected valid UID to succeed, got %v", err)
	}
}
