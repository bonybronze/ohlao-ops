package channel

import (
	"context"
	"errors"
	"strings"
	"sync"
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

type transientCheckConnector struct {
	connector.Connector
	checkCalls atomic.Int32
	loginCalls atomic.Int32
	checkErr   error
}

func (c *transientCheckConnector) CheckAuth(context.Context, *connector.Channel, *connector.AuthSession) error {
	c.checkCalls.Add(1)
	return c.checkErr
}

func (c *transientCheckConnector) Login(context.Context, *connector.Channel) (*connector.AuthSession, error) {
	c.loginCalls.Add(1)
	return &connector.AuthSession{
		UserID:    "1",
		Cookie:    "session=new-" + string(rune('0'+c.loginCalls.Load())),
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}, nil
}

func TestNewAPITransientErrorDoesNotMintDuplicateLoginSessions(t *testing.T) {
	s, cipher := testService(t)
	cred, _ := cipher.Encrypt("secret-pass")
	c := &storage.Channel{
		Name:           "newapi-flood-guard",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://example.test",
		Username:       "ops",
		PasswordCipher: cred,
		CredentialMode: storage.CredentialModePassword,
	}
	if err := s.Channels.Create(c); err != nil {
		t.Fatal(err)
	}
	resolved := &connector.Channel{ID: c.ID, Type: connector.TypeNewAPI, SiteURL: c.SiteURL}
	conn := &transientCheckConnector{}

	// 1. Initial login mints exactly 1 session and marks verified TTL.
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err != nil {
		t.Fatalf("initial EnsureSession: %v", err)
	}
	if conn.loginCalls.Load() != 1 {
		t.Fatalf("initial loginCalls = %d, want 1", conn.loginCalls.Load())
	}

	// 2. Subsequent calls within SessionCheckTTL reuse without even calling CheckAuth.
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err != nil {
		t.Fatalf("cached EnsureSession: %v", err)
	}
	if conn.checkCalls.Load() != 0 || conn.loginCalls.Load() != 1 {
		t.Fatalf("expected TTL cache hit, check=%d login=%d", conn.checkCalls.Load(), conn.loginCalls.Load())
	}

	// 3. After TTL expires, HTTP 429 on CheckAuth MUST NOT trigger another Login.
	val, _ := s.sessionAttempts.Load(c.ID)
	val.(*sessionAttempt).verifiedAt = time.Now().Add(-10 * time.Minute)
	conn.checkErr = &connector.HTTPStatusErr{StatusCode: 429, Summary: "Too Many Requests"}
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err == nil {
		t.Fatal("expected 429 error to propagate cleanly")
	}
	if conn.loginCalls.Load() != 1 {
		t.Fatalf("429 CheckAuth minted duplicate login session! loginCalls = %d", conn.loginCalls.Load())
	}

	// 4. Genuine 401 after retry cooldown DOES re-login cleanly.
	val.(*sessionAttempt).retryAt = time.Now().Add(-time.Second)
	conn.checkErr = &connector.HTTPStatusErr{StatusCode: 401, Summary: "Unauthorized"}
	if _, err := s.EnsureSession(context.Background(), c, resolved, conn); err != nil {
		t.Fatalf("401 recovery failed: %v", err)
	}
	if conn.loginCalls.Load() != 2 {
		t.Fatalf("expected re-login on 401, got loginCalls=%d", conn.loginCalls.Load())
	}
}

func TestSessionVerifiedConcurrentRace(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, nil, nil)
	session := &connector.AuthSession{
		UserID:      "42",
		AccessToken: "tok-concurrent",
	}
	const workers = 16
	const iters = 100

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				now := time.Now()
				switch (id + j) % 3 {
				case 0:
					svc.markSessionVerified(7, session, now)
				case 1:
					_ = svc.sessionRecentlyVerified(7, session, now)
				case 2:
					svc.invalidateSessionAttempt(7)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestInvalidateSessionAttemptDuringActiveLoginPreventsDoubleLogin(t *testing.T) {
	svc, _ := testService(t)
	c := &storage.Channel{
		Name:     "inflight-test",
		Type:     storage.ChannelTypeSub2API,
		SiteURL:  "https://old.example.com",
		Username: "alice",
	}
	if err := svc.Channels.Create(c); err != nil {
		t.Fatal(err)
	}
	resolved := &connector.Channel{SiteURL: c.SiteURL}

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	var activeCalls atomic.Int32
	var maxConcurrent atomic.Int32

	recordConcurrency := func() func() {
		cur := activeCalls.Add(1)
		for {
			prev := maxConcurrent.Load()
			if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
				break
			}
		}
		return func() { activeCalls.Add(-1) }
	}

	firstDone := make(chan error, 1)
	go func() {
		_, err := svc.attemptSession(context.Background(), c, resolved, true, func() (*connector.AuthSession, error) {
			defer recordConcurrency()()
			close(firstStarted)
			<-releaseFirst
			_ = svc.persistSession(c.ID, &connector.AuthSession{AccessToken: "stale-token", ExpiresAt: time.Now().Add(time.Hour)})
			return &connector.AuthSession{AccessToken: "stale-token"}, nil
		})
		firstDone <- err
	}()

	<-firstStarted
	// Invalidate while the first login is actively in flight.
	svc.invalidateSessionAttempt(c.ID)

	secondDone := make(chan error, 1)
	go func() {
		_, err := svc.attemptSession(context.Background(), c, resolved, true, func() (*connector.AuthSession, error) {
			defer recordConcurrency()()
			close(secondStarted)
			_ = svc.persistSession(c.ID, &connector.AuthSession{AccessToken: "fresh-token", ExpiresAt: time.Now().Add(time.Hour)})
			return &connector.AuthSession{AccessToken: "fresh-token"}, nil
		})
		secondDone <- err
	}()

	select {
	case <-secondStarted:
		t.Fatal("second login started concurrently while first login was still active")
	case <-time.After(80 * time.Millisecond):
	}

	close(releaseFirst)
	if err := <-firstDone; err == nil {
		t.Fatal("expected invalidated in-flight login to return error")
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second login failed: %v", err)
	}
	if maxConcurrent.Load() != 1 {
		t.Fatalf("max concurrent login attempts = %d, want 1", maxConcurrent.Load())
	}
	saved, err := svc.AuthSessions.FindByChannel(c.ID)
	if err != nil || saved == nil {
		t.Fatalf("expected fresh session saved, got %v err=%v", saved, err)
	}
	dec, err := svc.decryptSession(saved)
	if err != nil || dec.AccessToken != "fresh-token" {
		t.Fatalf("expected fresh-token persisted, got %+v err=%v", dec, err)
	}
}

func TestUpdateSiteURLClearsAuthSession(t *testing.T) {
	svc, cipher := testService(t)
	enc, err := cipher.Encrypt("pass123")
	if err != nil {
		t.Fatal(err)
	}
	c := &storage.Channel{
		Name:           "siteurl-change",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://a.example.com",
		Username:       "alice",
		PasswordCipher: enc,
	}
	if err := svc.Channels.Create(c); err != nil {
		t.Fatal(err)
	}
	if err := svc.persistSession(c.ID, &connector.AuthSession{AccessToken: "old-tok", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	newURL := "https://b.example.com"
	if _, err := svc.Update(c.ID, UpdateInput{SiteURL: &newURL}); err != nil {
		t.Fatalf("Update SiteURL: %v", err)
	}
	saved, err := svc.AuthSessions.FindByChannel(c.ID)
	if err != nil {
		t.Fatalf("FindByChannel: %v", err)
	}
	if saved != nil {
		t.Fatalf("expected AuthSession to be cleared on SiteURL change, got %+v", saved)
	}
}
