package auth

import (
	"testing"
	"time"
)

func TestLoginRateLimiterWindowAndReset(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter(3, 5*time.Minute)
	limiter.now = func() time.Time { return now }

	ip := "203.0.113.10"
	if ok, _ := limiter.Allow(ip); !ok {
		t.Fatal("expected initial attempt to be allowed")
	}

	limiter.RecordFailure(ip)
	limiter.RecordFailure(ip)
	if ok, _ := limiter.Allow(ip); !ok {
		t.Fatal("expected attempt before threshold to be allowed")
	}

	limiter.RecordFailure(ip)
	ok, retry := limiter.Allow(ip)
	if ok {
		t.Fatal("expected attempt at threshold to be blocked")
	}
	if retry <= 0 || retry > 5*time.Minute {
		t.Fatalf("unexpected retry duration: %v", retry)
	}

	// Unrelated IP stays allowed.
	if otherOK, _ := limiter.Allow("198.51.100.2"); !otherOK {
		t.Fatal("expected different IP to remain unblocked")
	}

	// Advancing past window allows attempts again.
	now = now.Add(5*time.Minute + time.Second)
	if okAfter, _ := limiter.Allow(ip); !okAfter {
		t.Fatal("expected attempt after window expiry to be allowed")
	}

	// Reset clears prior failures immediately.
	limiter.RecordFailure(ip)
	limiter.RecordFailure(ip)
	limiter.RecordFailure(ip)
	limiter.Reset(ip)
	if okReset, _ := limiter.Allow(ip); !okReset {
		t.Fatal("expected Reset to clear failure count")
	}
}

func TestLoginRateLimiterMaxBucketsEviction(t *testing.T) {
	now := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter(2, 10*time.Minute)
	limiter.maxBuckets = 3
	limiter.now = func() time.Time { return now }

	limiter.RecordFailure("198.51.100.1")
	now = now.Add(time.Second)
	limiter.RecordFailure("198.51.100.2")
	now = now.Add(time.Second)
	limiter.RecordFailure("198.51.100.3")
	now = now.Add(time.Second)
	limiter.RecordFailure("198.51.100.4")

	if len(limiter.buckets) != 3 {
		t.Fatalf("bucket count = %d, want 3", len(limiter.buckets))
	}
	if _, exists := limiter.buckets["198.51.100.1"]; exists {
		t.Fatal("expected oldest IP bucket to be evicted")
	}
	if _, exists := limiter.buckets["198.51.100.4"]; !exists {
		t.Fatal("expected newest IP bucket to be retained")
	}
}
