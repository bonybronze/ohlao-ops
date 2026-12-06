package api

import (
	"context"
	"sync"
	"time"
)

// channelCacheInvalidator clears derived caches when a channel or shared
// accounting configuration changes. channelID == 0 indicates a global change.
type channelCacheInvalidator func(ctx context.Context, d *Deps, channelID uint)

var (
	channelCacheInvalidatorsMu sync.RWMutex
	channelCacheInvalidators   []channelCacheInvalidator
)

func registerChannelCacheInvalidator(fn channelCacheInvalidator) {
	if fn == nil {
		return
	}
	channelCacheInvalidatorsMu.Lock()
	channelCacheInvalidators = append(channelCacheInvalidators, fn)
	channelCacheInvalidatorsMu.Unlock()
}

// invalidateChannelRelatedCaches notifies all registered cache invalidators
// when channel or shared rate configuration changes.
func invalidateChannelRelatedCaches(parent context.Context, d *Deps, channelID uint) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	channelCacheInvalidatorsMu.RLock()
	fns := append([]channelCacheInvalidator(nil), channelCacheInvalidators...)
	channelCacheInvalidatorsMu.RUnlock()

	for _, fn := range fns {
		fn(ctx, d, channelID)
	}
}
