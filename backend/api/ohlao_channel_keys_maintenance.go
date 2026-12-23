package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/gin-gonic/gin"
)

type channelKeyMaintenanceInput struct {
	Action  string `json:"action"`
	DryRun  bool   `json:"dry_run"`
	KeyName string `json:"key_name"`
}

type channelKeyMaintenanceItem struct {
	Action     string  `json:"action"`
	KeyID      int64   `json:"key_id,omitempty"`
	KeyName    string  `json:"key_name,omitempty"`
	Group      string  `json:"group,omitempty"`
	Status     string  `json:"status"`
	Reason     string  `json:"reason,omitempty"`
	AccountIDs []int64 `json:"account_ids,omitempty"`
}

type channelKeyMaintenanceResponse struct {
	Action        string                      `json:"action"`
	DryRun        bool                        `json:"dry_run"`
	DuplicateKeys int                         `json:"duplicate_keys"`
	OrphanKeys    int                         `json:"orphan_keys"`
	MissingGroups int                         `json:"missing_groups"`
	Deleted       int                         `json:"deleted"`
	Created       int                         `json:"created"`
	Failed        int                         `json:"failed"`
	Items         []channelKeyMaintenanceItem `json:"items"`
	Warnings      []string                    `json:"warnings,omitempty"`
}

func channelKeyGroupIdentity(k connector.APIKey) string {
	if k.GroupID != nil && *k.GroupID > 0 {
		return fmt.Sprintf("id:%d", *k.GroupID)
	}
	name := strings.ToLower(strings.TrimSpace(k.GroupName))
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(k.Group))
	}
	if name == "" {
		return ""
	}
	return "name:" + name
}

func channelKeyDisplayGroup(k connector.APIKey) string {
	if name := strings.TrimSpace(k.GroupName); name != "" {
		return name
	}
	if name := strings.TrimSpace(k.Group); name != "" {
		return name
	}
	return ""
}

// maintainChannelKeys performs idempotent maintenance actions on one channel's
// upstream API keys: remove orphan keys whose upstream group disappeared,
// deduplicate keys sharing one upstream group, and create keys for upstream
// groups that currently have no key. dry_run=true always previews the plan.
func maintainChannelKeys(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("channel service unavailable"))
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in channelKeyMaintenanceInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "dedupe", "cleanup_orphans", "fill_missing", "all":
	default:
		fail(c, http.StatusBadRequest, errors.New("action 必须为 dedupe / cleanup_orphans / fill_missing / all"))
		return
	}
	if !in.DryRun {
		if requestOwner(c) != "main" {
			fail(c, http.StatusForbidden, errors.New("请在主站执行渠道密钥维护"))
			return
		}
		if !allowSub2Target(c, d) {
			return
		}
		if rejectIfSub2WriteDisabled(c) {
			return
		}
	}

	unlock := lockChannelGroupSync(id)
	defer unlock()

	ctx := c.Request.Context()
	groupsRaw, err := d.ChannelSvc.ListAPIKeyGroups(ctx, id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if len(groupsRaw) == 0 {
		fail(c, http.StatusBadGateway, errors.New("上游返回空分组列表，已中止维护操作以防止误判孤儿密钥"))
		return
	}
	upstreamKeys, err := listAllChannelAPIKeys(ctx, d, id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	groupByID := make(map[int64]connector.APIKeyGroup, len(groupsRaw))
	groupByName := make(map[string]connector.APIKeyGroup, len(groupsRaw)*2)
	for _, g := range groupsRaw {
		if g.ID != nil && *g.ID > 0 {
			groupByID[*g.ID] = g
		}
		if name := strings.TrimSpace(g.Name); name != "" {
			groupByName[strings.ToLower(name)] = g
		}
	}

	accountRows := []channelKeyAccountRow{}
	subDBLoaded := false
	var subDBErr error
	if openChannelKeysSubDB != nil {
		if subDB, dbErr := openChannelKeysSubDB(ctx); dbErr == nil {
			if rows, aErr := loadChannelKeyAccountRows(ctx, subDB); aErr == nil {
				accountRows = rows
				subDBLoaded = true
			} else {
				subDBErr = aErr
			}
		} else {
			subDBErr = dbErr
		}
	}
	needsSub2LinkCheck := action == "dedupe" || action == "cleanup_orphans" || action == "all"
	if !in.DryRun && needsSub2LinkCheck && !subDBLoaded {
		msg := "无法读取 Sub2API 账号关联关系，已中止删除/去重以防止误删线上活跃密钥"
		if subDBErr != nil {
			msg += ": " + subDBErr.Error()
		}
		fail(c, http.StatusServiceUnavailable, errors.New(msg))
		return
	}
	keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
	for _, k := range upstreamKeys {
		indexAPIKeySecret(keyBySecret, k)
	}
	linkedByKeyID := make(map[int64][]channelKeyLinkedAccount)
	for _, row := range accountRows {
		matchedKey, ok, _ := matchUpstreamAPIKey(row.Baseline, upstreamKeys, keyBySecret)
		if !ok || matchedKey.ID <= 0 {
			continue
		}
		linkedByKeyID[matchedKey.ID] = append(linkedByKeyID[matchedKey.ID], channelKeyLinkedAccount{
			ID:     row.Baseline.ID,
			Name:   row.Baseline.Name,
			Status: row.Baseline.Status,
		})
	}
	linkedAccountIDs := func(keyID int64) []int64 {
		ids := []int64{}
		for _, a := range linkedByKeyID[keyID] {
			ids = append(ids, a.ID)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids
	}
	linkedActiveCount := func(keyID int64) int {
		count := 0
		for _, a := range linkedByKeyID[keyID] {
			if strings.EqualFold(strings.TrimSpace(a.Status), "active") {
				count++
			}
		}
		return count
	}

	keyMatchesAnyLiveGroup := func(k connector.APIKey) bool {
		if k.GroupID != nil && *k.GroupID > 0 {
			if _, ok := groupByID[*k.GroupID]; ok {
				return true
			}
		}
		if name := channelKeyDisplayGroup(k); name != "" {
			if _, ok := groupByName[strings.ToLower(name)]; ok {
				return true
			}
		}
		return false
	}
	isUngrouped := func(k connector.APIKey) bool {
		return strings.TrimSpace(channelKeyDisplayGroup(k)) == "" && (k.GroupID == nil || *k.GroupID <= 0)
	}

	canonicalGroup := func(k connector.APIKey) string {
		if k.GroupID != nil && *k.GroupID > 0 {
			return fmt.Sprintf("id:%d", *k.GroupID)
		}
		name := strings.ToLower(strings.TrimSpace(channelKeyDisplayGroup(k)))
		if name == "" {
			return ""
		}
		if g, ok := groupByName[name]; ok && g.ID != nil && *g.ID > 0 {
			return fmt.Sprintf("id:%d", *g.ID)
		}
		return "name:" + name
	}

	resp := channelKeyMaintenanceResponse{
		Action: action,
		DryRun: in.DryRun,
		Items:  []channelKeyMaintenanceItem{},
	}

	// 1) Orphan keys: the upstream group no longer exists.
	orphans := []connector.APIKey{}
	for _, k := range upstreamKeys {
		if !isUngrouped(k) && !keyMatchesAnyLiveGroup(k) {
			orphans = append(orphans, k)
		}
	}
	resp.OrphanKeys = len(orphans)

	// 2) Duplicate group keys: one upstream group should have at most one key.
	keysByGroup := map[string][]connector.APIKey{}
	for _, k := range upstreamKeys {
		// Orphan keys are handled exclusively by cleanup_orphans: their group
		// id is not live, so treating them as same-group duplicates makes
		// dedupe fail on them and double-count deletions in action=all.
		if isUngrouped(k) || !keyMatchesAnyLiveGroup(k) {
			continue
		}
		groupKey := canonicalGroup(k)
		if groupKey == "" {
			continue
		}
		keysByGroup[groupKey] = append(keysByGroup[groupKey], k)
	}
	duplicates := []struct {
		group  string
		keys   []connector.APIKey
		keeper connector.APIKey
	}{}
	dupCount := 0
	for _, keys := range keysByGroup {
		if len(keys) <= 1 {
			continue
		}
		sort.SliceStable(keys, func(i, j int) bool {
			ai, aj := linkedActiveCount(keys[i].ID), linkedActiveCount(keys[j].ID)
			if ai != aj {
				return ai > aj
			}
			li, lj := len(linkedByKeyID[keys[i].ID]), len(linkedByKeyID[keys[j].ID])
			if li != lj {
				return li > lj
			}
			return keys[i].ID < keys[j].ID
		})
		keeper := keys[0]
		extras := append([]connector.APIKey{}, keys[1:]...)
		duplicates = append(duplicates, struct {
			group  string
			keys   []connector.APIKey
			keeper connector.APIKey
		}{group: channelKeyDisplayGroup(keeper), keys: extras, keeper: keeper})
		dupCount += len(extras)
	}
	resp.DuplicateKeys = dupCount

	// 3) Missing groups: upstream group has no key at all.
	missingGroups := []connector.APIKeyGroup{}
	for _, g := range groupsRaw {
		if strings.TrimSpace(g.Name) == "" && (g.ID == nil || *g.ID <= 0) {
			continue
		}
		hasKey := false
		for _, k := range upstreamKeys {
			if upstreamKeyBelongsToGroup(k, g) {
				hasKey = true
				break
			}
		}
		if !hasKey {
			missingGroups = append(missingGroups, g)
		}
	}
	resp.MissingGroups = len(missingGroups)

	doCleanup := action == "cleanup_orphans" || action == "all"
	doDedupe := action == "dedupe" || action == "all"
	doFill := action == "fill_missing" || action == "all"

	runDelete := func(itemAction string, k connector.APIKey, reason string) {
		accountIDs := linkedAccountIDs(k.ID)
		item := channelKeyMaintenanceItem{
			Action:     itemAction,
			KeyID:      k.ID,
			KeyName:    k.Name,
			Group:      channelKeyDisplayGroup(k),
			AccountIDs: accountIDs,
			Reason:     reason,
		}
		if in.DryRun {
			item.Status = "planned"
			resp.Items = append(resp.Items, item)
			return
		}
		if err := deleteOrphanUpstreamKey(ctx, d, *ch, k, accountIDs); err != nil {
			item.Status = "failed"
			item.Reason = err.Error()
			resp.Failed++
			resp.Items = append(resp.Items, item)
			return
		}
		item.Status = "deleted"
		resp.Deleted++
		resp.Items = append(resp.Items, item)
	}

	if doCleanup {
		for _, k := range orphans {
			runDelete("cleanup_orphans", k, "上游分组已不存在，清理该密钥及关联账号")
		}
	}
	if doDedupe {
		for _, dup := range duplicates {
			reason := fmt.Sprintf("同一上游分组存在 %d 个密钥，保留 #%d，删除重复密钥", len(dup.keys)+1, dup.keeper.ID)
			for _, k := range dup.keys {
				runDelete("dedupe", k, reason)
			}
		}
	}
	if doFill {
		prefix := strings.TrimSpace(in.KeyName)
		for _, g := range missingGroups {
			name := strings.TrimSpace(g.Name)
			if name == "" && g.ID != nil {
				name = fmt.Sprintf("group-%d", *g.ID)
			}
			keyName := fmt.Sprintf("%s · %s", ch.Name, name)
			if prefix != "" {
				keyName = sanitizeChannelGroupKeyName(prefix, name)
			}
			if len([]rune(keyName)) > 60 {
				keyName = string([]rune(keyName)[:60])
			}
			item := channelKeyMaintenanceItem{
				Action:  "fill_missing",
				KeyName: keyName,
				Group:   name,
				Reason:  "上游分组没有可用密钥，按分组自动补建",
			}
			if in.DryRun {
				item.Status = "planned"
				resp.Items = append(resp.Items, item)
				continue
			}
			req := connector.APIKeyCreateRequest{Name: keyName, Group: g.Name}
			if g.ID != nil && *g.ID > 0 {
				gid := *g.ID
				req.GroupID = &gid
			}
			created, cErr := d.ChannelSvc.CreateAPIKey(ctx, ch.ID, req)
			if cErr != nil {
				item.Status = "failed"
				item.Reason = cErr.Error()
				resp.Failed++
				resp.Items = append(resp.Items, item)
				continue
			}
			if created != nil && created.ID > 0 {
				item.KeyID = created.ID
			}
			item.Status = "created"
			resp.Created++
			resp.Items = append(resp.Items, item)
		}
	}

	if !in.DryRun {
		invalidateChannelAPIKeysCache(ch.ID)
		invalidateChannelRelatedCaches(ctx, d, ch.ID)
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}
