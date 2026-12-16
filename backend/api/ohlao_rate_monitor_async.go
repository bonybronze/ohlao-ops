package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

const (
	rateMonitorJobTTL        = 15 * time.Minute
	rateMonitorJobMaxEntries = 64
)

type rateMonitorRefresh struct {
	running    bool
	token      string
	err        string
	retryAt    time.Time
	finishedAt time.Time
	touchedAt  time.Time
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
	var job rateMonitorRefresh
	if existing := d.rateMonitorJobs[key]; existing != nil {
		job = *existing
	}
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

func (d *Deps) cleanupRateMonitorJobsLocked(now time.Time, protectKey string) {
	if len(d.rateMonitorJobs) == 0 {
		return
	}
	for k, entry := range d.rateMonitorJobs {
		if entry == nil {
			delete(d.rateMonitorJobs, k)
			continue
		}
		if k == protectKey || entry.running {
			continue
		}
		if !entry.finishedAt.IsZero() && now.Sub(entry.finishedAt) >= rateMonitorJobTTL && !now.Before(entry.retryAt) {
			delete(d.rateMonitorJobs, k)
		}
	}
	if _, exists := d.rateMonitorJobs[protectKey]; exists || len(d.rateMonitorJobs) < rateMonitorJobMaxEntries {
		return
	}
	for len(d.rateMonitorJobs) >= rateMonitorJobMaxEntries {
		evictKey := ""
		var evictAt time.Time
		for k, entry := range d.rateMonitorJobs {
			if k == protectKey || entry == nil || entry.running {
				continue
			}
			ts := entry.finishedAt
			if ts.IsZero() {
				ts = entry.touchedAt
			}
			if evictKey == "" || ts.Before(evictAt) {
				evictKey = k
				evictAt = ts
			}
		}
		if evictKey == "" {
			break
		}
		delete(d.rateMonitorJobs, evictKey)
	}
}

// A page read only schedules work. Its cancellation does not abandon collection;
// repeated reads join the same bounded job and failures retain the last snapshot.
func (d *Deps) startRateMonitorRefresh(key, token string, refresh, force bool, collect func(context.Context) error) {
	now := time.Now()
	d.rateMonitorMu.Lock()
	defer d.rateMonitorMu.Unlock()
	if d.rateMonitorJobs == nil {
		d.rateMonitorJobs = make(map[string]*rateMonitorRefresh)
	}
	d.cleanupRateMonitorJobsLocked(now, key)
	job := d.rateMonitorJobs[key]
	if job == nil {
		job = &rateMonitorRefresh{touchedAt: now}
		d.rateMonitorJobs[key] = job
	} else {
		job.touchedAt = now
	}
	if (!refresh && job.err == "") || job.running || (token != "" && token == job.token) || (!force && now.Before(job.retryAt)) {
		return
	}
	job.running, job.err, job.token = true, "", token
	baseCtx := d.ShutdownCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	jobTimeout := 90 * time.Second
	if force {
		jobTimeout = 5 * time.Minute
	}
	d.asyncWG.Add(1)
	go func() {
		defer d.asyncWG.Done()
		ctx, cancel := context.WithTimeout(baseCtx, jobTimeout)
		defer cancel()
		err := collect(ctx)
		doneAt := time.Now()
		d.rateMonitorMu.Lock()
		defer d.rateMonitorMu.Unlock()
		job.running = false
		job.finishedAt = doneAt
		job.touchedAt = doneAt
		if err != nil {
			job.err = err.Error()
			job.retryAt = doneAt.Add(30 * time.Second)
		} else {
			job.retryAt = time.Time{}
		}
		d.cleanupRateMonitorJobsLocked(doneAt, key)
	}()
}
