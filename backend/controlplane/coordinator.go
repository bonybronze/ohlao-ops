// Package controlplane centralizes cross-loop mutation coordination and
// safety guardrails shared by autonomous OPS control loops (autopilot,
// rate guard, key hub, auto pricing, AI advisor, adaptive dispatch).
package controlplane

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
)

// Stats captures lightweight lock-contention telemetry for diagnostics.
type Stats struct {
	CurrentHolder string
	Acquisitions  int64
	TotalWaitMS   int64
}

// Coordinator serializes Sub2API / upstream-key control-plane mutations across
// independent schedulers and manual operator actions so concurrent loops never
// race on account priorities, group bindings, or rollback records.
type Coordinator struct {
	mu           sync.Mutex
	holderMu     sync.Mutex
	holder       string
	acquisitions atomic.Int64
	totalWaitNS  atomic.Int64
}

var defaultCoordinator = NewCoordinator()

// Default returns the process-wide control-plane mutation coordinator.
func Default() *Coordinator {
	return defaultCoordinator
}

// NewCoordinator constructs an isolated Coordinator (useful for unit tests).
func NewCoordinator() *Coordinator {
	return &Coordinator{}
}

// LockMutation acquires the exclusive control-plane mutation lock on behalf of
// actor and returns an idempotent release function. Slow upstream HTTP reads
// must finish BEFORE calling LockMutation so manual clicks never stall behind
// periodic network probes.
func (c *Coordinator) LockMutation(actor string) func() {
	if c == nil {
		c = defaultCoordinator
	}
	started := time.Now()
	c.mu.Lock()
	c.totalWaitNS.Add(time.Since(started).Nanoseconds())
	c.acquisitions.Add(1)
	c.setHolder(actor)

	var once sync.Once
	return func() {
		once.Do(func() {
			c.setHolder("")
			c.mu.Unlock()
		})
	}
}

// TryLockMutation attempts to acquire the mutation lock without blocking.
func (c *Coordinator) TryLockMutation(actor string) (func(), bool) {
	if c == nil {
		c = defaultCoordinator
	}
	if !c.mu.TryLock() {
		return nil, false
	}
	c.acquisitions.Add(1)
	c.setHolder(actor)

	var once sync.Once
	return func() {
		once.Do(func() {
			c.setHolder("")
			c.mu.Unlock()
		})
	}, true
}

// WithMutationLock runs fn while holding the exclusive control-plane mutation lock.
func (c *Coordinator) WithMutationLock(actor string, fn func() error) error {
	unlock := c.LockMutation(actor)
	defer unlock()
	return fn()
}

// Stats returns a snapshot of coordinator holder and acquisition telemetry.
func (c *Coordinator) Stats() Stats {
	if c == nil {
		c = defaultCoordinator
	}
	c.holderMu.Lock()
	holder := c.holder
	c.holderMu.Unlock()
	return Stats{
		CurrentHolder: holder,
		Acquisitions:  c.acquisitions.Load(),
		TotalWaitMS:   c.totalWaitNS.Load() / int64(time.Millisecond),
	}
}

func (c *Coordinator) setHolder(actor string) {
	c.holderMu.Lock()
	c.holder = strings.TrimSpace(actor)
	c.holderMu.Unlock()
}

// WriteGuardDecision describes whether an autonomous control loop is permitted
// to write to Sub2API.
type WriteGuardDecision struct {
	Allowed bool
	Reason  string
}

// CheckSub2SchedulerWriteGuard evaluates the global Sub2API write lock,
// scheduler-specific write lock, and caller policy toggle in one canonical
// order so all control loops enforce identical read-only safety boundaries.
func CheckSub2SchedulerWriteGuard(policyEnabled bool, policyDisabledReason string) WriteGuardDecision {
	if sub2api.WriteDisabled() {
		return WriteGuardDecision{
			Allowed: false,
			Reason:  "全局只读保护已开启（SUB2API_WRITE_DISABLED=true）",
		}
	}
	if sub2api.IsSchedulerWriteDisabled() {
		return WriteGuardDecision{
			Allowed: false,
			Reason:  "全局只读保护已开启（SUB2API_SCHEDULER_WRITE_DISABLED=true）",
		}
	}
	if !policyEnabled {
		reason := strings.TrimSpace(policyDisabledReason)
		if reason == "" {
			reason = "自动写入开关未开启"
		}
		return WriteGuardDecision{Allowed: false, Reason: reason}
	}
	return WriteGuardDecision{Allowed: true}
}

// CountApplyingActions returns the number of in-flight autopilot actions whose
// Sub2API write outcome still needs reconciliation.
func CountApplyingActions(ctx context.Context, db *gorm.DB) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var unresolved int64
	if err := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ?", "applying").
		Count(&unresolved).Error; err != nil {
		return 0, err
	}
	return unresolved, nil
}

// RequireNoApplyingActions fails closed when unresolved applying actions exist.
func RequireNoApplyingActions(ctx context.Context, db *gorm.DB, subject string) error {
	unresolved, err := CountApplyingActions(ctx, db)
	if err != nil {
		return err
	}
	if unresolved > 0 {
		if strings.TrimSpace(subject) == "" {
			subject = "自动写入"
		}
		return fmt.Errorf("存在结果待核对的操作，%s已冻结", subject)
	}
	return nil
}
