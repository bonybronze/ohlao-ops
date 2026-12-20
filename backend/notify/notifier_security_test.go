package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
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

type fakeResettableCooldown struct {
	claims int
	resets int
	active map[string]bool
}

func (f *fakeResettableCooldown) TryClaimCooldown(channelID uint, event storage.NotificationEvent, _ time.Duration) (bool, error) {
	f.claims++
	key := eventKey(channelID, event)
	if f.active == nil {
		f.active = map[string]bool{}
	}
	if f.active[key] {
		return false, nil
	}
	f.active[key] = true
	return true, nil
}

func (f *fakeResettableCooldown) ResetCooldown(channelID uint, event storage.NotificationEvent) error {
	f.resets++
	if f.active != nil {
		delete(f.active, eventKey(channelID, event))
	}
	return nil
}

func eventKey(id uint, ev storage.NotificationEvent) string {
	return string(ev) + ":" + string(rune(id))
}

func TestDispatcherCooldownChecksChannelsFirstAndReleasesOnZeroDelivered(t *testing.T) {
	defer outbound.SetAllowPrivateTargetsForTest(true)()

	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   t.TempDir() + "/notify-cooldown.db",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatal(err)
	}
	repo := storage.NewNotifications(db)
	cd := &fakeResettableCooldown{}
	disp := NewDispatcherWithCooldown(repo, cipher, nil, Policy{
		SecurityAlertCooldown: 15 * time.Minute,
		SendMaxAttempts:       1,
	}, cd)

	msg := Message{
		Event:       storage.EventSecurityAlert,
		CooldownKey: 42,
		Subject:     "test",
		Body:        "body",
	}

	// 1. No enabled channels -> must NOT claim cooldown.
	sent, err := disp.DispatchWithStats(context.Background(), msg)
	if err != nil || sent != 0 || cd.claims != 0 {
		t.Fatalf("no matching channels should not claim cooldown: sent=%d err=%v claims=%d", sent, err, cd.claims)
	}

	// 2. Enabled channel fails delivery -> cooldown must be released so subsequent retry succeeds.
	failFirst := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failFirst {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	enc, err := cipher.Encrypt(`{"url":"` + srv.URL + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateChannel(&storage.NotificationChannel{
		Name:         "hook",
		Type:         storage.NotifyWebhook,
		ConfigCipher: enc,
		Enabled:      true,
	}); err != nil {
		t.Fatal(err)
	}

	sent, err = disp.DispatchWithStats(context.Background(), msg)
	if err == nil || sent != 0 || cd.claims != 1 || cd.resets != 1 {
		t.Fatalf("failed delivery should release cooldown: sent=%d err=%v claims=%d resets=%d", sent, err, cd.claims, cd.resets)
	}

	// Retry after failure succeeds immediately because cooldown was released.
	failFirst = false
	sent, err = disp.DispatchWithStats(context.Background(), msg)
	if err != nil || sent != 1 || cd.claims != 2 || cd.resets != 1 {
		t.Fatalf("retry after released cooldown should deliver: sent=%d err=%v claims=%d resets=%d", sent, err, cd.claims, cd.resets)
	}
}
