package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// upstreamErrorInsight translates raw Sub2API/upstream errors into operator
// friendly Chinese labels plus an explicit recommended next action. It never
// deletes anything by itself; callers use CleanupCandidate only to annotate
// safe-to-clean suggestions.
type upstreamErrorInsight struct {
	Class             string `json:"class"`
	Title             string `json:"title"`
	Advice            string `json:"advice"`
	RecommendedAction string `json:"recommended_action"`
	ShouldCleanup     bool   `json:"should_cleanup"`
}

func classifyUpstreamAccountError(status int, message string) *upstreamErrorInsight {
	msg := strings.ToLower(strings.TrimSpace(message))
	if status == 0 && msg == "" {
		return nil
	}
	hasAny := func(needles ...string) bool {
		for _, n := range needles {
			if strings.Contains(msg, strings.ToLower(n)) {
				return true
			}
		}
		return false
	}
	mk := func(class, title, advice, action string, cleanup bool) *upstreamErrorInsight {
		return &upstreamErrorInsight{Class: class, Title: title, Advice: advice, RecommendedAction: action, ShouldCleanup: cleanup}
	}

	// Explicit upstream-group removal is stronger evidence than a generic 404.
	if hasAny("group not found", "group does not exist", "分组不存在", "分组已删除", "no such group", "分组已被删除", "group_deleted") {
		return mk("upstream_group_removed", "上游分组已不存在", "上游已删除该分组，当前密钥/账号无法继续使用，可清理对应密钥和账号。", "cleanup", true)
	}
	if hasAny("insufficient balance", "insufficient_balance", "余额不足", "quota exceeded", "quota_exhausted", "额度不足", "quota is not enough", "余额不够") {
		return mk("insufficient_balance", "上游余额/额度不足", "上游分组仍存在，账号因余额或额度不足返回 403；建议保留账号等待上游充值，或更换新 Key 后恢复。", "retain_wait_upstream", false)
	}
	if status == 401 || hasAny("invalid api key", "incorrect api key", "invalid_api_key", "unauthorized", "无效的令牌", "令牌已过期", "token expired", "authentication failed", "invalid token", "api key 无效") {
		return mk("auth_invalid", "密钥无效或认证失败（401）", "上游 Key 失效、被禁用或凭证不匹配；请核验上游 Key 状态，必要时重新建 Key 并同步账号。", "replace_key", false)
	}
	if status == 403 || hasAny("forbidden", "permission denied", "access denied", "无权限", "禁止访问") {
		return mk("forbidden", "上游拒绝访问（403）", "优先核对上游 Key 权限、IP 白名单或余额；若错误信息明确为余额不足请按余额不足处理。", "manual_check", false)
	}
	if status == 404 || hasAny("model not found", "model_not_found", "no available channel", "models not found", "模型不存在", "无可用渠道", "not found") {
		return mk("model_unavailable", "模型或接口不存在（404）", "上游分组可能不支持该模型，或 base_url/模型映射配置有误；建议核对模型列表与分组映射。", "check_model_mapping", false)
	}
	if status == 429 || hasAny("rate limit", "too many requests", "rate_limit", "请求过于频繁", "限流") {
		return mk("rate_limited", "触发上游限流（429）", "上游限流或并发过高，账号仍有效；建议保留账号，等待冷却或降低并发/优先级。", "retain_wait_upstream", false)
	}
	if status == 408 || hasAny("timeout", "timed out", "deadline exceeded", "context deadline", "超时") {
		return mk("upstream_timeout", "上游请求超时", "上游响应超时或网络抖动；建议保留账号并观察，持续失败时检查上游网络与 base_url。", "retain_wait_upstream", false)
	}
	if status >= 500 && status <= 599 {
		return mk("upstream_server_error", fmt.Sprintf("上游服务异常（%d）", status), "上游网关/服务端故障（5xx），分组通常仍然存在；先保留账号等待上游恢复，持续大量失败再降权。", "retain_wait_upstream", false)
	}
	if status == 400 || status == 422 || hasAny("invalid request", "bad request", "invalid parameter", "参数错误", "invalid model") {
		return mk("bad_request", "请求参数错误（400/422）", "上游拒绝了请求参数或模型配置；请检查模型名、请求格式及账号映射。", "check_config", false)
	}
	if hasAny("connection refused", "connection reset", "eof", "no such host", "dns", "tls", "network is unreachable", "连接被拒绝", "连接重置") {
		return mk("network_error", "网络连接异常", "无法连接上游或连接被中断；先保留账号，检查上游 base_url、代理与网络连通性。", "retain_wait_upstream", false)
	}
	statusLabel := "未知错误"
	if status > 0 {
		statusLabel = fmt.Sprintf("HTTP %d", status)
	}
	return mk("unknown", "上游账号异常（"+statusLabel+"）", "暂未匹配到已知错误类型；请保留账号，结合上游分组状态与完整报错进一步核验。", "manual_check", false)
}

func upstreamGroupSnapshotKey(groupID int64, name string) string {
	if groupID > 0 {
		return "id:" + strconv.FormatInt(groupID, 10)
	}
	return "name:" + strings.ToLower(strings.TrimSpace(name))
}

func refreshChannelUpstreamGroupCatalog(ctx context.Context, d *Deps, ch storage.Channel, groups []connector.APIKeyGroup) error {
	if d == nil || d.DB == nil {
		return errors.New("database not configured")
	}
	now := time.Now()
	seen := map[string]bool{}
	rows := make([]storage.OHLaoUpstreamGroupSnapshot, 0, len(groups))
	for _, g := range groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		var gid int64
		if g.ID != nil {
			gid = *g.ID
		}
		key := upstreamGroupSnapshotKey(gid, name)
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, storage.OHLaoUpstreamGroupSnapshot{
			ChannelID:    ch.ID,
			ChannelName:  ch.Name,
			GroupID:      gid,
			Name:         name,
			Description:  strings.TrimSpace(g.Description),
			Ratio:        g.Ratio,
			RateVerified: g.RateVerified,
			FirstSeenAt:  now,
			LastSeenAt:   now,
			VerifiedAt:   now,
			UpdatedAt:    now,
		})
	}
	if len(rows) == 0 {
		// Fail-safe: never wipe the cached upstream group catalog on an empty
		// upstream response (transient glitch or permission issue).
		return nil
	}
	return d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing []storage.OHLaoUpstreamGroupSnapshot
		if err := tx.Where("channel_id = ?", ch.ID).Find(&existing).Error; err != nil {
			return err
		}
		firstSeen := map[string]time.Time{}
		oldNameByGroup := map[int64]string{}
		prevNameByGroup := map[int64]string{}
		for _, row := range existing {
			firstSeen[upstreamGroupSnapshotKey(row.GroupID, row.Name)] = row.FirstSeenAt
			if row.GroupID > 0 {
				if row.Name != "" {
					oldNameByGroup[row.GroupID] = row.Name
				}
				if row.PreviousName != "" {
					prevNameByGroup[row.GroupID] = row.PreviousName
				}
			}
		}
		if err := tx.Where("channel_id = ?", ch.ID).Delete(&storage.OHLaoUpstreamGroupSnapshot{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for i := range rows {
			if t, ok := firstSeen[upstreamGroupSnapshotKey(rows[i].GroupID, rows[i].Name)]; ok && !t.IsZero() {
				rows[i].FirstSeenAt = t
			}
			if rows[i].GroupID > 0 {
				if oldName := oldNameByGroup[rows[i].GroupID]; oldName != "" {
					if oldName != rows[i].Name {
						rows[i].PreviousName = oldName
					} else {
						rows[i].PreviousName = prevNameByGroup[rows[i].GroupID]
					}
				}
			}
		}
		return tx.Create(&rows).Error
	})
}

func loadUpstreamGroupSnapshots(ctx context.Context, d *Deps) ([]storage.OHLaoUpstreamGroupSnapshot, error) {
	if d == nil || d.DB == nil {
		return nil, nil
	}
	var rows []storage.OHLaoUpstreamGroupSnapshot
	if err := storage.InstanceRows(d.DB.WithContext(ctx), contextOwner(ctx)).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

type upstreamGroupLookup struct {
	hasCatalog bool
	byChannel  map[uint]map[string]storage.OHLaoUpstreamGroupSnapshot
	verifiedAt map[uint]time.Time
}

func buildUpstreamGroupLookup(rows []storage.OHLaoUpstreamGroupSnapshot) upstreamGroupLookup {
	out := upstreamGroupLookup{
		byChannel:  map[uint]map[string]storage.OHLaoUpstreamGroupSnapshot{},
		verifiedAt: map[uint]time.Time{},
	}
	for _, row := range rows {
		out.hasCatalog = true
		m := out.byChannel[row.ChannelID]
		if m == nil {
			m = map[string]storage.OHLaoUpstreamGroupSnapshot{}
			out.byChannel[row.ChannelID] = m
		}
		m[upstreamGroupSnapshotKey(row.GroupID, row.Name)] = row
		m[upstreamGroupSnapshotKey(0, row.Name)] = row
		if row.VerifiedAt.After(out.verifiedAt[row.ChannelID]) {
			out.verifiedAt[row.ChannelID] = row.VerifiedAt
		}
	}
	return out
}

func (l upstreamGroupLookup) lookup(channelID uint, groupID int64, groupName string) (storage.OHLaoUpstreamGroupSnapshot, bool, bool) {
	channelRows := l.byChannel[channelID]
	if len(channelRows) == 0 {
		return storage.OHLaoUpstreamGroupSnapshot{}, false, false
	}
	if groupID > 0 {
		if row, ok := channelRows[upstreamGroupSnapshotKey(groupID, "")]; ok {
			return row, true, true
		}
	}
	name := strings.TrimSpace(groupName)
	if name != "" {
		if row, ok := channelRows[upstreamGroupSnapshotKey(0, name)]; ok {
			return row, true, true
		}
	}
	return storage.OHLaoUpstreamGroupSnapshot{}, false, true
}

func enrichSchedulerUpstreamStatus(ctx context.Context, d *Deps, items []ohlaoSchedulerAccount) {
	if d == nil || d.DB == nil || len(items) == 0 {
		return
	}
	var snaps []storage.OHLaoUpstreamKeySnapshot
	if err := storage.InstanceRows(d.DB.WithContext(ctx), contextOwner(ctx)).Find(&snaps).Error; err != nil {
		return
	}
	groupRows, _ := loadUpstreamGroupSnapshots(ctx, d)
	lookup := buildUpstreamGroupLookup(groupRows)
	byAccount := map[int64]storage.OHLaoUpstreamKeySnapshot{}
	for _, s := range snaps {
		for _, aid := range parseJSONInt64Slice(s.LinkedAccountIDsJSON) {
			if aid > 0 {
				byAccount[aid] = s
			}
		}
	}
	for i := range items {
		acc := &items[i]
		status := 0
		if acc.LatestErrorStatus != nil {
			status = int(*acc.LatestErrorStatus)
		}
		errMsg := acc.LatestErrorMessage
		if errMsg == "" {
			errMsg = acc.ErrorMessage
		}
		if insight := classifyUpstreamAccountError(status, errMsg); insight != nil {
			acc.ErrorClass = insight.Class
			acc.ErrorTitle = insight.Title
			acc.ErrorAdvice = insight.Advice
			acc.RecommendedAction = insight.RecommendedAction
		}
		snap, ok := byAccount[acc.ID]
		if !ok {
			acc.UpstreamGroupStatus = "not_linked"
			if acc.RecommendedAction == "" && acc.Status != "active" {
				acc.RecommendedAction = "manual_check"
			}
			continue
		}
		acc.UpstreamChannelID = snap.ChannelID
		acc.UpstreamChannelName = snap.ChannelName
		acc.UpstreamKeyID = snap.UpstreamKeyID
		acc.UpstreamKeyName = snap.KeyName
		acc.UpstreamGroup = snap.UpstreamGroup
		acc.UpstreamGroupID = snap.UpstreamGroupID
		acc.UpstreamKeyHealth = snap.HealthFlag
		switch snap.UpstreamStatus {
		case -1:
			acc.UpstreamKeyStatus = "removed"
		case 2, 3:
			acc.UpstreamKeyStatus = "disabled"
		default:
			acc.UpstreamKeyStatus = "enabled"
		}
		row, exists, cataloged := lookup.lookup(snap.ChannelID, snap.UpstreamGroupID, snap.UpstreamGroup)
		if !cataloged {
			acc.UpstreamGroupStatus = "unknown"
			acc.UpstreamStatusSource = "尚未校验上游分组"
		} else if exists {
			currentName := strings.TrimSpace(row.Name)
			recordedName := strings.TrimSpace(snap.UpstreamGroup)
			acc.UpstreamGroupCurrent = currentName
			t := row.VerifiedAt
			if t.IsZero() {
				t = row.UpdatedAt
			}
			if !t.IsZero() {
				acc.UpstreamVerifiedAt = &t
			}
			oldName := ""
			// Only report "renamed" when the key's recorded group name differs
			// from the current catalog name, or when the key was created before
			// the rename and still matches PreviousName. Newly created keys whose
			// recordedName already equals currentName must report "exists".
			if recordedName != "" && currentName != "" && !strings.EqualFold(recordedName, currentName) {
				oldName = recordedName
			} else if recordedName == "" && strings.TrimSpace(row.PreviousName) != "" && !strings.EqualFold(strings.TrimSpace(row.PreviousName), currentName) {
				oldName = strings.TrimSpace(row.PreviousName)
			}
			if currentName != "" && oldName != "" && !strings.EqualFold(currentName, oldName) {
				// Group ID still resolves, but the upstream group was renamed. The
				// key/account was originally provisioned for the old name, so
				// reporting a plain "exists" hides a real drift (renamed groups
				// often also changed their models/ratio).
				acc.UpstreamGroup = oldName
				acc.UpstreamGroupStatus = "renamed"
				acc.UpstreamStatusSource = "上游分组目录（已改名）"
				note := fmt.Sprintf("上游分组 #%d 已从「%s」改名为「%s」", snap.UpstreamGroupID, oldName, currentName)
				if acc.ErrorAdvice == "" {
					acc.ErrorAdvice = note + "，请核对本地账号与密钥是否仍匹配新分组。"
				} else {
					acc.ErrorAdvice += "；" + note
				}
				if acc.ErrorClass == "" {
					acc.RecommendedAction = "manual_check"
					acc.ErrorClass = "upstream_group_renamed"
					acc.ErrorTitle = "上游分组已改名"
				}
			} else {
				acc.UpstreamGroupStatus = "exists"
				acc.UpstreamStatusSource = "上游分组目录"
				// Key name is kept separately in upstream_key_name for display.
			}
		} else {
			acc.UpstreamGroupStatus = "removed"
			acc.UpstreamStatusSource = "上游分组目录"
			t := lookup.verifiedAt[snap.ChannelID]
			if !t.IsZero() {
				acc.UpstreamVerifiedAt = &t
			}
			acc.RecommendedAction = "cleanup"
			acc.ErrorClass = "upstream_group_removed"
			acc.ErrorTitle = "上游分组已不存在"
			acc.ErrorAdvice = "上游已删除该分组，可清理对应密钥和账号。"
		}
		if acc.UpstreamKeyStatus == "removed" && acc.UpstreamGroupStatus != "exists" {
			acc.RecommendedAction = "cleanup"
		}
	}
}

// syncChannelGroupCatalogFromKeyHub is called from key-hub sync after groups
// and keys are fetched, keeping the catalog fresh without extra requests.
func syncChannelGroupCatalogFromKeyHub(ctx context.Context, d *Deps, ch storage.Channel, groups []connector.APIKeyGroup, groupsErr error) {
	if groupsErr != nil || len(groups) == 0 {
		return
	}
	_ = refreshChannelUpstreamGroupCatalog(ctx, d, ch, groups)
}

func ohlaoVerifyUpstreamStatus(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("channel service unavailable"))
		return
	}
	ctx := c.Request.Context()
	channels := []storage.Channel{}
	if rawID := strings.TrimSpace(c.Query("channel_id")); rawID != "" {
		id, err := strconv.ParseUint(rawID, 10, 64)
		if err != nil || id == 0 {
			fail(c, http.StatusBadRequest, errors.New("invalid channel_id"))
			return
		}
		ch, err := d.Channels.ForInstance(contextOwner(ctx)).FindByID(uint(id))
		if err != nil {
			fail(c, http.StatusNotFound, err)
			return
		}
		channels = append(channels, *ch)
	} else {
		rows, err := d.Channels.ForInstance(contextOwner(ctx)).ListMonitorEnabled()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		channels = append(channels, rows...)
	}
	type result struct {
		ChannelID   uint      `json:"channel_id"`
		ChannelName string    `json:"channel_name"`
		GroupCount  int       `json:"group_count"`
		Error       string    `json:"error,omitempty"`
		VerifiedAt  time.Time `json:"verified_at"`
	}
	type work struct {
		ch storage.Channel
	}
	jobs := make(chan work, len(channels))
	for _, ch := range channels {
		jobs <- work{ch: ch}
	}
	close(jobs)
	results := make([]result, len(channels))
	indexByID := map[uint]int{}
	for i, ch := range channels {
		indexByID[ch.ID] = i
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for w := 0; w < min(4, len(channels)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				item := result{ChannelID: job.ch.ID, ChannelName: job.ch.Name, VerifiedAt: time.Now()}
				chCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				groups, err := d.ChannelSvc.ListAPIKeyGroups(chCtx, job.ch.ID)
				cancel()
				if err != nil {
					item.Error = err.Error()
				} else if len(groups) == 0 {
					item.Error = "上游返回空分组列表，已保留上次分组快照"
				} else {
					item.GroupCount = len(groups)
					if saveErr := refreshChannelUpstreamGroupCatalog(ctx, d, job.ch, groups); saveErr != nil {
						item.Error = saveErr.Error()
					}
				}
				mu.Lock()
				results[indexByID[job.ch.ID]] = item
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	missing := 0
	for _, r := range results {
		if r.Error != "" {
			missing++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"verified_at": time.Now(),
		"channels":    results,
		"failed":      missing,
	}})
}

// upstreamGroupCoverage computes missing/orphan key coverage for one channel
// from the cached catalog and the key-hub snapshots.
type upstreamGroupCoverage struct {
	UpstreamGroupCount int      `json:"upstream_group_count"`
	CoveredGroupCount  int      `json:"covered_group_count"`
	MissingGroupCount  int      `json:"missing_group_count"`
	MissingGroups      []string `json:"missing_groups"`
	OrphanKeyCount     int      `json:"orphan_key_count"`
	UngroupedKeyCount  int      `json:"ungrouped_key_count"`
}

func computeUpstreamGroupCoverage(channelID uint, snaps []storage.OHLaoUpstreamKeySnapshot, catalogRows []storage.OHLaoUpstreamGroupSnapshot) upstreamGroupCoverage {
	out := upstreamGroupCoverage{MissingGroups: []string{}}
	groups := []storage.OHLaoUpstreamGroupSnapshot{}
	for _, g := range catalogRows {
		if g.ChannelID == channelID {
			groups = append(groups, g)
		}
	}
	out.UpstreamGroupCount = len(groups)
	snapsByChannel := []storage.OHLaoUpstreamKeySnapshot{}
	for _, s := range snaps {
		if s.ChannelID != channelID {
			continue
		}
		if s.UpstreamStatus == -1 || s.HealthFlag == "removed" {
			continue
		}
		snapsByChannel = append(snapsByChannel, s)
	}
	covered := map[string]bool{}
	for _, g := range groups {
		hasKey := false
		for _, s := range snapsByChannel {
			if (g.GroupID > 0 && s.UpstreamGroupID == g.GroupID) || strings.EqualFold(strings.TrimSpace(g.Name), strings.TrimSpace(s.UpstreamGroup)) {
				hasKey = true
				covered[upstreamGroupSnapshotKey(g.GroupID, g.Name)] = true
				break
			}
		}
		if !hasKey {
			out.MissingGroups = append(out.MissingGroups, g.Name)
			out.MissingGroupCount++
		}
	}
	out.CoveredGroupCount = len(covered)
	if len(groups) == 0 {
		return out
	}
	for _, s := range snapsByChannel {
		name := strings.TrimSpace(s.UpstreamGroup)
		if name == "" && s.UpstreamGroupID <= 0 {
			out.UngroupedKeyCount++
			continue
		}
		matched := false
		for _, g := range groups {
			if (g.GroupID > 0 && s.UpstreamGroupID == g.GroupID) || strings.EqualFold(strings.TrimSpace(g.Name), name) {
				matched = true
				break
			}
		}
		if !matched {
			out.OrphanKeyCount++
		}
	}
	return out
}
