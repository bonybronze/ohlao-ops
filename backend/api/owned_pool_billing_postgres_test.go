package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestOwnedPoolBillingPostgres(t *testing.T) {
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
	var randSuffix [16]byte
	if _, err := rand.Read(randSuffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "pool_billing_" + hex.EncodeToString(randSuffix[:])
	if _, err = admin.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("drop schema " + schema + " cascade"); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() {
		sub2DBPool.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	t.Setenv("SUB2API_DATABASE_DSN", u.String())
	configureSub2APIEndpoint("", 0)
	db, err := openSub2DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
create table accounts(id bigint primary key, name text, credentials jsonb, deleted_at timestamptz);
create table users(id bigint primary key,email text);
create table usage_logs(account_id bigint, created_at timestamptz, actual_cost numeric, user_id bigint, subscription_id bigint);
insert into accounts values
(1,'Active','{"base_url":"https://pool.example/v1"}',null),
(2,'Deleted','{"base_url":"https://pool.example/v1"}',now()),
(3,'Idle','{"base_url":"https://pool.example/v1"}',null),
(4,'Other','{"base_url":"https://other.example/v1"}',null),
(5,'Port','{"base_url":"http://127.0.0.1:8082/v1"}',null),
(6,'Wrong port','{"base_url":"http://127.0.0.1:8083/v1"}',null);
insert into usage_logs(account_id,created_at,actual_cost) values
(1,'2026-11-16 23:59:59+00',2),(1,'2026-11-17 00:00:00+00',3),
(1,'2026-11-18 00:00:00+00',5),(2,'2026-11-17 12:00:00+00',7),
(4,'2026-11-17 12:00:00+00',1000),(5,'2026-11-17 12:00:00+00',11),
(6,'2026-11-17 12:00:00+00',1000);`)
	if err != nil {
		t.Fatal(err)
	}
	r := ohlaoBillingRange{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	site := &storage.OwnedSite{ID: 1, SiteRole: "pool", URL: "https://pool.example", BillingURLs: "http://127.0.0.1:8082"}
	got, err := loadSub2PoolBilling(context.Background(), nil, newPoolMatcher("main", 1, []storage.OwnedSite{*site}), r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "sub2api" || got.AccountCount != 4 || got.Requests != 3 || got.BilledCost != 21 || got.TotalRequests != 5 || got.TotalBilledCost != 28 || !reflect.DeepEqual(got.AccountNames, []string{"Active", "Deleted", "Idle", "Port"}) {
		t.Fatalf("wrong scoped billing: %+v", got)
	}
	if _, err := db.Exec("drop table usage_logs"); err != nil {
		t.Fatal(err)
	}
	missing, err := loadSub2PoolBilling(context.Background(), nil, newPoolMatcher("main", 1, []storage.OwnedSite{{ID: 1, SiteRole: "pool", URL: "https://missing.example"}}), r)
	if err != nil || missing.Source != "" || missing.AccountCount != 0 {
		t.Fatalf("unmatched site should skip history: %+v, %v", missing, err)
	}
	if _, err := loadSub2PoolBilling(context.Background(), nil, newPoolMatcher("main", 1, []storage.OwnedSite{*site}), r); err == nil {
		t.Fatal("usage query failure must remain visible")
	}
}
