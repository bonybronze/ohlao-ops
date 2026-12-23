package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type schedulerGroupAccountResult struct {
	AccountID int64  `json:"account_id"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

func loadSub2AccountGroupIDs(ctx context.Context, accountID int64) ([]int64, error) {
	db, err := openSub2DB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `select group_id from account_groups where account_id = $1 order by group_id`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var gid int64
		if err := rows.Scan(&gid); err != nil {
			return nil, err
		}
		out = append(out, gid)
	}
	return out, rows.Err()
}

func ohlaoAddSchedulerGroupAccounts(c *gin.Context, d *Deps) {
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group id"))
		return
	}
	var in struct {
		AccountIDs []int64 `json:"account_ids"`
		Priority   int     `json:"priority"`
		Reason     string  `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	uniq := make([]int64, 0, len(in.AccountIDs))
	seen := map[int64]bool{}
	for _, id := range in.AccountIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		fail(c, http.StatusBadRequest, errors.New("请至少选择一个账号"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	var groupExists bool
	var groupPlatform string
	if err := db.QueryRowContext(ctx, `select true, coalesce(platform, '') from groups where id = $1 and deleted_at is null`, groupID).Scan(&groupExists, &groupPlatform); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, errors.New("分组不存在"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if !groupExists {
		fail(c, http.StatusNotFound, errors.New("分组不存在"))
		return
	}
	if in.Priority < 0 {
		in.Priority = 0
	} else if in.Priority > 999 {
		in.Priority = 999
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "manual add account to group from OPS"
	}
	writer := newSub2APIWriter()
	results := make([]schedulerGroupAccountResult, 0, len(uniq))
	added, existed, failed := 0, 0, 0
	normGroupPlat := strings.ToLower(strings.TrimSpace(groupPlatform))
	for _, aid := range uniq {
		item := schedulerGroupAccountResult{AccountID: aid}
		if normGroupPlat != "" {
			var accPlat string
			if err := db.QueryRowContext(ctx, `select coalesce(platform, '') from accounts where id = $1 and deleted_at is null`, aid).Scan(&accPlat); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					item.Status = "failed"
					item.Error = "账号不存在"
				} else {
					item.Status = "failed"
					item.Error = err.Error()
				}
				failed++
				results = append(results, item)
				continue
			}
			normAccPlat := strings.ToLower(strings.TrimSpace(accPlat))
			if normAccPlat != "" && normAccPlat != normGroupPlat {
				item.Status = "failed"
				item.Error = "账号平台 (" + normAccPlat + ") 与分组平台 (" + normGroupPlat + ") 不匹配"
				failed++
				results = append(results, item)
				continue
			}
		}
		changed, addErr := writer.RestoreAccountToGroup(ctx, aid, groupID, in.Priority, reason, map[string]any{
			"source":        "ohlao-ops",
			"group_id":      groupID,
			"group_ids":     []int64{groupID},
			"assignment_on": true,
			"reason":        reason,
		})
		switch {
		case addErr != nil:
			if errors.Is(addErr, sql.ErrNoRows) || errors.Is(addErr, sub2api.ErrNotFound) {
				item.Status = "failed"
				item.Error = "账号不存在"
			} else {
				item.Status = "failed"
				item.Error = addErr.Error()
			}
			failed++
		case changed:
			item.Status = "added"
			added++
		default:
			item.Status = "exists"
			existed++
		}
		results = append(results, item)
	}
	invalidateChannelRelatedCaches(ctx, d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"group_id": groupID,
		"added":    added,
		"exists":   existed,
		"failed":   failed,
		"results":  results,
	}})
}

func ohlaoRemoveSchedulerGroupAccount(c *gin.Context, d *Deps) {
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group id"))
		return
	}
	accountID, err := strconv.ParseInt(c.Param("account_id"), 10, 64)
	if err != nil || accountID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	current, err := loadSub2AccountGroupIDs(ctx, accountID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	exists := false
	next := make([]int64, 0, len(current))
	for _, gid := range current {
		if gid == groupID {
			exists = true
			continue
		}
		next = append(next, gid)
	}
	if !exists {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"removed": false, "group_id": groupID, "account_id": accountID}})
		return
	}
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if _, err := adminClient.UpdateAccountGroups(ctx, accountID, next, false); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(ctx, d, 0)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"removed": true, "group_id": groupID, "account_id": accountID, "group_ids": next}})
}

func ohlaoDeleteSchedulerAccount(c *gin.Context, d *Deps) {
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := adminClient.DeleteAccount(ctx, accountID); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(ctx, d, 0)
	c.JSON(http.StatusOK, gin.H{"ok": true, "account_id": accountID})
}
