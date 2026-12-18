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
