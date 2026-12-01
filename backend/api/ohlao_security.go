package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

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
	_, err := engine.EvaluateAndNotify(ctx, "1h", false)
	return err
}

func ohlaoSecurityOverview(c *gin.Context, d *Deps) {
	if d == nil {
		fail(c, http.StatusServiceUnavailable, nil)
		return
	}
	window := c.DefaultQuery("window", "1h")
	engine := buildSecurityEngine(d)
	overview, err := engine.Scan(c.Request.Context(), window)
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
		fail(c, http.StatusServiceUnavailable, nil)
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
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func ohlaoScanSecurity(c *gin.Context, d *Deps) {
	if d == nil {
		fail(c, http.StatusServiceUnavailable, nil)
		return
	}
	var req struct {
		Window string `json:"window"`
		Notify bool   `json:"notify"`
	}
	_ = c.ShouldBindJSON(&req)
	if strings.TrimSpace(req.Window) == "" {
		req.Window = c.DefaultQuery("window", "1h")
	}
	engine := buildSecurityEngine(d)
	overview, err := engine.EvaluateAndNotify(c.Request.Context(), req.Window, req.Notify)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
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
		fail(c, http.StatusServiceUnavailable, nil)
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
	c.JSON(http.StatusOK, gin.H{"data": saved})
}
