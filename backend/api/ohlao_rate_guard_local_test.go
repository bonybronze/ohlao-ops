package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type readonlyRejectDDLConnector struct {
	ddlExecuted *bool
}

func (c *readonlyRejectDDLConnector) Connect(context.Context) (driver.Conn, error) {
	return &readonlyRejectDDLConn{ddlExecuted: c.ddlExecuted}, nil
}
func (c *readonlyRejectDDLConnector) Driver() driver.Driver { return readonlyRejectDDLDriver{} }

type readonlyRejectDDLDriver struct{}

func (readonlyRejectDDLDriver) Open(string) (driver.Conn, error) { return nil, errors.New("unused") }

type readonlyRejectDDLConn struct {
	ddlExecuted *bool
}

func (c *readonlyRejectDDLConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c *readonlyRejectDDLConn) Close() error                        { return nil }
func (c *readonlyRejectDDLConn) Begin() (driver.Tx, error)           { return readonlyRejectDDLTx{}, nil }
func (c *readonlyRejectDDLConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	lower := strings.ToLower(query)
	if strings.Contains(lower, "create table") || strings.Contains(lower, "alter table") {
		*c.ddlExecuted = true
		return nil, errors.New("permission denied for schema public")
	}
	return driver.RowsAffected(0), nil
}
func (c *readonlyRejectDDLConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	lower := strings.ToLower(query)
	if strings.Contains(lower, "ohlao_rate_guard_") {
		return nil, errors.New("unexpected query to rate_guard table on Sub2API DB")
	}
	return &readonlyEmptyRows{}, nil
}

type readonlyRejectDDLTx struct{}

func (readonlyRejectDDLTx) Commit() error   { return nil }
func (readonlyRejectDDLTx) Rollback() error { return nil }

type readonlyEmptyRows struct{}

func (*readonlyEmptyRows) Columns() []string         { return []string{} }
func (*readonlyEmptyRows) Close() error              { return nil }
func (*readonlyEmptyRows) Next([]driver.Value) error { return io.EOF }

func TestRateGuardTablesLiveInOpsDBWithoutSub2APIDDL(t *testing.T) {
	opsDB := openTestDB(t)
	if err := ensureOHLaoRateGuardLocalStorage(opsDB); err != nil {
		t.Fatalf("ensureOHLaoRateGuardLocalStorage: %v", err)
	}
	for _, model := range []any{
		&storage.OHLaoRateGuardGroupPause{},
		&storage.OHLaoRateGuardEmergencyGroup{},
		&storage.OHLaoRateGuardAccountExemption{},
	} {
		if !opsDB.Migrator().HasTable(model) {
			t.Fatalf("expected table %T in ops DB", model)
		}
	}

	ddlExecuted := false
	subDB := sql.OpenDB(&readonlyRejectDDLConnector{ddlExecuted: &ddlExecuted})
	defer subDB.Close()

	if err := opsDB.Create(&storage.OHLaoRateGuardAccountExemption{AccountID: 77, Reason: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	exempt, err := loadOHLaoRateGuardExemptAccountIDs(context.Background(), opsDB)
	if err != nil || !exempt[77] {
		t.Fatalf("loadOHLaoRateGuardExemptAccountIDs = (%v, %v), want map[77:true]", exempt, err)
	}
	if err := reconcileOHLaoRateGuardGroupPauses(context.Background(), subDB, opsDB); err != nil {
		t.Fatalf("reconcileOHLaoRateGuardGroupPauses against readonly subDB failed: %v", err)
	}
	if ddlExecuted {
		t.Fatal("DDL executed against Sub2API DB")
	}
}

func TestSetSchedulerStrategyRespectsWriteDisabledAndAPIMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PATCH("/api/ohlao/scheduler/strategy", ohlaoSetSchedulerStrategy)

	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", " On ")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/ohlao/scheduler/strategy", strings.NewReader(`{"fast_policy_force_priority": true}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("write-disabled status = %d, want 403", rec.Code)
	}

	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	t.Setenv("SUB2API_WRITE_MODE", "api")
	t.Setenv("SUB2API_ADMIN_URL", "https://sub2.example")
	t.Setenv("SUB2API_ADMIN_API_KEY", "k")
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPatch, "/api/ohlao/scheduler/strategy", strings.NewReader(`{"fast_policy_force_priority": true}`))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotImplemented {
		t.Fatalf("api-mode unsupported strategy status = %d, want 501 (body=%s)", rec2.Code, rec2.Body.String())
	}
}
