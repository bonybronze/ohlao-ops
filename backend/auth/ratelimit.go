package auth

import (
	"sync"
	"time"
)

// LoginRateLimiter tracks consecutive failed login attempts per client IP using a
// sliding time window to protect single-admin deployments against brute-force guessing.
type LoginRateLimiter struct {
	mu           sync.Mutex
	maxFailures  int
	maxBuckets   int
	window       time.Duration
	now          func() time.Time
	buckets      map[string]*loginAttemptBucket
	lastPrunedAt time.Time
}

type loginAttemptBucket struct {
	failures []time.Time
}

// NewLoginRateLimiter creates a per-IP login failure rate limiter.
// If maxFailures <= 0, defaults to 10; if window <= 0, defaults to 10 minutes.
func NewLoginRateLimiter(maxFailures int, window time.Duration) *LoginRateLimiter {
	if maxFailures <= 0 {
		maxFailures = 10
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	return &LoginRateLimiter{
		maxFailures:  maxFailures,
		maxBuckets:   4096,
		window:       window,
		now:          time.Now,
		buckets:      make(map[string]*loginAttemptBucket),
		lastPrunedAt: time.Now(),
	}
}

// Allow reports whether the client key may attempt a login. If blocked, it returns
// false along with the recommended retry delay.
func (l *LoginRateLimiter) Allow(key string) (bool, time.Duration) {
	if l == nil || key == "" {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.pruneLocked(now)
	b, ok := l.buckets[key]
	if !ok {
		return true, 0
	}
	cutoff := now.Add(-l.window)
	kept := b.failures[:0]
	for _, ts := range b.failures {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	b.failures = kept
	if len(b.failures) == 0 {
		delete(l.buckets, key)
		return true, 0
	}
	if len(b.failures) < l.maxFailures {
		return true, 0
	}
	retryAfter := b.failures[0].Add(l.window).Sub(now)
	if retryAfter < time.Second {
		retryAfter = time.Second
	}
	return false, retryAfter
}

// RecordFailure records a failed login attempt for the client key.
func (l *LoginRateLimiter) RecordFailure(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.pruneLocked(now)
	b, ok := l.buckets[key]
	if !ok {
		if l.maxBuckets > 0 && len(l.buckets) >= l.maxBuckets {
			l.forcePruneLocked(now)
			if len(l.buckets) >= l.maxBuckets {
				l.evictOldestLocked()
			}
		}
		b = &loginAttemptBucket{}
		l.buckets[key] = b
	}
	cutoff := now.Add(-l.window)
	kept := b.failures[:0]
	for _, ts := range b.failures {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	b.failures = append(kept, now)
}

// Reset clears failure history for the client key upon successful login.
func (l *LoginRateLimiter) Reset(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

func (l *LoginRateLimiter) pruneLocked(now time.Time) {
	if len(l.buckets) == 0 || now.Sub(l.lastPrunedAt) < l.window {
		return
	}
	l.forcePruneLocked(now)
}

func (l *LoginRateLimiter) forcePruneLocked(now time.Time) {
	cutoff := now.Add(-l.window)
	for k, b := range l.buckets {
		kept := b.failures[:0]
		for _, ts := range b.failures {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(l.buckets, k)
		} else {
			b.failures = kept
		}
	}
	l.lastPrunedAt = now
}

func (l *LoginRateLimiter) evictOldestLocked() {
	var oldestKey string
	var oldestLast time.Time
	for k, b := range l.buckets {
		var last time.Time
		if n := len(b.failures); n > 0 {
			last = b.failures[n-1]
		}
		if oldestKey == "" || last.Before(oldestLast) {
			oldestKey = k
			oldestLast = last
		}
	}
	if oldestKey != "" {
		delete(l.buckets, oldestKey)
	}
}

// LoginFailureStat captures active login failure pressure for a single source IP.
type LoginFailureStat struct {
	ClientIP     string    `json:"client_ip"`
	FailureCount int       `json:"failure_count"`
	Blocked      bool      `json:"blocked"`
	LastFailedAt time.Time `json:"last_failed_at"`
}

// Snapshot returns active failure buckets within the sliding window (read-only).
func (l *LoginRateLimiter) Snapshot() []LoginFailureStat {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.pruneLocked(now)
	cutoff := now.Add(-l.window)
	out := make([]LoginFailureStat, 0, len(l.buckets))
	for ip, b := range l.buckets {
		count := 0
		var last time.Time
		for _, ts := range b.failures {
			if ts.After(cutoff) {
				count++
				if ts.After(last) {
					last = ts
				}
			}
		}
		if count == 0 {
			continue
		}
		out = append(out, LoginFailureStat{
			ClientIP:     ip,
			FailureCount: count,
			Blocked:      count >= l.maxFailures,
			LastFailedAt: last,
		})
	}
	return out
}
