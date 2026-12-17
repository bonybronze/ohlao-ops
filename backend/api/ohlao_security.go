package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/security"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func buildSecurityEngine(d *Deps) *security.Engine {
	var authEnabledFn func() bool
	var schedModeFn func() string
	if d != nil && d.Runtime != nil {
		authEnabledFn = func() bool {
			if cfg, err := config.LoadFile(d.Runtime.ConfigPath()); err == nil {
				return cfg.Auth.Enabled
			}
			return true
		}
		schedModeFn = func() string {
			if cfg, err := config.LoadFile(d.Runtime.ConfigPath()); err == nil {
				return cfg.Scheduler.Adaptive.Mode
			}
			return "observe"
		}
	}
	var store *storage.SecurityStore
	if d != nil && d.DB != nil {
		store = storage.NewSecurityStore(d.DB)
	}
	return security.NewEngine(
		d.DB,
		openSub2DB,
		d.Channels,
		store,
		d.Dispatcher,
		d.loginLimiter(),
		authEnabledFn,
		schedModeFn,
		d.Log,
	)
}

// RunScheduledSecurityGuard executes a periodic read-only security scan and dispatches alerts if enabled.
func RunScheduledSecurityGuard(ctx context.Context, d *Deps) error {
	if d == nil || d.DB == nil {
		return nil
	}
	engine := buildSecurityEngine(d)
	_, err := engine.EvaluateAndNotify(ctx, "24h", false)
	return err
}

const (
	securityOverviewCacheTTL     = 10 * time.Second
	securityOverviewLongCacheTTL = 45 * time.Second
)

type securityOverviewCacheEntry struct {
	expiresAt time.Time
	overview  *security.OverviewResponse
}

type securityOverviewFlight struct {
	done     chan struct{}
	overview *security.OverviewResponse
	err      error
}

func invalidateSecurityOverviewCache(d *Deps) {
	if d == nil {
		return
	}
	d.securityOverviewMu.Lock()
	if d.securityOverviewCache != nil {
		clear(d.securityOverviewCache)
	}
	d.securityOverviewMu.Unlock()
}

func getCachedSecurityOverview(d *Deps, windowRaw string, force bool, reqCtx context.Context) (*security.OverviewResponse, error) {
	windowKey, _, dur := security.ParseWindow(windowRaw)

	d.securityOverviewMu.Lock()
	if !force && d.securityOverviewCache != nil {
		if entry, ok := d.securityOverviewCache[windowKey]; ok && time.Now().Before(entry.expiresAt) {
			d.securityOverviewMu.Unlock()
			return entry.overview, nil
		}
	}
	if !force && d.securityOverviewInflight != nil {
		if existing, ok := d.securityOverviewInflight[windowKey]; ok {
			d.securityOverviewMu.Unlock()
			select {
			case <-existing.done:
				return existing.overview, existing.err
			case <-reqCtx.Done():
				return nil, reqCtx.Err()
			}
		}
	}
	if d.securityOverviewInflight == nil {
		d.securityOverviewInflight = make(map[string]*securityOverviewFlight)
	}
	flight := &securityOverviewFlight{done: make(chan struct{})}
	d.securityOverviewInflight[windowKey] = flight
	d.securityOverviewMu.Unlock()

	baseCtx := d.ShutdownCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	scanTimeout := 15 * time.Second
	cacheTTL := securityOverviewCacheTTL
	if dur > 24*time.Hour {
		scanTimeout = 25 * time.Second
		cacheTTL = securityOverviewLongCacheTTL
	}
	scanCtx, cancel := context.WithTimeout(baseCtx, scanTimeout)
	overview, err := buildSecurityEngine(d).Scan(scanCtx, windowKey)
	cancel()

	d.securityOverviewMu.Lock()
	if d.securityOverviewInflight[windowKey] == flight {
		delete(d.securityOverviewInflight, windowKey)
	}
	if err == nil && overview != nil {
		if d.securityOverviewCache == nil {
			d.securityOverviewCache = make(map[string]securityOverviewCacheEntry)
		}
		now := time.Now()
		for k, entry := range d.securityOverviewCache {
			if !now.Before(entry.expiresAt) {
				delete(d.securityOverviewCache, k)
			}
		}
		d.securityOverviewCache[windowKey] = securityOverviewCacheEntry{
			expiresAt: now.Add(cacheTTL),
			overview:  overview,
		}
	}
	flight.overview = overview
	flight.err = err
	close(flight.done)
	d.securityOverviewMu.Unlock()

	return overview, err
}

func ohlaoSecurityOverview(c *gin.Context, d *Deps) {
	if d == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("security dependencies unavailable"))
		return
	}
	window := c.DefaultQuery("window", "24h")
	force := c.Query("force") == "1" || strings.EqualFold(strings.TrimSpace(c.Query("force")), "true")
	overview, err := getCachedSecurityOverview(d, window, force, c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": overview})
}

func ohlaoSecurityEvents(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": []storage.SecurityEvent{}, "total": 0}})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))
	var ackFilter *bool
	switch strings.ToLower(strings.TrimSpace(c.Query("acknowledged"))) {
	case "true":
		v := true
		ackFilter = &v
	case "false":
		v := false
		ackFilter = &v
	}
	store := storage.NewSecurityStore(d.DB)
	items, total, err := store.ListEvents(storage.SecurityEventFilter{
		Category:     c.Query("category"),
		Severity:     c.Query("severity"),
		Acknowledged: ackFilter,
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": items, "total": total}})
}

func ohlaoAckSecurityEvent(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("security database unavailable"))
		return
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var req struct {
		Acknowledged *bool `json:"acknowledged"`
	}
	_ = c.ShouldBindJSON(&req)
	acknowledged := true
	if req.Acknowledged != nil {
		acknowledged = *req.Acknowledged
	}
	store := storage.NewSecurityStore(d.DB)
	updated, err := store.AcknowledgeEvent(id, acknowledged)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	invalidateSecurityOverviewCache(d)
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func ohlaoScanSecurity(c *gin.Context, d *Deps) {
	if d == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("security dependencies unavailable"))
		return
	}
	var req struct {
		Window string `json:"window"`
		Notify bool   `json:"notify"`
	}
	_ = c.ShouldBindJSON(&req)
	if strings.TrimSpace(req.Window) == "" {
		req.Window = c.DefaultQuery("window", "24h")
	}
	engine := buildSecurityEngine(d)
	overview, err := engine.EvaluateAndNotify(c.Request.Context(), req.Window, req.Notify)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	invalidateSecurityOverviewCache(d)
	c.JSON(http.StatusOK, gin.H{"data": overview})
}

func ohlaoGetSecurityPolicy(c *gin.Context, d *Deps) {
	var store *storage.SecurityStore
	if d != nil && d.DB != nil {
		store = storage.NewSecurityStore(d.DB)
	}
	c.JSON(http.StatusOK, gin.H{"data": security.LoadPolicy(store)})
}

func ohlaoSaveSecurityPolicy(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("security database unavailable"))
		return
	}
	var req security.SecurityPolicy
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	store := storage.NewSecurityStore(d.DB)
	saved, err := security.SavePolicy(store, req)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	invalidateSecurityOverviewCache(d)
	c.JSON(http.StatusOK, gin.H{"data": saved})
}
