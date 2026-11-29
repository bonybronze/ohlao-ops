package monitor

import (
	"context"
	"sync"

	"github.com/bejix/upstream-ops/backend/storage"
)

// ConfigureConcurrency is called at startup and by the existing config-apply path.
func (s *Service) ConfigureConcurrency(n int) {
	if n < 1 {
		n = 1
	}
	if n > 32 {
		n = 32
	}
	s.concurrency.Store(int32(n))
}

func (s *Service) scanChannels(ctx context.Context, channels []storage.Channel, work func(storage.Channel)) {
	RunChannelBatch(ctx, channels, int(s.concurrency.Load()), work)
}

// RunChannelBatch is the common bounded, cancellation-aware collection loop.
// Selection and per-provider deadlines remain with the owning workflow.
func RunChannelBatch(ctx context.Context, channels []storage.Channel, n int, work func(storage.Channel)) {
	if n < 1 {
		n = 1
	}
	if n > len(channels) {
		n = len(channels)
	}
	jobs := make(chan storage.Channel)
	var workers sync.WaitGroup
	for i := 0; i < n; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for channel := range jobs {
				if ctx.Err() != nil {
					return
				}
				work(channel)
			}
		}()
	}
	for _, channel := range channels {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case jobs <- channel:
		}
	}
	close(jobs)
	workers.Wait()
}

// RunChannelBatch shares the configured worker bound with manual collection.
func (s *Service) RunChannelBatch(ctx context.Context, channels []storage.Channel, work func(storage.Channel)) {
	s.scanChannels(ctx, channels, work)
}

// A slow provider cannot block other providers, but two jobs must not refresh the
// same provider's login token concurrently. Waiting honours the caller's timeout.
func (s *Service) lockChannel(ctx context.Context, id uint) (func(), error) {
	lock, _ := s.channelLocks.LoadOrStore(id, make(chan struct{}, 1))
	gate := lock.(chan struct{})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
