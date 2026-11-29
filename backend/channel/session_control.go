package channel

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
)

type sessionAttempt struct {
	gate        chan struct{}
	fingerprint [32]byte
	failures    int
	retryAt     time.Time
	err         error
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
	if fingerprint != state.fingerprint {
		state.fingerprint = fingerprint
		state.failures, state.err = 0, nil
		state.retryAt = time.Time{}
	}
	if !force && state.err != nil && time.Now().Before(state.retryAt) {
		err := &sessionRetryError{until: state.retryAt, cause: state.err}
		progress.Fail(ctx, progress.StageSession, err.Error())
		return nil, err
	}

	session, err := run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		state.failures, state.err = 0, nil
		state.retryAt = time.Time{}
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
	_ = s.Channels.SetLastError(c.ID, retryErr.Error())
	progress.Fail(ctx, progress.StageSession, retryErr.Error())
	return nil, retryErr
}
