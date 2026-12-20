package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ohlaoRateGuardReasonPrefix   = "pause from OPS rate guard:"
	ohlaoLegacyRateGuardReason   = "pause from OHLao Ops rate guard:"
	ohlaoLegacyRateMonitorReason = "pause from OHLao Ops rate monitor:"
	ohlaoRateGuardMarginEpsilon  = 0.0001
	ohlaoRateGuardInversionLimit = 0.01
	ohlaoRateGuardSource         = "ohlao-ops-rate-guard"
	ohlaoRateGuardActionPause    = "pause"
	ohlaoRateGuardActionRecover  = "recover"
	ohlaoRateGuardActionNone     = ""
)

// ohlaoRateGuardGroupState is scoped to one Sub2API account-group relation.
// A rate inversion in one group must not take the same key out of its other
// healthy groups.
type ohlaoRateGuardGroupState struct {
	AccountID            int64
	AccountName          string
	AccountStatus        string
	GuardPaused          bool
	GroupID              int64
	GroupName            string
	Observed             []ohlaoRateMonitorItem
	Inverted             []ohlaoRateMonitorItem
	Unknown              int
	RecoveryNetMarginPct float64
	SellerDiscountPct    float64
}

type ohlaoRateGuardGroupKey struct {
	AccountID int64
	GroupID   int64
}

type ohlaoRateGuardTransition struct {
	Action      string
	AccountID   int64
	AccountName string
	Item        ohlaoRateMonitorItem
}

// RunOHLaoRateMarginGuard reconciles Sub2API account-group assignments with
// the per-key upstream multiplier observed by the rate monitor. It only
// removes the affected group assignment, and restores only assignments that
// were previously removed by this guard.
func RunOHLaoRateMarginGuard(ctx context.Context, d *Deps) (runErr error) {
	started := time.Now()
	var scanStatus *ohlaoRateGuardStatus
	defer func() {
		if d == nil || d.DB == nil {
			return
		}
		if scanStatus != nil {
			scanStatus.DurationMS = time.Since(started).Milliseconds()
		}
		statusCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := recordOHLaoRateGuardStatus(statusCtx, d.DB, scanStatus, runErr, time.Now()); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("persist rate guard progress: %w", err))
		}
	}()
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		return errors.New("rate margin guard dependencies are not configured")
	}

	if err := ensureOHLaoRateGuardLocalStorage(d.DB); err != nil {
		return err
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return err
	}
	autopilotPolicy := loadOHLaoAutopilotPolicy(ctx, d.DB)
	rgEnabled := rateGuardWriteEnabled(autopilotPolicy)
	writeDisabled := sub2api.IsSchedulerWriteDisabled() || !rgEnabled
	exemptAccounts, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	if err != nil {
		return err
	}
	var accounts []ohlaoAccountKeyBaseline
	if writeDisabled {
		accounts, err = loadOHLaoAccountKeyBaselines(ctx, db)
	} else {
		accounts, err = loadOHLaoRateGuardAccountKeyBaselines(ctx, db, d.DB)
	}
	if err != nil {
		return err
	}
	markOHLaoRateGuardExemptions(accounts, exemptAccounts)
	monitored, err := d.Channels.ForInstance("main").ListMonitorEnabled()
	if err != nil {
		return err
	}
	allChannels, listErr := d.Channels.ForInstance("main").List()
	if listErr != nil {
		allChannels = monitored
	}

	// Execute all upstream HTTP key/rate fetches OUTSIDE autopilotMutationMu so
	// 1-minute scans never lock out manual autopilot clicks or 10-minute cycles.
	items, itemErrors := buildOHLaoRateMonitorItems(ctx, d, monitored, accounts, nil)

	autopilotMutationMu.Lock()
	defer autopilotMutationMu.Unlock()

	var unresolved int64
	if err := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
		return err
	}
	if unresolved > 0 {
		return errors.New("存在结果待核对的操作，倍率守护写入已冻结")
	}

	// Re-read policy under mutation lock in case mode changed during HTTP scan.
	autopilotPolicy = loadOHLaoAutopilotPolicy(ctx, d.DB)
	rgEnabled = rateGuardWriteEnabled(autopilotPolicy)
	writeDisabled = sub2api.IsSchedulerWriteDisabled() || !rgEnabled
	writeDisabledReason := ""
	if sub2api.IsSchedulerWriteDisabled() {
		writeDisabledReason = "全局只读保护已开启（SUB2API_SCHEDULER_WRITE_DISABLED=true）"
	} else if !rgEnabled {
		writeDisabledReason = "倍率守卫自动移出开关已关闭，请前往「智能调控」开启倒挂止损"
	}
	writer := newSub2APIWriter()
	guardConfig, err := loadOHLaoRateGuardConfig(d)
	if err != nil {
		return err
	}
	manualEmergency := guardConfig.EmergencyManual
	autoEmergency := guardConfig.EmergencyAuto
	recoveryMargin := guardConfig.GuardRecoveryMargin
	if !writeDisabled {
		if err := reconcileOHLaoRateGuardGroupPauses(ctx, db, d.DB); err != nil {
			return err
		}
		if manualEmergency {
			if err := releaseOHLaoRateGuardPausedGroups(ctx, d.DB, writer, nil); err != nil {
				return err
			}
			if err := clearOHLaoRateGuardEmergencyGroups(ctx, d.DB); err != nil {
				return err
			}
		}
	}
	if !writeDisabled && len(exemptAccounts) > 0 {
		if _, err := releaseOHLaoRateGuardPausedAccounts(ctx, d.DB, db, writer, exemptAccounts); err != nil {
			return err
		}
	}

	if !sub2api.IsSchedulerWriteDisabled() {
		if adjustedRates := runOHLaoAutoPricingPreGuard(ctx, d, db, accounts, items, recoveryMargin); len(adjustedRates) > 0 {
			items = applyGroupRateAdjustmentsToMonitorItems(items, adjustedRates)
		}
	}
	scanStatus = buildOHLaoRateGuardScanStatus(allChannels, accounts, items, itemErrors, time.Now())
	scanStatus.WriteDisabled = writeDisabled
	scanStatus.WriteDisabledReason = writeDisabledReason
	scanStatus.RateGuardEnabled = rgEnabled
	previous, err := loadOHLaoRateGuardStatus(ctx, d.DB)
	if err != nil {
		return fmt.Errorf("load rate guard progress: %w", err)
	}
	scanStatus.ResumeAfterAccountID = previous.ResumeAfterAccountID
	scanStatus.ResumeAfterGroupID = previous.ResumeAfterGroupID
	scanStatus.LegacyResumeAfterAccountID = previous.LegacyResumeAfterAccountID
	var states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState
	if rgEnabled || autopilotNetPolicyActive(autopilotPolicy) {
		states = buildOHLaoRateGuardStatesWithPolicy(items, autopilotPolicy.MinNetMarginPct, autopilotPolicy.SellerDiscountFactorPct)
		for _, state := range states {
			state.RecoveryNetMarginPct = autopilotPolicy.RecoveryMarginPct
			state.SellerDiscountPct = autopilotPolicy.SellerDiscountFactorPct
		}
		if !sub2api.IsSchedulerWriteDisabled() && autopilotNetPolicyActive(autopilotPolicy) && autopilotPolicy.SyncAccountCostEnabled {
			syncEffectiveCostsToSub2API(ctx, d, db, writer, items, autopilotPolicy)
			// Cost synchronization can leave an unknown result in this very scan.
			// Recheck before any of the following group mutations are attempted.
			if err := d.DB.WithContext(ctx).Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", "applying").Count(&unresolved).Error; err != nil {
				return err
			}
			if unresolved > 0 {
				return errors.New("成本同步结果待核对，本轮后续倍率守护写入已冻结")
			}
		}
	} else {
		states = buildOHLaoRateGuardStates(items)
	}
	emergencyGroups := map[int64]bool{}
	if !writeDisabled && !manualEmergency {
		emergencyGroups, err = syncOHLaoRateGuardEmergencyGroups(ctx, db, d.DB, writer, d, states, autoEmergency)
		if err != nil {
			return err
		}
	}
	if d.Log != nil {
		for _, itemErr := range itemErrors {
			d.Log.Warn("rate margin guard channel scan failed",
				"channel_id", itemErr.ChannelID,
				"channel", itemErr.ChannelName,
				"err", itemErr.Message,
			)
		}
	}

	if writeDisabled {
		dispatchOHLaoRateGuardNotifications(d, items, itemErrors, nil, exemptAccounts)
		return nil
	}
	// An explicit exemption is an acknowledgement: it prevents both automatic
	// group removal and the matching abnormal-margin notification.
	unknownGroups := 0
	invertedAccounts := map[int64]struct{}{}
	for _, state := range states {
		if state.Unknown > 0 && len(state.Observed) == 0 {
			unknownGroups++
		}
		if len(state.Inverted) > 0 {
			invertedAccounts[state.AccountID] = struct{}{}
		}
	}
	keys := candidateOHLaoRateGuardGroupKeys(states, recoveryMargin, exemptAccounts, emergencyGroups, manualEmergency)
	keys = rotateOHLaoRateGuardGroupKeys(keys, ohlaoRateGuardGroupKey{AccountID: previous.ResumeAfterAccountID, GroupID: previous.ResumeAfterGroupID})
	transitions, batch, batchErr := applyOHLaoRateGuardCandidates(ctx, db, d.DB, writer, states, keys, recoveryMargin)
	scanStatus.CandidateRelations = len(keys)
	scanStatus.AttemptedRelations = batch.Attempted
	scanStatus.DeferredRelations = batch.Deferred
	scanStatus.FailedRelations = batch.Failed
	if batch.Attempted > 0 {
		scanStatus.ResumeAfterAccountID = batch.Cursor.AccountID
		scanStatus.ResumeAfterGroupID = batch.Cursor.GroupID
	}
	var runErrs []error
	if batchErr != nil {
		runErrs = append(runErrs, batchErr)
	}
	// Never turn a legacy globally-paused account on while any of its group
	// removals failed or were deferred. Other accounts may still progress.
	reconciled := reconciledOHLaoRateGuardLegacyStates(states, accounts, batch.UnsettledAccounts)
	legacy, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, writer, reconciled, previous.LegacyResumeAfterAccountID)
	scanStatus.LegacyCandidateAccounts = legacy.Candidate
	scanStatus.LegacyAttemptedAccounts = legacy.Attempted
	scanStatus.LegacyDeferredAccounts = legacy.Deferred
	scanStatus.LegacyFailedAccounts = legacy.Failed
	scanStatus.LegacyResumeAfterAccountID = legacy.Cursor
	if err != nil {
		runErrs = append(runErrs, err)
	}

	if len(transitions) > 0 && d.DB != nil {
		recordOHLaoRateGuardTransitionAudit(ctx, d.DB, transitions)
		if err := clearOHLaoRateMonitorCache(ctx, d.DB); err != nil {
			runErrs = append(runErrs, fmt.Errorf("clear rate monitor cache: %w", err))
		}
	}
	for _, transition := range transitions {
		if transition.Action == ohlaoRateGuardActionPause {
			scanStatus.PausedGroups++
		}
		if transition.Action == ohlaoRateGuardActionRecover {
			scanStatus.RecoveredGroups++
		}
	}
	dispatchOHLaoRateGuardNotifications(d, items, itemErrors, transitions, exemptAccounts)

	if d.Log != nil {
		paused, recovered := 0, 0
		for _, transition := range transitions {
			switch transition.Action {
			case ohlaoRateGuardActionPause:
				paused++
			case ohlaoRateGuardActionRecover:
				recovered++
			}
		}
		d.Log.Info("rate margin guard finished",
			"groups", len(states),
			"inverted_accounts", len(invertedAccounts),
			"unknown_groups", unknownGroups,
			"paused_groups", paused,
			"recovered_groups", recovered,
			"recovery_margin", recoveryMargin,
			"channel_errors", len(itemErrors),
			"candidate_groups", len(keys),
			"attempted_groups", batch.Attempted,
			"deferred_groups", batch.Deferred,
			"failed_groups", batch.Failed,
			"legacy_candidates", legacy.Candidate,
			"legacy_attempted", legacy.Attempted,
			"legacy_deferred", legacy.Deferred,
			"legacy_failed", legacy.Failed,
			"duration_ms", time.Since(started).Milliseconds(),
			"completed", len(runErrs) == 0 && batch.Deferred == 0,
		)
	}
	return errors.Join(runErrs...)
}

// Notifications are best-effort side effects after the atomic database write.
// Slow providers must not consume the scheduler's mutation budget.
func dispatchOHLaoRateGuardNotifications(d *Deps, items []ohlaoRateMonitorItem, itemErrors []ohlaoRateMonitorError, transitions []ohlaoRateGuardTransition, exempt map[int64]bool) {
	if d == nil || d.Dispatcher == nil {
		return
	}
	dispatchOHLaoRateMarginAlerts(d, filterOHLaoRateGuardExemptItems(items, exempt))
	d.launchAsync(20*time.Second, func(ctx context.Context) {
		if err := dispatchOHLaoRateGuardTransitions(ctx, d, transitions); err != nil && d.Log != nil {
			d.Log.Warn("rate guard transition notification failed; database changes remain committed", "err", err)
		}
		dispatchOHLaoRateMonitorSyncFailureAlerts(ctx, d, itemErrors)
	})
}

func dispatchOHLaoRateMonitorSyncFailureAlerts(ctx context.Context, d *Deps, itemErrors []ohlaoRateMonitorError) {
	if d == nil || d.Dispatcher == nil || len(itemErrors) == 0 {
		return
	}
	byChannel := make(map[uint][]ohlaoRateMonitorError)
	for _, item := range itemErrors {
		if item.ChannelID == 0 {
			continue
		}
		byChannel[item.ChannelID] = append(byChannel[item.ChannelID], item)
	}
	for channelID, items := range byChannel {
		channelName := items[0].ChannelName
		var body strings.Builder
		fmt.Fprintf(&body, "渠道：%s\n状态：数据同步失败/已过期，本轮不执行倍率倒挂处理\n", channelName)
		for _, item := range items {
			fmt.Fprintf(&body, "· %s\n", emptyAsDash(item.Message))
		}
		fmt.Fprintf(&body, "时间：%s", time.Now().Format("2006-01-02 15:04"))
		if err := d.Dispatcher.Dispatch(ctx, notify.Message{
			Event: storage.EventMonitorFailed, ChannelID: channelID,
			Subject: fmt.Sprintf("%s 数据同步失败/已过期", channelName), Body: body.String(),
		}); err != nil && d.Log != nil {
			d.Log.Warn("rate guard scan failure notification failed", "channel_id", channelID, "err", err)
		}
	}
}

var (
	rateGuardLocalStorageReady sync.Map
	rateGuardAccountLocksMu    sync.Mutex
	rateGuardAccountLocks      = make(map[int64]*sync.Mutex)
)

func rateGuardAccountLock(accountID int64) func() {
	rateGuardAccountLocksMu.Lock()
	mu, ok := rateGuardAccountLocks[accountID]
	if !ok {
		mu = &sync.Mutex{}
		rateGuardAccountLocks[accountID] = mu
	}
	rateGuardAccountLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func ensureOHLaoRateGuardLocalStorage(opsDB *gorm.DB) error {
	if opsDB == nil {
		return errors.New("ops database is unavailable")
	}
	if _, ok := rateGuardLocalStorageReady.Load(opsDB); ok {
		return nil
	}
	if err := opsDB.AutoMigrate(
		&storage.OHLaoRateGuardGroupPause{},
		&storage.OHLaoRateGuardEmergencyGroup{},
		&storage.OHLaoRateGuardAccountExemption{},
	); err != nil {
		return err
	}
	rateGuardLocalStorageReady.Store(opsDB, struct{}{})
	return nil
}

func loadOHLaoRateGuardExemptAccountIDs(ctx context.Context, opsDB *gorm.DB) (map[int64]bool, error) {
	exempt := map[int64]bool{}
	if opsDB == nil {
		return exempt, nil
	}
	if _, ready := rateGuardLocalStorageReady.Load(opsDB); !ready {
		if !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardAccountExemption{}) {
			return exempt, nil
		}
		rateGuardLocalStorageReady.Store(opsDB, struct{}{})
	}
	var ids []int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoRateGuardAccountExemption{}).Pluck("account_id", &ids).Error; err != nil {
		return nil, err
	}
	for _, accountID := range ids {
		exempt[accountID] = true
	}
	return exempt, nil
}

func markOHLaoRateGuardExemptions(accounts []ohlaoAccountKeyBaseline, exempt map[int64]bool) {
	for i := range accounts {
		accounts[i].RateGuardExempt = exempt[accounts[i].ID]
	}
}

func filterOHLaoRateGuardExemptItems(items []ohlaoRateMonitorItem, exempt map[int64]bool) []ohlaoRateMonitorItem {
	if len(exempt) == 0 {
		return items
	}
	filtered := make([]ohlaoRateMonitorItem, 0, len(items))
	for _, item := range items {
		if !exempt[item.AccountID] {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func selectOHLaoRateGuardExemptItems(items []ohlaoRateMonitorItem, exempt map[int64]bool) []ohlaoRateMonitorItem {
	if len(exempt) == 0 {
		return nil
	}
	selected := make([]ohlaoRateMonitorItem, 0)
	for _, item := range items {
		if exempt[item.AccountID] {
			selected = append(selected, item)
		}
	}
	return selected
}

func loadOHLaoRateGuardConfig(d *Deps) (config.AdaptiveDispatchConfig, error) {
	if d == nil || d.Runtime == nil {
		return config.DefaultAdaptiveDispatchConfig(), nil
	}
	cfg, err := config.LoadFile(d.Runtime.ConfigPath())
	if err != nil {
		return config.AdaptiveDispatchConfig{}, err
	}
	return cfg.Scheduler.Adaptive.WithDefaults(), nil
}

func clearOHLaoRateGuardEmergencyGroups(ctx context.Context, opsDB *gorm.DB) error {
	if opsDB == nil || !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardEmergencyGroup{}) {
		return nil
	}
	return opsDB.WithContext(ctx).Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&storage.OHLaoRateGuardEmergencyGroup{}).Error
}

func syncOHLaoRateGuardEmergencyGroups(ctx context.Context, subDB *sql.DB, opsDB *gorm.DB, writer sub2api.Writer, d *Deps, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, enabled bool) (map[int64]bool, error) {
	if opsDB == nil {
		return map[int64]bool{}, nil
	}
	if err := ensureOHLaoRateGuardLocalStorage(opsDB); err != nil {
		return map[int64]bool{}, err
	}
	if !enabled {
		return map[int64]bool{}, clearOHLaoRateGuardEmergencyGroups(ctx, opsDB)
	}
	healthyAccounts, healthAvailable := loadOHLaoRateGuardHealthyAccounts(ctx, d)
	safeByGroup := map[int64]int{}
	for _, state := range states {
		if healthAvailable && healthyAccounts[state.AccountID] && len(state.Observed) > 0 && len(state.Inverted) == 0 && state.Unknown == 0 {
			safeByGroup[state.GroupID]++
		}
	}

	active := map[int64]bool{}
	var existingEmergency []storage.OHLaoRateGuardEmergencyGroup
	if err := opsDB.WithContext(ctx).Find(&existingEmergency).Error; err != nil {
		return active, err
	}
	for _, row := range existingEmergency {
		if safeByGroup[row.GroupID] > 0 {
			if err := opsDB.WithContext(ctx).Where("group_id = ?", row.GroupID).Delete(&storage.OHLaoRateGuardEmergencyGroup{}).Error; err != nil {
				return active, err
			}
			continue
		}
		active[row.GroupID] = true
	}

	var pausedGroupIDs []int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoRateGuardGroupPause{}).Distinct("group_id").Pluck("group_id", &pausedGroupIDs).Error; err != nil {
		return active, err
	}
	if len(pausedGroupIDs) == 0 {
		return active, nil
	}

	activeInSub2 := map[int64]bool{}
	if subDB != nil {
		rows, err := subDB.QueryContext(ctx, `
			select distinct ag.group_id
			from account_groups ag
			join accounts a on a.id = ag.account_id
			where ag.group_id = any($1)
			  and a.deleted_at is null and a.status = 'active' and a.schedulable = true
			  and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= now())
		`, pq.Array(pausedGroupIDs))
		if err != nil {
			return active, err
		}
		for rows.Next() {
			var groupID int64
			if err := rows.Scan(&groupID); err != nil {
				rows.Close()
				return active, err
			}
			activeInSub2[groupID] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return active, err
		}
		rows.Close()
	}

	trigger := map[int64]bool{}
	for _, groupID := range pausedGroupIDs {
		if !activeInSub2[groupID] {
			trigger[groupID] = true
		}
	}
	if len(trigger) == 0 {
		return active, nil
	}
	if err := releaseOHLaoRateGuardPausedGroups(ctx, opsDB, writer, trigger); err != nil {
		return active, err
	}
	now := time.Now()
	for groupID := range trigger {
		record := storage.OHLaoRateGuardEmergencyGroup{
			GroupID:     groupID,
			ActivatedAt: now,
			UpdatedAt:   now,
		}
		if err := opsDB.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "group_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"updated_at"}),
		}).Create(&record).Error; err != nil {
			return active, err
		}
		active[groupID] = true
	}
	return active, nil
}

func loadOHLaoRateGuardHealthyAccounts(ctx context.Context, d *Deps) (map[int64]bool, bool) {
	if d == nil || d.DB == nil {
		return nil, false
	}
	type accountRow struct {
		AccountID int64 `gorm:"column:account_id"`
	}
	rows := []accountRow{}
	if err := d.DB.WithContext(ctx).Table("adaptive_dispatch_states").Select("account_id").Where("recommended_state = ?", "healthy").Find(&rows).Error; err != nil {
		return nil, false
	}
	accounts := make(map[int64]bool, len(rows))
	for _, row := range rows {
		accounts[row.AccountID] = true
	}
	return accounts, true
}

// releaseOHLaoRateGuardPausedGroups restores only mappings owned by this
// guard. A nil group map means all protected groups, used by manual emergency.
func releaseOHLaoRateGuardPausedGroups(ctx context.Context, opsDB *gorm.DB, writer sub2api.Writer, groupIDs map[int64]bool) error {
	if opsDB == nil || writer == nil || !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardGroupPause{}) {
		return nil
	}
	var allPauses []storage.OHLaoRateGuardGroupPause
	if err := opsDB.WithContext(ctx).Order("account_id ASC, group_id ASC").Find(&allPauses).Error; err != nil {
		return err
	}
	for _, item := range allPauses {
		if groupIDs != nil && !groupIDs[item.GroupID] {
			continue
		}
		unlock := rateGuardAccountLock(item.AccountID)
		_, err := writer.RestoreAccountToGroup(ctx, item.AccountID, item.GroupID, item.Priority, "rate guard emergency release", map[string]any{
			"source":        ohlaoRateGuardSource,
			"group_id":      item.GroupID,
			"group_ids":     []int64{item.GroupID},
			"emergency":     true,
			"assignment_on": true,
		})
		if err != nil && !errors.Is(err, sub2api.ErrNotFound) {
			unlock()
			return err
		}
		if delErr := opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", item.AccountID, item.GroupID).Delete(&storage.OHLaoRateGuardGroupPause{}).Error; delErr != nil {
			unlock()
			return delErr
		}
		unlock()
	}
	return nil
}

func releaseOHLaoRateGuardPausedAccounts(ctx context.Context, opsDB *gorm.DB, subDB *sql.DB, writer sub2api.Writer, accountIDs map[int64]bool) (int, error) {
	if len(accountIDs) == 0 || opsDB == nil || !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardGroupPause{}) {
		return 0, nil
	}
	var pausedAccountIDs []int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoRateGuardGroupPause{}).Distinct("account_id").Order("account_id ASC").Pluck("account_id", &pausedAccountIDs).Error; err != nil {
		return 0, err
	}
	items := []int64{}
	for _, accountID := range pausedAccountIDs {
		if accountIDs[accountID] {
			items = append(items, accountID)
		}
	}

	restored := 0
	for _, accountID := range items {
		_, count, err := reconcileOHLaoRateGuardExemption(ctx, opsDB, subDB, writer, accountID, nil, "")
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, sub2api.ErrNotFound) {
			continue
		}
		if err != nil {
			return restored, err
		}
		restored += count
	}
	return restored, nil
}

// If an operator has put a relation back manually, it is no longer owned by
// the guard and must not be removed again during an automatic recovery pass.
func reconcileOHLaoRateGuardGroupPauses(ctx context.Context, subDB *sql.DB, opsDB *gorm.DB) error {
	if subDB == nil || opsDB == nil || !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardGroupPause{}) {
		return nil
	}
	var pauses []storage.OHLaoRateGuardGroupPause
	if err := opsDB.WithContext(ctx).Find(&pauses).Error; err != nil {
		return err
	}
	if len(pauses) == 0 {
		return nil
	}
	acctSet := make(map[int64]bool, len(pauses))
	acctIDs := make([]int64, 0, len(pauses))
	for _, p := range pauses {
		if !acctSet[p.AccountID] {
			acctSet[p.AccountID] = true
			acctIDs = append(acctIDs, p.AccountID)
		}
	}
	rows, err := subDB.QueryContext(ctx, `select account_id, group_id from account_groups where account_id = any($1)`, pq.Array(acctIDs))
	if err != nil {
		return err
	}
	defer rows.Close()
	assigned := map[ohlaoRateGuardGroupKey]bool{}
	for rows.Next() {
		var accountID, groupID int64
		if err := rows.Scan(&accountID, &groupID); err != nil {
			return err
		}
		assigned[ohlaoRateGuardGroupKey{AccountID: accountID, GroupID: groupID}] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range pauses {
		if assigned[ohlaoRateGuardGroupKey{AccountID: p.AccountID, GroupID: p.GroupID}] {
			if err := opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", p.AccountID, p.GroupID).Delete(&storage.OHLaoRateGuardGroupPause{}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func loadOHLaoRateGuardAccountKeyBaselines(ctx context.Context, subDB *sql.DB, opsDB *gorm.DB) ([]ohlaoAccountKeyBaseline, error) {
	accounts, err := loadOHLaoAccountKeyBaselines(ctx, subDB)
	if err != nil {
		return nil, err
	}
	if opsDB == nil || !opsDB.Migrator().HasTable(&storage.OHLaoRateGuardGroupPause{}) {
		return accounts, nil
	}
	var pauses []storage.OHLaoRateGuardGroupPause
	if err := opsDB.WithContext(ctx).Order("account_id ASC, group_id ASC").Find(&pauses).Error; err != nil {
		return nil, err
	}
	if len(pauses) == 0 {
		return accounts, nil
	}

	byID := make(map[int64]*ohlaoAccountKeyBaseline, len(accounts))
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}

	groupIDSet := make(map[int64]bool, len(pauses))
	groupIDs := make([]int64, 0, len(pauses))
	acctSet := make(map[int64]bool, len(pauses))
	acctIDs := make([]int64, 0, len(pauses))
	for _, p := range pauses {
		if !groupIDSet[p.GroupID] {
			groupIDSet[p.GroupID] = true
			groupIDs = append(groupIDs, p.GroupID)
		}
		if !acctSet[p.AccountID] {
			acctSet[p.AccountID] = true
			acctIDs = append(acctIDs, p.AccountID)
		}
	}

	type groupMeta struct {
		name string
		rate float64
	}
	groupInfo := make(map[int64]groupMeta, len(groupIDs))
	gRows, err := subDB.QueryContext(ctx, `select id, coalesce(name, ''), coalesce(rate_multiplier, 0) from groups where id = any($1) and deleted_at is null`, pq.Array(groupIDs))
	if err != nil {
		return nil, err
	}
	for gRows.Next() {
		var gid int64
		var meta groupMeta
		if err := gRows.Scan(&gid, &meta.name, &meta.rate); err != nil {
			gRows.Close()
			return nil, err
		}
		groupInfo[gid] = meta
	}
	if err := gRows.Err(); err != nil {
		gRows.Close()
		return nil, err
	}
	gRows.Close()

	assigned := map[ohlaoRateGuardGroupKey]bool{}
	agRows, err := subDB.QueryContext(ctx, `select account_id, group_id from account_groups where account_id = any($1)`, pq.Array(acctIDs))
	if err != nil {
		return nil, err
	}
	for agRows.Next() {
		var aid, gid int64
		if err := agRows.Scan(&aid, &gid); err != nil {
			agRows.Close()
			return nil, err
		}
		assigned[ohlaoRateGuardGroupKey{AccountID: aid, GroupID: gid}] = true
	}
	if err := agRows.Err(); err != nil {
		agRows.Close()
		return nil, err
	}
	agRows.Close()

	for _, p := range pauses {
		if assigned[ohlaoRateGuardGroupKey{AccountID: p.AccountID, GroupID: p.GroupID}] {
			continue
		}
		account := byID[p.AccountID]
		meta, hasGroup := groupInfo[p.GroupID]
		if account == nil || !hasGroup || p.GroupID <= 0 {
			continue
		}
		alreadyPresent := false
		for _, group := range account.GroupRates {
			if group.ID == p.GroupID {
				alreadyPresent = true
				break
			}
		}
		if !alreadyPresent {
			account.GroupRates = append(account.GroupRates, ohlaoSchedulerGroupRate{
				ID:             p.GroupID,
				Name:           meta.name,
				RateMultiplier: meta.rate,
				GuardPaused:    true,
			})
		}
	}
	return accounts, nil
}

func buildOHLaoRateGuardStates(items []ohlaoRateMonitorItem) map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState {
	return buildOHLaoRateGuardStatesWithPolicy(items, 0, 0)
}

func effectiveMarginForGuard(item ohlaoRateMonitorItem) *float64 {
	if item.EffectiveMargin != nil {
		return item.EffectiveMargin
	}
	return item.Margin
}

func effectiveCostForGuard(item ohlaoRateMonitorItem) float64 {
	if item.EffectiveUpstreamRatio != nil && *item.EffectiveUpstreamRatio > 0 {
		return *item.EffectiveUpstreamRatio
	}
	if item.UpstreamRatio != nil && *item.UpstreamRatio > 0 {
		return *item.UpstreamRatio
	}
	return 0
}

func isOHLaoRateItemInverted(item ohlaoRateMonitorItem, minNetMarginPct, sellerDiscountPct float64) bool {
	margin := effectiveMarginForGuard(item)
	if margin == nil {
		return false
	}
	if minNetMarginPct > 0 || sellerDiscountPct > 0 {
		if item.LocalRatio > 0 {
			cost := effectiveCostForGuard(item)
			netSell := item.LocalRatio * (1 - sellerDiscountPct/100.0)
			if netSell <= 0 {
				return cost > 0
			}
			return cost > netSell+ohlaoRateGuardMarginEpsilon
		}
	}
	return *margin < -ohlaoRateGuardInversionLimit
}

func buildOHLaoRateGuardStatesWithPolicy(items []ohlaoRateMonitorItem, minNetMarginPct, sellerDiscountPct float64) map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState {
	states := make(map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState)
	for _, item := range items {
		if item.AccountID <= 0 || item.LocalGroupID <= 0 || !item.ChannelMonitorEnabled || item.RateGuardExempt {
			continue
		}
		key := ohlaoRateGuardGroupKey{AccountID: item.AccountID, GroupID: item.LocalGroupID}
		state := states[key]
		if state == nil {
			state = &ohlaoRateGuardGroupState{
				AccountID:     item.AccountID,
				AccountName:   item.AccountName,
				AccountStatus: item.AccountStatus,
				GuardPaused:   item.GuardPaused,
				GroupID:       item.LocalGroupID,
				GroupName:     item.LocalGroup,
			}
			states[key] = state
		}
		if !item.Matched || item.UpstreamRatio == nil || effectiveMarginForGuard(item) == nil {
			state.Unknown++
			continue
		}
		state.Observed = append(state.Observed, item)
		if isOHLaoRateItemInverted(item, minNetMarginPct, sellerDiscountPct) {
			state.Inverted = append(state.Inverted, item)
		}
	}
	return states
}

func sortedOHLaoRateGuardGroupKeys(states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState) []ohlaoRateGuardGroupKey {
	keys := make([]ohlaoRateGuardGroupKey, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].AccountID != keys[j].AccountID {
			return keys[i].AccountID < keys[j].AccountID
		}
		return keys[i].GroupID < keys[j].GroupID
	})
	return keys
}

func applyOHLaoRateGuardGroupState(ctx context.Context, subDB *sql.DB, opsDB *gorm.DB, writer sub2api.Writer, state *ohlaoRateGuardGroupState, recoveryMargin float64) (*ohlaoRateGuardTransition, error) {
	if subDB == nil || opsDB == nil || writer == nil || state == nil || state.AccountID <= 0 || state.GroupID <= 0 {
		return nil, nil
	}
	if err := ensureOHLaoRateGuardLocalStorage(opsDB); err != nil {
		return nil, err
	}

	unlock := rateGuardAccountLock(state.AccountID)
	defer unlock()

	var accountName, status string
	if err := subDB.QueryRowContext(ctx, `
		select coalesce(a.name, ''), coalesce(a.status, '')
		from accounts a
		where a.id = $1 and a.deleted_at is null
	`, state.AccountID).Scan(&accountName, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if status != "active" {
		return nil, nil
	}

	var exemptCount int64
	if err := opsDB.WithContext(ctx).Model(&storage.OHLaoRateGuardAccountExemption{}).Where("account_id = ?", state.AccountID).Count(&exemptCount).Error; err != nil {
		return nil, err
	}
	if exemptCount > 0 {
		return nil, nil
	}

	locked, err := autopilotGroupLocked(ctx, opsDB, state.GroupID)
	if err != nil {
		return nil, err
	}
	if locked {
		return nil, nil
	}

	var priority sql.NullInt64
	if err := subDB.QueryRowContext(ctx, `select priority from account_groups where account_id = $1 and group_id = $2`, state.AccountID, state.GroupID).Scan(&priority); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	assignmentExists := priority.Valid

	var pauseRecord storage.OHLaoRateGuardGroupPause
	guardPaused := true
	if err := opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", state.AccountID, state.GroupID).First(&pauseRecord).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			guardPaused = false
		} else {
			return nil, err
		}
	}

	action := decideOHLaoRateGuardAction(assignmentExists, guardPaused, state, recoveryMargin)
	if action == ohlaoRateGuardActionNone {
		return nil, nil
	}
	item := primaryOHLaoRateGuardItem(state, action)
	payload := map[string]any{
		"source":                    ohlaoRateGuardSource,
		"group_id":                  state.GroupID,
		"group_ids":                 []int64{state.GroupID},
		"local_group":               item.LocalGroup,
		"margin":                    item.Margin,
		"recovery_margin_threshold": recoveryMargin,
		"assignment_on":             action == ohlaoRateGuardActionRecover,
	}
	if action == ohlaoRateGuardActionPause {
		reasonText := fmt.Sprintf("%s %s margin %s", ohlaoRateGuardReasonPrefix, item.LocalGroup, formatOHLaoRateMargin(item.Margin))
		payload["reason"] = reasonText
		removed, prevPriority, err := writer.RemoveAccountFromGroup(ctx, state.AccountID, state.GroupID, reasonText, payload)
		if err != nil {
			if errors.Is(err, sub2api.ErrNotFound) {
				return nil, nil
			}
			return nil, err
		}
		if !removed {
			return nil, nil
		}
		now := time.Now()
		record := storage.OHLaoRateGuardGroupPause{
			AccountID: state.AccountID,
			GroupID:   state.GroupID,
			Priority:  prevPriority,
			PausedAt:  now,
			UpdatedAt: now,
		}
		if err := opsDB.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "account_id"}, {Name: "group_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"priority", "updated_at"}),
		}).Create(&record).Error; err != nil {
			return nil, err
		}
	} else {
		payload["reason"] = "rate margin recovered"
		restored, err := writer.RestoreAccountToGroup(ctx, state.AccountID, state.GroupID, pauseRecord.Priority, "rate margin recovered", payload)
		if err != nil {
			if errors.Is(err, sub2api.ErrNotFound) {
				_ = opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", state.AccountID, state.GroupID).Delete(&storage.OHLaoRateGuardGroupPause{}).Error
				return nil, nil
			}
			return nil, err
		}
		if err := opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", state.AccountID, state.GroupID).Delete(&storage.OHLaoRateGuardGroupPause{}).Error; err != nil {
			return nil, err
		}
		if !restored {
			return nil, nil
		}
	}
	return &ohlaoRateGuardTransition{
		Action:      action,
		AccountID:   state.AccountID,
		AccountName: accountName,
		Item:        item,
	}, nil
}

func decideOHLaoRateGuardAction(assignmentExists bool, guardPaused bool, state *ohlaoRateGuardGroupState, recoveryMargin float64) string {
	if state == nil {
		return ohlaoRateGuardActionNone
	}
	if len(state.Inverted) > 0 {
		if assignmentExists {
			return ohlaoRateGuardActionPause
		}
		return ohlaoRateGuardActionNone
	}
	if state.Unknown > 0 || len(state.Observed) == 0 {
		return ohlaoRateGuardActionNone
	}
	if guardPaused {
		for _, item := range state.Observed {
			m := effectiveMarginForGuard(item)
			if m == nil || *m+ohlaoRateGuardMarginEpsilon < recoveryMargin || (item.LocalRatio > 0 && item.LocalRatio+ohlaoRateGuardMarginEpsilon < requiredAutopilotRecoveryRate(effectiveCostForGuard(item), recoveryMargin, OHLaoAutopilotPolicy{RecoveryMarginPct: state.RecoveryNetMarginPct, SellerDiscountFactorPct: state.SellerDiscountPct})) {
				return ohlaoRateGuardActionNone
			}
		}
		return ohlaoRateGuardActionRecover
	}
	return ohlaoRateGuardActionNone
}

// Legacy versions globally paused accounts. Convert only fully observed guard
// pauses after their group-level records have been reconciled; manual pauses
// and partially unknown accounts remain untouched.
func migrateOHLaoLegacyRateGuardPauses(ctx context.Context, db *sql.DB, writer sub2api.Writer, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState) error {
	_, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, writer, states, 0)
	return err
}

type ohlaoRateGuardLegacyBatchResult struct {
	Candidate int
	Attempted int
	Deferred  int
	Failed    int
	Cursor    int64
}

func migrateOHLaoLegacyRateGuardPausesBatch(ctx context.Context, db *sql.DB, writer sub2api.Writer, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, afterID int64) (ohlaoRateGuardLegacyBatchResult, error) {
	result := ohlaoRateGuardLegacyBatchResult{Cursor: afterID}
	if db == nil || writer == nil {
		return result, nil
	}
	byAccount := make(map[int64][]*ohlaoRateGuardGroupState)
	for _, state := range states {
		byAccount[state.AccountID] = append(byAccount[state.AccountID], state)
	}
	// A single read avoids opening an empty transaction for every healthy
	// account across the inter-region connection.
	rows, err := db.QueryContext(ctx, `
		select id from accounts
		where deleted_at is null and status = 'active' and schedulable = false
		  and (btrim(temp_unschedulable_reason) like $1 or btrim(temp_unschedulable_reason) like $2 or btrim(temp_unschedulable_reason) like $3)
		order by id
	`, ohlaoRateGuardReasonPrefix+"%", ohlaoLegacyRateGuardReason+"%", ohlaoLegacyRateMonitorReason+"%")
	if err != nil {
		return result, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return result, err
		}
		if legacyOHLaoRateGuardAccountFullyObserved(byAccount[id]) {
			ids = append(ids, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	ids = rotateOHLaoLegacyRateGuardAccountIDs(ids, afterID)
	result.Candidate = len(ids)
	var errs []error
	for index, accountID := range ids {
		if !rateGuardHasActionBudget(ctx) {
			result.Deferred = len(ids) - index
			errs = append(errs, fmt.Errorf("%d legacy guard pause migrations deferred to next scheduled cycle", result.Deferred))
			break
		}
		candidateCtx, cancel := context.WithTimeout(ctx, ohlaoRateGuardCandidateTimeout)
		err := migrateOHLaoLegacyRateGuardAccount(candidateCtx, writer, accountID, byAccount[accountID])
		cancel()
		result.Attempted++
		// Failed or uncertain transactions must not monopolize every later run.
		// Fresh database ownership/reason checks make their wraparound retry safe.
		result.Cursor = accountID
		if err != nil {
			result.Failed++
			errs = append(errs, fmt.Errorf("migrate legacy guard pause account %d: %w", accountID, err))
		}
	}
	return result, errors.Join(errs...)
}

func legacyOHLaoRateGuardAccountFullyObserved(states []*ohlaoRateGuardGroupState) bool {
	if len(states) == 0 {
		return false
	}
	for _, state := range states {
		if state == nil || state.Unknown > 0 || len(state.Observed) == 0 {
			return false
		}
	}
	return true
}

// Input IDs come from the ordered database query. Every attempt advances an
// independent legacy cursor; group action progress cannot reset its fairness.
func rotateOHLaoLegacyRateGuardAccountIDs(ids []int64, afterID int64) []int64 {
	index := sort.Search(len(ids), func(i int) bool { return ids[i] > afterID })
	ordered := append([]int64{}, ids[index:]...)
	return append(ordered, ids[:index]...)
}

func migrateOHLaoLegacyRateGuardAccount(ctx context.Context, writer sub2api.Writer, accountID int64, states []*ohlaoRateGuardGroupState) error {
	if writer == nil {
		return nil
	}
	invertedGroupIDs := make([]int64, 0)
	for _, state := range states {
		if state != nil && len(state.Inverted) > 0 {
			invertedGroupIDs = append(invertedGroupIDs, state.GroupID)
		}
	}
	_, err := writer.ClearLegacyRateGuardPause(
		ctx,
		accountID,
		[]string{ohlaoRateGuardReasonPrefix, ohlaoLegacyRateGuardReason, ohlaoLegacyRateMonitorReason},
		invertedGroupIDs,
		map[string]any{
			"source": ohlaoRateGuardSource,
			"reason": "migrated from account rate guard to group rate guard",
		},
	)
	return err
}

func primaryOHLaoRateGuardItem(state *ohlaoRateGuardGroupState, action string) ohlaoRateMonitorItem {
	items := state.Observed
	if action == ohlaoRateGuardActionPause && len(state.Inverted) > 0 {
		items = state.Inverted
	}
	if len(items) == 0 {
		return ohlaoRateMonitorItem{
			AccountID:    state.AccountID,
			AccountName:  state.AccountName,
			LocalGroupID: state.GroupID,
			LocalGroup:   state.GroupName,
		}
	}
	best := items[0]
	for _, item := range items[1:] {
		if action == ohlaoRateGuardActionPause && item.Margin != nil && (best.Margin == nil || *item.Margin < *best.Margin) {
			best = item
			continue
		}
		if action == ohlaoRateGuardActionRecover && item.ChannelID < best.ChannelID {
			best = item
		}
	}
	return best
}

func dispatchOHLaoRateGuardTransitions(ctx context.Context, d *Deps, transitions []ohlaoRateGuardTransition) error {
	if d == nil || d.Dispatcher == nil || len(transitions) == 0 {
		return nil
	}

	type transitionGroup struct {
		Action      string
		ChannelID   uint
		ChannelName string
		Items       []ohlaoRateGuardTransition
	}
	grouped := make(map[string]*transitionGroup)
	for _, transition := range transitions {
		key := fmt.Sprintf("%s:%d", transition.Action, transition.Item.ChannelID)
		group := grouped[key]
		if group == nil {
			group = &transitionGroup{
				Action:      transition.Action,
				ChannelID:   transition.Item.ChannelID,
				ChannelName: transition.Item.ChannelName,
			}
			grouped[key] = group
		}
		group.Items = append(group.Items, transition)
	}

	keys := make([]string, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var dispatchErrs []error
	for _, key := range keys {
		group := grouped[key]
		sort.Slice(group.Items, func(i, j int) bool { return group.Items[i].AccountID < group.Items[j].AccountID })
		msg := buildOHLaoRateGuardMessage(group.Action, group.ChannelID, group.ChannelName, group.Items)
		if err := d.Dispatcher.Dispatch(ctx, msg); err != nil {
			dispatchErrs = append(dispatchErrs, err)
		}
	}
	return errors.Join(dispatchErrs...)
}

func recordOHLaoRateGuardTransitionAudit(ctx context.Context, opsDB *gorm.DB, transitions []ohlaoRateGuardTransition) {
	if opsDB == nil || len(transitions) == 0 {
		return
	}
	now := time.Now()
	for _, tr := range transitions {
		item := tr.Item
		kind := autopilotKindRateGuardPaused
		severity := notify.SeverityP0
		title := fmt.Sprintf("倍率守卫已移出：%s 移出 %s", emptyAsDash(tr.AccountName), emptyAsDash(item.LocalGroup))
		effCost := effectiveCostForGuard(item)
		summary := fmt.Sprintf("我方倍率 %s < 上游折后 %s（差额 %s），已自动停止该分组调度。",
			formatOHLaoRateRatio(item.LocalRatio),
			formatOHLaoRateRatio(effCost),
			formatOHLaoRateMargin(effectiveMarginForGuard(item)),
		)
		if tr.Action == ohlaoRateGuardActionRecover {
			kind = autopilotKindRateGuardRecovered
			severity = notify.SeverityP2
			title = fmt.Sprintf("倍率守卫已恢复：%s 恢复至 %s", emptyAsDash(tr.AccountName), emptyAsDash(item.LocalGroup))
			summary = fmt.Sprintf("上游折后 %s 已恢复正常（我方 %s，差额 %s），已重新加入分组调度。",
				formatOHLaoRateRatio(effCost),
				formatOHLaoRateRatio(item.LocalRatio),
				formatOHLaoRateMargin(effectiveMarginForGuard(item)),
			)
		}
		appliedAt := now
		act := storage.OHLaoAutopilotAction{
			DedupKey:          fmt.Sprintf("%s:%d:%d:%d", kind, tr.AccountID, item.LocalGroupID, now.UnixNano()),
			Kind:              kind,
			Severity:          severity,
			Status:            autopilotStatusAutoApplied,
			Title:             title,
			Summary:           summary,
			DeepLink:          fmt.Sprintf("/scheduler?tab=rates&group_id=%d", item.LocalGroupID),
			ChannelID:         item.ChannelID,
			ChannelName:       item.ChannelName,
			AccountID:         tr.AccountID,
			AccountName:       tr.AccountName,
			GroupID:           item.LocalGroupID,
			GroupName:         item.LocalGroup,
			ActionPayloadJSON: "{}",
			BeforeJSON:        "{}",
			AfterJSON:         "{}",
			Automatic:         true,
			CanRollback:       false,
			AppliedAt:         &appliedAt,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		_ = opsDB.WithContext(ctx).Create(&act).Error
	}
}

func buildOHLaoRateGuardMessage(action string, channelID uint, channelName string, transitions []ohlaoRateGuardTransition) notify.Message {
	event := storage.EventRateGuardPaused
	subject := fmt.Sprintf("%s 倍率守卫已从分组移除 %d 个账号", channelName, len(transitions))
	statusLine := "检测到确认倒挂，账号仅从对应分组停止调度"
	if action == ohlaoRateGuardActionRecover {
		event = storage.EventRateGuardRecovered
		subject = fmt.Sprintf("%s 倍率守卫已恢复 %d 个账号分组", channelName, len(transitions))
		statusLine = "上游倍率已恢复，守卫移除的分组已重新加入调度"
	}

	var body strings.Builder
	fmt.Fprintf(&body, "渠道：%s\n状态：%s\n", channelName, statusLine)
	for _, transition := range transitions {
		item := transition.Item
		effMargin := effectiveMarginForGuard(item)
		effCost := item.UpstreamRatio
		if item.EffectiveUpstreamRatio != nil && *item.EffectiveUpstreamRatio > 0 {
			effCost = item.EffectiveUpstreamRatio
		}
		fmt.Fprintf(&body, "· %s：我方 %s 倍率 %s，上游 %s 折后 %s，差额 %s\n",
			emptyAsDash(transition.AccountName),
			emptyAsDash(item.LocalGroup),
			formatOHLaoRateRatio(item.LocalRatio),
			emptyAsDash(item.UpstreamGroup),
			formatOHLaoRateRatioPtr(effCost),
			formatOHLaoRateMargin(effMargin),
		)
	}
	modelName := ""
	deepLink := "/rates"
	if len(transitions) > 0 {
		modelName = transitions[0].Item.LocalGroup
		if transitions[0].Item.LocalGroupID > 0 {
			deepLink = fmt.Sprintf("/rates?group_id=%d", transitions[0].Item.LocalGroupID)
		}
	}
	severity := notify.SeverityP0
	if action == ohlaoRateGuardActionRecover {
		severity = notify.SeverityP2
	}
	return notify.Message{
		Event:     event,
		Severity:  severity,
		ChannelID: channelID,
		ModelName: modelName,
		DeepLink:  deepLink,
		Subject:   subject,
		Body:      strings.TrimSpace(body.String()),
	}
}
