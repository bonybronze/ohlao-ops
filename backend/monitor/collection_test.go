package monitor

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestCollectionBoundedParallelismAndCancellation(t *testing.T) {
	s := &Service{}
	s.ConfigureConcurrency(3)
	channels := make([]storage.Channel, 9)
	var active, peak, completed atomic.Int32
	started := make(chan struct{}, 9)
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.scanChannels(ctx, channels, func(storage.Channel) {
			n := active.Add(1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			started <- struct{}{}
			<-release
			active.Add(-1)
			completed.Add(1)
		})
		close(done)
	}()
	for i := 0; i < 3; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("configured workers did not start concurrently")
		}
	}
	cancel()
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled collection did not stop")
	}
	if peak.Load() != 3 || completed.Load() != 3 {
		t.Fatalf("peak=%d completed=%d", peak.Load(), completed.Load())
	}
	// A later round still runs after cancellation.
	s.scanChannels(context.Background(), channels, func(storage.Channel) { completed.Add(1) })
	if completed.Load() != 12 {
		t.Fatal("subsequent round did not recover")
	}
}

func TestCollectionSerializesOneChannelButNotOtherChannels(t *testing.T) {
	s := &Service{}
	release, err := s.lockChannel(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.lockChannel(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	other()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.lockChannel(ctx, 1); err == nil {
		t.Fatal("overlapping same-channel job was not blocked")
	}
	release()
	retry, err := s.lockChannel(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	retry()
}
