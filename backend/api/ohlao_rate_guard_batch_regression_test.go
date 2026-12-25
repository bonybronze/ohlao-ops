package api

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestRateGuardCandidatesSkipHealthyAndPreserveSafety(t *testing.T) {
	states := make(map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState)
	for id := int64(1); id <= 166; id++ {
		state := rateGuardFixtureState(id, 9, 0.02)
		states[ohlaoRateGuardGroupKey{AccountID: id, GroupID: 9}] = state
	}
	add := func(state *ohlaoRateGuardGroupState) {
		states[ohlaoRateGuardGroupKey{AccountID: state.AccountID, GroupID: state.GroupID}] = state
	}
	add(rateGuardFixtureState(9001, 9, -0.02))
	recovering := rateGuardFixtureState(9002, 9, 0.02)
	recovering.GuardPaused = true
	add(recovering)
	stillInverted := rateGuardFixtureState(9003, 9, -0.02)
	stillInverted.GuardPaused = true
	add(stillInverted)
	unknown := rateGuardFixtureState(9004, 9, 0.02)
	unknown.GuardPaused, unknown.Unknown = true, 1
	add(unknown)
	add(rateGuardFixtureState(9005, 9, -0.02))  // exempt
	add(rateGuardFixtureState(9006, 10, -0.02)) // emergency group
	inactive := rateGuardFixtureState(9007, 9, -0.02)
	inactive.AccountStatus = "inactive"
	add(inactive)
	belowRecovery := rateGuardFixtureState(9008, 9, 0.005)
	belowRecovery.GuardPaused = true
	add(belowRecovery)
	keys := candidateOHLaoRateGuardGroupKeys(states, 0.01, map[int64]bool{9005: true}, map[int64]bool{10: true}, false)
	if len(keys) != 2 || keys[0].AccountID != 9001 || keys[1].AccountID != 9002 {
		t.Fatalf("expected only actionable high-ID candidates, got %+v", keys)
	}
	if got := candidateOHLaoRateGuardGroupKeys(states, 0.01, nil, nil, true); len(got) != 0 {
		t.Fatalf("manual emergency must suppress automatic changes, got %+v", got)
	}
}

func TestRateGuardCursorRotatesWithoutMutatingCandidates(t *testing.T) {
	keys := []ohlaoRateGuardGroupKey{
		{AccountID: 1, GroupID: 9}, {AccountID: 2, GroupID: 9},
		{AccountID: 2, GroupID: 10}, {AccountID: 9000, GroupID: 9},
	}
	for _, tc := range []struct {
		name  string
		after ohlaoRateGuardGroupKey
		want  []int64
	}{
		{"initial", ohlaoRateGuardGroupKey{}, []int64{1, 2, 2, 9000}},
		{"middle", ohlaoRateGuardGroupKey{AccountID: 2, GroupID: 9}, []int64{2, 9000, 1, 2}},
		{"removed_cursor", ohlaoRateGuardGroupKey{AccountID: 5000, GroupID: 9}, []int64{9000, 1, 2, 2}},
		{"wrap", ohlaoRateGuardGroupKey{AccountID: 9000, GroupID: 9}, []int64{1, 2, 2, 9000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rotateOHLaoRateGuardGroupKeys(keys, tc.after)
			if len(got) != len(tc.want) {
				t.Fatalf("len=%d want %d", len(got), len(tc.want))
			}
			seen := map[ohlaoRateGuardGroupKey]bool{}
			for i, key := range got {
				if key.AccountID != tc.want[i] || seen[key] {
					t.Fatalf("rotated keys=%+v", got)
				}
				seen[key] = true
			}
			got[0].AccountID = -1
			if keys[0].AccountID != 1 || keys[1].AccountID != 2 || keys[2].AccountID != 2 || keys[3].AccountID != 9000 {
				t.Fatalf("rotation mutated original candidates: %+v", keys)
			}
		})
	}
}

func TestRateGuardPostgresBatchAt172msRTT(t *testing.T) {
	db, opsDB, dsn := newRateGuardPostgresFixture(t)
	rateGuardExec(t, db, `insert into accounts(id) select generate_series(1,166);
		insert into account_groups select id,9,0 from accounts;
		insert into accounts(id) values(999930),(999931);
		insert into account_groups values(999931,9,6)`)
	seedRateGuardPause(t, opsDB, 999930, 9, 5)
	states := make(map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState)
	for id := int64(1); id <= 166; id++ {
		states[ohlaoRateGuardGroupKey{AccountID: id, GroupID: 9}] = rateGuardFixtureState(id, 9, 0.02)
	}
	recovering := rateGuardFixtureState(999930, 9, 0.02)
	recovering.GuardPaused = true
	states[ohlaoRateGuardGroupKey{AccountID: 999930, GroupID: 9}] = recovering
	states[ohlaoRateGuardGroupKey{AccountID: 999931, GroupID: 9}] = rateGuardFixtureState(999931, 9, -0.02)
	keys := candidateOHLaoRateGuardGroupKeys(states, 0.01, nil, nil, false)
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	trips := &atomic.Int64{}
	delayedDB := sql.OpenDB(&rateGuardTestConnector{base: connector, delay: 172 * time.Millisecond, roundTrips: trips})
	defer delayedDB.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	started := time.Now()
	transitions, result, err := applyOHLaoRateGuardCandidates(ctx, delayedDB, opsDB, newRateGuardTestWriter(delayedDB), states, keys, 0.01)
	elapsed := time.Since(started)
	if err != nil || len(transitions) != 2 || result.Attempted != 2 || result.Deferred != 0 || result.Failed != 0 {
		t.Fatalf("batch transitions=%+v result=%+v err=%v", transitions, result, err)
	}
	if trips.Load() > 30 || elapsed > 8*time.Second {
		t.Fatalf("healthy relationships consumed transaction budget: trips=%d elapsed=%s", trips.Load(), elapsed)
	}
	assertRateGuardLedger(t, db, opsDB, 999930, 1, 0, 1)
	assertRateGuardLedger(t, db, opsDB, 999931, 0, 1, 1)
	t.Logf("166 healthy relationships + 2 tail actions: %d RTT at 172ms; elapsed %s", trips.Load(), elapsed)
}

func TestRateGuardPostgresInterruptedBatchResumesAtTail(t *testing.T) {
	db, opsDB, _ := newRateGuardPostgresFixture(t)
	writer := newRateGuardTestWriter(db)
	rateGuardExec(t, db, `insert into accounts(id) values(1),(999940);
		insert into account_groups values(1,9,1),(999940,9,2)`)
	states := map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState{
		{AccountID: 1, GroupID: 9}:      rateGuardFixtureState(1, 9, -0.02),
		{AccountID: 999940, GroupID: 9}: rateGuardFixtureState(999940, 9, -0.02),
	}
	locker, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	if _, err := locker.Exec("select id from accounts where id=1 for update"); err != nil {
		t.Fatal(err)
	}
	keys := candidateOHLaoRateGuardGroupKeys(states, 0.01, nil, nil, false)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	transitions, result, err := applyOHLaoRateGuardCandidates(ctx, db, opsDB, writer, states, keys, 0.01)
	cancel()
	if err == nil || len(transitions) != 0 || result.Attempted != 1 || result.Failed != 1 || result.Deferred != 1 || result.Cursor.AccountID != 1 {
		t.Fatalf("interrupted batch transitions=%+v result=%+v err=%v", transitions, result, err)
	}
	if !result.UnsettledAccounts[1] || !result.UnsettledAccounts[999940] {
		t.Fatalf("failed and deferred accounts must remain visibly unsettled: %+v", result)
	}
	assertRateGuardLedger(t, db, opsDB, 1, 1, 0, 0)
	assertRateGuardLedger(t, db, opsDB, 999940, 1, 0, 0)
	resumedKeys := rotateOHLaoRateGuardGroupKeys(keys, result.Cursor)
	if resumedKeys[0].AccountID != 999940 {
		t.Fatalf("high-ID candidate was starved: %+v", resumedKeys)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 9*time.Second)
	transitions, result, err = applyOHLaoRateGuardCandidates(ctx, db, opsDB, writer, states, resumedKeys, 0.01)
	cancel()
	if len(transitions) != 1 || transitions[0].AccountID != 999940 {
		t.Fatalf("resumed batch did not reach tail: transitions=%+v result=%+v err=%v", transitions, result, err)
	}
	assertRateGuardLedger(t, db, opsDB, 999940, 0, 1, 1)
	if err := locker.Rollback(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	transitions, result, err = applyOHLaoRateGuardCandidates(ctx, db, opsDB, writer, states, keys, 0.01)
	if err != nil || len(transitions) != 1 || transitions[0].AccountID != 1 || result.Failed != 0 || result.Deferred != 0 {
		t.Fatalf("recovery batch transitions=%+v result=%+v err=%v", transitions, result, err)
	}
	assertRateGuardLedger(t, db, opsDB, 1, 0, 1, 1)
	assertRateGuardLedger(t, db, opsDB, 999940, 0, 1, 1)
}

func TestRateGuardPostgresLegacyPrefiltersHealthyAccounts(t *testing.T) {
	db, opsDB, dsn := newRateGuardPostgresFixture(t)
	rateGuardExec(t, db, `insert into accounts(id) select generate_series(1,166);
		insert into account_groups select id,9,0 from accounts`)
	rateGuardExec(t, db, `insert into accounts(id,schedulable,temp_unschedulable_reason)
		values(999950,false,$1)`, ohlaoLegacyRateMonitorReason+" obsolete global pause")
	states := make(map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState)
	for id := int64(1); id <= 166; id++ {
		states[ohlaoRateGuardGroupKey{AccountID: id, GroupID: 9}] = rateGuardFixtureState(id, 9, 0.02)
	}
	states[ohlaoRateGuardGroupKey{AccountID: 999950, GroupID: 9}] = rateGuardFixtureState(999950, 9, 0.02)
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	trips := &atomic.Int64{}
	delayedDB := sql.OpenDB(&rateGuardTestConnector{base: connector, delay: 172 * time.Millisecond, roundTrips: trips})
	defer delayedDB.Close()
	delayedWriter := newRateGuardTestWriter(delayedDB)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, delayedDB, delayedWriter, states, 0); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if trips.Load() > 8 || elapsed > 3*time.Second {
		t.Fatalf("legacy scan opened empty healthy-account transactions: RTT=%d elapsed=%s", trips.Load(), elapsed)
	}
	var enabled bool
	if err := db.QueryRow("select schedulable from accounts where id=999950").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("legacy pause not migrated: enabled=%v err=%v", enabled, err)
	}
	assertRateGuardLedger(t, db, opsDB, 999950, 0, 0, 1)
	before := trips.Load()
	if _, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, delayedDB, delayedWriter, states, 0); err != nil {
		t.Fatal(err)
	}
	if trips.Load()-before != 1 {
		t.Fatalf("settled legacy migration must need only the candidate query, RTT=%d", trips.Load()-before)
	}
	assertRateGuardLedger(t, db, opsDB, 999950, 0, 0, 1)
	t.Logf("166 healthy + 1 legacy migration: %s; settled replay uses one RTT", elapsed)
}

func TestRateGuardPostgresLegacySafetyAndAtomicRecovery(t *testing.T) {
	for _, mode := range []string{"manual", "unknown", "inverted_assigned", "inverted_removed", "outbox_failure"} {
		t.Run(mode, func(t *testing.T) {
			db, opsDB, _ := newRateGuardPostgresFixture(t)
			writer := newRateGuardTestWriter(db)
			const accountID, groupID = int64(999951), int64(9)
			reason := ohlaoRateGuardReasonPrefix + " old global pause"
			if mode == "manual" {
				reason = "operator maintenance"
			}
			rateGuardExec(t, db, `insert into accounts(id,schedulable,temp_unschedulable_reason)
				values($1,false,$2)`, accountID, reason)
			rateGuardExec(t, db, "insert into account_groups values($1,$2,8)", accountID, groupID)
			state := rateGuardFixtureState(accountID, groupID, 0.02)
			if mode == "unknown" {
				state.Unknown = 1
			}
			if mode == "inverted_assigned" || mode == "inverted_removed" {
				state = rateGuardFixtureState(accountID, groupID, -0.02)
			}
			if mode == "inverted_removed" {
				transition, err := applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
				if err != nil || transition == nil {
					t.Fatalf("group removal before legacy migration: transition=%+v err=%v", transition, err)
				}
			}
			if mode == "outbox_failure" {
				rateGuardExec(t, db, "alter table scheduler_outbox add constraint reject_test_outbox check(false)")
			}
			states := map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState{{AccountID: accountID, GroupID: groupID}: state}
			_, err := migrateOHLaoLegacyRateGuardPausesBatch(context.Background(), db, writer, states, 0)
			if (err != nil) != (mode == "outbox_failure") {
				t.Fatalf("legacy migration mode=%s err=%v", mode, err)
			}
			var enabled bool
			var gotReason sql.NullString
			if err := db.QueryRow("select schedulable,temp_unschedulable_reason from accounts where id=$1", accountID).Scan(&enabled, &gotReason); err != nil {
				t.Fatal(err)
			}
			if mode == "inverted_removed" {
				if !enabled || gotReason.Valid {
					t.Fatalf("reconciled legacy pause not released: enabled=%v reason=%v", enabled, gotReason)
				}
				assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 2)
			} else {
				if enabled || gotReason.String != reason {
					t.Fatalf("unsafe legacy release: enabled=%v reason=%v", enabled, gotReason)
				}
				assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 0)
			}
			if mode == "outbox_failure" {
				rateGuardExec(t, db, "alter table scheduler_outbox drop constraint reject_test_outbox")
				if _, err := migrateOHLaoLegacyRateGuardPausesBatch(context.Background(), db, writer, states, 0); err != nil {
					t.Fatal(err)
				}
				assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 1)
				if err := db.QueryRow("select schedulable from accounts where id=$1", accountID).Scan(&enabled); err != nil || !enabled {
					t.Fatalf("legacy retry did not restore scheduling: enabled=%v err=%v", enabled, err)
				}
			}
			if _, err := migrateOHLaoLegacyRateGuardPausesBatch(context.Background(), db, writer, states, 0); err != nil && mode != "outbox_failure" {
				t.Fatal(err)
			}
			if mode == "inverted_removed" {
				assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 2)
			}
		})
	}
}

func TestRateGuardPostgresLegacyInterruptedBatchResumesAtTail(t *testing.T) {
	db, opsDB, _ := newRateGuardPostgresFixture(t)
	writer := newRateGuardTestWriter(db)
	rateGuardExec(t, db, `insert into accounts(id,schedulable,temp_unschedulable_reason)
		values(1,false,$1),(999960,false,$1)`, ohlaoLegacyRateMonitorReason+" old pause")
	states := map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState{
		{AccountID: 1, GroupID: 9}:      rateGuardFixtureState(1, 9, 0.02),
		{AccountID: 999960, GroupID: 9}: rateGuardFixtureState(999960, 9, 0.02),
	}
	locker, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	if _, err := locker.Exec("select id from accounts where id=1 for update"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	result, err := migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, writer, states, 0)
	cancel()
	if err == nil || result.Attempted != 1 || result.Failed != 1 || result.Deferred != 1 || result.Cursor != 1 {
		t.Fatalf("interrupted legacy batch result=%+v err=%v", result, err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 9*time.Second)
	result, err = migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, writer, states, result.Cursor)
	cancel()
	var enabled bool
	if queryErr := db.QueryRow("select schedulable from accounts where id=999960").Scan(&enabled); queryErr != nil || !enabled {
		t.Fatalf("legacy tail still starved: enabled=%v queryErr=%v result=%+v runErr=%v", enabled, queryErr, result, err)
	}
	assertRateGuardLedger(t, db, opsDB, 999960, 0, 0, 1)
	assertRateGuardLedger(t, db, opsDB, 1, 0, 0, 0)
	if err := locker.Rollback(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result, err = migrateOHLaoLegacyRateGuardPausesBatch(ctx, db, writer, states, result.Cursor)
	if err != nil || result.Attempted != 1 || result.Failed != 0 || result.Deferred != 0 {
		t.Fatalf("legacy retry did not settle: result=%+v err=%v", result, err)
	}
	if err := db.QueryRow("select schedulable from accounts where id=1").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("legacy retry did not restore scheduling: enabled=%v err=%v", enabled, err)
	}
	assertRateGuardLedger(t, db, opsDB, 999960, 0, 0, 1)
	assertRateGuardLedger(t, db, opsDB, 1, 0, 0, 1)
}
