package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type channelKeyMaintenanceInput struct {
	Action        string `json:"action"`
	DryRun        bool   `json:"dry_run"`
	KeyName       string `json:"key_name"`
	PushToSub2API bool   `json:"push_to_sub2api"`
	Sub2API       *struct {
		Platform                string  `json:"platform"`
		BaseURL                 string  `json:"base_url"`
		GroupIDs                []int64 `json:"group_ids"`
		Priority                int     `json:"priority"`
		Concurrency             int     `json:"concurrency"`
		ConfirmMixedChannelRisk bool    `json:"confirm_mixed_channel_risk"`
	} `json:"sub2api"`
}

type channelKeyMaintenanceItem struct {
	Action     string  `json:"action"`
	KeyID      int64   `json:"key_id,omitempty"`
	KeyName    string  `json:"key_name,omitempty"`
	NewName    string  `json:"new_name,omitempty"`
	Group      string  `json:"group,omitempty"`
	Status     string  `json:"status"`
	Reason     string  `json:"reason,omitempty"`
	AccountIDs []int64 `json:"account_ids,omitempty"`
}

type channelKeyMaintenanceResponse struct {
	Action          string                      `json:"action"`
	DryRun          bool                        `json:"dry_run"`
	DuplicateKeys   int                         `json:"duplicate_keys"`
	OrphanKeys      int                         `json:"orphan_keys"`
	MissingGroups   int                         `json:"missing_groups"`
	RenameableKeys  int                         `json:"renameable_keys"`
	StaleAccounts   int                         `json:"stale_accounts"`
	Deleted         int                         `json:"deleted"`
	Created         int                         `json:"created"`
	Provisioned     int                         `json:"provisioned,omitempty"`
	Renamed         int                         `json:"renamed"`
	AccountsRenamed int                         `json:"accounts_renamed"`
	DeletedAccounts int                         `json:"deleted_accounts"`
	Failed          int                         `json:"failed"`
	Items           []channelKeyMaintenanceItem `json:"items"`
	Warnings        []string                    `json:"warnings,omitempty"`
}

var (
	opsChannelIDMarkerRe   = regexp.MustCompile(`(?i)\bops_channel_id=(\d+)\b`)
	opsUpstreamKeyMarkerRe = regexp.MustCompile(`(?i)\bupstream_key_id=(\d+)\b`)
)

// parseOPSChannelOwnership parses the provenance markers written into Sub2API
// accounts.notes by buildSub2APICreateAccountRequest.
func parseOPSChannelOwnership(notes string) (channelID uint, upstreamKeyID int64, ok bool) {
	m := opsChannelIDMarkerRe.FindStringSubmatch(notes)
	if len(m) < 2 {
		return 0, 0, false
	}
	cid, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil || cid == 0 {
		return 0, 0, false
	}
	var kid int64
	if km := opsUpstreamKeyMarkerRe.FindStringSubmatch(notes); len(km) >= 2 {
		if parsed, kErr := strconv.ParseInt(km[1], 10, 64); kErr == nil && parsed > 0 {
			kid = parsed
		}
	}
	return uint(cid), kid, true
}

func loadChannelAccountNotes(ctx context.Context, db *sql.DB, accountIDs []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(accountIDs))
	if db == nil || len(accountIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(
		ctx,
		`select id, coalesce(notes, '') from accounts where deleted_at is null and id = any($1)`,
		pq.Array(accountIDs),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var notes string
		if err := rows.Scan(&id, &notes); err != nil {
			return nil, err
		}
		out[id] = notes
	}
	return out, rows.Err()
}

// findStaleChannelAccounts identifies Sub2API accounts whose upstream API key
// has been deleted. It is strictly fail-closed:
//  1. Requires a non-empty upstreamKeys slice (never flags stale on empty list).
//  2. Requires explicit `ops_channel_id=<ch.ID>` ownership in Sub2API accounts.notes
//     so manual, OAuth, or cross-channel accounts on the same host are never touched.
//  3. Verifies neither upstream_key_id nor cached revealed plaintext secret matches
//     any currently live upstream key on this channel.
func findStaleChannelAccounts(
	ctx context.Context,
	subDB *sql.DB,
	ch storage.Channel,
	upstreamKeys []connector.APIKey,
	accountRows []channelKeyAccountRow,
	matchedAccountIDs map[int64]bool,
) []channelKeyAccountRow {
	if subDB == nil || ch.ID == 0 || len(upstreamKeys) == 0 || len(accountRows) == 0 {
		return nil
	}
	unmatched := make([]channelKeyAccountRow, 0)
	unmatchedIDs := make([]int64, 0)
	for _, row := range accountRows {
		if row.Baseline.ID <= 0 || matchedAccountIDs[row.Baseline.ID] {
			continue
		}
		unmatched = append(unmatched, row)
		unmatchedIDs = append(unmatchedIDs, row.Baseline.ID)
	}
	if len(unmatchedIDs) == 0 {
		return nil
	}
	notesByID, err := loadChannelAccountNotes(ctx, subDB, unmatchedIDs)
	if err != nil {
		// Fail-closed: if we cannot read provenance notes, never flag accounts for deletion.
		return nil
	}
	return filterStaleChannelAccountsWithNotes(ch, upstreamKeys, unmatched, notesByID, time.Now())
}

func filterStaleChannelAccountsWithNotes(
	ch storage.Channel,
	upstreamKeys []connector.APIKey,
	unmatched []channelKeyAccountRow,
	notesByID map[int64]string,
	now time.Time,
) []channelKeyAccountRow {
	if ch.ID == 0 || len(upstreamKeys) == 0 || len(unmatched) == 0 {
		return nil
	}
	liveKeyIDs := make(map[int64]bool, len(upstreamKeys))
	liveSecrets := make(map[string]bool, len(upstreamKeys)*2)
	for _, k := range upstreamKeys {
		if k.ID > 0 {
			liveKeyIDs[k.ID] = true
			if cached, ok := getOHLaoRevealedAPIKeyEntry(ch.ID, k.ID, now); ok && strings.TrimSpace(cached.plain) != "" {
				liveSecrets[strings.TrimSpace(cached.plain)] = true
			}
		}
		if raw := normalizeChannelAPIKeySecret(ch.Type, k.Key); isPlaintextAPIKey(raw) {
			liveSecrets[raw] = true
		}
	}
	stale := make([]channelKeyAccountRow, 0)
	for _, row := range unmatched {
		ownerChannelID, ownerKeyID, ok := parseOPSChannelOwnership(notesByID[row.Baseline.ID])
		if !ok || ownerChannelID != ch.ID {
			continue
		}
		if ownerKeyID > 0 && liveKeyIDs[ownerKeyID] {
			// Upstream key ID still exists (e.g. masked in list response).
			continue
		}
		if secret := strings.TrimSpace(row.Baseline.APIKey); secret != "" && liveSecrets[secret] {
			continue
		}
		stale = append(stale, row)
	}
	return stale
}

func resolveLiveGroupNameForKey(
	k connector.APIKey,
	groupByID map[int64]connector.APIKeyGroup,
	groupByName map[string]connector.APIKeyGroup,
) string {
	if k.GroupID != nil && *k.GroupID > 0 {
		if g, ok := groupByID[*k.GroupID]; ok {
			return strings.TrimSpace(g.Name)
		}
		return ""
	}
	if name := channelKeyDisplayGroup(k); name != "" {
		if g, ok := groupByName[strings.ToLower(name)]; ok {
			return strings.TrimSpace(g.Name)
		}
	}
	return ""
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
// deduplicate keys sharing one upstream group, create keys for upstream
// groups that currently have no key, synchronize key/account display names,
// and delete strictly verified OPS-owned stale local Sub2API accounts.
// dry_run=true always previews the plan.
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
	case "dedupe", "cleanup_orphans", "fill_missing", "sync_key_names", "cleanup_deleted_accounts", "all":
	default:
		fail(c, http.StatusBadRequest, errors.New("action 必须为 dedupe / cleanup_orphans / fill_missing / sync_key_names / cleanup_deleted_accounts / all"))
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
		fail(c, http.StatusServiceUnavailable, errors.New("上游返回空分组列表，已中止维护操作以防止误判孤儿密钥"))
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
	var subDBRef *sql.DB
	var subDBErr error
	if openChannelKeysSubDB != nil {
		if subDB, dbErr := openChannelKeysSubDB(ctx); dbErr == nil {
			subDBRef = subDB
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
	needsSub2LinkCheck := action == "dedupe" || action == "cleanup_orphans" || action == "cleanup_deleted_accounts" || action == "all"
	if !in.DryRun && needsSub2LinkCheck && !subDBLoaded {
		msg := "无法读取 Sub2API 账号关联关系，已中止删除/去重以防止误删线上活跃密钥"
		if subDBErr != nil {
			msg += ": " + subDBErr.Error()
		}
		fail(c, http.StatusServiceUnavailable, errors.New(msg))
		return
	}
	if action == "cleanup_deleted_accounts" && len(upstreamKeys) == 0 {
		fail(c, http.StatusServiceUnavailable, errors.New("上游返回空密钥列表，已中止清理失效本地账号以防止误删"))
		return
	}

	keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
	for _, k := range upstreamKeys {
		indexAPIKeySecret(keyBySecret, k)
	}
	linkedByKeyID := make(map[int64][]channelKeyLinkedAccount)
	matchedAccountIDs := make(map[int64]bool)
	for _, row := range accountRows {
		matchedKey, ok, _ := matchUpstreamAPIKey(row.Baseline, upstreamKeys, keyBySecret)
		if !ok || matchedKey.ID <= 0 {
			continue
		}
		matchedAccountIDs[row.Baseline.ID] = true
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

	// 4) Rename plan: sync upstream key name + linked Sub2API account display name.
	type renamePlanItem struct {
		key        connector.APIKey
		targetName string
		keyDiff    bool
		accountIDs []int64
	}
	renamePlan := []renamePlanItem{}
	for _, k := range upstreamKeys {
		target := resolveLiveGroupNameForKey(k, groupByID, groupByName)
		if target == "" {
			continue
		}
		keyDiff := strings.TrimSpace(k.Name) != target
		accountIDs := []int64{}
		expectedName := channelGroupSyncAccountName(*ch, target)
		for _, acc := range linkedByKeyID[k.ID] {
			if strings.TrimSpace(acc.Name) != expectedName {
				accountIDs = append(accountIDs, acc.ID)
			}
		}
		if !keyDiff && len(accountIDs) == 0 {
			continue
		}
		renamePlan = append(renamePlan, renamePlanItem{
			key:        k,
			targetName: target,
			keyDiff:    keyDiff,
			accountIDs: accountIDs,
		})
		resp.RenameableKeys++
	}

	// 5) Strictly verified OPS-owned stale local Sub2API accounts.
	staleAccounts := findStaleChannelAccounts(ctx, subDBRef, *ch, upstreamKeys, accountRows, matchedAccountIDs)
	resp.StaleAccounts = len(staleAccounts)

	doCleanup := action == "cleanup_orphans" || action == "all"
	doDedupe := action == "dedupe" || action == "all"
	doFill := action == "fill_missing" || action == "all"
	doSyncNames := action == "sync_key_names" || action == "all"
	// Destructive hard-deletion of stale local Sub2API accounts must be triggered explicitly, never bundled into action="all".
	doCleanupAccounts := action == "cleanup_deleted_accounts"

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
		pushToSub2 := in.PushToSub2API && in.Sub2API != nil && len(in.Sub2API.GroupIDs) > 0
		var subPolicy storage.OHLaoChannelGroupSyncPolicy
		var subGroupIDs []int64
		if pushToSub2 {
			seenG := map[int64]bool{}
			for _, gid := range in.Sub2API.GroupIDs {
				if gid > 0 && !seenG[gid] {
					seenG[gid] = true
					subGroupIDs = append(subGroupIDs, gid)
				}
			}
			pushToSub2 = len(subGroupIDs) > 0
			subPolicy = defaultChannelGroupSyncPolicy(ch.ID)
			subPolicy.Platform = strings.TrimSpace(in.Sub2API.Platform)
			subPolicy.BaseURL = strings.TrimSpace(in.Sub2API.BaseURL)
			subPolicy.Priority = in.Sub2API.Priority
			if subPolicy.Priority < 0 {
				subPolicy.Priority = 0
			} else if subPolicy.Priority > 1000 {
				subPolicy.Priority = 1000
			}
			subPolicy.Concurrency = in.Sub2API.Concurrency
			if subPolicy.Concurrency <= 0 {
				subPolicy.Concurrency = 10
			} else if subPolicy.Concurrency > 200 {
				subPolicy.Concurrency = 200
			}
			subPolicy.ConfirmMixedChannelRisk = in.Sub2API.ConfirmMixedChannelRisk
		}
		for _, g := range missingGroups {
			name := strings.TrimSpace(g.Name)
			if name == "" && g.ID != nil {
				name = fmt.Sprintf("group-%d", *g.ID)
			}
			keyName := name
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
			if pushToSub2 {
				item.Reason = "补建上游密钥并直接推送到 Sub2API 指定销售组"
			}
			if in.DryRun {
				item.Status = "planned"
				resp.Items = append(resp.Items, item)
				continue
			}
			if pushToSub2 {
				plat := channelGroupSyncPlatform(subPolicy.Platform, g)
				base := channelGroupSyncBaseURL(subPolicy.BaseURL, ch.SiteURL, plat)
				subInput := channelKeySub2APIAccountInput{
					Name:                    channelGroupSyncAccountName(*ch, name),
					Platform:                plat,
					BaseURL:                 base,
					GroupIDs:                subGroupIDs,
					Priority:                subPolicy.Priority,
					Concurrency:             subPolicy.Concurrency,
					ConfirmMixedChannelRisk: subPolicy.ConfirmMixedChannelRisk,
				}
				if vErr := validateChannelKeySub2Input(&subInput); vErr != nil {
					item.Status = "failed"
					item.Reason = vErr.Error()
					resp.Failed++
					resp.Items = append(resp.Items, item)
					continue
				}
				syncItem := channelGroupSyncItem{}
				if pErr := provisionChannelGroupSyncItem(ctx, d, *ch, subPolicy, g, &subInput, keyName, &syncItem); pErr != nil {
					item.Status = "failed"
					item.Reason = pErr.Error()
					resp.Failed++
					resp.Items = append(resp.Items, item)
					continue
				}
				item.KeyID = syncItem.UpstreamKeyID
				if syncItem.Sub2APIAccountID > 0 {
					item.AccountIDs = []int64{syncItem.Sub2APIAccountID}
					resp.Provisioned++
				}
				item.Status = "created"
				resp.Created++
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

	if doSyncNames && len(renamePlan) > 0 {
		var adminClient sub2api.AccountAdminClient
		if !in.DryRun {
			var admErr error
			adminClient, _, admErr = resolveChannelKeysAdminClient(ctx, d)
			if admErr != nil {
				fail(c, http.StatusServiceUnavailable, fmt.Errorf("无法连接 Sub2API 同步账号名: %w", admErr))
				return
			}
		}
		for _, plan := range renamePlan {
			item := channelKeyMaintenanceItem{
				Action:     "sync_key_names",
				KeyID:      plan.key.ID,
				KeyName:    plan.key.Name,
				NewName:    plan.targetName,
				Group:      plan.targetName,
				AccountIDs: plan.accountIDs,
				Reason:     "将 Key 名称同步为当前上游分组名称，并同步本地账号显示名",
			}
			if in.DryRun {
				item.Status = "planned"
				resp.Items = append(resp.Items, item)
				continue
			}
			if plan.keyDiff {
				newName := plan.targetName
				if _, uErr := d.ChannelSvc.UpdateAPIKey(ctx, ch.ID, plan.key.ID, connector.APIKeyUpdateRequest{Name: &newName}); uErr != nil {
					item.Status = "failed"
					item.Reason = fmt.Sprintf("上游 Key 改名失败: %v", uErr)
					resp.Failed++
					resp.Items = append(resp.Items, item)
					continue
				}
				resp.Renamed++
			}
			localName := channelGroupSyncAccountName(*ch, plan.targetName)
			accountRenamed := 0
			failReason := ""
			for _, aid := range plan.accountIDs {
				if _, rErr := adminClient.RenameAccount(ctx, aid, localName); rErr != nil {
					if errors.Is(rErr, sub2api.ErrNotFound) {
						continue
					}
					failReason = fmt.Sprintf("本地账号 #%d 改名失败: %v", aid, rErr)
					break
				}
				accountRenamed++
			}
			resp.AccountsRenamed += accountRenamed
			if failReason != "" {
				item.Status = "failed"
				item.Reason = failReason
				resp.Failed++
			} else {
				item.Status = "renamed"
			}
			resp.Items = append(resp.Items, item)
		}
	}

	if doCleanupAccounts && len(staleAccounts) > 0 {
		var adminClient sub2api.AccountAdminClient
		if !in.DryRun {
			var admErr error
			adminClient, _, admErr = resolveChannelKeysAdminClient(ctx, d)
			if admErr != nil {
				fail(c, http.StatusServiceUnavailable, fmt.Errorf("无法连接 Sub2API 清理失效账号: %w", admErr))
				return
			}
		}
		for _, row := range staleAccounts {
			item := channelKeyMaintenanceItem{
				Action:     "cleanup_deleted_accounts",
				KeyName:    row.Baseline.Name,
				AccountIDs: []int64{row.Baseline.ID},
				Reason:     "该 OPS 归属账号对应的上游 Key 已不存在，从 Sub2API 删除失效账号",
			}
			if in.DryRun {
				item.Status = "planned"
				resp.Items = append(resp.Items, item)
				continue
			}
			if err := adminClient.DeleteAccount(ctx, row.Baseline.ID); err != nil && !errors.Is(err, sub2api.ErrNotFound) {
				item.Status = "failed"
				item.Reason = err.Error()
				resp.Failed++
				resp.Items = append(resp.Items, item)
				continue
			}
			item.Status = "deleted"
			resp.DeletedAccounts++
			resp.Items = append(resp.Items, item)
		}
	}

	if !in.DryRun {
		invalidateChannelAPIKeysCache(ch.ID)
		invalidateChannelRelatedCaches(ctx, d, ch.ID)
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}
