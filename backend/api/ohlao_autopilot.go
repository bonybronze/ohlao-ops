package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/controlplane"
	"github.com/ohlao/ohlao-ops/backend/notify"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"github.com/ohlao/ohlao-ops/backend/sub2api"
)

// Test-injectable Sub2API handles for autopilot unit tests.
var (
	autopilotOpenSub2DB    = openSub2DB
	autopilotNewSub2Writer = newSub2APIWriter
)

const (
	autopilotModeObserve  = "observe"
	autopilotModeStopLoss = "stop_loss"
	autopilotModeFull     = "autopilot"

	autopilotStatusPending     = "pending"
	autopilotStatusAutoApplied = "auto_applied"
	autopilotStatusApplied     = "applied"
	autopilotStatusRolledBack  = "rolled_back"
	autopilotStatusDismissed   = "dismissed"
	autopilotStatusResolved    = "resolved"
	autopilotStatusExpired     = "expired"
	autopilotStatusFailed      = "failed"

	// 忽略建议后的静默期：一键清理默认静默 24 小时，防止下一轮巡检把同一条建议立刻建回来。
	autopilotDismissQuietDuration = 24 * time.Hour
	autopilotStalePendingDuration = 24 * time.Hour

	autopilotKindRealCostSurge      = "real_cost_surge"
	autopilotKindSingleProviderRisk = "single_provider_risk"
	autopilotKindCostDragAccount    = "cost_drag_account"
	autopilotKindPriorityInverted   = "priority_inverted"
	autopilotKindKeyInvalidated     = "key_invalidated"
	autopilotKindUpstreamRemoved    = "upstream_removed"
	autopilotKindUpstreamAdded      = "upstream_added"
	autopilotKindArbitrage          = "arbitrage_opportunity"
	autopilotKindModelDrift         = "model_drift"
	autopilotKindCostSynced         = "cost_synced"
	autopilotKindStandbyPromoted    = "standby_promoted"
	autopilotKindRateGuardPaused    = "rate_guard_paused"
	autopilotKindRateGuardRecovered = "rate_guard_recovered"
)

// RunOHLaoAutopilotCycle runs one ordered single-loop reconciliation:
// customer sample hints -> group matrix diagnostics -> T0 stop-loss/priority rebalance -> T1 standby promotion.
// All slow upstream HTTP reads run outside controlplane.Coordinator so manual actions never stall behind periodic scans.
func RunOHLaoAutopilotCycle(ctx context.Context, d *Deps, trigger string) (ohlaoAutopilotRunResult, error) {
	now := time.Now()
	res := ohlaoAutopilotRunResult{
		Notes: []string{},
		RanAt: now,
	}
	if d == nil || d.DB == nil {
		return res, errors.New("autopilot dependencies unavailable")
	}
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	res.Mode = policy.Mode
	if !policy.Enabled {
		res.Notes = append(res.Notes, "智能调控自动执行已关闭，仅扫描并生成待办建议")
	}

	subDB, err := openSub2DB(ctx)
	if err != nil {
		return res, err
	}

	// 1. Official provider status guard check (read-only external HTTP, outside mutation lock).
	if policy.OfficialOutageGuardEnabled {
		offMap := defaultOHLaoOfficialCache.Get(ctx, false)
		for prov, snap := range offMap {
			if isOfficialStatusDegraded(snap.Status) {
				res.GuardActiveVendors = append(res.GuardActiveVendors, prov)
			}
		}
		sort.Strings(res.GuardActiveVendors)
		if len(res.GuardActiveVendors) > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("官方状态异常保护生效中：%s（已暂停非确凿波动类误杀）", strings.Join(res.GuardActiveVendors, ", ")))
		}
	}

	// Pre-collect real-pricing + rate-monitor snapshots outside the mutation lock so user clicks never block on upstream HTTP.
	var prefetchedRealPricing *ohlaoRealModelPricingSnapshot
	var prefetchedRateItems []ohlaoRateMonitorItem
	if policy.RealCostBreakerEnabled && d.Channels != nil {
		defaultQuotaCNY, localQuotaCNY, officialUSDCNY := ohlaoQuotaExchangeRates()
		rates := ohlaoRealPricingExchangeRates{
			DefaultQuotaCNYRate: defaultQuotaCNY,
			LocalQuotaCNYRate:   localQuotaCNY,
			OfficialUSDCNYRate:  officialUSDCNY,
		}
		if snap, snapErr := buildOHLaoRealModelPricingSnapshot(ctx, d, nil, rates, false); snapErr == nil && snap.Sub2APIConnected {
			snapCopy := snap
			prefetchedRealPricing = &snapCopy
			if accounts, accErr := loadOHLaoAccountKeyBaselines(ctx, subDB); accErr == nil {
				if exempt, exErr := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB); exErr == nil {
					markOHLaoRateGuardExemptions(accounts, exempt)
				}
				if channels, chErr := d.Channels.ForInstance("main").ListMonitorEnabled(); chErr == nil {
					prefetchedRateItems, _ = buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
				}
			}
		}
	}

	// Enter mutation critical section only after all slow upstream HTTP fetches finish.
	unlockMutation := controlplane.Default().LockMutation("autopilot.cycle")
	defer unlockMutation()

	// Reload policy under lock in case user changed mode during HTTP fetch.
	policy = loadOHLaoAutopilotPolicy(ctx, d.DB)
	res.Mode = policy.Mode
	if expired, expErr := expireStaleAutopilotActions(ctx, d.DB, now); expErr != nil {
		res.Notes = append(res.Notes, "清理过期待办失败："+expErr.Error())
	} else if expired > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("已归档 %d 条超过 24 小时未更新的旧待办", expired))
	}

	writer := newSub2APIWriter()
	canWrite := !sub2api.WriteDisabled() && autopilotNetPolicyActive(policy)

	// Customer sample hints remain advisory even when other automation is enabled.
	if policy.RealCostBreakerEnabled {
		tripped, pendingCnt := runRealCostSurgeBreakerWithPrefetch(ctx, d, subDB, writer, policy, canWrite, prefetchedRealPricing, prefetchedRateItems)
		res.RealCostTripped = tripped
		res.AutoAppliedCount += tripped
		res.PendingCreated += pendingCnt
	}

	// 3. Build live Profit & Redundancy Matrix.
	matrix, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy)
	if err != nil {
		return res, err
	}

	activeMatrixDedupKeys := make(map[string]bool)
	activeMatrixGroupTags := make(map[int64][]string, len(matrix))

	for _, row := range matrix {
		activeMatrixGroupTags[row.GroupID] = row.CapabilityTags
		locked := row.OperatorLockedUntil != nil && row.OperatorLockedUntil.After(now)

		// 2a. Priority inversion detection & T0 auto-rebalance (1 grouped action per group, preserving same-cost tiers).
		if row.PriorityInverted && !row.PriorityOrderLocked && len(row.Accounts) >= 2 {
			plan := buildGroupPriorityRebalancePlan(row.Accounts)
			if len(plan.Changed) > 0 {
				dedupKey := fmt.Sprintf("priority_inverted_group:%d", row.GroupID)
				payloadBytes, _ := json.Marshal(map[string]any{
					"op":       "rebalance_group_priority",
					"scope":    "group",
					"group_id": row.GroupID,
					"items":    plan.Changed,
				})
				beforeMap := map[string]any{"scope": "group", "priorities": plan.BeforeByID}
				afterMap := map[string]any{"scope": "group", "priorities": plan.TargetByID}
				beforeBytes, _ := json.Marshal(beforeMap)
				afterBytes, _ := json.Marshal(afterMap)
				if canWrite && policy.AutoRebalancePriority && !locked {
					if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
						res.BlastRadiusTripped = true
						dispatchBlastRadiusBreakerAlert(ctx, d, policy)
					} else if reservationID, err := reserveAutopilotMutation(ctx, d.DB, plan.Cheapest.AccountID, row.GroupID, "rebalance_group_priority", beforeMap); err != nil {
						res.BlastRadiusTripped = true
					} else {
						allApplied := true
						appliedAny := false
						var applyErr error
						for i, item := range plan.Changed {
							if pErr := setAutopilotGroupPriority(ctx, writer, item.AccountID, row.GroupID, item.TargetPriority, "autopilot group priority rebalance"); pErr != nil {
								allApplied = false
								applyErr = pErr
								if i == 0 {
									appliedAny = false
								}
								break
							}
							appliedAny = true
						}
						if allApplied {
							t := time.Now()
							_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
								ID:                reservationID,
								DedupKey:          dedupKey,
								Kind:              autopilotKindPriorityInverted,
								Severity:          notify.SeverityP2,
								Status:            autopilotStatusAutoApplied,
								Title:             fmt.Sprintf("已自动按成本重排优先级：%s（%s 等 %d 号）", row.GroupName, emptyAsDash(plan.Cheapest.AccountName), len(plan.Changed)),
								Summary:           fmt.Sprintf("已按折后成本分梯队整组重排（同成本并列轮询）：%s。", plan.Preview),
								DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
								AccountID:         plan.Cheapest.AccountID,
								AccountName:       plan.Cheapest.AccountName,
								GroupID:           row.GroupID,
								GroupName:         row.GroupName,
								ActionPayloadJSON: string(payloadBytes),
								BeforeJSON:        string(beforeBytes),
								AfterJSON:         string(afterBytes),
								CanRollback:       true,
								AppliedAt:         &t,
							})
							res.AutoAppliedCount++
						} else if !appliedAny {
							failSummary := "自动重排组内优先级首项失败，未产生部分写入"
							if applyErr != nil {
								failSummary += "：" + applyErr.Error()
							}
							_ = d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
								Where("id = ? AND status = ?", reservationID, "applying").
								Updates(map[string]any{
									"status":     autopilotStatusFailed,
									"summary":    failSummary,
									"updated_at": time.Now(),
								}).Error
						}
					}
				} else {
					activeMatrixDedupKeys[dedupKey] = true
					if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						DedupKey:          dedupKey,
						Kind:              autopilotKindPriorityInverted,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusPending,
						Title:             fmt.Sprintf("优先级倒挂：%s 按成本重排组内优先级（%s 等 %d 号）", row.GroupName, emptyAsDash(plan.Cheapest.AccountName), len(plan.Changed)),
						Summary:           fmt.Sprintf("最便宜主力 %s（%.4fx）未处于最高优先梯队；建议整组按成本分梯队重排（同成本并列轮询）：%s。", emptyAsDash(plan.Cheapest.AccountName), plan.Cheapest.EffectiveCost, plan.Preview),
						DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						AccountID:         plan.Cheapest.AccountID,
						AccountName:       plan.Cheapest.AccountName,
						GroupID:           row.GroupID,
						GroupName:         row.GroupName,
						ActionPayloadJSON: string(payloadBytes),
						BeforeJSON:        string(beforeBytes),
						AfterJSON:         string(afterBytes),
					}); created {
						res.PendingCreated++
					}
				}
			}
		}

		// 2b. Cost-drag outlier account suggestion (e.g. removing 0.08 outlier from 0.085 group).
		if row.CostDragAccountID > 0 {
			dedupKey := fmt.Sprintf("cost_drag:%d:%d", row.GroupID, row.CostDragAccountID)
			activeMatrixDedupKeys[dedupKey] = true
			payloadBytes, _ := json.Marshal(map[string]any{
				"op":         "remove_from_group",
				"account_id": row.CostDragAccountID,
				"group_id":   row.GroupID,
			})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          dedupKey,
				Kind:              autopilotKindCostDragAccount,
				Severity:          notify.SeverityP1,
				Status:            autopilotStatusPending,
				Title:             fmt.Sprintf("贵杂号拖死差价：建议将 %s 移出 %s", row.CostDragAccountName, row.GroupName),
				Summary:           fmt.Sprintf("当前组最坏净毛利仅 %.1f%%；移出 %s 后仍保留 >=%d 家独立上游，且最坏净毛利跃升至 %.1f%%。", row.WorstNetMarginPct, row.CostDragAccountName, row.MinUniqueProviders, row.CostDragImprovedMargin),
				DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
				AccountID:         row.CostDragAccountID,
				AccountName:       row.CostDragAccountName,
				GroupID:           row.GroupID,
				GroupName:         row.GroupName,
				ActionPayloadJSON: string(payloadBytes),
			}); created {
				res.PendingCreated++
			}
		}

		// 2c. Single-provider redundancy risk & T1 warm-standby auto-promotion.
		if row.SingleProviderRisk {
			var bestStandby *OHLaoStandbyCandidate
			for i := range row.StandbyCandidates {
				if row.StandbyCandidates[i].StandbyApproved && row.StandbyCandidates[i].LinkedAccountID > 0 {
					bestStandby = &row.StandbyCandidates[i]
					break
				}
			}
			promoted := false
			if canWrite && policy.Mode == autopilotModeFull && policy.AutoStandbyPromoteEnabled && !locked && bestStandby != nil &&
				confirmStandby(ctx, d.DB, subDB, row.GroupID, bestStandby.LinkedAccountID, bestStandby.ChannelID, bestStandby.UpstreamKeyID, true) {
				if _, blastTripped := checkAutopilotBlastRadius(ctx, d.DB, policy); blastTripped {
					res.BlastRadiusTripped = true
					dispatchBlastRadiusBreakerAlert(ctx, d, policy)
					break
				}
				reservationID, err := reserveAutopilotMutation(ctx, d.DB, bestStandby.LinkedAccountID, row.GroupID, "promote_standby", map[string]any{"assigned": false})
				if err != nil {
					res.BlastRadiusTripped = true
					break
				}
				ok, err := writer.RestoreAccountToGroup(ctx, bestStandby.LinkedAccountID, row.GroupID, 40, "autopilot warm standby promotion", map[string]any{
					"source":        "ohlao-ops-autopilot",
					"group_id":      row.GroupID,
					"group_ids":     []int64{row.GroupID},
					"assignment_on": true,
					"reason":        "single provider redundancy protection",
				})
				if err == nil && ok {
					promoted = true
					res.StandbyPromoted++
					res.AutoAppliedCount++
					t := time.Now()
					payloadBytes, _ := json.Marshal(map[string]any{"op": "promote_standby", "account_id": bestStandby.LinkedAccountID, "group_id": row.GroupID})
					beforeBytes, _ := json.Marshal(map[string]any{"assigned": false})
					afterBytes, _ := json.Marshal(map[string]any{"assigned": true, "priority": 40})
					_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						ID:                reservationID,
						DedupKey:          fmt.Sprintf("standby_promoted:%d:%d", row.GroupID, bestStandby.LinkedAccountID),
						Kind:              autopilotKindStandbyPromoted,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusAutoApplied,
						Title:             fmt.Sprintf("已自动从预备池补位：%s 补入 %s", bestStandby.KeyName, row.GroupName),
						Summary:           fmt.Sprintf("原分组仅剩 %d 家上游，已自动将预核准备胎 %s（%s，折后 %.4fx，预计净毛利 %.1f%%）作为热备补入。", row.UniqueProviders, bestStandby.KeyName, bestStandby.ChannelName, bestStandby.EffectiveRatio, bestStandby.ProjectedMargin),
						DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						ChannelID:         bestStandby.ChannelID,
						ChannelName:       bestStandby.ChannelName,
						AccountID:         bestStandby.LinkedAccountID,
						AccountName:       bestStandby.KeyName,
						GroupID:           row.GroupID,
						GroupName:         row.GroupName,
						ActionPayloadJSON: string(payloadBytes),
						BeforeJSON:        string(beforeBytes),
						AfterJSON:         string(afterBytes),
						CanRollback:       true,
						AppliedAt:         &t,
					})
					if d.Dispatcher != nil {
						_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
							Event:       storage.EventAutopilotStandbyPromoted,
							Severity:    notify.SeverityP1,
							ChannelID:   bestStandby.ChannelID,
							CooldownKey: uint(row.GroupID),
							ModelName:   row.GroupName,
							Headline:    fmt.Sprintf("%s 触发单点保护，已自动补位预备池号源", row.GroupName),
							AccountLine: fmt.Sprintf("补入 %s（%s，折后 %.4fx，净毛利 %.1f%%）", bestStandby.KeyName, bestStandby.ChannelName, bestStandby.EffectiveRatio, bestStandby.ProjectedMargin),
							ActionTaken: "已自动绑定为 Priority 40 跨厂商热备并刷新调度快照",
							Redundancy:  fmt.Sprintf("独立上游由 %d 家恢复至 %d 家", row.UniqueProviders, row.UniqueProviders+1),
							NextStep:    "无需立即介入；如需撤回可点直达链接一键回滚",
							DeepLink:    fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						}))
					}
				}
			}
			// Only push actionable standby promotion or P0 zero-account outage into the Change Inbox.
			// Routine single-provider groups without any standby remain visible in KPI & Group Health Matrix.
			var actionableStandby *OHLaoStandbyCandidate
			for i := range row.StandbyCandidates {
				if row.StandbyCandidates[i].LinkedAccountID > 0 {
					actionableStandby = &row.StandbyCandidates[i]
					break
				}
			}
			if !promoted && (row.ActiveAccounts == 0 || actionableStandby != nil) {
				dedupKey := fmt.Sprintf("single_provider:%d", row.GroupID)
				activeMatrixDedupKeys[dedupKey] = true
				sev := notify.SeverityP1
				title := fmt.Sprintf("单点上游风险：%s 仅剩 %d/%d 家厂商", row.GroupName, row.UniqueProviders, row.MinUniqueProviders)
				nextHint := "暂无已入库合规备胎，请在上游渠道新增可用号源"
				payload := map[string]any{"op": "single_provider_alert", "group_id": row.GroupID}
				deepLink := "/channels/key-hub"
				if row.ActiveAccounts == 0 {
					sev = notify.SeverityP0
					title = fmt.Sprintf("分组断流风险：%s 当前无可用活跃账号", row.GroupName)
				}
				var choice OHLaoStandbyCandidate
				if actionableStandby != nil {
					choice = *actionableStandby
					nextHint = fmt.Sprintf("推荐备胎：%s · %s（折后 %.4fx，预计净毛利 %.1f%%）", actionableStandby.ChannelName, actionableStandby.UpstreamGroup, actionableStandby.EffectiveRatio, actionableStandby.ProjectedMargin)
					payload = map[string]any{"op": "promote_standby", "account_id": actionableStandby.LinkedAccountID, "group_id": row.GroupID}
					deepLink = fmt.Sprintf("/autopilot?group_id=%d", row.GroupID)
				}
				payloadBytes, _ := json.Marshal(payload)
				if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
					DedupKey: dedupKey,
					Kind:     autopilotKindSingleProviderRisk,
					Severity: sev,
					Status:   autopilotStatusPending,
					Title:    title,
					Summary:  nextHint, AccountID: choice.LinkedAccountID, ChannelID: choice.ChannelID, UpstreamKeyID: choice.UpstreamKeyID,
					DeepLink:          deepLink,
					GroupID:           row.GroupID,
					GroupName:         row.GroupName,
					ActionPayloadJSON: string(payloadBytes),
				}); created {
					res.PendingCreated++
					if d.Dispatcher != nil {
						_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
							Event:       storage.EventGroupRedundancyDegraded,
							Severity:    sev,
							CooldownKey: uint(row.GroupID),
							ModelName:   row.GroupName,
							Headline:    fmt.Sprintf("%s 容灾降级（仅 %d 家独立上游）", row.GroupName, row.UniqueProviders),
							AccountLine: fmt.Sprintf("当前售价 %.4fx，最坏成本 %.4fx，活跃账号 %d 个", row.SellRate, row.MaxCost, row.ActiveAccounts),
							ActionTaken: "已生成待办建议（未找到已核准自动补位号源）",
							Redundancy:  fmt.Sprintf("仅 %d/%d 家独立上游，存在单点断流风险", row.UniqueProviders, row.MinUniqueProviders),
							NextStep:    nextHint,
							DeepLink:    fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
						}))
					}
				}
			}
		}

		// 2d. Empty model_mapping drift notice.
		if row.EmptyModelMappingCount > 0 {
			dedupKey := fmt.Sprintf("model_drift:%d", row.GroupID)
			activeMatrixDedupKeys[dedupKey] = true
			payloadBytes, _ := json.Marshal(map[string]any{"op": "sync_group_models", "group_id": row.GroupID})
			if created, _ := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
				DedupKey:          dedupKey,
				Kind:              autopilotKindModelDrift,
				Severity:          notify.SeverityP1,
				Status:            autopilotStatusPending,
				Title:             fmt.Sprintf("空白模型映射风险：%s 有 %d 个账号待同步", row.GroupName, row.EmptyModelMappingCount),
				Summary:           "检查本组空映射账号的上游模型。填入映射后可能限制可用模型，请核对后选择。",
				DeepLink:          fmt.Sprintf("/autopilot?group_id=%d", row.GroupID),
				GroupID:           row.GroupID,
				GroupName:         row.GroupName,
				ActionPayloadJSON: string(payloadBytes),
			}); created {
				res.PendingCreated++
			}
		}
	}

	if cleared, recErr := reconcileStalePatrolPendingActions(ctx, d.DB, now, activeMatrixDedupKeys, activeMatrixGroupTags); recErr != nil {
		res.Notes = append(res.Notes, "自动结案失效待办失败："+recErr.Error())
	} else if cleared > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("已自动结案 %d 条条件已消除或升级合并的旧待办", cleared))
	}
	if policy.RealCostBreakerEnabled {
		if noiseResolved, noiseErr := resolveNoiseSampleCostHints(ctx, d.DB, now); noiseErr != nil {
			res.Notes = append(res.Notes, "清理微额样本噪声失败："+noiseErr.Error())
		} else if noiseResolved > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("已自动过滤 %d 条低于最小金额门槛的微额样本提示", noiseResolved))
		}
	}

	if trigger != "" {
		res.Notes = append(res.Notes, fmt.Sprintf("触发来源：%s，扫描 %d 个活跃分组", trigger, len(matrix)))
	}
	return res, nil
}
func dispatchBlastRadiusBreakerAlert(ctx context.Context, d *Deps, policy OHLaoAutopilotPolicy) {
	if d == nil || d.Dispatcher == nil {
		return
	}
	_ = d.Dispatcher.Dispatch(ctx, notify.BuildDecisionCardMessage(notify.DecisionCard{
		Event:       storage.EventAutopilotBlastBreaker,
		Severity:    notify.SeverityP0,
		CooldownKey: 999901,
		Headline:    "智能调控触发爆炸半径熔断，已暂停自动写入",
		AccountLine: fmt.Sprintf("近 10 分钟自动写操作达到上限 %d 次", policy.BlastRadiusMaxPer10m),
		ActionTaken: "OPS 已冻结本轮后续自动摘除/调权写入，防止上游集体异常导致误杀",
		Redundancy:  "现有线上分组保持当前状态",
		NextStep:    "请立即登录 OPS 检查上游采集状态与变动待办箱",
		DeepLink:    "/autopilot",
	}))
}
func invalidatedAutopilotAccount(ctx context.Context, d *Deps, snap storage.OHLaoUpstreamKeySnapshot, accountID int64) (*ohlaoAccountKeyBaseline, error) {
	var identities map[int64]string
	if err := json.Unmarshal([]byte(snap.LinkedCredentialsJSON), &identities); err != nil {
		return nil, err
	}
	if identities[accountID] == "" {
		return nil, nil
	}
	db, err := openChannelKeysSubDB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := loadChannelKeyAccountRows(ctx, db)
	if err != nil {
		return nil, err
	}
	exempt, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		a := row.Baseline
		if a.ID != accountID || exempt[a.ID] || a.Status != "active" || !a.Schedulable || autopilotAccountIdentity(a) != identities[a.ID] {
			continue
		}
		for _, g := range a.GroupRates {
			locked, err := autopilotGroupLocked(ctx, d.DB, g.ID)
			if err != nil {
				return nil, err
			}
			if locked {
				return nil, nil
			}
		}
		return &a, nil
	}
	return nil, nil
}
