package api

import (
	"context"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/storage"
)

func runChannelBatch(ctx context.Context, d *Deps, channels []storage.Channel, work func(storage.Channel)) {
	if runner, ok := d.Monitor.(interface {
		RunChannelBatch(context.Context, []storage.Channel, func(storage.Channel))
	}); ok {
		runner.RunChannelBatch(ctx, channels, work)
		return
	}
	monitor.RunChannelBatch(ctx, channels, config.SchedulerConfig{}.WithDefaults().Concurrency, work)
}
