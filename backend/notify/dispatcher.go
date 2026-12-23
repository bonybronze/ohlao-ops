package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
)

// Dispatcher 把单条事件 fan-out 到所有启用的通知渠道，并按 Policy 做去抖。
type Dispatcher struct {
	repo           *storage.Notifications
	cipher         *crypto.Cipher
	log            *slog.Logger
	mu             sync.RWMutex
	policy         Policy
	proxy          config.ProxyConfig
	cooldown       CooldownStore
	impactEnricher RateImpactEnricher
	nowFunc        func() time.Time
}

// NewDispatcher 用 *storage.Notifications 作为 CooldownStore 的具体实现，
// 跨重启的冷却记录持久化在 notification_cooldowns 表里。
//
// 如果上层需要注入 stub（比如单测），可以用 NewDispatcherWithCooldown。
func NewDispatcher(repo *storage.Notifications, cipher *crypto.Cipher, log *slog.Logger, policy Policy) *Dispatcher {
	return NewDispatcherWithCooldown(repo, cipher, log, policy, repo)
}

func NewDispatcherWithCooldown(repo *storage.Notifications, cipher *crypto.Cipher, log *slog.Logger, policy Policy, cooldown CooldownStore) *Dispatcher {
	if policy.SendMaxAttempts <= 0 {
		policy.SendMaxAttempts = 1
	}
	return &Dispatcher{
		repo:     repo,
		cipher:   cipher,
		log:      log,
		policy:   policy,
		cooldown: cooldown,
	}
}

// Policy 返回当前策略，便于调用方做条件分支（如是否走批量路径）。
func (d *Dispatcher) Policy() Policy {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.policy
}

func (d *Dispatcher) UpdatePolicy(policy Policy) {
	if policy.SendMaxAttempts <= 0 {
		policy.SendMaxAttempts = 1
	}
	d.mu.Lock()
	d.policy = policy
	d.mu.Unlock()
}

func (d *Dispatcher) UpdateProxyConfig(cfg config.ProxyConfig) {
	d.mu.Lock()
	d.proxy = cfg
	d.mu.Unlock()
}

// SetRateImpactEnricher wires live Sub2API binding analysis into rate/structure notifications.
func (d *Dispatcher) SetRateImpactEnricher(fn RateImpactEnricher) {
	d.mu.Lock()
	d.impactEnricher = fn
	d.mu.Unlock()
}

func (d *Dispatcher) currentTime() time.Time {
	d.mu.RLock()
	fn := d.nowFunc
	d.mu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (d *Dispatcher) enrichRateImpact(ctx context.Context, channel *storage.Channel, event storage.NotificationEvent, changes []RateChange) *RateImpactAssessment {
	d.mu.RLock()
	fn := d.impactEnricher
	d.mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, channel, event, changes)
}

func (d *Dispatcher) suppressedByQuietHours(msg Message) bool {
	policy := d.Policy()
	if !policy.QuietHoursEnabled {
		return false
	}
	if EffectiveSeverity(msg) == SeverityP0 {
		return false
	}
	// Daily digest is explicitly scheduled by the operator and never silenced by quiet hours.
	if msg.Event == storage.EventDailyAutopilotDigest {
		return false
	}
	return IsWithinQuietHours(d.currentTime(), policy.QuietHoursStart, policy.QuietHoursEnd)
}

func (d *Dispatcher) proxyURL() (string, error) {
	d.mu.RLock()
	cfg := d.proxy
	d.mu.RUnlock()
	return cfg.ActiveURL()
}

// Send 把消息发送到一个具体的渠道（用于"测试发送"按钮）。
// 不走 Policy 过滤 / 不走重试——测试场景要求快速反馈，失败立刻显示出来。
func (d *Dispatcher) Send(ctx context.Context, ch *storage.NotificationChannel, msg Message) error {
	msg = d.withNotificationPrefix(msg)
	cfgJSON, err := d.cipher.Decrypt(ch.ConfigCipher)
	if err != nil {
		return fmt.Errorf("decrypt config: %w", err)
	}
	n, err := Build(ch, cfgJSON)
	if err != nil {
		return err
	}
	if err := d.applyProxy(ch, n); err != nil {
		return err
	}
	err = n.Send(ctx, msg)
	d.logResult(ch.ID, msg, err)
	return err
}

// SendRaw sends a one-shot test message using an unsaved plaintext config JSON
// without writing a delivery log row (used by the pre-save "测试发送" button).
func (d *Dispatcher) SendRaw(ctx context.Context, ch *storage.NotificationChannel, cfgJSON string, msg Message) error {
	msg = d.withNotificationPrefix(msg)
	n, err := Build(ch, cfgJSON)
	if err != nil {
		return err
	}
	if err := d.applyProxy(ch, n); err != nil {
		return err
	}
	return n.Send(ctx, msg)
}

// Dispatch 按事件类型广播到所有启用的通知渠道，返回累计错误（部分失败也会写日志）。
//
// 订阅过滤：渠道配置 Subscriptions 非空时，必须有任意一条订阅命中 msg 才发送；
// 空订阅列表（""/null/[]）视为"订阅一切"，向后兼容已有通知渠道。
//
// 去抖：balance_low 同渠道在 BalanceLowCooldown 内不重复推送，状态在数据库里持久化。
// 失败：按 SendMaxAttempts 进行指数退避重试。
func (d *Dispatcher) Dispatch(ctx context.Context, msg Message) error {
	_, err := d.DispatchWithStats(ctx, msg)
	return err
}

// DispatchWithStats 与 Dispatch 相同，但额外返回成功送达的渠道数。
// 当没有任何启用的渠道订阅该事件、处于静默时段、或冷却命中时返回 0。
// 调用方只有在 count > 0 时才应把「已通知」落库，避免静默失败被误记为成功。
func (d *Dispatcher) DispatchWithStats(ctx context.Context, msg Message) (int, error) {
	if d.suppressedByQuietHours(msg) {
		if d.log != nil {
			d.log.Debug("notification suppressed by quiet hours", "event", msg.Event, "severity", EffectiveSeverity(msg))
		}
		return 0, nil
	}
	targets, err := d.matchingChannels(msg, nil)
	if err != nil {
		return 0, err
	}
	if len(targets) == 0 {
		return 0, nil
	}
	suppressed, claimed, cooldownKey := d.claimCooldown(msg)
	if suppressed {
		return 0, nil
	}
	delivered, sendErr := d.sendToChannels(ctx, targets, msg)
	if delivered == 0 && claimed {
		d.releaseCooldown(cooldownKey, msg.Event)
	}
	return delivered, sendErr
}

// DispatchRateBatch 把一次扫描收集到的多条 RateChange 按 Policy 合并 / 过滤后推送。
//
//   - 先按 MinChangePct 过滤掉小变动
//   - 然后对每个通知渠道：先用它自己的 Subscriptions 切片出它关心的 changes，
//     再按 BatchRateChanges 决定合并发送 1 条还是逐条发送
//
// 关键：合并消息只包含订阅匹配的子集，避免"全合并后 ModelName=” 被 groups 模式订阅过滤掉"的边界。
func (d *Dispatcher) DispatchRateBatch(ctx context.Context, channel *storage.Channel, changes []RateChange) error {
	return d.DispatchRateEventBatch(ctx, channel, storage.EventRateChanged, changes)
}

func (d *Dispatcher) DispatchRateEventBatch(ctx context.Context, channel *storage.Channel, event storage.NotificationEvent, changes []RateChange) error {
	if channel == nil || len(changes) == 0 {
		return nil
	}
	policy := d.Policy()

	filtered := make([]RateChange, 0, len(changes))
	for _, c := range changes {
		if event != storage.EventRateChanged || c.ChangePctAbove(policy.MinChangePct) {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) == 0 {
		return nil
	}

	impact := d.enrichRateImpact(ctx, channel, event, filtered)
	if policy.RelevanceFilterEnabled && impact != nil && !impact.Relevant && !impact.Arbitrage {
		if d.log != nil {
			d.log.Debug("rate notification suppressed by relevance filter", "channel_id", channel.ID, "event", event, "count", len(filtered))
		}
		return nil
	}
	probeMsg := Message{Event: event, ChannelID: channel.ID}
	if impact != nil && impact.Severity != "" {
		probeMsg.Severity = impact.Severity
	}
	if d.suppressedByQuietHours(probeMsg) {
		return nil
	}

	notifyChannels, err := d.repo.ListEnabledChannels()
	if err != nil {
		return err
	}
	if len(notifyChannels) == 0 {
		return nil
	}
	channelActive := channel.MonitorEnabled

	var errs []error
	for i := range notifyChannels {
		nch := notifyChannels[i]
		subs, _ := ParseSubscriptions(nch.Subscriptions)

		// 切出该通知渠道关心的 changes 子集。
		matching := subsetForSubscriptions(channel.ID, event, filtered, subs, channelActive)
		if len(matching) == 0 {
			continue
		}

		if policy.BatchRateChanges {
			merged := applyImpactToMessage(BuildRateBatchMessage(channel, event, matching), impact)
			if err := d.sendOne(ctx, &nch, merged); err != nil {
				errs = append(errs, err)
			}
		} else {
			// 用户显式关掉合并：仍按订阅切片，但逐条发。
			for _, c := range matching {
				single := applyImpactToMessage(BuildRateBatchMessage(channel, event, []RateChange{c}), impact)
				if err := d.sendOne(ctx, &nch, single); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

func (d *Dispatcher) DispatchRateStructureBatch(ctx context.Context, channel *storage.Channel, change RateStructureChange) error {
	if channel == nil || len(change.Added)+len(change.Removed)+len(change.Renamed) == 0 {
		return nil
	}
	policy := d.Policy()
	combined := make([]RateChange, 0, len(change.Added)+len(change.Removed))
	for _, removed := range change.Removed {
		removed.Removed = true
		combined = append(combined, removed)
	}
	combined = append(combined, change.Added...)
	for _, rename := range change.Renamed {
		combined = append(combined, RateChange{
			GroupName:    rename.NewGroupName,
			OldGroupName: rename.OldGroupName,
			GroupID:      rename.GroupID,
		})
	}
	impact := d.enrichRateImpact(ctx, channel, storage.EventRateStructureChanged, combined)
	if policy.RelevanceFilterEnabled && impact != nil && !impact.Relevant && !impact.Arbitrage && len(change.Renamed) == 0 {
		return nil
	}
	probeMsg := Message{Event: storage.EventRateStructureChanged, ChannelID: channel.ID}
	if impact != nil && impact.Severity != "" {
		probeMsg.Severity = impact.Severity
	}
	if d.suppressedByQuietHours(probeMsg) {
		return nil
	}
	notifyChannels, err := d.repo.ListEnabledChannels()
	if err != nil {
		return err
	}
	if len(notifyChannels) == 0 {
		return nil
	}
	channelActive := channel.MonitorEnabled

	var errs []error
	for i := range notifyChannels {
		nch := notifyChannels[i]
		subs, _ := ParseSubscriptions(nch.Subscriptions)
		matching := RateStructureChange{
			Added:   subsetForSubscriptions(channel.ID, storage.EventRateStructureChanged, change.Added, subs, channelActive),
			Removed: subsetForSubscriptions(channel.ID, storage.EventRateStructureChanged, change.Removed, subs, channelActive),
		}
		for _, rename := range change.Renamed {
			matched := len(subs) == 0
			for _, groupName := range []string{rename.OldGroupName, rename.NewGroupName} {
				stub := Message{
					Event:     storage.EventRateStructureChanged,
					ChannelID: channel.ID,
					ModelName: groupName,
				}
				if AnyMatchWithChannelActive(subs, stub, channelActive) {
					matched = true
					break
				}
			}
			if matched {
				matching.Renamed = append(matching.Renamed, rename)
			}
		}
		if len(matching.Added)+len(matching.Removed)+len(matching.Renamed) == 0 {
			continue
		}
		msg := applyImpactToMessage(BuildRateStructureMessage(channel, matching), impact)
		if err := d.sendOne(ctx, &nch, msg); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// subsetForSubscriptions 把 changes 过滤成"匹配 subs 订阅规则"的子集。
// subs 为空（订阅一切）→ 返回全部。
func subsetForSubscriptions(upstreamID uint, event storage.NotificationEvent, changes []RateChange, subs []Subscription, channelActive bool) []RateChange {
	if len(subs) == 0 {
		return changes
	}
	out := make([]RateChange, 0, len(changes))
	for _, c := range changes {
		stub := Message{
			Event:     event,
			ChannelID: upstreamID,
			ModelName: c.GroupName,
		}
		if AnyMatchWithChannelActive(subs, stub, channelActive) {
			out = append(out, c)
		}
	}
	return out
}

func (d *Dispatcher) cooldownSpec(msg Message) (uint, time.Duration) {
	policy := d.Policy()
	cooldownKey := msg.CooldownKey
	if cooldownKey == 0 {
		cooldownKey = msg.ChannelID
	}
	if cooldownKey == 0 {
		return 0, 0
	}

	cooldown := time.Duration(0)
	switch msg.Event {
	case storage.EventBalanceLow:
		cooldown = policy.BalanceLowCooldown
	case storage.EventBalanceBurnRateHigh, storage.EventActiveGroupBalanceRisk:
		cooldown = policy.BalanceLowCooldown
	case storage.EventRateMarginInverted:
		cooldown = policy.RateMarginInversionCooldown
	case storage.EventMonitorFailed:
		cooldown = policy.RateMarginInversionCooldown
	case storage.EventLoginFailed:
		cooldown = policy.RateMarginInversionCooldown
		if cooldown <= 0 {
			cooldown = 30 * time.Minute
		}
	case storage.EventSubscriptionDailyLow, storage.EventSubscriptionWeeklyLow, storage.EventSubscriptionMonthlyLow, storage.EventSubscriptionExpiring:
		cooldown = policy.SubscriptionAlertCooldown
	case storage.EventSchedulerKeyErrorRateHigh:
		cooldown = policy.SchedulerKeyAlertCooldown
	case storage.EventSecurityAlert, storage.EventSecurityFundAnomaly, storage.EventSecurityTrafficAttack:
		cooldown = policy.SecurityAlertCooldown
		if cooldown <= 0 {
			cooldown = 15 * time.Minute
		}
	case storage.EventRealCostSurgePaused,
		storage.EventUpstreamKeyInvalidated,
		storage.EventGroupRedundancyDegraded,
		storage.EventAutopilotStandbyPromoted,
		storage.EventModelCatalogDrift,
		storage.EventArbitrageOpportunity,
		storage.EventAutopilotBlastBreaker:
		cooldown = policy.AutopilotAlertCooldown
		if cooldown <= 0 {
			cooldown = 15 * time.Minute
		}
	default:
		return 0, 0
	}
	if cooldown <= 0 {
		return 0, 0
	}
	return cooldownKey, cooldown
}

// claimCooldown 尝试占用发送冷却名额，返回 (suppressed, claimed, cooldownKey)。
func (d *Dispatcher) claimCooldown(msg Message) (bool, bool, uint) {
	cooldownKey, cooldown := d.cooldownSpec(msg)
	if cooldownKey == 0 || cooldown <= 0 || d.cooldown == nil {
		return false, false, 0
	}
	ok, err := d.cooldown.TryClaimCooldown(cooldownKey, msg.Event, cooldown)
	if err != nil {
		if d.log != nil {
			d.log.Warn("cooldown lookup failed, sending anyway",
				"err", err, "channel_id", msg.ChannelID, "event", msg.Event)
		}
		return false, false, 0
	}
	if !ok {
		if d.log != nil {
			d.log.Debug("notification suppressed by cooldown",
				"event", msg.Event,
				"channel_id", msg.ChannelID,
				"cooldown", cooldown,
			)
		}
		return true, false, cooldownKey
	}
	return false, true, cooldownKey
}

func (d *Dispatcher) releaseCooldown(cooldownKey uint, event storage.NotificationEvent) {
	if cooldownKey == 0 || d.cooldown == nil {
		return
	}
	resetter, ok := d.cooldown.(CooldownResetter)
	if !ok {
		return
	}
	if err := resetter.ResetCooldown(cooldownKey, event); err != nil && d.log != nil {
		d.log.Warn("release notification cooldown failed",
			"err", err, "cooldown_key", cooldownKey, "event", event)
	}
}

// suppress 判断是否要按 cooldown 跳过本次发送。
func (d *Dispatcher) suppress(msg Message) bool {
	suppressed, _, _ := d.claimCooldown(msg)
	return suppressed
}

func (d *Dispatcher) matchingChannels(msg Message, extraFilter func(*storage.NotificationChannel) bool) ([]storage.NotificationChannel, error) {
	if d.repo == nil {
		return nil, nil
	}
	channels, err := d.repo.ListEnabledChannels()
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return nil, nil
	}
	channelActive := true
	if msg.ChannelID != 0 {
		var err error
		channelActive, err = d.upstreamChannelActive(msg.ChannelID)
		if err != nil && d.log != nil {
			d.log.Warn("upstream channel active lookup failed, sending anyway",
				"err", err, "channel_id", msg.ChannelID)
		}
		if err != nil {
			channelActive = true
		}
	}
	matched := make([]storage.NotificationChannel, 0, len(channels))
	for i := range channels {
		ch := channels[i]
		subs, _ := ParseSubscriptions(ch.Subscriptions)
		if len(subs) > 0 && !AnyMatchWithChannelActive(subs, msg, channelActive) {
			continue
		}
		if extraFilter != nil && !extraFilter(&ch) {
			continue
		}
		matched = append(matched, ch)
	}
	return matched, nil
}

func (d *Dispatcher) sendToChannels(ctx context.Context, targets []storage.NotificationChannel, msg Message) (int, error) {
	var errs []error
	delivered := 0
	for i := range targets {
		ch := targets[i]
		if err := d.sendOne(ctx, &ch, msg); err != nil {
			errs = append(errs, err)
		} else {
			delivered++
		}
	}
	return delivered, errors.Join(errs...)
}

// fanout 广播给所有启用的通知渠道（仅给 Dispatch 用，DispatchRateBatch 自己控订阅切片）。
//
// extraFilter 可选：用于在 ParseSubscriptions / AnyMatch 之后做额外裁剪；
// 当前没有调用方传入，保留参数位是为以后扩展。
func (d *Dispatcher) fanout(ctx context.Context, msg Message, extraFilter func(*storage.NotificationChannel) bool) error {
	_, err := d.fanoutCount(ctx, msg, extraFilter)
	return err
}

func (d *Dispatcher) fanoutCount(ctx context.Context, msg Message, extraFilter func(*storage.NotificationChannel) bool) (int, error) {
	targets, err := d.matchingChannels(msg, extraFilter)
	if err != nil || len(targets) == 0 {
		return 0, err
	}
	return d.sendToChannels(ctx, targets, msg)
}

func (d *Dispatcher) upstreamChannelActive(channelID uint) (bool, error) {
	if channelID == 0 {
		return true, nil
	}
	return d.repo.IsUpstreamChannelActive(channelID)
}

// sendOne 给单个通知渠道发送一条消息，包含"解密配置 → 构造 Notifier → 重试发送 → 写日志"。
func (d *Dispatcher) sendOne(ctx context.Context, ch *storage.NotificationChannel, msg Message) error {
	msg = d.withNotificationPrefix(msg)
	cfgJSON, err := d.cipher.Decrypt(ch.ConfigCipher)
	if err != nil {
		d.logResult(ch.ID, msg, err)
		return fmt.Errorf("decrypt %s: %w", ch.Name, err)
	}
	n, err := Build(ch, cfgJSON)
	if err != nil {
		d.logResult(ch.ID, msg, err)
		return fmt.Errorf("build %s: %w", ch.Name, err)
	}
	if err := d.applyProxy(ch, n); err != nil {
		d.logResult(ch.ID, msg, err)
		return fmt.Errorf("proxy %s: %w", ch.Name, err)
	}
	sendErr := d.sendWithRetry(ctx, ch.Name, n, msg)
	d.logResult(ch.ID, msg, sendErr)
	if sendErr != nil {
		return fmt.Errorf("send via %s: %w", ch.Name, sendErr)
	}
	return nil
}

func (d *Dispatcher) applyProxy(ch *storage.NotificationChannel, n Notifier) error {
	if ch == nil || !ch.ProxyEnabled {
		return nil
	}
	proxyURL, err := d.proxyURL()
	if err != nil {
		return err
	}
	if proxyURL == "" {
		return nil
	}
	setter, ok := n.(ProxySetter)
	if !ok {
		return nil
	}
	setter.SetProxy(proxyURL)
	return nil
}

func (d *Dispatcher) withNotificationPrefix(msg Message) Message {
	policy := d.Policy()
	if policy.NotificationPrefix != "" && msg.Subject != "" {
		msg.Subject = policy.NotificationPrefix + msg.Subject
	}
	if link := resolveNotificationDeepLink(policy.PublicBaseURL, msg.DeepLink); link != "" {
		if msg.Body == "" {
			msg.Body = "直达处理：" + link
		} else if !strings.Contains(msg.Body, link) {
			msg.Body = strings.TrimRight(msg.Body, "\n") + "\n直达处理：" + link
		}
	}
	return msg
}

func resolveNotificationDeepLink(baseURL, deepLink string) string {
	link := strings.TrimSpace(deepLink)
	if link == "" {
		return ""
	}
	if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return link
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return link
	}
	if !strings.HasPrefix(link, "/") {
		link = "/" + link
	}
	return base + link
}

func applyImpactToMessage(msg Message, impact *RateImpactAssessment) Message {
	if impact == nil {
		return msg
	}
	if impact.Severity != "" {
		msg.Severity = impact.Severity
	}
	if impact.DeepLink != "" && msg.DeepLink == "" {
		msg.DeepLink = impact.DeepLink
	}
	if impact.ActionHint != "" && msg.ActionHint == "" {
		msg.ActionHint = impact.ActionHint
	}
	if len(impact.SummaryLines) > 0 {
		var b strings.Builder
		b.WriteString(strings.TrimRight(msg.Body, "\n"))
		b.WriteString("\n\n【我方影响分析】")
		for _, line := range impact.SummaryLines {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				b.WriteString("\n  · ")
				b.WriteString(trimmed)
			}
		}
		if hint := strings.TrimSpace(impact.ActionHint); hint != "" {
			b.WriteString("\n建议动作：")
			b.WriteString(hint)
		}
		msg.Body = b.String()
	}
	return msg
}

// sendWithRetry 指数退避重试发送。
//
// 重试策略：
//   - 最多 SendMaxAttempts 次（含首发）
//   - 退避 = 2^(attempt-1) * 1s，上限 30s（即 1s / 2s / 4s / 8s / 16s / 30s ...）
//   - ctx 被取消时立即返回，不再等待
//
// 注意：所有错误都会重试，包括 "Telegram 401 unauthorized" 这类永久错误。
// 单用户场景下，简单胜过复杂；如果反复重试相同 401，反正最多 SendMaxAttempts 次就停了。
func (d *Dispatcher) sendWithRetry(ctx context.Context, channelName string, n Notifier, msg Message) error {
	maxAttempts := d.Policy().SendMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := n.Send(ctx, msg)
		if err == nil {
			return nil
		}
		if IsPermanentError(err) {
			return err
		}
		lastErr = err
		if attempt == maxAttempts {
			break
		}
		delay := backoffDelay(attempt)
		if d.log != nil {
			d.log.Warn("notify send failed, will retry",
				"channel", channelName,
				"attempt", attempt,
				"max_attempts", maxAttempts,
				"retry_in", delay,
				"err", err,
			)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return lastErr
}

// backoffDelay 指数退避：第 1 次重试等 1s，第 2 次等 2s，第 3 次等 4s …
// 上限 30s 避免重试链拉得过长。
func backoffDelay(attempt int) time.Duration {
	const maxDelay = 30 * time.Second
	delay := time.Duration(1<<uint(attempt-1)) * time.Second
	if delay > maxDelay || delay <= 0 {
		return maxDelay
	}
	return delay
}

func (d *Dispatcher) logResult(channelID uint, msg Message, sendErr error) {
	log := &storage.NotificationLog{
		ChannelID:         channelID,
		UpstreamChannelID: msg.ChannelID,
		Event:             msg.Event,
		Subject:           msg.Subject,
		Body:              msg.Body,
		Success:           sendErr == nil,
	}
	if sendErr != nil {
		log.ErrorMessage = sendErr.Error()
	}
	if err := d.repo.AppendLog(log); err != nil && d.log != nil {
		d.log.Warn("append notification log", "err", err)
	}
}
