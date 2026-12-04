package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func newRateGuardTestWriter(db *sql.DB) sub2api.Writer {
	return sub2api.NewWriter(sub2api.WriterConfig{
		Mode: "db",
		OpenDB: func(context.Context) (*sql.DB, error) {
			return db, nil
		},
		Outbox: func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error {
			return enqueueOHLaoSchedulerAccountChanged(ctx, tx, accountID, payload)
		},
	})
}

func seedRateGuardPause(t *testing.T, opsDB *gorm.DB, accountID, groupID int64, priority int) {
	t.Helper()
	now := time.Now()
	if err := opsDB.Create(&storage.OHLaoRateGuardGroupPause{
		AccountID: accountID,
		GroupID:   groupID,
		Priority:  priority,
		PausedAt:  now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func seedRateGuardExemption(t *testing.T, opsDB *gorm.DB, accountID int64, reason string) {
	t.Helper()
	now := time.Now()
	if err := opsDB.Create(&storage.OHLaoRateGuardAccountExemption{
		AccountID: accountID,
		Reason:    reason,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

// These tests opt in to a disposable PostgreSQL database, never the configured
// Sub2API connection. Each test owns an isolated schema and checks the database
// name before any DDL. The normal test suite skips them when no fixture is set.
func newRateGuardPostgresFixture(t *testing.T) (*sql.DB, *gorm.DB, string) {
	t.Helper()
	dsn := os.Getenv("OPS_GUARD_TEST_DSN")
	if dsn == "" {
		t.Skip("set OPS_GUARD_TEST_DSN to a disposable ops_guard_test* PostgreSQL database")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("open test PostgreSQL:", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var database string
	if err := admin.QueryRowContext(ctx, "select current_database()").Scan(&database); err != nil {
		admin.Close()
		t.Fatal("read test database identity:", err)
	}
	if !strings.HasPrefix(database, "ops_guard_test") {
		admin.Close()
		t.Fatal("refusing fixture DDL outside an ops_guard_test* database")
	}
	schema := fmt.Sprintf("guard_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "create schema "+pq.QuoteIdentifier(schema)); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	fixtureDSN := dsn + " search_path=" + schema
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("parse test DSN:", err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		fixtureDSN = u.String()
	}
	db, err := sql.Open("postgres", fixtureDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(cleanup, "drop schema "+pq.QuoteIdentifier(schema)+" cascade"); err != nil {
			t.Error("remove isolated fixture schema:", err)
		}
		admin.Close()
	})
	rateGuardExec(t, db, `
		create table accounts (
			id bigint primary key, name text not null default '',
			status text not null default 'active', schedulable boolean not null default true,
			deleted_at timestamptz, updated_at timestamptz not null default now(),
			temp_unschedulable_until timestamptz, temp_unschedulable_reason text
		);
		create table account_groups (
			account_id bigint not null references accounts(id), group_id bigint not null,
			priority integer not null default 0, primary key(account_id, group_id)
		);
		create table scheduler_outbox (
			id bigserial primary key, event_type text not null,
			account_id bigint, group_id bigint, payload jsonb
		);
	`)
	opsDB := openTestDB(t)
	if err := ensureOHLaoRateGuardLocalStorage(opsDB); err != nil {
		t.Fatal(err)
	}
	return db, opsDB, fixtureDSN
}

func rateGuardExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func rateGuardFixtureState(accountID, groupID int64, margin float64) *ohlaoRateGuardGroupState {
	ratio := 0.1
	item := ohlaoRateMonitorItem{
		AccountID: accountID, LocalGroupID: groupID, ChannelID: 1,
		AccountName: "isolated-test", LocalGroup: "isolated-group",
		AccountStatus: "active", Schedulable: true,
		ChannelMonitorEnabled: true, Matched: true, UpstreamRatio: &ratio, Margin: &margin,
	}
	state := &ohlaoRateGuardGroupState{
		AccountID: accountID, GroupID: groupID, AccountStatus: "active", Observed: []ohlaoRateMonitorItem{item},
	}
	if margin < -ohlaoRateGuardInversionLimit {
		state.Inverted = []ohlaoRateMonitorItem{item}
	}
	return state
}

func assertRateGuardLedger(t *testing.T, db *sql.DB, opsDB *gorm.DB, accountID int64, assigned, paused, outbox int) {
	t.Helper()
	var gotAssigned, gotOutbox int
	err := db.QueryRow(`select
		(select count(*) from account_groups where account_id=$1),
		(select count(*) from scheduler_outbox where account_id=$1)`, accountID).
		Scan(&gotAssigned, &gotOutbox)
	if err != nil {
		t.Fatal(err)
	}
	var gotPaused int64
	if err := opsDB.Model(&storage.OHLaoRateGuardGroupPause{}).Where("account_id = ?", accountID).Count(&gotPaused).Error; err != nil {
		t.Fatal(err)
	}
	if gotAssigned != assigned || int(gotPaused) != paused || gotOutbox != outbox {
		t.Fatalf("account %d ledger assigned/paused/outbox = %d/%d/%d, want %d/%d/%d",
			accountID, gotAssigned, gotPaused, gotOutbox, assigned, paused, outbox)
	}
}

func assertRateGuardProjectionEvents(t *testing.T, db *sql.DB, accountID, groupID int64) {
	t.Helper()
	var events, correct int
	if err := db.QueryRow(`select count(*),count(*) filter(where payload->'group_ids' @> jsonb_build_array($2::bigint))
		from scheduler_outbox where account_id=$1`, accountID, groupID).Scan(&events, &correct); err != nil {
		t.Fatal(err)
	}
	if events == 0 || correct != events {
		t.Fatalf("scheduler consumer requires group_ids array including removed/restored group %d: %d/%d events satisfy it", groupID, correct, events)
	}
}

func TestRateGuardPostgresPauseRecoverIdempotent(t *testing.T) {
	db, opsDB, _ := newRateGuardPostgresFixture(t)
	writer := newRateGuardTestWriter(db)
	const accountID, groupID = int64(999916), int64(9)
	rateGuardExec(t, db, "insert into accounts(id,name) values($1,'high-id-fixture')", accountID)
	rateGuardExec(t, db, "insert into account_groups values($1,$2,17)", accountID, groupID)
	inverted := rateGuardFixtureState(accountID, groupID, -0.02)
	transition, err := applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, inverted, 0.01)
	if err != nil || transition == nil || transition.Action != ohlaoRateGuardActionPause {
		t.Fatalf("pause transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 1)
	assertRateGuardProjectionEvents(t, db, accountID, groupID)
	transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, inverted, 0.01)
	if err != nil || transition != nil {
		t.Fatalf("replayed pause transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 1)
	safe := rateGuardFixtureState(accountID, groupID, 0.02)
	transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, safe, 0.01)
	if err != nil || transition == nil || transition.Action != ohlaoRateGuardActionRecover {
		t.Fatalf("recovery transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 2)
	assertRateGuardProjectionEvents(t, db, accountID, groupID)
	var priority int
	if err := db.QueryRow("select priority from account_groups where account_id=$1", accountID).Scan(&priority); err != nil || priority != 17 {
		t.Fatalf("restored priority=%d err=%v", priority, err)
	}
	transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, safe, 0.01)
	if err != nil || transition != nil {
		t.Fatalf("replayed recovery transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 2)
}

func TestRateGuardPostgresRecoverySafety(t *testing.T) {
	for _, mode := range []string{"unknown", "partial_unknown", "manual_inactive", "manual_removed", "manual_unschedulable"} {
		t.Run(mode, func(t *testing.T) {
			db, opsDB, _ := newRateGuardPostgresFixture(t)
			writer := newRateGuardTestWriter(db)
			const accountID, groupID = int64(999917), int64(9)
			rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
			if mode != "manual_removed" {
				seedRateGuardPause(t, opsDB, accountID, groupID, 7)
			}
			state := rateGuardFixtureState(accountID, groupID, 0.02)
			switch mode {
			case "unknown":
				state.Observed = nil
				state.Unknown = 1
			case "partial_unknown":
				state.Unknown = 1
			case "manual_inactive":
				rateGuardExec(t, db, "update accounts set status='inactive' where id=$1", accountID)
			case "manual_unschedulable":
				rateGuardExec(t, db, "update accounts set schedulable=false,temp_unschedulable_reason='operator pause' where id=$1", accountID)
			}
			transition, err := applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "manual_unschedulable" {
				var enabled bool
				var reason string
				if err := db.QueryRow("select schedulable,temp_unschedulable_reason from accounts where id=$1", accountID).Scan(&enabled, &reason); err != nil || enabled || reason != "operator pause" {
					t.Fatalf("manual account pause overwritten: enabled=%v reason=%q err=%v", enabled, reason, err)
				}
				return
			}
			if transition != nil {
				t.Fatalf("unsafe recovery: %+v", transition)
			}
			paused := 1
			if mode == "manual_removed" {
				paused = 0
			}
			assertRateGuardLedger(t, db, opsDB, accountID, 0, paused, 0)
		})
	}
}

func TestRateGuardPostgresRechecksExemption(t *testing.T) {
	db, opsDB, _ := newRateGuardPostgresFixture(t)
	writer := newRateGuardTestWriter(db)
	const accountID, groupID = int64(999918), int64(9)
	rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
	rateGuardExec(t, db, "insert into account_groups values($1,$2,3)", accountID, groupID)
	state := rateGuardFixtureState(accountID, groupID, -0.02)
	// The scan predates the operator's exemption; the mutation path must recheck it.
	seedRateGuardExemption(t, opsDB, accountID, "operator exemption")
	transition, err := applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
	if err != nil || transition != nil {
		t.Fatalf("exempt account transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 0)
}

func TestRateGuardPostgresRollbackThenRetry(t *testing.T) {
	for _, failure := range []string{"outbox_write", "deferred_commit"} {
		t.Run(failure, func(t *testing.T) {
			db, opsDB, _ := newRateGuardPostgresFixture(t)
			writer := newRateGuardTestWriter(db)
			const accountID, groupID = int64(999919), int64(9)
			rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
			rateGuardExec(t, db, "insert into account_groups values($1,$2,4)", accountID, groupID)
			if failure == "outbox_write" {
				rateGuardExec(t, db, "alter table scheduler_outbox add constraint reject_test_outbox check(false)")
			} else {
				rateGuardExec(t, db, `create function reject_test_commit() returns trigger language plpgsql as $$
				begin raise exception 'injected deferred commit failure'; end $$;
				create constraint trigger reject_test_commit after insert on scheduler_outbox
				deferrable initially deferred for each row execute function reject_test_commit()`)
			}
			state := rateGuardFixtureState(accountID, groupID, -0.02)
			transition, err := applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
			if err == nil || transition != nil {
				t.Fatalf("injected failure transition=%+v err=%v", transition, err)
			}
			assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 0)
			if failure == "outbox_write" {
				rateGuardExec(t, db, "alter table scheduler_outbox drop constraint reject_test_outbox")
			} else {
				rateGuardExec(t, db, "drop trigger reject_test_commit on scheduler_outbox")
			}
			transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
			if err != nil || transition == nil || transition.Action != ohlaoRateGuardActionPause {
				t.Fatalf("retry transition=%+v err=%v", transition, err)
			}
			assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 1)
		})
	}
}

func TestRateGuardPostgresUnknownCommitRetry(t *testing.T) {
	db, opsDB, dsn := newRateGuardPostgresFixture(t)
	const accountID, groupID = int64(999920), int64(9)
	rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
	rateGuardExec(t, db, "insert into account_groups values($1,$2,4)", accountID, groupID)
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// Commit reaches PostgreSQL, but its acknowledgement is lost. The caller must
	// surface uncertainty; retry reads committed ownership instead of duplicating.
	lost := &atomic.Bool{}
	lost.Store(true)
	uncertainDB := sql.OpenDB(&rateGuardTestConnector{base: connector, loseCommit: lost})
	defer uncertainDB.Close()
	state := rateGuardFixtureState(accountID, groupID, -0.02)
	transition, err := applyOHLaoRateGuardGroupState(context.Background(), uncertainDB, opsDB, newRateGuardTestWriter(uncertainDB), state, 0.01)
	if err == nil || transition != nil || !strings.Contains(err.Error(), "lost commit acknowledgement") {
		t.Fatalf("uncertain commit transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 0, 0, 1)
	transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, newRateGuardTestWriter(db), state, 0.01)
	if err != nil || transition != nil {
		t.Fatalf("uncertain retry transition=%+v err=%v", transition, err)
	}
}

func TestRateGuardPostgresLockTimeoutThenRetry(t *testing.T) {
	db, opsDB, _ := newRateGuardPostgresFixture(t)
	writer := newRateGuardTestWriter(db)
	const accountID, groupID = int64(999921), int64(9)
	rateGuardExec(t, db, "insert into accounts(id) values($1)", accountID)
	rateGuardExec(t, db, "insert into account_groups values($1,$2,4)", accountID, groupID)
	locker, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	if _, err := locker.Exec("select id from accounts where id=$1 for update", accountID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	state := rateGuardFixtureState(accountID, groupID, -0.02)
	transition, err := applyOHLaoRateGuardGroupState(ctx, db, opsDB, writer, state, 0.01)
	if err == nil || transition != nil {
		t.Fatalf("blocked transaction transition=%+v err=%v", transition, err)
	}
	if err := locker.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 1, 0, 0)
	transition, err = applyOHLaoRateGuardGroupState(context.Background(), db, opsDB, writer, state, 0.01)
	if err != nil || transition == nil || transition.Action != ohlaoRateGuardActionPause {
		t.Fatalf("lock-timeout retry transition=%+v err=%v", transition, err)
	}
	assertRateGuardLedger(t, db, opsDB, accountID, 0, 1, 1)
}

type rateGuardTestConnector struct {
	base       driver.Connector
	loseCommit *atomic.Bool
	delay      time.Duration
	roundTrips *atomic.Int64
}

func (c *rateGuardTestConnector) Driver() driver.Driver { return c.base.Driver() }
func (c *rateGuardTestConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &rateGuardTestConn{Conn: conn, connector: c}, nil
}

type rateGuardTestConn struct {
	driver.Conn
	connector *rateGuardTestConnector
}

func (c *rateGuardTestConn) Begin() (driver.Tx, error) {
	if err := c.connector.wait(context.Background()); err != nil {
		return nil, err
	}
	tx, err := c.Conn.Begin()
	if err != nil {
		return nil, err
	}
	return &rateGuardTestTx{Tx: tx, connector: c.connector, ctx: context.Background()}, nil
}

func (c *rateGuardTestConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := c.connector.wait(ctx); err != nil {
		return nil, err
	}
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &rateGuardTestTx{Tx: tx, connector: c.connector, ctx: ctx}, nil
}

func (c *rateGuardTestConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.connector.wait(ctx); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *rateGuardTestConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := c.connector.wait(ctx); err != nil {
		return nil, err
	}
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *rateGuardTestConnector) wait(ctx context.Context) error {
	if c.roundTrips != nil {
		c.roundTrips.Add(1)
	}
	if c.delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(c.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type rateGuardTestTx struct {
	driver.Tx
	connector *rateGuardTestConnector
	ctx       context.Context
}

func (tx *rateGuardTestTx) Commit() error {
	if err := tx.connector.wait(tx.ctx); err != nil {
		tx.Tx.Rollback()
		return err
	}
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	if tx.connector.loseCommit != nil && tx.connector.loseCommit.Swap(false) {
		return errors.New("injected lost commit acknowledgement")
	}
	return nil
}

func (tx *rateGuardTestTx) Rollback() error {
	_ = tx.connector.wait(context.Background())
	return tx.Tx.Rollback()
}
