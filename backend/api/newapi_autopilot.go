package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type newAPIAutopilotActionPayload struct {
	TargetGroup string `json:"target_group,omitempty"`
	NewPriority *int64 `json:"new_priority,omitempty"`
	TestFirst   bool   `json:"test_first,omitempty"`
}

type newAPIAutopilotRollbackSnapshot struct {
	Status   int    `json:"status"`
	Group    string `json:"group"`
	Priority int64  `json:"priority"`
}

func getOwnedSiteNewAPIAutopilotOverview(c *gin.Context, d *Deps) {
	site, cred, ok := requireOwnedSiteNewAPIAccess(c, d, false)
	if !ok {
		return
	}
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("数据库未初始化"))
		return
	}
	canWrite, reason := canWriteNewAPISite(cred)

	var pending []storage.NewAPIAutopilotAction
	var recent []storage.NewAPIAutopilotAction
	_ = d.DB.WithContext(c.Request.Context()).
		Where("site_id = ? AND status = ?", site.ID, "pending").
		Order("CASE WHEN severity = 'p0' THEN 0 WHEN severity = 'p1' THEN 1 ELSE 2 END ASC, updated_at DESC").
		Limit(50).
		Find(&pending).Error
	_ = d.DB.WithContext(c.Request.Context()).
		Where("site_id = ? AND status IN ?", site.ID, []string{"applied", "rolled_back"}).
		Order("updated_at DESC").
		Limit(30).
		Find(&recent).Error
	if pending == nil {
		pending = []storage.NewAPIAutopilotAction{}
	}
	if recent == nil {
		recent = []storage.NewAPIAutopilotAction{}
	}
	p0Count := 0
	for _, item := range pending {
		if item.Severity == "p0" {
			p0Count++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"site_id":               site.ID,
		"source_mode":           cred.Mode,
		"can_write":             canWrite,
		"write_disabled_reason": reason,
		"pending_actions":       pending,
		"recent_actions":        recent,
		"summary": gin.H{
			"pending_count": len(pending),
			"p0_count":      p0Count,
			"applied_count": len(recent),
		},
	}})
}

func runOwnedSiteNewAPIAutopilotPatrol(c *gin.Context, d *Deps) {
	site, cred, ok := requireOwnedSiteNewAPIAccess(c, d, false)
	if !ok {
		return
	}
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("数据库未初始化"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	var channels []ownedSiteNewAPIChannel
	var ratios map[string]float64
	var telemetryMap map[int64]supplyOffer

	if cred.HasDB() {
		if db, err := openNewAPIInstanceDBForDSN(ctx, cred.DSN); err == nil {
			if chs, _, chErr := loadNewAPIChannelsFromDB(ctx, db); chErr == nil {
				channels = chs
			}
			ratios, _ = loadNewAPIGroupRatiosFromDB(ctx, db)
			supplySite := &newAPISupplySite{db: db}
			if cred.HasAPI() {
				supplySite.client = newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
			}
			telemetryMap = supplySite.telemetry(ctx)
		}
	}
	if len(channels) == 0 && cred.HasAPI() {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		quotaPerUnit, _ := client.fetchStatus(ctx)
		chs, err := client.listChannels(ctx, quotaPerUnit)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		channels = chs
		if len(ratios) == 0 {
			ratios, _ = loadNewAPIGroupRatiosFromAPI(ctx, client)
		}
		if telemetryMap == nil {
			supplySite := &newAPISupplySite{client: client}
			telemetryMap = supplySite.telemetry(ctx)
		}
	}
	if ratios == nil {
		ratios = map[string]float64{}
	}

	// Load local supply contracts so manual net floor overrides GroupRatio when configured.
	contracts := map[string]float64{}
	var contractRows []storage.NewAPISupplyContract
	_ = d.DB.WithContext(ctx).Where("site_id = ?", site.ID).Find(&contractRows).Error
	for _, row := range contractRows {
		if row.NetFloor > 0 {
			contracts[row.GroupName] = row.NetFloor
		}
	}

	// Build host -> lowest/matched OPS upstream channel cost index for inversion checks.
	opsChannels, _ := d.Channels.List()
	opsCostByHost := map[string]struct {
		channelName string
		minCost     float64
	}{}
	for _, ch := range opsChannels {
		host := extractOHLaoHost(ch.SiteURL)
		if host == "" {
			continue
		}
		discount := ch.DiscountRate
		if discount <= 0 {
			discount = 1
		}
		// Estimate minimum real upstream cost from latest rate snapshots of this OPS channel.
		var minGroupRatio float64
		if d.Rates != nil {
			if snaps, err := d.Rates.ListByChannel(ch.ID); err == nil {
				for _, s := range snaps {
					if s.Ratio > 0 && (minGroupRatio == 0 || s.Ratio < minGroupRatio) {
						minGroupRatio = s.Ratio
					}
				}
			}
		}
		if minGroupRatio <= 0 {
			continue
		}
		realCost := minGroupRatio * discount
		existing, exists := opsCostByHost[host]
		if !exists || realCost < existing.minCost {
			opsCostByHost[host] = struct {
				channelName string
				minCost     float64
			}{channelName: ch.Name, minCost: realCost}
		}
	}

	now := time.Now()
	activeDedupKeys := map[string]bool{}
	created := 0

	upsert := func(act storage.NewAPIAutopilotAction) {
		activeDedupKeys[act.DedupKey] = true
		var existing storage.NewAPIAutopilotAction
		err := d.DB.WithContext(ctx).
			Where("site_id = ? AND dedup_key = ? AND status = ?", site.ID, act.DedupKey, "pending").
			First(&existing).Error
		if err == nil && existing.ID > 0 {
			_ = d.DB.WithContext(ctx).Model(&existing).Updates(map[string]any{
				"severity":     act.Severity,
				"title":        act.Title,
				"summary":      act.Summary,
				"payload_json": act.PayloadJSON,
				"updated_at":   now,
			}).Error
			return
		}
		// Skip if dismissed in last 12h.
		var dismissed storage.NewAPIAutopilotAction
		if err := d.DB.WithContext(ctx).
			Where("site_id = ? AND dedup_key = ? AND status = ? AND updated_at >= ?", site.ID, act.DedupKey, "dismissed", now.Add(-12*time.Hour)).
			First(&dismissed).Error; err == nil && dismissed.ID > 0 {
			return
		}
		act.SiteID = site.ID
		act.Status = "pending"
		act.CreatedAt = now
		act.UpdatedAt = now
		if d.DB.WithContext(ctx).Create(&act).Error == nil {
			created++
		}
	}

	for _, ch := range channels {
		groups := splitNewAPIList(ch.Group)
		if ch.Status == 1 {
			// 1) Cost inversion check against matched OPS upstream host.
			host := extractOHLaoHost(ch.BaseURL)
			if up, matched := opsCostByHost[host]; matched && up.minCost > 0 {
				for _, g := range groups {
					sellFloor := contracts[g]
					if sellFloor <= 0 {
						sellFloor = ratios[g]
					}
					if sellFloor > 0 && up.minCost > sellFloor*1.005 {
						actionType := "disable_channel"
						payloadObj := newAPIAutopilotActionPayload{}
						if len(groups) > 1 {
							actionType = "remove_from_group"
							payloadObj.TargetGroup = g
						}
						rawPayload, _ := json.Marshal(payloadObj)
						upsert(storage.NewAPIAutopilotAction{
							DedupKey:    fmt.Sprintf("newapi:%d:inv:%d:%s", site.ID, ch.ID, g),
							Kind:        "cost_inversion",
							Severity:    "p0",
							ActionType:  actionType,
							Title:       fmt.Sprintf("渠道「%s」在销售组 %s 存在成本倒挂", ch.Name, g),
							Summary:     fmt.Sprintf("匹配上游 %s 折后最低成本 %.4f× 高于销售组 %s 卖价 %.4f×；建议%s。", up.channelName, up.minCost, g, sellFloor, map[string]string{"remove_from_group": "将该渠道移出此亏损销售组", "disable_channel": "临时停用该渠道止损"}[actionType]),
							ChannelID:   ch.ID,
							ChannelName: ch.Name,
							GroupName:   g,
							PayloadJSON: string(rawPayload),
						})
					}
				}
			}

			// 2) High error rate check from 24h telemetry.
			if stat, ok := telemetryMap[ch.ID]; ok && stat.Samples >= 5 && stat.Success != nil {
				errRate := 100 - *stat.Success
				if errRate >= 35 {
					sev := "p1"
					if errRate >= 60 {
						sev = "p0"
					}
					actionType := "disable_channel"
					payloadObj := newAPIAutopilotActionPayload{}
					if ch.Priority > 0 && errRate < 60 {
						actionType = "lower_priority"
						low := int64(0)
						payloadObj.NewPriority = &low
					}
					rawPayload, _ := json.Marshal(payloadObj)
					upsert(storage.NewAPIAutopilotAction{
						DedupKey:    fmt.Sprintf("newapi:%d:err:%d", site.ID, ch.ID),
						Kind:        "high_error_rate",
						Severity:    sev,
						ActionType:  actionType,
						Title:       fmt.Sprintf("渠道「%s」近 24h 报错率偏高（%.1f%%）", ch.Name, errRate),
						Summary:     fmt.Sprintf("近 24h 样本 %d 次，成功率 %.1f%%；建议%s以保护客户体验。", stat.Samples, *stat.Success, map[string]string{"lower_priority": "将优先级降至 0 观察", "disable_channel": "临时停用该故障渠道"}[actionType]),
						ChannelID:   ch.ID,
						ChannelName: ch.Name,
						GroupName:   ch.Group,
						PayloadJSON: string(rawPayload),
					})
				}
			}
		} else {
			// 3) Disabled / auto-disabled channel recovery hint.
			rawPayload, _ := json.Marshal(newAPIAutopilotActionPayload{TestFirst: true})
			reasonLabel := "已手动停用"
			if ch.Status == 3 {
				reasonLabel = "已被 NewAPI 自动禁用"
			}
			upsert(storage.NewAPIAutopilotAction{
				DedupKey:    fmt.Sprintf("newapi:%d:rec:%d", site.ID, ch.ID),
				Kind:        "disabled_recovery",
				Severity:    "p2",
				ActionType:  "enable_channel",
				Title:       fmt.Sprintf("渠道「%s」%s，可测速后恢复", ch.Name, reasonLabel),
				Summary:     fmt.Sprintf("所属分组 %s；采纳后将先执行渠道测速，通过后再恢复启用。", ch.Group),
				ChannelID:   ch.ID,
				ChannelName: ch.Name,
				GroupName:   ch.Group,
				PayloadJSON: string(rawPayload),
			})
		}
	}

	// Clean up stale pending actions that no longer match current patrol findings.
	var currentPending []storage.NewAPIAutopilotAction
	_ = d.DB.WithContext(ctx).Where("site_id = ? AND status = ?", site.ID, "pending").Find(&currentPending).Error
	cleared := 0
	for _, item := range currentPending {
		if !activeDedupKeys[item.DedupKey] {
			_ = d.DB.WithContext(ctx).Delete(&storage.NewAPIAutopilotAction{}, item.ID).Error
			cleared++
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"scanned_channels": len(channels),
		"created":          created,
		"cleared":          cleared,
		"active_pending":   len(activeDedupKeys),
	}})
}

func applyOwnedSiteNewAPIAutopilotAction(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	actionID, err := parseUintParam(c, "actionId")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var act storage.NewAPIAutopilotAction
	if err := d.DB.WithContext(c.Request.Context()).Where("id = ? AND site_id = ?", actionID, site.ID).First(&act).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("待办记录不存在"))
		return
	}
	if act.Status != "pending" {
		fail(c, http.StatusConflict, errors.New("该待办已处理，请刷新列表"))
		return
	}
	var payload newAPIAutopilotActionPayload
	_ = json.Unmarshal([]byte(act.PayloadJSON), &payload)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(25*time.Second))

	rawBefore, err := client.getChannelRaw(ctx, act.ChannelID)
	if err != nil {
		fail(c, http.StatusBadGateway, fmt.Errorf("读取渠道当前状态失败: %w", err))
		return
	}
	beforeDetail := newAPIChannelDetailFromMap(rawBefore)
	beforeSnap := newAPIAutopilotRollbackSnapshot{
		Status:   beforeDetail.Status,
		Group:    beforeDetail.Group,
		Priority: beforeDetail.Priority,
	}
	afterSnap := beforeSnap

	switch act.ActionType {
	case "disable_channel":
		if err := client.setChannelStatus(ctx, act.ChannelID, 2); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		afterSnap.Status = 2
	case "enable_channel":
		if payload.TestFirst {
			if _, _, err := client.testChannel(ctx, act.ChannelID, ""); err != nil {
				fail(c, http.StatusConflict, fmt.Errorf("恢复前测速未通过，已保持停用：%w", err))
				return
			}
		}
		if err := client.setChannelStatus(ctx, act.ChannelID, 1); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		afterSnap.Status = 1
	case "remove_from_group":
		remaining := make([]string, 0, 4)
		for _, g := range splitNewAPIList(beforeDetail.Group) {
			if !strings.EqualFold(g, payload.TargetGroup) {
				remaining = append(remaining, g)
			}
		}
		if len(remaining) == 0 {
			if err := client.setChannelStatus(ctx, act.ChannelID, 2); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
			afterSnap.Status = 2
		} else {
			nextGroup := strings.Join(remaining, ",")
			if _, err := client.updateChannelFields(ctx, act.ChannelID, newAPIChannelUpdateInput{Group: &nextGroup}); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
			afterSnap.Group = nextGroup
		}
	case "lower_priority":
		nextPrio := int64(0)
		if payload.NewPriority != nil {
			nextPrio = *payload.NewPriority
		}
		if _, err := client.updateChannelFields(ctx, act.ChannelID, newAPIChannelUpdateInput{Priority: &nextPrio}); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		afterSnap.Priority = nextPrio
	default:
		fail(c, http.StatusBadRequest, fmt.Errorf("不支持的动作类型: %s", act.ActionType))
		return
	}

	now := time.Now()
	beforeBytes, _ := json.Marshal(beforeSnap)
	afterBytes, _ := json.Marshal(afterSnap)
	_ = d.DB.WithContext(ctx).Model(&act).Updates(map[string]any{
		"status":       "applied",
		"before_json":  string(beforeBytes),
		"after_json":   string(afterBytes),
		"can_rollback": true,
		"applied_at":   &now,
		"updated_at":   now,
	}).Error

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"id":      act.ID,
		"status":  "applied",
		"message": "已执行调控操作并记录回滚快照",
	}})
}

func rollbackOwnedSiteNewAPIAutopilotAction(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	actionID, err := parseUintParam(c, "actionId")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var act storage.NewAPIAutopilotAction
	if err := d.DB.WithContext(c.Request.Context()).Where("id = ? AND site_id = ?", actionID, site.ID).First(&act).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("审计记录不存在"))
		return
	}
	if act.Status != "applied" || !act.CanRollback {
		fail(c, http.StatusConflict, errors.New("该记录当前不支持回滚"))
		return
	}
	var beforeSnap newAPIAutopilotRollbackSnapshot
	if err := json.Unmarshal([]byte(act.BeforeJSON), &beforeSnap); err != nil {
		fail(c, http.StatusInternalServerError, errors.New("回滚快照损坏"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(25*time.Second))

	patch := newAPIChannelUpdateInput{
		Group:    &beforeSnap.Group,
		Priority: &beforeSnap.Priority,
	}
	if beforeSnap.Status == 1 || beforeSnap.Status == 2 {
		patch.Status = &beforeSnap.Status
	}
	if _, err := client.updateChannelFields(ctx, act.ChannelID, patch); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	now := time.Now()
	_ = d.DB.WithContext(ctx).Model(&act).Updates(map[string]any{
		"status":         "rolled_back",
		"can_rollback":   false,
		"rolled_back_at": &now,
		"updated_at":     now,
	}).Error

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"id":      act.ID,
		"status":  "rolled_back",
		"message": "已回滚渠道到变更前状态",
	}})
}

func dismissOwnedSiteNewAPIAutopilotAction(c *gin.Context, d *Deps) {
	site, _, ok := requireOwnedSiteNewAPIAccess(c, d, false)
	if !ok {
		return
	}
	actionID, err := parseUintParam(c, "actionId")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	now := time.Now()
	res := d.DB.WithContext(c.Request.Context()).
		Model(&storage.NewAPIAutopilotAction{}).
		Where("id = ? AND site_id = ? AND status = ?", actionID, site.ID, "pending").
		Updates(map[string]any{"status": "dismissed", "updated_at": now})
	if res.Error != nil {
		fail(c, http.StatusInternalServerError, res.Error)
		return
	}
	_ = math.Abs(0) // keep math import clean if needed
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": actionID, "status": "dismissed"}})
}
