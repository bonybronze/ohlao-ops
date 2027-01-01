package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/notify"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"github.com/ohlao/ohlao-ops/backend/sub2api"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func isAutopilotRecordNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func upsertGroupSupplyContract(ctx context.Context, db *gorm.DB, rec *storage.OHLaoGroupSupplyContract) error {
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"group_name", "platform", "capability_tags_json", "required_models_json", "price_mode", "manual_sell_rate",
			"min_available", "min_unique_providers", "min_net_margin_pct",
			"hourly_loss_cap_usd", "standby_auto_promote", "priority_order_locked", "operator_locked_until", "updated_at",
		}),
	}).Create(rec).Error
}

// OHLaoAutopilotPolicy defines the unmanned stop-loss, redundancy, and safety guardrails.
func loadOHLaoAutopilotPolicy(ctx context.Context, db *gorm.DB) OHLaoAutopilotPolicy {
	def := defaultOHLaoAutopilotPolicy()
	if db == nil {
		return def
	}
	var rec storage.OHLaoAutopilotPolicyRecord
	if err := db.WithContext(ctx).First(&rec, 1).Error; err != nil {
		return def
	}
	if strings.TrimSpace(rec.PolicyJSON) == "" {
		return def
	}
	parsed := def
	if err := json.Unmarshal([]byte(rec.PolicyJSON), &parsed); err != nil {
		return def
	}
	return normalizeOHLaoAutopilotPolicy(parsed)
}

func saveOHLaoAutopilotPolicy(ctx context.Context, db *gorm.DB, in OHLaoAutopilotPolicy) (OHLaoAutopilotPolicy, error) {
	if in.HourlyLossCapUSD > 0 {
		return OHLaoAutopilotPolicy{}, errors.New("小时亏损额度尚未接入实扣账本，不能作为自动止损保护；请使用实测成本熔断阈值")
	}
	if db == nil {
		return OHLaoAutopilotPolicy{}, errors.New("database not configured")
	}
	norm := normalizeOHLaoAutopilotPolicy(in)
	raw, err := json.Marshal(norm)
	if err != nil {
		return OHLaoAutopilotPolicy{}, err
	}
	rec := storage.OHLaoAutopilotPolicyRecord{
		ID:         1,
		PolicyJSON: string(raw),
		UpdatedAt:  time.Now(),
	}
	if err := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"policy_json", "updated_at"}),
	}).Create(&rec).Error; err != nil {
		return OHLaoAutopilotPolicy{}, err
	}
	return norm, nil
}

// OHLaoGroupEconomicsAccount describes a live account inside one Sub2API group.
func groupHasRecentUsage(ctx context.Context, subDB *sql.DB, groupID int64) bool {
	if subDB == nil || groupID <= 0 {
		return false
	}
	var hasUsage bool
	if err := subDB.QueryRowContext(ctx, `select exists(select 1 from usage_logs where group_id = $1 and created_at >= now() - interval '7 days')`, groupID).Scan(&hasUsage); err != nil {
		return false
	}
	return hasUsage
}

func reconcileStalePatrolPendingActions(
	ctx context.Context,
	db *gorm.DB,
	now time.Time,
	activeMatrixDedupKeys map[string]bool,
	activeMatrixGroupTags map[int64][]string,
) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var pending []storage.OHLaoAutopilotAction
	if err := db.WithContext(ctx).
		Where("status = ? AND kind IN ?", autopilotStatusPending, []string{
			autopilotKindPriorityInverted,
			autopilotKindCostDragAccount,
			autopilotKindSingleProviderRisk,
			autopilotKindModelDrift,
			autopilotKindArbitrage,
		}).
		Find(&pending).Error; err != nil {
		return 0, err
	}
	var resolved int64
	for _, act := range pending {
		reason := ""
		if act.Kind == autopilotKindArbitrage {
			if act.GroupID > 0 {
				tags, ok := activeMatrixGroupTags[act.GroupID]
				if !ok {
					reason = "target_group_inactive"
				} else {
					var payload struct {
						UpstreamGroup string `json:"upstream_group"`
					}
					_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &payload)
					if strings.TrimSpace(payload.UpstreamGroup) != "" && !capabilityTagsCompatible(tags, inferCapabilityTags(payload.UpstreamGroup, "")) {
						reason = "capability_tags_incompatible"
					}
				}
			}
		} else if !activeMatrixDedupKeys[act.DedupKey] {
			reason = "condition_cleared_on_patrol"
		}
		if reason == "" {
			continue
		}
		afterRaw, _ := json.Marshal(map[string]any{"reason": reason})
		tx := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
			Where("id = ? AND status = ?", act.ID, autopilotStatusPending).
			Updates(map[string]any{
				"status":     autopilotStatusResolved,
				"after_json": string(afterRaw),
				"updated_at": now,
			})
		if tx.Error != nil {
			return resolved, tx.Error
		}
		resolved += tx.RowsAffected
	}
	return resolved, nil
}

func checkAutopilotBlastRadius(ctx context.Context, opsDB *gorm.DB, policy OHLaoAutopilotPolicy) (int64, bool) {
	if opsDB == nil {
		return 0, true
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	var cnt int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("(automatic = ? OR status = ?) AND kind NOT IN ? AND applied_at >= ?",
			true, autopilotStatusAutoApplied, []string{autopilotKindRateGuardPaused, autopilotKindRateGuardRecovered}, cutoff).
		Count(&cnt).Error; err != nil {
		return 0, true
	}
	var unresolved int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
		return cnt, true
	}
	return cnt, unresolved > 0 || int(cnt) >= policy.BlastRadiusMaxPer10m
}

func upsertAutopilotAction(ctx context.Context, opsDB *gorm.DB, action *storage.OHLaoAutopilotAction) (created bool, err error) {
	if opsDB == nil || action == nil {
		return false, nil
	}
	now := time.Now()
	if action.CreatedAt.IsZero() {
		action.CreatedAt = now
	}
	action.UpdatedAt = now
	if action.ActionPayloadJSON == "" {
		action.ActionPayloadJSON = "{}"
	}
	if action.BeforeJSON == "" {
		action.BeforeJSON = "{}"
	}
	if action.AfterJSON == "" {
		action.AfterJSON = "{}"
	}
	// Deduplicate active pending actions by DedupKey so periodic runs refresh instead of spamming.
	if action.Status == autopilotStatusPending && strings.TrimSpace(action.DedupKey) != "" {
		var existing storage.OHLaoAutopilotAction
		err := opsDB.WithContext(ctx).
			Where("dedup_key = ? AND status = ?", action.DedupKey, autopilotStatusPending).
			First(&existing).Error
		if err == nil {
			existing.Kind = action.Kind
			existing.Severity = action.Severity
			existing.Title = action.Title
			existing.Summary = action.Summary
			existing.DeepLink = action.DeepLink
			existing.EstimatedImpact = action.EstimatedImpact
			if action.Kind == autopilotKindSingleProviderRisk {
				existing.AccountID = action.AccountID
				existing.ChannelID = action.ChannelID
				existing.UpstreamKeyID = action.UpstreamKeyID
			}
			existing.ActionPayloadJSON = action.ActionPayloadJSON
			existing.UpdatedAt = now
			return false, opsDB.WithContext(ctx).Save(&existing).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	// 「一键清理 / 忽略」后的静默期内，同一 dedup_key 不再重新生成。
	if strings.TrimSpace(action.DedupKey) != "" && action.Status == autopilotStatusPending {
		var muted storage.OHLaoAutopilotAction
		err := opsDB.WithContext(ctx).
			Where("dedup_key = ? AND status IN ? AND dismissed_until IS NOT NULL AND dismissed_until > ?",
				action.DedupKey, []string{autopilotStatusDismissed, autopilotStatusExpired}, now).
			Order("dismissed_until desc").Limit(1).Find(&muted).Error
		if err == nil && muted.ID > 0 {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	if action.ID > 0 {
		action.Automatic = true
		return false, opsDB.WithContext(ctx).Save(action).Error
	}
	if err := opsDB.WithContext(ctx).Create(action).Error; err != nil {
		return false, err
	}
	return true, nil
}

// syncEffectiveCostsToSub2API writes verified effective upstream cost ratios back to
// Sub2API accounts.rate_multiplier so Sub2API's millisecond profit_control gate uses live costs.
func syncEffectiveCostsToSub2API(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	writer sub2api.Writer,
	items []ohlaoRateMonitorItem,
	policy OHLaoAutopilotPolicy,
) int {
	if d == nil || d.DB == nil || subDB == nil || writer == nil || sub2api.WriteDisabled() {
		return 0
	}
	extWriter, ok := writer.(sub2api.ExtendedWriter)
	if !ok {
		return 0
	}
	_, tripped := checkAutopilotBlastRadius(ctx, d.DB, policy)
	if tripped {
		return 0
	}

	// Pick worst (highest) observed effective cost per account across its observed channel items.
	type costCandidate struct {
		AccountID   int64
		AccountName string
		ChannelID   uint
		ChannelName string
		EffCost     float64
	}
	bestByAccount := map[int64]costCandidate{}
	protectedAccounts := map[int64]bool{}
	for _, item := range items {
		locked, err := autopilotGroupLocked(ctx, d.DB, item.LocalGroupID)
		if err != nil {
			return 0
		}
		if locked || item.RateGuardExempt {
			protectedAccounts[item.AccountID] = true
		}
	}
	for _, item := range items {
		if protectedAccounts[item.AccountID] || item.AccountID <= 0 || !item.Matched || !item.ChannelMonitorEnabled || item.RateGuardExempt {
			continue
		}
		eff := effectiveCostForGuard(item)
		if eff <= 0 {
			continue
		}
		eff = math.Round(eff*10000) / 10000
		if cur, exists := bestByAccount[item.AccountID]; !exists || eff > cur.EffCost {
			bestByAccount[item.AccountID] = costCandidate{
				AccountID:   item.AccountID,
				AccountName: item.AccountName,
				ChannelID:   item.ChannelID,
				ChannelName: item.ChannelName,
				EffCost:     eff,
			}
		}
	}
	if len(bestByAccount) == 0 {
		return 0
	}

	// Load current Sub2API accounts.rate_multiplier for diffing.
	curRates := map[int64]float64{}
	rows, err := subDB.QueryContext(ctx, `select id, coalesce(rate_multiplier, 0) from accounts where deleted_at is null and type = 'apikey'`)
	if err != nil {
		return 0
	}
	for rows.Next() {
		var aid int64
		var rate float64
		if rows.Scan(&aid, &rate) == nil {
			curRates[aid] = rate
		}
	}
	rows.Close()

	synced := 0
	for aid, cand := range bestByAccount {
		cur, exists := curRates[aid]
		if !exists {
			continue
		}
		if math.Abs(cur-cand.EffCost) < 0.001 {
			continue
		}
		_, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy)
		if blastTripped {
			dispatchBlastRadiusBreakerAlert(ctx, d, policy)
			break
		}
		reason := fmt.Sprintf("autopilot sync effective cost %.4f -> %.4f (%s)", cur, cand.EffCost, cand.ChannelName)
		reservationID, err := reserveAutopilotMutation(ctx, d.DB, aid, 0, "sync_account_cost", map[string]any{"rate_multiplier": cur})
		if err != nil {
			break
		}
		if _, err := extWriter.SetAccountRateMultiplier(ctx, aid, cand.EffCost, reason); err != nil {
			continue
		}
		now := time.Now()
		beforeBytes, _ := json.Marshal(map[string]any{"rate_multiplier": cur})
		afterBytes, _ := json.Marshal(map[string]any{"rate_multiplier": cand.EffCost})
		payloadBytes, _ := json.Marshal(map[string]any{"op": "sync_account_cost", "account_id": aid, "target_rate": cand.EffCost})
		_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
			ID:                reservationID,
			DedupKey:          fmt.Sprintf("cost_synced:%d", aid),
			Kind:              autopilotKindCostSynced,
			Severity:          notify.SeverityP2,
			Status:            autopilotStatusAutoApplied,
			Title:             fmt.Sprintf("自动回写成本倍率：%s (%.4f → %.4f)", emptyAsDash(cand.AccountName), cur, cand.EffCost),
			Summary:           fmt.Sprintf("来源渠道 %s 折后有效倍率更新，已同步至 Sub2API 供毫秒利润门实时消费。", emptyAsDash(cand.ChannelName)),
			DeepLink:          fmt.Sprintf("/rates?account_id=%d", aid),
			ChannelID:         cand.ChannelID,
			ChannelName:       cand.ChannelName,
			AccountID:         aid,
			AccountName:       cand.AccountName,
			ActionPayloadJSON: string(payloadBytes),
			BeforeJSON:        string(beforeBytes),
			AfterJSON:         string(afterBytes),
			CanRollback:       true,
			AppliedAt:         &now,
		})
		synced++
	}
	return synced
}

// buildOHLaoGroupEconomicsMatrix computes the real-time Profit & Redundancy Health Matrix across all active Sub2API groups.
func buildOHLaoGroupEconomicsMatrix(
	ctx context.Context,
	opsDB *gorm.DB,
	subDB *sql.DB,
	policy OHLaoAutopilotPolicy,
) ([]OHLaoGroupEconomicsRow, error) {
	if subDB == nil {
		return []OHLaoGroupEconomicsRow{}, errors.New("sub2api database unavailable")
	}

	// Load group supply contracts & upstream key snapshots from OPS DB.
	contractsByGroup := map[int64]storage.OHLaoGroupSupplyContract{}
	keySnapshots := []storage.OHLaoUpstreamKeySnapshot{}
	channelDiscountByHost := map[string]float64{}
	channelMetaByHost := map[string]storage.Channel{}
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	if opsDB != nil {
		var contracts []storage.OHLaoGroupSupplyContract
		if err := opsDB.WithContext(ctx).Find(&contracts).Error; err != nil {
			return nil, err
		}
		for _, ct := range contracts {
			contractsByGroup[ct.GroupID] = ct
		}
		if err := storage.InstanceRows(opsDB.WithContext(ctx), "main").Where("upstream_status = 1 AND missing_streak = 0 AND health_flag NOT IN ?", []string{"disabled", "removed"}).Find(&keySnapshots).Error; err != nil {
			return nil, err
		}
		var channels []storage.Channel
		if opsDB.WithContext(ctx).Where("instance_id = ? AND archived_at IS NULL", "main").Find(&channels).Error == nil {
			for _, ch := range channels {
				qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
				factor := effectiveChannelDiscountRate(ch.DiscountRate)
				if localQuotaCNY > 0 {
					factor = qRate / localQuotaCNY
				}
				if h := providerHostFromURL(ch.SiteURL, ""); h != "" {
					channelDiscountByHost[h] = factor
					channelMetaByHost[h] = ch
				}
				if strings.TrimSpace(ch.URLAliasesJSON) != "" {
					var aliases []string
					if json.Unmarshal([]byte(ch.URLAliasesJSON), &aliases) == nil {
						for _, al := range aliases {
							if h := providerHostFromURL(al, ""); h != "" {
								channelDiscountByHost[h] = factor
								channelMetaByHost[h] = ch
							}
						}
					}
				}
			}
		}
	}

	// Query active Sub2API groups.
	groups := make([]ohlaoAutopilotSubGroup, 0)
	allowlistExpr := "'{}'"
	if gExists, gReadable, gTable, gErr := probeSub2TableColumns(ctx, subDB, "groups", "model_allowlist"); gErr != nil {
		return nil, translateSub2DBError(gErr)
	} else if !gTable {
		return nil, errors.New("主站数据库缺少 groups 表")
	} else if gExists["model_allowlist"] {
		if !gReadable["model_allowlist"] {
			return nil, errors.New("主站数据库只读权限不足：缺少 groups(model_allowlist) 的 SELECT 权限，请在系统设置运行只读权限自检")
		}
		allowlistExpr = "coalesce(model_allowlist::text, '{}')"
	}
	gRows, err := subDB.QueryContext(ctx, `
		select id, coalesce(name, ''), coalesce(platform, ''), coalesce(rate_multiplier, 0),
		       coalesce(description, ''), coalesce(sort_order, 0), `+allowlistExpr+`
		from groups
		where deleted_at is null and status = 'active'
		order by platform asc, sort_order asc, id asc
	`)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	for gRows.Next() {
		var g ohlaoAutopilotSubGroup
		if gRows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate, &g.Description, &g.SortOrder, &g.Allowlist) != nil {
			gRows.Close()
			return nil, errors.New("无法读取分组模型规则")
		}
		groups = append(groups, g)
	}
	if err := gRows.Err(); err != nil {
		gRows.Close()
		return nil, translateSub2DBError(err)
	}
	gRows.Close()
	demand := loadSupplyDemand(ctx, subDB)
	overrides, overrideReason := loadSupplyOverrides(ctx, subDB)
	history := loadSupplyHistory(ctx, subDB)
	passthroughSQL, err := buildSupplyPassthroughSQL(ctx, subDB)
	if err != nil {
		return nil, err
	}
	// Query active schedulable account-group memberships.
	accountsByGroup := map[int64][]OHLaoGroupEconomicsAccount{}
	mRows, err := subDB.QueryContext(ctx, `
		select ag.group_id, a.id, coalesce(a.name, ''), coalesce(a.type, ''),
		       coalesce(a.priority, 100), coalesce(ag.priority, a.priority, 100),
		       coalesce(a.rate_multiplier, 0),
		       coalesce(a.credentials->>'base_url', ''),
		       coalesce(a.credentials->'model_mapping','{}'::jsonb)::text,
               `+passthroughSQL+`
        from account_groups ag
		join accounts a on a.id = ag.account_id
		where a.deleted_at is null
		  and a.status = 'active'
		  and a.schedulable = true
		  and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= now())
		  and (a.rate_limit_reset_at is null or a.rate_limit_reset_at <= now())
		  and (a.overload_until is null or a.overload_until <= now())
		order by ag.group_id asc, ag.priority asc, a.id asc
	`)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	for mRows.Next() {
		var gid int64
		var acc OHLaoGroupEconomicsAccount
		var baseURL, rawMapping string
		var unrestricted bool
		if err := mRows.Scan(&gid, &acc.AccountID, &acc.AccountName, &acc.AccountType, &acc.Priority, &acc.GroupPriority, &acc.RateMultiplier, &baseURL, &rawMapping, &unrestricted); err != nil {
			mRows.Close()
			return nil, err
		}
		acc.mapping = decodeSupplyMapping(rawMapping, unrestricted)
		acc.ModelMappingCount = len(acc.mapping)
		acc.ProviderHost = providerHostFromURL(baseURL, "")
		eff := acc.RateMultiplier
		if factor, ok := channelDiscountByHost[acc.ProviderHost]; ok && factor > 0 && acc.AccountType == "apikey" {
			// If account.rate_multiplier is already synced to effective cost, avoid double-discounting
			// by only applying discount when it hasn't been discounted below 1.0, or keeping rate_multiplier directly.
			if ch, chOk := channelMetaByHost[acc.ProviderHost]; chOk {
				acc.ChannelID = ch.ID
				acc.ChannelName = ch.Name
				acc.ProviderHost = providerHostFromURL(ch.SiteURL, acc.AccountType)
			}
		}
		acc.EffectiveCost = math.Round(eff*10000) / 10000
		accountsByGroup[gid] = append(accountsByGroup[gid], acc)
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return nil, err
	}
	mRows.Close()

	candidateAccounts, err := loadChannelKeyAccountRows(ctx, subDB)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	eligibleStandby := map[int64]ohlaoAccountKeyBaseline{}
	eligibleRows, err := subDB.QueryContext(ctx, `select a.id,coalesce(a.credentials->'model_mapping','{}'::jsonb)::text,`+passthroughSQL+` from accounts a
 where deleted_at is null and status='active' and schedulable=true and type='apikey'
		and (temp_unschedulable_until is null or temp_unschedulable_until<=now())
		and (rate_limit_reset_at is null or rate_limit_reset_at<=now())
		and (overload_until is null or overload_until<=now())`)
	if err != nil {
		return nil, translateSub2DBError(err)
	}
	eligibleIDs := map[int64]supplyMapping{}
	for eligibleRows.Next() {
		var id int64
		var raw string
		var unrestricted bool
		if err := eligibleRows.Scan(&id, &raw, &unrestricted); err != nil {
			eligibleRows.Close()
			return nil, err
		}
		eligibleIDs[id] = decodeSupplyMapping(raw, unrestricted)
	}
	if err := eligibleRows.Err(); err != nil {
		eligibleRows.Close()
		return nil, err
	}
	eligibleRows.Close()
	for _, a := range candidateAccounts {
		if _, ok := eligibleIDs[a.Baseline.ID]; ok {
			eligibleStandby[a.Baseline.ID] = a.Baseline
		}
	}

	return computeOHLaoGroupEconomicsRows(ohlaoGroupEconomicsInput{
		policy:            policy,
		groups:            groups,
		contractsByGroup:  contractsByGroup,
		keySnapshots:      keySnapshots,
		channelMetaByHost: channelMetaByHost,
		demand:            demand,
		overrides:        overrides,
		overrideReason:   overrideReason,
		history:          history,
		accountsByGroup:  accountsByGroup,
		eligibleIDs:      eligibleIDs,
		eligibleStandby:  eligibleStandby,
		hasRecentUsage: func(groupID int64) bool {
			return groupHasRecentUsage(ctx, subDB, groupID)
		},
	}), nil
}
func runRealCostSurgeBreakerWithPrefetch(
	ctx context.Context,
	d *Deps,
	subDB *sql.DB,
	_ sub2api.Writer,
	policy OHLaoAutopilotPolicy,
	_ bool,
	prefetchedSnap *ohlaoRealModelPricingSnapshot,
	prefetchedItems []ohlaoRateMonitorItem,
) (trippedCount int, pendingCount int) {
	if d == nil || d.DB == nil || d.Channels == nil || subDB == nil {
		return 0, 0
	}
	defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
	var snap ohlaoRealModelPricingSnapshot
	if prefetchedSnap != nil {
		snap = *prefetchedSnap
	} else {
		rates := ohlaoRealPricingExchangeRates{
			DefaultQuotaCNYRate: defaultQuotaCNY,
			LocalQuotaCNYRate:   localQuotaCNY,
			OfficialUSDCNYRate:  officialUSDCNY,
		}
		loaded, err := buildOHLaoRealModelPricingSnapshot(ctx, d, nil, rates, false)
		if err != nil || !loaded.Sub2APIConnected {
			return 0, 0
		}
		snap = loaded
	}

	items := prefetchedItems
	if items == nil {
		accounts, err := loadOHLaoAccountKeyBaselines(ctx, subDB)
		if err != nil {
			return 0, 0
		}
		exempt, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
		if err != nil {
			return 0, 0
		}
		markOHLaoRateGuardExemptions(accounts, exempt)
		channels, err := d.Channels.ForInstance("main").ListMonitorEnabled()
		if err != nil {
			return 0, 0
		}
		items, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
	}
	keySnapMap := map[string][]storage.OHLaoUpstreamKeySnapshot{}
	for _, item := range items {
		if !item.Matched || !item.ChannelMonitorEnabled || item.RateGuardExempt || !item.Schedulable || item.AccountStatus != "active" {
			continue
		}
		k := fmt.Sprintf("%d:%s", item.ChannelID, strings.ToLower(strings.TrimSpace(item.UpstreamGroup)))
		accJSON, _ := json.Marshal([]int64{item.AccountID})
		groupJSON, _ := json.Marshal([]int64{item.LocalGroupID})
		keySnapMap[k] = append(keySnapMap[k], storage.OHLaoUpstreamKeySnapshot{
			UpstreamKeyID: item.UpstreamKeyID, KeyName: item.AccountName,
			LinkedAccountIDsJSON: string(accJSON), LinkedGroupIDsJSON: string(groupJSON),
		})
	}

	// Load Sub2API group sell rates.
	groupMeta := map[int64]struct {
		Name     string
		SellRate float64
	}{}
	if gRows, err := subDB.QueryContext(ctx, `select id, coalesce(name, ''), coalesce(rate_multiplier, 0) from groups where deleted_at is null and status = 'active'`); err == nil {
		for gRows.Next() {
			var gid int64
			var name string
			var rate float64
			if gRows.Scan(&gid, &name, &rate) == nil {
				groupMeta[gid] = struct {
					Name     string
					SellRate float64
				}{Name: name, SellRate: rate}
			}
		}
		gRows.Close()
	}

	for _, ch := range snap.Channels {
		for _, grp := range ch.Groups {
			key := fmt.Sprintf("%d:%s", ch.ChannelID, strings.ToLower(strings.TrimSpace(grp.GroupName)))
			for _, sample := range grp.CustomerSamples {
				if sample.Requests < policy.RealCostMinSamples || sample.LatestAt.IsZero() {
					continue
				}
				gm, ok := groupMeta[sample.GroupID]
				if !ok {
					continue
				}
				accountName := ""
				for _, ks := range keySnapMap[key] {
					if ks.UpstreamKeyID == sample.UpstreamKeyID && containsAutopilotID(parseJSONInt64Slice(ks.LinkedAccountIDsJSON), sample.AccountID) && containsAutopilotID(parseJSONInt64Slice(ks.LinkedGroupIDsJSON), sample.GroupID) {
						accountName = ks.KeyName
						break
					}
				}
				if accountName == "" || localQuotaCNY <= 0 || ch.EffectiveQuotaCNYRate <= 0 {
					continue
				}
				hint := sampleCostHint(sample, storage.Channel{ID: ch.ChannelID, Name: ch.ChannelName}, accountName, gm.Name, grp.GroupName, ch.EffectiveQuotaCNYRate, localQuotaCNY, policy)
				effectiveKind := ""
				if hint != nil {
					effectiveKind = hint.Kind
				}
				if created, err := persistSampleCostHint(ctx, d.DB, ch.ChannelID, sample, effectiveKind, hint); err == nil && created {
					pendingCount++
				}
			}
		}
	}
	return trippedCount, pendingCount
}

// expireStaleAutopilotActions 归档长时间没有被更新的 pending 建议。
// 这些建议往往条件已变化、也没有人处理，继续留在待办箱只会让队列越来越吵。
func expireStaleAutopilotActions(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	if db == nil {
		return 0, nil
	}
	res := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ? AND updated_at < ?", autopilotStatusPending, now.Add(-autopilotStalePendingDuration)).
		Updates(map[string]any{
			"status":     autopilotStatusExpired,
			"updated_at": now,
			"after_json": `{"reason":"stale_pending_expired"}`,
		})
	return res.RowsAffected, res.Error
}

func autopilotGroupLocked(ctx context.Context, db *gorm.DB, groupID int64) (bool, error) {
	if db == nil {
		return false, errors.New("autopilot database unavailable")
	}
	if !db.Migrator().HasTable(&storage.OHLaoGroupSupplyContract{}) {
		return false, nil
	}
	var count int64
	err := db.WithContext(ctx).Model(&storage.OHLaoGroupSupplyContract{}).Where("group_id = ? AND operator_locked_until > ?", groupID, time.Now()).Count(&count).Error
	return count > 0, err
}

// failed HTTP request remains "applying" for reconciliation and still consumes
// the blast budget; it must never become an unaudited automatic retry.
func reserveAutopilotMutation(ctx context.Context, db *gorm.DB, accountID, groupID int64, op string, before map[string]any) (uint, error) {
	p := loadOHLaoAutopilotPolicy(ctx, db)
	if _, tripped := checkAutopilotBlastRadius(ctx, db, p); tripped {
		return 0, errors.New("autopilot mutation budget unavailable or exhausted")
	}
	var unresolved int64
	if err := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
		return 0, err
	}
	if unresolved > 0 {
		return 0, errors.New("an earlier automatic mutation requires reconciliation")
	}
	payload, _ := json.Marshal(map[string]any{"op": op, "account_id": accountID, "group_id": groupID})
	beforeJSON, _ := json.Marshal(before)
	now := time.Now()
	a := storage.OHLaoAutopilotAction{Automatic: true, Status: "applying", Kind: op,
		Title: "自动写入结果待核对", Summary: "已记录原状态；结果未确认前冻结后续自动写入，请核对实际状态后处理。",
		AccountID: accountID, GroupID: groupID, AppliedAt: &now, CreatedAt: now, UpdatedAt: now,
		ActionPayloadJSON: string(payload), BeforeJSON: string(beforeJSON), AfterJSON: "{}"}
	if err := db.WithContext(ctx).Create(&a).Error; err != nil {
		return 0, err
	}
	return a.ID, nil
}

// Save manual intent before contacting Sub2API too: an HTTP timeout or failed
// final audit write must not turn a completed mutation back into a retryable action.
func beginOperatorAutopilotMutation(ctx context.Context, db *gorm.DB, act *storage.OHLaoAutopilotAction, before map[string]any) error {
	if before != nil {
		raw, err := json.Marshal(before)
		if err != nil {
			return err
		}
		act.BeforeJSON = string(raw)
	}
	act.Status = "applying"
	act.CanRollback = false
	act.UpdatedAt = time.Now()
	return db.WithContext(ctx).Save(act).Error
}
