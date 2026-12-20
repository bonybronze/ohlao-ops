package notify

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

// Policy 通知去抖策略。所有字段都是面向"少烦用户"取向：
//   - BatchRateChanges：同次扫描中合并多条倍率相关通知
//   - MinChangePct：涨跌幅小于阈值时跳过推送（仍写入 RateChangeLog 表）
//   - BalanceLowCooldown：同渠道 balance_low 在窗口内不重复发送
//   - SendMaxAttempts：单条消息最多发送尝试次数（含首发），<=1 表示不重试
type Policy struct {
	NotificationPrefix                       string
	BatchRateChanges                         bool
	MinChangePct                             float64
	BalanceLowEnabled                        bool
	BalanceLowCooldown                       time.Duration
	RateMarginInversionCooldown              time.Duration
	BalanceBurnRateEnabled                   bool
	BalanceBurnRateWindow                    time.Duration
	BalanceBurnRateMinDrop                   float64
	BalanceBurnRateMaxDuration               time.Duration
	ActiveGroupBalanceRiskEnabled            bool
	ActiveGroupRemainingThresholdPct         float64
	SubscriptionDailyRemainingThresholdPct   float64
	SubscriptionWeeklyRemainingThresholdPct  float64
	SubscriptionMonthlyRemainingThresholdPct float64
	SubscriptionExpiryThreshold              time.Duration
	SubscriptionAlertCooldown                time.Duration
	SchedulerKeyErrorRateThreshold           float64
	SchedulerKeyErrorMinRequests1m           int64
	SchedulerKeyAlertCooldown                time.Duration
	SecurityAlertCooldown                    time.Duration
	AutopilotAlertCooldown                   time.Duration
	QuietHoursEnabled                        bool
	QuietHoursStart                          string
	QuietHoursEnd                            string
	RelevanceFilterEnabled                   bool
	PublicBaseURL                            string
	SendMaxAttempts                          int
}

// CooldownStore Dispatcher 用来判断某个 (channelID, event) 是否还在冷却窗口。
//
// 抽象成 interface 是为了让 dispatcher 不依赖具体存储；
// 生产实现是 *storage.Notifications.TryClaimCooldown；
// 测试时可以注入一个内存 stub。
type CooldownStore interface {
	TryClaimCooldown(channelID uint, event storage.NotificationEvent, cooldown time.Duration) (bool, error)
}

// CooldownResetter 可选扩展：当广播结果没有任何渠道成功送达时，释放刚刚占用的冷却名额。
type CooldownResetter interface {
	ResetCooldown(channelID uint, event storage.NotificationEvent) error
}

// RateChange 是一条待发送的倍率相关记录（去抖 / 合并的基本单元）。
type RateChange struct {
	Removed      bool
	GroupName    string
	OldGroupName string
	GroupID      int64
	OldRatio     float64
	NewRatio     float64
	OldComp      float64
	NewComp      float64
	ChangedAt    time.Time
}

type RateStructureChange struct {
	Added   []RateChange
	Removed []RateChange
	Renamed []RateRename
}

type RateRename struct {
	OldGroupName string
	NewGroupName string
	GroupID      int64
	Ratio        float64
}

// ChangePctAbove 涨跌幅是否达到阈值。
// minPct = 0 表示不过滤。OldRatio = 0 时按"新出现的分组"处理，永远算"达到阈值"。
func (rc RateChange) ChangePctAbove(minPct float64) bool {
	if minPct <= 0 {
		return true
	}
	if rc.OldRatio == 0 {
		return true
	}
	pct := math.Abs(rc.NewRatio-rc.OldRatio) / math.Abs(rc.OldRatio) * 100
	return pct >= minPct
}

// BuildBatchMessage 把多条 RateChange 合并成一条 notify.Message。
// 当只有 1 条时仍走这个路径，但 Subject / Body 自然退化成单条提醒。
func BuildBatchMessage(channel *storage.Channel, changes []RateChange) Message {
	return BuildRateBatchMessage(channel, storage.EventRateChanged, changes)
}

func BuildRateBatchMessage(channel *storage.Channel, event storage.NotificationEvent, changes []RateChange) Message {
	if len(changes) == 0 {
		return Message{}
	}
	now := time.Now()
	if len(changes) == 1 {
		c := changes[0]
		if event == storage.EventRateAdded {
			return Message{
				Event:     storage.EventRateAdded,
				ChannelID: channel.ID,
				ModelName: c.GroupName,
				Subject:   fmt.Sprintf("【分组新增提醒】%s · %s", channel.Name, c.GroupName),
				Body: fmt.Sprintf(
					"渠道：%s\n新增分组：%s\n倍率：%g\n发现时间：%s",
					channel.Name, c.GroupName, c.NewRatio, now.Format("2006-01-02 15:04"),
				),
			}
		}
		if event == storage.EventRateRemoved {
			return Message{
				Event:     storage.EventRateRemoved,
				ChannelID: channel.ID,
				ModelName: c.GroupName,
				Subject:   fmt.Sprintf("【分组移除提醒】%s · %s", channel.Name, c.GroupName),
				Body: fmt.Sprintf(
					"渠道：%s\n移除分组：%s\n原倍率：%g\n发现时间：%s",
					channel.Name, c.GroupName, c.OldRatio, now.Format("2006-01-02 15:04"),
				),
			}
		}
		return Message{
			Event:     storage.EventRateChanged,
			ChannelID: channel.ID,
			ModelName: c.GroupName,
			Subject:   fmt.Sprintf("【倍率变化提醒】%s · %s", channel.Name, c.GroupName),
			Body: fmt.Sprintf(
				"渠道：%s\n分组倍率：%s 由 %g %s至 %g\n变化时间：%s",
				channel.Name, c.GroupName, c.OldRatio, arrowFor(c.OldRatio, c.NewRatio), c.NewRatio,
				now.Format("2006-01-02 15:04"),
			),
		}
	}

	// 合并多条：subject 简短，body 列出每条。
	var b strings.Builder
	switch event {
	case storage.EventRateAdded:
		fmt.Fprintf(&b, "渠道：%s\n共 %d 个新增分组：\n", channel.Name, len(changes))
		for _, c := range changes {
			fmt.Fprintf(&b, "  · %s：倍率 %g\n", c.GroupName, c.NewRatio)
		}
		fmt.Fprintf(&b, "时间：%s", now.Format("2006-01-02 15:04"))
		return Message{
			Event:     storage.EventRateAdded,
			ChannelID: channel.ID,
			ModelName: "",
			Subject:   fmt.Sprintf("【分组新增提醒】%s · %d 个分组", channel.Name, len(changes)),
			Body:      b.String(),
		}
	case storage.EventRateRemoved:
		fmt.Fprintf(&b, "渠道：%s\n移除 %d 个分组：\n", channel.Name, len(changes))
		for _, c := range changes {
			fmt.Fprintf(&b, "  · %s：原倍率 %g\n", c.GroupName, c.OldRatio)
		}
		fmt.Fprintf(&b, "时间：%s", now.Format("2006-01-02 15:04"))
		return Message{
			Event:     storage.EventRateRemoved,
			ChannelID: channel.ID,
			ModelName: "",
			Subject:   fmt.Sprintf("【分组移除提醒】%s · %d 个分组", channel.Name, len(changes)),
			Body:      b.String(),
		}
	default:
		fmt.Fprintf(&b, "渠道：%s\n共 %d 个分组倍率变化：\n", channel.Name, len(changes))
		for _, c := range changes {
			fmt.Fprintf(&b, "  · %s：%g %s至 %g\n",
				c.GroupName, c.OldRatio, arrowFor(c.OldRatio, c.NewRatio), c.NewRatio)
		}
		fmt.Fprintf(&b, "时间：%s", now.Format("2006-01-02 15:04"))
	}

	// ModelName 在合并消息里没有单一值；填空，订阅过滤改在 Dispatcher 里按"先按订阅切片再合并"处理。
	return Message{
		Event:     storage.EventRateChanged,
		ChannelID: channel.ID,
		ModelName: "",
		Subject:   fmt.Sprintf("【倍率变化提醒】%s · %d 个分组变动", channel.Name, len(changes)),
		Body:      b.String(),
	}
}

func BuildRateStructureMessage(channel *storage.Channel, change RateStructureChange) Message {
	total := len(change.Added) + len(change.Removed) + len(change.Renamed)
	if channel == nil || total == 0 {
		return Message{}
	}
	now := time.Now()
	var b strings.Builder
	fmt.Fprintf(&b, "渠道：%s\n共 %d 个分组变动", channel.Name, total)
	if len(change.Added) > 0 {
		fmt.Fprintf(&b, "\n\n新增 %d 个分组：\n", len(change.Added))
		for _, c := range change.Added {
			fmt.Fprintf(&b, "  · %s：倍率 %g\n", c.GroupName, c.NewRatio)
		}
	}
	if len(change.Removed) > 0 {
		fmt.Fprintf(&b, "\n移除 %d 个分组：\n", len(change.Removed))
		for _, c := range change.Removed {
			fmt.Fprintf(&b, "  · %s：原倍率 %g\n", c.GroupName, c.OldRatio)
		}
	}
	if len(change.Renamed) > 0 {
		fmt.Fprintf(&b, "\n上游分组改名 %d 个：\n", len(change.Renamed))
		for _, c := range change.Renamed {
			fmt.Fprintf(&b, "  · %s → %s：倍率 %g\n", c.OldGroupName, c.NewGroupName, c.Ratio)
		}
	}
	fmt.Fprintf(&b, "\n时间：%s", now.Format("2006-01-02 15:04"))

	subject := fmt.Sprintf("[分组变动通知] %s · 新增 %d / 移除 %d", channel.Name, len(change.Added), len(change.Removed))
	if len(change.Renamed) > 0 {
		subject = fmt.Sprintf("[分组变动通知] %s · 新增 %d / 改名 %d / 移除 %d", channel.Name, len(change.Added), len(change.Renamed), len(change.Removed))
	}
	return Message{
		Event:     storage.EventRateStructureChanged,
		ChannelID: channel.ID,
		ModelName: "",
		Subject:   subject,
		Body:      b.String(),
	}
}

func arrowFor(oldV, newV float64) string {
	switch {
	case newV > oldV:
		return "上涨"
	case newV < oldV:
		return "下调"
	default:
		return "调整"
	}
}

// DefaultSeverityForEvent returns the canonical P0/P1/P2 severity for an event.
func DefaultSeverityForEvent(event storage.NotificationEvent) string {
	switch event {
	case storage.EventRealCostSurgePaused,
		storage.EventAutopilotBlastBreaker,
		storage.EventRateGuardPaused,
		storage.EventSecurityAlert,
		storage.EventSecurityFundAnomaly,
		storage.EventSecurityTrafficAttack:
		return SeverityP0
	case storage.EventDailyAutopilotDigest,
		storage.EventRateGuardRecovered,
		storage.EventRateAdded,
		storage.EventAnnouncement:
		return SeverityP2
	default:
		return SeverityP1
	}
}

// EffectiveSeverity normalizes explicit msg.Severity or falls back to event default.
func EffectiveSeverity(msg Message) string {
	switch strings.ToLower(strings.TrimSpace(msg.Severity)) {
	case SeverityP0:
		return SeverityP0
	case SeverityP1:
		return SeverityP1
	case SeverityP2:
		return SeverityP2
	default:
		return DefaultSeverityForEvent(msg.Event)
	}
}

// DecisionCard represents a structured 4-section operational alert/opportunity card.
type DecisionCard struct {
	Event       storage.NotificationEvent
	Severity    string
	ChannelID   uint
	CooldownKey uint
	ModelName   string
	Headline    string
	AccountLine string
	ActionTaken string
	Redundancy  string
	NextStep    string
	DeepLink    string
}

// BuildDecisionCardMessage constructs a concise, scannable 4-section operational card.
func BuildDecisionCardMessage(card DecisionCard) Message {
	sev := strings.ToLower(strings.TrimSpace(card.Severity))
	if sev == "" {
		sev = DefaultSeverityForEvent(card.Event)
	}
	sevTag := strings.ToUpper(sev)
	subject := strings.TrimSpace(card.Headline)
	if subject != "" && !strings.HasPrefix(subject, "[") && !strings.HasPrefix(subject, "【") {
		subject = fmt.Sprintf("[%s] %s", sevTag, subject)
	}

	var b strings.Builder
	if s := strings.TrimSpace(card.AccountLine); s != "" {
		fmt.Fprintf(&b, "账目与变动：%s\n", s)
	}
	if s := strings.TrimSpace(card.ActionTaken); s != "" {
		fmt.Fprintf(&b, "系统已执行：%s\n", s)
	}
	if s := strings.TrimSpace(card.Redundancy); s != "" {
		fmt.Fprintf(&b, "当前容灾态：%s\n", s)
	}
	if s := strings.TrimSpace(card.NextStep); s != "" {
		fmt.Fprintf(&b, "建议下一步：%s\n", s)
	}
	fmt.Fprintf(&b, "时间：%s", time.Now().Format("2006-01-02 15:04"))

	return Message{
		Event:       card.Event,
		Severity:    sev,
		ChannelID:   card.ChannelID,
		CooldownKey: card.CooldownKey,
		ModelName:   card.ModelName,
		DeepLink:    strings.TrimSpace(card.DeepLink),
		ActionHint:  strings.TrimSpace(card.NextStep),
		Subject:     subject,
		Body:        strings.TrimSpace(b.String()),
	}
}

// RateImpactAssessment describes how an upstream group change affects local Sub2API groups.
type RateImpactAssessment struct {
	Relevant      bool
	ImpactedCount int
	Arbitrage     bool
	Severity      string
	SummaryLines  []string
	DeepLink      string
	ActionHint    string
}

// RateImpactEnricher optionally inspects upstream rate/structure changes against live Sub2API bindings.
type RateImpactEnricher func(ctx context.Context, channel *storage.Channel, event storage.NotificationEvent, changes []RateChange) *RateImpactAssessment

// IsWithinQuietHours reports whether t falls inside [startHHMM, endHHMM] (supporting overnight spans like 23:30-08:30).
func IsWithinQuietHours(t time.Time, startHHMM, endHHMM string) bool {
	startMin, ok1 := parseHHMMMinutes(startHHMM)
	endMin, ok2 := parseHHMMMinutes(endHHMM)
	if !ok1 || !ok2 || startMin == endMin {
		return false
	}
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := t.In(loc)
	cur := local.Hour()*60 + local.Minute()
	if startMin < endMin {
		return cur >= startMin && cur < endMin
	}
	// Overnight window: e.g. 23:30 -> 08:30
	return cur >= startMin || cur < endMin
}

func parseHHMMMinutes(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil || h < 0 || h > 23 {
		return 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
