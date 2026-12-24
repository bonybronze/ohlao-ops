// Package monitor 周期性扫描渠道，采集余额 / 倍率并写入快照、变化日志和通知。
package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
)

// Service 监控扫描服务。
type Service struct {
	channels          *storage.Channels
	announcements     *storage.UpstreamAnnouncements
	rates             *storage.Rates
	monitorLogs       *storage.MonitorLogs
	channelSvc        *channel.Service
	dispatcher        *notify.Dispatcher
	log               *slog.Logger
	concurrency       atomic.Int32
	balanceScanMu     sync.Mutex
	rateScanMu        sync.Mutex
	channelLocks      sync.Map
	transientFailures sync.Map // map[string]int (key: "job:channelID")
}

func (s *Service) recordChannelFailure(job string, channelID uint, err error) bool {
	key := fmt.Sprintf("%s:%d", job, channelID)
	if !connector.IsTransientError(err) && !connector.IsRateLimitError(err) {
		s.transientFailures.Delete(key)
		return true
	}
	prev := 0
	if raw, ok := s.transientFailures.Load(key); ok {
		if n, ok := raw.(int); ok {
			prev = n
		}
	}
	next := prev + 1
	s.transientFailures.Store(key, next)
	// 单次瞬时网络抖动或 429 限流不立即标红发告警，连续 >=2 次失败再升级为真实异常。
	return next >= 2
}

func (s *Service) clearChannelFailure(job string, channelID uint) {
	s.transientFailures.Delete(fmt.Sprintf("%s:%d", job, channelID))
}

func NewService(
	channels *storage.Channels,
	announcements *storage.UpstreamAnnouncements,
	rates *storage.Rates,
	monitorLogs *storage.MonitorLogs,
	channelSvc *channel.Service,
	dispatcher *notify.Dispatcher,
	log *slog.Logger,
) *Service {
	return &Service{
		channels:      channels,
		announcements: announcements,
		rates:         rates,
		monitorLogs:   monitorLogs,
		channelSvc:    channelSvc,
		dispatcher:    dispatcher,
		log:           log,
	}
}

// ScanAllBalances 扫描所有启用监控的渠道余额。单个失败不影响其他。
func (s *Service) ScanAllBalances(ctx context.Context) {
	if !s.balanceScanMu.TryLock() {
		return
	}
	defer s.balanceScanMu.Unlock()
	list, err := s.channels.ListMonitorEnabled()
	if err != nil {
		s.log.Error("list channels", "err", err)
		return
	}
	s.scanChannels(ctx, list, func(c storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		if err := s.RefreshBalance(channelCtx, &c); err != nil {
			s.log.Warn("refresh balance failed", "channel", c.Name, "err", err)
			return
		}
		if err := s.CheckSubscriptionUsageAlerts(channelCtx, &c); err != nil {
			s.log.Warn("check subscription usage failed", "channel", c.Name, "err", err)
		}
		if connector.ChannelType(c.Type) == connector.TypeSub2API {
			date := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02")
			recCtx, recCancel := context.WithTimeout(ctx, 300*time.Second)
			defer recCancel()
			if err := s.captureDailyReconciliation(recCtx, &c, date); err != nil {
				s.log.Warn("capture open-day usage failed; retained pages will be retried", "channel", c.Name, "err", err)
			}
		}
	})
}

// CaptureDailyReconciliation collects one business day before it can be closed.
// Independent channels use the same configured worker pool as regular collection.
func (s *Service) CaptureDailyReconciliation(ctx context.Context, boundary time.Time) error {
	previousDate := boundary.In(time.FixedZone("Asia/Shanghai", 8*60*60)).AddDate(0, 0, -1).Format("2006-01-02")
	list, err := s.channels.ListMonitorEnabled()
	if err != nil {
		return err
	}
	var failures []error
	var mu sync.Mutex
	s.scanChannels(ctx, list, func(c storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 300*time.Second)
		defer cancel()
		current, err := s.channels.FindByID(c.ID)
		if err == nil && !current.MonitorEnabled {
			return
		}
		if err == nil {
			c = *current
			var balanceErr error
			if boundary.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02") == time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02") {
				balanceErr = s.RefreshBalance(channelCtx, &c)
			}
			err = errors.Join(balanceErr, s.captureDailyReconciliation(channelCtx, &c, previousDate))
		}
		if err != nil {
			mu.Lock()
			failures = append(failures, fmt.Errorf("%s: %w", c.Name, err))
			mu.Unlock()
		}
	})
	return errors.Join(append(failures, ctx.Err())...)
}

func (s *Service) captureDailyReconciliation(ctx context.Context, c *storage.Channel, previousDate string) error {
	channelType := connector.ChannelType(c.Type)
	if channelType != connector.TypeSub2API && channelType != connector.TypeNewAPI {
		return nil
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	start, err := time.ParseInLocation("2006-01-02", previousDate, loc)
	if err != nil {
		return fmt.Errorf("parse reconciliation date: %w", err)
	}
	end := start.AddDate(0, 0, 1)
	unlock, err := s.lockChannel(ctx, c.ID)
	if err != nil {
		return err
	}
	defer unlock()

	resolved, conn, session, prepareErr := channel.PrepareSession(ctx, s.channelSvc, c)
	if prepareErr != nil {
		return prepareErr
	}

	var upstreamErr error
	if ledgerGetter, ok := conn.(connector.RechargeLedgerGetter); ok && end.Format("2006-01-02") == time.Now().In(loc).Format("2006-01-02") {
		ledger, err := ledgerGetter.GetRechargeLedger(ctx, resolved, session)
		if err != nil {
			if !connector.IsUnsupportedError(err) {
				upstreamErr = fmt.Errorf("collect recharge ledger: %w", err)
			}
		} else if ledger != nil {
			if err := s.captureDailyRechargeEvidence(c, ledger, end.Format("2006-01-02")); err != nil {
				upstreamErr = err
			}
		}
	}

	if channelType == connector.TypeNewAPI {
		costGetter, ok := conn.(connector.CostRangeGetter)
		if !ok {
			return fmt.Errorf("connector does not support daily cost history")
		}
		result, err := costGetter.GetCostForRange(ctx, resolved, session, start, end)
		if err != nil {
			return err
		}
		if result == nil {
			return fmt.Errorf("empty daily cost history response")
		}
		existingDaily, dailyErr := s.rates.FindChannelCostDaily(c.ID, previousDate)
		if dailyErr != nil {
			return dailyErr
		}
		if existingDaily != nil && existingDaily.Cost >= 0.01 && result.Cost <= 0.0000001 {
			return errors.Join(upstreamErr, fmt.Errorf("上游返回零消费，与本地已记录日成本不一致（本地 %.6f），保留本地账目", existingDaily.Cost))
		}
		todayLabel := time.Now().In(loc).Format("2006-01-02")
		if previousDate < todayLabel && existingDaily != nil && existingDaily.Cost >= 1.0 && result.Cost > 0 && result.Cost < existingDaily.Cost*0.9 && existingDaily.Cost-result.Cost >= 1.0 {
			return errors.Join(upstreamErr, fmt.Errorf("上游返回成本（%.4f）显著低于本地已记录日成本（%.4f），疑似上游已清理历史日志，保留本地账目", result.Cost, existingDaily.Cost))
		}
		err = s.rates.UpsertChannelCostDaily(&storage.ChannelCostDaily{
			ChannelID: c.ID, CostDate: previousDate, Cost: result.Cost,
			Source: "newapi_history", SyncedAt: result.SampledAt,
		})
		return errors.Join(upstreamErr, err)
	}

	// Prefer the single-request authoritative upstream usage stats aggregate so
	// high-volume Sub2API sites with small max page sizes (e.g. 50 rows/page) do
	// not get hammered with hundreds of paginated requests and trip HTTP 429.
	var statsFallbackErr error
	if statsGetter, ok := conn.(connector.UsagePageStatsGetter); ok {
		stats, statsErr := statsGetter.GetUsagePageStatsForRange(ctx, resolved, session, start, end)
		if statsErr == nil && stats != nil {
			existing, capErr := s.rates.FindChannelUsageCapture(c.ID, previousDate)
			if capErr != nil {
				return capErr
			}
			if existing != nil && existing.Cost >= 0.01 && stats.Requests == 0 && stats.ActualCost <= 0.0000001 {
				return errors.Join(upstreamErr, fmt.Errorf("上游返回零消费，与本地已采明细不一致（本地 %d 条 / %.6f），保留本地账目", existing.RecordCount, existing.Cost))
			}
			existingDaily, dailyErr := s.rates.FindChannelCostDaily(c.ID, previousDate)
			if dailyErr != nil {
				return dailyErr
			}
			if existingDaily != nil && existingDaily.Cost >= 0.01 && stats.Requests == 0 && stats.ActualCost <= 0.0000001 {
				return errors.Join(upstreamErr, fmt.Errorf("上游返回零消费，与本地已记录日成本不一致（本地 %.6f），保留本地账目", existingDaily.Cost))
			}
			todayLabel := time.Now().In(loc).Format("2006-01-02")
			if previousDate < todayLabel && existingDaily != nil && existingDaily.Cost >= 1.0 && stats.Cost > 0 && stats.Cost < existingDaily.Cost*0.9 && existingDaily.Cost-stats.Cost >= 1.0 {
				return errors.Join(upstreamErr, fmt.Errorf("上游返回成本（%.4f）显著低于本地已记录日成本（%.4f），疑似上游已清理历史日志，保留本地账目", stats.Cost, existingDaily.Cost))
			}
			if err := s.rates.UpsertChannelCostDaily(&storage.ChannelCostDaily{
				ChannelID: c.ID, CostDate: previousDate, Cost: stats.Cost,
				Source: storage.ChannelCostSourceUpstreamUsageStats, SyncedAt: stats.SampledAt,
			}); err != nil {
				return err
			}
			return upstreamErr
		}
		if statsErr != nil {
			var statusErr *connector.HTTPStatusErr
			if errors.As(statsErr, &statusErr) && statusErr.StatusCode == http.StatusTooManyRequests {
				return errors.Join(upstreamErr, fmt.Errorf("collect usage page stats: %w", statsErr))
			}
			statsFallbackErr = fmt.Errorf("collect usage page stats: %w", statsErr)
		} else {
			statsFallbackErr = fmt.Errorf("empty usage page stats response")
		}
	}

	// Fall back to paginated usage capture only when the upstream does not expose
	// (or temporarily failed without 429 on) the aggregate usage stats endpoint.
	if collector, ok := conn.(connector.UsageRecordCollector); ok {
		collectCtx := ctx
		if existing, capErr := s.rates.FindChannelUsageCapture(c.ID, previousDate); capErr == nil && existing != nil && existing.RecordCount > 0 {
			collectCtx = connector.WithUsageRecordResumeOffset(ctx, existing.RecordCount)
		}
		err := collector.CollectUsageRecordsForRange(collectCtx, resolved, session, start, end, func(page []connector.UsageRecord) error {
			records := make([]storage.UsageRecordInput, 0, len(page))
			for _, record := range page {
				records = append(records, storage.UsageRecordInput{UpstreamUsageID: record.UpstreamID, RequestID: record.RequestID, Model: record.Model, APIKeyID: record.APIKeyID, OccurredAt: record.CreatedAt, ActualCost: record.ActualCost, Cost: record.Cost})
			}
			_, err := s.rates.CaptureChannelUsageRecords(c.ID, previousDate, records, time.Now())
			return err
		})
		if err == nil {
			return upstreamErr
		}
		upstreamErr = errors.Join(upstreamErr, statsFallbackErr, err)
	} else if statsFallbackErr != nil {
		upstreamErr = errors.Join(upstreamErr, statsFallbackErr)
	} else {
		upstreamErr = errors.Join(upstreamErr, fmt.Errorf("connector does not support usage stats or paged usage capture"))
	}

	cost, complete, err := s.rates.TodayCostDelta(c.ID, start, end)
	if err != nil {
		return err
	}
	if complete && cost > 0.0000001 {
		err := s.rates.UpsertChannelCostDaily(&storage.ChannelCostDaily{
			ChannelID: c.ID,
			CostDate:  previousDate,
			Cost:      cost,
			Source:    storage.ChannelCostSourceBalanceReconciled,
			SyncedAt:  time.Now(),
		})
		return errors.Join(upstreamErr, err)
	}

	_, err = s.rates.FinalizeChannelCostDaily(c.ID, previousDate, end.Format("2006-01-02"), time.Now())
	if err != nil {
		return err
	}
	return upstreamErr
}

func (s *Service) captureDailyRechargeEvidence(c *storage.Channel, ledger *connector.RechargeLedgerResult, boundaryDate string) error {
	if ledger == nil {
		return nil
	}
	sampledAt := ledger.SampledAt
	if sampledAt.IsZero() {
		sampledAt = time.Now()
	}
	if err := s.rates.UpsertChannelRechargeTotal(c.ID, ledger.CompletedOrders, ledger.TotalCompletedAmount, sampledAt); err != nil {
		return err
	}
	var balance *float64
	var consumed *float64
	if c.LastBalance != nil {
		value := *c.LastBalance
		balance = &value
		used := math.Max(ledger.TotalCompletedAmount-value, 0)
		consumed = &used
		if _, err := s.rates.CaptureChannelReconciliationSnapshot(&storage.ChannelReconciliationSnapshot{
			ChannelID: c.ID, BoundaryDate: boundaryDate, Balance: value,
			TotalCompletedRecharge: ledger.TotalCompletedAmount, SampledAt: sampledAt,
		}); err != nil {
			return err
		}
	}
	_, err := s.rates.RecordChannelRechargeSnapshot(&storage.ChannelRechargeSnapshot{
		ChannelID: c.ID, ChannelName: c.Name, TotalAmount: ledger.TotalCompletedAmount,
		Balance: balance, ConsumedTotal: consumed, CompletedOrders: ledger.CompletedOrders,
		ObservedItems: ledger.ObservedItems, Source: ledger.Source, Complete: ledger.Complete,
		SampledAt: sampledAt,
	})
	return err
}

// ScanAllRates 扫描所有启用监控的渠道倍率。
func (s *Service) ScanAllRates(ctx context.Context) {
	if !s.rateScanMu.TryLock() {
		return
	}
	defer s.rateScanMu.Unlock()
	list, err := s.channels.ListMonitorEnabled()
	if err != nil {
		s.log.Error("list channels", "err", err)
		return
	}
	s.scanChannels(ctx, list, func(c storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		if err := s.RefreshRates(channelCtx, &c); err != nil {
			s.log.Warn("refresh rates failed", "channel", c.Name, "err", err)
		}
	})
}

func withBoundedChannelTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, 90*time.Second)
}

// RefreshBalance 单个渠道余额刷新，可被 API 手动触发。
func (s *Service) RefreshBalance(ctx context.Context, c *storage.Channel) error {
	ctx, cancel := withBoundedChannelTimeout(ctx)
	defer cancel()
	release, err := s.lockChannel(ctx, c.ID)
	if err != nil {
		return err
	}
	defer release()
	resolved, conn, session, err := channel.PrepareSession(ctx, s.channelSvc, c)
	if err != nil {
		_ = s.channels.SetLastError(c.ID, err.Error())
		s.notifyError(ctx, c, storage.EventLoginFailed, "登录失败", err)
		return err
	}

	progress.Start(ctx, progress.StageBalance, "拉取余额…")
	started := time.Now()
	// Reuse the balance CheckAuth just fetched during PrepareSession when
	// available; querying again would duplicate the request and could fail
	// on rate limiting despite the first success (issue #49).
	res := session.TakeVerifiedBalance()
	if res == nil {
		res, err = conn.GetBalance(ctx, resolved, session)
	}
	finished := time.Now()
	if err != nil && c.Type == storage.ChannelTypeAPICompat && connector.IsUnsupportedError(err) {
		// 通用协议渠道未配置自定义余额接口时，余额采集按无操作跳过，不制造伪 0 余额或告警噪音。
		s.clearChannelFailure("balance", c.ID)
		return nil
	}
	_ = s.monitorLogs.Append(&storage.MonitorLog{
		ChannelID:    c.ID,
		Job:          storage.MonitorJobBalance,
		Success:      err == nil,
		ErrorMessage: errString(err),
		StartedAt:    started,
		FinishedAt:   finished,
	})
	if err != nil {
		progress.Fail(ctx, progress.StageBalance, err.Error())
		if s.recordChannelFailure("balance", c.ID, err) {
			_ = s.channels.SetLastError(c.ID, err.Error())
			s.notifyError(ctx, c, storage.EventMonitorFailed, "余额采集失败", err)
		} else if s.log != nil {
			s.log.Info("balance transient failure debounced (1st occurrence)", "channel", c.Name, "err", err)
		}
		return err
	}
	s.clearChannelFailure("balance", c.ID)

	sampledAt := res.SampledAt
	if sampledAt.IsZero() {
		sampledAt = time.Now()
	}
	if err := s.rates.AppendBalance(&storage.BalanceSnapshot{
		ChannelID: c.ID,
		Balance:   res.Balance,
		SampledAt: sampledAt,
	}); err != nil {
		err = fmt.Errorf("append balance snapshot: %w", err)
		_ = s.channels.SetLastError(c.ID, err.Error())
		progress.Fail(ctx, progress.StageBalance, err.Error())
		return err
	}
	if err := s.channels.UpdateBalance(c.ID, res.Balance, &sampledAt, ""); err != nil {
		_ = s.channels.SetLastError(c.ID, err.Error())
		return err
	}
	c.LastError = ""
	detailJSON := ""
	if res.Detail != nil {
		if encoded, err := json.Marshal(res.Detail); err == nil {
			detailJSON = string(encoded)
		}
	}
	if detailJSON != c.LastBalanceDetail {
		_ = s.channels.UpdateBalanceDetail(c.ID, detailJSON)
		c.LastBalanceDetail = detailJSON
	}
	if res.TotalRecharged != nil && *res.TotalRecharged >= 0 && !math.IsNaN(*res.TotalRecharged) && !math.IsInf(*res.TotalRecharged, 0) {
		bal := res.Balance
		used := math.Max(*res.TotalRecharged-bal, 0)
		_ = s.rates.UpsertChannelRechargeTotal(c.ID, 0, *res.TotalRecharged, sampledAt)
		_, _ = s.rates.RecordChannelRechargeSnapshot(&storage.ChannelRechargeSnapshot{
			ChannelID:     c.ID,
			ChannelName:   c.Name,
			TotalAmount:   *res.TotalRecharged,
			Balance:       &bal,
			ConsumedTotal: &used,
			ObservedItems: 1,
			Source:        "user_profile_total",
			Complete:      true,
			SampledAt:     sampledAt,
		})
	}
	progress.OK(ctx, progress.StageBalance, fmt.Sprintf("当前余额 %.4f", res.Balance),
		map[string]any{"balance": res.Balance})

	progress.Start(ctx, progress.StageCost, "拉取消费…")
	costRes, err := conn.GetCosts(ctx, resolved, session)
	if err != nil {
		if errors.Is(err, connector.ErrUnsupported) {
			if err := s.channels.SetLastError(c.ID, ""); err != nil {
				return err
			}
			progress.OK(ctx, progress.StageCost, "上游未提供消费明细，已跳过")
			s.handleBalanceAlertState(ctx, c, res.Balance)
			s.checkBalanceBurnRate(ctx, c, res.Balance, sampledAt)
			return nil
		}
		_ = s.channels.SetLastError(c.ID, err.Error())
		progress.Fail(ctx, progress.StageCost, err.Error())
		s.notifyError(ctx, c, storage.EventMonitorFailed, "消费采集失败", err)
		return err
	}
	totalCost := costRes.TotalCost
	if costRes.PreserveTotalCost {
		if c.TotalCost != nil {
			totalCost = *c.TotalCost
		}
		costRes.TotalCost = totalCost
	}
	if err := s.rates.AppendCost(&storage.CostSnapshot{
		ChannelID: c.ID,
		TodayCost: costRes.TodayCost,
		TotalCost: &totalCost,
		SampledAt: sampledAt,
	}); err != nil {
		err = fmt.Errorf("append cost snapshot: %w", err)
		_ = s.channels.SetLastError(c.ID, err.Error())
		progress.Fail(ctx, progress.StageCost, err.Error())
		return err
	}
	if err := s.channels.UpdateCosts(c.ID, costRes.TodayCost, costRes.TotalCost); err != nil {
		_ = s.channels.SetLastError(c.ID, err.Error())
		progress.Fail(ctx, progress.StageCost, err.Error())
		return err
	}
	if err := s.channels.SetLastError(c.ID, ""); err != nil {
		return err
	}
	progress.OK(ctx, progress.StageCost, fmt.Sprintf("今日 %0.4f / 累计 %0.4f", costRes.TodayCost, costRes.TotalCost),
		map[string]any{"today_cost": costRes.TodayCost, "total_cost": costRes.TotalCost})

	s.handleBalanceAlertState(ctx, c, res.Balance)
	s.checkBalanceBurnRate(ctx, c, res.Balance, sampledAt)
	return nil
}

// balanceAlertStateFor 把余额映射到 ok / low / exhausted 三态。
func balanceAlertStateFor(c *storage.Channel, balance float64) string {
	if balance <= 0 {
		return "exhausted"
	}
	if c != nil && c.BalanceThreshold > 0 && balance < c.BalanceThreshold {
		return "low"
	}
	return "ok"
}

// handleBalanceAlertState 仅在低余额状态迁移时通知，避免持续低余额每小时重复报警。
func balanceTransitionNeedsNotify(previous, next string) bool {
	if previous == "" {
		previous = "ok"
	}
	if previous == next {
		return false
	}
	switch next {
	case "exhausted":
		return true
	case "low":
		return previous != "exhausted"
	case "ok":
		return previous == "low" || previous == "exhausted"
	}
	return false
}

func (s *Service) handleBalanceAlertState(ctx context.Context, c *storage.Channel, balance float64) {
	if s == nil || s.dispatcher == nil || c == nil {
		return
	}
	policy := s.dispatcher.Policy()
	if !policy.BalanceLowEnabled {
		return
	}
	next := balanceAlertStateFor(c, balance)
	recorded := strings.TrimSpace(c.BalanceAlertState)
	previous := recorded
	if previous == "" {
		// 升级前没有状态字段时按 ok 处理（部署后会用一次性回填校准现有渠道）。
		previous = "ok"
	}
	if previous == next {
		if recorded == "" {
			_ = s.channels.UpdateBalanceAlertState(c.ID, next)
			c.BalanceAlertState = next
		}
		return
	}
	if balanceTransitionNeedsNotify(previous, next) {
		var msg notify.Message
		if next == "ok" {
			msg = balanceRecoveredMessage(c, balance)
		} else if m, ok := balanceRiskMessage(c, balance); ok {
			msg = m
		} else {
			msg = notify.Message{Event: storage.EventBalanceLow, ChannelID: c.ID, Subject: fmt.Sprintf("%s 余额不足", c.Name), Body: fmt.Sprintf("渠道：%s\n当前余额：%.4f", c.Name, balance)}
		}
		sent, err := s.dispatcher.DispatchWithStats(ctx, msg)
		if err != nil {
			if s.log != nil {
				s.log.Warn("dispatch balance alert failed", "channel", c.Name, "err", err, "state", next)
			}
			return
		}
		if sent <= 0 {
			// 静默时段/端口未订阅/冷却命中：不落状态，下一轮会重试。
			return
		}
	}
	if err := s.channels.UpdateBalanceAlertState(c.ID, next); err != nil {
		if s.log != nil {
			s.log.Warn("update balance alert state", "channel", c.Name, "err", err)
		}
		return
	}
	c.BalanceAlertState = next
}

func balanceRecoveredMessage(c *storage.Channel, balance float64) notify.Message {
	msg := notify.Message{
		Event:     storage.EventBalanceLow,
		ChannelID: c.ID,
		Subject:   fmt.Sprintf("%s 余额已恢复", c.Name),
		Body:      fmt.Sprintf("渠道：%s\n当前余额：%.4f\n提醒阈值：%.4f", c.Name, balance, c.BalanceThreshold),
	}
	return msg
}

func balanceRiskMessage(c *storage.Channel, balance float64) (notify.Message, bool) {
	if c == nil {
		return notify.Message{}, false
	}
	msg := notify.Message{
		Event:     storage.EventBalanceLow,
		ChannelID: c.ID,
	}
	if balance <= 0 {
		msg.Subject = fmt.Sprintf("%s 可用余额已耗尽", c.Name)
		msg.Body = fmt.Sprintf("渠道：%s\n当前余额：%.4f", c.Name, balance)
		return msg, true
	}
	if c.BalanceThreshold <= 0 || balance >= c.BalanceThreshold {
		return notify.Message{}, false
	}
	msg.Subject = fmt.Sprintf("%s 余额不足", c.Name)
	msg.Body = fmt.Sprintf("渠道：%s\n当前余额：%.4f\n提醒阈值：%.4f", c.Name, balance, c.BalanceThreshold)
	return msg, true
}

func (s *Service) checkBalanceBurnRate(ctx context.Context, c *storage.Channel, balance float64, sampledAt time.Time) {
	if s == nil || s.dispatcher == nil || c == nil {
		return
	}
	policy := s.dispatcher.Policy()
	if !policy.BalanceBurnRateEnabled || policy.BalanceBurnRateWindow <= 0 || policy.BalanceBurnRateMinDrop <= 0 {
		return
	}
	history, err := s.rates.BalanceHistory(c.ID, 200)
	if err != nil {
		s.log.Warn("load balance history for burn-rate alert", "channel", c.Name, "err", err)
		return
	}
	cutoff := sampledAt.Add(-policy.BalanceBurnRateWindow)
	var previous *storage.BalanceSnapshot
	for i := range history {
		item := history[i]
		if !item.SampledAt.After(cutoff) {
			previous = &item
			break
		}
	}
	if previous == nil || !sampledAt.After(previous.SampledAt) {
		return
	}
	drop := previous.Balance - balance
	if drop < policy.BalanceBurnRateMinDrop {
		return
	}
	hours := sampledAt.Sub(previous.SampledAt).Hours()
	if hours <= 0 {
		return
	}
	burnPerHour := drop / hours
	if burnPerHour <= 0 {
		return
	}
	estimatedHours := balance / burnPerHour
	if policy.BalanceBurnRateMaxDuration > 0 && estimatedHours > policy.BalanceBurnRateMaxDuration.Hours() {
		return
	}
	_ = s.dispatcher.Dispatch(ctx, notify.Message{
		Event:     storage.EventBalanceBurnRateHigh,
		ChannelID: c.ID,
		Subject:   fmt.Sprintf("%s 余额下降过快", c.Name),
		Body: fmt.Sprintf(
			"渠道: %s\n余额: %.4f -> %.4f\n下降: %.4f，耗时 %s\n预计消耗: %.4f/小时\n预计可用: %.1f 小时",
			c.Name,
			previous.Balance,
			balance,
			drop,
			sampledAt.Sub(previous.SampledAt).Round(time.Minute),
			burnPerHour,
			estimatedHours,
		),
	})
}

// RefreshRates 单个渠道倍率刷新，可被 API 手动触发。
func (s *Service) RefreshRates(ctx context.Context, c *storage.Channel) error {
	ctx, cancel := withBoundedChannelTimeout(ctx)
	defer cancel()
	release, err := s.lockChannel(ctx, c.ID)
	if err != nil {
		return err
	}
	defer release()
	resolved, conn, session, err := channel.PrepareSession(ctx, s.channelSvc, c)
	if err != nil {
		s.notifyError(ctx, c, storage.EventLoginFailed, "登录失败", err)
		return err
	}

	progress.Start(ctx, progress.StageRates, "拉取分组倍率…")
	started := time.Now()
	rateCollection, err := conn.GetRates(ctx, resolved, session)
	finished := time.Now()
	if err != nil {
		_ = s.monitorLogs.Append(&storage.MonitorLog{
			ChannelID:    c.ID,
			Job:          storage.MonitorJobRates,
			Success:      false,
			ErrorMessage: errString(err),
			StartedAt:    started,
			FinishedAt:   finished,
		})
		progress.Fail(ctx, progress.StageRates, err.Error())
		if s.recordChannelFailure("rates", c.ID, err) {
			s.notifyError(ctx, c, storage.EventMonitorFailed, "倍率采集失败", err)
		} else if s.log != nil {
			s.log.Info("rates transient failure debounced (1st occurrence)", "channel", c.Name, "err", err)
		}
		return err
	}
	s.clearChannelFailure("rates", c.ID)
	results := rateCollection.Items

	now := time.Now()
	existing, err := s.rates.ListByChannel(c.ID)
	if err != nil {
		return err
	}
	if !rateCollection.Complete && len(results) == 0 && len(existing) > 0 {
		err = errors.New("上游倍率列表为空，保留已有快照并自动重试")
		finished = time.Now()
		_ = s.monitorLogs.Append(&storage.MonitorLog{
			ChannelID:    c.ID,
			Job:          storage.MonitorJobRates,
			Success:      false,
			ErrorMessage: errString(err),
			StartedAt:    started,
			FinishedAt:   finished,
		})
		progress.Fail(ctx, progress.StageRates, err.Error())
		s.notifyError(ctx, c, storage.EventMonitorFailed, "倍率列表为空，已保留旧快照", err)
		return err
	}
	batch, changes, structure, err := planRateSync(c.ID, existing, rateCollection, now)
	if err == nil {
		err = s.rates.SyncChannelRates(c.ID, batch)
	}
	_ = s.monitorLogs.Append(&storage.MonitorLog{
		ChannelID: c.ID, Job: storage.MonitorJobRates, Success: err == nil,
		StartedAt: started, FinishedAt: time.Now(), ErrorMessage: errString(err),
	})
	if err != nil {
		progress.Fail(ctx, progress.StageRates, err.Error())
		return err
	}
	if s.dispatcher != nil && len(changes) > 0 {
		_ = s.dispatcher.DispatchRateBatch(ctx, c, changes)
	}
	if s.dispatcher != nil && len(structure.Added)+len(structure.Removed) > 0 {
		_ = s.dispatcher.DispatchRateStructureBatch(ctx, c, structure)
	}
	if err := s.syncAnnouncements(ctx, c, resolved, conn, session); err != nil && !connector.IsUnsupportedError(err) {
		s.log.Warn("sync announcements failed", "channel", c.Name, "err", err)
	}
	progress.OK(ctx, progress.StageRates, fmt.Sprintf("拉到 %d 个分组", len(results)),
		map[string]any{"count": len(results), "complete": rateCollection.Complete, "renamed": len(structure.Renamed)})
	return nil
}

func planRateSync(channelID uint, existing []storage.RateSnapshot, rateCollection connector.RateCollection, now time.Time) (storage.RateSyncBatch, []notify.RateChange, notify.RateStructureChange, error) {
	results := rateCollection.Items
	isFirstSync := len(existing) == 0
	existingByName := make(map[string]storage.RateSnapshot, len(existing))
	existingByGroupID := make(map[int64]storage.RateSnapshot, len(existing))
	for _, snapshot := range existing {
		existingByName[snapshot.ModelName] = snapshot
		if snapshot.UpstreamGroupID > 0 {
			existingByGroupID[snapshot.UpstreamGroupID] = snapshot
		}
	}

	// Repeated rows are harmless. Ambiguous identities must never evict a live group.
	deduped := make([]connector.RateResult, 0, len(results))
	posByModel := make(map[string]int, len(results))
	namesByID := make(map[int64]string, len(results))
	stableList := rateCollection.Complete && results != nil
	for _, r := range results {
		if strings.TrimSpace(r.ModelName) == "" {
			return storage.RateSyncBatch{}, nil, notify.RateStructureChange{}, errors.New("上游分组名称为空")
		}
		if r.GroupID <= 0 {
			stableList = false
		} else {
			if name, found := namesByID[r.GroupID]; found && name != r.ModelName {
				return storage.RateSyncBatch{}, nil, notify.RateStructureChange{}, fmt.Errorf("上游分组 ID %d 重复", r.GroupID)
			}
			namesByID[r.GroupID] = r.ModelName
		}
		if idx, ok := posByModel[r.ModelName]; ok {
			if deduped[idx].GroupID != r.GroupID {
				return storage.RateSyncBatch{}, nil, notify.RateStructureChange{}, fmt.Errorf("上游分组名称重复: %s", r.ModelName)
			}
			deduped[idx] = r
			continue
		}
		posByModel[r.ModelName] = len(deduped)
		deduped = append(deduped, r)
	}

	matchedSnapshotIDs := make(map[uint]struct{}, len(deduped))
	changes := make([]notify.RateChange, 0)
	added := make([]notify.RateChange, 0)
	renamed := make([]notify.RateRename, 0)
	batch := storage.RateSyncBatch{
		SyncedAt:         now,
		CompleteGroupIDs: stableList,
	}

	for _, r := range deduped {
		prev, ok := existingByGroupID[r.GroupID]
		named, byName := existingByName[r.ModelName]
		if byName && named.UpstreamGroupID > 0 && named.UpstreamGroupID != r.GroupID && !stableList {
			continue
		}
		if !ok && byName && named.UpstreamGroupID == 0 {
			prev, ok = named, true
		}
		if !ok {
			batch.CreateSnapshots = append(batch.CreateSnapshots, storage.RateSnapshot{
				ChannelID:       channelID,
				UpstreamGroupID: r.GroupID,
				ModelName:       r.ModelName,
				Description:     r.Description,
				Ratio:           r.Ratio,
				CompletionRatio: r.CompletionRatio,
				FirstSeenAt:     now,
				LastSeenAt:      now,
			})
			if !isFirstSync {
				added = append(added, notify.RateChange{
					GroupID:   r.GroupID,
					GroupName: r.ModelName,
					NewRatio:  r.Ratio,
					NewComp:   r.CompletionRatio,
					ChangedAt: now,
				})
			}
			continue
		}
		if prev.ID > 0 {
			matchedSnapshotIDs[prev.ID] = struct{}{}
		}
		if prev.UpstreamGroupID > 0 && r.GroupID == prev.UpstreamGroupID && prev.ModelName != r.ModelName {
			batch.Renames = append(batch.Renames, storage.RateRename{ID: prev.ID, GroupID: r.GroupID, OldName: prev.ModelName, NewName: r.ModelName})
			renamed = append(renamed, notify.RateRename{
				OldGroupName: prev.ModelName,
				NewGroupName: r.ModelName,
				GroupID:      r.GroupID,
				Ratio:        r.Ratio,
			})
		}

		ratioChanged := prev.Ratio != r.Ratio || prev.CompletionRatio != r.CompletionRatio
		snapshotChanged := prev.ModelName != r.ModelName ||
			prev.UpstreamGroupID != r.GroupID ||
			prev.Description != r.Description || ratioChanged
		if !snapshotChanged {
			batch.TouchModelNames = append(batch.TouchModelNames, r.ModelName)
			continue
		}
		batch.UpdateSnapshots = append(batch.UpdateSnapshots, storage.RateSnapshot{
			ID:              prev.ID,
			ChannelID:       channelID,
			UpstreamGroupID: r.GroupID,
			ModelName:       r.ModelName,
			Description:     r.Description,
			Ratio:           r.Ratio,
			CompletionRatio: r.CompletionRatio,
			LastSeenAt:      now,
		})
		if ratioChanged {
			oldRatio := prev.Ratio
			oldComp := prev.CompletionRatio
			batch.Changes = append(batch.Changes, storage.RateChangeLog{
				ChannelID:          channelID,
				ModelName:          r.ModelName,
				OldRatio:           &oldRatio,
				NewRatio:           r.Ratio,
				OldCompletionRatio: &oldComp,
				NewCompletionRatio: r.CompletionRatio,
				ChangedAt:          now,
			})
			changes = append(changes, notify.RateChange{
				GroupID:   r.GroupID,
				GroupName: r.ModelName,
				OldRatio:  oldRatio,
				NewRatio:  r.Ratio,
				OldComp:   oldComp,
				NewComp:   r.CompletionRatio,
				ChangedAt: now,
			})
		}
	}

	removed := make([]notify.RateChange, 0)
	legacyUnmatched := false
	for _, snapshot := range existing {
		if _, ok := matchedSnapshotIDs[snapshot.ID]; ok {
			continue
		}
		if !rateCollection.Complete || (snapshot.UpstreamGroupID > 0 && !stableList) {
			continue
		}
		batch.DeleteModels = append(batch.DeleteModels, snapshot.ModelName)
		if snapshot.UpstreamGroupID == 0 {
			legacyUnmatched = true
			continue
		}
		removed = append(removed, notify.RateChange{
			GroupID:   snapshot.UpstreamGroupID,
			Removed:   true,
			GroupName: snapshot.ModelName,
			OldRatio:  snapshot.Ratio,
			OldComp:   snapshot.CompletionRatio,
			ChangedAt: now,
		})
	}
	if legacyUnmatched {
		// Existing name-only rows cannot be safely paired with IDs on the first scan.
		// Reconcile them silently to avoid reporting a rename as one deletion plus one addition.
		added = nil
	}

	return batch, changes, notify.RateStructureChange{Added: added, Removed: removed, Renamed: renamed}, nil
}

func (s *Service) CheckSubscriptionUsageAlerts(ctx context.Context, c *storage.Channel) error {
	if c == nil || !c.MonitorEnabled || !c.SubscriptionEnabled || c.Type != storage.ChannelTypeSub2API {
		return nil
	}
	release, err := s.lockChannel(ctx, c.ID)
	if err != nil {
		return err
	}
	defer release()
	if s.dispatcher == nil {
		return nil
	}
	policy := s.dispatcher.Policy()
	if (!policy.ActiveGroupBalanceRiskEnabled || policy.ActiveGroupRemainingThresholdPct <= 0) &&
		policy.SubscriptionDailyRemainingThresholdPct <= 0 &&
		policy.SubscriptionWeeklyRemainingThresholdPct <= 0 &&
		policy.SubscriptionMonthlyRemainingThresholdPct <= 0 &&
		policy.SubscriptionExpiryThreshold <= 0 {
		return nil
	}
	info, err := s.channelSvc.GetSubscriptionUsage(ctx, c.ID)
	if err != nil {
		progress.Fail(ctx, progress.StageSubscription, err.Error())
		s.notifyError(ctx, c, storage.EventMonitorFailed, "订阅用量采集失败", err)
		return err
	}
	s.dispatchSubscriptionWindowAlert(ctx, c, storage.EventSubscriptionDailyLow, "每日", policy.SubscriptionDailyRemainingThresholdPct, info.Items, func(item connector.SubscriptionUsage) *connector.SubscriptionUsageWindow {
		return item.Daily
	})
	s.dispatchSubscriptionWindowAlert(ctx, c, storage.EventSubscriptionWeeklyLow, "每周", policy.SubscriptionWeeklyRemainingThresholdPct, info.Items, func(item connector.SubscriptionUsage) *connector.SubscriptionUsageWindow {
		return item.Weekly
	})
	s.dispatchSubscriptionWindowAlert(ctx, c, storage.EventSubscriptionMonthlyLow, "每月", policy.SubscriptionMonthlyRemainingThresholdPct, info.Items, func(item connector.SubscriptionUsage) *connector.SubscriptionUsageWindow {
		return item.Monthly
	})
	s.dispatchSubscriptionExpiryAlert(ctx, c, policy.SubscriptionExpiryThreshold, info.Items)
	s.dispatchActiveGroupBalanceRisk(ctx, c, policy.ActiveGroupRemainingThresholdPct, info.Items)
	progress.OK(ctx, progress.StageSubscription, fmt.Sprintf("检查订阅用量 %d 项", len(info.Items)),
		map[string]any{"count": len(info.Items)})
	return nil
}

func (s *Service) dispatchActiveGroupBalanceRisk(ctx context.Context, c *storage.Channel, threshold float64, items []connector.SubscriptionUsage) {
	if s.dispatcher == nil || !s.dispatcher.Policy().ActiveGroupBalanceRiskEnabled || threshold <= 0 {
		return
	}
	lines := make([]string, 0)
	exhausted := false
	for _, item := range items {
		if !strings.EqualFold(strings.TrimSpace(item.Status), "active") {
			continue
		}
		for _, window := range []struct {
			label string
			data  *connector.SubscriptionUsageWindow
		}{
			{label: "daily", data: item.Daily},
			{label: "weekly", data: item.Weekly},
			{label: "monthly", data: item.Monthly},
		} {
			if window.data == nil || window.data.LimitUSD <= 0 || window.data.RemainingPercent > threshold {
				continue
			}
			if window.data.RemainingUSD <= 0 || window.data.RemainingPercent <= 0 {
				exhausted = true
			}
			lines = append(lines, fmt.Sprintf(
				"- %s / %s：剩余 $%.4f（%.1f%%）",
				subscriptionGroupName(item),
				subscriptionWindowLabel(window.label),
				window.data.RemainingUSD,
				window.data.RemainingPercent,
			))
		}
	}
	if len(lines) == 0 {
		return
	}
	subject := fmt.Sprintf("%s 在用订阅额度不足", c.Name)
	if exhausted {
		subject = fmt.Sprintf("%s 在用订阅额度已耗尽", c.Name)
	}
	_ = s.dispatcher.Dispatch(ctx, notify.Message{
		Event:     storage.EventActiveGroupBalanceRisk,
		ChannelID: c.ID,
		Subject:   subject,
		Body: fmt.Sprintf(
			"渠道：%s\n提醒阈值：剩余 %.1f%%\n%s",
			c.Name,
			threshold,
			strings.Join(lines, "\n"),
		),
	})
}

func subscriptionWindowLabel(label string) string {
	switch label {
	case "daily":
		return "每日额度"
	case "weekly":
		return "每周额度"
	case "monthly":
		return "每月额度"
	default:
		return label
	}
}

func (s *Service) dispatchSubscriptionWindowAlert(ctx context.Context, c *storage.Channel, event storage.NotificationEvent, label string, threshold float64, items []connector.SubscriptionUsage, pick func(connector.SubscriptionUsage) *connector.SubscriptionUsageWindow) {
	if s.dispatcher == nil || threshold <= 0 {
		return
	}
	lines := make([]string, 0)
	for _, item := range items {
		w := pick(item)
		if w == nil || w.LimitUSD <= 0 || w.RemainingPercent > threshold {
			continue
		}
		reset := "—"
		if w.ResetsAt != nil && !w.ResetsAt.IsZero() {
			reset = w.ResetsAt.Format("01-02 15:04")
		}
		lines = append(lines, fmt.Sprintf("· %s：已用 $%.4f / $%.4f，剩余 $%.4f（%.1f%%），重置 %s",
			subscriptionGroupName(item), w.UsedUSD, w.LimitUSD, w.RemainingUSD, w.RemainingPercent, reset))
	}
	if len(lines) == 0 {
		return
	}
	body := fmt.Sprintf("渠道：%s\n维度：%s\n阈值：剩余 %.1f%%\n%s", c.Name, label, threshold, strings.Join(lines, "\n"))
	_ = s.dispatcher.Dispatch(ctx, notify.Message{
		Event:     event,
		ChannelID: c.ID,
		Subject:   fmt.Sprintf("%s 订阅%s剩余额度不足", c.Name, label),
		Body:      body,
	})
}

func (s *Service) dispatchSubscriptionExpiryAlert(ctx context.Context, c *storage.Channel, threshold time.Duration, items []connector.SubscriptionUsage) {
	if s.dispatcher == nil || threshold <= 0 {
		return
	}
	now := time.Now()
	lines := make([]string, 0)
	for _, item := range items {
		if item.ExpiresAt == nil || item.ExpiresAt.IsZero() {
			continue
		}
		remaining := item.ExpiresAt.Sub(now)
		if remaining > threshold {
			continue
		}
		lines = append(lines, fmt.Sprintf("· %s：到期 %s，剩余 %s",
			subscriptionGroupName(item), item.ExpiresAt.Format("2006-01-02 15:04"), formatDurationHours(remaining)))
	}
	if len(lines) == 0 {
		return
	}
	body := fmt.Sprintf("渠道：%s\n类型：订阅即将到期\n阈值：剩余 %.0f 小时\n%s", c.Name, threshold.Hours(), strings.Join(lines, "\n"))
	_ = s.dispatcher.Dispatch(ctx, notify.Message{
		Event:     storage.EventSubscriptionExpiring,
		ChannelID: c.ID,
		Subject:   fmt.Sprintf("%s 订阅即将到期", c.Name),
		Body:      body,
	})
}

func subscriptionGroupName(item connector.SubscriptionUsage) string {
	if strings.TrimSpace(item.GroupName) != "" {
		return strings.TrimSpace(item.GroupName)
	}
	if item.GroupID > 0 {
		return fmt.Sprintf("分组 %d", item.GroupID)
	}
	return fmt.Sprintf("订阅 %d", item.ID)
}

func formatDurationHours(d time.Duration) string {
	if d <= 0 {
		return "已到期"
	}
	hours := d.Hours()
	if hours < 1 {
		return fmt.Sprintf("%.0f 分钟", d.Minutes())
	}
	return fmt.Sprintf("%.1f 小时", hours)
}

func (s *Service) notifyError(ctx context.Context, c *storage.Channel, event storage.NotificationEvent, subject string, err error) {
	if s.dispatcher == nil {
		return
	}
	_ = s.dispatcher.Dispatch(ctx, notify.Message{
		Event:     event,
		ChannelID: c.ID,
		Subject:   fmt.Sprintf("%s %s", c.Name, subject),
		Body:      err.Error(),
	})
}

func (s *Service) syncAnnouncements(ctx context.Context, c *storage.Channel, resolved *connector.Channel, conn connector.Connector, session *connector.AuthSession) error {
	if s.announcements == nil {
		return nil
	}
	if c.IgnoreAnnouncements {
		return nil
	}
	items, err := conn.GetAnnouncements(ctx, resolved, session)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	records := make([]storage.UpstreamAnnouncement, 0, len(items))
	for _, item := range items {
		records = append(records, storage.UpstreamAnnouncement{
			ChannelID:       c.ID,
			SourceKey:       item.SourceKey,
			Title:           item.Title,
			Content:         item.Content,
			Type:            item.Type,
			Link:            item.Link,
			PublishedAt:     item.PublishedAt,
			SourceUpdatedAt: item.SourceUpdatedAt,
		})
	}
	existingCount, err := s.announcements.CountByChannel(c.ID)
	if err != nil {
		return err
	}
	newRecords, err := s.announcements.Sync(c.ID, records)
	if err != nil {
		return err
	}
	if existingCount == 0 {
		return nil
	}
	if s.dispatcher == nil {
		return nil
	}
	for i := range newRecords {
		rec := newRecords[i]
		_ = s.dispatcher.Dispatch(ctx, notify.Message{
			Event:     storage.EventAnnouncement,
			ChannelID: c.ID,
			Subject:   announcementSubject(c, rec),
			Body:      announcementBody(c, rec),
			Extra: map[string]any{
				"announcement_id": rec.ID,
				"source_key":      rec.SourceKey,
				"title":           rec.Title,
				"type":            rec.Type,
				"link":            rec.Link,
			},
		})
	}
	return nil
}

func announcementSubject(c *storage.Channel, a storage.UpstreamAnnouncement) string {
	title := strings.TrimSpace(a.Title)
	if title == "" {
		title = strings.TrimSpace(a.Content)
	}
	if title == "" {
		title = "上游公告"
	}
	if len([]rune(title)) > 40 {
		title = string([]rune(title)[:40])
	}
	return fmt.Sprintf("%s 公告 · %s", c.Name, title)
}

func announcementBody(c *storage.Channel, a storage.UpstreamAnnouncement) string {
	var b strings.Builder
	if a.Content != "" {
		b.WriteString(a.Content)
	}
	if a.Link != "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("来源：")
		b.WriteString(a.Link)
	}
	if a.PublishedAt != nil {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("发布时间：")
		b.WriteString(a.PublishedAt.Format("2006-01-02 15:04"))
	}
	return b.String()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
