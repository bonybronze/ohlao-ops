package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ohlao/ohlao-ops/backend/controlplane"
	"github.com/ohlao/ohlao-ops/backend/notify"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"github.com/ohlao/ohlao-ops/backend/sub2api"
)

func ohlaoGetAutopilotOverview(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	ctx := c.Request.Context()
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	rgEnabled := rateGuardWriteEnabled(policy)
	policy.RateGuardEnabled = &rgEnabled
	used10m, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy)

	out := ohlaoAutopilotOverview{
		Policy:             policy,
		WriteDisabled:      sub2api.WriteDisabled(),
		BlastRadiusUsed10m: used10m,
		BlastRadiusTripped: blastTripped,
		Matrix:             []OHLaoGroupEconomicsRow{},
		PendingActions:     []storage.OHLaoAutopilotAction{},
		RecentAutoActions:  []storage.OHLaoAutopilotAction{},
		GeneratedAt:        time.Now(),
	}

	if subDB, err := openSub2DB(ctx); err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
	} else {
		out.Sub2APIConnected = true
		if matrix, mErr := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy); mErr == nil {
			out.Matrix = matrix
		} else {
			out.Sub2APIError = mErr.Error()
		}
	}
	offCtx, offCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	if ov, oErr := loadOHLaoOfficialTelemetryOverview(offCtx, "1h", false); oErr == nil {
		out.OfficialStatuses = ov.OfficialStatus
		out.GuardActiveVendors = ov.GuardActiveVendors
	}
	offCancel()

	if err := d.DB.WithContext(ctx).
		Where("status IN ?", []string{autopilotStatusPending, "applying"}).
		Order("case when status = 'applying' then 0 else 1 end asc, case severity when 'p0' then 0 when 'p1' then 1 else 2 end asc, updated_at desc, id desc").
		Find(&out.PendingActions).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	p0PendingCount := 0
	for _, action := range out.PendingActions {
		if strings.EqualFold(action.Severity, notify.SeverityP0) {
			p0PendingCount++
		}
	}

	if err := d.DB.WithContext(ctx).
		Where("status IN ?", []string{autopilotStatusResolved, autopilotStatusAutoApplied, autopilotStatusApplied, autopilotStatusRolledBack, autopilotStatusDismissed, autopilotStatusExpired, autopilotStatusFailed, "applying"}).
		Order("updated_at desc").
		Limit(50).
		Find(&out.RecentAutoActions).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	var auto24h int64
	_ = d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ? AND applied_at >= ?", autopilotStatusAutoApplied, time.Now().Add(-24*time.Hour)).
		Count(&auto24h)

	sum := ohlaoAutopilotSummary{
		TotalGroups:        len(out.Matrix),
		PendingActionCount: len(out.PendingActions),
		P0PendingCount:     p0PendingCount,
		AutoApplied24h:     int(auto24h),
	}
	for _, r := range out.Matrix {
		if r.SingleProviderRisk {
			sum.SingleProviderCount++
		}
		if r.PriorityInverted {
			sum.PriorityInvertCount++
		}
		if r.CostDragAccountID > 0 {
			sum.CostDragCount++
		}
		sum.EmptyModelMapCount += r.EmptyModelMappingCount
	}
	out.Summary = sum
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoSaveAutopilotPolicy(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	var in OHLaoAutopilotPolicy
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	saved, err := saveOHLaoAutopilotPolicy(c.Request.Context(), d.DB, in)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	rgEnabled := rateGuardWriteEnabled(saved)
	saved.RateGuardEnabled = &rgEnabled
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func ohlaoSaveGroupSupplyContract(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	gid, err := strconv.ParseInt(c.Param("group_id"), 10, 64)
	if err != nil || gid <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group_id"))
		return
	}
	var in struct {
		GroupName           string   `json:"group_name"`
		Platform            string   `json:"platform"`
		CapabilityTags      []string `json:"capability_tags"`
		PriceMode           *string  `json:"price_mode"`
		ManualSellRate      *float64 `json:"manual_sell_rate"`
		RequiredModels      []string `json:"required_models"`
		MinAvailable        int      `json:"min_available"`
		MinUniqueProviders  int      `json:"min_unique_providers"`
		MinNetMarginPct     *float64 `json:"min_net_margin_pct"`
		HourlyLossCapUSD    *float64 `json:"hourly_loss_cap_usd"`
		StandbyAutoPromote  *bool    `json:"standby_auto_promote"`
		PriorityOrderLocked *bool    `json:"priority_order_locked"`
		LockMinutes         *int     `json:"lock_minutes"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.HourlyLossCapUSD != nil && *in.HourlyLossCapUSD > 0 {
		fail(c, http.StatusBadRequest, errors.New("小时亏损额度尚未接入实扣账本，不能保存为生效保护"))
		return
	}
	var existing storage.OHLaoGroupSupplyContract
	loadErr := d.DB.WithContext(c.Request.Context()).First(&existing, gid).Error
	if loadErr != nil && !isAutopilotRecordNotFound(loadErr) {
		fail(c, http.StatusInternalServerError, loadErr)
		return
	}
	hasExisting := loadErr == nil
	mode, manual := existing.PriceMode, existing.ManualSellRate
	if mode == "" {
		mode = "minimum"
	}
	if in.PriceMode != nil {
		mode = *in.PriceMode
	}
	if in.ManualSellRate != nil {
		manual = *in.ManualSellRate
	}
	if (mode != "minimum" && mode != "default" && mode != "manual") || manual < 0 || (mode == "manual" && manual <= 0) {
		fail(c, http.StatusBadRequest, errors.New("售价策略无效或缺少正数保底售价"))
		return
	}

	groupName := strings.TrimSpace(in.GroupName)
	if groupName == "" && hasExisting {
		groupName = existing.GroupName
	}
	platform := strings.TrimSpace(in.Platform)
	if platform == "" && hasExisting {
		platform = existing.Platform
	}
	minAvailable := in.MinAvailable
	if minAvailable < 1 {
		if hasExisting && existing.MinAvailable >= 1 {
			minAvailable = existing.MinAvailable
		} else {
			minAvailable = 2
		}
	}
	minUniqueProviders := in.MinUniqueProviders
	if minUniqueProviders < 1 {
		if hasExisting && existing.MinUniqueProviders >= 1 {
			minUniqueProviders = existing.MinUniqueProviders
		} else {
			minUniqueProviders = 2
		}
	}
	tagsJSON := "[]"
	if in.CapabilityTags != nil {
		if raw, mErr := json.Marshal(in.CapabilityTags); mErr == nil {
			tagsJSON = string(raw)
		}
	} else if hasExisting && strings.TrimSpace(existing.CapabilityTagsJSON) != "" {
		tagsJSON = existing.CapabilityTagsJSON
	}
	modelsJSON := "[]"
	if in.RequiredModels != nil {
		if raw, mErr := json.Marshal(in.RequiredModels); mErr == nil {
			modelsJSON = string(raw)
		}
	} else if hasExisting && strings.TrimSpace(existing.RequiredModelsJSON) != "" {
		modelsJSON = existing.RequiredModelsJSON
	}
	minNetMarginPct := in.MinNetMarginPct
	if minNetMarginPct == nil && hasExisting {
		minNetMarginPct = existing.MinNetMarginPct
	}
	standbyAutoPromote := false
	if in.StandbyAutoPromote != nil {
		standbyAutoPromote = *in.StandbyAutoPromote
	} else if hasExisting {
		standbyAutoPromote = existing.StandbyAutoPromote
	}
	priorityOrderLocked := false
	if in.PriorityOrderLocked != nil {
		priorityOrderLocked = *in.PriorityOrderLocked
	} else if hasExisting {
		priorityOrderLocked = existing.PriorityOrderLocked
	}
	var lockUntil *time.Time
	if in.LockMinutes != nil {
		if *in.LockMinutes > 0 {
			t := time.Now().Add(time.Duration(*in.LockMinutes) * time.Minute)
			lockUntil = &t
		}
	} else if hasExisting {
		lockUntil = existing.OperatorLockedUntil
	}
	now := time.Now()
	rec := storage.OHLaoGroupSupplyContract{
		GroupID:            gid,
		GroupName:          groupName,
		Platform:           platform,
		CapabilityTagsJSON: tagsJSON,
		RequiredModelsJSON: modelsJSON, PriceMode: mode, ManualSellRate: manual,
		MinAvailable:        minAvailable,
		MinUniqueProviders:  minUniqueProviders,
		MinNetMarginPct:     minNetMarginPct,
		HourlyLossCapUSD:    in.HourlyLossCapUSD,
		StandbyAutoPromote:  standbyAutoPromote,
		PriorityOrderLocked: priorityOrderLocked,
		OperatorLockedUntil: lockUntil,
		UpdatedAt:           now,
	}
	if err := upsertGroupSupplyContract(c.Request.Context(), d.DB, &rec); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if rec.PriorityOrderLocked {
		_ = d.DB.WithContext(c.Request.Context()).Model(&storage.OHLaoAutopilotAction{}).
			Where("status = ? AND kind = ? AND group_id = ?", autopilotStatusPending, autopilotKindPriorityInverted, gid).
			Updates(map[string]any{
				"status":     autopilotStatusResolved,
				"after_json": `{"reason":"priority_order_locked"}`,
				"updated_at": now,
			}).Error
	}
	c.JSON(http.StatusOK, gin.H{"data": rec})
}

func ohlaoRunAutopilot(c *gin.Context, d *Deps) {
	res, err := RunOHLaoAutopilotCycle(c.Request.Context(), d, "manual")
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func ohlaoDismissAutopilotAction(c *gin.Context, d *Deps) {
	unlockMutation := controlplane.Default().LockMutation("autopilot.dismiss")
	defer unlockMutation()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(c.Request.Context()).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if act.Status == "applying" {
		var in struct {
			Reconciled bool `json:"reconciled"`
		}
		if c.ShouldBindJSON(&in) != nil || !in.Reconciled {
			fail(c, http.StatusConflict, errors.New("请先核对 Sub2API 实际状态，再确认解除冻结"))
			return
		}
	} else if act.Status != autopilotStatusPending {
		fail(c, http.StatusConflict, errors.New("已执行或回滚的审计记录不能忽略"))
		return
	}
	now := time.Now()
	muteUntil := now.Add(autopilotDismissQuietDuration)
	if err := d.DB.WithContext(c.Request.Context()).
		Model(&storage.OHLaoAutopilotAction{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":          autopilotStatusDismissed,
			"dismissed_until": muteUntil,
			"updated_at":      now,
		}).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": id, "status": autopilotStatusDismissed}})
}

// ohlaoClearAutopilotActions 一键清理待办建议：把当前 pending 全部标记为 dismissed，
// 并设置静默期（默认 24 小时），避免下一轮巡检立即把同样的建议重新生成。
// 支持按 kind / severity 过滤，未传则清理全部待办；已执行/回滚/待核对的记录不受影响。
func ohlaoClearAutopilotActions(c *gin.Context, d *Deps) {
	unlockMutation := controlplane.Default().LockMutation("autopilot.clear")
	defer unlockMutation()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	var in struct {
		Kind      string `json:"kind"`
		Severity  string `json:"severity"`
		MuteHours int    `json:"mute_hours"`
	}
	_ = c.ShouldBindJSON(&in)
	now := time.Now()
	muteUntil := now.Add(autopilotDismissQuietDuration)
	if in.MuteHours > 0 {
		hours := in.MuteHours
		if hours > 24*30 {
			hours = 24 * 30
		}
		muteUntil = now.Add(time.Duration(hours) * time.Hour)
	}
	q := d.DB.WithContext(c.Request.Context()).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ?", autopilotStatusPending)
	if kind := strings.TrimSpace(in.Kind); kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if sev := strings.ToLower(strings.TrimSpace(in.Severity)); sev != "" {
		q = q.Where("severity = ?", sev)
	}
	tx := q.Updates(map[string]any{
		"status":          autopilotStatusDismissed,
		"dismissed_until": muteUntil,
		"updated_at":      now,
	})
	if tx.Error != nil {
		fail(c, http.StatusInternalServerError, tx.Error)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"cleared":         tx.RowsAffected,
		"dismissed_until": muteUntil,
	}})
}
