package channel

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

type retryConnector struct {
	connector.Connector
	calls atomic.Int32
	fail  bool
}

func (c *retryConnector) CheckAuth(context.Context, *connector.Channel, *connector.AuthSession) error {
	return nil
}
func (c *retryConnector) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	c.calls.Add(1)
	if c.fail {
		return nil, errors.New("upstream 429")
	}
	return &connector.AuthSession{AccessToken: "test-session", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestSessionRetryBackoffRecoveryAndCredentialChange(t *testing.T) {
	s, cipher := testService(t)
	credential, _ := cipher.Encrypt("test-password")
	c := &storage.Channel{Name: "retry-test", Type: storage.ChannelTypeSub2API, SiteURL: "https://example.test", Username: "test", PasswordCipher: credential}
	if err := s.Channels.Create(c); err != nil {
		t.Fatal(err)
	}
	resolved := &connector.Channel{}
	conn := &retryConnector{fail: true}
	_, err := s.EnsureSession(context.Background(), c, resolved, conn)
	var retry *sessionRetryError
	if !errors.As(err, &retry) || !strings.Contains(err.Error(), "upstream 429") {
		t.Fatalf("retry evidence missing: %v", err)
	}
	if time.Until(retry.until) < 50*time.Second {
		t.Fatal("retry deadline missing")
	}
	stored, _ := s.Channels.FindByID(c.ID)
	if !strings.Contains(stored.LastError, "自动重试") {
		t.Fatal("channel has no visible retry evidence")
	}
	for i := 0; i < 5; i++ {
		_, _ = s.EnsureSession(context.Background(), c, resolved, conn)
	}
	if conn.calls.Load() != 1 {
		t.Fatalf("repeated collectors retried login %d times", conn.calls.Load())
	}

	// Editing the credentials allows a new attempt immediately.
	c.PasswordCipher, _ = cipher.Encrypt("corrected-password")
	_, _ = s.EnsureSession(context.Background(), c, resolved, conn)
	if conn.calls.Load() != 2 {
		t.Fatal("credential edit was held by old cooldown")
	}
	value, _ := s.sessionAttempts.Load(c.ID)
	state := value.(*sessionAttempt)
	state.retryAt = time.Now().Add(-time.Second)
	conn.fail = false
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err != nil {
		t.Fatalf("automatic recovery: %v", err)
	}
	if state.failures != 0 || state.err != nil {
		t.Fatal("success did not reset backoff")
	}
	stored, _ = s.Channels.FindByID(c.ID)
	if stored.LastError != "" {
		t.Fatal("recovered channel still shows login failure")
	}
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err != nil {
		t.Fatal(err)
	}
	if conn.calls.Load() != 3 {
		t.Fatal("successful session was not reused")
	}
}

func TestSessionManualRetryAndCancelledWait(t *testing.T) {
	s, _ := testService(t)
	c := &storage.Channel{ID: 9}
	resolved := &connector.Channel{}
	run := func() (*connector.AuthSession, error) { return nil, errors.New("offline") }
	_, _ = s.attemptSession(context.Background(), c, resolved, false, run)
	value, _ := s.sessionAttempts.Load(c.ID)
	state := value.(*sessionAttempt)
	for i := 0; i < 8; i++ {
		_, _ = s.attemptSession(context.Background(), c, resolved, true, run)
	}
	if delay := time.Until(state.retryAt); delay > 15*time.Minute || delay < 14*time.Minute {
		t.Fatalf("unbounded delay %v", delay)
	}
	state.gate <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	before := state.failures
	if _, err := s.attemptSession(ctx, c, resolved, true, run); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait must be cancellable: %v", err)
	}
	<-state.gate
	if state.failures != before {
		t.Fatal("cancelled wait changed failure accounting")
	}
	if _, err := s.attemptSession(context.Background(), c, resolved, true, func() (*connector.AuthSession, error) { return &connector.AuthSession{}, nil }); err != nil {
		t.Fatalf("manual recovery: %v", err)
	}
	if state.err != nil {
		t.Fatal("manual success did not clear retry state")
	}
}
