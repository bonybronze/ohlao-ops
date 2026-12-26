package controlplane

import (
	"sync"
	"testing"
)

func TestCoordinatorLockAndTryLock(t *testing.T) {
	c := NewCoordinator()

	unlock := c.LockMutation("rate_guard")
	stats := c.Stats()
	if stats.CurrentHolder != "rate_guard" || stats.Acquisitions != 1 {
		t.Fatalf("unexpected stats while locked: %+v", stats)
	}

	if _, ok := c.TryLockMutation("autopilot"); ok {
		t.Fatalf("expected TryLockMutation to fail while lock is held")
	}

	// Idempotent double unlock must not panic or corrupt state.
	unlock()
	unlock()

	stats = c.Stats()
	if stats.CurrentHolder != "" {
		t.Fatalf("expected empty holder after unlock, got %q", stats.CurrentHolder)
	}

	unlock2, ok := c.TryLockMutation("key_hub")
	if !ok {
		t.Fatalf("expected TryLockMutation to succeed after unlock")
	}
	unlock2()
	if c.Stats().Acquisitions != 2 {
		t.Fatalf("expected 2 acquisitions, got %d", c.Stats().Acquisitions)
	}
}

func TestCoordinatorSerializesConcurrentMutations(t *testing.T) {
	c := NewCoordinator()
	var active int
	var maxConcurrent int
	var checkMu sync.Mutex

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.WithMutationLock("worker", func() error {
				checkMu.Lock()
				active++
				if active > maxConcurrent {
					maxConcurrent = active
				}
				checkMu.Unlock()

				checkMu.Lock()
				active--
				checkMu.Unlock()
				return nil
			})
		}()
	}
	wg.Wait()
	if maxConcurrent != 1 {
		t.Fatalf("expected mutual exclusion (maxConcurrent=1), got %d", maxConcurrent)
	}
	if c.Stats().Acquisitions != 8 {
		t.Fatalf("expected 8 acquisitions, got %d", c.Stats().Acquisitions)
	}
}

func TestCheckSub2SchedulerWriteGuard(t *testing.T) {
	t.Setenv("SUB2API_WRITE_DISABLED", "false")
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")

	if res := CheckSub2SchedulerWriteGuard(true, ""); !res.Allowed {
		t.Fatalf("expected allowed=true, got %+v", res)
	}
	if res := CheckSub2SchedulerWriteGuard(false, "策略关闭"); res.Allowed || res.Reason != "策略关闭" {
		t.Fatalf("unexpected policy disabled decision: %+v", res)
	}

	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	if res := CheckSub2SchedulerWriteGuard(true, ""); res.Allowed || res.Reason == "" {
		t.Fatalf("expected scheduler write lock to block, got %+v", res)
	}

	t.Setenv("SUB2API_WRITE_DISABLED", "true")
	if res := CheckSub2SchedulerWriteGuard(true, ""); res.Allowed || res.Reason == "" {
		t.Fatalf("expected global write lock to block, got %+v", res)
	}
}
