package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	ohlaoRateGuardReasonPrefix   = "pause from OHLao Ops rate guard:"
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
	AccountID     int64
	AccountName   string
	AccountStatus string
	GuardPaused   bool
	GroupID       int64
	GroupName     string
	Observed      []ohlaoRateMonitorItem
	Inverted      []ohlaoRateMonitorItem
	Unknown       int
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
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		return errors.New("rate margin guard dependencies are not configured")
	}

	db, err := openSub2DB(ctx)
	if err != nil {
		return err
	}
	writeDisabled := os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED") == "true"
	guardConfig, err := loadOHLaoRateGuardConfig(d)
	if err != nil {
		return err
	}
	manualEmergency := guardConfig.EmergencyManual
	autoEmergency := guardConfig.EmergencyAuto
	recoveryMargin := guardConfig.GuardRecoveryMargin
	if !writeDisabled {
		if err := ensureOHLaoRateGuardGroupPauseStorage(ctx, db); err != nil {
			return err
		}
		if err := reconcileOHLaoRateGuardGroupPauses(ctx, db); err != nil {
			return err
		}
		if manualEmergency {
			if err := releaseOHLaoRateGuardPausedGroups(ctx, db, nil); err != nil {
				return err
			}
			if err := clearOHLaoRateGuardEmergencyGroups(ctx, db); err != nil {
				return err
			}
		}
	}
	exemptAccounts, err := loadOHLaoRateGuardExemptAccountIDs(ctx, db)
	if err != nil {
		return err
	}
	if !writeDisabled && len(exemptAccounts) > 0 {
		if _, err := releaseOHLaoRateGuardPausedAccounts(ctx, db, exemptAccounts); err != nil {
			return err
		}
	}

	var accounts []ohlaoAccountKeyBaseline
	if writeDisabled {
		accounts, err = loadOHLaoAccountKeyBaselines(ctx, db)
	} else {
		accounts, err = loadOHLaoRateGuardAccountKeyBaselines(ctx, db)
	}
	if err != nil {
		return err
	}
	markOHLaoRateGuardExemptions(accounts, exemptAccounts)
	monitored, err := d.Channels.ListMonitorEnabled()
	if err != nil {
		return err
	}
	allChannels, listErr := d.Channels.List()
	if listErr != nil {
		allChannels = monitored
	}

	items, itemErrors := buildOHLaoRateMonitorItems(ctx, d, monitored, accounts, nil)
	if !writeDisabled {
		_ = runOHLaoAutoPricingPreGuard(ctx, d, db, accounts, items, recoveryMargin)
	}
	scanStatus = buildOHLaoRateGuardScanStatus(allChannels, accounts, items, itemErrors, time.Now())
	scanStatus.WriteDisabled = writeDisabled
	previous, err := loadOHLaoRateGuardStatus(ctx, d.DB)
	if err != nil {
		return fmt.Errorf("load rate guard progress: %w", err)
	}
	scanStatus.ResumeAfterAccountID = previous.ResumeAfterAccountID
	scanStatus.ResumeAfterGroupID = previous.ResumeAfterGroupID
	scanStatus.LegacyResumeAfterAccountID = previous.LegacyResumeAfterAccountID
	states := buildOHLaoRateGuardStates(items)
	emergencyGroups := map[int64]bool{}
	if !writeDisabled && !manualEmergency {
		emergencyGroups, err = syncOHLaoRateGuardEmergencyGroups(ctx, db, d, states, autoEmergency)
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
	transitions, batch, batchErr := applyOHLaoRateGuardCandidates(ctx, db, states, keys, recoveryMargin)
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
	legacy, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, reconciled, previous.LegacyResumeAfterAccountID)
	scanStatus.LegacyCandidateAccounts = legacy.Candidate
	scanStatus.LegacyAttemptedAccounts = legacy.Attempted
	scanStatus.LegacyDeferredAccounts = legacy.Deferred
	scanStatus.LegacyFailedAccounts = legacy.Failed
	scanStatus.LegacyResumeAfterAccountID = legacy.Cursor
	if err != nil {
		runErrs = append(runErrs, err)
	}

	if len(transitions) > 0 && d.DB != nil {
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
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := dispatchOHLaoRateGuardTransitions(ctx, d, transitions); err != nil && d.Log != nil {
			d.Log.Warn("rate guard transition notification failed; database changes remain committed", "err", err)
		}
		dispatchOHLaoRateMonitorSyncFailureAlerts(ctx, d, itemErrors)
	}()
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

var rateGuardStorageReady sync.Map

func ensureOHLaoRateGuardGroupPauseStorage(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("sub2api database is unavailable")
	}
	if _, ok := rateGuardStorageReady.Load(db); ok {
		return nil
	}
	if _, err := db.ExecContext(ctx, `
		create table if not exists ohlao_rate_guard_group_pauses (
			account_id bigint not null,
			group_id bigint not null,
			priority integer not null default 0,
			paused_at timestamptz not null default now(),
			updated_at timestamptz not null default now(),
			primary key (account_id, group_id)
		)
	`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
		create table if not exists ohlao_rate_guard_emergency_groups (
			group_id bigint primary key,
			activated_at timestamptz not null default now(),
			updated_at timestamptz not null default now()
		)
	`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		create table if not exists ohlao_rate_guard_account_exemptions (
			account_id bigint primary key,
			reason text not null default '',
			created_at timestamptz not null default now(),
			updated_at timestamptz not null default now()
		)
	`)
	if err == nil {
		rateGuardStorageReady.Store(db, struct{}{})
	}
	return err
}

func loadOHLaoRateGuardExemptAccountIDs(ctx context.Context, db *sql.DB) (map[int64]bool, error) {
	exempt := map[int64]bool{}
	if db == nil {
		return exempt, nil
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `select to_regclass('public.ohlao_rate_guard_account_exemptions') is not null`).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return exempt, nil
	}
	rows, err := db.QueryContext(ctx, `select account_id from ohlao_rate_guard_account_exemptions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var accountID int64
		if err := rows.Scan(&accountID); err != nil {
			return nil, err
		}
		exempt[accountID] = true
	}
	return exempt, rows.Err()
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

func clearOHLaoRateGuardEmergencyGroups(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `delete from ohlao_rate_guard_emergency_groups`)
	return err
}

func syncOHLaoRateGuardEmergencyGroups(ctx context.Context, db *sql.DB, d *Deps, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, enabled bool) (map[int64]bool, error) {
	if !enabled {
		return map[int64]bool{}, clearOHLaoRateGuardEmergencyGroups(ctx, db)
	}
	healthyAccounts, healthAvailable := loadOHLaoRateGuardHealthyAccounts(ctx, d)
	safeByGroup := map[int64]int{}
	for _, state := range states {
		if healthAvailable && healthyAccounts[state.AccountID] && len(state.Observed) > 0 && len(state.Inverted) == 0 && state.Unknown == 0 {
			safeByGroup[state.GroupID]++
		}
	}

	active := map[int64]bool{}
	rows, err := db.QueryContext(ctx, `select group_id from ohlao_rate_guard_emergency_groups`)
	if err != nil {
		return active, err
	}
	for rows.Next() {
		var groupID int64
		if err := rows.Scan(&groupID); err != nil {
			rows.Close()
			return active, err
		}
		if safeByGroup[groupID] > 0 {
			if _, err := db.ExecContext(ctx, `delete from ohlao_rate_guard_emergency_groups where group_id = $1`, groupID); err != nil {
				rows.Close()
				return active, err
			}
			continue
		}
		active[groupID] = true
	}
	if err := rows.Close(); err != nil {
		return active, err
	}

	rows, err = db.QueryContext(ctx, `
		select distinct p.group_id
		from ohlao_rate_guard_group_pauses p
		where not exists (
			select 1
			from account_groups ag
			join accounts a on a.id = ag.account_id
			where ag.group_id = p.group_id
			  and a.deleted_at is null and a.status = 'active' and a.schedulable = true
			  and (a.temp_unschedulable_until is null or a.temp_unschedulable_until <= now())
		)
	`)
	if err != nil {
		return active, err
	}
	trigger := map[int64]bool{}
	for rows.Next() {
		var groupID int64
		if err := rows.Scan(&groupID); err != nil {
			rows.Close()
			return active, err
		}
		trigger[groupID] = true
	}
	if err := rows.Close(); err != nil {
		return active, err
	}
	if len(trigger) == 0 {
		return active, nil
	}
	if err := releaseOHLaoRateGuardPausedGroups(ctx, db, trigger); err != nil {
		return active, err
	}
	for groupID := range trigger {
		if _, err := db.ExecContext(ctx, `
			insert into ohlao_rate_guard_emergency_groups (group_id, activated_at, updated_at)
			values ($1, now(), now())
			on conflict (group_id) do update set updated_at = now()
		`, groupID); err != nil {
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
func releaseOHLaoRateGuardPausedGroups(ctx context.Context, db *sql.DB, groupIDs map[int64]bool) error {
	rows, err := db.QueryContext(ctx, `
		select account_id, group_id, priority
		from ohlao_rate_guard_group_pauses
		order by account_id, group_id
	`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pausedGroup struct {
		accountID int64
		groupID   int64
		priority  int
	}
	items := []pausedGroup{}
	for rows.Next() {
		var item pausedGroup
		if err := rows.Scan(&item.accountID, &item.groupID, &item.priority); err != nil {
			return err
		}
		if groupIDs == nil || groupIDs[item.groupID] {
			items = append(items, item)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range items {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			insert into account_groups (account_id, group_id, priority)
			values ($1, $2, $3)
			on conflict (account_id, group_id) do nothing
		`, item.accountID, item.groupID, item.priority); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			delete from ohlao_rate_guard_group_pauses where account_id = $1 and group_id = $2
		`, item.accountID, item.groupID); err != nil {
			tx.Rollback()
			return err
		}
		if err := enqueueOHLaoSchedulerAccountChanged(ctx, tx, item.accountID, map[string]any{
			"source":        ohlaoRateGuardSource,
			"group_id":      item.groupID,
			"group_ids":     []int64{item.groupID},
			"emergency":     true,
			"assignment_on": true,
		}); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func releaseOHLaoRateGuardPausedAccounts(ctx context.Context, db *sql.DB, accountIDs map[int64]bool) (int, error) {
	if len(accountIDs) == 0 {
		return 0, nil
	}
	rows, err := db.QueryContext(ctx, `
		select distinct account_id from ohlao_rate_guard_group_pauses order by account_id
	`)
	if err != nil {
		return 0, err
	}
	items := []int64{}
	for rows.Next() {
		var accountID int64
		if err := rows.Scan(&accountID); err != nil {
			rows.Close()
			return 0, err
		}
		if accountIDs[accountID] {
			items = append(items, accountID)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}

	restored := 0
	for _, accountID := range items {
		_, count, err := reconcileOHLaoRateGuardExemption(ctx, db, accountID, nil, "")
		if errors.Is(err, sql.ErrNoRows) {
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
func reconcileOHLaoRateGuardGroupPauses(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		delete from ohlao_rate_guard_group_pauses p
		using account_groups ag
		where ag.account_id = p.account_id and ag.group_id = p.group_id
	`)
	return err
}

func loadOHLaoRateGuardAccountKeyBaselines(ctx context.Context, db *sql.DB) ([]ohlaoAccountKeyBaseline, error) {
	accounts, err := loadOHLaoAccountKeyBaselines(ctx, db)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*ohlaoAccountKeyBaseline, len(accounts))
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}

	rows, err := db.QueryContext(ctx, `
		select p.account_id, g.id, coalesce(g.name, ''), coalesce(g.rate_multiplier, 0)
		from ohlao_rate_guard_group_pauses p
		join accounts a on a.id = p.account_id and a.deleted_at is null
		join groups g on g.id = p.group_id
		left join account_groups ag on ag.account_id = p.account_id and ag.group_id = p.group_id
		where ag.account_id is null and coalesce(a.credentials->>'api_key', '') <> ''
		order by p.account_id, g.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var accountID, groupID int64
		var groupName string
		var rateMultiplier float64
		if err := rows.Scan(&accountID, &groupID, &groupName, &rateMultiplier); err != nil {
			return nil, err
		}
		account := byID[accountID]
		if account == nil || groupID <= 0 {
			continue
		}
		alreadyPresent := false
		for _, group := range account.GroupRates {
			if group.ID == groupID {
				alreadyPresent = true
				break
			}
		}
		if !alreadyPresent {
			account.GroupRates = append(account.GroupRates, ohlaoSchedulerGroupRate{
				ID:             groupID,
				Name:           groupName,
				RateMultiplier: rateMultiplier,
				GuardPaused:    true,
			})
		}
	}
	return accounts, rows.Err()
}

func buildOHLaoRateGuardStates(items []ohlaoRateMonitorItem) map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState {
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
		if !item.Matched || item.UpstreamRatio == nil || item.Margin == nil {
			state.Unknown++
			continue
		}
		state.Observed = append(state.Observed, item)
		if *item.Margin < -ohlaoRateGuardInversionLimit {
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

func applyOHLaoRateGuardGroupState(ctx context.Context, db *sql.DB, state *ohlaoRateGuardGroupState, recoveryMargin float64) (*ohlaoRateGuardTransition, error) {
	if db == nil || state == nil || state.AccountID <= 0 || state.GroupID <= 0 {
		return nil, nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var accountName, status string
	if err := tx.QueryRowContext(ctx, `
		select coalesce(a.name, ''), coalesce(a.status, '')
		from accounts a
		where a.id = $1 and a.deleted_at is null
		for update of a
	`, state.AccountID).Scan(&accountName, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if status != "active" {
		return nil, nil
	}

	// Read exemptions after acquiring the shared account lock, using a fresh
	// READ COMMITTED snapshot if a concurrent operator held that lock first.
	var priority sql.NullInt64
	var exempt bool
	if err := tx.QueryRowContext(ctx, `
		select (select priority from account_groups where account_id = $1 and group_id = $2 for update),
		       exists (select 1 from ohlao_rate_guard_account_exemptions where account_id = $1)
	`, state.AccountID, state.GroupID).Scan(&priority, &exempt); err != nil {
		return nil, err
	}
	if exempt {
		return nil, nil
	}
	assignmentExists := priority.Valid
	assignmentPriority := int(priority.Int64)
	var pausedPriority int
	guardPaused := true
	if err := tx.QueryRowContext(ctx, `
		select priority from ohlao_rate_guard_group_pauses where account_id = $1 and group_id = $2 for update
	`, state.AccountID, state.GroupID).Scan(&pausedPriority); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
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
		"source":   ohlaoRateGuardSource,
		"group_id": state.GroupID,
		// Sub2API rebuilds payload.group_ids. The removed group is absent
		// from the account's new memberships, so fallback cannot cover it.
		"group_ids":                 []int64{state.GroupID},
		"local_group":               item.LocalGroup,
		"margin":                    item.Margin,
		"recovery_margin_threshold": recoveryMargin,
		"assignment_on":             action == ohlaoRateGuardActionRecover,
	}
	if action == ohlaoRateGuardActionPause {
		reasonText := fmt.Sprintf("%s %s margin %s", ohlaoRateGuardReasonPrefix, item.LocalGroup, formatOHLaoRateMargin(item.Margin))
		if _, err := tx.ExecContext(ctx, `
			delete from account_groups where account_id = $1 and group_id = $2
		`, state.AccountID, state.GroupID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			insert into ohlao_rate_guard_group_pauses (account_id, group_id, priority, paused_at, updated_at)
			values ($1, $2, $3, now(), now())
			on conflict (account_id, group_id) do update set priority = excluded.priority, updated_at = now()
		`, state.AccountID, state.GroupID, assignmentPriority); err != nil {
			return nil, err
		}
		payload["reason"] = reasonText
	} else {
		if _, err := tx.ExecContext(ctx, `
			insert into account_groups (account_id, group_id, priority)
			values ($1, $2, $3)
			on conflict (account_id, group_id) do nothing
		`, state.AccountID, state.GroupID, pausedPriority); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			delete from ohlao_rate_guard_group_pauses where account_id = $1 and group_id = $2
		`, state.AccountID, state.GroupID); err != nil {
			return nil, err
		}
		payload["reason"] = "rate margin recovered"
	}
	if err := enqueueOHLaoSchedulerAccountChanged(ctx, tx, state.AccountID, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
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
			if item.Margin == nil || *item.Margin+ohlaoRateGuardMarginEpsilon < recoveryMargin {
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
func migrateOHLaoLegacyRateGuardPauses(ctx context.Context, db *sql.DB, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState) error {
	_, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, states, 0)
	return err
}

type ohlaoRateGuardLegacyBatchResult struct {
	Candidate int
	Attempted int
	Deferred  int
	Failed    int
	Cursor    int64
}

func migrateOHLaoLegacyRateGuardPausesBatch(ctx context.Context, db *sql.DB, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, afterID int64) (ohlaoRateGuardLegacyBatchResult, error) {
	result := ohlaoRateGuardLegacyBatchResult{Cursor: afterID}
	byAccount := make(map[int64][]*ohlaoRateGuardGroupState)
	for _, state := range states {
		byAccount[state.AccountID] = append(byAccount[state.AccountID], state)
	}
	// A single read avoids opening an empty transaction for every healthy
	// account across the inter-region connection.
	rows, err := db.QueryContext(ctx, `
		select id from accounts
		where deleted_at is null and status = 'active' and schedulable = false
		  and (btrim(temp_unschedulable_reason) like $1 or btrim(temp_unschedulable_reason) like $2)
		order by id
	`, ohlaoRateGuardReasonPrefix+"%", ohlaoLegacyRateMonitorReason+"%")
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
		err := migrateOHLaoLegacyRateGuardAccount(candidateCtx, db, accountID, byAccount[accountID])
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

func migrateOHLaoLegacyRateGuardAccount(ctx context.Context, db *sql.DB, accountID int64, states []*ohlaoRateGuardGroupState) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var schedulable bool
	var reason sql.NullString
	err = tx.QueryRowContext(ctx, `
		select coalesce(status, ''), coalesce(schedulable, false), temp_unschedulable_reason
		from accounts where id = $1 and deleted_at is null for update
	`, accountID).Scan(&status, &schedulable, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status != "active" || schedulable || !isOHLaoRateGuardReason(reason.String) {
		return nil
	}
	// If a group change failed or was concurrently restored, keep the legacy
	// account pause until a future pass reconciles that inversion successfully.
	for _, state := range states {
		if len(state.Inverted) == 0 {
			continue
		}
		var assigned bool
		if err := tx.QueryRowContext(ctx, `select exists (select 1 from account_groups where account_id = $1 and group_id = $2)`, accountID, state.GroupID).Scan(&assigned); err != nil {
			return err
		}
		if assigned {
			return nil
		}
	}
	if _, err := tx.ExecContext(ctx, `
		update accounts set schedulable = true, temp_unschedulable_until = null,
		temp_unschedulable_reason = null, updated_at = now() where id = $1 and deleted_at is null
	`, accountID); err != nil {
		return err
	}
	if err := enqueueOHLaoSchedulerAccountChanged(ctx, tx, accountID, map[string]any{
		"source": ohlaoRateGuardSource,
		"reason": "migrated from account rate guard to group rate guard",
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func isOHLaoRateGuardReason(reason string) bool {
	reason = strings.TrimSpace(reason)
	return strings.HasPrefix(reason, ohlaoRateGuardReasonPrefix) ||
		strings.HasPrefix(reason, ohlaoLegacyRateMonitorReason)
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
		fmt.Fprintf(&body, "· %s：我方 %s 倍率 %s，上游 %s %s，差额 %s\n",
			emptyAsDash(transition.AccountName),
			emptyAsDash(item.LocalGroup),
			formatOHLaoRateRatio(item.LocalRatio),
			emptyAsDash(item.UpstreamGroup),
			formatOHLaoRateRatioPtr(item.UpstreamRatio),
			formatOHLaoRateMargin(item.Margin),
		)
	}
	modelName := ""
	if len(transitions) > 0 {
		modelName = transitions[0].Item.LocalGroup
	}
	return notify.Message{
		Event:     event,
		ChannelID: channelID,
		ModelName: modelName,
		Subject:   subject,
		Body:      strings.TrimSpace(body.String()),
	}
}
