package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

const (
	autopilotKindSampleLoss         = "sample_loss"
	autopilotKindSampleLowMargin    = "sample_low_margin"
	autopilotKindMarginObservation  = "sample_margin_observation"
	autopilotKindPriceIncrease      = "upstream_price_increase"
	autopilotSlightLossPct          = 1.0
	autopilotMinSampleLossCNY       = 0.35
	autopilotMinLowMarginRevenueCNY = 1.00
	ohlaoCustomerReviewLimit        = 200
)

func sampleMeetsHintThreshold(kind string, revenueCNY, costCNY float64) bool {
	if revenueCNY < 0 || costCNY < 0 || math.IsNaN(revenueCNY) || math.IsNaN(costCNY) || math.IsInf(revenueCNY, 0) || math.IsInf(costCNY, 0) {
		return false
	}
	switch kind {
	case autopilotKindSampleLoss, autopilotKindMarginObservation:
		return costCNY-revenueCNY >= autopilotMinSampleLossCNY
	case autopilotKindSampleLowMargin:
		return revenueCNY >= autopilotMinLowMarginRevenueCNY
	default:
		return false
	}
}

func resolveNoiseSampleCostHints(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var pending []storage.OHLaoAutopilotAction
	if err := db.WithContext(ctx).
		Where("status = ? AND kind IN ?", autopilotStatusPending, []string{
			autopilotKindSampleLoss,
			autopilotKindSampleLowMargin,
			autopilotKindMarginObservation,
		}).
		Find(&pending).Error; err != nil {
		return 0, err
	}
	var resolved int64
	for _, act := range pending {
		var payload struct {
			Op                string  `json:"op"`
			CustomerBilledCNY float64 `json:"customer_billed_cny"`
			UpstreamCostCNY   float64 `json:"upstream_cost_cny"`
		}
		if err := json.Unmarshal([]byte(act.ActionPayloadJSON), &payload); err != nil {
			continue
		}
		if payload.Op != "cost_hint" || (payload.CustomerBilledCNY == 0 && payload.UpstreamCostCNY == 0) {
			continue
		}
		if sampleMeetsHintThreshold(act.Kind, payload.CustomerBilledCNY, payload.UpstreamCostCNY) {
			continue
		}
		tx := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
			Where("id = ? AND status = ?", act.ID, autopilotStatusPending).
			Updates(map[string]any{
				"status":     autopilotStatusResolved,
				"after_json": `{"reason":"below_min_sample_impact_threshold"}`,
				"updated_at": now,
			})
		if tx.Error != nil {
			return resolved, tx.Error
		}
		resolved += tx.RowsAffected
	}
	return resolved, nil
}

type ohlaoCustomerCostSample struct {
	AccountID       int64     `json:"account_id"`
	GroupID         int64     `json:"group_id"`
	UpstreamKeyID   int64     `json:"upstream_key_id"`
	Requests        int64     `json:"requests"`
	OfficialCostUSD float64   `json:"official_cost_usd"`
	UpstreamCost    float64   `json:"upstream_cost"`
	CustomerBilled  float64   `json:"customer_billed"`
	EarliestAt      time.Time `json:"earliest_at"`
	LatestAt        time.Time `json:"latest_at"`
	ReviewRequested bool      `json:"review_requested"`
	ReviewComplete  bool      `json:"review_complete"`
	SampleLimit     int       `json:"sample_limit"`
}

func appendCustomerCostSample(samples []ohlaoCustomerCostSample, pair matchedUsagePair) []ohlaoCustomerCostSample {
	s := pair.sub
	// Subscription cash revenue cannot be attributed from a per-request quota deduction.
	if s.InternalUser || s.Subscription || s.AccountID <= 0 || s.GroupID <= 0 {
		return samples
	}
	if s.ActualCost < 0 || pair.up.Cost < 0 || math.IsNaN(s.ActualCost) || math.IsInf(s.ActualCost, 0) || math.IsNaN(pair.up.Cost) || math.IsInf(pair.up.Cost, 0) {
		return samples
	}
	idx := -1
	for i := range samples {
		if samples[i].AccountID == s.AccountID && samples[i].GroupID == s.GroupID && samples[i].UpstreamKeyID == pair.upstreamKeyID {
			idx = i
			break
		}
	}
	if idx < 0 {
		samples = append(samples, ohlaoCustomerCostSample{AccountID: s.AccountID, GroupID: s.GroupID, UpstreamKeyID: pair.upstreamKeyID})
		idx = len(samples) - 1
	}
	v := &samples[idx]
	if v.Requests >= ohlaoCustomerReviewLimit {
		return samples
	}
	v.Requests++
	v.OfficialCostUSD += math.Max(0, s.TotalCost)
	v.UpstreamCost += math.Max(0, pair.up.Cost)
	v.CustomerBilled += math.Max(0, s.ActualCost)
	if v.EarliestAt.IsZero() || s.CreatedAt.Before(v.EarliestAt) {
		v.EarliestAt = s.CreatedAt
	}
	if v.LatestAt.IsZero() || s.CreatedAt.After(v.LatestAt) {
		v.LatestAt = s.CreatedAt
	}
	return samples
}

func classifySampleMargin(revenue, cost, lowMarginPct float64) string {
	if revenue < 0 || cost < 0 || math.IsNaN(revenue) || math.IsNaN(cost) || math.IsInf(revenue, 0) || math.IsInf(cost, 0) {
		return ""
	}
	if cost > revenue {
		// Keep the measured deficit while separating floating point noise and slight loss.
		if cost-revenue <= 1e-10*math.Max(1, math.Max(cost, revenue)) || (revenue > 0 && (cost-revenue)/revenue*100 <= autopilotSlightLossPct+1e-10) {
			return autopilotKindMarginObservation
		}
		return autopilotKindSampleLoss
	}
	if revenue > 0 && (revenue-cost)/revenue*100 < lowMarginPct {
		return autopilotKindSampleLowMargin
	}
	return ""
}

func customerCostSamples(pairs []matchedUsagePair) []ohlaoCustomerCostSample {
	var samples []ohlaoCustomerCostSample
	for _, pair := range pairs {
		samples = appendCustomerCostSample(samples, pair)
	}
	return samples
}

func needsCustomerCostReview(samples []ohlaoCustomerCostSample, quotaCNY, localCNY float64, policy OHLaoAutopilotPolicy) bool {
	for _, s := range samples {
		if s.Requests < max(int64(ohlaoRealPricingSampleLimit), policy.RealCostMinSamples) || classifySampleMargin(s.CustomerBilled*localCNY, s.UpstreamCost*quotaCNY, policy.MinNetMarginPct) != "" {
			return true
		}
	}
	return len(samples) == 0
}

// Reconcile only an evaluated account/group. Missing samples never imply recovery.
func reconcileSampleCostHints(ctx context.Context, db *gorm.DB, channelID uint, accountID, groupID, keyID int64, currentKind string, sampleAt time.Time) error {
	var pending []storage.OHLaoAutopilotAction
	if err := db.WithContext(ctx).Where("status = ? AND channel_id = ? AND account_id = ? AND group_id = ? AND (upstream_key_id = ? OR upstream_key_id = 0) AND kind IN ?", autopilotStatusPending, channelID, accountID, groupID, keyID,
		[]string{autopilotKindRealCostSurge, autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindMarginObservation}).Find(&pending).Error; err != nil {
		return err
	}
	hasStable := false
	for i := range pending {
		if strings.HasPrefix(pending[i].DedupKey, "margin_family:") {
			hasStable = true
			break
		}
	}
	for _, act := range pending {
		stable := strings.HasPrefix(act.DedupKey, "margin_family:")
		if stable {
			// margin_family:* 是稳定对象键：亏损<->低毛利之间的分类切换由 upsert 原地更新，
			// 只有当前已是健康（currentKind 为空）时才在这里关闭。
			if currentKind != "" {
				continue
			}
		} else if hasStable {
			// 已有稳定对象键的待办时，旧格式的重复 pending 一律清理。
		} else if act.Kind == currentKind {
			continue
		}
		var evidence struct {
			SampleLatestAt time.Time `json:"sample_latest_at"`
		}
		_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &evidence)
		if !evidence.SampleLatestAt.IsZero() && sampleAt.Before(evidence.SampleLatestAt) {
			continue
		}
		after, _ := json.Marshal(map[string]any{"reason": "sample_reclassified", "current_kind": currentKind, "sample_latest_at": sampleAt})
		if err := db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("id = ? AND status = ?", act.ID, autopilotStatusPending).
			Updates(map[string]any{"status": autopilotStatusResolved, "after_json": string(after), "updated_at": time.Now()}).Error; err != nil {
			return err
		}
	}
	return nil
}

// resolveLegacyMarginDuplicates 清理同一对象上旧格式（kind:channel:account:group:key）
// 的 pending 建议：新的稳定 margin_family:* 待办已存在时，旧条目只会造成重复噪音。
func resolveLegacyMarginDuplicates(ctx context.Context, db *gorm.DB, channelID uint, accountID, groupID, keyID int64) error {
	return db.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).
		Where("status = ? AND channel_id = ? AND account_id = ? AND group_id = ? AND (upstream_key_id = ? OR upstream_key_id = 0) AND kind IN ? AND dedup_key NOT LIKE ?",
			autopilotStatusPending, channelID, accountID, groupID, keyID,
			[]string{autopilotKindRealCostSurge, autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindMarginObservation}, "margin_family:%").
		Updates(map[string]any{
			"status":     autopilotStatusResolved,
			"after_json": `{"reason":"legacy_margin_duplicate"}`,
			"updated_at": time.Now(),
		}).Error
}

func persistSampleCostHint(ctx context.Context, db *gorm.DB, channelID uint, sample ohlaoCustomerCostSample, kind string, hint *storage.OHLaoAutopilotAction) (bool, error) {
	created := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pending []storage.OHLaoAutopilotAction
		if err := tx.Where("status = ? AND channel_id = ? AND account_id = ? AND group_id = ? AND (upstream_key_id = ? OR upstream_key_id = 0) AND kind IN ?",
			autopilotStatusPending, channelID, sample.AccountID, sample.GroupID, sample.UpstreamKeyID,
			[]string{autopilotKindRealCostSurge, autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindMarginObservation}).Find(&pending).Error; err != nil {
			return err
		}
		for _, act := range pending {
			var evidence struct {
				SampleLatestAt time.Time `json:"sample_latest_at"`
			}
			_ = json.Unmarshal([]byte(act.ActionPayloadJSON), &evidence)
			if sample.LatestAt.Before(evidence.SampleLatestAt) {
				return nil
			}
		}
		if hint != nil {
			var dismissed []storage.OHLaoAutopilotAction
			if err := tx.Where("dedup_key = ? AND status = ?", hint.DedupKey, autopilotStatusDismissed).Find(&dismissed).Error; err != nil {
				return err
			}
			for _, act := range dismissed {
				if act.ActionPayloadJSON == hint.ActionPayloadJSON {
					return nil
				}
			}
		}
		if sample.ReviewRequested && !sample.ReviewComplete {
			if len(pending) > 0 || hint == nil {
				return nil
			}
			var err error
			created, err = upsertAutopilotAction(ctx, tx, hint)
			if err == nil {
				err = resolveLegacyMarginDuplicates(ctx, tx, channelID, sample.AccountID, sample.GroupID, sample.UpstreamKeyID)
			}
			return err
		}
		if hint == nil && sample.Requests < max(int64(ohlaoRealPricingSampleLimit), loadOHLaoAutopilotPolicy(ctx, tx).RealCostMinSamples) {
			return nil
		}
		if err := reconcileSampleCostHints(ctx, tx, channelID, sample.AccountID, sample.GroupID, sample.UpstreamKeyID, kind, sample.LatestAt); err != nil {
			return err
		}
		if hint != nil {
			var err error
			created, err = upsertAutopilotAction(ctx, tx, hint)
			if err == nil {
				err = resolveLegacyMarginDuplicates(ctx, tx, channelID, sample.AccountID, sample.GroupID, sample.UpstreamKeyID)
			}
			return err
		}
		return nil
	})
	return created && err == nil, err
}

func sampleCostHint(sample ohlaoCustomerCostSample, channel storage.Channel, accountName, groupName string, upstreamGroup string, quotaCNY, localCNY float64, policy OHLaoAutopilotPolicy) *storage.OHLaoAutopilotAction {
	if sample.Requests < policy.RealCostMinSamples || sample.LatestAt.IsZero() || quotaCNY <= 0 || localCNY <= 0 {
		return nil
	}
	revenue, cost := sample.CustomerBilled*localCNY, sample.UpstreamCost*quotaCNY
	kind := classifySampleMargin(revenue, cost, policy.MinNetMarginPct)
	if kind == "" || !sampleMeetsHintThreshold(kind, revenue, cost) {
		return nil
	}
	label, severity := "客户样本低毛利", notify.SeverityP1
	if kind == autopilotKindSampleLoss {
		label, severity = "客户样本亏损", notify.SeverityP0
	}
	if kind == autopilotKindMarginObservation {
		label, severity = "客户样本轻微负毛利观察", notify.SeverityP2
	}
	if !sample.ReviewComplete || sample.Requests < max(int64(ohlaoRealPricingSampleLimit), policy.RealCostMinSamples) {
		severity = notify.SeverityP2
	}
	reviewText := fmt.Sprintf("近 %d 次扩样已完成，实际有效客户样本 %d 笔", sample.SampleLimit, sample.Requests)
	if !sample.ReviewComplete {
		reviewText = "扩样未完成，待复核，不升级紧急告警"
	} else if minimum := max(int64(ohlaoRealPricingSampleLimit), policy.RealCostMinSamples); sample.Requests < minimum {
		reviewText += fmt.Sprintf("，不足 %d 笔，仅供观察", minimum)
	}
	marginText := "客户扣费为零"
	if revenue > 0 {
		marginText = fmt.Sprintf("扣费口径毛利 %.1f%%", (revenue-cost)/revenue*100)
	}
	payload, _ := json.Marshal(map[string]any{"op": "cost_hint", "sample_latest_at": sample.LatestAt, "sample_earliest_at": sample.EarliestAt,
		"requests": sample.Requests, "customer_billed_cny": revenue, "upstream_cost_cny": cost, "profit_cny": revenue - cost, "basis": "customer_balance_deduction", "review_complete": sample.ReviewComplete, "sample_limit": sample.SampleLimit, "slight_loss_pct": autopilotSlightLossPct})
	// 同一组 (渠道/账号/分组/上游Key) 的毛利结论共用一个稳定对象键，kind 只是可变字段。
	// 这样样本在亏损↔低毛利之间抖动时只会原地更新，不会 resolve 一条又新建一条。
	return &storage.OHLaoAutopilotAction{DedupKey: fmt.Sprintf("margin_family:%d:%d:%d:%d", channel.ID, sample.AccountID, sample.GroupID, sample.UpstreamKeyID), Kind: kind, Severity: severity, Status: autopilotStatusPending,
		Title: fmt.Sprintf("%s：%s · %s", label, accountName, groupName),
		Summary: fmt.Sprintf("%s · %s，%d 笔客户请求，扣费折合 ¥%.6f，上游成本 ¥%.6f，差额 ¥%.6f，%s。%s。轻微负毛利观察线 -%.1f%%。样本 %s 至 %s。未计客户充值优惠；管理员与订阅请求不参与该毛利判断。仅提示，未执行停用。", channel.Name, upstreamGroup, sample.Requests, revenue, cost, revenue-cost, marginText, reviewText, autopilotSlightLossPct,
			sample.EarliestAt.In(ohlaoBillingLocation()).Format("01-02 15:04"), sample.LatestAt.In(ohlaoBillingLocation()).Format("01-02 15:04")),
		DeepLink: fmt.Sprintf("/channels/pricing?channel_id=%d", channel.ID), ChannelID: channel.ID, ChannelName: channel.Name, AccountID: sample.AccountID, AccountName: accountName,
		GroupID: sample.GroupID, GroupName: groupName, UpstreamKeyID: sample.UpstreamKeyID, EstimatedImpact: math.Max(0, cost-revenue), ActionPayloadJSON: string(payload)}
}
