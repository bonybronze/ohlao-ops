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
	"unicode"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type modelSyncMapping struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type modelSyncSelection struct {
	AccountID    int64              `json:"account_id"`
	Version      string             `json:"version"`
	Models       []string           `json:"models,omitempty"` // v2.1.0 identity additions
	Mappings     []modelSyncMapping `json:"mappings,omitempty"`
	RemoveModels []string           `json:"remove_models,omitempty"`
}

func (s modelSyncSelection) editing() bool {
	return len(s.Mappings)+len(s.RemoveModels) > 0
}

type ohlaoModelSyncAccountResult struct {
	AccountID      int64              `json:"account_id"`
	AccountName    string             `json:"account_name"`
	Platform       string             `json:"platform"`
	Version        string             `json:"version,omitempty"`
	Status         string             `json:"status"` // pending | updated | unchanged | skipped | failed
	PrevCount      int                `json:"prev_count"`
	NextCount      int                `json:"next_count"`
	AddedModels    []string           `json:"added_models,omitempty"`
	CurrentMapping map[string]string  `json:"current_mapping,omitempty"`
	UpstreamModels []string           `json:"upstream_models,omitempty"`
	Mappings       []modelSyncMapping `json:"mappings,omitempty"`
	RemovedModels  []string           `json:"removed_models,omitempty"`
	Drifted        bool               `json:"drifted,omitempty"`
	Error          string             `json:"error,omitempty"`
}

type ohlaoModelSyncResult struct {
	DryRun    bool                          `json:"dry_run"`
	CanApply  bool                          `json:"can_apply"`
	CanEdit   bool                          `json:"can_edit"`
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

var errKeyBindingChanged = errors.New("密钥绑定已变化，请先同步全网密钥后再试")

// Only the instance's inventory can establish which accounts belong to a key.
// Re-read it on every operation, including discovery and save.
func ohlaoKeyModels(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("数据库未配置"))
		return
	}
	ch, err := uintParam(c, "channel_id")
	key, keyErr := int64Param(c, "key_id")
	if err != nil || keyErr != nil || ch == 0 || key <= 0 {
		fail(c, http.StatusBadRequest, errors.New("渠道或密钥编号无效"))
		return
	}
	var snap storage.OHLaoUpstreamKeySnapshot
	if err := requestRows(c, d).Where("channel_id = ? AND upstream_key_id = ?", ch, key).Limit(1).Find(&snap).Error; err != nil {
		fail(c, http.StatusInternalServerError, errors.New("读取密钥绑定失败"))
		return
	}
	ids := parseJSONInt64Slice(snap.LinkedAccountIDsJSON)
	var identities map[int64]string
	if len(ids) == 0 || json.Unmarshal([]byte(snap.LinkedCredentialsJSON), &identities) != nil {
		fail(c, http.StatusConflict, errKeyBindingChanged)
		return
	}
	bindings := make(map[int64]string, len(ids))
	for _, id := range ids {
		if id <= 0 || identities[id] == "" {
			fail(c, http.StatusConflict, errKeyBindingChanged)
			return
		}
		bindings[id] = identities[id]
	}
	ohlaoSyncKeyHubModels(c, bindings)
}

func ohlaoSyncKeyHubModels(c *gin.Context, bindings map[int64]string) {
	if requestOwner(c) != "main" {
		fail(c, http.StatusConflict, errors.New("模型编辑仅适用于 Sub2API 主站"))
		return
	}
	var in struct {
		GroupID       int64                `json:"group_id"`
		FetchUpstream bool                 `json:"fetch_upstream"`
		DryRun        *bool                `json:"dry_run"`
		Selections    []modelSyncSelection `json:"selections"`
	}
	// In particular, the legacy {dry_run:false} request must never mean "write all".
	if c.ShouldBindJSON(&in) != nil || in.DryRun == nil || in.GroupID < 0 || *in.DryRun != (len(in.Selections) == 0) {
		fail(c, http.StatusBadRequest, errors.New("请先检查上游模型，再选择要修改的账号和模型"))
		return
	}
	if (bindings != nil && (len(bindings) == 0 || in.GroupID != 0)) || (in.FetchUpstream && !*in.DryRun) {
		fail(c, http.StatusBadRequest, errors.New("模型操作范围无效"))
		return
	}
	selected := make(map[int64]modelSyncSelection, len(in.Selections))
	for _, s := range in.Selections {
		if bindings != nil && bindings[s.AccountID] == "" {
			fail(c, http.StatusConflict, errKeyBindingChanged)
			return
		}
		if _, dup := selected[s.AccountID]; dup || s.AccountID <= 0 || s.Version == "" || (len(s.Models) == 0 && !s.editing()) {
			fail(c, http.StatusBadRequest, errors.New("账号选择无效，请重新检查"))
			return
		}
		selected[s.AccountID] = s
	}
	scope := modelSyncScope{groupID: in.GroupID, bindings: bindings, discover: *in.DryRun && (bindings == nil || in.FetchUpstream)}
	res, err := syncActiveSub2APIUpstreamModels(c.Request.Context(), scope, selected)
	if errors.Is(err, errKeyBindingChanged) {
		fail(c, http.StatusConflict, err)
		return
	}
	if errors.Is(err, sub2api.ErrWriteDisabled) {
		fail(c, http.StatusForbidden, errors.New("未放行所选模型操作，请检查主站写权限"))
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
		if _, exists := current[name]; exists || !validExactModel(name) {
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

func validModelSource(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && !strings.Contains(strings.TrimSuffix(name, "*"), "*") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validExactModel(name string) bool {
	return validModelSource(name) && !strings.Contains(name, "*")
}

// Treat each source as one operation. Never infer removals from upstream drift.
func (s modelSyncSelection) plan(current map[string]string, upstream []string) (sub2api.AccountModelPatch, int, error) {
	patch := sub2api.AccountModelPatch{Add: s.Models, Map: make(map[string]string), Remove: s.RemoveModels}
	additions := make(map[string]bool)
	for _, name := range missingUpstreamModels(current, upstream) {
		additions[name] = true
	}
	seen := make(map[string]bool)
	next := len(current)
	for _, name := range s.Models {
		if seen[name] || !additions[name] {
			return patch, 0, errors.New("所选模型已变化、重复或已有规则覆盖，请重新检查")
		}
		seen[name] = true
		next++
	}
	for _, m := range s.Mappings {
		before, exists := current[m.Source]
		if seen[m.Source] || !validModelSource(m.Source) || (exists && before == m.Target) {
			return patch, 0, errors.New("请求模型名无效、重复或映射未变化，请重新检查")
		}
		if !validExactModel(m.Target) {
			return patch, 0, errors.New("实际模型名不能为空或包含通配符")
		}
		seen[m.Source] = true
		patch.Map[m.Source] = m.Target
		if !exists {
			next++
		}
	}
	for _, name := range s.RemoveModels {
		if _, exists := current[name]; !exists || seen[name] {
			return patch, 0, errors.New("要删除的映射不存在或操作重复，请重新检查")
		}
		seen[name] = true
		next--
	}
	return patch, next, nil
}

type modelSyncAccount struct {
	ID                                                    int64
	Name, Platform, BaseURL, APIKey, MappingJSON, Version string
}

type modelSyncScope struct {
	groupID  int64
	bindings map[int64]string // nil only for batch/group operations
	discover bool
}

func syncActiveSub2APIUpstreamModels(ctx context.Context, scope modelSyncScope, selected map[int64]modelSyncSelection) (ohlaoModelSyncResult, error) {
	dryRun := len(selected) == 0
	res := ohlaoModelSyncResult{DryRun: dryRun, CanApply: sub2api.ManualModelSyncAllowed(), CanEdit: sub2api.ManualModelEditAllowed(), Items: []ohlaoModelSyncAccountResult{}, SyncedAt: time.Now()}
	if !dryRun && !res.CanApply {
		return res, sub2api.ErrWriteDisabled
	}
	for _, s := range selected {
		if s.editing() && !res.CanEdit {
			return res, sub2api.ErrWriteDisabled
		}
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return res, err
	}
	var ids []int64
	for id := range selected {
		ids = append(ids, id)
	}
	if dryRun && scope.bindings != nil {
		ids = make([]int64, 0, len(scope.bindings))
		for id := range scope.bindings {
			ids = append(ids, id)
		}
	}
	rows, err := db.QueryContext(ctx, `
  select a.id, coalesce(a.name,''), coalesce(a.platform,''),
         coalesce(a.credentials->>'base_url',''), coalesce(a.credentials->>'api_key',''),
         coalesce(a.credentials->'model_mapping','{}'::jsonb)::text, `+sub2api.ModelSyncVersionSQL+`
  from accounts a
  where a.deleted_at is null and a.status = 'active' and a.schedulable and a.type = 'apikey'
    and ($1::bigint = 0 or exists (select 1 from account_groups ag join groups g on g.id=ag.group_id where ag.account_id=a.id and ag.group_id=$1 and g.deleted_at is null))
    and ($2::bigint[] is null or a.id = any($2))
  order by a.id`, scope.groupID, pq.Array(ids))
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
		if scope.bindings != nil && scope.bindings[a.ID] != autopilotAccountIdentity(ohlaoAccountKeyBaseline{BaseURL: a.BaseURL, APIKey: a.APIKey}) {
			return res, errKeyBindingChanged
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
			res.Items[i] = syncOneAccountModels(ctx, db, a, scope, selected[a.ID])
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

func syncOneAccountModels(ctx context.Context, db *sql.DB, a modelSyncAccount, scope modelSyncScope, selection modelSyncSelection) ohlaoModelSyncAccountResult {
	groupID, dryRun := scope.groupID, selection.AccountID == 0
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
	if dryRun {
		item.Version = a.Version
		item.CurrentMapping = current
	}
	// Only upstream-derived additions depend on discovery. Sub2API also permits
	// manual whitelist entries and aliases not advertised by /v1/models.
	var upstream []string
	if scope.discover || len(selection.Models) > 0 {
		var err error
		upstream, err = fetchUpstreamModelsList(ctx, a.Platform, a.BaseURL, a.APIKey)
		if err != nil {
			// Transport errors can include the entire upstream URL.
			if strings.HasPrefix(err.Error(), "HTTP ") {
				return failed("上游返回 " + err.Error())
			}
			return failed("未能读取有效的上游模型列表")
		}
	}
	if dryRun {
		item.UpstreamModels = upstream
		item.AddedModels = missingUpstreamModels(current, upstream)
		item.NextCount += len(item.AddedModels)
		item.Status = "unchanged"
		if len(item.AddedModels) > 0 {
			item.Status = "pending"
			item.Drifted = len(current) > 0
		}
		return item
	}
	patch, next, err := selection.plan(current, upstream)
	if err != nil {
		return failed(err.Error())
	}
	err = sub2api.ApplyAccountModelPatch(ctx, db, func(ctx context.Context, tx *sql.Tx, id int64, payload any) error {
		return enqueueOHLaoSchedulerAccountChanged(ctx, tx, id, payload)
	}, a.ID, groupID, a.Version, patch)
	if errors.Is(err, sub2api.ErrNotFound) {
		return failed("账号或分组已变更，请重新检查")
	}
	if err != nil {
		return failed("写入未确认，请重新检查主站映射")
	}
	item.Status = "updated"
	item.AddedModels = selection.Models
	item.Mappings = selection.Mappings
	item.RemovedModels = selection.RemoveModels
	item.NextCount = next
	item.Drifted = len(current) > 0
	return item
}
