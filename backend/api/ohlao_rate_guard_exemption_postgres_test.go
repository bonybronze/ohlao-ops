package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"
)

func rateGuardNamedTestDB(t *testing.T, dsn, label string) (*sql.DB, string) {
	t.Helper()
	name := fmt.Sprintf("%s_%d", label, time.Now().UnixNano())
	namedDSN := dsn + " application_name=" + name
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("application_name", name)
		u.RawQuery = q.Encode()
		namedDSN = u.String()
	}
	db, err := sql.Open("postgres", namedDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, name
}

func waitRateGuardTestLock(t *testing.T, db *sql.DB, appName, queryFragment string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		var waiting bool
		if err := db.QueryRowContext(ctx, `select exists(select 1 from pg_stat_activity
			where datname=current_database() and application_name=$1 and wait_event_type='Lock'
			and strpos(query,$2)>0)`, appName, queryFragment).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("transaction %s never reached expected lock barrier %q", appName, queryFragment)
}

func assertRateGuardExempt(t *testing.T, db *sql.DB, accountID int64, want bool) {
	t.Helper()
	var got bool
	if err := db.QueryRow("select exists(select 1 from ohlao_rate_guard_account_exemptions where account_id=$1)", accountID).Scan(&got); err != nil || got != want {
		t.Fatalf("exemption=%v want=%v err=%v", got, want, err)
	}
}

func TestRateGuardPostgresConcurrentExemption(t *testing.T) {
	for _, order := range []string{"guard_first", "exemption_first"} {
		t.Run(order, func(t *testing.T) {
			db, dsn := newRateGuardPostgresFixture(t)
			const accountID, groupID = int64(999970), int64(9)
			rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
			if order == "guard_first" {
				rateGuardExec(t, db, "insert into account_groups values($1,$2,19)", accountID, groupID)
			} else {
				rateGuardExec(t, db, "insert into ohlao_rate_guard_group_pauses(account_id,group_id,priority) values($1,$2,19)", accountID, groupID)
			}
			guardDB, guardName := rateGuardNamedTestDB(t, dsn, "guard")
			exemptDB, exemptName := rateGuardNamedTestDB(t, dsn, "exempt")
			locker, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer locker.Rollback()
			lockTable := "account_groups"
			if order == "exemption_first" {
				lockTable = "ohlao_rate_guard_group_pauses"
			}
			if _, err := locker.Exec("select priority from "+lockTable+" where account_id=$1 and group_id=$2 for update", accountID, groupID); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			type guardResult struct {
				transition *ohlaoRateGuardTransition
				err        error
			}
			type exemptResult struct {
				restored int
				err      error
			}
			guardDone := make(chan guardResult, 1)
			exemptDone := make(chan exemptResult, 1)
			desired := true
			state := rateGuardFixtureState(accountID, groupID, -0.02)
			startGuard := func() {
				go func() {
					transition, err := applyOHLaoRateGuardGroupState(ctx, guardDB, state, 0.01)
					guardDone <- guardResult{transition, err}
				}()
			}
			startExempt := func() {
				go func() {
					_, restored, err := reconcileOHLaoRateGuardExemption(ctx, exemptDB, accountID, &desired, "concurrent operator exemption")
					exemptDone <- exemptResult{restored, err}
				}()
			}
			if order == "guard_first" {
				startGuard()
				waitRateGuardTestLock(t, db, guardName, "account_groups")
				startExempt()
				waitRateGuardTestLock(t, db, exemptName, "from accounts")
			} else {
				startExempt()
				waitRateGuardTestLock(t, db, exemptName, "with released")
				startGuard()
				waitRateGuardTestLock(t, db, guardName, "from accounts")
			}
			if err := locker.Rollback(); err != nil {
				t.Fatal(err)
			}
			guard, exemption := <-guardDone, <-exemptDone
			if guard.err != nil || exemption.err != nil || exemption.restored != 1 {
				t.Fatalf("guard=%+v exemption=%+v", guard, exemption)
			}
			wantOutbox := 1
			if order == "guard_first" {
				if guard.transition == nil || guard.transition.Action != ohlaoRateGuardActionPause {
					t.Fatalf("guard-first did not reach committed pause: %+v", guard)
				}
				wantOutbox = 2
			} else if guard.transition != nil {
				t.Fatalf("guard used the pre-lock exemption snapshot: %+v", guard)
			}
			assertRateGuardLedger(t, db, accountID, 1, 0, wantOutbox)
			assertRateGuardProjectionEvents(t, db, accountID, groupID)
			assertRateGuardExempt(t, db, accountID, true)
			_, restored, err := reconcileOHLaoRateGuardExemption(ctx, db, accountID, &desired, "idempotent retry")
			if err != nil || restored != 0 {
				t.Fatalf("exemption retry restored=%d err=%v", restored, err)
			}
			assertRateGuardLedger(t, db, accountID, 1, 0, wantOutbox)
		})
	}
}

func TestRateGuardPostgresExemptionAtomicAndUnknownRetry(t *testing.T) {
	for _, failure := range []string{"outbox_failure", "unknown_commit", "stale_scan"} {
		t.Run(failure, func(t *testing.T) {
			db, dsn := newRateGuardPostgresFixture(t)
			const accountID, groupID = int64(999971), int64(9)
			rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
			rateGuardExec(t, db, "insert into ohlao_rate_guard_group_pauses(account_id,group_id,priority) values($1,$2,19)", accountID, groupID)
			if failure == "stale_scan" {
				_, restored, err := reconcileOHLaoRateGuardExemption(context.Background(), db, accountID, nil, "")
				if err != nil || restored != 0 {
					t.Fatalf("obsolete exemption scan restored=%d err=%v", restored, err)
				}
				assertRateGuardLedger(t, db, accountID, 0, 1, 0)
				assertRateGuardExempt(t, db, accountID, false)
				return
			}
			callDB := db
			if failure == "outbox_failure" {
				rateGuardExec(t, db, "alter table scheduler_outbox add constraint reject_test_outbox check(false)")
			} else {
				connector, err := pq.NewConnector(dsn)
				if err != nil {
					t.Fatal(err)
				}
				lost := &atomic.Bool{}
				lost.Store(true)
				callDB = sql.OpenDB(&rateGuardTestConnector{base: connector, loseCommit: lost})
				defer callDB.Close()
			}
			desired := true
			_, restored, err := reconcileOHLaoRateGuardExemption(context.Background(), callDB, accountID, &desired, "operator exemption")
			if err == nil || restored != 0 {
				t.Fatalf("expected uncertain/failed exemption, restored=%d err=%v", restored, err)
			}
			if failure == "outbox_failure" {
				assertRateGuardLedger(t, db, accountID, 0, 1, 0)
				assertRateGuardExempt(t, db, accountID, false)
				rateGuardExec(t, db, "alter table scheduler_outbox drop constraint reject_test_outbox")
			} else {
				assertRateGuardLedger(t, db, accountID, 1, 0, 1)
				assertRateGuardExempt(t, db, accountID, true)
			}
			_, restored, err = reconcileOHLaoRateGuardExemption(context.Background(), db, accountID, &desired, "safe retry")
			if err != nil || (failure == "unknown_commit" && restored != 0) || (failure == "outbox_failure" && restored != 1) {
				t.Fatalf("exemption retry restored=%d err=%v", restored, err)
			}
			assertRateGuardLedger(t, db, accountID, 1, 0, 1)
			assertRateGuardProjectionEvents(t, db, accountID, groupID)
			assertRateGuardExempt(t, db, accountID, true)
		})
	}
}
