package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
)

const ohlaoRateGuardCandidateTimeout = 6 * time.Second
const ohlaoRateGuardFinishReserve = 8 * time.Second

type ohlaoRateGuardBatchResult struct {
	Attempted         int
	Deferred          int
	Failed            int
	Cursor            ohlaoRateGuardGroupKey
	UnsettledAccounts map[int64]bool
}

// Baseline ownership is only a cheap candidate filter; every mutation still
// locks and rechecks live account, exemption, membership and pause ownership.
func candidateOHLaoRateGuardGroupKeys(states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, recoveryMargin float64, exemptAccounts map[int64]bool, emergencyGroups map[int64]bool, manualEmergency bool) []ohlaoRateGuardGroupKey {
	keys := []ohlaoRateGuardGroupKey{}
	if manualEmergency {
		return keys
	}
	for _, key := range sortedOHLaoRateGuardGroupKeys(states) {
		state := states[key]
		if state == nil || state.AccountStatus != "active" || exemptAccounts[key.AccountID] || emergencyGroups[key.GroupID] {
			continue
		}
		if decideOHLaoRateGuardAction(!state.GuardPaused, state.GuardPaused, state, recoveryMargin) != ohlaoRateGuardActionNone {
			keys = append(keys, key)
		}
	}
	return keys
}

func rotateOHLaoRateGuardGroupKeys(keys []ohlaoRateGuardGroupKey, after ohlaoRateGuardGroupKey) []ohlaoRateGuardGroupKey {
	index := sort.Search(len(keys), func(i int) bool {
		return keys[i].AccountID > after.AccountID || (keys[i].AccountID == after.AccountID && keys[i].GroupID > after.GroupID)
	})
	ordered := make([]ohlaoRateGuardGroupKey, 0, len(keys))
	ordered = append(ordered, keys[index:]...)
	return append(ordered, keys[:index]...)
}

// Missing channel matches are unknown, not evidence that a legacy globally
// paused account is safe to enable. Include every baseline relation here.
func reconciledOHLaoRateGuardLegacyStates(states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, accounts []ohlaoAccountKeyBaseline, unsettled map[int64]bool) map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState {
	reconciled := make(map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState)
	for key, state := range states {
		if !unsettled[key.AccountID] {
			reconciled[key] = state
		}
	}
	for _, account := range accounts {
		if unsettled[account.ID] {
			continue
		}
		for _, group := range account.GroupRates {
			key := ohlaoRateGuardGroupKey{AccountID: account.ID, GroupID: group.ID}
			if reconciled[key] == nil {
				reconciled[key] = &ohlaoRateGuardGroupState{AccountID: account.ID, GroupID: group.ID, Unknown: 1}
			}
		}
	}
	return reconciled
}

func rateGuardHasActionBudget(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) > ohlaoRateGuardFinishReserve
}

func applyOHLaoRateGuardCandidates(ctx context.Context, db *sql.DB, opsDB *gorm.DB, writer sub2api.Writer, states map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState, keys []ohlaoRateGuardGroupKey, recoveryMargin float64) ([]ohlaoRateGuardTransition, ohlaoRateGuardBatchResult, error) {
	result := ohlaoRateGuardBatchResult{UnsettledAccounts: map[int64]bool{}}
	transitions := []ohlaoRateGuardTransition{}
	var errs []error
	for index, key := range keys {
		if !rateGuardHasActionBudget(ctx) {
			result.Deferred = len(keys) - index
			for _, remaining := range keys[index:] {
				result.UnsettledAccounts[remaining.AccountID] = true
			}
			errs = append(errs, fmt.Errorf("%d rate guard candidates deferred to next scheduled cycle", result.Deferred))
			break
		}
		candidateCtx, cancel := context.WithTimeout(ctx, ohlaoRateGuardCandidateTimeout)
		transition, err := applyOHLaoRateGuardGroupState(candidateCtx, db, opsDB, writer, states[key], recoveryMargin)
		cancel()
		result.Attempted++
		// Even a failed/uncertain commit advances the cursor. A fresh scan on
		// the next round makes retries idempotent and cannot starve later IDs.
		result.Cursor = key
		if err != nil {
			result.Failed++
			result.UnsettledAccounts[key.AccountID] = true
			errs = append(errs, fmt.Errorf("account %d group %d: %w", key.AccountID, key.GroupID, err))
			continue
		}
		if transition != nil {
			transitions = append(transitions, *transition)
		}
	}
	return transitions, result, errors.Join(errs...)
}
