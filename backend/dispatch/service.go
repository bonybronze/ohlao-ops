package dispatch

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
)

const (
	advisoryLockKey       int64 = 0x4f484c414f444953
	autoPausePrefix             = "ohlao-auto:"
	queueMetricMaxAge           = 2 * time.Minute
	maxHalfOpenProbes           = 2
	halfOpenProbeTimeout        = 8 * time.Second
	minRunPersistReserve        = 3 * time.Second
	halfOpenProbeCooldown       = 10 * time.Minute
)

// DBProvider supplies the shared Sub2API PostgreSQL pool without coupling the
// dispatch package to HTTP handlers.
type DBProvider func(context.Context) (*sql.DB, error)

// AccountProber probes an account on demand using a low-cost model request.
// Returning (false, "") indicates active probing is unavailable/unconfigured.
type AccountProber func(ctx context.Context, accountID int64) (ok bool, detail string)

type snapshotBundle struct {
	Accounts   []accountSnapshot
	Metrics    map[int64]Metrics
	GroupNames map[int64]string
	QueueDepth int64
	QueueGuard bool
	WeightedLB bool
}

type Service struct {
	cfg        config.AdaptiveDispatchConfig
	opsDB      *gorm.DB
	states     *storage.AdaptiveDispatchStates
	provider   DBProvider
	dispatcher *notify.Dispatcher
	writer     sub2api.Writer
	prober     AccountProber
	log        *slog.Logger

	// loadSnapshotFn lets unit tests inject deterministic snapshots without a
	// live PostgreSQL Sub2API database.
	loadSnapshotFn func(ctx context.Context, now time.Time) (*snapshotBundle, error)

	queueGuardActive bool
	queueDepth       int64
	runMu            sync.Mutex
	probeMu          sync.Mutex
	lastProbeAt      map[int64]time.Time
}

func NewService(cfg config.AdaptiveDispatchConfig, opsDB *gorm.DB, provider DBProvider, log *slog.Logger, dispatchers ...*notify.Dispatcher) *Service {
	var dispatcher *notify.Dispatcher
	if len(dispatchers) > 0 {
		dispatcher = dispatchers[0]
	}
	return &Service{
		cfg:         cfg.WithDefaults(),
		opsDB:       opsDB,
		states:      storage.NewAdaptiveDispatchStates(opsDB),
		provider:    provider,
		dispatcher:  dispatcher,
		log:         log,
		lastProbeAt: map[int64]time.Time{},
	}
}

// SetWriter overrides the Sub2API mutation writer used by automated dispatch.
func (s *Service) SetWriter(w sub2api.Writer) {
	if s != nil {
		s.writer = w
	}
}

// SetProber attaches the active model probe helper used to break half_open
// starvation deadlocks.
func (s *Service) SetProber(prober AccountProber) {
	if s != nil {
		s.prober = prober
	}
}

func (s *Service) Config() config.AdaptiveDispatchConfig {
	if s == nil {
		return config.AdaptiveDispatchConfig{}.WithDefaults()
	}
	return s.cfg
}

func (s *Service) getWriter() sub2api.Writer {
	if s != nil && s.writer != nil {
		return s.writer
	}
	outbox := func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error {
		return sub2api.EnqueueAccountChanged(ctx, tx, accountID, payload)
	}
	return sub2api.NewWriter(sub2api.WriterConfigFromEnv(s.provider, outbox))
}

func (s *Service) Run(ctx context.Context) error {
	if s == nil || !s.cfg.Enabled || (s.provider == nil && s.loadSnapshotFn == nil) {
		return nil
	}
	if !s.runMu.TryLock() {
		return nil
	}
	defer s.runMu.Unlock()

	started := time.Now()
	run := &storage.AdaptiveDispatchRun{
		ID:           1,
		LastRunAt:    &started,
		Mode:         s.cfg.Mode,
		WriteEnabled: adaptiveWritesEnabled(),
	}

	var conn *sql.Conn
	var bundle *snapshotBundle
	var err error
	if s.loadSnapshotFn != nil {
		bundle, err = s.loadSnapshotFn(ctx, started)
		if err != nil {
			return s.finishRun(ctx, run, started, err)
		}
	} else {
		db, dbErr := s.provider(ctx)
		if dbErr != nil {
			return s.finishRun(ctx, run, started, fmt.Errorf("open sub2api db: %w", dbErr))
		}
		conn, err = db.Conn(ctx)
		if err != nil {
			return s.finishRun(ctx, run, started, fmt.Errorf("get sub2api db connection: %w", err))
		}
		defer conn.Close()

		locked, lockErr := tryAdvisoryLock(ctx, conn)
		if lockErr != nil {
			return s.finishRun(ctx, run, started, fmt.Errorf("acquire adaptive dispatch lock: %w", lockErr))
		}
		if !locked {
			return nil
		}
		defer func() {
			_, _ = conn.ExecContext(context.Background(), "select pg_advisory_unlock($1)", advisoryLockKey)
		}()

		bundle, err = s.loadLiveSnapshot(ctx, conn, started)
		if err != nil {
			return s.finishRun(ctx, run, started, err)
		}
	}

	now := time.Now()
	s.queueDepth = bundle.QueueDepth
	s.queueGuardActive = bundle.QueueGuard
	accounts := bundle.Accounts
	run.Accounts = len(accounts)
	if bundle.Metrics == nil {
		bundle.Metrics = map[int64]Metrics{}
	}

	if s.cfg.BalanceGuardEnabled {
		s.applyLowBalanceSignals(ctx, accounts, bundle.Metrics)
	}
	applyNativeCooldownSignals(accounts, bundle.Metrics, now)
	applyOAuthQuotaSignals(accounts, bundle.Metrics, now)
	applyGroupContextSignals(accounts, bundle.Metrics, s.cfg, bundle.WeightedLB, now)
	applyChannelFailureAggregation(accounts, bundle.Metrics)

	previous, err := s.states.List(ctx)
	if err != nil {
		return s.finishRun(ctx, run, started, fmt.Errorf("load adaptive states: %w", err))
	}
	stateByID := make(map[int64]storage.AdaptiveDispatchState, len(previous))
	for _, row := range previous {
		stateByID[row.AccountID] = row
	}

	availableByGroup := availableGroups(accounts, now)
	decisions := make([]decision, 0, len(accounts))
	policy := NewPolicy(s.cfg)
	for _, account := range accounts {
		row := stateByID[account.ID]
		initializeState(&row, account)
		m := bundle.Metrics[account.ID]
		applyEWMAAndStickyGrace(row, &m, now)
		bundle.Metrics[account.ID] = m
		if isOperatorDisabled(account, row) {
			decisions = append(decisions, evaluateDisabledAccount(account, row, m))
			continue
		}
		item := evaluateAccount(policy, account, row, m, now)
		decisions = append(decisions, item)
	}

	enabledGroups := buildGroupIDSet(s.cfg.EnabledGroupIDs)
	if s.cfg.HalfOpenProbeEnabled && s.prober != nil && s.cfg.Mode != "observe" && adaptiveWritesEnabled() {
		s.probeHalfOpenAccounts(ctx, decisions, enabledGroups, now)
	}

	sort.SliceStable(decisions, func(i, j int) bool {
		if decisions[i].evaluation.State == StateOpen && decisions[j].evaluation.State != StateOpen {
			return true
		}
		if decisions[j].evaluation.State == StateOpen && decisions[i].evaluation.State != StateOpen {
			return false
		}
		if decisions[i].metrics.SourceErrorRate1m != decisions[j].metrics.SourceErrorRate1m {
			return decisions[i].metrics.SourceErrorRate1m > decisions[j].metrics.SourceErrorRate1m
		}
		return decisions[i].account.ID < decisions[j].account.ID
	})

	stateRows := make([]storage.AdaptiveDispatchState, 0, len(decisions))
	activeIDs := make([]int64, 0, len(decisions))
	for _, item := range decisions {
		activeIDs = append(activeIDs, item.account.ID)
		run.Decisions++
		row := item.row
		item.evaluation = confirmEvaluation(s.cfg, &row, item.evaluation, now)
		if item.evaluation.State != State(row.State) {
			transitioned := now
			row.LastTransitionAt = &transitioned
			row.State = string(item.evaluation.State)
		}
		row.RecommendedState = string(item.evaluation.State)
		copyMetrics(&row, item.metrics)
		row.LastReason = item.evaluation.Reason
		row.ActualPriority = item.account.Priority
		row.ActualAvailable = accountAvailable(item.account, now)

		if err := s.apply(ctx, item.account, &row, item.evaluation, item.metrics, availableByGroup, enabledGroups, bundle.GroupNames, now); err != nil {
			row.LastAction = "error"
			row.LastReason = err.Error()
			run.Blocked++
			if s.log != nil {
				s.log.Warn("adaptive dispatch action failed", "account_id", item.account.ID, "err", err)
			}
		} else if row.ActionApplied {
			run.Applied++
		} else if row.LastAction == "blocked" {
			run.Blocked++
		}
		if row.PlannedChanged {
			run.PlannedChanges++
		}
		stateRows = append(stateRows, row)
	}

	if err := s.states.SaveMany(ctx, stateRows); err != nil {
		return s.finishRun(ctx, run, started, fmt.Errorf("save adaptive states: %w", err))
	}
	if _, pruneErr := s.states.PruneInactiveStates(ctx, activeIDs); pruneErr != nil && s.log != nil {
		s.log.Warn("prune inactive adaptive states", "err", pruneErr)
	}
	s.dispatchKeyErrorRateAlerts(ctx, decisions, now)

	run.LastSuccessAt = &now
	run.LastResult = fmt.Sprintf("accounts=%d decisions=%d applied=%d blocked=%d planned_changes=%d", run.Accounts, run.Decisions, run.Applied, run.Blocked, run.PlannedChanges)
	return s.finishRun(ctx, run, started, nil)
}

func (s *Service) loadLiveSnapshot(ctx context.Context, conn *sql.Conn, now time.Time) (*snapshotBundle, error) {
	accounts, err := loadAccounts(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("load accounts: %w", err)
	}
	groupNames, err := loadGroupNames(ctx, conn)
	if err != nil {
		if s.log != nil {
			s.log.Warn("load adaptive group names", "err", err)
		}
		groupNames = map[int64]string{}
	}
	var queueDepth int64
	var queueGuard bool
	if s.cfg.QueueGuardEnabled {
		depth, sampledAt, ok, queueErr := loadLatestQueueDepth(ctx, conn)
		if queueErr != nil {
			if s.log != nil {
				s.log.Warn("load adaptive queue depth", "err", queueErr)
			}
		} else if ok && !sampledAt.Before(now.Add(-queueMetricMaxAge)) {
			queueDepth = depth
			queueGuard = depth >= s.cfg.QueueDepthThreshold
		}
	}
	econSignals, err := loadEconomicSignals(ctx, s.opsDB, accounts, now)
	if err != nil {
		if s.log != nil {
			s.log.Warn("load adaptive economic signals", "err", err)
		}
		econSignals = economicSignals{}
	}
	shortWindowSec := shortMetricWindowSeconds(s.cfg.Cron)
	metrics, err := loadMetrics(ctx, conn, accounts, s.cfg, econSignals, shortWindowSec)
	if err != nil {
		return nil, fmt.Errorf("load account metrics: %w", err)
	}
	weightedLB := loadOpenAIWeightedLBEnabled(ctx, conn)
	return &snapshotBundle{
		Accounts:   accounts,
		Metrics:    metrics,
		GroupNames: groupNames,
		QueueDepth: queueDepth,
		QueueGuard: queueGuard,
		WeightedLB: weightedLB,
	}, nil
}

func (s *Service) canProbeAccount(accountID int64, now time.Time) bool {
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	if s.lastProbeAt == nil {
		return true
	}
	last, ok := s.lastProbeAt[accountID]
	return !ok || now.Sub(last) >= halfOpenProbeCooldown
}

func (s *Service) recordAccountProbe(accountID int64, now time.Time) {
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	if s.lastProbeAt == nil {
		s.lastProbeAt = map[int64]time.Time{}
	}
	s.lastProbeAt[accountID] = now
}

func isModelNotSupportedError(detail string) bool {
	lower := strings.ToLower(detail)
	return strings.Contains(lower, "404") ||
		strings.Contains(lower, "model_not_found") ||
		strings.Contains(lower, "not supported") ||
		strings.Contains(lower, "not available")
}

func (s *Service) probeHalfOpenAccounts(ctx context.Context, decisions []decision, enabledGroups map[int64]struct{}, now time.Time) {
	probed := 0
	for i := range decisions {
		if probed >= maxHalfOpenProbes {
			break
		}
		item := &decisions[i]
		if item.evaluation.State != StateHalfOpen || item.metrics.Successes1m > 0 {
			continue
		}
		if item.account.Status != "active" || !item.account.Schedulable {
			continue
		}
		if len(enabledGroups) > 0 && !hasAnyGroup(item.account.GroupIDs, enabledGroups) {
			continue
		}
		if !s.canProbeAccount(item.account.ID, now) {
			continue
		}
		probeTimeout := halfOpenProbeTimeout
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
			remaining := time.Until(deadline)
			if remaining <= minRunPersistReserve {
				break
			}
			if budget := remaining - minRunPersistReserve; budget < probeTimeout {
				probeTimeout = budget
			}
		}
		probed++
		s.recordAccountProbe(item.account.ID, now)
		probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
		ok, detail := s.prober(probeCtx, item.account.ID)
		cancel()
		if ok {
			if item.metrics.Successes1m < s.cfg.ProbeSuccesses1m {
				item.metrics.Successes1m = s.cfg.ProbeSuccesses1m
			}
			item.row.ProbeSuccesses++
			item.evaluation = Evaluation{
				State:  StateObserve,
				Reason: "half_open 主动探活成功；进入观察期恢复",
			}
			continue
		}
		if strings.TrimSpace(detail) != "" {
			if isModelNotSupportedError(detail) {
				if s.log != nil {
					s.log.Warn("adaptive dispatch probe skipped model mismatch", "account_id", item.account.ID, "detail", detail)
				}
				continue
			}
			item.metrics.HardErrors1m++
			item.metrics.ConsecutiveHard++
			transitioned := now
			item.row.LastTransitionAt = &transitioned
			item.evaluation = Evaluation{
				State:  StateOpen,
				Reason: "half_open 主动探活失败：" + detail,
			}
		}
	}
}

func (s *Service) applyLowBalanceSignals(ctx context.Context, accounts []accountSnapshot, metrics map[int64]Metrics) {
	if s == nil || s.opsDB == nil || len(accounts) == 0 || metrics == nil {
		return
	}
	var channels []storage.Channel
	if err := s.opsDB.WithContext(ctx).
		Where("instance_id = ? AND archived_at IS NULL AND monitor_enabled = ? AND balance_threshold > 0 AND last_balance IS NOT NULL AND last_balance <= balance_threshold", "main", true).
		Find(&channels).Error; err != nil {
		if s.log != nil {
			s.log.Warn("load low-balance channels for adaptive guard", "err", err)
		}
		return
	}
	if len(channels) == 0 {
		return
	}
	byID := make(map[int64]storage.Channel, len(channels))
	byLowerName := make(map[string]storage.Channel, len(channels))
	for _, ch := range channels {
		byID[int64(ch.ID)] = ch
		if name := strings.ToLower(strings.TrimSpace(ch.Name)); name != "" {
			byLowerName[name] = ch
		}
	}
	for _, account := range accounts {
		var matched *storage.Channel
		if account.ChannelID > 0 {
			if ch, ok := byID[account.ChannelID]; ok {
				matched = &ch
			}
		}
		if matched == nil && account.Name != "" {
			lowerAcc := strings.ToLower(strings.TrimSpace(account.Name))
			for name, ch := range byLowerName {
				if lowerAcc == name || strings.HasPrefix(lowerAcc, name+"-") {
					copyCh := ch
					matched = &copyCh
					break
				}
			}
		}
		if matched == nil || matched.LastBalance == nil {
			continue
		}
		m := metrics[account.ID]
		m.LowBalance = true
		m.LowBalanceReason = fmt.Sprintf("上游渠道 %s 余额 %.2f ≤ 阈值 %.2f，提前平滑降权", matched.Name, *matched.LastBalance, matched.BalanceThreshold)
		metrics[account.ID] = m
	}
}

func (s *Service) dispatchKeyErrorRateAlerts(ctx context.Context, decisions []decision, now time.Time) {
	if s == nil || s.dispatcher == nil {
		return
	}
	policy := s.dispatcher.Policy()
	if policy.SchedulerKeyErrorRateThreshold <= 0 || policy.SchedulerKeyErrorMinRequests1m <= 0 {
		return
	}

	var triggered []decision
	byChannel := map[string][]decision{}
	for _, item := range decisions {
		if !accountAvailable(item.account, now) || item.metrics.Attempts1m < policy.SchedulerKeyErrorMinRequests1m || item.metrics.SourceErrorRate1m < policy.SchedulerKeyErrorRateThreshold {
			continue
		}
		triggered = append(triggered, item)
		if key := strings.TrimSpace(item.metrics.ChannelKey); key != "" {
			byChannel[key] = append(byChannel[key], item)
		}
	}

	sentChannels := map[string]bool{}
	for key, groupItems := range byChannel {
		if len(groupItems) < 2 {
			continue
		}
		sentChannels[key] = true
		var totalAttempts, totalSuccesses, totalHard, totalSoft, totalRL int64
		names := make([]string, 0, len(groupItems))
		for _, it := range groupItems {
			totalAttempts += it.metrics.Attempts1m
			totalSuccesses += it.metrics.Successes1m
			totalHard += it.metrics.HardErrors1m
			totalSoft += it.metrics.SoftErrors1m
			totalRL += it.metrics.RateLimitErrors1m
			names = append(names, fmt.Sprintf("%s(#%d %.1f%%)", it.account.Name, it.account.ID, it.metrics.SourceErrorRate1m*100))
		}
		aggErrRate := rate(totalHard+totalSoft, totalAttempts)
		cooldownID := channelAlertCooldownID(key)
		if err := s.dispatcher.Dispatch(ctx, notify.Message{
			Event:       storage.EventSchedulerKeyErrorRateHigh,
			CooldownKey: cooldownID,
			Subject:     fmt.Sprintf("上游渠道并发波动告警: %s（%d 个账号错误率超标）", key, len(groupItems)),
			Body: fmt.Sprintf(
				"渠道标识: %s\n并发超标账号数: %d\n受影响账号: %s\n汇总短窗请求: %d，成功: %d，汇总上游错率: %.1f%%\n硬错误: %d，软错误: %d，限流: %d",
				key,
				len(groupItems),
				strings.Join(names, ", "),
				totalAttempts,
				totalSuccesses,
				aggErrRate*100,
				totalHard,
				totalSoft,
				totalRL,
			),
		}); err != nil && s.log != nil {
			s.log.Warn("send channel aggregated error-rate alert", "channel_key", key, "err", err)
		}
	}

	for _, item := range triggered {
		if key := strings.TrimSpace(item.metrics.ChannelKey); key != "" && sentChannels[key] {
			continue
		}
		if err := s.dispatcher.Dispatch(ctx, notify.Message{
			Event:       storage.EventSchedulerKeyErrorRateHigh,
			CooldownKey: uint(item.account.ID),
			Subject:     fmt.Sprintf("调度 Key 错误率过高: %s", item.account.Name),
			Body: fmt.Sprintf(
				"账号: %s (#%d)\n平台: %s\n短窗请求: %d\n成功: %d\n上游错误率: %.1f%%\n硬错误: %d，软错误: %d，限流: %d\nTTFT P90: %dms",
				item.account.Name,
				item.account.ID,
				item.account.Platform,
				item.metrics.Attempts1m,
				item.metrics.Successes1m,
				item.metrics.SourceErrorRate1m*100,
				item.metrics.HardErrors1m,
				item.metrics.SoftErrors1m,
				item.metrics.RateLimitErrors1m,
				item.metrics.ShortTTFTP90Ms,
			),
		}); err != nil && s.log != nil {
			s.log.Warn("send scheduler key error-rate alert", "account_id", item.account.ID, "err", err)
		}
	}
}

func (s *Service) apply(
	ctx context.Context,
	account accountSnapshot,
	row *storage.AdaptiveDispatchState,
	evaluation Evaluation,
	metrics Metrics,
	availableByGroup map[int64]int,
	enabledGroups map[int64]struct{},
	groupNames map[int64]string,
	now time.Time,
) error {
	row.LastAction = "observe"
	row.ActionApplied = false

	plan := s.planAction(account, *row, evaluation, metrics, availableByGroup, now)
	recordPlannedState(row, account, plan, now)

	if isOperatorDisabled(account, *row) {
		row.LastAction = "inactive_skip"
		return nil
	}
	if metrics.NativeCooldownActive {
		row.LastAction = "native_cooldown"
		return nil
	}

	if s.cfg.Mode == "observe" || !adaptiveWritesEnabled() {
		return nil
	}
	if len(enabledGroups) > 0 && !hasAnyGroup(account.GroupIDs, enabledGroups) {
		row.LastAction = "gray_skip"
		return nil
	}

	targetPriority := plan.targetPriority
	if plan.blocked {
		row.LastAction = "blocked"
		row.LastReason = plan.blockedReason
		if plan.priorityChanged && plan.pauseBlocked {
			return s.applyAccountUpdate(ctx, account, row, targetPriority, true, false, false, plan.reason, groupNames, now)
		}
		return nil
	}
	if !plan.priorityChanged && !plan.pauseCandidate && !plan.recoveryCandidate {
		return nil
	}
	err := s.applyAccountUpdate(ctx, account, row, targetPriority, plan.priorityChanged, plan.pauseCandidate, plan.recoveryCandidate, plan.reason, groupNames, now)
	if err == nil && row.PauseApplied && plan.pauseCandidate {
		decrementAvailableGroups(account, availableByGroup)
	}
	return err
}

type actionPlan struct {
	targetPriority    int64
	priorityChanged   bool
	pauseCandidate    bool
	recoveryCandidate bool
	holdingPause      bool
	pauseBlocked      bool
	blocked           bool
	blockedReason     string
	proposedAvailable bool
	reason            string
}

func (s *Service) planAction(account accountSnapshot, row storage.AdaptiveDispatchState, evaluation Evaluation, metrics Metrics, availableByGroup map[int64]int, now time.Time) actionPlan {
	policy := NewPolicy(s.cfg)
	targetPriority := policy.PriorityForStateInGroup(row.BaselinePriority, evaluation.State, metrics)
	reason := evaluation.Reason
	if evaluation.State == StateHealthy {
		if objectivePriority, objectiveReason := policy.PriorityForObjective(row.BaselinePriority, evaluation.State, metrics); objectiveReason != "" {
			targetPriority = objectivePriority
			reason = objectiveReason
		}
	}
	plan := actionPlan{
		targetPriority:    targetPriority,
		priorityChanged:   s.cfg.AutoPriority && account.Priority != targetPriority,
		proposedAvailable: accountAvailable(account, now),
		reason:            reason,
	}
	effectiveMode := s.cfg.Mode
	if effectiveMode == "observe" {
		effectiveMode = "full"
	}
	pauseApplied := row.PauseApplied
	pauseOwned := strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix) || (!account.Schedulable && pauseApplied)
	if effectiveMode == "full" {
		plan.pauseCandidate = evaluation.State == StateOpen && s.cfg.AutoPause && !pauseApplied && (account.TempUntil == nil || !account.TempUntil.After(now))
	}
	shouldRecoverPause := evaluation.State != StateOpen || s.cfg.Mode != "full" || !s.cfg.AutoPause
	plan.recoveryCandidate = shouldRecoverPause && s.cfg.AutoRecover && pauseApplied && pauseOwned
	if isOperatorDisabled(account, row) {
		return actionPlan{
			targetPriority:    account.Priority,
			proposedAvailable: false,
			reason:            "账号未启用或已人工停调，跳过动态调权",
		}
	}
	if plan.pauseCandidate {
		if reason := PauseProtectionReasonWithMinimum(account.GroupIDs, availableByGroup, s.cfg.MinAvailablePerGroup); reason != "" {
			plan.pauseBlocked = true
			plan.blocked = true
			plan.blockedReason = "pause blocked: " + reason
			return plan
		}
		if s.queueGuardActive {
			plan.pauseBlocked = true
			plan.blocked = true
			plan.blockedReason = fmt.Sprintf("pause blocked: queue guard active (%d >= %d)", s.queueDepth, s.cfg.QueueDepthThreshold)
			return plan
		}
		plan.proposedAvailable = false
	}
	if plan.recoveryCandidate {
		plan.proposedAvailable = true
		plan.holdingPause = false
	}
	return plan
}

func recordPlannedState(row *storage.AdaptiveDispatchState, account accountSnapshot, plan actionPlan, now time.Time) {
	row.ActualPriority = account.Priority
	row.ActualAvailable = accountAvailable(account, now)
	row.PlannedPriority = account.Priority
	if plan.priorityChanged {
		row.PlannedPriority = plan.targetPriority
	}
	row.PlannedAvailable = plan.proposedAvailable
	row.PlannedAction = plannedActionLabel(plan)
	row.PlannedReason = plan.reason
	if plan.blocked && plan.blockedReason != "" {
		row.PlannedReason = strings.TrimSpace(plan.reason + "; " + plan.blockedReason)
	}
	row.PlannedBlocked = plan.blocked
	row.PlannedChanged = plan.priorityChanged || plan.pauseCandidate || plan.recoveryCandidate || row.ActualAvailable != plan.proposedAvailable
}

func plannedActionLabel(plan actionPlan) string {
	if plan.blocked {
		return "blocked"
	}
	switch {
	case plan.priorityChanged && plan.recoveryCandidate:
		return "priority_recover"
	case plan.priorityChanged && plan.pauseCandidate:
		return "priority_pause"
	case plan.priorityChanged && plan.holdingPause:
		return "priority_hold"
	case plan.priorityChanged:
		return "priority"
	case plan.pauseCandidate:
		return "pause"
	case plan.recoveryCandidate:
		return "recover"
	case plan.holdingPause:
		return "hold_pause"
	default:
		return "none"
	}
}

func accountAvailable(account accountSnapshot, now time.Time) bool {
	if account.Status != "active" || !account.Schedulable {
		return false
	}
	if account.AutoPauseOnExpired && account.ExpiresAt != nil && !now.Before(*account.ExpiresAt) {
		return false
	}
	if account.OverloadUntil != nil && account.OverloadUntil.After(now) {
		return false
	}
	if account.RateLimitResetAt != nil && account.RateLimitResetAt.After(now) {
		return false
	}
	if account.TempUntil != nil && account.TempUntil.After(now) {
		return false
	}
	return true
}

func decrementAvailableGroups(account accountSnapshot, availableByGroup map[int64]int) {
	for _, groupID := range account.GroupIDs {
		if availableByGroup[groupID] > 0 {
			availableByGroup[groupID]--
		}
	}
}

func (s *Service) applyAccountUpdate(
	ctx context.Context,
	account accountSnapshot,
	row *storage.AdaptiveDispatchState,
	targetPriority int64,
	priorityChanged bool,
	pauseCandidate bool,
	recoveryCandidate bool,
	reason string,
	groupNames map[int64]string,
	now time.Time,
) error {
	writer := s.getWriter()
	prevPriority := account.Priority
	priorityApplied := false
	pauseApplied := false
	pauseRecovered := false
	var pauseErr error

	if priorityChanged {
		if _, err := writer.SetAccountPriority(ctx, account.ID, targetPriority, reason); err != nil {
			return err
		}
		priorityApplied = true
		// Persist the priority transition immediately on row so a subsequent
		// SetAccountTempPause / ClearAccountAutoPause failure cannot lose the
		// original BaselinePriority on the next initializeState pass.
		row.AutoPriority = targetPriority
		row.PriorityApplied = targetPriority != row.BaselinePriority
		row.ActualPriority = targetPriority
	}

	if pauseCandidate {
		expires := now.Add(time.Duration(s.cfg.CooldownSeconds) * time.Second)
		pauseReason := autoPausePrefix + " state=" + row.RecommendedState
		if err := writer.SetAccountTempPause(ctx, account.ID, expires, pauseReason); err != nil {
			pauseErr = err
		} else {
			pauseApplied = true
		}
	} else if recoveryCandidate {
		cleared, err := writer.ClearAccountAutoPause(ctx, account.ID, autoPausePrefix)
		if err != nil {
			pauseErr = err
		} else {
			pauseRecovered = cleared
		}
	}

	if !priorityApplied && !pauseApplied && !pauseRecovered {
		return pauseErr
	}

	if pauseApplied {
		row.PauseApplied = true
	}
	if pauseRecovered {
		row.PauseApplied = false
	}
	row.ActionApplied = true
	row.LastActionAt = &now
	switch {
	case priorityApplied && pauseApplied:
		row.LastAction = "priority_pause"
	case priorityApplied && pauseRecovered:
		row.LastAction = "priority_recover"
	case priorityApplied:
		row.LastAction = "priority"
	case pauseApplied:
		row.LastAction = "pause"
	default:
		row.LastAction = "recover"
	}

	evTarget := prevPriority
	if priorityApplied {
		evTarget = targetPriority
	}
	if err := s.states.RecordEvent(ctx, &storage.AdaptiveDispatchEvent{
		AccountID:        account.ID,
		AccountName:      account.Name,
		GroupNames:       formatAccountGroupNames(account.GroupIDs, groupNames),
		Action:           row.LastAction,
		PreviousPriority: prevPriority,
		TargetPriority:   evTarget,
		Reason:           reason,
		Mode:             s.cfg.Mode,
		CreatedAt:        now,
	}); err != nil && s.log != nil {
		s.log.Warn("record adaptive dispatch event", "account_id", account.ID, "err", err)
	}
	return pauseErr
}

func (s *Service) finishRun(ctx context.Context, run *storage.AdaptiveDispatchRun, started time.Time, runErr error) error {
	now := time.Now()
	run.DurationMs = now.Sub(started).Milliseconds()
	run.UpdatedAt = now
	if runErr != nil {
		run.LastErrorAt = &now
		run.LastError = runErr.Error()
		if s.log != nil {
			s.log.Warn("adaptive dispatch run failed", "err", runErr)
		}
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.states.SaveRun(saveCtx, run); err != nil && runErr == nil {
		return fmt.Errorf("save adaptive dispatch heartbeat: %w", err)
	}
	return runErr
}
