package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
)

// runChannelAutoMaintenance executes the optional unattended maintenance steps
// configured on a channel group-sync policy: synchronize upstream key names to
// their current group names (plus linked local account display names), and
// delete strictly verified OPS-owned Sub2API accounts whose upstream API key
// no longer exists.
func runChannelAutoMaintenance(
	ctx context.Context,
	d *Deps,
	ch storage.Channel,
	policy storage.OHLaoChannelGroupSyncPolicy,
	res *channelGroupSyncResult,
) {
	if res == nil || d == nil || d.ChannelSvc == nil {
		return
	}
	if !policy.AutoRenameKeys && !policy.AutoCleanupStaleAccounts {
		return
	}
	if sub2api.WriteDisabled() {
		res.Warnings = append(res.Warnings, "写锁已开启，已跳过自动维护写入")
		return
	}
	groupsRaw, err := d.ChannelSvc.ListAPIKeyGroups(ctx, ch.ID)
	if err != nil {
		res.Warnings = append(res.Warnings, "自动维护读取上游分组失败: "+err.Error())
		return
	}
	if len(groupsRaw) == 0 {
		res.Warnings = append(res.Warnings, "自动维护中止：上游返回空分组列表")
		return
	}
	upstreamKeys, err := listAllChannelAPIKeys(ctx, d, ch.ID)
	if err != nil {
		res.Warnings = append(res.Warnings, "自动维护读取上游密钥失败: "+err.Error())
		return
	}
	if len(upstreamKeys) == 0 {
		res.Warnings = append(res.Warnings, "自动维护中止：上游返回空密钥列表，已保护本地账号不误删")
		return
	}
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		res.Warnings = append(res.Warnings, "自动维护无法连接 Sub2API: "+err.Error())
		return
	}
	if openChannelKeysSubDB == nil {
		res.Warnings = append(res.Warnings, "自动维护中止：Sub2API 数据库未配置")
		return
	}
	subDB, dbErr := openChannelKeysSubDB(ctx)
	if dbErr != nil {
		res.Warnings = append(res.Warnings, "自动维护中止：Sub2API 数据库不可达: "+dbErr.Error())
		return
	}
	accountRows, aErr := loadChannelKeyAccountRows(ctx, subDB)
	if aErr != nil {
		res.Warnings = append(res.Warnings, "自动维护中止：读取本地账号失败: "+aErr.Error())
		return
	}

	keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
	for _, k := range upstreamKeys {
		indexAPIKeySecret(keyBySecret, k)
	}
	linkedByKeyID := map[int64][]channelKeyAccountRow{}
	matchedAccountIDs := map[int64]bool{}
	for _, row := range accountRows {
		key, ok, _ := matchUpstreamAPIKey(row.Baseline, upstreamKeys, keyBySecret)
		if !ok || key.ID <= 0 {
			continue
		}
		matchedAccountIDs[row.Baseline.ID] = true
		linkedByKeyID[key.ID] = append(linkedByKeyID[key.ID], row)
	}

	if policy.AutoRenameKeys {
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
		for _, k := range upstreamKeys {
			liveGroupName := resolveLiveGroupNameForKey(k, groupByID, groupByName)
			if liveGroupName == "" {
				continue
			}
			targetKeyName := expectedChannelGroupKeyName(policy.KeyPrefix, liveGroupName)
			if strings.TrimSpace(k.Name) != targetKeyName {
				newName := targetKeyName
				if _, uErr := d.ChannelSvc.UpdateAPIKey(ctx, ch.ID, k.ID, connector.APIKeyUpdateRequest{Name: &newName}); uErr != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Key #%d 自动改名失败: %v", k.ID, uErr))
					continue
				}
				res.KeysRenamed++
				res.Applied = true
			}
			localName := channelGroupSyncAccountName(ch, liveGroupName)
			for _, row := range linkedByKeyID[k.ID] {
				if strings.TrimSpace(row.Baseline.Name) == localName {
					continue
				}
				if _, rErr := adminClient.RenameAccount(ctx, row.Baseline.ID, localName); rErr != nil {
					if errors.Is(rErr, sub2api.ErrNotFound) {
						continue
					}
					res.Warnings = append(res.Warnings, fmt.Sprintf("账号 #%d 自动改名失败: %v", row.Baseline.ID, rErr))
					continue
				}
				res.AccountsRenamed++
				res.Applied = true
			}
		}
	}

	if policy.AutoCleanupStaleAccounts {
		staleAccounts := findStaleChannelAccounts(ctx, subDB, ch, upstreamKeys, accountRows, matchedAccountIDs)
		for _, row := range staleAccounts {
			if err := adminClient.DeleteAccount(ctx, row.Baseline.ID); err != nil && !errors.Is(err, sub2api.ErrNotFound) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("失效账号 #%d 自动清理失败: %v", row.Baseline.ID, err))
				continue
			}
			res.StaleDeleted++
			res.Applied = true
		}
	}

	if res.KeysRenamed > 0 || res.AccountsRenamed > 0 || res.StaleDeleted > 0 {
		invalidateChannelAPIKeysCache(ch.ID)
		invalidateChannelRelatedCaches(ctx, d, ch.ID)
	}
}
