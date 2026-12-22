package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type modelSyncSelection struct {
	AccountID int64    `json:"account_id"`
	Version   string   `json:"version"`
	Models    []string `json:"models"`
}

type ohlaoModelSyncAccountResult struct {
	AccountID   int64    `json:"account_id"`
	AccountName string   `json:"account_name"`
	Platform    string   `json:"platform"`
	Version     string   `json:"version,omitempty"`
	Status      string   `json:"status"` // pending | updated | unchanged | skipped | failed
	PrevCount   int      `json:"prev_count"`
	NextCount   int      `json:"next_count"`
	AddedModels []string `json:"added_models,omitempty"`
	Drifted     bool     `json:"drifted,omitempty"`
	Error       string   `json:"error,omitempty"`
}

type ohlaoModelSyncResult struct {
	DryRun    bool                          `json:"dry_run"`
	CanApply  bool                          `json:"can_apply"`
	Checked   int                           `json:"checked"`
	Pending   int                           `json:"pending"`
	Updated   int                           `json:"updated"`
	Drifted   int                           `json:"drifted"`
	Unchanged int                           `json:"unchanged"`
	Skipped   int                           `json:"skipped"`
	Failed    int                           `json:"failed"`
	Items     []ohlaoModelSyncAccountResult `json:"items"`
	SyncedAt  time.Time                     `json:"synced_at"`
}

func ohlaoSyncKeyHubModels(c *gin.Context) {
	var in struct {
		GroupID    int64                `json:"group_id"`
		DryRun     *bool                `json:"dry_run"`
		Selections []modelSyncSelection `json:"selections"`
	}
	// In particular, the legacy {dry_run:false} request must never mean "write all".
	if c.ShouldBindJSON(&in) != nil || in.DryRun == nil || in.GroupID < 0 || *in.DryRun != (len(in.Selections) == 0) {
		fail(c, http.StatusBadRequest, errors.New("请先检查上游模型，再选择要补入的账号和模型"))
		return
	}
	selected := make(map[int64]modelSyncSelection, len(in.Selections))
	for _, s := range in.Selections {
		if _, dup := selected[s.AccountID]; dup || s.AccountID <= 0 || s.Version == "" || len(s.Models) == 0 {
			fail(c, http.StatusBadRequest, errors.New("账号选择无效，请重新检查"))
			return
		}
		selected[s.AccountID] = s
	}
	res, err := syncActiveSub2APIUpstreamModels(c.Request.Context(), in.GroupID, *in.DryRun, selected)
	if errors.Is(err, sub2api.ErrWriteDisabled) {
		fail(c, http.StatusForbidden, errors.New("当前只允许预览，未放行手动模型同步"))
		return
	}
	if err != nil {
		fail(c, http.StatusBadGateway, errors.New("读取 Sub2API 账号失败，请检查主站连接"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// An upstream list is evidence for additions only, not for removing a model or
// changing the target of an existing alias, even if its name is now upstream.
func missingUpstreamModels(current map[string]string, upstream []string) []string {
	var prefixes, added []string
	for pattern := range current {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
			prefixes = append(prefixes, prefix)
		}
	}
nextModel:
	for _, name := range upstream {
		// An exact entry would take precedence over an existing wildcard alias.
		if _, exists := current[name]; exists || strings.HasSuffix(name, "*") {
			continue
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(name, prefix) {
				continue nextModel
			}
		}
		added = append(added, name)
	}
	return added
}

type modelSyncAccount struct {
	ID                                                    int64
	Name, Platform, BaseURL, APIKey, MappingJSON, Version string
}

func syncActiveSub2APIUpstreamModels(ctx context.Context, groupID int64, dryRun bool, selected map[int64]modelSyncSelection) (ohlaoModelSyncResult, error) {
	res := ohlaoModelSyncResult{DryRun: dryRun, CanApply: sub2api.ManualModelSyncAllowed(), Items: []ohlaoModelSyncAccountResult{}, SyncedAt: time.Now()}
	if !dryRun && (!res.CanApply || len(selected) == 0) {
		return res, sub2api.ErrWriteDisabled
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return res, err
	}
	var ids []int64
	for id := range selected {
		ids = append(ids, id)
	}
	rows, err := db.QueryContext(ctx, `
  select a.id, coalesce(a.name,''), coalesce(a.platform,''),
         coalesce(a.credentials->>'base_url',''), coalesce(a.credentials->>'api_key',''),
         coalesce(a.credentials->'model_mapping','{}'::jsonb)::text, `+sub2api.ModelSyncVersionSQL+`
  from accounts a
  where a.deleted_at is null and a.status = 'active' and a.schedulable and a.type = 'apikey'
    and ($1::bigint = 0 or exists (select 1 from account_groups ag join groups g on g.id=ag.group_id where ag.account_id=a.id and ag.group_id=$1 and g.deleted_at is null))
    and ($2::bigint[] is null or a.id = any($2))
  order by a.id`, groupID, pq.Array(ids))
	if err != nil {
		return res, err
	}
	defer rows.Close()
	var accounts []modelSyncAccount
	seen := make(map[int64]bool, len(selected))
	for rows.Next() {
		var a modelSyncAccount
		if err := rows.Scan(&a.ID, &a.Name, &a.Platform, &a.BaseURL, &a.APIKey, &a.MappingJSON, &a.Version); err != nil {
			return res, err
		}
		accounts = append(accounts, a)
		seen[a.ID] = true
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	// Each worker owns one result slot. Do not lose an explicitly selected account
	// from the report when it was paused, deleted or moved after the preview.
	res.Items = make([]ohlaoModelSyncAccountResult, len(accounts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, a := range accounts {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			res.Items[i] = syncOneAccountModels(ctx, db, a, groupID, dryRun, selected[a.ID])
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	for _, id := range ids {
		if !seen[id] {
			res.Items = append(res.Items, ohlaoModelSyncAccountResult{AccountID: id, Status: "failed", Error: "账号已不在可同步范围，请重新检查"})
		}
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].AccountID < res.Items[j].AccountID })
	for _, item := range res.Items {
		if item.Status == "skipped" {
			res.Skipped++
			continue
		}
		res.Checked++
		switch item.Status {
		case "updated":
			res.Updated++
		case "pending":
			res.Pending++
		case "unchanged":
			res.Unchanged++
		case "failed":
			res.Failed++
		}
		if item.Drifted {
			res.Drifted++
		}
	}
	return res, nil
}

func syncOneAccountModels(ctx context.Context, db *sql.DB, a modelSyncAccount, groupID int64, dryRun bool, selection modelSyncSelection) ohlaoModelSyncAccountResult {
	item := ohlaoModelSyncAccountResult{AccountID: a.ID, AccountName: a.Name, Platform: a.Platform}
	failed := func(msg string) ohlaoModelSyncAccountResult { item.Status = "failed"; item.Error = msg; return item }
	if isExcludedFreeAccountName(a.Name) {
		if !dryRun {
			return failed("账号已不在可同步范围，请重新检查")
		}
		item.Status = "skipped"
		return item
	}
	var current map[string]string
	if err := json.Unmarshal([]byte(a.MappingJSON), &current); err != nil {
		return failed("现有模型映射格式异常，未修改")
	}
	item.PrevCount = len(current)
	item.NextCount = len(current)
	// Group notices apply only to accounts with an empty mapping.
	if groupID > 0 && len(current) > 0 && dryRun {
		item.Status = "skipped"
		return item
	}
	if !dryRun && (selection.Version != a.Version || (groupID > 0 && len(current) > 0)) {
		return failed("账号已变更，请重新检查")
	}
	upstream, err := fetchUpstreamModelsList(ctx, a.Platform, a.BaseURL, a.APIKey)
	if err != nil {
		// Transport errors may carry the full upstream URL. Never send that to the UI.
		if strings.HasPrefix(err.Error(), "HTTP ") {
			return failed("上游返回 " + err.Error())
		}
		return failed("未能读取有效的上游模型列表")
	}
	added := missingUpstreamModels(current, upstream)
	if !dryRun {
		available := make(map[string]bool, len(added))
		for _, m := range added {
			available[m] = true
		}
		for _, m := range selection.Models {
			if !available[m] {
				return failed("所选模型已变化或重复，请重新检查")
			}
			delete(available, m)
		}
		added = selection.Models
	}
	if len(added) == 0 {
		item.Status = "unchanged"
		return item
	}
	if dryRun {
		item.Status = "pending"
		item.Version = a.Version
	} else {
		err = sub2api.AddAccountModels(ctx, db, func(ctx context.Context, tx *sql.Tx, id int64, payload any) error {
			return enqueueOHLaoSchedulerAccountChanged(ctx, tx, id, payload)
		}, a.ID, groupID, a.Version, added)
		if errors.Is(err, sub2api.ErrNotFound) {
			return failed("账号或分组已变更，请重新检查")
		}
		if err != nil {
			return failed("写入未确认，请重新检查主站映射")
		}
		item.Status = "updated"
	}
	item.AddedModels = added
	item.NextCount += len(added)
	item.Drifted = len(current) > 0
	return item
}
