package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type localGroupPayload struct {
	Name                     *string  `json:"name"`
	Description              *string  `json:"description"`
	Platform                 *string  `json:"platform"`
	RateMultiplier           *float64 `json:"rate_multiplier"`
	IsExclusive              *bool    `json:"is_exclusive"`
	Status                   *string  `json:"status"`
	CopyAccountsFromGroupIDs []int64  `json:"copy_accounts_from_group_ids"`
}

func localGroupRateValid(v float64) bool {
	return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func localGroupStatusValid(status string, allowEmpty bool) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "":
		return allowEmpty
	case "active", "inactive", "disabled":
		return true
	default:
		return false
	}
}

func resolveLocalGroupAdminClient(ctx context.Context, d *Deps) (*sub2api.LocalGroupAdminClient, error) {
	if openChannelKeysSubDB != nil {
		if subDB, err := openChannelKeysSubDB(ctx); err == nil {
			configPath := ""
			if d != nil && d.Runtime != nil {
				configPath = d.Runtime.ConfigPath()
			}
			if baseURL, adminKey, cfgErr := loadSub2APIAdminTestConfig(ctx, subDB, configPath); cfgErr == nil {
				return sub2api.NewLocalGroupAdminClientWithConfig(baseURL, adminKey, nil), nil
			}
		}
	}
	return sub2api.NewLocalGroupAdminClient(), nil
}

func writeLocalGroupError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sub2api.ErrWriteDisabled):
		fail(c, http.StatusForbidden, errors.New("已开启写保护（SUB2API_SCHEDULER_WRITE_DISABLED），无法修改本地分组"))
	case errors.Is(err, sub2api.ErrNotFound):
		fail(c, http.StatusNotFound, errors.New("本地分组不存在"))
	default:
		fail(c, http.StatusServiceUnavailable, err)
	}
}

func ohlaoListLocalGroups(c *gin.Context, d *Deps) {
	if requestOwner(c) != "main" {
		fail(c, http.StatusConflict, errors.New("本地分组管理仅适用于 Sub2API 主站"))
		return
	}
	client, err := resolveLocalGroupAdminClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	groups, err := client.ListLocalGroups(c.Request.Context())
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": groups})
}

func ohlaoCreateLocalGroup(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	var in localGroupPayload
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if name == "" {
		fail(c, http.StatusBadRequest, errors.New("分组名称不能为空"))
		return
	}
	payload := map[string]any{"name": name}
	if in.Description != nil {
		payload["description"] = strings.TrimSpace(*in.Description)
	}
	if in.Platform != nil && strings.TrimSpace(*in.Platform) != "" {
		payload["platform"] = strings.ToLower(strings.TrimSpace(*in.Platform))
	}
	if in.RateMultiplier != nil {
		if !localGroupRateValid(*in.RateMultiplier) {
			fail(c, http.StatusBadRequest, errors.New("分组倍率必须大于等于 0"))
			return
		}
		payload["rate_multiplier"] = *in.RateMultiplier
	}
	if in.IsExclusive != nil {
		payload["is_exclusive"] = *in.IsExclusive
	}
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		if !localGroupStatusValid(*in.Status, false) {
			fail(c, http.StatusBadRequest, errors.New("分组状态无效"))
			return
		}
		payload["status"] = strings.ToLower(strings.TrimSpace(*in.Status))
	}
	if len(in.CopyAccountsFromGroupIDs) > 0 {
		copyIDs := make([]int64, 0, len(in.CopyAccountsFromGroupIDs))
		seen := map[int64]bool{}
		for _, gid := range in.CopyAccountsFromGroupIDs {
			if gid > 0 && !seen[gid] {
				seen[gid] = true
				copyIDs = append(copyIDs, gid)
			}
		}
		if len(copyIDs) > 0 {
			payload["copy_accounts_from_group_ids"] = copyIDs
		}
	}
	client, err := resolveLocalGroupAdminClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	group, err := client.CreateLocalGroup(c.Request.Context(), payload)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusCreated, gin.H{"data": group})
}

func ohlaoUpdateLocalGroup(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("分组 ID 无效"))
		return
	}
	var in localGroupPayload
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	payload := map[string]any{}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			fail(c, http.StatusBadRequest, errors.New("分组名称不能为空"))
			return
		}
		payload["name"] = name
	}
	if in.Description != nil {
		payload["description"] = strings.TrimSpace(*in.Description)
	}
	if in.Platform != nil && strings.TrimSpace(*in.Platform) != "" {
		payload["platform"] = strings.ToLower(strings.TrimSpace(*in.Platform))
	}
	if in.RateMultiplier != nil {
		if !localGroupRateValid(*in.RateMultiplier) {
			fail(c, http.StatusBadRequest, errors.New("分组倍率必须大于等于 0"))
			return
		}
		payload["rate_multiplier"] = *in.RateMultiplier
	}
	if in.IsExclusive != nil {
		payload["is_exclusive"] = *in.IsExclusive
	}
	if in.Status != nil {
		if !localGroupStatusValid(*in.Status, false) {
			fail(c, http.StatusBadRequest, errors.New("分组状态无效"))
			return
		}
		payload["status"] = strings.ToLower(strings.TrimSpace(*in.Status))
	}
	if len(payload) == 0 {
		fail(c, http.StatusBadRequest, errors.New("没有需要更新的分组字段"))
		return
	}
	client, err := resolveLocalGroupAdminClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	group, err := client.UpdateLocalGroup(c.Request.Context(), id, payload)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": group})
}

func ohlaoDeleteLocalGroup(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("分组 ID 无效"))
		return
	}
	force := strings.EqualFold(strings.TrimSpace(c.Query("force")), "true") || strings.TrimSpace(c.Query("force")) == "1"
	if !force && openChannelKeysSubDB != nil {
		checkCtx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		if subDB, dbErr := openChannelKeysSubDB(checkCtx); dbErr == nil {
			var boundCount int
			if qErr := subDB.QueryRowContext(
				checkCtx,
				`select count(distinct ag.account_id) from account_groups ag join accounts a on a.id = ag.account_id where ag.group_id = $1 and a.deleted_at is null`,
				id,
			).Scan(&boundCount); qErr == nil && boundCount > 0 {
				cancel()
				fail(c, http.StatusConflict, fmt.Errorf("该分组下仍有 %d 个账号，请先移出账号后再删除", boundCount))
				return
			}
		}
		cancel()
	}
	client, err := resolveLocalGroupAdminClient(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := client.DeleteLocalGroup(c.Request.Context(), id); err != nil {
		writeLocalGroupError(c, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true, "id": id}})
}
