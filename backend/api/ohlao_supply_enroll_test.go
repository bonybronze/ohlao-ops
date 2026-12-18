package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type timeoutStandbyAdmin struct {
	channelKeysAdminStub
	onImport func(sub2api.CreateAccountRequest)
}

func (a *timeoutStandbyAdmin) ImportStandby(_ context.Context, req sub2api.CreateAccountRequest, _ string) error {
	a.onImport(req)
	return context.DeadlineExceeded
}

// Sub2API is the sales gateway. Only the upstream uses NewAPI's key format.
func TestSupplyPostgresNewAPIToSub2Standby(t *testing.T) {
	db, d, dsn := newAutopilotPostgresFixture(t)
	t.Setenv("SUB2API_DATABASE_DSN", dsn)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	t.Cleanup(sub2DBPool.Close)
	rateGuardExec(t, db, `insert into groups(id,name,rate_multiplier) values(10,'openai',1);`)
	for _, v := range []any{
		&storage.OHLaoGroupSupplyContract{GroupID: 10, GroupName: "openai", Platform: "openai", RequiredModelsJSON: `["model-alpha"]`},
		&storage.Channel{ID: 7, Name: "source", Type: storage.ChannelTypeNewAPI, SiteURL: "https://up.example", DiscountRate: 1},
		&storage.RateSnapshot{ChannelID: 7, ModelName: "vip", Ratio: .1, LastSeenAt: time.Now()},
		&storage.UpstreamModel{ChannelID: 7, GroupName: "vip", ModelName: "model-alpha", BillingKind: storage.BillingKindToken, FetchedAt: time.Now()},
	} {
		if err := d.DB.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &channelKeysSvcStub{}
	svc.groups = []connector.APIKeyGroup{{Name: "vip", Ratio: .1}}
	d.ChannelSvc = svc
	creates, imports := 0, 0
	svc.createFn = func(req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
		creates++
		svc.keysByQuery = []connector.APIKey{{ID: 22, Name: req.Name, Group: req.Group, Status: "active", Key: "synthetic-key", UnlimitedQuota: true}}
		return nil, context.DeadlineExceeded
	}
	admin := &timeoutStandbyAdmin{onImport: func(req sub2api.CreateAccountRequest) {
		imports++
		if len(req.GroupIDs) != 0 || req.Credentials["api_key"] != "sk-synthetic-key" {
			t.Fatal("incorrect standby import")
		}
		raw, err := json.Marshal(req.Credentials)
		if err != nil {
			t.Fatal(err)
		}
		rateGuardExec(t, db, `insert into accounts(id,name,credentials) values (23,'standby',$1::jsonb)`, string(raw))
	}}
	old := resolveChannelKeysAdminClient
	resolveChannelKeysAdminClient = func(context.Context, *Deps) (sub2api.AccountAdminClient, string, error) {
		return admin, "https://gateway.example", nil
	}
	t.Cleanup(func() { resolveChannelKeysAdminClient = old })
	router := gin.New()
	registerOHLao(router.Group("/api"), d)
	post := func(action string, in any, want int) []byte {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/api/ohlao/autopilot/supply/"+action, bytes.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s HTTP %d: %s", action, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	preview := func(known map[string]string) []supplyOffer {
		t.Helper()
		var result struct {
			Data struct{ Offers []supplyOffer }
		}
		if err := json.Unmarshal(post("preview", gin.H{"group_id": 10, "known": known}, 200), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data.Offers
	}
	first := preview(nil)
	if len(first) != 1 || first[0].Status != "new_key" || first[0].Block != "" {
		t.Fatalf("unexpected preview: %+v", first)
	}
	o := first[0]
	if len(preview(map[string]string{o.Source: o.Revision})) != 0 {
		t.Fatal("unchanged inventory returned a diff")
	}
	consent := supplyConsent{GroupID: 10, ChannelID: 7, Source: o.Source, Revision: o.Revision, MaxCost: o.Cost}
	post("enroll", consent, 409)
	if creates != 0 || imports != 0 {
		t.Fatal("wrote without consent")
	}
	consent.CreateKey, consent.CreateAccount, consent.KeyQuota = true, true, 10
	post("enroll", consent, 200)
	again := preview(nil)
	if len(again) != 1 || again[0].Pool == nil || again[0].Pool.State != "ready" || again[0].Pool.AccountID != 23 {
		t.Fatal("readback did not reconcile timed-out writes")
	}
	consent.Revision = again[0].Revision
	post("enroll", consent, 200)
	post("withdraw", consent, 200)
	var retained, serving int
	if err := db.QueryRow(`select (select count(*) from accounts where id=23),(select count(*) from account_groups where account_id=23)`).Scan(&retained, &serving); err != nil {
		t.Fatal(err)
	}
	var entry storage.OHLaoSupplyEntry
	if err := d.DB.Where("source=?", o.Source).First(&entry).Error; err != nil {
		t.Fatal(err)
	}
	if entry.State != "withdrawn" || creates != 1 || imports != 1 || retained != 1 || serving != 0 || len(svc.deletedIDs) != 0 {
		t.Fatalf("withdrawal=%s creates=%d imports=%d retained=%d serving=%d", entry.State, creates, imports, retained, serving)
	}
}
