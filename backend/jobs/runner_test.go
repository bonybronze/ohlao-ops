package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerExecutesRecordsHeartbeatAndGracefullyStops(t *testing.T) {
	r := NewRunner(nil)
	var runs atomic.Int32
	r.RegisterPeriodic("sample", 0, 20*time.Millisecond, func(ctx context.Context) error {
		n := runs.Add(1)
		if n == 1 {
			return errors.New("transient error")
		}
		return nil
	})

	r.Start(context.Background())
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && runs.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() < 2 {
		t.Fatalf("expected at least 2 runs, got %d", runs.Load())
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := r.Stop(stopCtx); err != nil {
		t.Fatalf("stop failed: %v", err)
	}

	hbs := r.Heartbeats()
	if len(hbs) != 1 {
		t.Fatalf("expected 1 heartbeat, got %d", len(hbs))
	}
	hb := hbs[0]
	if hb.Name != "sample" || hb.Running || hb.LastSuccessAt == nil || hb.ConsecutiveFailures != 0 || hb.LastError != "" {
		t.Fatalf("unexpected final heartbeat: %+v", hb)
	}
}

func TestRunnerStopRespectsTimeoutOnStuckJob(t *testing.T) {
	r := NewRunner(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	r.RegisterPeriodic("stuck", 0, time.Second, func(ctx context.Context) error {
		close(started)
		<-release
		return nil
	})

	r.Start(context.Background())
	<-started

	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := r.Stop(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}

	close(release)
	drainCtx, drainCancel := context.WithTimeout(context.Background(), time.Second)
	defer drainCancel()
	if err := r.Stop(drainCtx); err != nil {
		t.Fatalf("expected clean drain after release, got %v", err)
	}
}
