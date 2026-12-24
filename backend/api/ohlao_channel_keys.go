package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

var (
	openChannelKeysSubDB          = openSub2DB
	resolveChannelKeysAdminClient = defaultChannelKeysAdminClient
)

type channelKeySub2APIGroupItem struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

type channelKeyLinkedAccount struct {
	ID             int64                        `json:"id"`
	Name           string                       `json:"name"`
	Platform       string                       `json:"platform"`
	BaseURL        string                       `json:"base_url"`
	Status         string                       `json:"status"`
	Schedulable    bool                         `json:"schedulable"`
	ProxyID        *int64                       `json:"proxy_id,omitempty"`
	Concurrency    int                          `json:"concurrency"`
	Priority       int                          `json:"priority"`
	RateMultiplier *float64                     `json:"rate_multiplier,omitempty"`
	MatchSource    string                       `json:"match_source"`
	Groups         []channelKeySub2APIGroupItem `json:"groups"`
}

type channelKeyUpstreamGroupItem struct {
	ID               *int64  `json:"id,omitempty"`
	Name             string  `json:"name"`
	Description      string  `json:"description,omitempty"`
	Ratio            float64 `json:"ratio"`
	RateVerified     bool    `json:"rate_verified"`
	MaxRatio         float64 `json:"max_ratio"`
	InferredPlatform string  `json:"inferred_platform"`
	KeyCount         int     `json:"key_count"`
	Covered          bool    `json:"covered"`
}

type channelKeyWorkspaceItem struct {
	newAPIKeyLink
	connector.APIKey
	KeyMaskedView       string                    `json:"key_masked_view"`
	LinkedAccounts      []channelKeyLinkedAccount `json:"linked_accounts"`
	SyncedToSub2        bool                      `json:"synced_to_sub2api"`
	DualGatewayShared   bool                      `json:"dual_gateway_shared,omitempty"`
	UpstreamGroupStatus string                    `json:"upstream_group_status,omitempty"`
	CoverageFlag        string                    `json:"coverage_flag,omitempty"`
}

type channelKeyPlatformDefault struct {
	Platform    string `json:"platform"`
	BaseURL     string `json:"base_url"`
	ProxyID     *int64 `json:"proxy_id,omitempty"`
	Concurrency int    `json:"concurrency"`
	Priority    int    `json:"priority"`
}

type channelKeyWorkspaceResponse struct {
	Channel                   storage.Channel               `json:"channel"`
	SyncedAt                  *time.Time                    `json:"synced_at,omitempty"`
	RateSyncError             string                        `json:"rate_sync_error,omitempty"`
	Sub2APIConnected          bool                          `json:"sub2api_connected"`
	Sub2APIError              string                        `json:"sub2api_error,omitempty"`
	CanWrite                  bool                          `json:"can_write"`
	WriteDisabledReason       string                        `json:"write_disabled_reason,omitempty"`
	UpstreamGroups            []channelKeyUpstreamGroupItem `json:"upstream_groups"`
	Items                     []channelKeyWorkspaceItem     `json:"items"`
	Sub2APIGroups             []ohlaoSchedulerGroup         `json:"sub2api_groups"`
	PlatformDefaults          []channelKeyPlatformDefault   `json:"platform_defaults"`
	NewAPIConnected           bool                          `json:"newapi_connected,omitempty"`
	NewAPIError               string                        `json:"newapi_error,omitempty"`
	NewAPISourceMode          string                        `json:"newapi_source_mode,omitempty"`
	NewAPIKeyReadBlocked      bool                          `json:"newapi_key_read_blocked,omitempty"`
	NewAPIKeyReadHint         string                        `json:"newapi_key_read_hint,omitempty"`
	NewAPICanWrite            bool                          `json:"newapi_can_write,omitempty"`
	NewAPIWriteDisabledReason string                        `json:"newapi_write_disabled_reason,omitempty"`
	NewAPIChannels            []newAPIChannelOption         `json:"newapi_channels,omitempty"`
	NewAPIGroups              []string                      `json:"newapi_groups,omitempty"`
	Summary                   channelKeyWorkspaceSummary    `json:"summary"`
}

type channelKeyWorkspaceSummary struct {
	TotalKeys          int `json:"total_keys"`
	SyncedKeys         int `json:"synced_keys"`
	UnsyncedKeys       int `json:"unsynced_keys"`
	UpstreamGroupCount int `json:"upstream_group_count"`
	MissingGroupCount  int `json:"missing_group_count"`
	OrphanGroupKeys    int `json:"orphan_group_keys"`
	UngroupedKeyCount  int `json:"ungrouped_key_count"`
	DuplicateGroupKeys int `json:"duplicate_group_keys"`
	RenameableKeys     int `json:"renameable_keys"`
	StaleAccounts      int `json:"stale_accounts"`
	DualSharedKeys     int `json:"dual_shared_keys,omitempty"`
}

type channelKeySub2APIAccountInput struct {
	Name                    string   `json:"name"`
	Platform                string   `json:"platform"`
	BaseURL                 string   `json:"base_url"`
	GroupIDs                []int64  `json:"group_ids"`
	ProxyID                 *int64   `json:"proxy_id"`
	Concurrency             int      `json:"concurrency"`
	Priority                int      `json:"priority"`
	RateMultiplier          *float64 `json:"rate_multiplier"`
	Notes                   string   `json:"notes"`
	ConfirmMixedChannelRisk bool     `json:"confirm_mixed_channel_risk"`
}

type channelKeyProvisionInput struct {
	channelAPIKeyCreateInput
	SyncToSub2API bool                           `json:"sync_to_sub2api"`
	Sub2API       *channelKeySub2APIAccountInput `json:"sub2api"`
}

type channelKeyProvisionResponse struct {
	UpstreamKey          *connector.APIKey     `json:"upstream_key"`
	Sub2APIAccount       *sub2api.AdminAccount `json:"sub2api_account,omitempty"`
	Partial              bool                  `json:"partial"`
	SyncError            string                `json:"sync_error,omitempty"`
	MixedChannelConflict bool                  `json:"mixed_channel_conflict,omitempty"`
}

type channelKeySyncToSub2APIInput struct {
	Name                    string   `json:"name"`
	Platform                string   `json:"platform"`
	BaseURL                 string   `json:"base_url"`
	GroupIDs                []int64  `json:"group_ids"`
	ProxyID                 *int64   `json:"proxy_id"`
	Concurrency             int      `json:"concurrency"`
	Priority                int      `json:"priority"`
	RateMultiplier          *float64 `json:"rate_multiplier"`
	Notes                   string   `json:"notes"`
	ConfirmMixedChannelRisk bool     `json:"confirm_mixed_channel_risk"`
}

type channelKeyUpdateGroupsInput struct {
	GroupIDs                []int64 `json:"group_ids"`
	ConfirmMixedChannelRisk bool    `json:"confirm_mixed_channel_risk"`
}

type channelKeyDeleteInput struct {
	Sub2APIAction string  `json:"sub2api_action"`
	AccountIDs    []int64 `json:"account_ids"`
}

type channelKeyAccountRow struct {
	Baseline       ohlaoAccountKeyBaseline
	ProxyID        *int64
	Concurrency    int
	Priority       int
	RateMultiplier *float64
}

func defaultChannelKeysAdminClient(ctx context.Context, d *Deps) (sub2api.AccountAdminClient, string, error) {
	if openChannelKeysSubDB == nil {
		return nil, "", errors.New("Sub2API 数据库未配置")
	}
	subDB, err := openChannelKeysSubDB(ctx)
	if err != nil {
		return nil, "", err
	}
	configPath := ""
	if d != nil && d.Runtime != nil {
		configPath = d.Runtime.ConfigPath()
	}
	baseURL, adminKey, err := loadSub2APIAdminTestConfig(ctx, subDB, configPath)
	if err != nil {
		return nil, "", err
	}
	return sub2api.NewAccountAdminClient(baseURL, adminKey, nil), baseURL, nil
}

func getChannelKeysWorkspace(c *gin.Context, d *Deps) {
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

	ctx := c.Request.Context()
	var syncedAt *time.Time
	var rateSyncErr string
	if c.Query("sync_rates") == "1" && d.Monitor != nil {
		if rErr := d.Monitor.RefreshRates(ctx, ch); rErr != nil {
			rateSyncErr = rErr.Error()
		} else {
			now := time.Now()
			syncedAt = &now
		}
	}

	upstreamGroupsRaw, gErr := d.ChannelSvc.ListAPIKeyGroups(ctx, id)
	if gErr != nil {
		fail(c, http.StatusBadRequest, gErr)
		return
	}
	upstreamKeys, kErr := listAllChannelAPIKeys(ctx, d, id)
	if kErr != nil {
		fail(c, http.StatusBadRequest, kErr)
		return
	}

	var snapshots []storage.RateSnapshot
	if d.Rates != nil {
		snapshots, _ = d.Rates.ListByChannel(id)
	}
	snapshotByName := make(map[string]storage.RateSnapshot, len(snapshots))
	for _, snap := range snapshots {
		name := strings.TrimSpace(snap.ModelName)
		if name == "" {
			continue
		}
		snapshotByName[name] = snap
		snapshotByName[strings.ToLower(name)] = snap
	}

	groupByID := make(map[int64]connector.APIKeyGroup, len(upstreamGroupsRaw))
	groupByName := make(map[string]connector.APIKeyGroup, len(upstreamGroupsRaw)*2)
	upstreamGroups := make([]channelKeyUpstreamGroupItem, 0, len(upstreamGroupsRaw))
	for _, g := range upstreamGroupsRaw {
		ratio := g.Ratio
		desc := strings.TrimSpace(g.Description)
		if ratio <= 0 || desc == "" {
			if snap, ok := lookupSnapshotRate(snapshotByName, g.Name); ok {
				if ratio <= 0 && snap.Ratio > 0 {
					ratio = snap.Ratio
				}
				if desc == "" && strings.TrimSpace(snap.Description) != "" {
					desc = strings.TrimSpace(snap.Description)
				}
			}
		}
		enriched := g
		enriched.Ratio = ratio
		enriched.Description = desc
		if g.ID != nil && *g.ID > 0 {
			groupByID[*g.ID] = enriched
		}
		trimmedName := strings.TrimSpace(g.Name)
		if trimmedName != "" {
			groupByName[trimmedName] = enriched
			groupByName[strings.ToLower(trimmedName)] = enriched
		}
		upstreamGroups = append(upstreamGroups, channelKeyUpstreamGroupItem{
			ID:               g.ID,
			Name:             g.Name,
			Description:      desc,
			Ratio:            ratio,
			RateVerified:     g.RateVerified,
			MaxRatio:         g.MaxRatio,
			InferredPlatform: inferPlatformFromUpstreamGroup(g.Name, desc),
		})
	}
	sort.Slice(upstreamGroups, func(i, j int) bool {
		return strings.ToLower(upstreamGroups[i].Name) < strings.ToLower(upstreamGroups[j].Name)
	})

	subConnected := false
	subErrMsg := ""
	subGroups := []ohlaoSchedulerGroup{}
	accountRows := []channelKeyAccountRow{}
	var subDBRef *sql.DB
	if target := c.GetHeader("X-OPS-Instance"); openChannelKeysSubDB != nil && (target == "" || target == "main") {
		subDB, dbErr := openChannelKeysSubDB(ctx)
		if dbErr != nil {
			subErrMsg = dbErr.Error()
		} else {
			subDBRef = subDB
			subConnected = true
			if loadedGroups, lErr := loadOHLaoSchedulerGroups(ctx, subDB); lErr == nil {
				subGroups = loadedGroups
			} else {
				subErrMsg = lErr.Error()
			}
			if loadedAccounts, aErr := loadChannelKeyAccountRows(ctx, subDB); aErr == nil {
				accountRows = loadedAccounts
			} else if subErrMsg == "" {
				subErrMsg = aErr.Error()
			}
		}
	}

	canWrite := false
	writeDisabledReason := ""
	if requestOwner(c) != "main" {
		writeDisabledReason = "请在智能调控中按本站销售组接入渠道"
	} else if sub2api.WriteDisabled() {
		writeDisabledReason = "已开启 SUB2API_SCHEDULER_WRITE_DISABLED 只读保护，仅允许查看"
	} else if !subConnected {
		writeDisabledReason = "主站 Sub2API 数据库未连接"
	} else if _, _, adminErr := resolveChannelKeysAdminClient(ctx, d); adminErr != nil {
		writeDisabledReason = adminErr.Error()
	} else {
		canWrite = true
	}

	subGroupMeta := make(map[int64]ohlaoSchedulerGroup, len(subGroups))
	for _, g := range subGroups {
		subGroupMeta[g.ID] = g
	}

	// Build exact & masked index per upstream key -> matched Sub2API accounts.
	keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
	for _, k := range upstreamKeys {
		indexAPIKeySecret(keyBySecret, k)
	}
	linkedByKeyID := make(map[int64][]channelKeyLinkedAccount)
	matchedAccountIDs := make(map[int64]bool)
	for _, row := range accountRows {
		matchedKey, ok, matchSource := matchUpstreamAPIKey(row.Baseline, upstreamKeys, keyBySecret)
		if !ok || matchedKey.ID <= 0 {
			continue
		}
		matchedAccountIDs[row.Baseline.ID] = true
		linkedByKeyID[matchedKey.ID] = append(linkedByKeyID[matchedKey.ID], toChannelKeyLinkedAccount(row, matchSource, subGroupMeta))
	}

	links, linkErr := newAPIKeyLinks(ctx, d)
	if linkErr != nil {
		fail(c, 500, linkErr)
		return
	}
	newAPIMeta := enrichNewAPIWorkspaceLinks(ctx, d, requestOwner(c), *ch, upstreamKeys, keyBySecret, links)
	items := make([]channelKeyWorkspaceItem, 0, len(upstreamKeys))
	syncedCount := 0
	orphanGroupKeys := 0
	ungroupedKeys := 0
	groupKeyCounts := map[string]int{}
	groupKeyCountsByID := map[int64]int{}
	normalizeGroupName := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	renameableKeys := 0
	dualSharedKeys := 0
	for _, rawKey := range upstreamKeys {
		k := rawKey
		if targetName := resolveLiveGroupNameForKey(k, groupByID, groupByName); targetName != "" {
			keyDiff := strings.TrimSpace(k.Name) != targetName
			accDiff := false
			expectedName := channelGroupSyncAccountName(*ch, targetName)
			for _, acc := range linkedByKeyID[k.ID] {
				if strings.TrimSpace(acc.Name) != expectedName {
					accDiff = true
					break
				}
			}
			if keyDiff || accDiff {
				renameableKeys++
			}
		}
		enrichChannelAPIKeyRate(&k, groupByID, groupByName, snapshotByName)
		maskedView := maskChannelAPIKeyForDisplay(k)
		k.KeyMasked = maskedView
		if isPlaintextAPIKey(k.Key) {
			// Workspace list response must never return bulk plaintext keys.
			k.Key = maskedView
		}
		linked := linkedByKeyID[k.ID]
		if linked == nil {
			linked = []channelKeyLinkedAccount{}
		}
		sort.Slice(linked, func(i, j int) bool { return linked[i].ID < linked[j].ID })
		link := links[upstreamKeyRef{id, k.ID}]
		if len(linked) > 0 || len(link.Channels) > 0 {
			syncedCount++
		}
		upGroupName := strings.TrimSpace(k.GroupName)
		if upGroupName == "" {
			upGroupName = strings.TrimSpace(k.Group)
		}
		groupStatus := "exists"
		coverageFlag := "ok"
		if upGroupName == "" && (k.GroupID == nil || *k.GroupID <= 0) {
			groupStatus = "ungrouped"
			coverageFlag = "ungrouped_key"
			ungroupedKeys++
		} else {
			matchedGroup := false
			if k.GroupID != nil && *k.GroupID > 0 {
				if _, ok := groupByID[*k.GroupID]; ok {
					matchedGroup = true
				}
			}
			if !matchedGroup && upGroupName != "" {
				if _, ok := groupByName[normalizeGroupName(upGroupName)]; ok {
					matchedGroup = true
				}
			}
			if upGroupName != "" {
				groupKeyCounts[normalizeGroupName(upGroupName)]++
			}
			if k.GroupID != nil && *k.GroupID > 0 {
				groupKeyCountsByID[*k.GroupID]++
			}
			if !matchedGroup {
				groupStatus = "removed"
				coverageFlag = "orphan_group_key"
				orphanGroupKeys++
			}
		}
		hasNewAPIBinding := len(link.Channels) > 0 || len(link.LinkedChannels) > 0
		dualShared := len(linked) > 0 && hasNewAPIBinding
		if dualShared {
			dualSharedKeys++
		}
		items = append(items, channelKeyWorkspaceItem{
			newAPIKeyLink:       link,
			APIKey:              k,
			KeyMaskedView:       maskedView,
			LinkedAccounts:      linked,
			SyncedToSub2:        len(linked) > 0,
			DualGatewayShared:   dualShared,
			UpstreamGroupStatus: groupStatus,
			CoverageFlag:        coverageFlag,
		})
	}
	missingGroupCount := 0
	for i := range upstreamGroups {
		name := normalizeGroupName(upstreamGroups[i].Name)
		cnt := groupKeyCounts[name]
		if upstreamGroups[i].ID != nil && *upstreamGroups[i].ID > 0 && groupKeyCountsByID[*upstreamGroups[i].ID] > cnt {
			cnt = groupKeyCountsByID[*upstreamGroups[i].ID]
		}
		upstreamGroups[i].KeyCount = cnt
		upstreamGroups[i].Covered = cnt > 0
		if cnt == 0 {
			missingGroupCount++
		}
	}

	duplicateGroupKeys := 0
	seenGroupKeys := map[string]bool{}
	for _, item := range items {
		// Orphan/ungrouped keys are tracked by their own counters; do not also
		// count two orphan keys from the same deleted group as live duplicates.
		if item.UpstreamGroupStatus == "removed" || item.UpstreamGroupStatus == "ungrouped" {
			continue
		}
		groupKey := channelKeyGroupIdentity(item.APIKey)
		if groupKey == "" {
			continue
		}
		if seenGroupKeys[groupKey] {
			duplicateGroupKeys++
			continue
		}
		seenGroupKeys[groupKey] = true
	}

	staleAccounts := findStaleChannelAccounts(ctx, subDBRef, *ch, upstreamKeys, accountRows, matchedAccountIDs)

	platformDefaults := buildChannelKeyPlatformDefaults(*ch, accountRows, matchedAccountIDs)
	safeChannel := *ch
	safeChannel.PasswordCipher = ""

	c.JSON(http.StatusOK, gin.H{"data": channelKeyWorkspaceResponse{
		Channel:                   safeChannel,
		SyncedAt:                  syncedAt,
		RateSyncError:             rateSyncErr,
		Sub2APIConnected:          subConnected,
		Sub2APIError:              subErrMsg,
		CanWrite:                  canWrite,
		WriteDisabledReason:       writeDisabledReason,
		UpstreamGroups:            upstreamGroups,
		Items:                     items,
		Sub2APIGroups:             subGroups,
		PlatformDefaults:          platformDefaults,
		NewAPIConnected:           newAPIMeta.Connected,
		NewAPIError:               newAPIMeta.Error,
		NewAPISourceMode:          newAPIMeta.SourceMode,
		NewAPIKeyReadBlocked:      newAPIMeta.KeyReadBlocked,
		NewAPIKeyReadHint:         newAPIMeta.KeyReadHint,
		NewAPICanWrite:            newAPIMeta.CanWrite,
		NewAPIWriteDisabledReason: newAPIMeta.WriteDisabledReason,
		NewAPIChannels:            newAPIMeta.Channels,
		NewAPIGroups:              newAPIMeta.Groups,
		Summary: channelKeyWorkspaceSummary{
			TotalKeys:          len(items),
			SyncedKeys:         syncedCount,
			UnsyncedKeys:       len(items) - syncedCount,
			UpstreamGroupCount: len(upstreamGroups),
			MissingGroupCount:  missingGroupCount,
			OrphanGroupKeys:    orphanGroupKeys,
			UngroupedKeyCount:  ungroupedKeys,
			DuplicateGroupKeys: duplicateGroupKeys,
			RenameableKeys:     renameableKeys,
			StaleAccounts:      len(staleAccounts),
			DualSharedKeys:     dualSharedKeys,
		},
	}})
}

func syncChannelKeyRates(c *gin.Context, d *Deps) {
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
	ctx := c.Request.Context()
	if d.Monitor != nil {
		if rErr := d.Monitor.RefreshRates(ctx, ch); rErr != nil {
			fail(c, http.StatusBadRequest, rErr)
			return
		}
		invalidateChannelRelatedCaches(ctx, d, id)
	}
	groupsRaw, err := d.ChannelSvc.ListAPIKeyGroups(ctx, id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var snapshots []storage.RateSnapshot
	if d.Rates != nil {
		snapshots, _ = d.Rates.ListByChannel(id)
	}
	snapshotByName := make(map[string]storage.RateSnapshot, len(snapshots)*2)
	for _, snap := range snapshots {
		name := strings.TrimSpace(snap.ModelName)
		if name == "" {
			continue
		}
		snapshotByName[name] = snap
		snapshotByName[strings.ToLower(name)] = snap
	}
	out := make([]channelKeyUpstreamGroupItem, 0, len(groupsRaw))
	for _, g := range groupsRaw {
		ratio := g.Ratio
		desc := strings.TrimSpace(g.Description)
		if snap, ok := lookupSnapshotRate(snapshotByName, g.Name); ok {
			if ratio <= 0 && snap.Ratio > 0 {
				ratio = snap.Ratio
			}
			if desc == "" && strings.TrimSpace(snap.Description) != "" {
				desc = strings.TrimSpace(snap.Description)
			}
		}
		out = append(out, channelKeyUpstreamGroupItem{
			ID:               g.ID,
			Name:             g.Name,
			Description:      desc,
			Ratio:            ratio,
			RateVerified:     g.RateVerified,
			MaxRatio:         g.MaxRatio,
			InferredPlatform: inferPlatformFromUpstreamGroup(g.Name, desc),
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"synced_at":       time.Now(),
			"upstream_groups": out,
		},
	})
}

func provisionChannelKeyToSub2API(c *gin.Context, d *Deps) {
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

	var in channelKeyProvisionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(c, http.StatusBadRequest, errors.New("密钥名称不能为空"))
		return
	}

	ctx := c.Request.Context()
	var adminClient sub2api.AccountAdminClient
	if in.SyncToSub2API {
		if !allowSub2Target(c, d) {
			return
		}
		if rejectIfSub2WriteDisabled(c) {
			return
		}
		if err := validateChannelKeySub2Input(in.Sub2API); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		adminClient, _, err = resolveChannelKeysAdminClient(ctx, d)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}

	defer invalidateChannelAPIKeysCache(id)
	created, err := d.ChannelSvc.CreateAPIKey(ctx, id, connector.APIKeyCreateRequest(in.channelAPIKeyCreateInput))
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if created == nil {
		fail(c, http.StatusBadGateway, errors.New("上游未返回新建密钥信息"))
		return
	}

	// NewAPI create endpoint does not return ID or plaintext key; locate it and reveal it.
	plainKey := normalizeChannelAPIKeySecret(ch.Type, created.Key)
	if created.ID <= 0 || !isPlaintextAPIKey(plainKey) {
		resolved, rErr := resolveNewUpstreamKeyAfterCreate(ctx, d, id, in.Name, in.Group, in.GroupID, created.ID)
		if rErr == nil && resolved != nil {
			if resolved.ID > 0 {
				created.ID = resolved.ID
			}
			if strings.TrimSpace(resolved.Key) != "" {
				plainKey = normalizeChannelAPIKeySecret(ch.Type, resolved.Key)
			}
			if strings.TrimSpace(created.Group) == "" {
				created.Group = resolved.Group
			}
			if strings.TrimSpace(created.GroupName) == "" {
				created.GroupName = resolved.GroupName
			}
			if created.GroupID == nil {
				created.GroupID = resolved.GroupID
			}
		}
	}
	if created.ID > 0 && !isPlaintextAPIKey(plainKey) {
		if revealed, rErr := d.ChannelSvc.RevealAPIKey(ctx, id, created.ID); rErr == nil {
			plainKey = normalizeChannelAPIKeySecret(ch.Type, revealed)
		}
	}
	if created.ID > 0 && isPlaintextAPIKey(plainKey) {
		setOHLaoRevealedAPIKeyEntry(id, created.ID, ohlaoRevealedAPIKeyEntry{
			plain:     plainKey,
			expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
		}, time.Now())
	}

	maskedView := maskChannelAPIKeyForDisplay(connector.APIKey{
		Key:       plainKey,
		KeyMasked: created.KeyMasked,
		KeyPrefix: created.KeyPrefix,
	})
	respKey := *created
	respKey.KeyMasked = maskedView
	if isPlaintextAPIKey(plainKey) {
		respKey.Key = maskedView
	}

	if !in.SyncToSub2API {
		invalidateChannelRelatedCaches(ctx, d, id)
		c.JSON(http.StatusOK, gin.H{"data": channelKeyProvisionResponse{
			UpstreamKey: &respKey,
			Partial:     false,
		}})
		return
	}

	if !isPlaintextAPIKey(plainKey) {
		invalidateChannelRelatedCaches(ctx, d, id)
		c.JSON(http.StatusOK, gin.H{"data": channelKeyProvisionResponse{
			UpstreamKey: &respKey,
			Partial:     true,
			SyncError:   "上游密钥已创建，但未能读取完整明文密钥，无法自动同步到 Sub2API，请检查密钥明文权限或稍后重试",
		}})
		return
	}

	groupLabel := strings.TrimSpace(respKey.GroupName)
	if groupLabel == "" {
		groupLabel = strings.TrimSpace(respKey.Group)
	}
	if groupLabel == "" {
		groupLabel = strings.TrimSpace(in.Group)
	}
	if in.Sub2API.RateMultiplier == nil {
		if eff := resolveEffectiveRatioForUpstreamGroup(d, *ch, groupLabel); eff != nil {
			in.Sub2API.RateMultiplier = eff
		}
	}
	req := buildSub2APICreateAccountRequest(*ch, created.ID, groupLabel, respKey.Name, plainKey, in.Sub2API)
	idemKey := fmt.Sprintf("ohlao-ops-provision-%d-%d", id, created.ID)
	account, sErr := adminClient.CreateAccount(ctx, req, idemKey)
	if sErr != nil {
		invalidateChannelRelatedCaches(ctx, d, id)
		var conflict *sub2api.MixedChannelConflictError
		isConflict := errors.As(sErr, &conflict)
		c.JSON(http.StatusOK, gin.H{"data": channelKeyProvisionResponse{
			UpstreamKey:          &respKey,
			Partial:              true,
			SyncError:            sErr.Error(),
			MixedChannelConflict: isConflict,
		}})
		return
	}
	if account != nil && account.ID > 0 {
		baseURL := strings.TrimSpace(in.Sub2API.BaseURL)
		if baseURL == "" {
			baseURL = strings.TrimSpace(ch.SiteURL)
		}
		_ = probeAndFillNewAccountModelMapping(ctx, account.ID, req.Platform, baseURL, plainKey)
	}

	invalidateChannelRelatedCaches(ctx, d, id)
	c.JSON(http.StatusOK, gin.H{"data": channelKeyProvisionResponse{
		UpstreamKey:    &respKey,
		Sub2APIAccount: account,
		Partial:        false,
	}})
}

func syncExistingChannelKeyToSub2API(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil || keyID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("密钥 ID 无效"))
		return
	}
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("channel service unavailable"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in channelKeySyncToSub2APIInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	subInput := &channelKeySub2APIAccountInput{
		Name:                    in.Name,
		Platform:                in.Platform,
		BaseURL:                 in.BaseURL,
		GroupIDs:                in.GroupIDs,
		ProxyID:                 in.ProxyID,
		Concurrency:             in.Concurrency,
		Priority:                in.Priority,
		RateMultiplier:          in.RateMultiplier,
		Notes:                   in.Notes,
		ConfirmMixedChannelRisk: in.ConfirmMixedChannelRisk,
	}
	if err := validateChannelKeySub2Input(subInput); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	ctx := c.Request.Context()
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	// Obtain plaintext upstream secret cleanly (cache/reveal/list fallback).
	var targetMeta *connector.APIKey
	if allKeys, lErr := listAllChannelAPIKeys(ctx, d, id); lErr == nil {
		for i := range allKeys {
			if allKeys[i].ID == keyID {
				copyKey := allKeys[i]
				targetMeta = &copyKey
				break
			}
		}
	}
	plainKey := ""
	if targetMeta != nil {
		plainKey = normalizeChannelAPIKeySecret(ch.Type, targetMeta.Key)
	}
	if !isPlaintextAPIKey(plainKey) {
		revealed, rErr := d.ChannelSvc.RevealAPIKey(ctx, id, keyID)
		if rErr != nil {
			fail(c, http.StatusBadRequest, fmt.Errorf("无法读取上游完整密钥: %w", rErr))
			return
		}
		plainKey = normalizeChannelAPIKeySecret(ch.Type, revealed)
	}
	if !isPlaintextAPIKey(plainKey) {
		fail(c, http.StatusBadRequest, errors.New("上游未返回可用明文密钥，无法发送到 Sub2API"))
		return
	}
	setOHLaoRevealedAPIKeyEntry(id, keyID, ohlaoRevealedAPIKeyEntry{
		plain:     plainKey,
		expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
	}, time.Now())

	// Guard against duplicate key import.
	if openChannelKeysSubDB != nil {
		if subDB, dbErr := openChannelKeysSubDB(ctx); dbErr == nil {
			if rows, rErr := loadChannelKeyAccountRows(ctx, subDB); rErr == nil {
				for _, row := range rows {
					if normalizeChannelAPIKeySecret(ch.Type, row.Baseline.APIKey) == plainKey || strings.TrimSpace(row.Baseline.APIKey) == plainKey {
						c.JSON(http.StatusConflict, gin.H{
							"error":               fmt.Sprintf("该密钥已同步至我方 Sub2API 账号 #%d（%s），请勿重复添加", row.Baseline.ID, row.Baseline.Name),
							"existing_account_id": row.Baseline.ID,
						})
						return
					}
				}
			}
		}
	}

	groupLabel := ""
	keyName := ""
	if targetMeta != nil {
		keyName = strings.TrimSpace(targetMeta.Name)
		groupLabel = strings.TrimSpace(targetMeta.GroupName)
		if groupLabel == "" {
			groupLabel = strings.TrimSpace(targetMeta.Group)
		}
	}
	if subInput.RateMultiplier == nil {
		if eff := resolveEffectiveRatioForUpstreamGroup(d, *ch, groupLabel); eff != nil {
			subInput.RateMultiplier = eff
		}
	}
	req := buildSub2APICreateAccountRequest(*ch, keyID, groupLabel, keyName, plainKey, subInput)
	idemKey := fmt.Sprintf("ohlao-ops-sync-%d-%d", id, keyID)
	account, sErr := adminClient.CreateAccount(ctx, req, idemKey)
	if sErr != nil {
		var conflict *sub2api.MixedChannelConflictError
		if errors.As(sErr, &conflict) {
			c.JSON(http.StatusConflict, gin.H{
				"error":                  conflict.Error(),
				"mixed_channel_conflict": true,
			})
			return
		}
		fail(c, http.StatusBadRequest, sErr)
		return
	}
	if account != nil && account.ID > 0 {
		baseURL := strings.TrimSpace(subInput.BaseURL)
		if baseURL == "" {
			baseURL = strings.TrimSpace(ch.SiteURL)
		}
		_ = probeAndFillNewAccountModelMapping(ctx, account.ID, req.Platform, baseURL, plainKey)
	}

	invalidateChannelRelatedCaches(ctx, d, id)
	c.JSON(http.StatusOK, gin.H{"data": account})
}

func updateChannelKeySub2APIAccountGroups(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	channelID, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	accountID, err := int64Param(c, "account_id")
	if err != nil || accountID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("账号 ID 无效"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	var in channelKeyUpdateGroupsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	account, err := adminClient.UpdateAccountGroups(ctx, accountID, in.GroupIDs, in.ConfirmMixedChannelRisk)
	if err != nil {
		var conflict *sub2api.MixedChannelConflictError
		if errors.As(err, &conflict) {
			c.JSON(http.StatusConflict, gin.H{
				"error":                  conflict.Error(),
				"mixed_channel_conflict": true,
			})
			return
		}
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(ctx, d, channelID)
	c.JSON(http.StatusOK, gin.H{"data": account})
}

func deleteChannelKeyWithSub2APISync(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil || keyID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("密钥 ID 无效"))
		return
	}
	if d == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("channel service unavailable"))
		return
	}
	var in channelKeyDeleteInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	action := strings.TrimSpace(in.Sub2APIAction)
	if action == "" {
		action = "none"
	}
	if action != "none" && action != "disable_and_unbind" && action != "delete_account" {
		fail(c, http.StatusBadRequest, errors.New("不支持的联动动作"))
		return
	}

	ctx := c.Request.Context()
	uniqueAccountIDs := make([]int64, 0, len(in.AccountIDs))
	seenAccount := map[int64]bool{}
	for _, aid := range in.AccountIDs {
		if aid > 0 && !seenAccount[aid] {
			seenAccount[aid] = true
			uniqueAccountIDs = append(uniqueAccountIDs, aid)
		}
	}

	if action != "none" && len(uniqueAccountIDs) > 0 {
		if !allowSub2Target(c, d) {
			return
		}
		if rejectIfSub2WriteDisabled(c) {
			return
		}
		adminClient, _, admErr := resolveChannelKeysAdminClient(ctx, d)
		if admErr != nil {
			fail(c, http.StatusBadRequest, admErr)
			return
		}
		emptyGroups := []int64{}
		for _, accountID := range uniqueAccountIDs {
			switch action {
			case "disable_and_unbind":
				if _, uErr := adminClient.SetAccountStatus(ctx, accountID, "inactive", &emptyGroups); uErr != nil && !errors.Is(uErr, sub2api.ErrNotFound) {
					fail(c, http.StatusBadRequest, fmt.Errorf("停用 Sub2API 账号 #%d 失败: %w", accountID, uErr))
					return
				}
			case "delete_account":
				if dErr := adminClient.DeleteAccount(ctx, accountID); dErr != nil && !errors.Is(dErr, sub2api.ErrNotFound) {
					fail(c, http.StatusBadRequest, fmt.Errorf("删除 Sub2API 账号 #%d 失败: %w", accountID, dErr))
					return
				}
			}
		}
	}

	if err := d.ChannelSvc.DeleteAPIKey(ctx, id, keyID); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelAPIKeysCache(id)
	deleteOHLaoRevealedAPIKeyEntry(id, keyID)
	invalidateChannelRelatedCaches(ctx, d, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func deleteOHLaoRevealedAPIKeyEntry(channelID uint, keyID int64) {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	delete(ohlaoRevealedAPIKeyCache.entries, ohlaoChannelKeyID{channelID: channelID, keyID: keyID})
	ohlaoRevealedAPIKeyCache.mu.Unlock()
}

func resolveNewUpstreamKeyAfterCreate(ctx context.Context, d *Deps, channelID uint, name, group string, groupID *int64, existingID int64) (*connector.APIKey, error) {
	page, err := d.ChannelSvc.ListAPIKeys(ctx, channelID, connector.APIKeyQuery{
		Page:     1,
		PageSize: 50,
		Search:   name,
	})
	if err != nil || page == nil || len(page.Items) == 0 {
		return nil, err
	}
	var best *connector.APIKey
	for i := range page.Items {
		item := page.Items[i]
		if existingID > 0 && item.ID == existingID {
			copyItem := item
			return &copyItem, nil
		}
		if !strings.EqualFold(strings.TrimSpace(item.Name), strings.TrimSpace(name)) {
			continue
		}
		if groupID != nil && *groupID > 0 && item.GroupID != nil && *item.GroupID != *groupID {
			continue
		}
		if strings.TrimSpace(group) != "" {
			itemGroup := strings.TrimSpace(item.Group)
			if itemGroup == "" {
				itemGroup = strings.TrimSpace(item.GroupName)
			}
			if itemGroup != "" && !strings.EqualFold(itemGroup, strings.TrimSpace(group)) {
				continue
			}
		}
		if best == nil || item.ID > best.ID {
			copyItem := item
			best = &copyItem
		}
	}
	return best, nil
}

func validateChannelKeySub2Input(in *channelKeySub2APIAccountInput) error {
	if in == nil {
		return errors.New("请提供 Sub2API 账号配置")
	}
	if strings.TrimSpace(in.Platform) == "" {
		return errors.New("请选择目标账号平台")
	}
	rawURL := strings.TrimSpace(in.BaseURL)
	if rawURL == "" {
		return errors.New("请填写上游 Base URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("上游 Base URL 格式无效")
	}
	if in.RateMultiplier != nil && *in.RateMultiplier < 0 {
		return errors.New("账号计费倍率不能为负数")
	}
	return nil
}

func buildSub2APICreateAccountRequest(
	ch storage.Channel,
	keyID int64,
	groupLabel string,
	keyName string,
	plainKey string,
	in *channelKeySub2APIAccountInput,
) sub2api.CreateAccountRequest {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		switch {
		case groupLabel != "" && ch.Name != "":
			name = fmt.Sprintf("%s · %s", ch.Name, groupLabel)
		case keyName != "" && ch.Name != "":
			name = fmt.Sprintf("%s · %s", ch.Name, keyName)
		case ch.Name != "":
			name = ch.Name
		default:
			name = keyName
		}
	}
	concurrency := in.Concurrency
	if concurrency <= 0 {
		concurrency = 10
	}
	priority := in.Priority
	if priority <= 0 {
		priority = 10
	}
	notesText := strings.TrimSpace(in.Notes)
	marker := fmt.Sprintf("ops_channel_id=%d; upstream_key_id=%d", ch.ID, keyID)
	if groupLabel != "" {
		marker += "; upstream_group=" + groupLabel
	}
	if notesText == "" {
		notesText = marker
	} else if !strings.Contains(notesText, "ops_channel_id=") {
		notesText = notesText + " | " + marker
	}
	confirm := in.ConfirmMixedChannelRisk
	req := sub2api.CreateAccountRequest{
		Name:           name,
		Notes:          &notesText,
		Platform:       strings.TrimSpace(in.Platform),
		Type:           "apikey",
		Credentials:    map[string]any{"api_key": plainKey, "base_url": strings.TrimSpace(in.BaseURL)},
		ProxyID:        in.ProxyID,
		Concurrency:    concurrency,
		Priority:       priority,
		RateMultiplier: in.RateMultiplier,
		GroupIDs:       in.GroupIDs,
	}
	if confirm {
		req.ConfirmMixedChannelRisk = &confirm
	}
	return req
}

func normalizeChannelAPIKeySecret(channelType storage.ChannelType, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !isPlaintextAPIKey(trimmed) {
		return trimmed
	}
	if channelType == storage.ChannelTypeNewAPI && !strings.HasPrefix(trimmed, "sk-") {
		return "sk-" + trimmed
	}
	return trimmed
}

func maskChannelAPIKeyForDisplay(k connector.APIKey) string {
	if m := strings.TrimSpace(k.KeyMasked); m != "" && !isPlaintextAPIKey(m) {
		return m
	}
	raw := strings.TrimSpace(k.Key)
	if raw == "" {
		if p := strings.TrimSpace(k.KeyPrefix); p != "" {
			return p + "****"
		}
		return "—"
	}
	if !isPlaintextAPIKey(raw) {
		return raw
	}
	if len(raw) <= 12 {
		return raw
	}
	return raw[:8] + "****" + raw[len(raw)-4:]
}

func lookupSnapshotRate(byName map[string]storage.RateSnapshot, groupName string) (storage.RateSnapshot, bool) {
	trimmed := strings.TrimSpace(groupName)
	if trimmed == "" {
		return storage.RateSnapshot{}, false
	}
	if snap, ok := byName[trimmed]; ok {
		return snap, true
	}
	if snap, ok := byName[strings.ToLower(trimmed)]; ok {
		return snap, true
	}
	return storage.RateSnapshot{}, false
}

func enrichChannelAPIKeyRate(
	k *connector.APIKey,
	groupByID map[int64]connector.APIKeyGroup,
	groupByName map[string]connector.APIKeyGroup,
	snapshotByName map[string]storage.RateSnapshot,
) {
	if k == nil {
		return
	}
	if k.GroupID != nil && *k.GroupID > 0 {
		if g, ok := groupByID[*k.GroupID]; ok {
			if strings.TrimSpace(k.GroupName) == "" {
				k.GroupName = g.Name
			}
			if strings.TrimSpace(k.GroupDescription) == "" {
				k.GroupDescription = g.Description
			}
			if k.GroupRatio <= 0 && g.Ratio > 0 {
				k.GroupRatio = g.Ratio
			}
			if !k.GroupRateVerified {
				k.GroupRateVerified = g.RateVerified
			}
			if k.GroupMaxRatio <= 0 {
				k.GroupMaxRatio = g.MaxRatio
			}
		}
	}
	candidates := []string{strings.TrimSpace(k.GroupName), strings.TrimSpace(k.Group)}
	for _, name := range candidates {
		if name == "" {
			continue
		}
		if g, ok := groupByName[name]; ok {
			applyGroupMetaToAPIKey(k, g)
			break
		}
		if g, ok := groupByName[strings.ToLower(name)]; ok {
			applyGroupMetaToAPIKey(k, g)
			break
		}
	}
	if k.GroupRatio <= 0 || strings.TrimSpace(k.GroupDescription) == "" {
		for _, name := range []string{strings.TrimSpace(k.GroupName), strings.TrimSpace(k.Group)} {
			if snap, ok := lookupSnapshotRate(snapshotByName, name); ok {
				if k.GroupRatio <= 0 && snap.Ratio > 0 {
					k.GroupRatio = snap.Ratio
				}
				if strings.TrimSpace(k.GroupDescription) == "" && strings.TrimSpace(snap.Description) != "" {
					k.GroupDescription = strings.TrimSpace(snap.Description)
				}
				break
			}
		}
	}
}

func applyGroupMetaToAPIKey(k *connector.APIKey, g connector.APIKeyGroup) {
	if strings.TrimSpace(k.GroupName) == "" {
		k.GroupName = g.Name
	}
	if strings.TrimSpace(k.GroupDescription) == "" {
		k.GroupDescription = g.Description
	}
	if k.GroupRatio <= 0 && g.Ratio > 0 {
		k.GroupRatio = g.Ratio
	}
	if !k.GroupRateVerified {
		k.GroupRateVerified = g.RateVerified
	}
	if k.GroupMaxRatio <= 0 {
		k.GroupMaxRatio = g.MaxRatio
	}
}

func loadChannelKeyAccountRows(ctx context.Context, db *sql.DB) ([]channelKeyAccountRow, error) {
	rows, err := db.QueryContext(ctx, `
		with aggs as (
			select
				a.id,
				string_agg(distinct concat_ws(E'\t', g.id::text, g.name, coalesce(g.rate_multiplier::text, '')), E'\n') group_rates
			from accounts a
			left join account_groups ag on ag.account_id = a.id
			left join groups g on g.id = ag.group_id and g.deleted_at is null
			where a.deleted_at is null
			group by a.id
		)
		select
			a.id,
			coalesce(a.name, '') as name,
			coalesce(a.platform, '') as platform,
			coalesce(a.credentials->>'base_url', '') as base_url,
			coalesce(a.credentials->>'api_key', '') as api_key,
			coalesce(a.status, '') as status,
			coalesce(a.schedulable, false) as schedulable,
			a.proxy_id,
			coalesce(a.concurrency, 10) as concurrency,
			coalesce(a.priority, 10) as priority,
			a.rate_multiplier,
			coalesce(aggs.group_rates, '') as group_rates
		from accounts a
		left join aggs on aggs.id = a.id
		where a.deleted_at is null and coalesce(a.credentials->>'api_key', '') <> ''
		order by a.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []channelKeyAccountRow{}
	for rows.Next() {
		var item channelKeyAccountRow
		var proxyID sql.NullInt64
		var rateMult sql.NullFloat64
		var groupRatesRaw string
		if err := rows.Scan(
			&item.Baseline.ID,
			&item.Baseline.Name,
			&item.Baseline.Platform,
			&item.Baseline.BaseURL,
			&item.Baseline.APIKey,
			&item.Baseline.Status,
			&item.Baseline.Schedulable,
			&proxyID,
			&item.Concurrency,
			&item.Priority,
			&rateMult,
			&groupRatesRaw,
		); err != nil {
			return nil, err
		}
		item.Baseline.APIKey = strings.TrimSpace(item.Baseline.APIKey)
		item.Baseline.GroupRates = splitGroupRates(groupRatesRaw)
		if proxyID.Valid && proxyID.Int64 > 0 {
			v := proxyID.Int64
			item.ProxyID = &v
		}
		if rateMult.Valid {
			v := rateMult.Float64
			item.RateMultiplier = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func toChannelKeyLinkedAccount(row channelKeyAccountRow, matchSource string, subGroupMeta map[int64]ohlaoSchedulerGroup) channelKeyLinkedAccount {
	groups := make([]channelKeySub2APIGroupItem, 0, len(row.Baseline.GroupRates))
	for _, gr := range row.Baseline.GroupRates {
		platform := row.Baseline.Platform
		if meta, ok := subGroupMeta[gr.ID]; ok && strings.TrimSpace(meta.Platform) != "" {
			platform = meta.Platform
		}
		groups = append(groups, channelKeySub2APIGroupItem{
			ID:             gr.ID,
			Name:           gr.Name,
			Platform:       platform,
			RateMultiplier: gr.RateMultiplier,
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return channelKeyLinkedAccount{
		ID:             row.Baseline.ID,
		Name:           row.Baseline.Name,
		Platform:       row.Baseline.Platform,
		BaseURL:        row.Baseline.BaseURL,
		Status:         row.Baseline.Status,
		Schedulable:    row.Baseline.Schedulable,
		ProxyID:        row.ProxyID,
		Concurrency:    row.Concurrency,
		Priority:       row.Priority,
		RateMultiplier: row.RateMultiplier,
		MatchSource:    matchSource,
		Groups:         groups,
	}
}

func buildChannelKeyPlatformDefaults(ch storage.Channel, rows []channelKeyAccountRow, matchedIDs map[int64]bool) []channelKeyPlatformDefault {
	siteBase := strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/")
	platforms := []string{"openai", "anthropic", "gemini", "antigravity"}
	defaults := make(map[string]channelKeyPlatformDefault, len(platforms))
	bestScore := make(map[string]int, len(platforms))

	for _, p := range platforms {
		// Sub2API automatically appends /v1/responses and /v1/chat/completions
		// for OpenAI accounts; keep the channel root URL verbatim by default.
		defaults[p] = channelKeyPlatformDefault{
			Platform:    p,
			BaseURL:     siteBase,
			Concurrency: 10,
			Priority:    10,
		}
	}

	for _, row := range rows {
		p := strings.ToLower(strings.TrimSpace(row.Baseline.Platform))
		if p == "" {
			continue
		}
		isMatched := matchedIDs[row.Baseline.ID]
		if !isMatched && !accountKeyMatchesChannel(ch, row.Baseline) {
			continue
		}
		score := 1
		if isMatched {
			score += 10
		}
		if strings.EqualFold(row.Baseline.Status, "active") {
			score += 5
		}
		if strings.TrimSpace(row.Baseline.BaseURL) != "" {
			score += 3
		}
		if cur, exists := bestScore[p]; !exists || score > cur {
			bestScore[p] = score
			conc := row.Concurrency
			if conc <= 0 {
				conc = 10
			}
			prio := row.Priority
			if prio <= 0 {
				prio = 10
			}
			base := strings.TrimSpace(row.Baseline.BaseURL)
			if base == "" {
				base = defaults[p].BaseURL
			}
			defaults[p] = channelKeyPlatformDefault{
				Platform:    p,
				BaseURL:     base,
				ProxyID:     row.ProxyID,
				Concurrency: conc,
				Priority:    prio,
			}
		}
	}

	out := make([]channelKeyPlatformDefault, 0, len(defaults))
	for _, p := range platforms {
		out = append(out, defaults[p])
	}
	for p, def := range defaults {
		if p != "openai" && p != "anthropic" && p != "gemini" && p != "antigravity" {
			out = append(out, def)
		}
	}
	return out
}

func inferPlatformFromUpstreamGroup(name, desc string) string {
	haystack := strings.ToLower(name + " " + desc)
	switch {
	case strings.Contains(haystack, "antigravity"):
		return "antigravity"
	case strings.Contains(haystack, "claude") || strings.Contains(haystack, "anthropic") || strings.Contains(haystack, "kiro") || strings.Contains(haystack, "opus") || strings.Contains(haystack, "sonnet") || strings.Contains(haystack, "haiku"):
		return "anthropic"
	case strings.Contains(haystack, "gemini"):
		return "gemini"
	case strings.Contains(haystack, "gpt") || strings.Contains(haystack, "openai") || strings.Contains(haystack, "codex") || strings.Contains(haystack, "chatgpt") || strings.Contains(haystack, "sora"):
		return "openai"
	default:
		return "openai"
	}
}
