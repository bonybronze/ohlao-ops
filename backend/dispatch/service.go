package dispatch

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/lib/pq"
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
		return enqueueOutbox(ctx, tx, accountID, payload)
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

type decision struct {
	account    accountSnapshot
	row        storage.AdaptiveDispatchState
	metrics    Metrics
	evaluation Evaluation
}

func evaluateDisabledAccount(account accountSnapshot, row storage.AdaptiveDispatchState, metrics Metrics) decision {
	row.State = string(StateHealthy)
	row.RecommendedState = string(StateHealthy)
	row.CandidateState = ""
	row.CandidateSince = nil
	row.ConsecutiveFailures = 0
	row.ProbeSuccesses = 0
	row.PriorityApplied = false
	row.AutoPriority = 0
	row.BaselinePriority = account.Priority
	row.HasBaselinePriority = true
	return decision{
		account:    account,
		row:        row,
		metrics:    metrics,
		evaluation: Evaluation{State: StateHealthy, Reason: "账号未启用或已人工停调，静默待命"},
	}
}

func isOperatorDisabled(account accountSnapshot, row storage.AdaptiveDispatchState) bool {
	if account.Status != "active" {
		return true
	}
	if !account.Schedulable {
		return !(row.PauseApplied || strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix))
	}
	return false
}

func evaluateAccount(policy Policy, account accountSnapshot, row storage.AdaptiveDispatchState, metrics Metrics, now time.Time) decision {
	result := policy.Evaluate(State(row.State), valueTime(row.LastTransitionAt), metrics, now)
	return decision{account: account, row: row, metrics: metrics, evaluation: result}
}

// confirmEvaluation prevents a transient sample from changing normal dispatch
// state. Hard-open protection remains immediate; all other state changes must
// persist for ConfirmationSeconds before the normal policy can act on them.
func confirmEvaluation(cfg config.AdaptiveDispatchConfig, row *storage.AdaptiveDispatchState, next Evaluation, now time.Time) Evaluation {
	if row == nil {
		return next
	}
	current := normalizeState(State(row.State))
	if next.State == current {
		row.CandidateState = ""
		row.CandidateSince = nil
		return next
	}
	if next.State == StateOpen || cfg.ConfirmationSeconds <= 0 {
		row.CandidateState = ""
		row.CandidateSince = nil
		return next
	}
	if row.CandidateState != string(next.State) || row.CandidateSince == nil {
		candidateAt := now
		row.CandidateState = string(next.State)
		row.CandidateSince = &candidateAt
		return Evaluation{State: current, Reason: fmt.Sprintf("candidate %s; confirming for %ds", next.State, cfg.ConfirmationSeconds)}
	}
	if now.Before(row.CandidateSince.Add(time.Duration(cfg.ConfirmationSeconds) * time.Second)) {
		remaining := int(row.CandidateSince.Add(time.Duration(cfg.ConfirmationSeconds) * time.Second).Sub(now).Round(time.Second).Seconds())
		return Evaluation{State: current, Reason: fmt.Sprintf("candidate %s; %ds remaining", next.State, maxInt(remaining, 0))}
	}
	row.CandidateState = ""
	row.CandidateSince = nil
	return next
}

func initializeState(row *storage.AdaptiveDispatchState, account accountSnapshot) {
	if row.AccountID == 0 {
		row.AccountID = account.ID
		row.State = string(StateHealthy)
		row.RecommendedState = string(StateHealthy)
	}
	row.AccountName = account.Name
	row.Platform = account.Platform
	if !row.HasBaselinePriority {
		row.BaselinePriority = account.Priority
		row.HasBaselinePriority = true
	}
	if row.PriorityApplied && account.Priority != row.AutoPriority {
		// An operator or another OPS job changed the value. Treat the new value
		// as the baseline instead of restoring over an external decision.
		row.BaselinePriority = account.Priority
		row.AutoPriority = 0
		row.PriorityApplied = false
	}
	if !row.PriorityApplied {
		row.BaselinePriority = account.Priority
	}
	if strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix) {
		row.PauseApplied = true
	}
}

func copyMetrics(row *storage.AdaptiveDispatchState, metrics Metrics) {
	row.Attempts1m = metrics.Attempts1m
	row.Successes1m = metrics.Successes1m
	row.HardErrors1m = metrics.HardErrors1m
	row.SoftErrors1m = metrics.SoftErrors1m
	row.RateLimitErrors1m = metrics.RateLimitErrors1m
	row.ModelErrors1m = metrics.ModelErrors1m
	row.SourceErrorRate1m = metrics.SourceErrorRate1m
	row.Attempts15m = metrics.Attempts15m
	row.Successes15m = metrics.Successes15m
	row.SourceErrors15m = metrics.SourceErrors15m
	row.SourceErrorRate15m = metrics.SourceErrorRate15m
	row.ShortTTFTP90Ms = metrics.ShortTTFTP90Ms
	row.LongTTFTP90Ms = metrics.LongTTFTP90Ms
	row.ConsecutiveFailures = metrics.ConsecutiveFailures
	row.ShortSlow = metrics.ShortSlow
	row.LongSlow = metrics.LongSlow
	row.ProfitKnown = metrics.ProfitKnown
	row.ProfitMargin1h = metrics.ProfitMargin1h
	row.ProfitPerRequest1h = metrics.ProfitPerRequest1h
	row.CostSource = metrics.CostSource
	row.DiscountRate = metrics.DiscountRate
	row.EWMAErrorRate = metrics.EWMAErrorRate
	row.EWMATTFTMs = metrics.EWMATTFTMs
	row.NativeCooldownUntil = metrics.NativeCooldownUntil
	row.NativeCooldownReason = metrics.NativeCooldownReason
	row.GroupTTFTBaselineMs = metrics.GroupTTFTBaselineMs
	row.QuotaRemainingPct = metrics.QuotaRemainingPct
	row.QuotaResetAt = metrics.QuotaResetAt
	row.ChannelKey = metrics.ChannelKey
	row.ChannelDegraded = metrics.ChannelDegraded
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

func tryAdvisoryLock(ctx context.Context, conn *sql.Conn) (bool, error) {
	var locked bool
	if err := conn.QueryRowContext(ctx, "select pg_try_advisory_lock($1)", advisoryLockKey).Scan(&locked); err != nil {
		return false, err
	}
	return locked, nil
}

func adaptiveWritesEnabled() bool {
	return !sub2api.IsSchedulerWriteDisabled()
}

type accountSnapshot struct {
	ID                 int64
	Name               string
	Platform           string
	BaseURL            string
	Status             string
	Schedulable        bool
	Priority           int64
	ChannelID          int64
	GroupIDs           []int64
	TempUntil          *time.Time
	TempReason         string
	RateLimitResetAt   *time.Time
	OverloadUntil      *time.Time
	ExpiresAt          *time.Time
	AutoPauseOnExpired bool
	SessionWindowEnd   *time.Time
	ExtraJSON          string
	ChannelKey         string
}

func loadAccounts(ctx context.Context, conn *sql.Conn) ([]accountSnapshot, error) {
	rows, err := conn.QueryContext(ctx, `
		select a.id, coalesce(a.name, ''), coalesce(a.platform, ''),
		       coalesce(a.credentials->>'base_url', ''),
		       coalesce(a.status, ''),
		       coalesce(a.schedulable, false), coalesce(a.priority, 0),
		       case
		         when coalesce(a.extra->'ohlao_upstream_binding'->>'channel_id', '') ~ '^[0-9]+$'
		         then (a.extra->'ohlao_upstream_binding'->>'channel_id')::bigint
		         else 0
		       end,
		       a.temp_unschedulable_until, coalesce(a.temp_unschedulable_reason, ''),
		       a.rate_limit_reset_at, a.overload_until, a.expires_at,
		       coalesce(a.auto_pause_on_expired, false), a.session_window_end,
		       coalesce(a.extra, '{}'::jsonb)::text,
		       coalesce(array_agg(ag.group_id order by ag.group_id) filter (where ag.group_id is not null), '{}')
		from accounts a
		left join account_groups ag on ag.account_id = a.id
		where a.deleted_at is null
		group by a.id
		order by a.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := []accountSnapshot{}
	for rows.Next() {
		var account accountSnapshot
		var groups pq.Int64Array
		if err := rows.Scan(
			&account.ID, &account.Name, &account.Platform, &account.BaseURL, &account.Status,
			&account.Schedulable, &account.Priority, &account.ChannelID,
			&account.TempUntil, &account.TempReason,
			&account.RateLimitResetAt, &account.OverloadUntil, &account.ExpiresAt,
			&account.AutoPauseOnExpired, &account.SessionWindowEnd, &account.ExtraJSON,
			&groups,
		); err != nil {
			return nil, err
		}
		account.GroupIDs = append([]int64(nil), groups...)
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func loadGroupNames(ctx context.Context, conn *sql.Conn) (map[int64]string, error) {
	rows, err := conn.QueryContext(ctx, `select id, coalesce(name, '') from groups where deleted_at is null`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

func loadLatestQueueDepth(ctx context.Context, conn *sql.Conn) (int64, time.Time, bool, error) {
	var sampledAt sql.NullTime
	var queueDepth sql.NullInt64
	err := conn.QueryRowContext(ctx, `
		select created_at, concurrency_queue_depth::bigint
		from ops_system_metrics
		order by created_at desc
		limit 1
	`).Scan(&sampledAt, &queueDepth)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, false, nil
	}
	if err != nil {
		return 0, time.Time{}, false, err
	}
	if !sampledAt.Valid || !queueDepth.Valid || queueDepth.Int64 < 0 {
		return 0, time.Time{}, false, nil
	}
	return queueDepth.Int64, sampledAt.Time, true, nil
}

type usageMetric struct {
	Successes1m    int64
	Successes15m   int64
	Successes1h    int64
	CostRows1h     int64
	Revenue1h      sql.NullFloat64
	UpstreamCost1h sql.NullFloat64
	P901m          sql.NullInt64
	P9015m         sql.NullInt64
	LastSuccess    sql.NullTime
}

type errorMetric struct {
	AccountID int64
	CreatedAt time.Time
	Class     ErrorClass
}

func loadMetrics(ctx context.Context, conn *sql.Conn, accounts []accountSnapshot, cfg config.AdaptiveDispatchConfig, econSignals economicSignals, shortWindowSec int) (map[int64]Metrics, error) {
	ids := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		ids = append(ids, account.ID)
	}
	result := make(map[int64]Metrics, len(accounts))
	if len(ids) == 0 {
		return result, nil
	}
	usage, err := loadUsageMetrics(ctx, conn, ids, shortWindowSec)
	if err != nil {
		return nil, err
	}
	errorLookbackSec := maxInt(900, shortWindowSec)
	errorsByAccount, err := loadErrorMetrics(ctx, conn, ids, errorLookbackSec)
	if err != nil {
		return nil, err
	}
	cutoffShort := time.Now().Add(-time.Duration(shortWindowSec) * time.Second)
	for _, account := range accounts {
		u := usage[account.ID]
		m := Metrics{
			Successes1m:     u.Successes1m,
			Successes15m:    u.Successes15m,
			Attempts1m:      u.Successes1m,
			Attempts15m:     u.Successes15m,
			ProfitSamples1h: u.Successes1h,
		}
		applyAccountEconomicSignal(&m, account.ID, u, econSignals)
		if u.P901m.Valid {
			m.ShortTTFTP90Ms = u.P901m.Int64
			m.ShortSlow = u.Successes1m >= cfg.ShortSlowMinRequests1m && u.P901m.Int64 >= cfg.ShortSlowTTFTP90Ms
		}
		if u.P9015m.Valid {
			m.LongTTFTP90Ms = u.P9015m.Int64
			m.LongSlow = u.Successes15m >= cfg.LongSlowMinRequests15m && u.P9015m.Int64 >= cfg.LongSlowTTFTP90Ms
		}
		lastSuccess := time.Time{}
		if u.LastSuccess.Valid {
			lastSuccess = u.LastSuccess.Time
		}
		for _, item := range errorsByAccount[account.ID] {
			if item.Class == ErrorModelOnly {
				if item.CreatedAt.After(cutoffShort) {
					m.ModelErrors1m++
				}
				continue
			}
			if item.Class == ErrorIgnored {
				continue
			}
			withinShort := item.CreatedAt.After(cutoffShort)
			switch item.Class {
			case ErrorSourceHard:
				m.Attempts15m++
				m.SourceErrors15m++
				if item.CreatedAt.After(lastSuccess) {
					m.ConsecutiveFailures++
					m.ConsecutiveHard++
				}
				if withinShort {
					m.HardErrors1m++
				}
			case ErrorSourceSoft:
				m.Attempts15m++
				m.SourceErrors15m++
				if item.CreatedAt.After(lastSuccess) {
					m.ConsecutiveFailures++
				}
				if withinShort {
					m.SoftErrors1m++
				}
			case ErrorRateLimit:
				m.Attempts15m++
				m.RateLimitErrors15m++
				if withinShort {
					m.RateLimitErrors1m++
				}
			}
		}
		m.SourceErrorRate1m = sourceErrorRate(m.Successes1m, m.HardErrors1m, m.SoftErrors1m, m.RateLimitErrors1m)
		m.SourceErrorRate15m = sourceErrorRate(m.Successes15m, m.SourceErrors15m, 0, m.RateLimitErrors15m)
		m.Attempts1m += m.HardErrors1m + m.SoftErrors1m + m.RateLimitErrors1m
		result[account.ID] = m
	}
	return result, nil
}

type ledgerCostSignal struct {
	CostRate     float64
	DiscountRate float64
}

type contractCostSignal struct {
	CostRate     float64
	DiscountRate float64
}

type economicSignals struct {
	AccountDiscounts map[int64]float64
	LedgerRates      map[int64]ledgerCostSignal
	ContractRates    map[int64]contractCostSignal
}

func effectiveDiscountRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 1
	}
	return v
}

func normalizeURLHostKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Host))
}

func applyAccountEconomicSignal(m *Metrics, accountID int64, u usageMetric, signals economicSignals) {
	discountRate := 1.0
	if d, ok := signals.AccountDiscounts[accountID]; ok && d > 0 {
		discountRate = d
	}
	m.DiscountRate = discountRate

	if sig, ok := signals.LedgerRates[accountID]; ok && u.Revenue1h.Valid && u.Successes1h > 0 && u.Revenue1h.Float64 > 0 {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - sig.CostRate
		m.ProfitPerRequest1h = u.Revenue1h.Float64 * m.ProfitMargin1h / float64(u.Successes1h)
		m.CostSource = "ledger_daily"
		m.DiscountRate = sig.DiscountRate
		return
	}
	if u.CostRows1h > 0 && u.Successes1h > 0 && u.Revenue1h.Valid && u.Revenue1h.Float64 > 0 && u.UpstreamCost1h.Valid && u.UpstreamCost1h.Float64 > 0 {
		discountedCost := u.UpstreamCost1h.Float64 * discountRate
		costRate := discountedCost / u.Revenue1h.Float64
		if !math.IsNaN(costRate) && !math.IsInf(costRate, 0) && costRate >= 0 {
			m.ProfitKnown = true
			m.ProfitMargin1h = 1 - costRate
			m.ProfitPerRequest1h = (u.Revenue1h.Float64 - discountedCost) / float64(u.Successes1h)
			m.CostSource = "realtime_1h"
			m.DiscountRate = discountRate
			return
		}
	}
	if contract, ok := signals.ContractRates[accountID]; ok {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - contract.CostRate
		m.ProfitPerRequest1h = 0
		m.CostSource = "contract_ratio"
		m.DiscountRate = contract.DiscountRate
		return
	}
	if sig, ok := signals.LedgerRates[accountID]; ok {
		m.ProfitKnown = true
		m.ProfitMargin1h = 1 - sig.CostRate
		m.ProfitPerRequest1h = 0
		m.CostSource = "ledger_daily"
		m.DiscountRate = sig.DiscountRate
	}
}

func loadEconomicSignals(ctx context.Context, opsDB *gorm.DB, accounts []accountSnapshot, at time.Time) (economicSignals, error) {
	signals := economicSignals{
		AccountDiscounts: map[int64]float64{},
		LedgerRates:      map[int64]ledgerCostSignal{},
		ContractRates:    map[int64]contractCostSignal{},
	}
	if opsDB == nil {
		return signals, nil
	}

	var channels []storage.Channel
	if err := opsDB.WithContext(ctx).Where("instance_id = ? AND archived_at IS NULL", "main").Find(&channels).Error; err != nil {
		return signals, err
	}
	discountByChannelID := make(map[uint]float64, len(channels))
	discountByHost := map[string]float64{}
	for _, ch := range channels {
		d := effectiveDiscountRate(ch.DiscountRate)
		discountByChannelID[ch.ID] = d
		if host := normalizeURLHostKey(ch.SiteURL); host != "" {
			discountByHost[host] = d
		}
		if strings.TrimSpace(ch.URLAliasesJSON) != "" {
			var aliases []string
			if json.Unmarshal([]byte(ch.URLAliasesJSON), &aliases) == nil {
				for _, alias := range aliases {
					if host := normalizeURLHostKey(alias); host != "" {
						discountByHost[host] = d
					}
				}
			}
		}
	}
	for _, account := range accounts {
		d := 1.0
		if account.ChannelID > 0 {
			if cd, ok := discountByChannelID[uint(account.ChannelID)]; ok {
				d = cd
			}
		} else if host := normalizeURLHostKey(account.BaseURL); host != "" {
			if hd, ok := discountByHost[host]; ok {
				d = hd
			}
		}
		signals.AccountDiscounts[account.ID] = d
	}

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	date := at.In(loc).Format("2006-01-02")
	freshAfter := at.Add(-4 * time.Hour)
	var ledgerRows []storage.OHLaoAdaptiveAccountCostDaily
	if err := opsDB.WithContext(ctx).
		Where("cost_date = ? AND customer_billed > 0 AND channel_balance_cost > 0 AND synced_at >= ?", date, freshAfter).
		Order("synced_at desc").
		Find(&ledgerRows).Error; err != nil {
		return signals, err
	}
	for _, row := range ledgerRows {
		if row.AccountID <= 0 {
			continue
		}
		if _, exists := signals.LedgerRates[row.AccountID]; exists {
			continue
		}
		discountRate := 1.0
		if row.ChannelID > 0 {
			if cd, ok := discountByChannelID[row.ChannelID]; ok {
				discountRate = cd
			}
		} else if ad, ok := signals.AccountDiscounts[row.AccountID]; ok {
			discountRate = ad
		}
		rawRate := row.ChannelBalanceCost / row.CustomerBilled
		costRate := rawRate * discountRate
		if math.IsNaN(costRate) || math.IsInf(costRate, 0) || costRate < 0 {
			continue
		}
		signals.LedgerRates[row.AccountID] = ledgerCostSignal{
			CostRate:     costRate,
			DiscountRate: discountRate,
		}
	}

	var cacheRow storage.OHLaoRateMonitorCache
	cacheErr := opsDB.WithContext(ctx).
		Where("range_key = ?", "today").
		Order("updated_at desc").
		First(&cacheRow).Error
	if errors.Is(cacheErr, gorm.ErrRecordNotFound) {
		cacheErr = opsDB.WithContext(ctx).
			Order("updated_at desc").
			First(&cacheRow).Error
	}
	if cacheErr == nil && strings.TrimSpace(cacheRow.PayloadJSON) != "" {
		var payload struct {
			Items []struct {
				AccountID              int64    `json:"account_id"`
				LocalRatio             float64  `json:"local_ratio"`
				UpstreamRatio          *float64 `json:"upstream_ratio"`
				EffectiveUpstreamRatio *float64 `json:"effective_upstream_ratio"`
				ChannelDiscountRate    float64  `json:"channel_discount_rate"`
			} `json:"items"`
		}
		if json.Unmarshal([]byte(cacheRow.PayloadJSON), &payload) == nil {
			for _, item := range payload.Items {
				if item.AccountID <= 0 || item.LocalRatio <= 0 {
					continue
				}
				discountRate := 1.0
				if item.ChannelDiscountRate > 0 && !math.IsNaN(item.ChannelDiscountRate) && !math.IsInf(item.ChannelDiscountRate, 0) {
					discountRate = item.ChannelDiscountRate
				} else if ad, ok := signals.AccountDiscounts[item.AccountID]; ok {
					discountRate = ad
				}
				effRatio := 0.0
				if item.EffectiveUpstreamRatio != nil && *item.EffectiveUpstreamRatio > 0 {
					effRatio = *item.EffectiveUpstreamRatio
				} else if item.UpstreamRatio != nil && *item.UpstreamRatio > 0 {
					effRatio = *item.UpstreamRatio * discountRate
				}
				if effRatio <= 0 {
					continue
				}
				costRate := effRatio / item.LocalRatio
				if math.IsNaN(costRate) || math.IsInf(costRate, 0) || costRate < 0 {
					continue
				}
				if existing, ok := signals.ContractRates[item.AccountID]; ok && existing.CostRate >= costRate {
					continue
				}
				signals.ContractRates[item.AccountID] = contractCostSignal{
					CostRate:     costRate,
					DiscountRate: discountRate,
				}
			}
		}
	}

	return signals, nil
}

const adaptiveUsageMetricsSQL = `
	select account_id,
	       count(*) filter (where created_at > now() - make_interval(secs => $2)),
	       count(*) filter (where created_at > now() - interval '15 minutes'),
	       count(*),
	       count(*) filter (where coalesce(account_stats_cost, total_cost) is not null),
	       sum(actual_cost)::double precision,
	       (sum(coalesce(account_stats_cost, total_cost) * coalesce(account_rate_multiplier, 1)) filter (where coalesce(account_stats_cost, total_cost) is not null))::double precision,
	       percentile_disc(0.9) within group (order by first_token_ms)
	         filter (where created_at > now() - make_interval(secs => $2) and first_token_ms is not null),
	       percentile_disc(0.9) within group (order by first_token_ms)
	         filter (where created_at > now() - interval '15 minutes' and first_token_ms is not null),
	       max(created_at)
	from usage_logs
	where account_id = any($1) and created_at > now() - interval '1 hour'
	group by account_id
`

func loadUsageMetrics(ctx context.Context, conn *sql.Conn, ids []int64, shortWindowSec int) (map[int64]usageMetric, error) {
	rows, err := conn.QueryContext(ctx, adaptiveUsageMetricsSQL, pq.Array(ids), shortWindowSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]usageMetric{}
	for rows.Next() {
		var id int64
		var metric usageMetric
		if err := rows.Scan(&id, &metric.Successes1m, &metric.Successes15m, &metric.Successes1h, &metric.CostRows1h, &metric.Revenue1h, &metric.UpstreamCost1h, &metric.P901m, &metric.P9015m, &metric.LastSuccess); err != nil {
			return nil, err
		}
		result[id] = metric
	}
	return result, rows.Err()
}

func loadErrorMetrics(ctx context.Context, conn *sql.Conn, ids []int64, lookbackSec int) (map[int64][]errorMetric, error) {
	rows, err := conn.QueryContext(ctx, `
		select account_id, created_at, status_code, upstream_status_code,
		       coalesce(error_owner, ''), coalesce(error_source, ''), coalesce(error_type, ''),
		       coalesce(provider_error_code, ''), coalesce(network_error_type, ''),
		       left(coalesce(error_message, upstream_error_message, upstream_error_detail, error_body, ''), 1000)
		from ops_error_logs
		where account_id = any($1) and created_at > now() - make_interval(secs => $2)
		order by account_id, created_at asc
	`, pq.Array(ids), lookbackSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64][]errorMetric{}
	for rows.Next() {
		var id int64
		var created time.Time
		var status, upstream sql.NullInt64
		var sample ErrorSample
		if err := rows.Scan(&id, &created, &status, &upstream, &sample.ErrorOwner, &sample.ErrorSource, &sample.ErrorType, &sample.ProviderErrorCode, &sample.NetworkErrorType, &sample.Message); err != nil {
			return nil, err
		}
		if status.Valid {
			sample.StatusCode = int(status.Int64)
		}
		if upstream.Valid {
			sample.UpstreamStatusCode = int(upstream.Int64)
		}
		result[id] = append(result[id], errorMetric{AccountID: id, CreatedAt: created, Class: ClassifyError(sample)})
	}
	return result, rows.Err()
}

// shortMetricWindowSeconds aligns the short metrics window with twice the
// scheduler period (clamped to [60, 600]) so faults are never missed between runs.
func shortMetricWindowSeconds(cronExpr string) int {
	intervalSec := cronIntervalSeconds(cronExpr)
	win := intervalSec * 2
	if win < 60 {
		return 60
	}
	if win > 600 {
		return 600
	}
	return win
}

func cronIntervalSeconds(expr string) int {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 6 {
		return 30
	}
	secField, minField, hourField := fields[0], fields[1], fields[2]
	if strings.HasPrefix(secField, "*/") {
		if n, err := strconv.Atoi(strings.TrimPrefix(secField, "*/")); err == nil && n > 0 {
			return n
		}
	}
	if strings.HasPrefix(minField, "*/") {
		if m, err := strconv.Atoi(strings.TrimPrefix(minField, "*/")); err == nil && m > 0 {
			return m * 60
		}
	}
	if strings.HasPrefix(hourField, "*/") {
		if h, err := strconv.Atoi(strings.TrimPrefix(hourField, "*/")); err == nil && h > 0 {
			return h * 3600
		}
	}
	return 30
}

func sourceErrorRate(successes, hard, soft, rateLimit int64) float64 {
	denominator := successes + hard + soft + rateLimit
	if denominator <= 0 {
		return 0
	}
	return float64(hard+soft) / float64(denominator)
}

func availableGroups(accounts []accountSnapshot, now time.Time) map[int64]int {
	result := map[int64]int{}
	for _, account := range accounts {
		if !accountAvailable(account, now) {
			continue
		}
		for _, groupID := range account.GroupIDs {
			result[groupID]++
		}
	}
	return result
}

func buildGroupIDSet(ids []int64) map[int64]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			set[id] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func hasAnyGroup(groupIDs []int64, target map[int64]struct{}) bool {
	if len(target) == 0 {
		return true
	}
	for _, id := range groupIDs {
		if _, ok := target[id]; ok {
			return true
		}
	}
	return false
}

func formatAccountGroupNames(groupIDs []int64, names map[int64]string) string {
	if len(groupIDs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(groupIDs))
	for _, id := range groupIDs {
		if label := strings.TrimSpace(names[id]); label != "" {
			parts = append(parts, label)
		} else {
			parts = append(parts, fmt.Sprintf("#%d", id))
		}
	}
	return strings.Join(parts, ", ")
}

func enqueueOutbox(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, accountID int64, payload any) error {
	var raw any
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = encoded
	}
	_, err := exec.ExecContext(ctx, `
		insert into scheduler_outbox (event_type, account_id, payload)
		values ('account_changed', $1, $2)
	`, accountID, raw)
	return err
}

func valueTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func loadOpenAIWeightedLBEnabled(ctx context.Context, conn *sql.Conn) bool {
	if conn == nil {
		return false
	}
	rows, err := conn.QueryContext(ctx, `
		select coalesce(value, '')
		from settings
		where key in ('openai_weighted_lb_enabled', 'weighted_load_balancing_enabled', 'gateway_weighted_lb_enabled')
	`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		trimmed := strings.ToLower(strings.TrimSpace(raw))
		if trimmed == "true" || trimmed == "1" || trimmed == "yes" || trimmed == "enabled" {
			return true
		}
	}
	return false
}

func applyNativeCooldownSignals(accounts []accountSnapshot, metrics map[int64]Metrics, now time.Time) {
	if metrics == nil {
		return
	}
	for _, account := range accounts {
		var until *time.Time
		var reason string
		pick := func(t *time.Time, r string) {
			if t == nil || t.IsZero() || !t.After(now) {
				return
			}
			if until == nil || t.After(*until) {
				cp := *t
				until = &cp
				reason = r
			}
		}
		pick(account.RateLimitResetAt, "rate_limit")
		pick(account.OverloadUntil, "overload")
		if !strings.HasPrefix(strings.TrimSpace(account.TempReason), autoPausePrefix) {
			pick(account.TempUntil, "temp_unschedulable")
		}
		if until == nil && account.AutoPauseOnExpired && account.ExpiresAt != nil && !account.ExpiresAt.IsZero() && !account.ExpiresAt.After(now) {
			cp := *account.ExpiresAt
			until = &cp
			reason = "expired"
		}
		if until == nil {
			continue
		}
		m := metrics[account.ID]
		m.NativeCooldownActive = true
		m.NativeCooldownUntil = until
		m.NativeCooldownReason = reason
		metrics[account.ID] = m
	}
}

// ExtractOAuthQuotaSignal parses Sub2API OAuth quota utilization hints stored in
// accounts.extra and computes the tightest remaining quota percentage.
func ExtractOAuthQuotaSignal(extraJSON string, sessionWindowEnd *time.Time, now time.Time) (*float64, *time.Time) {
	raw := strings.TrimSpace(extraJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return nil, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || len(payload) == 0 {
		return nil, nil
	}

	type candidate struct {
		remainingPct float64
		resetAt      *time.Time
	}
	candidates := make([]candidate, 0, 3)

	collect := func(usedKey, resetKey string) {
		usedRaw, ok := payload[usedKey]
		if !ok || usedRaw == nil {
			return
		}
		usedVal, ok := parseFloatAny(usedRaw)
		if !ok || math.IsNaN(usedVal) || math.IsInf(usedVal, 0) {
			return
		}
		// Normalize 0..1 fractions (e.g. grok_sched_utilization = 0.86) to 0..100%.
		if usedVal > 0 && usedVal <= 1 {
			usedVal *= 100
		}
		var resetAt *time.Time
		if resetKey != "" {
			if resetRaw, hasReset := payload[resetKey]; hasReset {
				resetAt = parseTimeAny(resetRaw)
			}
		}
		if resetAt == nil && sessionWindowEnd != nil && !sessionWindowEnd.IsZero() {
			cp := *sessionWindowEnd
			resetAt = &cp
		}
		if resetAt != nil && !resetAt.After(now) {
			return
		}
		rem := clampFloat(100-usedVal, 0, 100)
		candidates = append(candidates, candidate{remainingPct: rem, resetAt: resetAt})
	}

	collect("codex_5h_used_percent", "codex_5h_reset_at")
	collect("codex_7d_used_percent", "codex_7d_reset_at")
	collect("grok_sched_utilization", "grok_sched_reset_at")

	if len(candidates) == 0 {
		return nil, nil
	}
	best := candidates[0]
	for _, item := range candidates[1:] {
		if item.remainingPct < best.remainingPct {
			best = item
		}
	}
	rem := best.remainingPct
	return &rem, best.resetAt
}

func applyOAuthQuotaSignals(accounts []accountSnapshot, metrics map[int64]Metrics, now time.Time) {
	if metrics == nil {
		return
	}
	for _, account := range accounts {
		remPct, resetAt := ExtractOAuthQuotaSignal(account.ExtraJSON, account.SessionWindowEnd, now)
		if remPct == nil {
			continue
		}
		m := metrics[account.ID]
		m.QuotaRemainingPct = remPct
		m.QuotaResetAt = resetAt
		if *remPct < 15 {
			m.QuotaLow = true
		}
		if resetAt != nil && resetAt.After(now) && resetAt.Sub(now) <= 2*time.Hour && *remPct >= 35 {
			m.QuotaExpiringSoon = true
		}
		metrics[account.ID] = m
	}
}

func applyGroupContextSignals(accounts []accountSnapshot, metrics map[int64]Metrics, _ config.AdaptiveDispatchConfig, weightedLB bool, _ time.Time) {
	if metrics == nil {
		return
	}
	groupTTFTs := map[int64][]int64{}
	groupMinPri := map[int64]int64{}
	groupMaxPri := map[int64]int64{}

	for _, account := range accounts {
		m := metrics[account.ID]
		for _, gid := range account.GroupIDs {
			if m.LongTTFTP90Ms > 0 {
				groupTTFTs[gid] = append(groupTTFTs[gid], m.LongTTFTP90Ms)
			}
			if _, exists := groupMinPri[gid]; !exists || account.Priority < groupMinPri[gid] {
				groupMinPri[gid] = account.Priority
			}
			if _, exists := groupMaxPri[gid]; !exists || account.Priority > groupMaxPri[gid] {
				groupMaxPri[gid] = account.Priority
			}
		}
	}
	groupMedianTTFT := make(map[int64]int64, len(groupTTFTs))
	for gid, values := range groupTTFTs {
		groupMedianTTFT[gid] = medianInt64(values)
	}

	for _, account := range accounts {
		m := metrics[account.ID]
		m.GroupWeightedLB = weightedLB
		var minPri, maxPri int64
		var baselines []int64
		for i, gid := range account.GroupIDs {
			if med := groupMedianTTFT[gid]; med > 0 {
				baselines = append(baselines, med)
			}
			if gMin, ok := groupMinPri[gid]; ok && (i == 0 || gMin < minPri) {
				minPri = gMin
			}
			if gMax, ok := groupMaxPri[gid]; ok && (i == 0 || gMax > maxPri) {
				maxPri = gMax
			}
		}
		if len(baselines) > 0 {
			m.GroupTTFTBaselineMs = medianInt64(baselines)
		}
		m.GroupMinPriority = minPri
		m.GroupMaxPriority = maxPri
		metrics[account.ID] = m
	}
}

func applyChannelFailureAggregation(accounts []accountSnapshot, metrics map[int64]Metrics) {
	if metrics == nil {
		return
	}
	type channelAgg struct {
		accountIDs     []int64
		failingAccount int
	}
	byKey := map[string]*channelAgg{}
	for _, account := range accounts {
		key := resolveDispatchChannelKey(account)
		if key == "" {
			continue
		}
		m := metrics[account.ID]
		m.ChannelKey = key
		metrics[account.ID] = m

		agg, ok := byKey[key]
		if !ok {
			agg = &channelAgg{}
			byKey[key] = agg
		}
		agg.accountIDs = append(agg.accountIDs, account.ID)
		if m.HardErrors1m+m.SoftErrors1m >= 2 || (m.Attempts1m >= 3 && m.SourceErrorRate1m >= 0.2) {
			agg.failingAccount++
		}
	}

	for _, agg := range byKey {
		if agg.failingAccount < 2 {
			continue
		}
		for _, id := range agg.accountIDs {
			m := metrics[id]
			m.ChannelDegraded = true
			m.ChannelFailingAccounts = agg.failingAccount
			metrics[id] = m
		}
	}
}

func resolveDispatchChannelKey(account accountSnapshot) string {
	if strings.TrimSpace(account.ChannelKey) != "" {
		return strings.TrimSpace(account.ChannelKey)
	}
	if account.ChannelID > 0 {
		return fmt.Sprintf("channel:%d", account.ChannelID)
	}
	if raw := strings.TrimSpace(account.ExtraJSON); raw != "" && raw != "{}" {
		var payload map[string]any
		if json.Unmarshal([]byte(raw), &payload) == nil {
			if binding, ok := payload["ohlao_upstream_binding"].(map[string]any); ok {
				if name := strings.TrimSpace(fmt.Sprint(binding["channel_name"])); name != "" && name != "<nil>" {
					return "channel:" + name
				}
				if cid := strings.TrimSpace(fmt.Sprint(binding["channel_id"])); cid != "" && cid != "<nil>" && cid != "0" {
					return "channel:" + cid
				}
				if siteURL := strings.TrimSpace(fmt.Sprint(binding["site_url"])); siteURL != "" && siteURL != "<nil>" {
					if u, err := url.Parse(siteURL); err == nil && u.Host != "" {
						return "host:" + strings.ToLower(u.Host)
					}
				}
			}
		}
	}
	if rawURL := strings.TrimSpace(account.BaseURL); rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
			return "host:" + strings.ToLower(u.Host)
		}
	}
	return ""
}

func applyEWMAAndStickyGrace(row storage.AdaptiveDispatchState, metrics *Metrics, _ time.Time) {
	if metrics == nil {
		return
	}
	const alpha = 0.35
	if row.EWMAErrorRate <= 0 && row.Attempts1m == 0 && row.Attempts15m == 0 {
		metrics.EWMAErrorRate = metrics.SourceErrorRate1m
	} else {
		metrics.EWMAErrorRate = alpha*metrics.SourceErrorRate1m + (1-alpha)*row.EWMAErrorRate
	}

	currTTFT := float64(metrics.ShortTTFTP90Ms)
	if currTTFT <= 0 {
		currTTFT = float64(metrics.LongTTFTP90Ms)
	}
	if row.EWMATTFTMs <= 0 {
		metrics.EWMATTFTMs = currTTFT
	} else if currTTFT > 0 {
		metrics.EWMATTFTMs = alpha*currTTFT + (1-alpha)*row.EWMATTFTMs
	} else {
		metrics.EWMATTFTMs = row.EWMATTFTMs
	}

	// Accounts actively serving sticky-session traffic with zero hard failures receive
	// a 1.5x jitter tolerance margin so brief hiccups do not prematurely thrash sessions.
	if metrics.HardErrors1m == 0 && metrics.Successes1m >= 3 && metrics.Successes15m >= 10 {
		metrics.StickyGraceActive = true
	}
}

func channelAlertCooldownID(channelKey string) uint {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(channelKey)))
	return uint(0x80000000 | (h.Sum32() & 0x7fffffff))
}

func medianInt64(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]int64, len(values))
	copy(sorted, values)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

func parseFloatAny(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		trimmed := strings.TrimSuffix(strings.TrimSpace(v), "%")
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func parseTimeAny(raw any) *time.Time {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		if sec, err := strconv.ParseInt(trimmed, 10, 64); err == nil && sec > 0 {
			if sec > 1_000_000_000_000 {
				t := time.UnixMilli(sec)
				return &t
			}
			t := time.Unix(sec, 0)
			return &t
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, trimmed); err == nil {
				return &t
			}
		}
	case float64:
		if v > 0 {
			sec := int64(v)
			if sec > 1_000_000_000_000 {
				t := time.UnixMilli(sec)
				return &t
			}
			t := time.Unix(sec, 0)
			return &t
		}
	case int64:
		if v > 0 {
			t := time.Unix(v, 0)
			return &t
		}
	}
	return nil
}
