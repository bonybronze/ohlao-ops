package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInstanceRoleBootstrapAndWriteGuards(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "")
	d, _, _ := newQuickBootstrapTestDeps(t)
	pool := storage.OwnedSite{Name: "Pool", URL: "https://same.example/api/status", SiteKind: "newapi", SiteRole: "pool", Enabled: true}
	if err := d.OwnedSites.Create(&pool); err != nil {
		t.Fatal(err)
	}
	if !ensureBootstrapOwnedSite(d, "https://same.example", "主站", "newapi") {
		t.Fatal("pool blocked bootstrap")
	}
	attachBootstrapNewAPICredentials(d, "https://same.example", "1", "", "mock-token")
	sites, err := d.OwnedSites.List()
	if err != nil || len(sites) != 2 {
		t.Fatalf("sites: %v", err)
	}
	var primary storage.OwnedSite
	for _, s := range sites {
		if s.ID == pool.ID && s.CollectorSecretCipher != "" {
			t.Fatal("pool received primary credentials")
		}
		if activeNewAPISite(&s) {
			primary = s
		}
	}
	if primary.CollectorSecretCipher == "" || !ownedSiteIsPool(&storage.OwnedSite{Name: "NewAPI 号池", SiteKind: "newapi"}) {
		t.Fatal("incorrect instance selection")
	}
	router := gin.New()
	g := router.Group("/api", guardInstanceWrites(d))
	registerOwnedSites(g, d)
	g.POST("/ohlao/autopilot/run", func(c *gin.Context) { c.Status(204) })
	post := func(path, target string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api"+path, strings.NewReader(`{"status":1}`))
		req.Header.Set("X-OPS-Instance", target)
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
	}
	path := func(id uint) string { return fmt.Sprintf("/owned-sites/%d/newapi/channels/1/status", id) }
	post(path(pool.ID), ownedInstanceID(pool.ID), 400)
	post(path(primary.ID), "main", 409)
	post("/ohlao/autopilot/run", "", 409)
	post("/ohlao/autopilot/run", "main", 409)
	post("/ohlao/autopilot/run", ownedInstanceID(primary.ID), 409)
	t.Setenv("SUB2API_DATABASE_DSN", "postgres://example.invalid/test")
	post("/ohlao/autopilot/run", "main", 204)
	primary.Enabled = false
	if err := d.OwnedSites.Update(&primary); err != nil {
		t.Fatal(err)
	}
	post(path(primary.ID), ownedInstanceID(primary.ID), 400)
}

func TestPoolBindingPrecedenceAndConflicts(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "postgres://example.invalid/test")
	d, _, _ := newQuickBootstrapTestDeps(t)
	sites := []storage.OwnedSite{{ID: 1, Name: "a", SiteRole: "pool", URL: "https://same.example"}, {ID: 2, Name: "b", SiteRole: "pool", URL: "https://same.example"}, {ID: 3, Name: "c", SiteRole: "pool", URL: "https://other.example", GatewayBindings: []storage.PoolGatewayBinding{{InstanceID: "main", TargetID: 6}}}}
	if err := d.OwnedSites.Create(&sites[2]); err != nil {
		t.Fatal(err)
	}
	stored, err := d.OwnedSites.FindByID(3)
	if err != nil || len(stored.GatewayBindings) != 1 {
		t.Fatal("bindings were not persisted")
	}
	if err = validatePoolBindings(d, &storage.OwnedSite{SiteRole: "pool", GatewayBindings: stored.GatewayBindings}); err == nil {
		t.Fatal("duplicate accepted")
	}
	if ok, err := newPoolMatcher("main", 1, sites).match(6, sites[0].URL); err != nil || ok {
		t.Fatal("legacy match overrode explicit binding")
	}
	if _, err := newPoolMatcher("main", 2, sites).match(7, sites[0].URL); err == nil {
		t.Fatal("ambiguity ignored")
	}
	if ok, err := newPoolMatcher("main", 3, sites).match(7, sites[0].URL); err != nil || ok {
		t.Fatal("unrelated conflict")
	}
}

func TestOverviewDailyEvidenceOnceAndPending(t *testing.T) {
	sites := []storage.OwnedSite{{SiteRole: "pool", Enabled: true, GatewayBindings: []storage.PoolGatewayBinding{
		{InstanceID: "main", ChannelID: 1, TargetID: 1, UpstreamKeyID: 10}, {InstanceID: "site:2", ChannelID: 1, TargetID: 1, UpstreamKeyID: 20},
		{InstanceID: "main", ChannelID: 1, TargetID: 2, UpstreamKeyID: 30}, {InstanceID: "site:2", ChannelID: 1, TargetID: 2, UpstreamKeyID: 30},
	}}}
	instances := map[string]*storage.OwnedSite{"main": nil, "site:2": {ID: 2}}
	days := []storage.ChannelCostDaily{{ChannelID: 1, CostDate: "a", Cost: 12}, {ChannelID: 1, CostDate: "b", Cost: 8}}
	usage := []keyDayCost{{1, "a", 10, 4}, {1, "a", 20, 6}, {1, "a", 30, 2}, {1, "b", 10, 2}, {1, "c", 20, 4}, {2, "a", 9, 1}}
	got := attributeOverviewCosts(sites, instances, []storage.Channel{{ID: 1, DiscountRate: 0.5}}, days, usage)
	if got.Recorded != 13 || got.assigned["main"] != 2 || got.assigned["site:2"] != 5 || got.Pending != 6 || got.PendingDays != 3 {
		t.Fatalf("incorrect totals: %+v", got)
	}
}

func TestInstanceMatrixPostgres(t *testing.T) {
	db, _, dsn := newRateGuardPostgresFixture(t)
	rateGuardExec(t, db, `alter table accounts add column credentials jsonb;
    create table users(id bigint primary key,email text);
    create table usage_logs(account_id bigint, created_at timestamptz, actual_cost numeric, user_id bigint, subscription_id bigint);
    insert into accounts(id,name) values(7,'Test Sub2');
    insert into usage_logs values (7,now()-interval '1 minute',7.5,1,null),(7,now()-interval '1 minute',99,1,6);`)
	opsDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := opsDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	if err = opsDB.AutoMigrate(&storage.OwnedSite{}, &storage.OHLaoBusinessAttribution{}, &storage.OwnedPoolAccountCost{}, &storage.ChannelCostDaily{}, &storage.ChannelUsageRecord{}, &storage.Channel{}); err != nil {
		t.Fatal(err)
	}
	defer sub2DBPool.Close()
	ctx := context.Background()
	start := time.Now().Add(-time.Hour)
	end := time.Now().Add(time.Hour)
	r := ohlaoBillingRange{Start: start, End: end, StartLabel: start.Format("2006-01-02"), EndLabel: end.Format("2006-01-02")}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var payload any
		switch req.URL.Path {
		case "/api/status":
			payload = gin.H{"quota_per_unit": 100}
		case "/api/channel/":
			payload = gin.H{"items": []gin.H{{"id": 7, "name": "Test NewAPI"}}, "total": 1}
		case "/api/user/":
			payload = gin.H{"items": []gin.H{{"id": 1, "role": 100}, {"id": 2, "role": 1}}, "total": 2}
		case "/api/log/":
			rows := []gin.H{}
			if req.URL.Query().Get("type") == "2" {
				rows = []gin.H{{"id": 1, "user_id": 1, "created_at": start.Unix() + 1, "quota": 9000, "channel_id": 7}, {"id": 2, "user_id": 2, "created_at": start.Unix() + 2, "quota": 425, "channel_id": 7}}
			}
			payload = gin.H{"items": rows, "total": len(rows)}
		default:
			http.NotFound(w, req)
			return
		}
		_ = json.NewEncoder(w).Encode(gin.H{"success": true, "data": payload})
	}))
	defer mock.Close()
	d, _, _ := newQuickBootstrapTestDeps(t)
	d.DB = opsDB
	d.OwnedSites = storage.NewOwnedSites(opsDB)
	d.Channels = storage.NewChannels(opsDB)
	enc, err := d.Cipher.Encrypt("1:mock-token")
	if err != nil {
		t.Fatal(err)
	}
	primary := storage.OwnedSite{Name: "NewAPI", URL: mock.URL, SiteRole: "site", SiteKind: "newapi", Enabled: true, CollectorSecretCipher: enc}
	if err = d.OwnedSites.Create(&primary); err != nil {
		t.Fatal(err)
	}
	newID := ownedInstanceID(primary.ID)
	pool := storage.OwnedSite{Name: "Pool", URL: "https://pool.invalid", SiteRole: "pool", Enabled: true, CollectorEnabled: true}
	if err = d.OwnedSites.Create(&pool); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"newapi", "sub2api", "dual"} {
		for _, kind := range []string{"newapi", "sub2api", "custom"} {
			t.Run(mode+"_"+kind, func(t *testing.T) {
				primary.Enabled = mode != "sub2api"
				if err := d.OwnedSites.Update(&primary); err != nil {
					t.Fatal(err)
				}
				pool.SiteKind = kind
				pool.GatewayBindings = nil
				t.Setenv("SUB2API_DATABASE_DSN", "")
				if mode != "newapi" {
					t.Setenv("SUB2API_DATABASE_DSN", dsn)
					if effectiveSub2APIDSN() != dsn {
						t.Fatal("runtime endpoint override redirected the isolated PostgreSQL fixture")
					}
					pool.GatewayBindings = append(pool.GatewayBindings, storage.PoolGatewayBinding{InstanceID: "main", TargetID: 7})
				}
				if primary.Enabled {
					pool.GatewayBindings = append(pool.GatewayBindings, storage.PoolGatewayBinding{InstanceID: newID, TargetID: 7})
				}
				if err := validatePoolBindings(d, &pool); err != nil {
					t.Fatal(err)
				}
				if err := d.OwnedSites.Update(&pool); err != nil {
					t.Fatal(err)
				}
				if mode == "dual" {
					if _, err := loadScopedPoolBilling(ctx, d, &pool, "", r); err == nil {
						t.Fatal("implicit dual target")
					}
				}
				for _, binding := range pool.GatewayBindings {
					id := binding.InstanceID
					target := id
					if mode != "dual" {
						target = ""
					}
					ledger, err := collectOwnedPoolAccountLedger(ctx, d, &pool, r, target)
					if err != nil {
						t.Fatal(err)
					}
					want := 4.25
					if id == "main" {
						want = 7.5
					}
					s := ledger.Summary
					if s.GatewayInstanceID != id || s.GatewayBilledCost != want || s.GatewayRequests != 1 || s.GatewayRangeOnly != (id != "main") {
						t.Fatalf("target %s: %+v", id, s)
					}
				}
			})
		}
	}
}

func TestInstanceOverviewUnavailableStationDoesNotErasePeer(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "")
	d, _, _ := newQuickBootstrapTestDeps(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := gin.H{"items": []gin.H{}}
		switch r.URL.Path {
		case "/api/status":
			payload = gin.H{"quota_per_unit": 100}
		case "/api/user/":
			payload = gin.H{"items": []gin.H{{"id": 1, "role": 1}}}
		case "/api/log/":
			if r.URL.Query().Get("type") == "2" {
				payload = gin.H{"items": []gin.H{{"id": 1, "user_id": 1, "quota": 250, "created_at": time.Now().Add(-24 * time.Hour).Unix()}}}
			}
		}
		_ = json.NewEncoder(w).Encode(gin.H{"success": true, "data": payload})
	}))
	defer server.Close()
	t.Setenv("NEWAPI_DATABASE_DSN", "")
	token, err := d.Cipher.Encrypt("1:mock-token")
	if err != nil {
		t.Fatal(err)
	}
	for i, cred := range []string{"", token} {
		s := storage.OwnedSite{Name: fmt.Sprintf("station-%d", i), SiteRole: "site", SiteKind: "newapi", Enabled: true, URL: server.URL, CollectorSecretCipher: cred}
		if err = d.OwnedSites.Create(&s); err != nil {
			t.Fatal(err)
		}
	}
	yesterday := time.Now().Add(-24 * time.Hour).In(ohlaoBillingLocation()).Format("2006-01-02")
	if err = d.DB.Create(&storage.ChannelCostDaily{ChannelID: 9, CostDate: yesterday, Cost: 4}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	registerOwnedSites(router.Group("/api"), d)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/instances/overview?range=yesterday", nil))
	var body struct {
		Data struct {
			Instances []instanceTotals `json:"instances"`
			Costs     *overviewCosts   `json:"costs"`
		} `json:"data"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	rows := body.Data.Instances
	if len(rows) != 2 || rows[0].Revenue != nil || rows[1].Revenue == nil || *rows[1].Revenue != 2.5 || rows[1].Requests != 1 || body.Data.Costs == nil || body.Data.Costs.Pending != 4 {
		t.Fatalf("wrong partial overview: %s", w.Body.String())
	}
}
