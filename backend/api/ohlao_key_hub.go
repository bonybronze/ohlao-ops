package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ohlaoKeyHubItem struct {
	newAPIKeyLink
	ID                  uint      `json:"id"`
	ChannelID           uint      `json:"channel_id"`
	ChannelName         string    `json:"channel_name"`
	ChannelType         string    `json:"channel_type"`
	ChannelBalance      *float64  `json:"channel_balance,omitempty"`
	UpstreamKeyID       int64     `json:"upstream_key_id"`
	KeyName             string    `json:"key_name"`
	KeyMasked           string    `json:"key_masked"`
	UpstreamGroup       string    `json:"upstream_group"`
	UpstreamDescription string    `json:"upstream_description,omitempty"`
	InferredPlatform    string    `json:"inferred_platform"`
	UpstreamRatio       float64   `json:"upstream_ratio"`
	EffectiveRatio      float64   `json:"effective_ratio"`
	UpstreamStatus      int       `json:"upstream_status"`
	UnlimitedQuota      bool      `json:"unlimited_quota"`
	RemainQuota         int64     `json:"remain_quota"`
	UsedQuota           int64     `json:"used_quota"`
	CapabilityTags      []string  `json:"capability_tags"`
	StandbyApproved     bool      `json:"standby_approved"`
	StandbyGroupIDs     []int64   `json:"standby_group_ids"`
	LinkedAccountIDs    []int64   `json:"linked_account_ids"`
	LinkedGroupIDs      []int64   `json:"linked_group_ids"`
	HealthFlag          string    `json:"health_flag"`
	MissingStreak       int       `json:"missing_streak"`
	LastSeenAt          time.Time `json:"last_seen_at"`
}

type ohlaoKeyHubSummary struct {
	TotalKeys       int `json:"total_keys"`
	LinkedKeys      int `json:"linked_keys"`
	UnlinkedKeys    int `json:"unlinked_keys"`
	InvalidKeys     int `json:"invalid_keys"`
	ArbitrageKeys   int `json:"arbitrage_keys"`
	InvertedKeys    int `json:"inverted_keys"`
	StandbyApproved int `json:"standby_approved"`
	ChannelCount    int `json:"channel_count"`
}

type ohlaoKeyHubOverview struct {
	Summary     ohlaoKeyHubSummary `json:"summary"`
	Items       []ohlaoKeyHubItem  `json:"items"`
	SyncedAt    *time.Time         `json:"synced_at,omitempty"`
	GeneratedAt time.Time          `json:"generated_at"`
}

type ohlaoKeyHubSyncResult struct {
	ChannelsScanned int       `json:"channels_scanned"`
	ChannelsFailed  int       `json:"channels_failed"`
	KeysUpserted    int       `json:"keys_upserted"`
	InvalidDetected int       `json:"invalid_detected"`
	AutoPausedCount int       `json:"auto_paused_count"`
	ArbitrageFound  int       `json:"arbitrage_found"`
	Warnings        []string  `json:"warnings"`
	SyncedAt        time.Time `json:"synced_at"`
}

// SyncOHLaoUpstreamKeyHub refreshes the cross-channel key inventory snapshot,
// performs fail-safe added/removed/disabled diffing, and triggers T0 stop-loss on confirmed invalid keys.
func SyncOHLaoUpstreamKeyHub(ctx context.Context, d *Deps) (ohlaoKeyHubSyncResult, error) {
	return syncUpstreamKeyInventory(ctx, d, contextOwner(ctx) == "main")
}

// Background policy execution and an explicit Sub2API operator may act on
// linked accounts. NewAPI inventory never loads the Sub2API writer or policy.
func syncUpstreamKeyInventory(ctx context.Context, d *Deps, allowActions bool) (ohlaoKeyHubSyncResult, error) {
	now := time.Now()
	res := ohlaoKeyHubSyncResult{
		Warnings: []string{},
		SyncedAt: now,
	}
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		return res, errors.New("key hub dependencies unavailable")
	}
	allChannels, err := d.Channels.ForInstance(contextOwner(ctx)).ListMonitorEnabled()
	if err != nil {
		return res, err
	}
	channels := make([]storage.Channel, 0, len(allChannels))
	latestBalances := make(map[uint]*float64, len(allChannels))
	for _, ch := range allChannels {
		if ch.Type == storage.ChannelTypeThirdPartyMedia || ch.Type == storage.ChannelTypeOllama || ch.Type == storage.ChannelTypeAPICompat || ch.Type == storage.ChannelTypeThirdPartyRelay {
			continue
		}
		channels = append(channels, ch)
		if ch.LastBalance != nil {
			v := *ch.LastBalance
			latestBalances[ch.ID] = &v
		}
	}
	if len(channels) == 0 {
		return res, nil
	}

	// Load Sub2API accounts & active groups once for cross-channel matching.
	accountRows := []channelKeyAccountRow{}
	activeGroupsByPlatform := map[string][]struct {
		ID          int64
		Name        string
		Description string
		SellRate    float64
	}{}
	groupSellByID := map[int64]float64{}
	var supplyPrices map[int64]supplyPricing
	var margins map[int64]float64
	if contextOwner(ctx) == "main" {
		if subDB, dbErr := openSub2DB(ctx); dbErr == nil {
			supplyPrices, margins = loadSupplyPriceBook(ctx, d.DB, subDB, loadOHLaoAutopilotPolicy(ctx, d.DB))
			if loaded, lErr := loadChannelKeyAccountRows(ctx, subDB); lErr == nil {
				accountRows = loaded
			}
			if gRows, gErr := subDB.QueryContext(ctx, `
			select g.id, coalesce(g.name,''), coalesce(g.platform,''), coalesce(g.rate_multiplier,0), coalesce(g.description,'')
			from groups g
			where g.deleted_at is null
			  and g.status = 'active'
			  and g.rate_multiplier > 0.015
			  and exists (
			    select 1
			    from account_groups ag
			    join accounts a on a.id = ag.account_id
			    where ag.group_id = g.id
			      and a.deleted_at is null
			      and a.status = 'active'
			      and a.schedulable = true
			  )
		`); gErr == nil {
				for gRows.Next() {
					var gid int64
					var name, plat, desc string
					var rate float64
					if gRows.Scan(&gid, &name, &plat, &rate, &desc) == nil {
						p := strings.ToLower(strings.TrimSpace(plat))
						activeGroupsByPlatform[p] = append(activeGroupsByPlatform[p], struct {
							ID          int64
							Name        string
							Description string
							SellRate    float64
						}{ID: gid, Name: name, Description: desc, SellRate: rate})
						groupSellByID[gid] = rate
					}
				}
				gRows.Close()
			}
		}

	}
	// Fetch upstream keys concurrently OUTSIDE autopilotMutationMu (20s per channel so 429 backoff has room).
	type fetchOut struct {
		keys       []connector.APIKey
		costFactor float64
		err        error
	}
	fetched := make(map[uint]fetchOut, len(channels))
	var fetchMu sync.Mutex
	runChannelBatch(ctx, d, channels, func(ch storage.Channel) {
		chCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		keys, kErr := listAllChannelAPIKeys(chCtx, d, ch.ID)
		factor := 1.0
		if kErr == nil {
			factor, kErr = channelQuotaCostFactor(chCtx, d, ch)
		}
		fetchMu.Lock()
		fetched[ch.ID] = fetchOut{keys: keys, costFactor: factor, err: kErr}
		fetchMu.Unlock()
	})

	// Enter mutation critical section only after all slow HTTP fetches finish.
	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()

	var policy OHLaoAutopilotPolicy
	var writer sub2api.Writer
	if allowActions && contextOwner(ctx) == "main" {
		policy = loadOHLaoAutopilotPolicy(ctx, d.DB)
		writer = newSub2APIWriter()
	} else {
		allowActions = false
	}
	canAutoStop := policy.Enabled && !sub2api.WriteDisabled() &&
		(policy.Mode == autopilotModeStopLoss || policy.Mode == autopilotModeFull) &&
		policy.AutoDisableInvalidKeys

	// Preload all existing key snapshots in a single query to avoid per-channel N+1 reads.
	allPrevSnaps := []storage.OHLaoUpstreamKeySnapshot{}
	if err := storage.InstanceRows(d.DB.WithContext(ctx), contextOwner(ctx)).Find(&allPrevSnaps).Error; err != nil {
		return res, err
	}
	prevByChannel := make(map[uint][]storage.OHLaoUpstreamKeySnapshot, len(channels))
	for _, ps := range allPrevSnaps {
		prevByChannel[ps.ChannelID] = append(prevByChannel[ps.ChannelID], ps)
	}

	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()

	for _, ch := range channels {
		res.ChannelsScanned++
		out, ok := fetched[ch.ID]
		if !ok || out.err != nil {
			if out.err != nil && connector.IsUnsupportedError(out.err) {
				continue
			}
			res.ChannelsFailed++
			if out.err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 拉取密钥失败 (%s)", ch.Name, out.err.Error()))
			}
			continue
		}

		// A scope edit during the HTTP fetch is not an upstream deletion.
		current, readErr := d.Channels.FindByID(ch.ID)
		if readErr != nil || !slices.Equal(ch.AssignedKeyIDs, current.AssignedKeyIDs) {
			res.ChannelsFailed++
			res.Warnings = append(res.Warnings, ch.Name+": 渠道或 Key 分配已变化，请重新同步")
			continue
		}
		// Load existing snapshots for this channel to preserve standby flags & detect removals.
		prevList := prevByChannel[ch.ID]
		prevByKeyID := make(map[int64]storage.OHLaoUpstreamKeySnapshot, len(prevList))
		prevActiveCount := 0
		for _, ps := range prevList {
			prevByKeyID[ps.UpstreamKeyID] = ps
			if ps.UpstreamStatus == 1 {
				prevActiveCount++
			}
		}

		// Fail-Safe: if a channel previously had >=3 active keys and suddenly returns 0 keys,
		// treat it as an upstream API glitch rather than deleting everything.
		if prevActiveCount >= 3 && len(out.keys) == 0 {
			res.ChannelsFailed++
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 返回空密钥列表（原 %d 条），触发防误杀跳过删除判定", ch.Name, prevActiveCount))
			continue
		}

		qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
		exchangeFactor := effectiveChannelDiscountRate(ch.DiscountRate)
		if localQuotaCNY > 0 {
			exchangeFactor = qRate / localQuotaCNY
		}
		exchangeFactor *= out.costFactor

		// Build per-key Sub2API match index.
		keyBySecret := map[string]connector.APIKey{}
		for _, k := range out.keys {
			indexAPIKeySecret(keyBySecret, k)
		}
		linkedAccountsByKeyID := map[int64][]int64{}
		linkedGroupsByKeyID := map[int64][]int64{}
		linkedCredentialsByKeyID := map[int64]map[int64]string{}
		for _, row := range accountRows {
			if !accountKeyMatchesChannel(ch, row.Baseline) && !accountMatchesChannelUpstreamKeys(row.Baseline, out.keys, keyBySecret) {
				continue
			}
			matchedKey, matched, _ := matchUpstreamAPIKey(row.Baseline, out.keys, keyBySecret)
			if !matched || matchedKey.ID <= 0 {
				continue
			}
			if linkedCredentialsByKeyID[matchedKey.ID] == nil {
				linkedCredentialsByKeyID[matchedKey.ID] = map[int64]string{}
			}
			linkedCredentialsByKeyID[matchedKey.ID][row.Baseline.ID] = autopilotAccountIdentity(row.Baseline)
			linkedAccountsByKeyID[matchedKey.ID] = appendUniqueInt64(linkedAccountsByKeyID[matchedKey.ID], row.Baseline.ID)
			for _, gr := range row.Baseline.GroupRates {
				if gr.ID > 0 {
					linkedGroupsByKeyID[matchedKey.ID] = appendUniqueInt64(linkedGroupsByKeyID[matchedKey.ID], gr.ID)
				}
			}
		}

		type disabledKeyAction struct {
			snap       storage.OHLaoUpstreamKeySnapshot
			linkedAccs []int64
		}
		toUpsert := make([]storage.OHLaoUpstreamKeySnapshot, 0, len(out.keys))
		disabledActions := make([]disabledKeyAction, 0)

		seenKeyIDs := map[int64]bool{}
		for _, k := range out.keys {
			if k.ID <= 0 {
				continue
			}
			seenKeyIDs[k.ID] = true
			upGroup := upstreamAPIKeyGroupName(k)
			upDesc := strings.TrimSpace(k.GroupDescription)
			upRatio := k.GroupRatio
			var groupID int64
			if k.GroupID != nil {
				groupID = *k.GroupID
			}
			effRatio := 0.0
			if upRatio > 0 {
				effRatio = math.Round(upRatio*exchangeFactor*10000) / 10000
			}
			plat := inferPlatformFromUpstreamGroup(upGroup, upDesc)
			if plat == "" {
				plat = inferPlatformFromUpstreamGroup(k.Name, "")
			}

			prev, hasPrev := prevByKeyID[k.ID]
			tags := inferCapabilityTags(upGroup+" "+k.Name, upDesc)
			if hasPrev {
				if existingTags := parseJSONStringSlice(prev.CapabilityTagsJSON); len(existingTags) > 0 {
					tags = existingTags
				}
			}
			tagsRaw, _ := json.Marshal(tags)
			linkedAccs := linkedAccountsByKeyID[k.ID]
			linkedGrps := linkedGroupsByKeyID[k.ID]
			accRaw, _ := json.Marshal(nonNilInt64(linkedAccs))
			credentialsRaw, _ := json.Marshal(linkedCredentialsByKeyID[k.ID])
			grpRaw, _ := json.Marshal(nonNilInt64(linkedGrps))

			statusCode := upstreamKeyStatusCode(k.Status, k.ExpiresAt, k.ExpiredTime)
			isUnlimited := k.UnlimitedQuota || (ch.Type != storage.ChannelTypeNewAPI && k.Quota <= 0)
			quotaExhausted := !isUnlimited && ((ch.Type == storage.ChannelTypeNewAPI && k.Quota-k.QuotaUsed <= 0.0001) || (k.Quota > 0 && k.QuotaUsed >= k.Quota))
			healthFlag := "ok"
			if statusCode != 1 || quotaExhausted {
				healthFlag = "disabled"
			} else if len(linkedGrps) > 0 && effRatio > 0 {
				for _, gid := range linkedGrps {
					sell := groupSellByID[gid]
					if sell <= 0 {
						continue
					}
					netSell := sell * (1 - policy.SellerDiscountFactorPct/100.0)
					if netSell > 0 {
						marginPct := ((netSell - effRatio) / netSell) * 100
						if marginPct < 0 {
							healthFlag = "inverted"
							break
						}
						if marginPct < policy.MinNetMarginPct {
							healthFlag = "thin_margin"
						}
					}
				}
			} else if len(linkedAccs) == 0 && effRatio > 0 && plat != "" {
				for _, g := range activeGroupsByPlatform[strings.ToLower(plat)] {
					if !capabilityTagsCompatible(inferCapabilityTags(g.Name, g.Description), tags) {
						continue
					}
					if supplyPrices[g.ID].admit(effRatio, math.Max(policy.ArbitrageMinSavingsPct, margins[g.ID])) {
						healthFlag = "arbitrage"
						res.ArbitrageFound++
						break
					}
				}
			}

			firstSeen := now
			if hasPrev && !prev.FirstSeenAt.IsZero() {
				firstSeen = prev.FirstSeenAt
			}
			fallback := []int64{}
			if k.GroupFallbackEnabled {
				fallback = k.FallbackGroupIDs
			}
			fallbackRaw, _ := json.Marshal(fallback)
			snap := storage.OHLaoUpstreamKeySnapshot{
				FallbackGroupIDsJSON:  string(fallbackRaw),
				ChannelID:             ch.ID,
				UpstreamKeyID:         k.ID,
				ChannelName:           ch.Name,
				ChannelType:           string(ch.Type),
				ChannelBalance:        latestBalances[ch.ID],
				KeyName:               strings.TrimSpace(k.Name),
				KeyMasked:             maskChannelAPIKeyForDisplay(k),
				UpstreamGroup:         upGroup,
				UpstreamGroupID:       groupID,
				UpstreamDescription:   upDesc,
				InferredPlatform:      plat,
				UpstreamRatio:         roundAutoPricingFloat(upRatio),
				EffectiveRatio:        effRatio,
				UpstreamStatus:        statusCode,
				UnlimitedQuota:        isUnlimited,
				RemainQuota:           int64(math.Round(math.Max(0, k.Quota-k.QuotaUsed) * 10000)),
				UsedQuota:             int64(math.Round(k.QuotaUsed * 10000)),
				CapabilityTagsJSON:    string(tagsRaw),
				StandbyApproved:       hasPrev && prev.StandbyApproved,
				StandbyGroupIDsJSON:   fallbackJSONArray(prev.StandbyGroupIDsJSON),
				LinkedAccountIDsJSON:  string(accRaw),
				LinkedCredentialsJSON: string(credentialsRaw),
				LinkedGroupIDsJSON:    string(grpRaw),
				HealthFlag:            healthFlag,
				MissingStreak:         0,
				FirstSeenAt:           firstSeen,
				LastSeenAt:            now,
				UpdatedAt:             now,
			}
			toUpsert = append(toUpsert, snap)
			if healthFlag == "disabled" && len(linkedAccs) > 0 {
				disabledActions = append(disabledActions, disabledKeyAction{snap: snap, linkedAccs: linkedAccs})
			}
		}

		// Detect removed keys (fail-safe: skip if >50% vanished in one round when >=3 existed).
		missingList := make([]storage.OHLaoUpstreamKeySnapshot, 0)
		missingActiveCount := 0
		for _, prev := range prevList {
			if !seenKeyIDs[prev.UpstreamKeyID] {
				missingList = append(missingList, prev)
				if prev.UpstreamStatus == 1 {
					missingActiveCount++
				}
			}
		}
		skipMissing := prevActiveCount >= 3 && missingActiveCount*2 > prevActiveCount
		if skipMissing {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 单轮缺失 %d/%d 条密钥，触发防误杀冻结删除判定", ch.Name, missingActiveCount, prevActiveCount))
		}

		// Batch persist upserts and missing-streak updates inside one transaction per channel.
		if txErr := d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if len(toUpsert) > 0 {
				if err := tx.Clauses(clause.OnConflict{
					Columns: []clause.Column{{Name: "channel_id"}, {Name: "upstream_key_id"}},
					DoUpdates: clause.AssignmentColumns([]string{
						"channel_name", "channel_type", "channel_balance", "key_name", "key_masked",
						"fallback_group_ids_json", "upstream_group", "upstream_group_id", "upstream_description", "inferred_platform", "upstream_ratio",
						"effective_ratio", "upstream_status", "unlimited_quota", "remain_quota", "used_quota",
						"capability_tags_json", "linked_account_ids_json", "linked_group_ids_json", "linked_credentials_json",
						"health_flag", "missing_streak", "last_seen_at", "updated_at",
					}),
				}).CreateInBatches(&toUpsert, 100).Error; err != nil {
					return err
				}
			}
			if !skipMissing {
				for _, prev := range missingList {
					nextStreak := prev.MissingStreak + 1
					updates := map[string]any{
						"missing_streak": nextStreak,
						"updated_at":     now,
					}
					if nextStreak >= 2 {
						updates["upstream_status"] = -1
						updates["health_flag"] = "removed"
					}
					if err := tx.Model(&storage.OHLaoUpstreamKeySnapshot{}).Where("id = ?", prev.ID).Updates(updates).Error; err != nil {
						return err
					}
				}
			}
			return nil
		}); txErr != nil {
			res.ChannelsFailed++
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 保存密钥快照失败", ch.Name))
			continue
		}
		res.KeysUpserted += len(toUpsert)

		if !allowActions {
			continue
		}
		for _, act := range disabledActions {
			res.InvalidDetected++
			handleInvalidatedUpstreamKey(ctx, d, writer, policy, canAutoStop, act.snap, act.linkedAccs, "上游密钥已禁用或额度耗尽", &res.AutoPausedCount)
		}
		if !skipMissing {
			for _, prev := range missingList {
				if prev.MissingStreak+1 >= 2 {
					linkedAccs := parseJSONInt64Slice(prev.LinkedAccountIDsJSON)
					if len(linkedAccs) > 0 {
						res.InvalidDetected++
						handleInvalidatedUpstreamKey(ctx, d, writer, policy, canAutoStop, prev, linkedAccs, "上游已连续 2 轮确认删除该密钥", &res.AutoPausedCount)
					}
				}
			}
		}
	}
	return res, nil
}

func handleInvalidatedUpstreamKey(
	ctx context.Context,
	d *Deps,
	writer sub2api.Writer,
	policy OHLaoAutopilotPolicy,
	canAutoStop bool,
	snap storage.OHLaoUpstreamKeySnapshot,
	linkedAccIDs []int64,
	reason string,
	autoPausedCounter *int,
) {
	for _, accID := range linkedAccIDs {
		account, eligibleErr := invalidatedAutopilotAccount(ctx, d, snap, accID)
		if eligibleErr != nil || account == nil {
			continue
		}
		dedup := fmt.Sprintf("key_invalidated:%d:%d:%d", snap.ChannelID, snap.UpstreamKeyID, accID)
		payloadBytes, _ := json.Marshal(map[string]any{
			"op":                  "disable_invalid_account",
			"account_id":          accID,
			"credential_identity": autopilotAccountIdentity(*account),
		})
		if canAutoStop {
			if _, tripped := checkAutopilotBlastRadius(ctx, d.DB, policy); tripped {
				dispatchBlastRadiusBreakerAlert(ctx, d, policy)
				return
			}
			reservationID, err := reserveAutopilotMutation(ctx, d.DB, accID, 0, "disable_invalid_account", map[string]any{"schedulable": account.Schedulable})
			if err != nil {
				return
			}
			if _, err := writer.SetAccountSchedulable(ctx, accID, false, "autopilot stop-loss: "+reason); err == nil {
				now := time.Now()
				beforeBytes, _ := json.Marshal(map[string]any{"schedulable": true})
				afterBytes, _ := json.Marshal(map[string]any{"schedulable": false})
				_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
					ID:                reservationID,
					DedupKey:          dedup,
					Kind:              autopilotKindKeyInvalidated,
					Severity:          notify.SeverityP1,
					Status:            autopilotStatusAutoApplied,
					Title:             fmt.Sprintf("失效上游 Key 已自动临停：%s (%s)", snap.KeyName, snap.ChannelName),
					Summary:           fmt.Sprintf("%s，已自动暂停 Sub2API 账号 #%d 防止持续报错拉低可用率。", reason, accID),
					DeepLink:          fmt.Sprintf("/autopilot?channel_id=%d", snap.ChannelID),
					ChannelID:         snap.ChannelID,
					ChannelName:       snap.ChannelName,
					AccountID:         accID,
					AccountName:       snap.KeyName,
					UpstreamKeyID:     snap.UpstreamKeyID,
					ActionPayloadJSON: string(payloadBytes),
					BeforeJSON:        string(beforeBytes),
					AfterJSON:         string(afterBytes),
					CanRollback:       true,
					AppliedAt:         &now,
				})
				if autoPausedCounter != nil {
					*autoPausedCounter++
				}
				if d.Dispatcher != nil {
					_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
						Event:       storage.EventUpstreamKeyInvalidated,
						Severity:    notify.SeverityP1,
						ChannelID:   snap.ChannelID,
						CooldownKey: uint(accID),
						ModelName:   snap.UpstreamGroup,
						Headline:    fmt.Sprintf("在用上游 Key 失效已自动止损：%s·%s", snap.ChannelName, snap.KeyName),
						AccountLine: fmt.Sprintf("原因：%s（关联 Sub2API 账号 #%d）", reason, accID),
						ActionTaken: "已自动设为不可调度并推送 scheduler_outbox 即时生效",
						Redundancy:  "请核查受影响分组是否仍保持双厂商冗余",
						NextStep:    "若上游已续费/恢复，可在 OPS 变动待办一键回滚恢复",
						DeepLink:    fmt.Sprintf("/autopilot?channel_id=%d", snap.ChannelID),
					}))
				}
				continue
			}
		}
		_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
			DedupKey:          dedup,
			Kind:              autopilotKindKeyInvalidated,
			Severity:          notify.SeverityP1,
			Status:            autopilotStatusPending,
			Title:             fmt.Sprintf("在用上游 Key 失效待停用：%s (%s)", snap.KeyName, snap.ChannelName),
			Summary:           fmt.Sprintf("%s，当前仍绑定 Sub2API 账号 #%d，建议一键临停防 403/503 风暴。", reason, accID),
			DeepLink:          fmt.Sprintf("/autopilot?channel_id=%d", snap.ChannelID),
			ChannelID:         snap.ChannelID,
			ChannelName:       snap.ChannelName,
			AccountID:         accID,
			AccountName:       snap.KeyName,
			UpstreamKeyID:     snap.UpstreamKeyID,
			ActionPayloadJSON: string(payloadBytes),
		})
	}
}

// --- Upstream /v1/models Safe Sync ---

type ohlaoModelSyncAccountResult struct {
	AccountID    int64    `json:"account_id"`
	AccountName  string   `json:"account_name"`
	Platform     string   `json:"platform"`
	Status       string   `json:"status"` // updated | unchanged | skipped | failed
	PrevCount    int      `json:"prev_count"`
	NextCount    int      `json:"next_count"`
	AddedModels  []string `json:"added_models,omitempty"`
	RemovedCount int      `json:"removed_count"`
	Drifted      bool     `json:"drifted,omitempty"` // pre-existing non-empty mapping changed
	Error        string   `json:"error,omitempty"`
}

type ohlaoModelSyncResult struct {
	DryRun        bool                          `json:"dry_run"`
	Checked       int                           `json:"checked"`
	Updated       int                           `json:"updated"`
	Drifted       int                           `json:"drifted"` // updated accounts that already had a non-empty model_mapping
	Unchanged     int                           `json:"unchanged"`
	Skipped       int                           `json:"skipped"`
	Failed        int                           `json:"failed"`
	SkippedReason string                        `json:"skipped_reason,omitempty"`
	Items         []ohlaoModelSyncAccountResult `json:"items"`
	SyncedAt      time.Time                     `json:"synced_at"`
}

var (
	modelsProbeClientOnce sync.Once
	modelsProbeClient     *http.Client
)

func sharedModelsProbeHTTPClient() *http.Client {
	modelsProbeClientOnce.Do(func() {
		modelsProbeClient = &http.Client{
			Timeout:       8 * time.Second,
			Transport:     outbound.NewSafeTransport(5*time.Second, 5*time.Second, 8*time.Second),
			CheckRedirect: outbound.SafeRedirectCheck,
		}
	})
	return modelsProbeClient
}

func fetchUpstreamModelsList(ctx context.Context, platform, baseURL, apiKey string) ([]string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" || strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("base_url or api_key empty")
	}
	plat := strings.ToLower(strings.TrimSpace(platform))
	if plat == "gemini" && strings.Contains(strings.ToLower(base), "generativelanguage.googleapis.com") {
		return nil, errors.New("skip google native gemini endpoint")
	}
	endpoint := base + "/v1/models"
	if strings.HasSuffix(strings.ToLower(base), "/v1") {
		endpoint = base + "/models"
	}
	if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ops-model-sync/1.9")
	if plat == "anthropic" && strings.Contains(strings.ToLower(base), "api.anthropic.com") {
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := sharedModelsProbeHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	models := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	sort.Strings(models)
	if len(models) == 0 {
		return nil, errors.New("empty upstream model list")
	}
	return models, nil
}

// mergeSafeModelMapping preserves every custom alias (key != value) while syncing 1:1 upstream models.
func mergeSafeModelMapping(current map[string]string, upstreamModels []string) (next map[string]string, added []string, removed int, changed bool) {
	next = make(map[string]string, len(upstreamModels)+4)
	for k, v := range current {
		tk, tv := strings.TrimSpace(k), strings.TrimSpace(v)
		if tk != "" && tv != "" && tk != tv {
			// Always preserve custom alias mappings (e.g., promo aliases).
			next[tk] = tv
		}
	}
	upSet := make(map[string]bool, len(upstreamModels))
	for _, m := range upstreamModels {
		upSet[m] = true
		next[m] = m
		if _, existed := current[m]; !existed {
			added = append(added, m)
		}
	}
	for k, v := range current {
		tk, tv := strings.TrimSpace(k), strings.TrimSpace(v)
		if tk == tv && !upSet[tk] {
			removed++
		}
	}
	changed = len(added) > 0 || removed > 0 || len(next) != len(current)
	return next, added, removed, changed
}

func syncActiveSub2APIUpstreamModels(ctx context.Context, d *Deps, filterGroupID int64, dryRun bool) (ohlaoModelSyncResult, error) {
	res := ohlaoModelSyncResult{
		DryRun:   dryRun,
		Items:    []ohlaoModelSyncAccountResult{},
		SyncedAt: time.Now(),
	}
	subDB, err := openSub2DB(ctx)
	if err != nil {
		return res, err
	}
	if !dryRun && !sub2api.WriteAllowed(sub2api.WriteScopeModelMapping) {
		return res, sub2api.ErrWriteDisabled
	}
	writer := newSub2APIWriter()
	extWriter, hasExt := writer.(sub2api.ExtendedWriter)
	if !dryRun && !hasExt {
		return res, errors.New("writer does not support model_mapping updates")
	}

	type accRow struct {
		ID       int64
		Name     string
		Platform string
		BaseURL  string
		APIKey   string
		Mapping  map[string]string
	}
	query := `
		select distinct a.id, coalesce(a.name,''), coalesce(a.platform,''),
		       coalesce(a.credentials->>'base_url',''),
		       coalesce(a.credentials->>'api_key',''),
		       coalesce(a.credentials->'model_mapping', '{}'::jsonb)::text
		from accounts a
	`
	args := []any{}
	if filterGroupID > 0 {
		query += ` join account_groups ag on ag.account_id = a.id where ag.group_id = $1 and `
		args = append(args, filterGroupID)
	} else {
		query += ` where `
	}
	query += ` a.deleted_at is null and a.status = 'active' and a.schedulable = true and a.type = 'apikey' order by a.id asc`

	rows, err := subDB.QueryContext(ctx, query, args...)
	if err != nil {
		return res, err
	}
	accounts := make([]accRow, 0)
	for rows.Next() {
		var r accRow
		var mapJSON string
		if rows.Scan(&r.ID, &r.Name, &r.Platform, &r.BaseURL, &r.APIKey, &mapJSON) == nil {
			r.Mapping = map[string]string{}
			_ = json.Unmarshal([]byte(mapJSON), &r.Mapping)
			accounts = append(accounts, r)
		}
	}
	rows.Close()

	// Concurrently probe up to 6 accounts at once.
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, acc := range accounts {
		if isExcludedFreeAccountName(acc.Name) {
			mu.Lock()
			res.Skipped++
			res.Items = append(res.Items, ohlaoModelSyncAccountResult{
				AccountID: acc.ID, AccountName: acc.Name, Platform: acc.Platform, Status: "skipped", PrevCount: len(acc.Mapping), NextCount: len(acc.Mapping),
			})
			mu.Unlock()
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(a accRow) {
			defer wg.Done()
			defer func() { <-sem }()
			item := ohlaoModelSyncAccountResult{
				AccountID: a.ID, AccountName: a.Name, Platform: a.Platform, PrevCount: len(a.Mapping),
			}
			models, mErr := fetchUpstreamModelsList(ctx, a.Platform, a.BaseURL, a.APIKey)
			if mErr != nil {
				item.Status = "failed"
				item.NextCount = len(a.Mapping)
				item.Error = mErr.Error()
			} else {
				nextMap, added, removed, changed := mergeSafeModelMapping(a.Mapping, models)
				item.NextCount = len(nextMap)
				item.AddedModels = added
				item.RemovedCount = removed
				item.Drifted = changed && len(a.Mapping) > 0
				if !changed {
					item.Status = "unchanged"
				} else if dryRun {
					item.Status = "updated"
				} else {
					if uErr := extWriter.SetAccountModelMapping(ctx, a.ID, nextMap, "ops key-hub model sync"); uErr != nil {
						item.Status = "failed"
						item.Error = uErr.Error()
					} else {
						item.Status = "updated"
					}
				}
			}
			mu.Lock()
			res.Checked++
			switch item.Status {
			case "updated":
				res.Updated++
				if item.Drifted {
					res.Drifted++
				}
			case "unchanged":
				res.Unchanged++
			case "failed":
				res.Failed++
			}
			res.Items = append(res.Items, item)
			mu.Unlock()
		}(acc)
	}
	wg.Wait()
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].AccountID < res.Items[j].AccountID })
	return res, nil
}

// RunScheduledModelMappingSync keeps active Sub2API accounts' model_mapping in
// sync with each upstream /v1/models list. It honors the global write lock
// through the model_mapping scope and can be disabled via autopilot policy
// auto_model_sync_enabled=false.
func RunScheduledModelMappingSync(ctx context.Context, d *Deps) (ohlaoModelSyncResult, error) {
	res := ohlaoModelSyncResult{
		Items:    []ohlaoModelSyncAccountResult{},
		SyncedAt: time.Now(),
	}
	if d != nil && d.DB != nil {
		policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
		if !policy.AutoModelSyncEnabled {
			res.SkippedReason = "auto_model_sync_disabled"
			return res, nil
		}
	}
	if !sub2api.WriteAllowed(sub2api.WriteScopeModelMapping) {
		res.SkippedReason = "write_scope_unavailable"
		return res, nil
	}
	return syncActiveSub2APIUpstreamModels(ctx, d, 0, false)
}

// probeAndFillNewAccountModelMapping best-effort populates model_mapping right after OPS provisions a Sub2API account.
func probeAndFillNewAccountModelMapping(ctx context.Context, accountID int64, platform, baseURL, plainKey string) int {
	if accountID <= 0 || !sub2api.WriteAllowed(sub2api.WriteScopeModelMapping) {
		return 0
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	models, err := fetchUpstreamModelsList(probeCtx, platform, baseURL, plainKey)
	if err != nil || len(models) == 0 {
		return 0
	}
	mapping := make(map[string]string, len(models))
	for _, m := range models {
		mapping[m] = m
	}
	extW, ok := newSub2APIWriter().(sub2api.ExtendedWriter)
	if !ok {
		return 0
	}
	if err := extW.SetAccountModelMapping(probeCtx, accountID, mapping, "auto model_mapping sync on provision"); err != nil {
		return 0
	}
	return len(mapping)
}

func resolveEffectiveRatioForUpstreamGroup(d *Deps, ch storage.Channel, groupName string) *float64 {
	if d == nil || d.Rates == nil || strings.TrimSpace(groupName) == "" {
		return nil
	}
	snaps, err := d.Rates.ListByChannel(ch.ID)
	if err != nil || len(snaps) == 0 {
		return nil
	}
	byName := make(map[string]storage.RateSnapshot, len(snaps)*2)
	for _, s := range snaps {
		n := strings.TrimSpace(s.ModelName)
		if n != "" {
			byName[n] = s
			byName[strings.ToLower(n)] = s
		}
	}
	sn, ok := lookupSnapshotRate(byName, groupName)
	if !ok || sn.Ratio <= 0 {
		return nil
	}
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
	factor := effectiveChannelDiscountRate(ch.DiscountRate)
	if localQuotaCNY > 0 {
		factor = qRate / localQuotaCNY
	}
	factor *= connector.RechargeCostFactor(ch.RechargeMultiplier, ch.RechargeMultiplierMode)
	eff := math.Round(sn.Ratio*factor*10000) / 10000
	return &eff
}

// --- HTTP Handlers ---

func ohlaoGetKeyHubOverview(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	ctx := c.Request.Context()
	var snaps []storage.OHLaoUpstreamKeySnapshot
	if err := requestRows(c, d).Order("channel_id asc, upstream_key_id asc").Find(&snaps).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	links, err := newAPIKeyLinks(ctx, d)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if requestOwner(c) != "main" {
		enrichNewAPIKeyHubLinks(ctx, d, requestOwner(c), snaps, links)
	}
	healthFilter := strings.ToLower(strings.TrimSpace(c.Query("filter")))
	platformFilter := strings.ToLower(strings.TrimSpace(c.Query("platform")))
	search := strings.ToLower(strings.TrimSpace(c.Query("q")))

	summary := ohlaoKeyHubSummary{}
	channelSet := map[uint]bool{}
	var latestSync *time.Time
	items := make([]ohlaoKeyHubItem, 0, len(snaps))

	for _, s := range snaps {
		channelSet[s.ChannelID] = true
		if latestSync == nil || s.UpdatedAt.After(*latestSync) {
			t := s.UpdatedAt
			latestSync = &t
		}
		linkedAccs := parseJSONInt64Slice(s.LinkedAccountIDsJSON)
		linkedGrps := parseJSONInt64Slice(s.LinkedGroupIDsJSON)
		standbyGrps := parseJSONInt64Slice(s.StandbyGroupIDsJSON)
		tags := parseJSONStringSlice(s.CapabilityTagsJSON)

		link := links[upstreamKeyRef{s.ChannelID, s.UpstreamKeyID}]
		if requestOwner(c) != "main" {
			linkedAccs, linkedGrps, standbyGrps = []int64{}, []int64{}, []int64{}
			s.StandbyApproved = link.Ready
			if s.HealthFlag != "removed" && s.HealthFlag != "disabled" {
				s.HealthFlag = "ok"
			}
		}
		linked := len(linkedAccs) > 0 || len(link.Channels) > 0
		summary.TotalKeys++
		if linked {
			summary.LinkedKeys++
		} else {
			summary.UnlinkedKeys++
		}
		if s.HealthFlag == "removed" || s.HealthFlag == "disabled" {
			summary.InvalidKeys++
		}
		if s.HealthFlag == "arbitrage" {
			summary.ArbitrageKeys++
		}
		if s.HealthFlag == "inverted" || s.HealthFlag == "thin_margin" {
			summary.InvertedKeys++
		}
		if s.StandbyApproved {
			summary.StandbyApproved++
		}

		if platformFilter != "" && platformFilter != "all" && strings.ToLower(s.InferredPlatform) != platformFilter {
			continue
		}
		switch healthFilter {
		case "invalid":
			if s.HealthFlag != "removed" && s.HealthFlag != "disabled" {
				continue
			}
		case "arbitrage":
			if s.HealthFlag != "arbitrage" {
				continue
			}
		case "inverted":
			if s.HealthFlag != "inverted" && s.HealthFlag != "thin_margin" {
				continue
			}
		case "linked":
			if !linked {
				continue
			}
		case "unlinked":
			if linked {
				continue
			}
		case "standby":
			if !s.StandbyApproved {
				continue
			}
		}
		if search != "" {
			hay := strings.ToLower(s.ChannelName + " " + s.KeyName + " " + s.UpstreamGroup + " " + s.KeyMasked + " " + s.InferredPlatform)
			if !strings.Contains(hay, search) {
				continue
			}
		}

		items = append(items, ohlaoKeyHubItem{
			newAPIKeyLink:       link,
			ID:                  s.ID,
			ChannelID:           s.ChannelID,
			ChannelName:         s.ChannelName,
			ChannelType:         s.ChannelType,
			ChannelBalance:      s.ChannelBalance,
			UpstreamKeyID:       s.UpstreamKeyID,
			KeyName:             s.KeyName,
			KeyMasked:           s.KeyMasked,
			UpstreamGroup:       s.UpstreamGroup,
			UpstreamDescription: s.UpstreamDescription,
			InferredPlatform:    s.InferredPlatform,
			UpstreamRatio:       s.UpstreamRatio,
			EffectiveRatio:      s.EffectiveRatio,
			UpstreamStatus:      s.UpstreamStatus,
			UnlimitedQuota:      s.UnlimitedQuota,
			RemainQuota:         s.RemainQuota,
			UsedQuota:           s.UsedQuota,
			CapabilityTags:      tags,
			StandbyApproved:     s.StandbyApproved,
			StandbyGroupIDs:     standbyGrps,
			LinkedAccountIDs:    linkedAccs,
			LinkedGroupIDs:      linkedGrps,
			HealthFlag:          s.HealthFlag,
			MissingStreak:       s.MissingStreak,
			LastSeenAt:          s.LastSeenAt,
		})
	}
	summary.ChannelCount = len(channelSet)

	flagRank := func(f string) int {
		switch f {
		case "removed", "disabled":
			return 0
		case "inverted":
			return 1
		case "thin_margin":
			return 2
		case "arbitrage":
			return 3
		default:
			return 4
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := flagRank(items[i].HealthFlag), flagRank(items[j].HealthFlag)
		if ri != rj {
			return ri < rj
		}
		if items[i].EffectiveRatio != items[j].EffectiveRatio {
			return items[i].EffectiveRatio < items[j].EffectiveRatio
		}
		return items[i].ChannelID < items[j].ChannelID
	})

	c.JSON(http.StatusOK, gin.H{"data": ohlaoKeyHubOverview{
		Summary:     summary,
		Items:       items,
		SyncedAt:    latestSync,
		GeneratedAt: time.Now(),
	}})
}

func ohlaoSyncKeyHub(c *gin.Context, d *Deps) {
	res, err := syncUpstreamKeyInventory(c.Request.Context(), d, requestOwner(c) == "main" && effectiveSub2APIDSN() != "")
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func ohlaoSetKeyHubStandby(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("database not configured"))
		return
	}
	chID, err := uintParam(c, "channel_id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in struct {
		StandbyApproved bool     `json:"standby_approved"`
		CapabilityTags  []string `json:"capability_tags,omitempty"`
		StandbyGroupIDs []int64  `json:"standby_group_ids,omitempty"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	updates := map[string]any{
		"standby_approved": in.StandbyApproved,
		"updated_at":       time.Now(),
	}
	if in.CapabilityTags != nil {
		raw, _ := json.Marshal(in.CapabilityTags)
		updates["capability_tags_json"] = string(raw)
	}
	if in.StandbyGroupIDs != nil {
		raw, _ := json.Marshal(in.StandbyGroupIDs)
		updates["standby_group_ids_json"] = string(raw)
	}
	tx := d.DB.WithContext(c.Request.Context()).
		Model(&storage.OHLaoUpstreamKeySnapshot{}).
		Where("channel_id = ? AND upstream_key_id = ?", chID, keyID).
		Updates(updates)
	if tx.Error != nil {
		fail(c, http.StatusInternalServerError, tx.Error)
		return
	}
	if tx.RowsAffected == 0 {
		fail(c, http.StatusNotFound, errors.New("未找到该上游密钥快照，请先执行一次全网同步"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"channel_id":       chID,
		"upstream_key_id":  keyID,
		"standby_approved": in.StandbyApproved,
	}})
}

func ohlaoSyncKeyHubModels(c *gin.Context, d *Deps) {
	var in struct {
		GroupID int64 `json:"group_id"`
		DryRun  bool  `json:"dry_run"`
	}
	_ = c.ShouldBindJSON(&in)
	res, err := syncActiveSub2APIUpstreamModels(c.Request.Context(), d, in.GroupID, in.DryRun)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func appendUniqueInt64(slice []int64, val int64) []int64 {
	for _, existing := range slice {
		if existing == val {
			return slice
		}
	}
	return append(slice, val)
}

func nonNilInt64(slice []int64) []int64 {
	if slice == nil {
		return []int64{}
	}
	return slice
}

func fallbackJSONArray(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "[]"
	}
	return raw
}

func upstreamKeyStatusCode(raw string, expiresAt *time.Time, expiredTime int64) int {
	if expiresAt != nil && !expiresAt.IsZero() && expiresAt.Before(time.Now()) {
		return 3
	}
	if expiredTime > 0 && time.Unix(expiredTime, 0).Before(time.Now()) {
		return 3
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "1", "active", "enabled", "normal", "ok":
		return 1
	case "2", "disabled", "inactive", "paused":
		return 2
	case "3", "4", "expired", "exhausted", "deleted", "revoked":
		return 3
	default:
		return 1
	}
}
