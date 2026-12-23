package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

const (
	channelGroupSyncModeObserve = "observe"
	channelGroupSyncModeApply   = "apply"
)

// channelGroupSyncPolicyInput is shared by PUT policy and the one-shot preview/run
// endpoints, so operators can test a draft before saving it.
type channelGroupSyncPolicyInput struct {
	Enabled                  bool     `json:"enabled"`
	Mode                     string   `json:"mode"`
	GroupPattern             string   `json:"group_pattern"`
	GroupNames               []string `json:"group_names"`
	IntervalMinutes          int      `json:"interval_minutes"`
	AutoRenameKeys           bool     `json:"auto_rename_keys"`
	AutoCleanupStaleAccounts bool     `json:"auto_cleanup_stale_accounts"`
	Platform                 string   `json:"platform"`
	BaseURL                  string   `json:"base_url"`
	GroupIDs                 []int64  `json:"group_ids"`
	Priority                 int      `json:"priority"`
	Concurrency              int      `json:"concurrency"`
	KeyPrefix                string   `json:"key_prefix"`
	ConfirmMixedChannelRisk  bool     `json:"confirm_mixed_channel_risk"`
	AutoDeleteOrphanKeys     bool     `json:"auto_delete_orphan_keys"`
}

type channelGroupSyncPolicyView struct {
	ChannelID                uint                    `json:"channel_id"`
	Enabled                  bool                    `json:"enabled"`
	Mode                     string                  `json:"mode"`
	GroupPattern             string                  `json:"group_pattern"`
	GroupNames               []string                `json:"group_names"`
	IntervalMinutes          int                     `json:"interval_minutes"`
	AutoRenameKeys           bool                    `json:"auto_rename_keys"`
	AutoCleanupStaleAccounts bool                    `json:"auto_cleanup_stale_accounts"`
	Platform                 string                  `json:"platform"`
	BaseURL                  string                  `json:"base_url"`
	GroupIDs                 []int64                 `json:"group_ids"`
	Priority                 int                     `json:"priority"`
	Concurrency              int                     `json:"concurrency"`
	KeyPrefix                string                  `json:"key_prefix"`
	ConfirmMixedChannelRisk  bool                    `json:"confirm_mixed_channel_risk"`
	AutoDeleteOrphanKeys     bool                    `json:"auto_delete_orphan_keys"`
	LastRunAt                *time.Time              `json:"last_run_at,omitempty"`
	LastResult               *channelGroupSyncResult `json:"last_result,omitempty"`
	UpdatedAt                *time.Time              `json:"updated_at,omitempty"`
}

type channelGroupSyncItem struct {
	UpstreamGroupID   *int64  `json:"upstream_group_id,omitempty"`
	UpstreamGroupName string  `json:"upstream_group_name"`
	Ratio             float64 `json:"ratio"`
	Platform          string  `json:"platform"`
	BaseURL           string  `json:"base_url"`
	KeyName           string  `json:"key_name"`
	AccountName       string  `json:"account_name"`
	LocalGroupIDs     []int64 `json:"local_group_ids"`
	Status            string  `json:"status"` // planned | provisioned | orphan_key | deleted | skipped | failed
	Reason            string  `json:"reason,omitempty"`
	UpstreamKeyID     int64   `json:"upstream_key_id,omitempty"`
	Sub2APIAccountID  int64   `json:"sub2api_account_id,omitempty"`
	LinkedAccountIDs  []int64 `json:"linked_account_ids,omitempty"`
}

type channelGroupSyncResult struct {
	DryRun           bool                   `json:"dry_run"`
	ChannelID        uint                   `json:"channel_id"`
	ScannedGroups    int                    `json:"scanned_groups"`
	CoveredGroups    int                    `json:"covered_groups"`
	MatchedGroups    int                    `json:"matched_groups"`
	NewGroups        int                    `json:"new_groups"`
	ExistingUnsynced int                    `json:"existing_unsynced_groups"`
	OrphanKeys       int                    `json:"orphan_keys"`
	DeletedKeys      int                    `json:"deleted_keys"`
	Provisioned      int                    `json:"provisioned"`
	KeysRenamed      int                    `json:"keys_renamed,omitempty"`
	AccountsRenamed  int                    `json:"accounts_renamed,omitempty"`
	StaleDeleted     int                    `json:"stale_accounts_deleted,omitempty"`
	Failed           int                    `json:"failed"`
	Skipped          int                    `json:"skipped"`
	Warnings         []string               `json:"warnings,omitempty"`
	Items            []channelGroupSyncItem `json:"items"`
	RanAt            time.Time              `json:"ran_at"`
	Applied          bool                   `json:"applied"`
	SkippedReason    string                 `json:"skipped_reason,omitempty"`
}

var channelGroupSyncLocks sync.Map // channel id -> *sync.Mutex

func lockChannelGroupSync(channelID uint) func() {
	muAny, _ := channelGroupSyncLocks.LoadOrStore(channelID, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func defaultChannelGroupSyncPolicy(channelID uint) storage.OHLaoChannelGroupSyncPolicy {
	return storage.OHLaoChannelGroupSyncPolicy{
		ChannelID:      channelID,
		Mode:           channelGroupSyncModeObserve,
		Platform:       "openai",
		GroupIDsJSON:   "[]",
		GroupNamesJSON: "[]",
		Priority:       10,
		Concurrency:    10,
		KeyPrefix:      "",
		LastResultJSON: "{}",
	}
}

func decodeChannelGroupSyncGroupIDs(raw string) []int64 {
	out := []int64{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	cleaned := make([]int64, 0, len(out))
	seen := make(map[int64]bool, len(out))
	for _, id := range out {
		if id > 0 && !seen[id] {
			seen[id] = true
			cleaned = append(cleaned, id)
		}
	}
	return cleaned
}

func decodeChannelGroupSyncGroupNames(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	cleaned := make([]string, 0, len(out))
	seen := make(map[string]bool, len(out))
	for _, name := range out {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		cleaned = append(cleaned, name)
	}
	return cleaned
}

func encodeChannelGroupSyncGroupNames(names []string) string {
	cleaned := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		cleaned = append(cleaned, name)
	}
	raw, _ := json.Marshal(cleaned)
	return string(raw)
}

func normalizeChannelGroupSyncPolicy(in channelGroupSyncPolicyInput, channelID uint) (storage.OHLaoChannelGroupSyncPolicy, error) {
	out := defaultChannelGroupSyncPolicy(channelID)
	out.Enabled = in.Enabled
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != channelGroupSyncModeApply {
		mode = channelGroupSyncModeObserve
	}
	out.Mode = mode
	out.GroupPattern = strings.TrimSpace(in.GroupPattern)
	if out.GroupPattern != "" {
		if _, err := regexp.Compile(out.GroupPattern); err != nil {
			return out, fmt.Errorf("分组匹配正则无效: %w", err)
		}
	}
	out.GroupNamesJSON = encodeChannelGroupSyncGroupNames(in.GroupNames)
	out.IntervalMinutes = in.IntervalMinutes
	if out.IntervalMinutes < 0 {
		out.IntervalMinutes = 0
	} else if out.IntervalMinutes > 24*60 {
		out.IntervalMinutes = 24 * 60
	}
	out.AutoRenameKeys = in.AutoRenameKeys
	out.AutoCleanupStaleAccounts = in.AutoCleanupStaleAccounts
	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if platform == "auto" {
		platform = ""
	}
	out.Platform = platform
	out.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if out.BaseURL != "" {
		u, err := url.Parse(out.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return out, errors.New("上游 Base URL 格式无效")
		}
	}
	seenGroups := map[int64]bool{}
	out.GroupIDsJSON = "[]"
	groups := make([]int64, 0, len(in.GroupIDs))
	for _, id := range in.GroupIDs {
		if id > 0 && !seenGroups[id] {
			seenGroups[id] = true
			groups = append(groups, id)
		}
	}
	if len(groups) > 0 {
		raw, _ := json.Marshal(groups)
		out.GroupIDsJSON = string(raw)
	}
	out.Priority = in.Priority
	if out.Priority < 0 {
		out.Priority = 0
	} else if out.Priority > 1000 {
		out.Priority = 1000
	}
	out.Concurrency = in.Concurrency
	if out.Concurrency <= 0 {
		out.Concurrency = 10
	} else if out.Concurrency > 200 {
		out.Concurrency = 200
	}
	out.KeyPrefix = strings.TrimSpace(in.KeyPrefix)
	out.ConfirmMixedChannelRisk = in.ConfirmMixedChannelRisk
	// Orphan keys are alert-only in group sync; never auto-delete them in background.
	out.AutoDeleteOrphanKeys = false
	return out, nil
}

func channelGroupSyncPolicyFromInput(in channelGroupSyncPolicyInput, channelID uint) (storage.OHLaoChannelGroupSyncPolicy, error) {
	p, err := normalizeChannelGroupSyncPolicy(in, channelID)
	if err != nil {
		return p, err
	}
	if p.Enabled && p.Mode == channelGroupSyncModeApply {
		if len(decodeChannelGroupSyncGroupIDs(p.GroupIDsJSON)) == 0 {
			return p, errors.New("启用自动接入前请至少选择一个我方 Sub2API 分组")
		}
	}
	return p, nil
}

func channelGroupSyncPolicyToInput(p storage.OHLaoChannelGroupSyncPolicy) channelGroupSyncPolicyInput {
	return channelGroupSyncPolicyInput{
		Enabled:                  p.Enabled,
		Mode:                     p.Mode,
		GroupPattern:             p.GroupPattern,
		GroupNames:               decodeChannelGroupSyncGroupNames(p.GroupNamesJSON),
		IntervalMinutes:          p.IntervalMinutes,
		AutoRenameKeys:           p.AutoRenameKeys,
		AutoCleanupStaleAccounts: p.AutoCleanupStaleAccounts,
		Platform:                 p.Platform,
		BaseURL:                  p.BaseURL,
		GroupIDs:                 decodeChannelGroupSyncGroupIDs(p.GroupIDsJSON),
		Priority:                 p.Priority,
		Concurrency:              p.Concurrency,
		KeyPrefix:                p.KeyPrefix,
		ConfirmMixedChannelRisk:  p.ConfirmMixedChannelRisk,
		AutoDeleteOrphanKeys:     false,
	}
}

func channelGroupSyncPolicyViewOf(p storage.OHLaoChannelGroupSyncPolicy) channelGroupSyncPolicyView {
	view := channelGroupSyncPolicyView{
		ChannelID:                p.ChannelID,
		Enabled:                  p.Enabled,
		Mode:                     p.Mode,
		GroupPattern:             p.GroupPattern,
		GroupNames:               decodeChannelGroupSyncGroupNames(p.GroupNamesJSON),
		IntervalMinutes:          p.IntervalMinutes,
		AutoRenameKeys:           p.AutoRenameKeys,
		AutoCleanupStaleAccounts: p.AutoCleanupStaleAccounts,
		Platform:                 p.Platform,
		BaseURL:                  p.BaseURL,
		GroupIDs:                 decodeChannelGroupSyncGroupIDs(p.GroupIDsJSON),
		Priority:                 p.Priority,
		Concurrency:              p.Concurrency,
		KeyPrefix:                p.KeyPrefix,
		ConfirmMixedChannelRisk:  p.ConfirmMixedChannelRisk,
		AutoDeleteOrphanKeys:     false,
		LastRunAt:                p.LastRunAt,
		UpdatedAt:                &p.UpdatedAt,
	}
	if strings.TrimSpace(p.LastResultJSON) != "" && p.LastResultJSON != "{}" {
		var res channelGroupSyncResult
		if json.Unmarshal([]byte(p.LastResultJSON), &res) == nil {
			view.LastResult = &res
		}
	}
	return view
}

func loadChannelGroupSyncPolicy(ctx context.Context, d *Deps, channelID uint) storage.OHLaoChannelGroupSyncPolicy {
	if d == nil || d.DB == nil {
		return defaultChannelGroupSyncPolicy(channelID)
	}
	var rec storage.OHLaoChannelGroupSyncPolicy
	if err := d.DB.WithContext(ctx).First(&rec, "channel_id = ?", channelID).Error; err != nil {
		return defaultChannelGroupSyncPolicy(channelID)
	}
	return rec
}

func saveChannelGroupSyncPolicy(ctx context.Context, d *Deps, p storage.OHLaoChannelGroupSyncPolicy) error {
	if d == nil || d.DB == nil {
		return errors.New("database not configured")
	}
	p.UpdatedAt = time.Now()
	return d.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled", "mode", "group_pattern", "group_names_json", "interval_minutes",
			"auto_rename_keys", "auto_cleanup_stale_accounts",
			"platform", "base_url", "group_ids_json", "priority", "concurrency",
			"key_prefix", "confirm_mixed_channel_risk", "auto_delete_orphan_keys", "updated_at",
		}),
	}).Create(&p).Error
}

func saveChannelGroupSyncResult(ctx context.Context, d *Deps, channelID uint, res channelGroupSyncResult, touchLastRun bool) {
	if d == nil || d.DB == nil {
		return
	}
	raw, _ := json.Marshal(res)
	now := time.Now()
	updates := map[string]any{
		"last_result_json": string(raw),
		"updated_at":       now,
	}
	if touchLastRun {
		updates["last_run_at"] = now
	}
	tx := d.DB.WithContext(ctx).Model(&storage.OHLaoChannelGroupSyncPolicy{}).
		Where("channel_id = ?", channelID).
		Updates(updates)
	if tx.Error == nil && tx.RowsAffected == 0 {
		rec := defaultChannelGroupSyncPolicy(channelID)
		if touchLastRun {
			rec.LastRunAt = &now
		}
		rec.LastResultJSON = string(raw)
		rec.UpdatedAt = now
		cols := []string{"last_result_json", "updated_at"}
		if touchLastRun {
			cols = append(cols, "last_run_at")
		}
		_ = d.DB.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}},
			DoUpdates: clause.AssignmentColumns(cols),
		}).Create(&rec).Error
	}
}

func channelGroupSyncPlatform(policyPlatform string, group connector.APIKeyGroup) string {
	plat := strings.ToLower(strings.TrimSpace(policyPlatform))
	if plat == "" || plat == "auto" {
		plat = strings.ToLower(strings.TrimSpace(inferPlatformFromUpstreamGroup(group.Name, group.Description)))
	}
	if plat == "" {
		return "openai"
	}
	return plat
}

func channelGroupSyncBaseURL(policyBaseURL, channelSiteURL, platform string) string {
	base := strings.TrimRight(strings.TrimSpace(policyBaseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(channelSiteURL), "/")
	}
	if base == "" {
		return ""
	}
	// Sub2API automatically appends /v1/responses and /v1/chat/completions for
	// OpenAI accounts; keep the configured upstream base URL verbatim.
	_ = platform
	return base
}

func sanitizeChannelGroupKeyName(prefix, groupName string) string {
	p := strings.TrimSpace(prefix)
	g := strings.TrimSpace(groupName)
	replacer := strings.NewReplacer(" ", "-", "/", "-", "\\", "-", "\t", "-", "\n", "-")
	g = replacer.Replace(g)
	for strings.Contains(g, "--") {
		g = strings.ReplaceAll(g, "--", "-")
	}
	g = strings.Trim(g, "-")
	if g == "" {
		g = "group"
	}
	name := g
	if p != "" {
		name = p + "-" + g
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = string(runes[:80])
	}
	return name
}

// expectedChannelGroupKeyName returns the canonical key name shared by both
// provisioning and AutoRenameKeys so they never oscillate against each other.
func expectedChannelGroupKeyName(prefix, groupName string) string {
	p := strings.TrimSpace(prefix)
	g := strings.TrimSpace(groupName)
	if p == "" {
		if g == "" {
			return "group"
		}
		if runes := []rune(g); len(runes) > 80 {
			return string(runes[:80])
		}
		return g
	}
	return sanitizeChannelGroupKeyName(p, g)
}

func upstreamKeyBelongsToGroup(k connector.APIKey, g connector.APIKeyGroup) bool {
	if k.GroupID != nil && g.ID != nil && *k.GroupID > 0 && *k.GroupID == *g.ID {
		return true
	}
	keyGroup := strings.TrimSpace(k.GroupName)
	if keyGroup == "" {
		keyGroup = strings.TrimSpace(k.Group)
	}
	groupName := strings.TrimSpace(g.Name)
	if keyGroup != "" && groupName != "" && strings.EqualFold(keyGroup, groupName) {
		return true
	}
	return false
}

func upstreamGroupSelectedByPolicy(policy storage.OHLaoChannelGroupSyncPolicy, name string) bool {
	selected := decodeChannelGroupSyncGroupNames(policy.GroupNamesJSON)
	if len(selected) > 0 {
		hit := false
		for _, item := range selected {
			if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(name)) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return upstreamGroupMatchesPattern(policy.GroupPattern, name)
}

func upstreamGroupMatchesPattern(pattern string, name string) bool {
	p := strings.TrimSpace(pattern)
	if p == "" {
		return true
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return false
	}
	return re.MatchString(name)
}

func pickBestReusableUpstreamKey(chType storage.ChannelType, keys []connector.APIKey) connector.APIKey {
	best := keys[0]
	scoreOf := func(k connector.APIKey) int {
		score := 0
		st := strings.ToLower(strings.TrimSpace(k.Status))
		if st == "" || st == "active" || st == "enabled" || st == "1" {
			score += 10
		}
		if isPlaintextAPIKey(normalizeChannelAPIKeySecret(chType, k.Key)) {
			score += 5
		}
		if k.UnlimitedQuota || k.Quota <= 0 || k.Quota > k.QuotaUsed {
			score += 2
		}
		return score
	}
	bestScore := scoreOf(best)
	for _, k := range keys[1:] {
		if sc := scoreOf(k); sc > bestScore {
			best = k
			bestScore = sc
		}
	}
	return best
}

// reconcileChannelUpstreamGroups finds upstream API-key groups that have no
// linked Sub2API account yet. In dryRun mode it only returns the plan. In apply
// mode it reuses an existing unlinked upstream key or creates a fresh key per
// new group, then provisions a Sub2API apikey account bound to the configured
// local sales groups.
func reconcileChannelUpstreamGroups(
	ctx context.Context,
	d *Deps,
	ch storage.Channel,
	policy storage.OHLaoChannelGroupSyncPolicy,
	dryRun bool,
) (channelGroupSyncResult, error) {
	res := channelGroupSyncResult{
		DryRun:    dryRun,
		ChannelID: ch.ID,
		Items:     []channelGroupSyncItem{},
		Warnings:  []string{},
		RanAt:     time.Now(),
	}
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		return res, errors.New("channel service unavailable")
	}
	groupsRaw, err := d.ChannelSvc.ListAPIKeyGroups(ctx, ch.ID)
	if err != nil {
		return res, fmt.Errorf("读取上游分组失败: %w", err)
	}
	if len(groupsRaw) == 0 {
		return res, errors.New("上游返回空分组列表，已中止分组同步以防止误判")
	}
	upstreamKeys, err := listAllChannelAPIKeys(ctx, d, ch.ID)
	if err != nil {
		return res, fmt.Errorf("读取上游密钥失败: %w", err)
	}

	linkedKeyIDs := map[int64]bool{}
	linkedAccountsByKeyID := map[int64][]int64{}
	subDBLoaded := false
	if openChannelKeysSubDB != nil {
		if subDB, dbErr := openChannelKeysSubDB(ctx); dbErr == nil {
			if accountRows, aErr := loadChannelKeyAccountRows(ctx, subDB); aErr == nil {
				subDBLoaded = true
				keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
				for _, k := range upstreamKeys {
					indexAPIKeySecret(keyBySecret, k)
				}
				for _, row := range accountRows {
					if matchedKey, ok, _ := matchUpstreamAPIKey(row.Baseline, upstreamKeys, keyBySecret); ok && matchedKey.ID > 0 {
						linkedKeyIDs[matchedKey.ID] = true
						linkedAccountsByKeyID[matchedKey.ID] = appendUniqueInt64(linkedAccountsByKeyID[matchedKey.ID], row.Baseline.ID)
					}
				}
			} else {
				res.Warnings = append(res.Warnings, "读取我方账号列表失败，分组覆盖判断可能偏保守: "+aErr.Error())
			}
		} else {
			res.Warnings = append(res.Warnings, "Sub2API 数据库未连接，无法判断已有密钥是否已接入: "+dbErr.Error())
		}
	}
	if !dryRun && !subDBLoaded {
		return res, errors.New("无法读取 Sub2API 账号列表，已中止执行模式以防止重复创建账号或误判覆盖")
	}

	res.ScannedGroups = len(groupsRaw)
	_ = refreshChannelUpstreamGroupCatalog(ctx, d, ch, groupsRaw)
	localGroupIDs := decodeChannelGroupSyncGroupIDs(policy.GroupIDsJSON)
	for _, group := range groupsRaw {
		if strings.TrimSpace(group.Name) == "" {
			continue
		}
		var groupKeys []connector.APIKey
		for _, k := range upstreamKeys {
			if upstreamKeyBelongsToGroup(k, group) {
				groupKeys = append(groupKeys, k)
			}
		}
		linkedAny := false
		for _, k := range groupKeys {
			if linkedKeyIDs[k.ID] {
				linkedAny = true
				break
			}
		}
		if linkedAny {
			res.CoveredGroups++
			continue
		}
		if !upstreamGroupSelectedByPolicy(policy, group.Name) {
			res.Skipped++
			continue
		}
		res.MatchedGroups++
		accountName := channelGroupSyncAccountName(ch, group.Name)
		plat := channelGroupSyncPlatform(policy.Platform, group)
		base := channelGroupSyncBaseURL(policy.BaseURL, ch.SiteURL, plat)
		keyName := expectedChannelGroupKeyName(policy.KeyPrefix, group.Name)
		input := channelKeySub2APIAccountInput{
			Name:                    accountName,
			Platform:                plat,
			BaseURL:                 base,
			GroupIDs:                localGroupIDs,
			Priority:                policy.Priority,
			Concurrency:             policy.Concurrency,
			ConfirmMixedChannelRisk: policy.ConfirmMixedChannelRisk,
		}
		if len(groupKeys) > 0 {
			res.ExistingUnsynced++
			key := pickBestReusableUpstreamKey(ch.Type, groupKeys)
			item := channelGroupSyncItem{
				UpstreamGroupID:   group.ID,
				UpstreamGroupName: group.Name,
				Ratio:             group.Ratio,
				Platform:          plat,
				BaseURL:           base,
				KeyName:           key.Name,
				AccountName:       accountName,
				LocalGroupIDs:     localGroupIDs,
				UpstreamKeyID:     key.ID,
				Status:            "planned",
				Reason:            "上游分组已有密钥但尚未接入 Sub2API；自动接入将复用已有密钥，不会重复建 Key",
			}
			if err := validateChannelKeySub2Input(&input); err != nil {
				item.Status = "failed"
				item.Reason = err.Error()
				res.Failed++
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", group.Name, err.Error()))
				res.Items = append(res.Items, item)
				continue
			}
			if len(localGroupIDs) == 0 {
				item.Status = "skipped"
				item.Reason = "尚未配置我方 Sub2API 目标分组"
				res.Skipped++
				res.Items = append(res.Items, item)
				continue
			}
			if dryRun {
				res.Items = append(res.Items, item)
				continue
			}
			if err := provisionExistingChannelGroupKey(ctx, d, ch, policy, group, key, &input, keyName, &item); err != nil {
				item.Status = "failed"
				item.Reason = err.Error()
				res.Failed++
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", group.Name, err.Error()))
			} else {
				item.Status = "provisioned"
				res.Provisioned++
				res.Applied = true
			}
			res.Items = append(res.Items, item)
			continue
		}
		res.NewGroups++
		item := channelGroupSyncItem{
			UpstreamGroupID:   group.ID,
			UpstreamGroupName: group.Name,
			Ratio:             group.Ratio,
			Platform:          plat,
			BaseURL:           base,
			KeyName:           keyName,
			AccountName:       accountName,
			LocalGroupIDs:     localGroupIDs,
			Status:            "planned",
		}
		if err := validateChannelKeySub2Input(&input); err != nil {
			item.Status = "failed"
			item.Reason = err.Error()
			res.Failed++
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", group.Name, err.Error()))
			res.Items = append(res.Items, item)
			continue
		}
		if len(localGroupIDs) == 0 {
			item.Status = "skipped"
			item.Reason = "尚未配置我方 Sub2API 目标分组"
			res.Skipped++
			res.Items = append(res.Items, item)
			continue
		}
		if dryRun {
			res.Items = append(res.Items, item)
			continue
		}
		if err := provisionChannelGroupSyncItem(ctx, d, ch, policy, group, &input, keyName, &item); err != nil {
			item.Status = "failed"
			item.Reason = err.Error()
			res.Failed++
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", group.Name, err.Error()))
		} else {
			item.Status = "provisioned"
			res.Provisioned++
			res.Applied = true
		}
		res.Items = append(res.Items, item)
	}
	// Orphan keys: key still exists upstream but its bound group is no longer
	// in the live upstream group catalog. Alert-only in group sync; never hard-deleted automatically.
	for _, k := range upstreamKeys {
		hasGroup := false
		for _, g := range groupsRaw {
			if upstreamKeyBelongsToGroup(k, g) {
				hasGroup = true
				break
			}
		}
		if hasGroup {
			continue
		}
		groupName := strings.TrimSpace(k.GroupName)
		if groupName == "" {
			groupName = strings.TrimSpace(k.Group)
		}
		if groupName == "" && (k.GroupID == nil || *k.GroupID <= 0) {
			continue
		}
		res.OrphanKeys++
		item := channelGroupSyncItem{
			UpstreamGroupName: groupName,
			Ratio:             k.GroupRatio,
			KeyName:           strings.TrimSpace(k.Name),
			Status:            "orphan_key",
			Reason:            "上游分组已不存在，该密钥已成为孤儿密钥；仅提示报警，不在自动同步中硬删",
			UpstreamKeyID:     k.ID,
			LinkedAccountIDs:  linkedAccountsByKeyID[k.ID],
		}
		res.Skipped++
		res.Warnings = append(res.Warnings, fmt.Sprintf("孤儿密钥 #%d（%s）：上游分组已删除，请确认后手动处理", k.ID, strings.TrimSpace(k.Name)))
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func deleteOrphanUpstreamKey(ctx context.Context, d *Deps, ch storage.Channel, key connector.APIKey, accountIDs []int64) error {
	if d == nil || d.ChannelSvc == nil {
		return errors.New("channel service unavailable")
	}
	if key.ID <= 0 {
		return errors.New("无效的上游密钥 ID")
	}
	if len(accountIDs) > 0 {
		adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
		if err != nil {
			return fmt.Errorf("无法连接 Sub2API 清理关联账号: %w", err)
		}
		emptyGroups := []int64{}
		for _, aid := range accountIDs {
			if aid <= 0 {
				continue
			}
			if _, sErr := adminClient.SetAccountStatus(ctx, aid, "inactive", &emptyGroups); sErr != nil && !errors.Is(sErr, sub2api.ErrNotFound) {
				return fmt.Errorf("停用 Sub2API 账号 #%d 失败: %w", aid, sErr)
			}
		}
	}
	if err := d.ChannelSvc.DeleteAPIKey(ctx, ch.ID, key.ID); err != nil {
		return fmt.Errorf("删除上游密钥失败: %w", err)
	}
	invalidateChannelAPIKeysCache(ch.ID)
	deleteOHLaoRevealedAPIKeyEntry(ch.ID, key.ID)
	invalidateChannelRelatedCaches(ctx, d, ch.ID)
	return nil
}

func channelGroupSyncAccountName(ch storage.Channel, groupName string) string {
	name := fmt.Sprintf("[%s] %s", strings.TrimSpace(ch.Name), strings.TrimSpace(groupName))
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	return name
}

func provisionExistingChannelGroupKey(
	ctx context.Context,
	d *Deps,
	ch storage.Channel,
	policy storage.OHLaoChannelGroupSyncPolicy,
	group connector.APIKeyGroup,
	key connector.APIKey,
	subInput *channelKeySub2APIAccountInput,
	keyName string,
	item *channelGroupSyncItem,
) error {
	if err := validateChannelKeySub2Input(subInput); err != nil {
		return err
	}
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		return err
	}
	plainKey := normalizeChannelAPIKeySecret(ch.Type, key.Key)
	if !isPlaintextAPIKey(plainKey) {
		if cached, ok := getOHLaoRevealedAPIKeyEntry(ch.ID, key.ID, time.Now()); ok && isPlaintextAPIKey(cached.plain) {
			plainKey = cached.plain
		} else if revealed, rErr := d.ChannelSvc.RevealAPIKey(ctx, ch.ID, key.ID); rErr == nil {
			plainKey = normalizeChannelAPIKeySecret(ch.Type, revealed)
		}
	}
	if !isPlaintextAPIKey(plainKey) {
		return errors.New("上游已有密钥，但无法读取完整明文，不能自动接入 Sub2API")
	}
	setOHLaoRevealedAPIKeyEntry(ch.ID, key.ID, ohlaoRevealedAPIKeyEntry{
		plain:     plainKey,
		expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
	}, time.Now())
	if policy.AutoRenameKeys && strings.TrimSpace(keyName) != "" && strings.TrimSpace(key.Name) != strings.TrimSpace(keyName) {
		newName := strings.TrimSpace(keyName)
		if _, uErr := d.ChannelSvc.UpdateAPIKey(ctx, ch.ID, key.ID, connector.APIKeyUpdateRequest{Name: &newName}); uErr != nil {
			return fmt.Errorf("上游已有密钥自动改名失败: %w", uErr)
		}
		key.Name = newName
		item.KeyName = newName
	}
	groupLabel := strings.TrimSpace(group.Name)
	if subInput.RateMultiplier == nil {
		subInput.RateMultiplier = resolveEffectiveRatioForUpstreamGroup(d, ch, groupLabel)
	}
	accountReq := buildSub2APICreateAccountRequest(ch, key.ID, groupLabel, key.Name, plainKey, subInput)
	idemKey := fmt.Sprintf("ohlao-ops-group-sync-existing-%d-%d", ch.ID, key.ID)
	account, err := adminClient.CreateAccount(ctx, accountReq, idemKey)
	if err != nil {
		return fmt.Errorf("复用已有密钥创建 Sub2API 账号失败: %w", err)
	}
	if account != nil && account.ID > 0 {
		item.Sub2APIAccountID = account.ID
		_ = probeAndFillNewAccountModelMapping(ctx, account.ID, accountReq.Platform, sub2APIBaseURLOrDefault(subInput.BaseURL, ch.SiteURL, accountReq.Platform), plainKey)
	}
	invalidateChannelAPIKeysCache(ch.ID)
	invalidateChannelRelatedCaches(ctx, d, ch.ID)
	return nil
}

func provisionChannelGroupSyncItem(
	ctx context.Context,
	d *Deps,
	ch storage.Channel,
	policy storage.OHLaoChannelGroupSyncPolicy,
	group connector.APIKeyGroup,
	subInput *channelKeySub2APIAccountInput,
	keyName string,
	item *channelGroupSyncItem,
) error {
	adminClient, _, err := resolveChannelKeysAdminClient(ctx, d)
	if err != nil {
		return err
	}
	reqKey := connector.APIKeyCreateRequest{
		Name:  keyName,
		Group: group.Name,
	}
	if group.ID != nil && *group.ID > 0 {
		id := *group.ID
		reqKey.GroupID = &id
	}
	created, err := d.ChannelSvc.CreateAPIKey(ctx, ch.ID, reqKey)
	if err != nil {
		return fmt.Errorf("创建上游密钥失败: %w", err)
	}
	if created == nil {
		return errors.New("上游未返回新建密钥信息")
	}
	invalidateChannelAPIKeysCache(ch.ID)
	plainKey := normalizeChannelAPIKeySecret(ch.Type, created.Key)
	if created.ID <= 0 || !isPlaintextAPIKey(plainKey) {
		if resolved, rErr := resolveNewUpstreamKeyAfterCreate(ctx, d, ch.ID, keyName, group.Name, group.ID, created.ID); rErr == nil && resolved != nil {
			if resolved.ID > 0 {
				created.ID = resolved.ID
			}
			if strings.TrimSpace(resolved.Key) != "" {
				plainKey = normalizeChannelAPIKeySecret(ch.Type, resolved.Key)
			}
		}
	}
	if created.ID > 0 && !isPlaintextAPIKey(plainKey) {
		if revealed, rErr := d.ChannelSvc.RevealAPIKey(ctx, ch.ID, created.ID); rErr == nil {
			plainKey = normalizeChannelAPIKeySecret(ch.Type, revealed)
		}
	}
	if created.ID <= 0 || !isPlaintextAPIKey(plainKey) {
		return errors.New("上游密钥已创建，但未能读取完整明文密钥，无法自动接入 Sub2API")
	}
	setOHLaoRevealedAPIKeyEntry(ch.ID, created.ID, ohlaoRevealedAPIKeyEntry{
		plain:     plainKey,
		expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
	}, time.Now())
	item.UpstreamKeyID = created.ID
	groupLabel := strings.TrimSpace(group.Name)
	if subInput.RateMultiplier == nil {
		subInput.RateMultiplier = resolveEffectiveRatioForUpstreamGroup(d, ch, groupLabel)
	}
	accountReq := buildSub2APICreateAccountRequest(ch, created.ID, groupLabel, created.Name, plainKey, subInput)
	idemKey := fmt.Sprintf("ohlao-ops-group-sync-%d-%d-%d", ch.ID, upstreamGroupIDValue(group), created.ID)
	account, err := adminClient.CreateAccount(ctx, accountReq, idemKey)
	if err != nil {
		return fmt.Errorf("Sub2API 账号创建失败: %w", err)
	}
	if account != nil && account.ID > 0 {
		item.Sub2APIAccountID = account.ID
		_ = probeAndFillNewAccountModelMapping(ctx, account.ID, accountReq.Platform, sub2APIBaseURLOrDefault(subInput.BaseURL, ch.SiteURL, accountReq.Platform), plainKey)
	}
	invalidateChannelAPIKeysCache(ch.ID)
	invalidateChannelRelatedCaches(ctx, d, ch.ID)
	return nil
}

func sub2APIBaseURLOrDefault(policyBaseURL, siteURL, platform string) string {
	return channelGroupSyncBaseURL(policyBaseURL, siteURL, platform)
}

func upstreamGroupIDValue(g connector.APIKeyGroup) int64 {
	if g.ID != nil {
		return *g.ID
	}
	return 0
}

func channelGroupSyncPolicyHandler(c *gin.Context, d *Deps) {
	channelID, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if requestOwner(c) != "main" {
		fail(c, http.StatusBadRequest, errors.New("分组自动接入仅支持主站实例"))
		return
	}
	if _, findErr := d.Channels.FindByID(channelID); findErr != nil {
		fail(c, http.StatusNotFound, findErr)
		return
	}
	if c.Request.Method == http.MethodGet {
		p := loadChannelGroupSyncPolicy(c.Request.Context(), d, channelID)
		c.JSON(http.StatusOK, gin.H{"data": channelGroupSyncPolicyViewOf(p)})
		return
	}
	var in channelGroupSyncPolicyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	p, err := channelGroupSyncPolicyFromInput(in, channelID)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	prev := loadChannelGroupSyncPolicy(c.Request.Context(), d, channelID)
	p.LastRunAt = prev.LastRunAt
	p.LastResultJSON = prev.LastResultJSON
	if err := saveChannelGroupSyncPolicy(c.Request.Context(), d, p); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": channelGroupSyncPolicyViewOf(p)})
}

func channelGroupSyncRunHandler(c *gin.Context, d *Deps) {
	channelID, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if requestOwner(c) != "main" {
		fail(c, http.StatusBadRequest, errors.New("分组自动接入仅支持主站实例"))
		return
	}
	if !allowSub2Target(c, d) {
		return
	}
	ch, err := d.Channels.FindByID(channelID)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	policy := loadChannelGroupSyncPolicy(c.Request.Context(), d, channelID)
	dryRun := strings.HasSuffix(c.FullPath(), "/preview")
	// Preview accepts an optional draft policy in the JSON body so operators can
	// preview unsaved edits without mutating the stored DB policy.
	if dryRun && c.Request.Body != nil {
		var draft channelGroupSyncPolicyInput
		if bErr := c.ShouldBindJSON(&draft); bErr == nil {
			normalized, nErr := normalizeChannelGroupSyncPolicy(draft, channelID)
			if nErr != nil {
				fail(c, http.StatusBadRequest, nErr)
				return
			}
			policy = normalized
		} else if !errors.Is(bErr, io.EOF) {
			fail(c, http.StatusBadRequest, bErr)
			return
		}
	}
	if !dryRun {
		if rejectIfSub2WriteDisabled(c) {
			return
		}
	}
	unlock := lockChannelGroupSync(channelID)
	defer unlock()
	res, err := reconcileChannelUpstreamGroups(c.Request.Context(), d, *ch, policy, dryRun)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if !dryRun && (policy.AutoRenameKeys || policy.AutoCleanupStaleAccounts) {
		runChannelAutoMaintenance(c.Request.Context(), d, *ch, policy, &res)
	}
	if !dryRun {
		saveChannelGroupSyncResult(c.Request.Context(), d, channelID, res, true)
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// RunScheduledUpstreamGroupSync runs enabled per-channel group sync policies
// from the periodic autopilot cycle. In observe mode it records a preview only;
// in apply mode it provisions missing groups and updates last_result_json.
func RunScheduledUpstreamGroupSync(ctx context.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		return
	}
	var policies []storage.OHLaoChannelGroupSyncPolicy
	if err := d.DB.WithContext(ctx).Where("enabled = ?", true).Find(&policies).Error; err != nil {
		return
	}
	for _, policy := range policies {
		ch, err := d.Channels.FindByID(policy.ChannelID)
		if err != nil || ch == nil || ch.ArchivedAt != nil || !ch.MonitorEnabled {
			continue
		}
		if strings.TrimSpace(ch.InstanceID) != "" && strings.TrimSpace(ch.InstanceID) != "main" {
			continue
		}
		if policy.IntervalMinutes > 0 && policy.LastRunAt != nil {
			if time.Since(*policy.LastRunAt) < time.Duration(policy.IntervalMinutes)*time.Minute {
				continue
			}
		}
		dryRun := policy.Mode != channelGroupSyncModeApply
		if !dryRun && sub2api.WriteDisabled() {
			// Record skip reason without advancing LastRunAt so lifting the write lock
			// is not throttled by IntervalMinutes.
			saveChannelGroupSyncResult(ctx, d, policy.ChannelID, channelGroupSyncResult{
				DryRun:        true,
				ChannelID:     policy.ChannelID,
				Items:         []channelGroupSyncItem{},
				RanAt:         time.Now(),
				SkippedReason: "write_disabled",
			}, false)
			continue
		}
		unlock := lockChannelGroupSync(policy.ChannelID)
		res, err := reconcileChannelUpstreamGroups(ctx, d, *ch, policy, dryRun)
		if err == nil && !dryRun && (policy.AutoRenameKeys || policy.AutoCleanupStaleAccounts) {
			runChannelAutoMaintenance(ctx, d, *ch, policy, &res)
		}
		unlock()
		if err != nil {
			continue
		}
		saveChannelGroupSyncResult(ctx, d, policy.ChannelID, res, true)
	}
}
