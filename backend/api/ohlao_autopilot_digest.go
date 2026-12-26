package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func removedGroup(event storage.NotificationEvent, change notify.RateChange) bool {
	return change.GroupID > 0 && (event == storage.EventRateRemoved || change.Removed)
}

// BuildOHLaoRateImpactEnricher returns a notify.RateImpactEnricher that maps upstream
// rate/structure changes onto local Sub2API bindings and arbitrage opportunities.
func BuildOHLaoRateImpactEnricher(d *Deps) notify.RateImpactEnricher {
	return func(ctx context.Context, ch *storage.Channel, event storage.NotificationEvent, changes []notify.RateChange) *notify.RateImpactAssessment {
		if d == nil || d.DB == nil || ch == nil || len(changes) == 0 {
			return nil
		}
		policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
		defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
		qRate := effectiveChannelQuotaCNYRate(*ch, defaultQuotaCNY)
		factor := effectiveChannelDiscountRate(ch.DiscountRate)
		if localQuotaCNY > 0 {
			factor = qRate / localQuotaCNY
		}
		costFactor, err := channelQuotaCostFactor(ctx, d, *ch)
		if err != nil {
			return nil
		}
		factor *= costFactor

		// Load cached key snapshots for this channel.
		var snaps []storage.OHLaoUpstreamKeySnapshot
		_ = d.DB.WithContext(ctx).Where("channel_id = ?", ch.ID).Find(&snaps).Error
		snapsByGroup := map[string][]storage.OHLaoUpstreamKeySnapshot{}
		snapsByID := map[int64][]storage.OHLaoUpstreamKeySnapshot{}
		for _, s := range snaps {
			if s.UpstreamStatus != 1 || s.MissingStreak > 0 {
				continue
			}
			if s.UpstreamGroupID > 0 {
				snapsByID[s.UpstreamGroupID] = append(snapsByID[s.UpstreamGroupID], s)
				continue
			}
			k := strings.ToLower(strings.TrimSpace(s.UpstreamGroup))
			snapsByGroup[k] = append(snapsByGroup[k], s)
		}

		// Load active Sub2API groups for arbitrage and margin comparisons.
		type gInfo struct {
			ID          int64
			Name        string
			Platform    string
			SellRate    float64
			Description string
			HasActive   bool
		}
		groupsByID := map[int64]gInfo{}
		prices := map[int64]supplyPricing{}
		margins := map[int64]float64{}
		groupsByPlatform := map[string][]gInfo{}
		if subDB, err := openSub2DB(ctx); err == nil {
			if rows, qErr := subDB.QueryContext(ctx, `
				select g.id, coalesce(g.name,''), coalesce(g.platform,''), coalesce(g.rate_multiplier,0), coalesce(g.description,''),
				       exists (
				         select 1
				         from account_groups ag
				         join accounts a on a.id = ag.account_id
				         where ag.group_id = g.id
				           and a.deleted_at is null
				           and a.status = 'active'
				           and a.schedulable = true
				       ) as has_active
				from groups g
				where g.deleted_at is null and g.status = 'active' and g.rate_multiplier > 0.015
			`); qErr == nil {
				for rows.Next() {
					var g gInfo
					if rows.Scan(&g.ID, &g.Name, &g.Platform, &g.SellRate, &g.Description, &g.HasActive) == nil {
						groupsByID[g.ID] = g
						if g.HasActive {
							p := strings.ToLower(strings.TrimSpace(g.Platform))
							groupsByPlatform[p] = append(groupsByPlatform[p], g)
						}
					}
				}
				rows.Close()
				prices, margins = loadSupplyPriceBook(ctx, d.DB, subDB, policy)
			}
		}

		assessment := &notify.RateImpactAssessment{
			DeepLink: fmt.Sprintf("/autopilot?channel_id=%d", ch.ID),
		}
		for _, rc := range changes {
			if rc.GroupID > 0 && strings.TrimSpace(rc.OldGroupName) != "" {
				continue
			}
			gKey := strings.ToLower(strings.TrimSpace(rc.GroupName))
			linked := snapsByGroup[gKey]
			if rc.GroupID > 0 {
				linked = snapsByID[rc.GroupID]
			}
			effNew := roundAutoPricingFloat(rc.NewRatio * factor)
			if len(linked) > 0 {
				assessment.Relevant = true
				for _, ks := range linked {
					gids := parseJSONInt64Slice(ks.LinkedGroupIDsJSON)
					for _, gid := range gids {
						assessment.ImpactedCount++
						if gm, ok := groupsByID[gid]; ok {
							netSell := gm.SellRate * (1 - policy.SellerDiscountFactorPct/100.0)
							if removedGroup(event, rc) {
								assessment.Severity = notify.SeverityP0
								assessment.SummaryLines = append(assessment.SummaryLines,
									fmt.Sprintf("在用号 %s 的上游分组 #%d 已移除，影响我方 [%s]（售价 %.4fx）", ks.KeyName, rc.GroupID, gm.Name, gm.SellRate))
								assessment.ActionHint = "请为受影响的本地分组安排可用号源"
								_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
									DedupKey:        fmt.Sprintf("upstream_removed:%d:id:%d:%d:%d", ch.ID, rc.GroupID, ks.UpstreamKeyID, gid),
									UpstreamKeyID:   ks.UpstreamKeyID,
									UpstreamGroupID: rc.GroupID,
									Kind:            autopilotKindUpstreamRemoved,
									Severity:        notify.SeverityP0,
									Status:          autopilotStatusPending,
									Title:           fmt.Sprintf("上游分组已移除：%s·%s 影响 [%s]", ch.Name, rc.GroupName, gm.Name),
									Summary:         fmt.Sprintf("在用密钥 %s 绑定的分组 #%d 已从渠道可用分组中移除。", ks.KeyName, rc.GroupID),
									DeepLink:        fmt.Sprintf("/autopilot?group_id=%d", gid),
									ChannelID:       ch.ID,
									ChannelName:     ch.Name,
									GroupID:         gid,
									GroupName:       gm.Name,
								})
							} else if netSell > 0 {
								if rc.OldRatio > 0 && rc.NewRatio > rc.OldRatio {
									payload, _ := json.Marshal(map[string]any{"op": "price_hint", "old_ratio": rc.OldRatio, "new_ratio": rc.NewRatio})
									_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
										DedupKey: fmt.Sprintf("price_increase:%d:%d:%d", ch.ID, ks.UpstreamKeyID, gid), Kind: autopilotKindPriceIncrease, Severity: notify.SeverityP1, Status: autopilotStatusPending,
										Title:     fmt.Sprintf("上游报价上涨：%s · %s", ch.Name, rc.GroupName),
										Summary:   fmt.Sprintf("上游报价由 %.4fx 调至 %.4fx（+%.1f%%），影响 [%s]。涨价与客户样本毛利分别判断，仅提示，未更改售价或路由。", rc.OldRatio, rc.NewRatio, (rc.NewRatio/rc.OldRatio-1)*100, gm.Name),
										ChannelID: ch.ID, ChannelName: ch.Name, UpstreamKeyID: ks.UpstreamKeyID, UpstreamGroupID: rc.GroupID, GroupID: gid, GroupName: gm.Name,
										DeepLink: fmt.Sprintf("/channels/pricing?channel_id=%d", ch.ID), ActionPayloadJSON: string(payload),
									})
								}
								marginPct := math.Round(((netSell-effNew)/netSell)*1000) / 10
								tag := "正常"
								if effNew > netSell {
									tag = "预计亏损"
									assessment.Severity = notify.SeverityP0
								} else if marginPct < policy.MinNetMarginPct {
									tag = "预计低毛利"
									if assessment.Severity == "" {
										assessment.Severity = notify.SeverityP1
									}
								} else if assessment.Severity == "" {
									assessment.Severity = notify.SeverityP1
								}
								assessment.SummaryLines = append(assessment.SummaryLines,
									fmt.Sprintf("[%s] 折后成本 %.4fx，净毛利 %.1f%%（%s）", gm.Name, effNew, marginPct, tag))
							}
						}
					}
				}
				continue
			}

			// Not linked yet: check if added or price-dropped group is an arbitrage opportunity.
			if rc.NewRatio > 0 && (event == storage.EventRateAdded || event == storage.EventRateStructureChanged || rc.NewRatio < rc.OldRatio) {
				plat := strings.ToLower(inferPlatformFromUpstreamGroup(rc.GroupName, ""))
				upTags := inferCapabilityTags(rc.GroupName, "")
				isNewGroup := event == storage.EventRateAdded
				var reusableKeyCount int64
				if d.DB != nil {
					_ = d.DB.WithContext(ctx).Model(&storage.OHLaoUpstreamKeySnapshot{}).
						Where("channel_id = ? AND lower(trim(upstream_group)) = ? AND upstream_status = 1 AND missing_streak = 0 AND (unlimited_quota = ? OR remain_quota > 0)", ch.ID, gKey, true).
						Count(&reusableKeyCount).Error
				}
				hasReusableKey := reusableKeyCount > 0
				for _, gm := range groupsByPlatform[plat] {
					if !capabilityTagsCompatible(inferCapabilityTags(gm.Name, gm.Description), upTags) {
						continue
					}
					price, ok := prices[gm.ID]
					if !ok || !price.admit(effNew, math.Max(margins[gm.ID], policy.ArbitrageMinSavingsPct)) {
						continue
					}
					marginPct := supplyMargin(price.conservativeNet, effNew)
					assessment.Arbitrage = true
					if assessment.Severity == "" {
						assessment.Severity = notify.SeverityP1
					}
					reusableHint := ""
					if hasReusableKey {
						reusableHint = " · 已有可用 Key 可核准入冷备"
					}
					assessment.SummaryLines = append(assessment.SummaryLines,
						fmt.Sprintf("套利机会：%s 折后 %.4fx，对接 [%s](%.4fx) 预计净毛利 %.1f%%%s", rc.GroupName, effNew, gm.Name, price.ConservativeRate, marginPct, reusableHint))
					assessment.ActionHint = "请点击待办直达「准入与货源」核对模型并确认入冷备"
					payloadBytes, _ := json.Marshal(map[string]any{
						"op":              "arbitrage_review",
						"channel_id":      ch.ID,
						"upstream_group":  rc.GroupName,
						"effective_ratio": effNew,
						"target_group_id": gm.ID,
						"is_new_group":    isNewGroup,
						"reusable_key":    hasReusableKey,
					})
					titlePrefix := "低价套利机会"
					if isNewGroup {
						titlePrefix = "发现新增低价分组"
					}
					_, _ = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
						DedupKey:          fmt.Sprintf("arbitrage:%d:%s:%d", ch.ID, gKey, gm.ID),
						Kind:              autopilotKindArbitrage,
						Severity:          notify.SeverityP1,
						Status:            autopilotStatusPending,
						Title:             fmt.Sprintf("%s：%s·%s (折后 %.4fx)", titlePrefix, ch.Name, rc.GroupName, effNew),
						Summary:           fmt.Sprintf("适配我方 [%s]（售价 %.4fx），预计净毛利 %.1f%%%s，请核对货源与备用账号。", gm.Name, price.ConservativeRate, marginPct, reusableHint),
						DeepLink:          fmt.Sprintf("/autopilot?tab=matrix&group_id=%d&supply_open=1&supply_q=%s", gm.ID, url.QueryEscape(rc.GroupName)),
						ChannelID:         ch.ID,
						ChannelName:       ch.Name,
						GroupID:           gm.ID,
						GroupName:         gm.Name,
						ActionPayloadJSON: string(payloadBytes),
					})
				}
			}
		}
		if len(assessment.SummaryLines) > 6 {
			assessment.SummaryLines = append(assessment.SummaryLines[:6], fmt.Sprintf("…共 %d 条影响", len(assessment.SummaryLines)))
		}
		return assessment
	}
}

// RunOHLaoAutopilotDigest builds and dispatches either the morning duty digest or evening business digest.
func RunOHLaoAutopilotDigest(ctx context.Context, d *Deps, kind string, send bool) (notify.Message, error) {
	if d == nil || d.DB == nil {
		return notify.Message{}, errors.New("database not configured")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "evening" {
		kind = "morning"
	}
	policy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	since := time.Now().Add(-12 * time.Hour)
	if kind == "evening" {
		loc := time.FixedZone("Asia/Shanghai", 8*60*60)
		nowLocal := time.Now().In(loc)
		since = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	}

	var autoActions, pendingActions []storage.OHLaoAutopilotAction
	var autoCount, pendingCount int64
	auto := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ? AND applied_at >= ?", autopilotStatusAutoApplied, since)
	if err := auto.Count(&autoCount).Error; err != nil {
		return notify.Message{}, err
	}
	if err := auto.Order("applied_at desc").Limit(5).Find(&autoActions).Error; err != nil {
		return notify.Message{}, err
	}
	pending := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", autopilotStatusPending)
	if err := pending.Count(&pendingCount).Error; err != nil {
		return notify.Message{}, err
	}
	if err := pending.Order("severity, updated_at desc, id desc").Limit(5).Find(&pendingActions).Error; err != nil {
		return notify.Message{}, err
	}

	singleProviders := []string{}
	matrixAvailable := false
	if subDB, err := openSub2DB(ctx); err == nil {
		if matrix, mErr := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, subDB, policy); mErr == nil {
			matrixAvailable = true
			for _, row := range matrix {
				if row.SingleProviderRisk {
					singleProviders = append(singleProviders, fmt.Sprintf("%s(%d家)", row.GroupName, row.UniqueProviders))
				}
			}
		}
	}

	title := "晨间智能调控值班简报"
	if kind == "evening" {
		title = "晚间经营与风控快报"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "运行模式：%s | 低毛利提示线：%.1f%%（策略估算的卖方折损预留 %.1f%%）\n", policy.Mode, policy.MinNetMarginPct, policy.SellerDiscountFactorPct)
	fmt.Fprintf(&b, "自动执行动作：%d 次（摘除/回写成本/提权/补位；客户样本毛利与涨价仅提示）\n", autoCount)
	for _, a := range autoActions {
		fmt.Fprintf(&b, "  · %s\n", a.Title)
	}
	if autoCount > 5 {
		fmt.Fprintf(&b, "  …其余 %d 条详见 OPS 审计\n", autoCount-5)
	}
	singleLabel := fmt.Sprintf("%d 组", len(singleProviders))
	if !matrixAvailable {
		singleLabel = "数据不可用"
		fmt.Fprintln(&b, "\n单点上游风险数据不可用")
	} else if len(singleProviders) > 0 {
		fmt.Fprintf(&b, "\n单点上游风险组（%d 个）：%s\n", len(singleProviders), strings.Join(singleProviders, "、"))
	} else {
		fmt.Fprintf(&b, "\n单点上游风险：全部主力组满足多厂商冗余\n")
	}
	if pendingCount > 0 {
		fmt.Fprintf(&b, "\n待处理建议（%d 条）：\n", pendingCount)
		for _, p := range pendingActions {
			fmt.Fprintf(&b, "  · [%s] %s\n", strings.ToUpper(p.Severity), p.Title)
		}
	} else {
		fmt.Fprintf(&b, "\n待办队列：已清零，运行平稳\n")
	}
	fmt.Fprintf(&b, "\n生成时间：%s", time.Now().Format("2006-01-02 15:04"))

	msg := notify.Message{
		Event:    storage.EventDailyAutopilotDigest,
		Severity: notify.SeverityP2,
		DeepLink: "/autopilot",
		Subject:  fmt.Sprintf("【%s】自动处置 %d 项 · 待办 %d 项 · 单点 %s", title, autoCount, pendingCount, singleLabel),
		Body:     strings.TrimSpace(b.String()),
	}
	if send && d.Dispatcher != nil {
		if err := d.Dispatcher.Dispatch(ctx, msg); err != nil {
			return msg, err
		}
	}
	return msg, nil
}

// --- HTTP Handlers ---

func ohlaoSendAutopilotDigest(c *gin.Context, d *Deps) {
	var in struct {
		Kind string `json:"kind"` // morning | evening
		Send bool   `json:"send"`
	}
	_ = c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Kind) == "" {
		in.Kind = "morning"
	}
	msg, err := RunOHLaoAutopilotDigest(c.Request.Context(), d, in.Kind, in.Send)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"subject": msg.Subject,
		"body":    msg.Body,
		"sent":    in.Send,
	}})
}
