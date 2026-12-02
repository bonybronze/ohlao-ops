package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/dispatch"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type ohlaoAdaptiveDispatchSnapshot struct {
	GeneratedAt  time.Time                       `json:"generated_at"`
	Config       config.AdaptiveDispatchConfig   `json:"config"`
	Run          *storage.AdaptiveDispatchRun    `json:"run"`
	States       []storage.AdaptiveDispatchState `json:"states"`
	Counts       map[string]int                  `json:"counts"`
	Events       []storage.AdaptiveDispatchEvent `json:"events"`
	AppliedCount int                             `json:"applied_count"`
	CanWrite     bool                            `json:"can_write"`
}

type ohlaoAdaptiveDispatchPatch struct {
	Enabled              *bool    `json:"enabled"`
	Mode                 *string  `json:"mode"`
	Preset               *string  `json:"preset"`
	PriorityProfile      *string  `json:"priority_profile"`
	EnabledGroupIDs      *[]int64 `json:"enabled_group_ids"`
	AutoPriority         *bool    `json:"auto_priority"`
	AutoPause            *bool    `json:"auto_pause"`
	AutoRecover          *bool    `json:"auto_recover"`
	BalanceGuardEnabled  *bool    `json:"balance_guard_enabled"`
	HalfOpenProbeEnabled *bool    `json:"half_open_probe_enabled"`
	EmergencyManual      *bool    `json:"emergency_manual"`
	EmergencyAuto        *bool    `json:"emergency_auto"`
	MinAvailablePerGroup *int     `json:"min_available_per_group"`
	QueueGuardEnabled    *bool    `json:"queue_guard_enabled"`
	QueueDepthThreshold  *int64   `json:"queue_depth_threshold"`
	IntervalSeconds      *int     `json:"interval_seconds"`
	ConfirmationSeconds  *int     `json:"confirmation_seconds"`
	CooldownSeconds      *int     `json:"cooldown_seconds"`
	ObservePriority      *int64   `json:"observe_priority"`
	DegradedPriority     *int64   `json:"degraded_priority"`
	OpenPriority         *int64   `json:"open_priority"`
}

func ohlaoAdaptiveDispatch(c *gin.Context, d *Deps) {
	ctx, cancel := contextWithTimeout(c, 3*time.Second)
	defer cancel()
	snapshot, err := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func ohlaoSetAdaptiveDispatch(c *gin.Context, d *Deps) {
	if d == nil || d.Runtime == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("runtime config is unavailable"))
		return
	}
	var patch ohlaoAdaptiveDispatchPatch
	if err := c.ShouldBindJSON(&patch); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	path := d.Runtime.ConfigPath()
	cfg, err := config.LoadFile(path)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	previousAdaptive := cfg.Scheduler.Adaptive.WithDefaults()
	adaptive, err := applyAdaptiveDispatchPatch(cfg.Scheduler.Adaptive, patch)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cfg.Scheduler.Adaptive = adaptive
	if err := config.Save(path, cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	manualEmergencyChanged := previousAdaptive.EmergencyManual != adaptive.EmergencyManual
	if _, err := d.Runtime.ApplyFromFile(); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if manualEmergencyChanged {
		runCtx, runCancel := context.WithTimeout(context.Background(), 25*time.Second)
		err := RunOHLaoRateMarginGuard(runCtx, d)
		runCancel()
		if err != nil && d.Log != nil {
			d.Log.Warn("manual emergency guard run failed", "err", err)
		}
	}

	ctx, cancel := contextWithTimeout(c, 3*time.Second)
	defer cancel()
	snapshot, err := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

// ohlaoRunAdaptiveDispatch evaluates the current rules on demand using the same
// advisory lock, writer, and prober hooks as the scheduled loop.
func ohlaoRunAdaptiveDispatch(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Runtime == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("adaptive dispatch is unavailable"))
		return
	}
	configPath := d.Runtime.ConfigPath()
	cfg, err := config.LoadFile(configPath)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	adaptive := cfg.Scheduler.Adaptive.WithDefaults()
	if !adaptive.Enabled {
		fail(c, http.StatusConflict, errors.New("adaptive dispatch is disabled"))
		return
	}
	timeout := time.Duration(adaptive.RunTimeoutSeconds) * time.Second
	if timeout < 25*time.Second {
		timeout = 25 * time.Second
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	service := dispatch.NewService(adaptive, d.DB, openSub2DB, d.Log)
	service.SetWriter(newSub2APIWriter())
	service.SetProber(func(probeCtx context.Context, accountID int64) (bool, string) {
		subDB, openErr := openSub2DB(probeCtx)
		if openErr != nil {
			return false, ""
		}
		return ProbeSub2APIAccountByID(probeCtx, subDB, configPath, accountID)
	})
	if err := service.Run(ctx); err != nil {
		fail(c, http.StatusBadGateway, fmt.Errorf("run adaptive dispatch: %w", err))
		return
	}
	snapshot, err := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

// ohlaoRollbackAdaptiveDispatch restores every account modified by adaptive
// dispatch back to its recorded operator baseline priority and clears
// automated temporary pauses.
func ohlaoRollbackAdaptiveDispatch(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("adaptive dispatch storage is unavailable"))
		return
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED")), "true") {
		fail(c, http.StatusConflict, errors.New("Sub2API 写入已被环境变量禁用，无法回滚"))
		return
	}
	ctx, cancel := contextWithTimeout(c, 25*time.Second)
	defer cancel()

	store := storage.NewAdaptiveDispatchStates(d.DB)
	states, err := store.List(ctx)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	writer := newSub2APIWriter()
	rolledBack := 0
	failed := 0
	errMsgs := []string{}
	now := time.Now()

	for i := range states {
		st := &states[i]
		if !st.PriorityApplied && !st.PauseApplied {
			continue
		}
		prevPriority := st.AutoPriority
		if prevPriority <= 0 {
			prevPriority = st.ActualPriority
		}
		if st.PriorityApplied {
			if _, err := writer.SetAccountPriority(ctx, st.AccountID, st.BaselinePriority, "operator rollback to baseline"); err != nil {
				failed++
				errMsgs = append(errMsgs, fmt.Sprintf("#%d(%s): %v", st.AccountID, st.AccountName, err))
				continue
			}
		}
		if st.PauseApplied {
			if _, err := writer.ClearAccountAutoPause(ctx, st.AccountID, "ohlao-auto:"); err != nil {
				failed++
				errMsgs = append(errMsgs, fmt.Sprintf("#%d(%s): %v", st.AccountID, st.AccountName, err))
				continue
			}
		}
		st.PriorityApplied = false
		st.AutoPriority = 0
		st.PauseApplied = false
		st.ActionApplied = false
		st.State = string(dispatch.StateHealthy)
		st.RecommendedState = string(dispatch.StateHealthy)
		st.ActualPriority = st.BaselinePriority
		st.ActualAvailable = true
		st.LastAction = "rollback"
		st.LastReason = "管理员一键恢复至人工基线"
		st.LastActionAt = &now
		if saveErr := store.Save(ctx, st); saveErr != nil {
			failed++
			errMsgs = append(errMsgs, fmt.Sprintf("#%d(%s): %v", st.AccountID, st.AccountName, saveErr))
			continue
		}
		_ = store.RecordEvent(ctx, &storage.AdaptiveDispatchEvent{
			AccountID:        st.AccountID,
			AccountName:      st.AccountName,
			Action:           "rollback",
			PreviousPriority: prevPriority,
			TargetPriority:   st.BaselinePriority,
			Reason:           "管理员一键恢复至人工基线",
			Mode:             "rollback",
			CreatedAt:        now,
		})
		rolledBack++
	}

	snapshot, err := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"rolled_back": rolledBack,
		"failed":      failed,
		"errors":      errMsgs,
		"snapshot":    snapshot,
	}})
}

// ohlaoRecalibrateAdaptiveDispatch clears stale state-machine lockups and
// re-anchors account baseline priorities to live Sub2API values without
// mutating upstream account priorities.
func ohlaoRecalibrateAdaptiveDispatch(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("adaptive dispatch storage is unavailable"))
		return
	}
	ctx, cancel := contextWithTimeout(c, 25*time.Second)
	defer cancel()

	sub2DB, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("sub2api database is unavailable: %w", err))
		return
	}

	type liveAccount struct {
		priority    int64
		status      string
		schedulable bool
		tempUntil   sql.NullTime
		tempReason  string
	}
	rows, err := sub2DB.QueryContext(ctx, `
		select id, coalesce(priority, 0), coalesce(status, ''), coalesce(schedulable, false),
		       temp_unschedulable_until, coalesce(temp_unschedulable_reason, '')
		from accounts
		where deleted_at is null
	`)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	defer rows.Close()

	liveByID := map[int64]liveAccount{}
	for rows.Next() {
		var id int64
		var item liveAccount
		if scanErr := rows.Scan(&id, &item.priority, &item.status, &item.schedulable, &item.tempUntil, &item.tempReason); scanErr != nil {
			fail(c, http.StatusInternalServerError, scanErr)
			return
		}
		liveByID[id] = item
	}
	if err := rows.Err(); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	store := storage.NewAdaptiveDispatchStates(d.DB)
	states, err := store.List(ctx)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	now := time.Now()
	recalibrated := 0
	for i := range states {
		st := &states[i]
		live, ok := liveByID[st.AccountID]
		if !ok {
			continue
		}
		disabled := live.status != "active" || !live.schedulable
		hasAutoPause := live.tempUntil.Valid && live.tempUntil.Time.After(now) &&
			strings.HasPrefix(strings.TrimSpace(live.tempReason), "ohlao-auto:")
		needReset := disabled || (!st.PriorityApplied && !hasAutoPause && (st.State != string(dispatch.StateHealthy) ||
			st.RecommendedState != string(dispatch.StateHealthy) ||
			st.CandidateState != "" ||
			st.PlannedChanged ||
			st.PlannedBlocked ||
			st.BaselinePriority != live.priority ||
			st.PauseApplied))
		if !needReset {
			continue
		}
		if !hasAutoPause {
			st.PauseApplied = false
		}
		if disabled {
			st.PriorityApplied = false
			st.AutoPriority = 0
		}
		if !st.PriorityApplied {
			st.BaselinePriority = live.priority
			st.HasBaselinePriority = true
		}
		available := !disabled && !(live.tempUntil.Valid && live.tempUntil.Time.After(now))
		st.State = string(dispatch.StateHealthy)
		st.RecommendedState = string(dispatch.StateHealthy)
		st.CandidateState = ""
		st.CandidateSince = nil
		st.ConsecutiveFailures = 0
		st.ProbeSuccesses = 0
		st.ActualPriority = live.priority
		st.ActualAvailable = available
		st.PlannedPriority = live.priority
		st.PlannedAvailable = available
		st.PlannedAction = "none"
		st.PlannedReason = "基线校准：已清理滞留状态并重锚基准优先级"
		st.PlannedChanged = false
		st.PlannedBlocked = false
		st.ActionApplied = false
		st.LastAction = "recalibrate"
		st.LastReason = "基线校准：已清理滞留状态并重锚基准优先级"
		st.LastActionAt = &now
		st.LastTransitionAt = &now
		if saveErr := store.Save(ctx, st); saveErr != nil {
			fail(c, http.StatusInternalServerError, saveErr)
			return
		}
		recalibrated++
	}

	if recalibrated > 0 {
		if run, runErr := store.Run(ctx); runErr == nil && run != nil {
			run.Blocked = 0
			run.PlannedChanges = 0
			run.LastResult = fmt.Sprintf("recalibrated=%d", recalibrated)
			run.UpdatedAt = now
			_ = store.SaveRun(ctx, run)
		}
		_ = store.RecordEvent(ctx, &storage.AdaptiveDispatchEvent{
			AccountID:   0,
			AccountName: fmt.Sprintf("全量基线校准（%d 个账号）", recalibrated),
			Action:      "recalibrate",
			Reason:      "已清理历史滞留状态及非活跃账号阻塞噪音，重新锚定当前线上基准优先级",
			Mode:        "recalibrate",
			CreatedAt:   now,
		})
	}

	snapshot, err := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"recalibrated": recalibrated,
		"snapshot":     snapshot,
	}})
}

func applyAdaptiveDispatchPatch(current config.AdaptiveDispatchConfig, patch ohlaoAdaptiveDispatchPatch) (config.AdaptiveDispatchConfig, error) {
	current = current.WithDefaults()
	if patch.Preset != nil {
		preset := strings.ToLower(strings.TrimSpace(*patch.Preset))
		switch preset {
		case "conservative":
			current.Preset = "conservative"
			current.ConfirmationSeconds = 180
			current.CooldownSeconds = 600
			current.ObserveErrorRate = 0.15
			current.DegradeErrorRate = 0.30
			current.OpenErrorRate = 0.65
			current.MinAvailablePerGroup = 3
		case "balanced":
			current.Preset = "balanced"
			current.ConfirmationSeconds = 60
			current.CooldownSeconds = 300
			current.ObserveErrorRate = 0.10
			current.DegradeErrorRate = 0.20
			current.OpenErrorRate = 0.50
			current.MinAvailablePerGroup = 2
		case "aggressive":
			current.Preset = "aggressive"
			current.ConfirmationSeconds = 30
			current.CooldownSeconds = 180
			current.ObserveErrorRate = 0.05
			current.DegradeErrorRate = 0.12
			current.OpenErrorRate = 0.35
			current.MinAvailablePerGroup = 1
		case "custom":
			current.Preset = "custom"
		default:
			return current, errors.New("preset must be conservative, balanced, aggressive, or custom")
		}
	}
	if patch.Enabled != nil {
		current.Enabled = *patch.Enabled
	}
	if patch.Mode != nil {
		mode := strings.ToLower(strings.TrimSpace(*patch.Mode))
		if mode != "observe" && mode != "priority" && mode != "full" {
			return current, errors.New("mode must be observe, priority, or full")
		}
		current.Mode = mode
	}
	if patch.PriorityProfile != nil {
		profile := strings.ToLower(strings.TrimSpace(*patch.PriorityProfile))
		if profile != "performance" && profile != "balanced" && profile != "profit" {
			return current, errors.New("priority_profile must be performance, balanced, or profit")
		}
		current.PriorityProfile = profile
	}
	if patch.EnabledGroupIDs != nil {
		seen := make(map[int64]struct{}, len(*patch.EnabledGroupIDs))
		cleaned := make([]int64, 0, len(*patch.EnabledGroupIDs))
		for _, id := range *patch.EnabledGroupIDs {
			if id <= 0 {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			cleaned = append(cleaned, id)
		}
		current.EnabledGroupIDs = cleaned
	}
	if patch.AutoPriority != nil {
		current.AutoPriority = *patch.AutoPriority
	}
	if patch.AutoPause != nil {
		current.AutoPause = *patch.AutoPause
	}
	if patch.AutoRecover != nil {
		current.AutoRecover = *patch.AutoRecover
	}
	if patch.BalanceGuardEnabled != nil {
		current.BalanceGuardEnabled = *patch.BalanceGuardEnabled
	}
	if patch.HalfOpenProbeEnabled != nil {
		current.HalfOpenProbeEnabled = *patch.HalfOpenProbeEnabled
	}
	if patch.EmergencyManual != nil {
		current.EmergencyManual = *patch.EmergencyManual
	}
	if patch.EmergencyAuto != nil {
		current.EmergencyAuto = *patch.EmergencyAuto
	}
	customThresholdTouched := false
	if patch.MinAvailablePerGroup != nil {
		if *patch.MinAvailablePerGroup < 1 || *patch.MinAvailablePerGroup > 100 {
			return current, errors.New("min_available_per_group must be between 1 and 100")
		}
		current.MinAvailablePerGroup = *patch.MinAvailablePerGroup
		customThresholdTouched = true
	}
	if patch.QueueGuardEnabled != nil {
		current.QueueGuardEnabled = *patch.QueueGuardEnabled
	}
	if patch.QueueDepthThreshold != nil {
		if *patch.QueueDepthThreshold < 1 || *patch.QueueDepthThreshold > 1_000_000 {
			return current, errors.New("queue_depth_threshold must be between 1 and 1000000")
		}
		current.QueueDepthThreshold = *patch.QueueDepthThreshold
		customThresholdTouched = true
	}
	if patch.IntervalSeconds != nil {
		cron, err := adaptiveCronForInterval(*patch.IntervalSeconds)
		if err != nil {
			return current, err
		}
		current.Cron = cron
	}
	if patch.ConfirmationSeconds != nil {
		if *patch.ConfirmationSeconds < 30 || *patch.ConfirmationSeconds > 3600 {
			return current, errors.New("confirmation_seconds must be between 30 and 3600")
		}
		current.ConfirmationSeconds = *patch.ConfirmationSeconds
		customThresholdTouched = true
	}
	if patch.CooldownSeconds != nil {
		if *patch.CooldownSeconds < 30 || *patch.CooldownSeconds > 24*60*60 {
			return current, errors.New("cooldown_seconds must be between 30 and 86400")
		}
		current.CooldownSeconds = *patch.CooldownSeconds
		customThresholdTouched = true
	}
	if patch.ObservePriority != nil {
		if *patch.ObservePriority < 1 || *patch.ObservePriority > 999 {
			return current, errors.New("observe_priority must be between 1 and 999")
		}
		current.ObservePriority = *patch.ObservePriority
		customThresholdTouched = true
	}
	if patch.DegradedPriority != nil {
		if *patch.DegradedPriority < 1 || *patch.DegradedPriority > 999 {
			return current, errors.New("degraded_priority must be between 1 and 999")
		}
		current.DegradedPriority = *patch.DegradedPriority
		customThresholdTouched = true
	}
	if patch.OpenPriority != nil {
		if *patch.OpenPriority < 1 || *patch.OpenPriority > 999 {
			return current, errors.New("open_priority must be between 1 and 999")
		}
		current.OpenPriority = *patch.OpenPriority
		customThresholdTouched = true
	}
	if customThresholdTouched && patch.Preset == nil {
		current.Preset = "custom"
	}
	if current.ObservePriority > current.DegradedPriority || current.DegradedPriority > current.OpenPriority {
		return current, errors.New("priority bands must be observe <= degraded <= open")
	}
	return current, nil
}

func adaptiveCronForInterval(seconds int) (string, error) {
	switch seconds {
	case 15, 30:
		return fmt.Sprintf("*/%d * * * * *", seconds), nil
	}
	if seconds >= 60 && seconds <= 1800 && seconds%60 == 0 {
		return fmt.Sprintf("0 */%d * * * *", seconds/60), nil
	}
	if seconds == 3600 {
		return "0 0 */1 * * *", nil
	}
	return "", errors.New("interval_seconds must be 15, 30, or a whole number of minutes up to 30")
}

func buildOHLaoAdaptiveDispatchSnapshot(ctx context.Context, d *Deps) (*ohlaoAdaptiveDispatchSnapshot, error) {
	if d == nil || d.DB == nil {
		return nil, errors.New("OPS database is unavailable")
	}
	adaptive := config.DefaultAdaptiveDispatchConfig()
	if d.Runtime != nil {
		cfg, err := config.LoadFile(d.Runtime.ConfigPath())
		if err != nil {
			return nil, err
		}
		adaptive = cfg.Scheduler.Adaptive.WithDefaults()
	}
	store := storage.NewAdaptiveDispatchStates(d.DB)
	states, err := store.List(ctx)
	if err != nil {
		return nil, err
	}
	run, err := store.Run(ctx)
	if err != nil {
		return nil, err
	}
	events, err := store.ListEvents(ctx, 30)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{
		"healthy":   0,
		"observe":   0,
		"degraded":  0,
		"open":      0,
		"half_open": 0,
	}
	appliedCount := 0
	for _, state := range states {
		counts[state.RecommendedState]++
		if state.PriorityApplied || state.PauseApplied {
			appliedCount++
		}
	}
	return &ohlaoAdaptiveDispatchSnapshot{
		GeneratedAt:  time.Now(),
		Config:       adaptive,
		Run:          run,
		States:       states,
		Counts:       counts,
		Events:       events,
		AppliedCount: appliedCount,
		CanWrite:     !strings.EqualFold(strings.TrimSpace(os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED")), "true"),
	}, nil
}

func contextWithTimeout(c *gin.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), timeout)
}

func detachedContextWithTimeout(c *gin.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(c.Request.Context()), timeout)
}
