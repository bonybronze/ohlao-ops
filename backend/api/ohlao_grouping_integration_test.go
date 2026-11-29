package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type groupingUpstreamFixture struct {
	*channel.Service
	key connector.APIKey
	err error
}

func (f *groupingUpstreamFixture) ListAPIKeys(context.Context, uint, connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	return &connector.APIKeyPage{Items: []connector.APIKey{f.key}, Pages: 1, Total: 1}, f.err
}

// Run against a disposable PostgreSQL database; never accepts a production DSN.
func TestGroupingPostgresJourney(t *testing.T) {
	dsn := os.Getenv("OPS_GROUPING_TEST_DSN")
	if dsn == "" {
		t.Skip("OPS_GROUPING_TEST_DSN required for PostgreSQL acceptance")
	}
	u, err := url.Parse(dsn)
	if err != nil || !strings.HasSuffix(u.Path, "_test") {
		t.Fatal("integration database must end in _test")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "grouping_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("drop schema " + schema + " cascade"); err != nil {
			t.Error(err)
		}
	})
	// admin is kept open until cleanup, after the schema is removed.
	t.Cleanup(func() {
		sub2DBPool.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	t.Setenv("SUB2API_DATABASE_DSN", u.String())
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	configureSub2APIEndpoint("", 0)
	db, err := openSub2DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, e := db.Exec(query); e != nil {
			t.Fatal(e)
		}
	}
	exec(`
create table accounts(id bigint primary key,name text,platform text,status text,schedulable boolean,rate_multiplier numeric,credentials jsonb,extra jsonb,proxy_id bigint,type text,deleted_at timestamptz);
create table groups(id bigint primary key,name text,platform text,status text,subscription_type text,rate_multiplier numeric,deleted_at timestamptz);
create table account_groups(account_id bigint references accounts(id),group_id bigint references groups(id),priority int,primary key(account_id,group_id));
create table ohlao_rate_guard_group_pauses(account_id bigint,group_id bigint);
create table scheduler_outbox(id bigserial primary key,event_type text,account_id bigint,group_id bigint,payload jsonb);
insert into accounts values(1,'MD-PRO-01','openai','active',true,0.05,'{"api_key":"fixture-key"}','{"ohlao_upstream_binding":{"channel_id":1,"group_id":20,"key_id":9,"group_name":"Pro","platform":"openai","source":"fixed_upstream_group","compatible_group_ids":[1,2]}}',null,'apikey',null);
insert into groups values(1,'existing','openai','active','standard',0.2,null),(2,'exact-margin','openai','active','standard',0.06,null);
insert into account_groups values(1,1,7);`)
	opsDB := openTestDB(t)
	if err := opsDB.AutoMigrate(&storage.RateSnapshot{}); err != nil {
		t.Fatal(err)
	}
	channels := storage.NewChannels(opsDB)
	if err := channels.Create(&storage.Channel{Name: "fixture", Type: storage.ChannelTypeSub2API, SiteURL: "https://fixture.invalid"}); err != nil {
		t.Fatal(err)
	}
	gid := int64(20)
	source := &groupingUpstreamFixture{key: connector.APIKey{ID: 9, Key: "fixture-key", GroupID: &gid, GroupName: "Pro", GroupRatio: .05, GroupRateVerified: true, Status: "active"}}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerOHLaoGrouping(r.Group("/api"), &Deps{Channels: channels, ChannelSvc: source})
	t.Run("rate comparison remains available without accounting tables", func(t *testing.T) {
		// This schema deliberately has no usage or cost tables. Even an explicit
		// refresh only collects rate data. Reads return immediately and expose
		// completion or retained evidence through the same asynchronous endpoint.
		deps := &Deps{DB: opsDB, Channels: channels, ChannelSvc: source}
		read := func(query string) ohlaoRateMonitorSnapshot {
			t.Helper()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("GET", "/api/ohlao/rate-monitor"+query, nil)
			ohlaoRateMonitor(c, deps)
			if w.Code != 200 {
				t.Fatalf("rate read: %d %s", w.Code, w.Body.String())
			}
			var result struct {
				Data ohlaoRateMonitorSnapshot `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			return result.Data
		}
		waitForRefresh := func() ohlaoRateMonitorSnapshot {
			t.Helper()
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				result := read("?range=today&view=rates")
				if !result.Refreshing {
					return result
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("rate collection did not finish")
			return ohlaoRateMonitorSnapshot{}
		}
		for _, query := range []string{"?range=today&view=rates", "?range=today&view=rates&force=1"} {
			read(query)
			result := waitForRefresh()
			if !result.HasSnapshot || result.RefreshError != "" || !result.Source.Connected || len(result.Items) != 1 || !result.Items[0].Matched {
				t.Fatalf("missing live key/group comparison: %+v", result)
			}
		}
		exec(`alter table account_groups rename to unavailable_account_groups`)
		read("?range=today&view=rates&force=1&force_token=source-unavailable")
		failed := waitForRefresh()
		if failed.RefreshError == "" || !failed.HasSnapshot || len(failed.Items) != 1 || failed.NextRetryAt == nil {
			t.Fatalf("source failure must retain evidence and retry time: %+v", failed)
		}
		exec(`alter table unavailable_account_groups rename to account_groups`)
		read("?range=today&view=rates&force=1&force_token=source-restored")
		recovered := waitForRefresh()
		if recovered.RefreshError != "" || !recovered.HasSnapshot || len(recovered.Items) != 1 || !recovered.Items[0].Matched {
			t.Fatalf("rate comparison did not recover: %+v", recovered)
		}
	})
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/ohlao/grouping/"+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		return w.Body.Bytes()
	}
	preview := func() groupingPlan {
		t.Helper()
		var v struct {
			Data groupingPlan `json:"data"`
		}
		if err := json.Unmarshal(call("GET", "preview", nil, 200), &v); err != nil {
			t.Fatal(err)
		}
		return v.Data
	}
	counts := func(memberships, events, journal int) {
		t.Helper()
		for query, want := range map[string]int{"select count(*) from account_groups": memberships, "select count(*) from scheduler_outbox": events, "select count(*) from ohlao_grouping_operations": journal} {
			var got int
			if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
				t.Fatalf("%s: got=%d want=%d err=%v", query, got, want, err)
			}
		}
	}
	plan := preview()
	if plan.Additions != 1 {
		t.Fatalf("additions=%d", plan.Additions)
	}
	req := map[string]string{"id": uuid.NewString(), "digest": plan.Digest}
	call("POST", "apply", req, 200)
	counts(2, 1, 1)
	// Retrying after a lost response returns the committed receipt, without side effects.
	call("POST", "apply", req, 200)
	counts(2, 1, 1)
	call("POST", "apply", map[string]string{"id": req["id"], "digest": "different"}, 409)
	call("POST", "undo", req, 200)
	call("POST", "undo", req, 200)
	counts(1, 2, 1)
	var invalidated bool
	if err := db.QueryRow(`select bool_and(payload->'group_ids'='[2]'::jsonb) from scheduler_outbox`).Scan(&invalidated); err != nil || !invalidated {
		t.Fatal("added/removed group caches must both be invalidated", err)
	}
	var history struct {
		Data []groupingOperation `json:"data"`
	}
	_ = json.Unmarshal(call("GET", "history?id="+req["id"], nil, 200), &history)
	if len(history.Data) != 1 || history.Data[0].State != "undone" {
		t.Fatal("missing terminal receipt")
	}
	// Price drift invalidates the preview before any writes.
	plan = preview()
	req = map[string]string{"id": uuid.NewString(), "digest": plan.Digest}
	source.key.GroupRatio = .07
	call("POST", "apply", req, 409)
	counts(1, 2, 1)
	source.err = errors.New("upstream offline")
	if p := preview(); p.Rows[0].State != "unknown" || p.Additions != 0 {
		t.Fatal("unknown source allowed grouping")
	}
	source.err, source.key.GroupRatio = nil, .05
	// Outbox failure rolls the membership and journal back atomically.
	exec(`create function reject_event() returns trigger language plpgsql as $$ begin raise exception 'fixture outbox unavailable'; end $$;
create trigger reject_event before insert on scheduler_outbox for each row execute function reject_event();`)
	call("POST", "apply", req, 503)
	counts(1, 2, 1)
	exec(`drop trigger reject_event on scheduler_outbox`)
	call("POST", "apply", req, 200)
	counts(2, 3, 2)
	// Undo must not overwrite a human's later change.
	exec(`update account_groups set priority=8 where account_id=1 and group_id=1`)
	call("POST", "undo", req, 409)
	counts(2, 3, 2)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	call("POST", "undo", req, 403)
}
