package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ohlao/ohlao-ops/backend/controlplane"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"github.com/ohlao/ohlao-ops/backend/sub2api"
)

func ohlaoApplyAutopilotAction(c *gin.Context, d *Deps) {
	unlockMutation := controlplane.Default().LockMutation("autopilot.apply")
	defer unlockMutation()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(ctx).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("未找到该待办动作"))
		return
	}
	if act.Status != autopilotStatusPending {
		fail(c, http.StatusConflict, fmt.Errorf("当前状态为 %s，无法重复执行", act.Status))
		return
	}

	var payload map[string]any
	_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
	op, _ := payload["op"].(string)
	if act.Kind == autopilotKindRealCostSurge || op == "cost_hint" || op == "price_hint" || op == "single_provider_alert" || op == "arbitrage_review" {
		fail(c, http.StatusConflict, errors.New("该记录仅作提示，不执行账号或分组变更"))
		return
	}
	if act.AccountID == 0 {
		if v, ok := payload["account_id"].(float64); ok && v > 0 {
			act.AccountID = int64(v)
		}
	}
	writer := newSub2APIWriter()
	now := time.Now()
	var beforeData map[string]any
	var afterData map[string]any

	switch op {
	case "rebalance_group_priority":
		var groupPayload struct {
			GroupID int64                        `json:"group_id"`
			Items   []groupPriorityRebalanceItem `json:"items"`
		}
		if err := json.Unmarshal([]byte(act.ActionPayloadJSON), &groupPayload); err != nil || len(groupPayload.Items) == 0 {
			fail(c, http.StatusConflict, errors.New("整组重排明细缺失，请重新巡检"))
			return
		}
		gid := act.GroupID
		if gid <= 0 {
			gid = groupPayload.GroupID
		}
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforePrios := make(map[string]int64, len(groupPayload.Items))
		afterPrios := make(map[string]int64, len(groupPayload.Items))
		for _, item := range groupPayload.Items {
			var previous int64
			if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, item.AccountID, gid).Scan(&previous); err != nil {
				fail(c, http.StatusConflict, errors.New("组内账号关系已变化，请重新巡检"))
				return
			}
			key := strconv.FormatInt(item.AccountID, 10)
			beforePrios[key] = previous
			afterPrios[key] = item.TargetPriority
		}
		beforeData = map[string]any{"scope": "group", "priorities": beforePrios}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, beforeData); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		for _, item := range groupPayload.Items {
			if err := setAutopilotGroupPriority(ctx, writer, item.AccountID, gid, item.TargetPriority, "operator apply group priority rebalance"); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
		}
		afterData = map[string]any{"scope": "group", "priorities": afterPrios}
		act.CanRollback = true

	case "set_priority":
		targetPrio := int64(10)
		if v, ok := payload["target_priority"].(float64); ok && v >= 0 {
			targetPrio = int64(v)
		}
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		var previous int64
		if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&previous); err != nil {
			fail(c, http.StatusConflict, err)
			return
		}
		beforeData = map[string]any{"priority": previous, "scope": "group"}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, beforeData); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if err := setAutopilotGroupPriority(ctx, writer, act.AccountID, act.GroupID, targetPrio, "operator apply group priority"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"priority": previous, "scope": "group"}
		afterData = map[string]any{"priority": targetPrio}
		act.CanRollback = true

	case "remove_from_group":
		subDB, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		var previous int64
		err = subDB.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&previous)
		if err != nil {
			fail(c, http.StatusConflict, errors.New("原分组关系已变化，请重新巡检"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"assigned": true, "priority": previous}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		removed, prevPrio, err := writer.RemoveAccountFromGroup(ctx, act.AccountID, act.GroupID, "operator apply autopilot removal", map[string]any{
			"source": "ohlao-ops-autopilot", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": false,
		})
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"assigned": removed, "priority": prevPrio}
		afterData = map[string]any{"assigned": false}
		act.CanRollback = removed

	case "promote_standby":
		db, err := openSub2DB(ctx)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		if !confirmStandby(ctx, d.DB, db, act.GroupID, act.AccountID, act.ChannelID, act.UpstreamKeyID, false) {
			fail(c, http.StatusConflict, errors.New("备胎状态、厂商、能力或成本已变化，请重新巡检"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"assigned": false}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		ok, err := writer.RestoreAccountToGroup(ctx, act.AccountID, act.GroupID, 40, "operator apply standby promotion", map[string]any{
			"source": "ohlao-ops-autopilot", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": true,
		})
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"assigned": false}
		afterData = map[string]any{"assigned": ok, "priority": 40}
		act.CanRollback = ok

	case "disable_invalid_account":
		var latest storage.OHLaoUpstreamKeySnapshot
		if err := d.DB.WithContext(ctx).Where("channel_id = ? AND upstream_key_id = ?", act.ChannelID, act.UpstreamKeyID).First(&latest).Error; err != nil {
			fail(c, http.StatusConflict, err)
			return
		}
		account, err := invalidatedAutopilotAccount(ctx, d, latest, act.AccountID)
		if err != nil || account == nil || (latest.HealthFlag != "disabled" && latest.HealthFlag != "removed") {
			fail(c, http.StatusConflict, errors.New("账号状态、凭据或保护规则已变化，请重新同步核对"))
			return
		}
		if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, map[string]any{"schedulable": account.Schedulable}); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if _, err := writer.SetAccountSchedulable(ctx, act.AccountID, false, "operator apply invalid upstream key stop-loss"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		beforeData = map[string]any{"schedulable": account.Schedulable}
		afterData = map[string]any{"schedulable": false}
		act.CanRollback = true

	case "sync_group_models":
		// Old clients must not bypass the per-account preview and selection.
		fail(c, http.StatusConflict, errors.New("请在模型同步预览中核对并勾选要补入的模型"))
		return

	default:
		// Advisory-only action (e.g., arbitrage_review / single_provider_alert without linked account).
		afterData = map[string]any{"acknowledged": true}
		act.CanRollback = false
	}

	if beforeData != nil {
		if raw, err := json.Marshal(beforeData); err == nil {
			act.BeforeJSON = string(raw)
		}
	}
	if afterData != nil {
		if raw, err := json.Marshal(afterData); err == nil {
			act.AfterJSON = string(raw)
		}
	}
	act.Status = autopilotStatusApplied
	act.AppliedAt = &now
	act.UpdatedAt = now
	if err := d.DB.WithContext(ctx).Save(&act).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": act})
}

func ohlaoRollbackAutopilotAction(c *gin.Context, d *Deps) {
	unlockMutation := controlplane.Default().LockMutation("autopilot.rollback")
	defer unlockMutation()
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	var act storage.OHLaoAutopilotAction
	if err := d.DB.WithContext(ctx).First(&act, id).Error; err != nil {
		fail(c, http.StatusNotFound, errors.New("未找到该动作记录"))
		return
	}
	if !act.CanRollback || (act.Status != autopilotStatusAutoApplied && act.Status != autopilotStatusApplied) {
		fail(c, http.StatusConflict, errors.New("该记录不支持回滚或已回滚"))
		return
	}

	var payload map[string]any
	var before map[string]any
	_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
	_ = json.Unmarshal([]byte(act.BeforeJSON), &before)
	op, _ := payload["op"].(string)
	writer := autopilotNewSub2Writer()

	db, err := autopilotOpenSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	var after map[string]any
	if err := json.Unmarshal([]byte(act.AfterJSON), &after); err != nil {
		fail(c, http.StatusConflict, err)
		return
	}
	// Refuse to undo a later operator edit or a newer reconciliation.
	if op == "rebalance_group_priority" {
		afterPrios, okA := after["priorities"].(map[string]any)
		beforePrios, okB := before["priorities"].(map[string]any)
		if !okA || !okB || len(afterPrios) == 0 || len(beforePrios) == 0 || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("整组重排记录缺少原优先级快照，请核对后手动恢复"))
			return
		}
		for aidStr, rawTarget := range afterPrios {
			aid, pErr := strconv.ParseInt(aidStr, 10, 64)
			target, valid := rawTarget.(float64)
			var current int64
			if pErr != nil || !valid || db.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, aid, act.GroupID).Scan(&current) != nil || current != int64(target) {
				fail(c, http.StatusConflict, errors.New("当前组内优先级与本次整组重排结果不符，请核对后手动恢复"))
				return
			}
		}
	}
	if op == "set_priority" || op == "promote_standby" {
		var current int64
		target, valid := after["priority"].(float64)
		if err := db.QueryRowContext(ctx, `select priority from account_groups where account_id=$1 and group_id=$2`, act.AccountID, act.GroupID).Scan(&current); err != nil || !valid || current != int64(target) {
			fail(c, http.StatusConflict, errors.New("当前组内优先级与本次动作结果不符，请核对后手动恢复"))
			return
		}
	}
	if op == "sync_account_cost" {
		var current float64
		target, valid := after["rate_multiplier"].(float64)
		if err := db.QueryRowContext(ctx, `select rate_multiplier from accounts where id=$1 and deleted_at is null`, act.AccountID).Scan(&current); err != nil || !valid || math.Abs(current-target) > 0.00001 {
			fail(c, http.StatusConflict, errors.New("成本倍率已被后续动作修改，请核对后手动恢复"))
			return
		}
	}
	if op == "disable_invalid_account" {
		rows, err := loadChannelKeyAccountRows(ctx, db)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		valid := false
		for _, row := range rows {
			if row.Baseline.ID == act.AccountID && autopilotAccountIdentity(row.Baseline) == payload["credential_identity"] {
				valid = true
			}
		}
		if !valid {
			fail(c, http.StatusConflict, errors.New("原凭据证据缺失或账号已更换密钥，请核对后手动恢复"))
			return
		}
	}

	var (
		rebalanceAIDs  []int64
		rebalanceVals  map[int64]int64
		setPriorityVal int64
		syncCostVal    float64
		syncCostWriter sub2api.ExtendedWriter
	)
	switch op {
	case "rebalance_group_priority":
		beforePrios, okB := before["priorities"].(map[string]any)
		if !okB || len(beforePrios) == 0 || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("整组重排记录缺少原优先级快照，请核对后手动恢复"))
			return
		}
		rebalanceAIDs = make([]int64, 0, len(beforePrios))
		rebalanceVals = make(map[int64]int64, len(beforePrios))
		for aidStr, rawPrev := range beforePrios {
			aid, pErr := strconv.ParseInt(aidStr, 10, 64)
			prev, valid := rawPrev.(float64)
			if pErr != nil || !valid {
				fail(c, http.StatusConflict, errors.New("整组重排快照格式异常，请核对后手动恢复"))
				return
			}
			rebalanceAIDs = append(rebalanceAIDs, aid)
			rebalanceVals[aid] = int64(prev)
		}
		sort.Slice(rebalanceAIDs, func(i, j int) bool { return rebalanceAIDs[i] < rebalanceAIDs[j] })
	case "set_priority":
		prev, valid := before["priority"].(float64)
		if !valid || before["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版动作缺少原组内优先级，请核对历史后手动恢复"))
			return
		}
		setPriorityVal = int64(prev)
	case "remove_from_group":
		if act.Kind == autopilotKindRealCostSurge && payload["scope"] != "group" {
			fail(c, http.StatusConflict, errors.New("旧版暗涨熔断同时改写了未留原值的账号成本，请核对后手动恢复"))
			return
		}
	case "promote_standby", "disable_invalid_account":
	case "sync_account_cost":
		v, valid := before["rate_multiplier"].(float64)
		if !valid {
			fail(c, http.StatusConflict, errors.New("缺少原成本倍率，请核对后手动恢复"))
			return
		}
		extW, ok := writer.(sub2api.ExtendedWriter)
		if !ok {
			fail(c, http.StatusBadRequest, errors.New("当前写入器不支持回滚成本倍率"))
			return
		}
		syncCostVal = v
		syncCostWriter = extW
	default:
		fail(c, http.StatusBadRequest, errors.New("该动作类型暂不支持自动回滚"))
		return
	}

	if err := beginOperatorAutopilotMutation(ctx, d.DB, &act, nil); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	switch op {
	case "rebalance_group_priority":
		for _, aid := range rebalanceAIDs {
			if err := setAutopilotGroupPriority(ctx, writer, aid, act.GroupID, rebalanceVals[aid], "operator rollback group priority rebalance"); err != nil {
				fail(c, http.StatusBadGateway, err)
				return
			}
		}

	case "set_priority":
		if err := setAutopilotGroupPriority(ctx, writer, act.AccountID, act.GroupID, setPriorityVal, "operator rollback group priority"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "remove_from_group":
		prevPrio := 50
		if v, ok := before["priority"].(float64); ok {
			prevPrio = int(v)
		}
		if _, err := writer.RestoreAccountToGroup(ctx, act.AccountID, act.GroupID, prevPrio, "operator rollback autopilot removal", map[string]any{
			"source": "ohlao-ops-autopilot-rollback", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": true,
		}); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "promote_standby":
		if _, _, err := writer.RemoveAccountFromGroup(ctx, act.AccountID, act.GroupID, "operator rollback standby promotion", map[string]any{
			"source": "ohlao-ops-autopilot-rollback", "group_id": act.GroupID, "group_ids": []int64{act.GroupID}, "assignment_on": false,
		}); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "disable_invalid_account":
		if _, err := writer.SetAccountSchedulable(ctx, act.AccountID, true, "operator rollback invalid account pause"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}

	case "sync_account_cost":
		if _, err := syncCostWriter.SetAccountRateMultiplier(ctx, act.AccountID, syncCostVal, "operator rollback cost multiplier"); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
	}

	now := time.Now()
	act.Status = autopilotStatusRolledBack
	act.CanRollback = false
	act.RolledBackAt = &now
	act.UpdatedAt = now
	if err := d.DB.WithContext(ctx).Save(&act).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": act})
}
