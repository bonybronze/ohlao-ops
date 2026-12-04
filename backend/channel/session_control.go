package channel

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
)

// SessionCheckTTL bounds how frequently a valid in-memory/stored session
// triggers CheckAuth requests to the upstream, cutting redundant /self polling
// and 429 login storms across concurrent collectors.
const SessionCheckTTL = 3 * time.Minute

type sessionAttempt struct {
	mu                  sync.Mutex
	gate                chan struct{}
	generation          uint64
	fingerprint         [32]byte
	failures            int
	retryAt             time.Time
	err                 error
	verifiedSessionHash [32]byte
	verifiedAt          time.Time
}

func (s *Service) invalidateSessionAttempt(channelID uint) {
	if s == nil || channelID == 0 {
		return
	}
	if value, ok := s.sessionAttempts.Load(channelID); ok {
		state := value.(*sessionAttempt)
		state.mu.Lock()
		state.generation++
		state.failures = 0
		state.retryAt = time.Time{}
		state.err = nil
		state.verifiedSessionHash = [32]byte{}
		state.verifiedAt = time.Time{}
		state.mu.Unlock()
	}
}

func sessionCredentialHash(session *connector.AuthSession) [32]byte {
	if session == nil {
		return [32]byte{}
	}
	raw, _ := json.Marshal([]string{
		session.UserID,
		session.APIKey,
		session.AccessToken,
		session.RefreshToken,
		session.Cookie,
	})
	return sha256.Sum256(raw)
}

func (s *Service) sessionRecentlyVerified(channelID uint, session *connector.AuthSession, now time.Time) bool {
	if s == nil || channelID == 0 || session == nil {
		return false
	}
	value, ok := s.sessionAttempts.Load(channelID)
	if !ok {
		return false
	}
	state := value.(*sessionAttempt)
	state.mu.Lock()
	verifiedAt := state.verifiedAt
	verifiedHash := state.verifiedSessionHash
	state.mu.Unlock()
	if verifiedAt.IsZero() || now.Sub(verifiedAt) >= SessionCheckTTL {
		return false
	}
	return verifiedHash == sessionCredentialHash(session)
}

func (s *Service) markSessionVerified(channelID uint, session *connector.AuthSession, now time.Time) {
	if s == nil || channelID == 0 || session == nil {
		return
	}
	value, _ := s.sessionAttempts.LoadOrStore(channelID, &sessionAttempt{gate: make(chan struct{}, 1)})
	state := value.(*sessionAttempt)
	hash := sessionCredentialHash(session)
	state.mu.Lock()
	state.verifiedSessionHash = hash
	state.verifiedAt = now
	state.mu.Unlock()
}

type sessionRetryError struct {
	until time.Time
	cause error
}

func (e *sessionRetryError) Error() string {
	return fmt.Sprintf("上游验证失败，%s 后自动重试；可在渠道中测试登录立即重试：%v", e.until.Format(time.RFC3339), e.cause)
}

func (e *sessionRetryError) Unwrap() error { return e.cause }

// All collectors share one login attempt per channel. A broken upstream must not
// turn each dashboard/guard/collector refresh into another login attempt.
func (s *Service) attemptSession(ctx context.Context, c *storage.Channel, resolved *connector.Channel, force bool, run func() (*connector.AuthSession, error)) (*connector.AuthSession, error) {
	value, _ := s.sessionAttempts.LoadOrStore(c.ID, &sessionAttempt{gate: make(chan struct{}, 1)})
	state := value.(*sessionAttempt)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case state.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-state.gate }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Exclude mutable balances/errors. Only credential and connection changes
	// release a failed channel early; no credential text is retained in this map.
	raw, _ := json.Marshal([]any{c.Type, c.SiteURL, c.Username, c.CredentialMode, c.PasswordCipher, c.LoginExtraParams, c.TurnstileEnabled, c.CaptchaConfigID, resolved.ProxyURL})
	fingerprint := sha256.Sum256(raw)

	state.mu.Lock()
	genBefore := state.generation
	if fingerprint != state.fingerprint {
		state.fingerprint = fingerprint
		state.failures, state.err = 0, nil
		state.retryAt = time.Time{}
	}
	stateErr := state.err
	retryAt := state.retryAt
	state.mu.Unlock()

	if !force && stateErr != nil && time.Now().Before(retryAt) {
		err := &sessionRetryError{until: retryAt, cause: stateErr}
		progress.Fail(ctx, progress.StageSession, err.Error())
		return nil, err
	}

	session, err := run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	state.mu.Lock()
	invalidated := state.generation != genBefore
	if invalidated {
		state.verifiedSessionHash = [32]byte{}
		state.verifiedAt = time.Time{}
		state.mu.Unlock()
		if err == nil && s.AuthSessions != nil {
			_ = s.AuthSessions.Delete(c.ID)
		}
		return nil, errors.New("channel configuration changed during login attempt")
	}
	if err == nil {
		state.failures, state.err = 0, nil
		state.retryAt = time.Time{}
		state.mu.Unlock()
		_ = s.Channels.SetLastError(c.ID, "")
		return session, nil
	}
	state.failures++
	delay := time.Minute << min(state.failures-1, 4)
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	state.retryAt, state.err = time.Now().Add(delay), err
	retryErr := &sessionRetryError{until: state.retryAt, cause: err}
	state.mu.Unlock()
	_ = s.Channels.SetLastError(c.ID, retryErr.Error())
	progress.Fail(ctx, progress.StageSession, retryErr.Error())
	return nil, retryErr
}
