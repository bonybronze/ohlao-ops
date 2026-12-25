package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

func resolveSub2APIAdminCredentials(ctx context.Context, d *Deps) (string, string, bool) {
	configPath := ""
	if d != nil && d.Runtime != nil {
		configPath = d.Runtime.ConfigPath()
	}
	if openChannelKeysSubDB != nil {
		if subDB, err := openChannelKeysSubDB(ctx); err == nil {
			if baseURL, adminKey, cfgErr := loadSub2APIAdminTestConfig(ctx, subDB, configPath); cfgErr == nil {
				return baseURL, adminKey, true
			}
		}
	}
	uiURL, uiKey := currentSub2APIAdminCredentials()
	if uiURL != "" && uiKey != "" {
		return uiURL, uiKey, true
	}
	return "", "", false
}

func resolveSub2APIAccountOpsClient(ctx context.Context, d *Deps) (*sub2api.AccountOpsClient, error) {
	if baseURL, adminKey, ok := resolveSub2APIAdminCredentials(ctx, d); ok {
		return sub2api.NewAccountOpsClientWithConfig(baseURL, adminKey, nil), nil
	}
	return sub2api.NewAccountOpsClient(), nil
}

func writeAccountOpsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sub2api.ErrWriteDisabled):
		fail(c, http.StatusForbidden, errors.New("已开启写保护（SUB2API_SCHEDULER_WRITE_DISABLED），无法执行账号写操作"))
	case errors.Is(err, sub2api.ErrForbidden):
		fail(c, http.StatusForbidden, errors.New("当前 Sub2API Admin API Key 权限不足（如使用受限 Scope Key，请改用全权 Admin Key 或开启 FullAccess）"))
	case errors.Is(err, sub2api.ErrNotFound):
		fail(c, http.StatusNotFound, errors.New("目标 Sub2API 账号或接口不存在"))
	default:
		fail(c, http.StatusServiceUnavailable, err)
	}
}

func parsePositiveAccountID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return 0, false
	}
	return id, true
}

func ohlaoTestSchedulerAccount(c *gin.Context, d *Deps) {
	if requestOwner(c) != "main" {
		fail(c, http.StatusConflict, errors.New("账号测活仅适用于 Sub2API 主站"))
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	var req struct {
		ModelID string `json:"model_id"`
	}
	if c.Request.ContentLength > 0 {
		_ = c.ShouldBindJSON(&req)
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	configPath := ""
	if d != nil && d.Runtime != nil {
		configPath = d.Runtime.ConfigPath()
	}
	baseURL, adminKey, err := loadSub2APIAdminTestConfig(ctx, db, configPath)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	var account ohlaoSchedulerGroupHealthAccount
	var group ohlaoSchedulerGroup
	err = db.QueryRowContext(ctx, `
		select a.id, coalesce(a.name, ''), coalesce(a.platform, ''),
		       coalesce(a.schedulable, false), coalesce(a.priority, 0),
		       coalesce(a.credentials::text, ''),
		       coalesce(g.id, 0), coalesce(g.name, ''), coalesce(g.default_mapped_model, '')
		from accounts a
		left join account_groups ag on ag.account_id = a.id
		left join groups g on g.id = ag.group_id and g.deleted_at is null and g.status = 'active'
		where a.id = $1 and a.deleted_at is null
		order by coalesce(g.id, 0) asc
		limit 1
	`, accountID).Scan(
		&account.ID, &account.Name, &account.Platform,
		&account.Schedulable, &account.Priority, &account.Credentials,
		&group.ID, &group.Name, &group.DefaultMappedModel,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, errors.New("Sub2API 账号不存在"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}

	modelID := strings.TrimSpace(req.ModelID)
	if modelID == "" {
		modelID = resolveSub2APIProbeModel(ctx, db, account, group.DefaultMappedModel)
	}
	group.DefaultMappedModel = modelID
	client := sharedOutboundClient(40 * time.Second)
	result := testSub2APIAccount(ctx, client, baseURL, adminKey, group, account)
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func ohlaoClearSchedulerAccountError(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	data, err := client.ClearAccountError(c.Request.Context(), accountID)
	if err != nil {
		writeAccountOpsError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"account_id": accountID,
		"action":     "clear_error",
		"message":    "已清除账号错误状态并刷新令牌缓存",
		"account":    json.RawMessage(data),
	}})
}

func ohlaoClearSchedulerAccountRateLimit(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	data, err := client.ClearAccountRateLimit(c.Request.Context(), accountID)
	if err != nil {
		writeAccountOpsError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"account_id": accountID,
		"action":     "clear_rate_limit",
		"message":    "已解除账号限流冷却状态",
		"account":    json.RawMessage(data),
	}})
}

func ohlaoRecoverSchedulerAccountState(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	data, err := client.RecoverAccountState(c.Request.Context(), accountID)
	if err != nil {
		// Older Sub2API versions without /recover-state fall back cleanly to clear-error + clear-rate-limit + temp-unschedulable.
		if errors.Is(err, sub2api.ErrNotFound) {
			data, err = client.ClearAccountError(c.Request.Context(), accountID)
			if err == nil {
				_, _ = client.ClearAccountRateLimit(c.Request.Context(), accountID)
				_ = client.ClearTempUnschedulable(c.Request.Context(), accountID)
			}
		}
		if err != nil {
			writeAccountOpsError(c, err)
			return
		}
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"account_id": accountID,
		"action":     "recover_state",
		"message":    "已完成账号状态一键恢复（清错 + 解除限流/临停）",
		"account":    json.RawMessage(data),
	}})
}

func ohlaoClearSchedulerAccountTempUnsched(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := client.ClearTempUnschedulable(c.Request.Context(), accountID); err != nil {
		writeAccountOpsError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"account_id": accountID,
		"action":     "clear_temp_unschedulable",
		"message":    "已解除账号临时不可调度状态",
	}})
}

func ohlaoGetSub2AccountHealth(c *gin.Context, d *Deps) {
	if requestOwner(c) != "main" {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": "仅适用于 Sub2API 主站"}})
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": err.Error()}})
		return
	}
	raw, err := client.GetAccountHealthSnapshot(c.Request.Context())
	if err != nil {
		reason := err.Error()
		if errors.Is(err, sub2api.ErrForbidden) {
			reason = "当前 Admin API Key 权限不足（受限 Scope Key 无法读取账号健康分，需全局 Admin Key 或 FullAccess）"
		} else if errors.Is(err, sub2api.ErrNotFound) {
			reason = "当前 Sub2API 版本未启用账号健康分接口"
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": reason}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"available": true,
		"snapshot":  json.RawMessage(raw),
	}})
}

func ohlaoGetSub2AntiBanDoctor(c *gin.Context, d *Deps) {
	if requestOwner(c) != "main" {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": "仅适用于 Sub2API 主站"}})
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": err.Error()}})
		return
	}
	raw, err := client.GetAntiBanDoctor(c.Request.Context())
	if err != nil {
		reason := err.Error()
		if errors.Is(err, sub2api.ErrForbidden) {
			reason = "当前 Admin API Key 权限不足（受限 Scope Key 无法运行防封体检）"
		} else if errors.Is(err, sub2api.ErrNotFound) {
			reason = "当前 Sub2API 版本未提供防封体检接口"
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"available": false, "unsupported_reason": reason}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"available": true,
		"report":    json.RawMessage(raw),
	}})
}

func ohlaoIsolateSub2AccountHealth(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := client.IsolateAccountHealth(c.Request.Context(), accountID); err != nil {
		writeAccountOpsError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"account_id": accountID, "message": "已手动隔离账号 24h"}})
}

func ohlaoResumeSub2AccountHealth(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) || rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, ok := parsePositiveAccountID(c)
	if !ok {
		return
	}
	client, err := resolveSub2APIAccountOpsClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := client.ResumeAccountHealth(c.Request.Context(), accountID); err != nil {
		writeAccountOpsError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"account_id": accountID, "message": "已恢复账号健康分调度"}})
}
