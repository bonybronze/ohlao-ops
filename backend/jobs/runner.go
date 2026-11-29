// Package jobs manages lifecycle, shutdown coordination, and standardized
// heartbeats for background workers outside robfig/cron.
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Heartbeat captures the latest execution status of a managed background job.
type Heartbeat struct {
	Name                string     `json:"name"`
	Running             bool       `json:"running"`
	LastStartedAt       *time.Time `json:"last_started_at,omitempty"`
	LastFinishedAt      *time.Time `json:"last_finished_at,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastDurationMS      int64      `json:"last_duration_ms"`
	LastError           string     `json:"last_error,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
}

type jobEntry struct {
	name     string
	interval time.Duration
	initial  time.Duration
	run      func(context.Context) error
	status   Heartbeat
}

// Runner owns background workers under a shared root context and WaitGroup.
type Runner struct {
	log     *slog.Logger
	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	entries []*jobEntry
}

// NewRunner constructs a background worker runner.
func NewRunner(log *slog.Logger) *Runner {
	return &Runner{log: log}
}

// RegisterPeriodic schedules fn at a fixed interval after an initial delay.
// It must be called before Start.
func (r *Runner) RegisterPeriodic(name string, initialDelay, interval time.Duration, fn func(context.Context) error) {
	if r == nil || fn == nil || interval <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return
	}
	r.entries = append(r.entries, &jobEntry{
		name:     name,
		interval: interval,
		initial:  initialDelay,
		run:      fn,
		status:   Heartbeat{Name: name},
	})
}

// Start launches all registered workers and returns immediately.
func (r *Runner) Start(parent context.Context) {
	if r == nil {
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	r.cancel = cancel
	r.started = true
	entries := append([]*jobEntry(nil), r.entries...)
	r.mu.Unlock()

	for _, entry := range entries {
		entry := entry
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			r.loopEntry(ctx, entry)
		}()
	}
}

func (r *Runner) loopEntry(ctx context.Context, entry *jobEntry) {
	delay := entry.initial
	if delay <= 0 {
		r.executeOnce(ctx, entry)
		delay = entry.interval
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			r.executeOnce(ctx, entry)
			timer.Reset(entry.interval)
		}
	}
}

func (r *Runner) executeOnce(ctx context.Context, entry *jobEntry) {
	if ctx.Err() != nil {
		return
	}
	started := time.Now()
	r.mu.Lock()
	entry.status.Running = true
	entry.status.LastStartedAt = &started
	r.mu.Unlock()

	err := entry.run(ctx)
	finished := time.Now()
	durationMS := finished.Sub(started).Milliseconds()

	r.mu.Lock()
	entry.status.Running = false
	entry.status.LastFinishedAt = &finished
	entry.status.LastDurationMS = durationMS
	if err != nil {
		entry.status.LastError = err.Error()
		entry.status.ConsecutiveFailures++
	} else {
		entry.status.LastError = ""
		entry.status.ConsecutiveFailures = 0
		entry.status.LastSuccessAt = &finished
	}
	r.mu.Unlock()

	if err != nil && ctx.Err() == nil && r.log != nil {
		r.log.Warn("background job failed", "job", entry.name, "err", err)
	}
}

// Stop cancels all managed workers and waits until they exit or ctx expires.
func (r *Runner) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return nil
	}
	cancel := r.cancel
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()

	if ctx == nil {
		<-done
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Heartbeats returns a consistent snapshot of all registered worker statuses.
func (r *Runner) Heartbeats() []Heartbeat {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Heartbeat, 0, len(r.entries))
	for _, entry := range r.entries {
		out = append(out, entry.status)
	}
	return out
}
