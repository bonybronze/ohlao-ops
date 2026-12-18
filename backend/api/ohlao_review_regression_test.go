package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
)

func TestReviewRejectsTruncatedUpstreamInventory(t *testing.T) {
	d := &Deps{ChannelSvc: &apiKeyChannelServiceStub{page: &connector.APIKeyPage{
		Items: []connector.APIKey{{ID: 1}}, Total: 100, Pages: 1,
	}}}
	if _, err := listAllChannelAPIKeys(context.Background(), d, 1); err == nil {
		t.Fatal("contradictory final page must never be used for deletion detection")
	}
	d.ChannelSvc = &apiKeyChannelServiceStub{page: &connector.APIKeyPage{
		Items: []connector.APIKey{{ID: 1}}, Total: 2, Pages: 2,
	}}
	if _, err := listAllChannelAPIKeys(context.Background(), d, 1); err == nil {
		t.Fatal("repeated pages must not look like a complete inventory")
	}
}

func TestReviewManualIntentBlocksRetryAndAutomaticWrites(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	a := storage.OHLaoAutopilotAction{Status: autopilotStatusPending, Title: "operator action", BeforeJSON: "{}"}
	if err := d.DB.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := beginOperatorAutopilotMutation(ctx, d.DB, &a, map[string]any{"priority": 61, "scope": "group"}); err != nil {
		t.Fatal(err)
	}
	var saved storage.OHLaoAutopilotAction
	if err := d.DB.First(&saved, a.ID).Error; err != nil || saved.Status != "applying" || saved.BeforeJSON == "{}" || saved.CanRollback {
		t.Fatalf("manual mutation became retryable or lost original state: %+v %v", saved, err)
	}
	if _, tripped := checkAutopilotBlastRadius(ctx, d.DB, defaultOHLaoAutopilotPolicy()); !tripped {
		t.Fatal("unknown manual result must freeze automatic mutations")
	}
	if _, err := reserveAutopilotMutation(ctx, d.DB, 2, 3, "set_priority", nil); err == nil {
		t.Fatal("automatic mutation allowed while manual outcome unknown")
	}
}

func TestAutopilotRecoveryUsesNetMarginHysteresis(t *testing.T) {
	p := defaultOHLaoAutopilotPolicy()
	p.Enabled = true
	p.Mode = autopilotModeStopLoss
	p.SellerDiscountFactorPct = 5
	p.RecoveryMarginPct = 10
	cost, nominalLoss, effectiveSpread := 0.4, -0.3, 0.1
	item := ohlaoRateMonitorItem{AccountID: 1, LocalGroupID: 10, LocalRatio: 0.5, Matched: true, ChannelMonitorEnabled: true,
		UpstreamRatio: &cost, EffectiveUpstreamRatio: &cost, Margin: &nominalLoss, EffectiveMargin: &effectiveSpread}
	state := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{item}, RecoveryNetMarginPct: 10, SellerDiscountPct: 5}
	if decideOHLaoRateGuardAction(false, true, state, 0.01) != ohlaoRateGuardActionRecover {
		t.Fatal("profitable discounted key should recover")
	}
	state.Observed[0].LocalRatio = 0.45 // positive absolute spread, but only 6.4% net margin
	if decideOHLaoRateGuardAction(false, true, state, 0.01) != ohlaoRateGuardActionNone {
		t.Fatal("must wait for the configured 10% net recovery margin")
	}
	if got := requiredAutopilotRecoveryRate(cost, 0.01, p); math.Abs(got-cost/(0.95*0.90)) > 1e-9 {
		t.Fatalf("net recovery price=%v", got)
	}
}

func TestRealCostBreakerRequiresComparableEvidence(t *testing.T) {
	now := time.Now()
	p := defaultOHLaoAutopilotPolicy()
	g := ohlaoRealChannelGroupBreakdown{TokenRequests: p.RealCostMinSamples, TokenOfficialCostUSD: p.RealCostMinSpendUSD,
		SampledKeyIDs: []int64{1}, LatestSampleAt: now.Add(-time.Minute)}
	if !realCostSurgeAutoConfirmed(g, p, now) {
		t.Fatal("fresh single-key token evidence must qualify")
	}
	for _, scenario := range []string{"media_count", "wrong_currency", "premium", "multiple_keys", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			bad := g
			switch scenario {
			case "media_count":
				bad.Requests = 50
				bad.TokenRequests = 1
			case "wrong_currency":
				bad.CapturedUpstreamQuota = 1000
				bad.TokenOfficialCostUSD = 0
			case "premium":
				bad.HasPremiumTieredRequests = true
			case "multiple_keys":
				bad.SampledKeyIDs = []int64{1, 2}
			case "stale":
				bad.LatestSampleAt = now.Add(-time.Hour)
			}
			if realCostSurgeAutoConfirmed(bad, p, now) {
				t.Fatal("uncertain billing attribution must remain advisory")
			}
		})
	}
}

func TestSamplePricingSeparatesRechargeConversionFromRateDrift(t *testing.T) {
	s := computeOHLaoSamplePricingSnapshot(ohlaoRealPricingExchangeRates{DefaultQuotaCNYRate: 1, LocalQuotaCNYRate: 1, OfficialUSDCNYRate: 7},
		[]storage.Channel{{ID: 1, DiscountRate: 0.5}}, ohlaoRealPricingInputs{GroupSamples: []ohlaoSampledGroupResult{{
			ChannelID: 1, GroupName: "token", NominalRatio: 0.2, SampledRequests: 10, TokenSampledRequests: 10,
			RawCapturedQuota: 2, CapturedUpstreamQuota: 1, OfficialCostUSD: 10, TokenRawQuota: 2,
			TokenCapturedQuota: 1, TokenOfficialCostUSD: 10, TokenNominalQuota: 2, TokenExpectedQuota: 1,
		}}})
	g := s.Channels[0].Groups[0]
	if g.RealUpstreamRatio == nil || math.Abs(*g.RealUpstreamRatio-0.2) > 1e-6 || g.RatioDriftPct == nil || *g.RatioDriftPct != 0 {
		t.Fatalf("recharge conversion produced fictitious rate drift: %+v", g)
	}
	if g.EffectiveRealRatio == nil || math.Abs(*g.EffectiveRealRatio-0.05) > 1e-6 || s.Channels[0].RealCostCNY != 0.5 {
		t.Fatalf("cash discount applied incorrectly: %+v", g)
	}
	if s.Channels[0].RatioDriftPct == nil || *s.Channels[0].RatioDriftPct != 0 {
		t.Fatal("channel rate drift must use original units too")
	}
}

func TestAutopilotIntentSurvivesUnknownOutcomeAndRollbackBudget(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	id, err := reserveAutopilotMutation(ctx, d.DB, 12, 9, "set_priority", map[string]any{"priority": 41, "scope": "group"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reserveAutopilotMutation(ctx, d.DB, 13, 9, "set_priority", nil); err == nil {
		t.Fatal("unknown earlier outcome must freeze following writes")
	}
	var a storage.OHLaoAutopilotAction
	if err := d.DB.First(&a, id).Error; err != nil || a.BeforeJSON == "{}" || a.CanRollback {
		t.Fatalf("intent lost rollback evidence or claims success: %+v %v", a, err)
	}
	if err := d.DB.Model(&a).Updates(map[string]any{"status": autopilotStatusRolledBack}).Error; err != nil {
		t.Fatal(err)
	}
	used, _ := checkAutopilotBlastRadius(ctx, d.DB, defaultOHLaoAutopilotPolicy())
	if used != 1 {
		t.Fatal("rollback must not replenish the mutation blast budget")
	}
	if _, tripped := checkAutopilotBlastRadius(ctx, nil, defaultOHLaoAutopilotPolicy()); !tripped {
		t.Fatal("missing audit database must freeze writes")
	}
}

func newAutopilotPostgresFixture(t *testing.T) (*sql.DB, *Deps, string) {
	t.Helper()
	db, _, dsn := newRateGuardPostgresFixture(t)
	rateGuardExec(t, db, `
		alter table accounts add column type text default 'apikey', add column platform text default 'openai',
		 add column credentials jsonb default '{"base_url":"https://a.example","api_key":"test-key","model_mapping":{"gpt-test":"gpt-test"}}',
		 add column concurrency integer default 10, add column priority bigint default 80,
		 add column rate_multiplier double precision default 0.1, add column proxy_id bigint,
		 add column error_message text, add column rate_limit_reset_at timestamptz, add column overload_until timestamptz;
		create table groups(id bigint primary key,name text,platform text default 'openai',status text default 'active',rate_multiplier double precision,description text,sort_order integer default 0,deleted_at timestamptz);
		create table channels(id bigint primary key,name text);
		create table channel_groups(group_id bigint,channel_id bigint);
		create table usage_logs(account_id bigint,created_at timestamptz,first_token_ms bigint,stream boolean,group_id bigint,requested_model text,model text,user_id bigint,subscription_id bigint,billing_type int default 0,total_cost numeric,actual_cost numeric);
 alter table groups add column model_allowlist jsonb default '{}',add column subscription_type text default 'standard',add column is_exclusive boolean default false;
 create table users(id bigint primary key,email text default 'test@example.net',role text default 'user',status text default 'active',deleted_at timestamptz,restrict_public_groups boolean default false);
 create table user_allowed_groups(user_id bigint,group_id bigint);
 create table user_group_rate_multipliers(user_id bigint,group_id bigint,rate_multiplier numeric,expires_at timestamptz);
		create table ops_error_logs(account_id bigint,created_at timestamptz,status_code integer,error_type text,error_message text,upstream_error_message text,upstream_error_detail text,error_body text);
	`)
	return db, openTestSQLiteGorm(t), dsn
}

func TestReviewPostgresDeletedGroupsExcludedFromActualQueries(t *testing.T) {
	db, _, _ := newAutopilotPostgresFixture(t)
	rateGuardExec(t, db, `
		insert into accounts(id,name) values(1,'mixed'),(2,'deleted-only'),(3,'ungrouped');
		insert into groups(id,name,rate_multiplier,deleted_at) values(10,'live',0.2,null),(20,'deleted',9,now());
		insert into account_groups values(1,10,11),(1,20,12),(2,20,13);
		insert into usage_logs(account_id,created_at,first_token_ms) values(1,now(),100),(2,now(),100),(3,now(),100);
	`)
	ctx := context.Background()
	baselines, err := loadOHLaoAccountKeyBaselines(ctx, db)
	if err != nil || len(baselines) != 3 {
		t.Fatalf("baselines=%+v %v", baselines, err)
	}
	for _, a := range baselines {
		want := 0
		if a.ID == 1 {
			want = 1
		}
		if len(a.GroupRates) != want {
			t.Fatalf("deleted group leaked into baseline: %+v", a)
		}
	}
	scheduler, total, err := loadOHLaoSchedulerAccounts(ctx, db, "", 10)
	if err != nil || total != 3 || len(scheduler) != 3 {
		t.Fatalf("scheduler=%+v %d %v", scheduler, total, err)
	}
	for _, a := range scheduler {
		for _, g := range a.Groups {
			if g == "deleted" {
				t.Fatal("deleted group leaked into scheduler")
			}
		}
	}
	hot, err := loadOHLaoHotAccounts(ctx, db, ohlaoRuntimeWindow{Start: time.Now().Add(-time.Hour), End: time.Now().Add(time.Hour)}, nil)
	if err != nil || len(hot) != 3 {
		t.Fatalf("hot accounts=%+v %v", hot, err)
	}
	for _, a := range hot {
		for _, g := range a.Groups {
			if g == "deleted" {
				t.Fatal("deleted group leaked into runtime")
			}
		}
	}
}

func TestReviewPostgresGroupPriorityAndTransactionalProjection(t *testing.T) {
	db, d, _ := newAutopilotPostgresFixture(t)
	rateGuardExec(t, db, `insert into accounts(id,name,priority,rate_multiplier) values(1,'cheap',1,0.1),(2,'expensive',99,0.2);
		insert into groups(id,name,rate_multiplier) values(10,'main',0.5),(20,'other',0.5);
		insert into account_groups values(1,10,90),(1,20,7),(2,10,10);`)
	ctx := context.Background()
	m, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, db, defaultOHLaoAutopilotPolicy())
	if err != nil || len(m) != 2 || !m[0].PriorityInverted {
		t.Fatalf("matrix must use group priority: %+v %v", m, err)
	}
	writer := sub2api.NewWriter(sub2api.WriterConfig{Mode: "api", OpenDB: func(context.Context) (*sql.DB, error) { return db, nil }, Outbox: func(ctx context.Context, tx *sql.Tx, id int64, payload any) error {
		return enqueueOHLaoSchedulerAccountChanged(ctx, tx, id, payload)
	}})
	if err := setAutopilotGroupPriority(ctx, writer, 1, 10, 10, "test"); err != nil {
		t.Fatal(err)
	}
	var global, other, changed, outbox int
	if err := db.QueryRow(`select priority,(select priority from account_groups where account_id=1 and group_id=20),(select priority from account_groups where account_id=1 and group_id=10),(select count(*) from scheduler_outbox where payload->'group_ids' @> '[10]'::jsonb) from accounts where id=1`).Scan(&global, &other, &changed, &outbox); err != nil {
		t.Fatal(err)
	}
	if global != 1 || other != 7 || changed != 10 || outbox != 1 {
		t.Fatalf("group scope/projection violated: %d %d %d %d", global, other, changed, outbox)
	}
	if err := setAutopilotGroupPriority(ctx, writer, 1, 10, 90, "rollback"); err != nil {
		t.Fatal(err)
	}
	// The projection failure must roll the priority update back in PostgreSQL.
	broken := sub2api.NewWriter(sub2api.WriterConfig{Mode: "api", OpenDB: func(context.Context) (*sql.DB, error) { return db, nil }, Outbox: func(context.Context, *sql.Tx, int64, any) error { return context.DeadlineExceeded }})
	if err := setAutopilotGroupPriority(ctx, broken, 1, 10, 10, "fail"); err == nil {
		t.Fatal("projection error was swallowed")
	}
	if err := db.QueryRow(`select priority from account_groups where account_id=1 and group_id=10`).Scan(&changed); err != nil || changed != 90 {
		t.Fatalf("failed projection changed live priority: %d %v", changed, err)
	}
}

func TestReviewPostgresInvalidatedKeyRespectsManualPauseRotationAndLocks(t *testing.T) {
	db, d, _ := newAutopilotPostgresFixture(t)
	rateGuardExec(t, db, `insert into accounts(id,name) values(1,'account'); insert into groups(id,name,rate_multiplier)values(10,'main',0.5);insert into account_groups values(1,10,19);`)
	previous := openChannelKeysSubDB
	openChannelKeysSubDB = func(context.Context) (*sql.DB, error) { return db, nil }
	t.Cleanup(func() { openChannelKeysSubDB = previous })
	accounts, err := loadChannelKeyAccountRows(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[int64]string{1: autopilotAccountIdentity(accounts[0].Baseline)})
	snap := storage.OHLaoUpstreamKeySnapshot{ChannelID: 1, UpstreamKeyID: 99, LinkedCredentialsJSON: string(raw)}
	ctx := context.Background()
	for _, scenario := range []string{"manual_pause", "rotated", "locked", "exempt"} {
		t.Run(scenario, func(t *testing.T) {
			rateGuardExec(t, db, `update accounts set schedulable=true,credentials=jsonb_set(credentials,'{api_key}','"test-key"') where id=1`)
			switch scenario {
			case "manual_pause":
				rateGuardExec(t, db, `update accounts set schedulable=false where id=1`)
			case "rotated":
				rateGuardExec(t, db, `update accounts set credentials=jsonb_set(credentials,'{api_key}','"rotated-key"') where id=1`)
			case "locked":
				until := time.Now().Add(time.Hour)
				if err := d.DB.Create(&storage.OHLaoGroupSupplyContract{GroupID: 10, OperatorLockedUntil: &until}).Error; err != nil {
					t.Fatal(err)
				}
				defer d.DB.Delete(&storage.OHLaoGroupSupplyContract{}, 10)
			case "exempt":
				if err := d.DB.Create(&storage.OHLaoRateGuardAccountExemption{AccountID: 1}).Error; err != nil {
					t.Fatal(err)
				}
				defer d.DB.Where("account_id = ?", 1).Delete(&storage.OHLaoRateGuardAccountExemption{})
			}
			if a, err := invalidatedAutopilotAccount(ctx, d, snap, 1); err != nil || a != nil {
				t.Fatalf("protected account became auto-pause eligible: %+v %v", a, err)
			}
		})
	}
	rateGuardExec(t, db, `update accounts set schedulable=true,credentials=jsonb_set(credentials,'{api_key}','"test-key"') where id=1`)
	count := 0
	handleInvalidatedUpstreamKey(ctx, d, newRateGuardTestWriter(db), defaultOHLaoAutopilotPolicy(), true, snap, []int64{1}, "expired", &count)
	handleInvalidatedUpstreamKey(ctx, d, newRateGuardTestWriter(db), defaultOHLaoAutopilotPolicy(), true, snap, []int64{1}, "expired", &count)
	if count != 1 {
		t.Fatalf("invalid key repeatedly paused or failed to pause: count=%d", count)
	}
}

func TestReviewPostgresDisabledAutopilotOnlyProducesAdvice(t *testing.T) {
	db, d, dsn := newAutopilotPostgresFixture(t)
	t.Setenv("SUB2API_DATABASE_DSN", dsn)
	t.Cleanup(CloseExternalDatabases)
	d.ChannelSvc = &apiKeyChannelServiceStub{}
	rateGuardExec(t, db, `insert into accounts(id,name,rate_multiplier) values(1,'cheap',0.1),(2,'expensive',0.3);
		insert into groups(id,name,rate_multiplier)values(10,'main',0.5);
		insert into account_groups values(1,10,90),(2,10,10);`)
	ctx := context.Background()
	for _, mode := range []string{autopilotModeStopLoss, autopilotModeObserve} {
		p := defaultOHLaoAutopilotPolicy()
		p.Mode = mode
		p.Enabled = mode == autopilotModeObserve
		p.RealCostBreakerEnabled = false
		if _, err := saveOHLaoAutopilotPolicy(ctx, d.DB, p); err != nil {
			t.Fatal(err)
		}
		res, err := RunOHLaoAutopilotCycle(ctx, d, "test")
		if err != nil || res.AutoAppliedCount != 0 {
			t.Fatalf("disabled/observe cycle mutated upstream: %+v %v", res, err)
		}
		var count int64
		if err := d.DB.Model(&storage.OHLaoAutopilotAction{}).Where("status = ?", autopilotStatusPending).Count(&count).Error; err != nil || count == 0 {
			t.Fatalf("monitor-only cycle lost advisory findings: %d %v", count, err)
		}
		var priority int
		if err := db.QueryRow(`select priority from account_groups where account_id=1 and group_id=10`).Scan(&priority); err != nil || priority != 90 {
			t.Fatalf("disabled/observe mode changed priority: %d %v", priority, err)
		}
	}
	// Even exemption recovery must remain read-only when execution is disabled.
	if err := d.DB.Create(&storage.OHLaoRateGuardGroupPause{AccountID: 1, GroupID: 10, Priority: 90, PausedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&storage.OHLaoRateGuardAccountExemption{AccountID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	rateGuardExec(t, db, `delete from account_groups where account_id=1 and group_id=10`)
	if err := RunOHLaoRateMarginGuard(ctx, d); err != nil {
		t.Fatal(err)
	}
	var restored int
	if err := db.QueryRow(`select count(*) from account_groups where account_id=1 and group_id=10`).Scan(&restored); err != nil || restored != 0 {
		t.Fatalf("observation mode unexpectedly restored an assignment: %d %v", restored, err)
	}
}
