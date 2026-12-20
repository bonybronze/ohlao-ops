package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/bejix/upstream-ops/backend/storage"
	"math"
	"testing"
	"time"
)

func TestSupplyEvidenceBoundaries(t *testing.T) {
	c := newSupplyCoverage([]string{"model-alpha", "model-beta"}, []string{"unrelated"}, `{"enabled":true,"models":["MODEL-*a"]}`)
	a := []OHLaoGroupEconomicsAccount{{AccountID: 1, ProviderHost: "a", mapping: supplyMapping{"model-*": "alias"}}, {AccountID: 2, ProviderHost: "b", mapping: supplyMapping{"model-beta": "beta"}}, {AccountID: 3, ProviderHost: "a", mapping: supplyMapping{"*": "alias"}}}
	v := c.count(a, 0, 2)
	if v.Minimum != 1 || v.Providers["model-beta"] != 2 || len(v.Missing) != 1 || v.Missing[0] != "model-alpha" || c.covers(a[1].mapping) || !c.covers(a[0].mapping) {
		t.Fatal(v)
	}
	if c.count(a, 2, 2).Providers["model-beta"] != 1 || c.covers(decodeSupplyMapping(`{"*":"all"}`, true)) {
		t.Fatal("invalid recovery or passthrough")
	}
	c.allow.Models = []string{"model-beta"}
	if c.covers(a[0].mapping) {
		t.Fatal("bypassed group restriction")
	}
	if !newSupplyCoverage(nil, nil, "{}").count(a, 0, 2).Pending {
		t.Fatal("no evidence must require review")
	}
	for _, mode := range []string{"minimum", "manual", "default"} {
		ct := storage.OHLaoGroupSupplyContract{PriceMode: mode, ManualSellRate: .8}
		p := evaluateSupplyPrice(1, 0, ct, map[int64]supplyOverride{1: {standard: true, active: 1, lowest: sql.NullFloat64{Float64: .5, Valid: true}}}, nil, 1)
		if p.admit(.65, 5) || math.Abs(*p.margin(.65)+30) > 1e-6 || supplyMargin(p.defaultNet, .65) != 35 {
			t.Fatal(p)
		}
		if evaluateSupplyPrice(1, 0, ct, nil, nil, 1).admit(.65, 5) {
			t.Fatal("unreadable prices")
		}
	}
}
func TestSupplyPostgresAdmission(t *testing.T) {
	db, d, _ := newAutopilotPostgresFixture(t)
	ctx := context.Background()
	policy := defaultOHLaoAutopilotPolicy()
	policy.SellerDiscountFactorPct = 0
	rateGuardExec(t, db, `insert into groups(id,name,rate_multiplier) values (10,'openai',1);
 insert into accounts(id,name,credentials) values(1,'A','{"base_url":"https://a.example","api_key":"a","model_mapping":{"model-*":"alias"}}'),(2,'B','{"base_url":"https://b.example","api_key":"b","model_mapping":{"model-beta":"b"}}');
 insert into account_groups values(1,10,1),(2,10,1);
 insert into users(id,role,restrict_public_groups) values(1,'user',false),(2,'admin',false),(3,'user',true);
 insert into usage_logs(account_id,user_id,group_id,model,created_at,total_cost,actual_cost) values(1,1,10,'model-alpha',now(),1,0.5);
 insert into user_group_rate_multipliers values(1,10,.5,null),(2,10,.1,null),(3,10,.2,null);`)
	check := func() OHLaoGroupEconomicsRow {
		t.Helper()
		rows, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, db, policy)
		if err != nil || len(rows) != 1 {
			t.Fatalf("matrix %v %v", rows, err)
		}
		return rows[0]
	}
	row := check()
	if !row.SingleProviderRisk || row.UniqueProviders != 1 || row.Pricing.ConservativeRate != .5 || row.Pricing.P50 != .5 || row.Pricing.ActiveOverrides != 1 {
		t.Fatalf("initial %+v", row)
	}
	rateGuardExec(t, db, `delete from account_groups where account_id=2;`)
	if err := d.DB.Create(&storage.Channel{ID: 7, InstanceID: "main", Name: "supply", SiteURL: "https://b.example"}).Error; err != nil {
		t.Fatal(err)
	}
	balance := 20.
	identity, _ := json.Marshal(map[int64]string{2: autopilotAccountIdentity(ohlaoAccountKeyBaseline{BaseURL: "https://b.example", APIKey: "b"})})
	s := storage.OHLaoUpstreamKeySnapshot{ChannelID: 7, ChannelBalance: &balance, UpstreamKeyID: 33, LinkedAccountIDsJSON: "[2]", LinkedCredentialsJSON: string(identity), StandbyGroupIDsJSON: "[10]", InferredPlatform: "openai", EffectiveRatio: .65, UnlimitedQuota: true, LastSeenAt: time.Now()}
	if err := d.DB.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	if r := check(); len(r.StandbyCandidates)+len(r.ReviewCandidates) != 0 {
		t.Fatal("disjoint explicit candidate", r)
	}
	rateGuardExec(t, db, `update accounts set credentials=jsonb_set(credentials,'{model_mapping}','{"model-*":"alias"}') where id=2`)
	if err := d.DB.Model(&storage.Channel{}).Where("id = ?", 7).Update("instance_id", "site:7").Error; err != nil {
		t.Fatal(err)
	}
	if r := check(); len(r.StandbyCandidates)+len(r.ReviewCandidates) != 0 {
		t.Fatal("foreign standby candidate", r)
	}
	if err := d.DB.Model(&storage.Channel{}).Where("id = ?", 7).Update("instance_id", "main").Error; err != nil {
		t.Fatal(err)
	}
	if r := check(); len(r.StandbyCandidates) != 0 || len(r.ReviewCandidates) != 1 {
		t.Fatal("customer discount", r)
	}
	rateGuardExec(t, db, `update user_group_rate_multipliers set expires_at=now()-interval '1 day' where user_id=1`)
	if r := check(); len(r.StandbyCandidates) != 1 || r.Pricing.ActiveOverrides != 0 || r.Pricing.Configured != 3 {
		t.Fatal("expiry", r)
	}
	rateGuardExec(t, db, `drop table user_group_rate_multipliers`)
	if r := check(); len(r.StandbyCandidates) != 0 || r.Pricing.Reason == "" {
		t.Fatal("missing access", r)
	}
}

func TestSupplyBoundColdStandbyAndUnschedulableStates(t *testing.T) {
	now := time.Now()
	acct := ohlaoAccountKeyBaseline{
		ID:          42,
		BaseURL:     "https://up.example",
		APIKey:      "k-bound",
		Status:      "active",
		Schedulable: false,
		Platform:    "openai",
		GroupRates:  []ohlaoSchedulerGroupRate{{ID: 10, Name: "openai"}},
	}
	ident, _ := json.Marshal(map[int64]string{42: autopilotAccountIdentity(acct)})
	keys := []storage.OHLaoUpstreamKeySnapshot{{
		ChannelID:             7,
		UpstreamKeyID:         99,
		UpstreamGroup:         "vip",
		UpstreamStatus:        1,
		UnlimitedQuota:        true,
		LastSeenAt:            now,
		LinkedAccountIDsJSON:  "[42]",
		LinkedCredentialsJSON: string(ident),
	}}

	makeOffer := func(a ohlaoAccountKeyBaseline, pool *storage.OHLaoSupplyEntry, telemetryKnown bool, samples int) supplyOffer {
		o := supplyOffer{
			GroupID:        10,
			Upstream:       "vip",
			Pool:           pool,
			TelemetryKnown: telemetryKnown,
			Samples:        samples,
			ch:             storage.Channel{SiteURL: "https://up.example", Type: storage.ChannelTypeNewAPI},
		}
		o.classify(keys, map[int64]ohlaoAccountKeyBaseline{42: a}, now)
		o.Block = o.eligibility()
		return o
	}

	// Active but schedulable=false must never show "已在服务".
	if got := makeOffer(acct, nil, true, 12); got.Status != "bound" || got.Block != "已绑定 · 调度关闭" {
		t.Fatalf("schedulable=false: status=%q block=%q", got.Status, got.Block)
	}
	// Explicit cold standby pool entry + schedulable=false.
	if got := makeOffer(acct, &storage.OHLaoSupplyEntry{State: "ready", AccountID: 42}, true, 0); got.Status != "bound" || got.Block != "已绑定 · 冷备（未放量）" {
		t.Fatalf("cold standby: status=%q block=%q", got.Status, got.Block)
	}
	// Disabled account.
	disabled := acct
	disabled.Status = "disabled"
	if got := makeOffer(disabled, nil, true, 8); got.Status != "bound" || got.Block != "已绑定 · 账号未启用（disabled）" {
		t.Fatalf("disabled: status=%q block=%q", got.Status, got.Block)
	}
	// Active + schedulable + 0 recent traffic.
	live := acct
	live.Schedulable = true
	if got := makeOffer(live, nil, true, 0); got.Status != "bound" || got.Block != "可调度 · 近 24h 无流量" {
		t.Fatalf("idle schedulable: status=%q block=%q", got.Status, got.Block)
	}
	// Active + schedulable + telemetry unknown.
	if got := makeOffer(live, nil, false, 0); got.Status != "bound" || got.Block != "已绑定 · 可调度（近期统计未知）" {
		t.Fatalf("unknown telemetry: status=%q block=%q", got.Status, got.Block)
	}
	// Active + schedulable + active traffic.
	if got := makeOffer(live, nil, true, 5); got.Status != "bound" || got.Block != "已在服务" {
		t.Fatalf("serving: status=%q block=%q", got.Status, got.Block)
	}
}

func TestSub2DBPreflightAndRestrictedColumns(t *testing.T) {
	db, d, dsn := newAutopilotPostgresFixture(t)
	ctx := context.Background()

	// Add optional extra column and an unrelated column on accounts to verify explicit column queries do not touch unrelated columns.
	rateGuardExec(t, db, `alter table accounts add column extra jsonb default '{}', add column unrelated_secret text default 'hidden';`)
	report := inspectSub2DBPermissions(ctx, db)
	if !report.Connected || !report.OK || report.CheckedTables != len(sub2ReadPreflightSpecs) || len(report.Issues) != 0 {
		t.Fatalf("unexpected preflight baseline: %+v", report)
	}

	// Attempt restricted column-level PostgreSQL role verification when test role has CREATEROLE.
	schemaIdent := quotePGIdent(report.Schema)
	roleName := "ops_ro_col_test_" + time.Now().Format("150405")
	if _, err := db.ExecContext(ctx, `CREATE ROLE `+quotePGIdent(roleName)+` LOGIN PASSWORD 'ops_ro_test_pw'`); err == nil {
		t.Cleanup(func() {
			_, _ = db.Exec(`REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA ` + schemaIdent + ` FROM ` + quotePGIdent(roleName))
			_, _ = db.Exec(`REVOKE USAGE ON SCHEMA ` + schemaIdent + ` FROM ` + quotePGIdent(roleName))
			_, _ = db.Exec(`DROP ROLE IF EXISTS ` + quotePGIdent(roleName))
		})
		rateGuardExec(t, db, `
			GRANT USAGE ON SCHEMA `+schemaIdent+` TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (id, name, type, platform, status, schedulable, priority, concurrency, rate_multiplier, proxy_id, credentials, deleted_at, temp_unschedulable_until, rate_limit_reset_at, overload_until, extra, error_message) ON TABLE `+schemaIdent+`.accounts TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (account_id, group_id, priority) ON TABLE `+schemaIdent+`.account_groups TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (id, name, description, platform, rate_multiplier, sort_order, status, is_exclusive, subscription_type, deleted_at, model_allowlist) ON TABLE `+schemaIdent+`.groups TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (id, email, role, status, restrict_public_groups, deleted_at) ON TABLE `+schemaIdent+`.users TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (user_id, group_id, rate_multiplier, expires_at) ON TABLE `+schemaIdent+`.user_group_rate_multipliers TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (user_id, group_id) ON TABLE `+schemaIdent+`.user_allowed_groups TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (account_id, created_at, first_token_ms, stream, group_id, requested_model, model, user_id, subscription_id, billing_type, total_cost, actual_cost) ON TABLE `+schemaIdent+`.usage_logs TO `+quotePGIdent(roleName)+`;
			GRANT SELECT (account_id, status_code, created_at, error_type, error_message, upstream_error_message, upstream_error_detail, error_body) ON TABLE `+schemaIdent+`.ops_error_logs TO `+quotePGIdent(roleName)+`;
		`)
		if roDSN, ok := replacePGDSNUserPass(dsn, roleName, "ops_ro_test_pw"); ok {
			roDB, openErr := sql.Open("postgres", roDSN)
			if openErr == nil {
				defer roDB.Close()
				if roDB.PingContext(ctx) == nil {
					// Even though accounts.unrelated_secret is NOT granted, matrix + preflight must succeed!
					roReport := inspectSub2DBPermissions(ctx, roDB)
					if !roReport.OK {
						t.Fatalf("restricted role with required columns should pass preflight: %+v", roReport)
					}
					if _, matErr := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, roDB, defaultOHLaoAutopilotPolicy()); matErr != nil {
						t.Fatalf("restricted role matrix failed (to_jsonb regression?): %v", matErr)
					}
					// Now revoke SELECT on accounts(extra) and verify preflight pinpoints it with GRANT SQL.
					rateGuardExec(t, db, `REVOKE SELECT (extra) ON TABLE `+schemaIdent+`.accounts FROM `+quotePGIdent(roleName))
					deniedReport := inspectSub2DBPermissions(ctx, roDB)
					if deniedReport.OK || len(deniedReport.Issues) == 0 || deniedReport.MinimalGrantSQL == "" {
						t.Fatalf("expected missing_privilege report for accounts(extra), got %+v", deniedReport)
					}
				}
			}
		}
	}

	// Dropping a required table must always be reported by preflight.
	rateGuardExec(t, db, `drop table user_group_rate_multipliers`)
	afterDrop := inspectSub2DBPermissions(ctx, db)
	if afterDrop.OK || len(afterDrop.Issues) == 0 {
		t.Fatalf("expected preflight issue after dropping user_group_rate_multipliers: %+v", afterDrop)
	}
}

func replacePGDSNUserPass(rawDSN, user, pass string) (string, bool) {
	u, err := sql.Open("postgres", rawDSN)
	if err == nil {
		_ = u.Close()
	}
	parsed, err := urlParseForTest(rawDSN)
	if err != nil {
		return "", false
	}
	return parsed(user, pass), true
}
