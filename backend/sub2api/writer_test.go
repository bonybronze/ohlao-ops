package sub2api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewWriterModeSelection(t *testing.T) {
	if w := NewWriter(WriterConfig{}); w.Mode() != "db" {
		t.Fatalf("empty config mode=%s, want db", w.Mode())
	}
	if w := NewWriter(WriterConfig{AdminURL: "https://sub.example", AdminAPIKey: "k"}); w.Mode() != "api" {
		t.Fatalf("configured admin url/key mode=%s, want api", w.Mode())
	}
	if w := NewWriter(WriterConfig{Mode: "db", AdminURL: "https://sub.example", AdminAPIKey: "k"}); w.Mode() != "db" {
		t.Fatalf("explicit db override mode=%s, want db", w.Mode())
	}
}

func TestGroupPriorityFailureNeverChangesGlobalPriority(t *testing.T) {
	for _, unavailableDB := range []bool{false, true} {
		t.Run(fmt.Sprint(unavailableDB), func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
			}))
			defer srv.Close()
			cfg := WriterConfig{Mode: "api", AdminURL: srv.URL, AdminAPIKey: "test-only", HTTPClient: srv.Client()}
			if unavailableDB {
				cfg.OpenDB = func(context.Context) (*sql.DB, error) { return nil, errors.New("database unavailable") }
			}
			err := NewWriter(cfg).(ExtendedWriter).SetAccountGroupPriority(context.Background(), 12, 9, 10, "group-only")
			if err == nil || calls != 0 {
				t.Fatalf("group failure must propagate without global mutation: err=%v calls=%d", err, calls)
			}
		})
	}
}

func TestAPIWriterMutationsAndErrorMapping(t *testing.T) {
	var seen []string
	var payloads []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" || r.Header.Get("Authorization") != "Bearer secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Body != nil && r.ContentLength != 0 {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
				payloads = append(payloads, body)
			}
		}
		switch r.URL.Path {
		case "/api/v1/admin/accounts/12/schedulable":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":12,"schedulable":false}}`))
		case "/api/v1/admin/accounts/12":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":12,"status":"active","schedulable":true}}`))
		case "/api/v1/admin/groups/all":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"id":9,"name":"std-group"}]}`))
		case "/api/v1/admin/groups/9":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":9,"name":"std-group","rate_multiplier":0.12}}`))
		case "/api/v1/admin/accounts/404/schedulable":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	w := NewWriter(WriterConfig{
		Mode:        "api",
		AdminURL:    srv.URL,
		AdminAPIKey: "secret-key",
		HTTPClient:  srv.Client(),
	})

	ctx := context.Background()
	resSched, err := w.SetAccountSchedulable(ctx, 12, false, "test pause")
	if err != nil || resSched.ID != 12 || resSched.Schedulable {
		t.Fatalf("SetAccountSchedulable failed: %+v %v", resSched, err)
	}
	resActive, err := w.SetAccountActive(ctx, 12, true, "test active")
	if err != nil || !resActive.Active || resActive.Status != "active" || !resActive.Schedulable {
		t.Fatalf("SetAccountActive failed: %+v %v", resActive, err)
	}
	resPrio, err := w.SetAccountPriority(ctx, 12, 20, "test prio")
	if err != nil || resPrio.Priority != 20 {
		t.Fatalf("SetAccountPriority failed: %+v %v", resPrio, err)
	}
	resGroup, err := w.SetGroupRate(ctx, "std-group", 0.12)
	if err != nil || resGroup.ID != 9 || resGroup.RateMultiplier != 0.12 {
		t.Fatalf("SetGroupRate failed: %+v %v", resGroup, err)
	}
	if err := w.SetAccountTempPause(ctx, 12, time.Now().Add(5*time.Minute), "ohlao-auto: open"); err != nil {
		t.Fatalf("SetAccountTempPause failed: %v", err)
	}
	if cleared, err := w.ClearAccountAutoPause(ctx, 12, "ohlao-auto:"); err != nil || !cleared {
		t.Fatalf("ClearAccountAutoPause failed: cleared=%v err=%v", cleared, err)
	}
	if cleared, err := w.ClearAccountAutoPause(ctx, 404, "ohlao-auto:"); err != nil || cleared {
		t.Fatalf("ClearAccountAutoPause missing expected (false,nil), got (%v,%v)", cleared, err)
	}
	if _, err := w.SetAccountSchedulable(ctx, 404, true, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	wantPaths := []string{
		"POST /api/v1/admin/accounts/12/schedulable",
		"PUT /api/v1/admin/accounts/12",
		"PUT /api/v1/admin/accounts/12",
		"GET /api/v1/admin/groups/all",
		"PUT /api/v1/admin/groups/9",
		"POST /api/v1/admin/accounts/12/schedulable",
		"POST /api/v1/admin/accounts/12/schedulable",
		"POST /api/v1/admin/accounts/404/schedulable",
		"POST /api/v1/admin/accounts/404/schedulable",
	}
	if len(seen) != len(wantPaths) {
		t.Fatalf("seen=%v, want %v", seen, wantPaths)
	}
	for i := range wantPaths {
		if seen[i] != wantPaths[i] {
			t.Fatalf("step %d path=%q, want %q", i, seen[i], wantPaths[i])
		}
	}
}

func TestAPIWriterHonorsWriteDisabledFlag(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	w := NewWriter(WriterConfig{Mode: "api", AdminURL: "https://sub.example", AdminAPIKey: "k"})
	if _, err := w.SetGroupRate(context.Background(), "g", 0.1); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("expected ErrWriteDisabled, got %v", err)
	}
}

func TestIsSchedulerWriteDisabledVariants(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"true", true},
		{"TRUE", true},
		{" True ", true},
		{"1", true},
		{" 1 ", true},
		{"yes", true},
		{"YES", true},
		{"on", true},
		{" ON ", true},
		{"false", false},
		{"0", false},
		{"no", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", tc.raw)
		if got := IsSchedulerWriteDisabled(); got != tc.want {
			t.Fatalf("IsSchedulerWriteDisabled(%q) = %v, want %v", tc.raw, got, tc.want)
		}
		if got := WriteDisabled(); got != tc.want {
			t.Fatalf("WriteDisabled(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestAPIWriterGroupMembershipAndUnsupportedSettings(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	var currentGroupIDs = []int64{3, 9}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/accounts/12":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"id": 12, "group_ids": currentGroupIDs},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/admin/accounts/12":
			var body struct {
				GroupIDs []int64 `json:"group_ids"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			currentGroupIDs = body.GroupIDs
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"id": 12}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	w := NewWriter(WriterConfig{Mode: "api", AdminURL: srv.URL, AdminAPIKey: "k", HTTPClient: srv.Client()})
	removed, _, err := w.RemoveAccountFromGroup(context.Background(), 12, 9, "test", nil)
	if err != nil || !removed || len(currentGroupIDs) != 1 || currentGroupIDs[0] != 3 {
		t.Fatalf("RemoveAccountFromGroup = (%v, %v), groupIDs=%v", removed, err, currentGroupIDs)
	}
	restored, err := w.RestoreAccountToGroup(context.Background(), 12, 9, 0, "recover", nil)
	if err != nil || !restored || len(currentGroupIDs) != 2 {
		t.Fatalf("RestoreAccountToGroup = (%v, %v), groupIDs=%v", restored, err, currentGroupIDs)
	}
	if err := w.UpsertSchedulerSettings(context.Background(), map[string]string{"k": "v"}, nil); !errors.Is(err, ErrUnsupportedAPIMutation) {
		t.Fatalf("expected ErrUnsupportedAPIMutation, got %v", err)
	}
}

type captureQueryConnector struct {
	queries *[]string
}

func (c *captureQueryConnector) Connect(context.Context) (driver.Conn, error) {
	return &captureQueryConn{queries: c.queries}, nil
}
func (c *captureQueryConnector) Driver() driver.Driver { return captureQueryDriver{} }

type captureQueryDriver struct{}

func (captureQueryDriver) Open(string) (driver.Conn, error) { return nil, errors.New("unused") }

type captureQueryConn struct {
	queries *[]string
}

func (c *captureQueryConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c *captureQueryConn) Close() error                        { return nil }
func (c *captureQueryConn) Begin() (driver.Tx, error)           { return captureQueryTx{}, nil }
func (c *captureQueryConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return captureQueryTx{}, nil
}
func (c *captureQueryConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	*c.queries = append(*c.queries, strings.ToLower(query))
	if strings.Contains(strings.ToLower(query), "from groups") && strings.Contains(strings.ToLower(query), "returning") == false {
		return &singleRowInt64Rows{val: 9}, nil
	}
	if strings.Contains(strings.ToLower(query), "update groups") {
		return &groupUpdateRows{id: 9, name: "std-group", rate: 0.25}, nil
	}
	return &emptyRows{}, nil
}
func (c *captureQueryConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	*c.queries = append(*c.queries, strings.ToLower(query))
	return driver.RowsAffected(1), nil
}

type captureQueryTx struct{}

func (captureQueryTx) Commit() error   { return nil }
func (captureQueryTx) Rollback() error { return nil }

type singleRowInt64Rows struct {
	val  int64
	done bool
}

func (r *singleRowInt64Rows) Columns() []string { return []string{"id"} }
func (r *singleRowInt64Rows) Close() error      { return nil }
func (r *singleRowInt64Rows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.val
	return nil
}

type groupUpdateRows struct {
	id   int64
	name string
	rate float64
	done bool
}

func (r *groupUpdateRows) Columns() []string { return []string{"id", "name", "rate_multiplier"} }
func (r *groupUpdateRows) Close() error      { return nil }
func (r *groupUpdateRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.id
	dest[1] = r.name
	dest[2] = r.rate
	return nil
}

type emptyRows struct{}

func (*emptyRows) Columns() []string         { return []string{} }
func (*emptyRows) Close() error              { return nil }
func (*emptyRows) Next([]driver.Value) error { return io.EOF }

func TestSoftDeleteFilterOnGroupQueries(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	var queries []string
	fakeDB := sql.OpenDB(&captureQueryConnector{queries: &queries})
	defer fakeDB.Close()

	dbW := NewWriter(WriterConfig{
		Mode:   "db",
		OpenDB: func(context.Context) (*sql.DB, error) { return fakeDB, nil },
	})
	if _, err := dbW.SetGroupRate(context.Background(), "std-group", 0.25); err != nil {
		t.Fatalf("dbWriter SetGroupRate failed: %v", err)
	}

	apiW := NewWriter(WriterConfig{
		Mode:        "api",
		AdminURL:    "http://127.0.0.1:0",
		AdminAPIKey: "k",
		OpenDB:      func(context.Context) (*sql.DB, error) { return fakeDB, nil },
	})
	if id, err := apiW.(*apiWriter).resolveGroupID(context.Background(), "std-group"); err != nil || id != 9 {
		t.Fatalf("apiWriter resolveGroupID = (%d, %v), want (9, nil)", id, err)
	}

	if len(queries) < 2 {
		t.Fatalf("expected 2 group queries, got %v", queries)
	}
	for _, q := range queries {
		if strings.Contains(q, "groups") && !strings.Contains(q, "deleted_at is null") {
			t.Fatalf("group query missing deleted_at is null filter: %s", q)
		}
	}
}
