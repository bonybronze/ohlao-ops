package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type rateMonitorRefresh struct {
	running    bool
	token      string
	err        string
	retryAt    time.Time
	finishedAt time.Time
}

func ohlaoRateMonitor(c *gin.Context, d *Deps) {
	view := strings.TrimSpace(c.Query("view"))
	ratesOnly := view == "rates"
	businessOnly := view == "business"
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	r := ohlaoBillingRangeFromQuery(c)
	channelKey := ohlaoRateMonitorChannelKey(channelIDs)
	key := ohlaoRateMonitorCacheKey(r, channelKey)
	ttl := ohlaoRateMonitorCacheTTL(r)
	if ratesOnly {
		key += ":rates"
		ttl = ohlaoRateMonitorTodayCacheTTL
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	readAt := time.Now()
	snapshot, sampledAt, found, err := loadOHLaoRateMonitorCache(ctx, d.DB, key, -1)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if !found {
		snapshot = ohlaoRateMonitorSnapshot{
			Billing: ohlaoRateMonitorBilling{RangeKey: r.Key, RangeStart: r.StartLabel, RangeEnd: r.EndLabel},
			Items:   []ohlaoRateMonitorItem{}, Business: []ohlaoBusinessAnalysis{}, BusinessChannels: []ohlaoBusinessAnalysis{},
		}
	} else {
		snapshot.CachedAt = &sampledAt
	}
	force := ohlaoRateMonitorForceRefresh(c)
	recompute := ohlaoRateMonitorRecompute(c)
	token := c.Query("force_token")
	refresh := !found || time.Since(sampledAt) >= ttl || force || recompute
	previousSnapshot := snapshot
	d.startRateMonitorRefresh(key, token, refresh, force || recompute, func(ctx context.Context) error {
		next, err := collectOHLaoRateMonitorSnapshot(ctx, d, channelIDs, r, ratesOnly, force)
		if err != nil {
			return err
		}
		if force && found {
			next.ReconcileDiff = buildOHLaoReconcileDiff(previousSnapshot, next, &sampledAt)
		}
		next.CacheToken = token
		return saveOHLaoRateMonitorCache(ctx, d.DB, key, r, channelKey, next)
	})
	d.rateMonitorMu.Lock()
	job := *d.rateMonitorJobs[key]
	d.rateMonitorMu.Unlock()
	snapshot.HasSnapshot = found
	snapshot.Refreshing = job.running || (job.err == "" && (!found || job.finishedAt.After(readAt)))
	snapshot.RefreshError = job.err
	snapshot.CanWrite = found && !sub2api.IsSchedulerWriteDisabled()
	snapshot.CacheStatus = "hit"
	if job.running {
		snapshot.CacheStatus = "collecting"
	} else if job.err != "" {
		snapshot.CacheStatus = "failed"
		snapshot.NextRetryAt = &job.retryAt
	}
	if businessOnly {
		snapshot.Items = []ohlaoRateMonitorItem{}
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

// A page read only schedules work. Its cancellation does not abandon collection;
// repeated reads join the same bounded job and failures retain the last snapshot.
func (d *Deps) startRateMonitorRefresh(key, token string, refresh, force bool, collect func(context.Context) error) {
	d.rateMonitorMu.Lock()
	defer d.rateMonitorMu.Unlock()
	if d.rateMonitorJobs == nil {
		d.rateMonitorJobs = make(map[string]*rateMonitorRefresh)
	}
	job := d.rateMonitorJobs[key]
	if job == nil {
		job = &rateMonitorRefresh{}
		d.rateMonitorJobs[key] = job
	}
	if (!refresh && job.err == "") || job.running || (token != "" && token == job.token) || (!force && time.Now().Before(job.retryAt)) {
		return
	}
	job.running, job.err, job.token = true, "", token
	baseCtx := d.ShutdownCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	d.asyncWG.Add(1)
	go func() {
		defer d.asyncWG.Done()
		ctx, cancel := context.WithTimeout(baseCtx, 90*time.Second)
		defer cancel()
		err := collect(ctx)
		d.rateMonitorMu.Lock()
		defer d.rateMonitorMu.Unlock()
		job.running = false
		job.finishedAt = time.Now()
		if err != nil {
			job.err = err.Error()
			job.retryAt = time.Now().Add(30 * time.Second)
		} else {
			job.retryAt = time.Time{}
		}
	}()
}
