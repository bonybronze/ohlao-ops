package auth

import (
	"testing"
	"time"
)

func TestRememberedLoginLifetimeAndCredentials(t *testing.T) {
	service, err := New("admin", "test-password", "test-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		remember bool
		ttl      time.Duration
	}{
		{"normal", false, 7 * 24 * time.Hour},
		{"remembered", true, 30 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := time.Now()
			token, expiry, err := service.LoginWithRememberMe("admin", "test-password", tc.remember)
			if err != nil {
				t.Fatal(err)
			}
			if expiry.Before(before.Add(tc.ttl)) || expiry.After(time.Now().Add(tc.ttl)) {
				t.Fatalf("unexpected expiry: %s", expiry)
			}
			if subject, err := service.Verify(token); err != nil || subject != "admin" {
				t.Fatalf("valid login rejected: subject=%q err=%v", subject, err)
			}
			if token, _, err := service.LoginWithRememberMe("admin", "wrong-password", tc.remember); err == nil || token != "" {
				t.Fatal("invalid password issued a token")
			}
		})
	}
	// Legacy callers retain the configured lifetime.
	_, expiry, err := service.Login("admin", "test-password")
	if err != nil || time.Until(expiry) > 7*24*time.Hour || time.Until(expiry) < 7*24*time.Hour-time.Second {
		t.Fatalf("legacy login lifetime changed: expiry=%s err=%v", expiry, err)
	}
	for _, expiry := range []time.Time{time.Now().Add(-time.Second), time.Now().Add(-30 * 24 * time.Hour)} {
		token, err := service.sign(claims{Sub: "admin", Exp: expiry.Unix()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Verify(token); err == nil {
			t.Fatal("expired token accepted")
		}
	}
}

func TestPasswordChangeInvalidatesExistingTokens(t *testing.T) {
	oldSvc, err := New("admin", "old-password", "shared-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := oldSvc.Login("admin", "old-password")
	if err != nil {
		t.Fatal(err)
	}
	if sub, err := oldSvc.Verify(tok); err != nil || sub != "admin" {
		t.Fatalf("verify before password change failed: sub=%q err=%v", sub, err)
	}

	newSvc, err := New("admin", "new-password", "shared-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newSvc.Verify(tok); err == nil {
		t.Fatal("token issued before password change must be rejected")
	}
}
