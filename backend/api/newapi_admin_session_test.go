package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestNewAPIAdminConcurrentLogin(t *testing.T) {
	var logins, refreshes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/login":
			logins.Add(1)
			time.Sleep(40 * time.Millisecond)
			http.SetCookie(w, &http.Cookie{Name: "refresh", Value: "test"})
			fmt.Fprint(w, `{"success":true,"data":{"access_token":"test.old.token","id":1}}`)
		case "/api/user/auth/refresh":
			refreshes.Add(1)
			time.Sleep(40 * time.Millisecond)
			fmt.Fprint(w, `{"success":true,"data":{"access_token":"test.new.token","id":1}}`)
		case "/read":
			if r.Header.Get("Authorization") != "Bearer test.new.token" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"success":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	cred := newAPISiteCredential{BaseURL: s.URL, Username: "lab", Password: "synthetic"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c := newNewAPIAdminClient(44, cred, s.Client())
			if _, _, err := c.doJSON(context.Background(), "GET", "/read", nil, true); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if logins.Load() != 1 || refreshes.Load() != 1 {
		t.Fatalf("12 readers: login=%d refresh=%d", logins.Load(), refreshes.Load())
	}
}

func TestNewAPIAdminAuthCooldown(t *testing.T) {
	for _, phase := range []string{"login", "refresh"} {
		t.Run(phase, func(t *testing.T) {
			var logins, refreshes atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/user/login":
					logins.Add(1)
				case "/api/user/auth/refresh":
					refreshes.Add(1)
				default:
					t.Errorf("unexpected call %s", r.URL.Path)
				}
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(429)
			}))
			defer s.Close()
			client := newNewAPIAdminClient(5, newAPISiteCredential{BaseURL: s.URL, Username: "test", Password: "fixture"}, s.Client())
			key := client.sessionCacheKey()
			if phase == "refresh" {
				newAPISiteSessionCache.Lock()
				newAPISiteSessionCache.items[key] = newAPICachedSession{RefreshCookie: "test", ExpiresAt: time.Now().Add(-time.Minute)}
				newAPISiteSessionCache.Unlock()
			}
			for i := 0; i < 5; i++ {
				if _, err := client.ensureSession(context.Background(), nil); !connector.IsRateLimitError(err) || connector.RetryAfterDuration(err) < 110*time.Second {
					t.Fatalf("missing retry delay %v", err)
				}
			}
			if logins.Load()+refreshes.Load() != 1 || phase == "refresh" && logins.Load() != 0 {
				t.Fatalf("login %d refresh %d", logins.Load(), refreshes.Load())
			}
			newAPISiteSessionCache.Lock()
			current := newAPISiteSessionCache.items[key]
			current.RetryAt = time.Now().Add(-time.Second)
			newAPISiteSessionCache.items[key] = current
			newAPISiteSessionCache.Unlock()
			_, _ = client.ensureSession(context.Background(), nil)
			if logins.Load()+refreshes.Load() != 2 {
				t.Fatal("cooldown did not expire")
			}
		})
	}
}
