package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestParseNewAPISiteCredentialModes(t *testing.T) {
	site := &storage.OwnedSite{URL: "https://newapi.example.com/api/status"}

	c1 := parseNewAPISiteCredential(site, `{"mode":"api","user_id":"1","access_token":"tok123"}`, "")
	if c1.Mode != "api" || c1.UserID != "1" || c1.AccessToken != "tok123" || c1.BaseURL != "https://newapi.example.com" {
		t.Fatalf("json api cred = %+v", c1)
	}

	c2 := parseNewAPISiteCredential(site, "42:my-secret-token", "")
	if c2.Mode != "api" || c2.UserID != "42" || c2.AccessToken != "my-secret-token" {
		t.Fatalf("shorthand cred = %+v", c2)
	}

	c3 := parseNewAPISiteCredential(site, "postgres://user:pass@127.0.0.1:5432/newapi?sslmode=disable", "")
	if c3.Mode != "db" || !strings.HasPrefix(c3.DSN, "postgres://") {
		t.Fatalf("dsn cred = %+v", c3)
	}

	t.Setenv("NEWAPI_DATABASE_DSN", "postgres://env:pass@127.0.0.1:5432/newapi")
	c4 := parseNewAPISiteCredential(site, "", "")
	if c4.Mode != "db" || c4.DSN != "postgres://env:pass@127.0.0.1:5432/newapi" {
		t.Fatalf("env fallback cred = %+v", c4)
	}
	// When per-site API cred is present, env DSN must NOT override it.
	c5 := parseNewAPISiteCredential(site, "1:per-site-token", "")
	if c5.Mode != "api" || c5.DSN != "" {
		t.Fatalf("per-site cred should override env DSN: %+v", c5)
	}

	// Hybrid credential carries both Admin API and PostgreSQL read-only DSN.
	c6 := parseNewAPISiteCredential(site, `{"mode":"hybrid","user_id":"1","access_token":"tok123","dsn":"postgres://ro:pass@127.0.0.1:5432/newapi?sslmode=disable"}`, "")
	if c6.Mode != "hybrid" || !c6.HasAPI() || !c6.HasDB() || c6.AuthKind() != "token" {
		t.Fatalf("hybrid cred = %+v", c6)
	}
	if canWrite, reason := canWriteNewAPISite(c6); !canWrite || reason != "" {
		t.Fatalf("hybrid cred should remain writable, got canWrite=%v reason=%q", canWrite, reason)
	}
	if canWrite, _ := canWriteNewAPISite(c3); canWrite {
		t.Fatalf("pure db cred should not allow remote gateway writes")
	}

	// Incremental merge: adding DSN preserves existing Admin API; clearing DB reverts to API-only; clearing API reverts to DB-only.
	merged := mergeNewAPISiteSecret(`{"mode":"api","user_id":"1","access_token":"tok123"}`, `{"dsn":"postgres://ro:pass@127.0.0.1:5432/newapi"}`, false, false)
	mc := parseNewAPISiteCredential(site, merged, "")
	if mc.Mode != "hybrid" || mc.AccessToken != "tok123" || mc.UserID != "1" || mc.DSN != "postgres://ro:pass@127.0.0.1:5432/newapi" {
		t.Fatalf("merged hybrid cred = %+v", mc)
	}
	dbOnly := mergeNewAPISiteSecret(merged, "", true, false)
	if dc := parseNewAPISiteCredential(site, dbOnly, ""); dc.Mode != "db" || dc.HasAPI() || !dc.HasDB() {
		t.Fatalf("cleared api should leave db-only: %+v", dc)
	}
	apiOnly := mergeNewAPISiteSecret(merged, "", false, true)
	if ac := parseNewAPISiteCredential(site, apiOnly, ""); ac.Mode != "api" || !ac.HasAPI() || ac.HasDB() {
		t.Fatalf("cleared db should leave api-only: %+v", ac)
	}
}

func TestOwnedSiteNewAPIAdminSnapshotActionsAndPool(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newAPISiteSessionCache.Lock()
	newAPISiteSessionCache.items = make(map[string]newAPICachedSession)
	newAPISiteSessionCache.Unlock()

	var toggledChannelStatus int64
	var testedChannel bool
	var refreshedBalance bool

	mockNewAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/status":
			_, _ = w.Write([]byte(`{"success":true,"data":{"quota_per_unit":500000,"version":"v1.0.0-rc.52"}}`))
		case r.URL.Path == "/api/user/login" && r.Method == http.MethodPost:
			http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "rf-1"})
			_, _ = w.Write([]byte(`{"success":true,"data":{"access_token":"eyJhbGciOiJIUzI1NiJ9.payload.sig","access_expires_at":2099999999,"user":{"id":1,"username":"root"}}}`))
		case r.URL.Path == "/api/channel/" && r.Method == http.MethodGet:
			if r.Header.Get("Authorization") != "Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig" || r.Header.Get("New-Api-User") != "1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":1,"name":"Disabled-Low","type":1,"group":"default","status":2,"priority":0,"weight":1,"balance":5,"used_quota":500000,"response_time":120,"models":"gpt-4o"},
				{"id":2,"name":"Enabled-LowPrio","type":1,"group":"default","status":1,"priority":1,"weight":1,"balance":20,"used_quota":1000000,"response_time":80,"models":"gpt-4o"},
				{"id":3,"name":"Enabled-HighPrio","type":14,"group":"vip","status":1,"priority":10,"weight":2,"balance":50,"used_quota":2500000,"response_time":60,"models":"claude-3-7-sonnet"},
				{"id":4,"name":"AutoDisabled","type":1,"group":"default","status":3,"priority":5,"weight":1,"balance":0,"used_quota":0,"response_time":0,"models":"gpt-4o-mini"}
			],"total":4}}`))
		case r.URL.Path == "/api/user/":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":1,"role":100,"status":1},
				{"id":2,"role":1,"status":1},
				{"id":3,"role":1,"status":2}
			],"total":3}}`))
		case r.URL.Path == "/api/token/":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":1}],"total":5}}`))
		case r.URL.Path == "/api/log/stat":
			_, _ = w.Write([]byte(`{"success":true,"data":{"quota":3750000}}`))
		case r.URL.Path == "/api/log/" && r.URL.Query().Get("type") == "2":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":101,"user_id":2,"created_at":1700000100,"type":2,"username":"alice","model_name":"gpt-4o","channel_name":"Enabled-HighPrio","quota":1250000,"use_time":420,"is_stream":true}
			],"total":2}}`))
		case r.URL.Path == "/api/log/" && r.URL.Query().Get("type") == "5":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":102,"user_id":2,"created_at":1700000200,"type":5,"username":"alice","model_name":"gpt-4o","channel_name":"AutoDisabled","content":"upstream 429 rate limited"}
			],"total":1}}`))
		case r.URL.Path == "/api/channel/2/status" && r.Method == http.MethodPost:
			var body struct {
				Status int64 `json:"status"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			toggledChannelStatus = body.Status
			_, _ = w.Write([]byte(`{"success":true,"data":true}`))
		case r.URL.Path == "/api/channel/test/2" && r.Method == http.MethodGet:
			testedChannel = true
			_, _ = w.Write([]byte(`{"success":true,"message":"ok","time":0.42}`))
		case r.URL.Path == "/api/channel/update_balance/2" && r.Method == http.MethodGet:
			refreshedBalance = true
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":42.5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockNewAPI.Close()

	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret-key")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	credRaw, _ := json.Marshal(newAPISiteCredential{
		Mode:     "api",
		Username: "root",
		Password: "pw",
	})
	encCred, err := cipher.Encrypt(string(credRaw))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	sites := storage.NewOwnedSites(db)
	site := &storage.OwnedSite{
		Name:                  "NewAPI-V1-Test",
		URL:                   mockNewAPI.URL + "/api/status",
		SiteKind:              "newapi",
		SiteRole:              "site",
		Enabled:               true,
		CollectorEnabled:      true,
		CollectorSecretCipher: encCred,
	}
	if err := sites.Create(site); err != nil {
		t.Fatalf("create site: %v", err)
	}

	router := gin.New()
	registerOwnedSites(router.Group("/api"), &Deps{
		DB:         db,
		OwnedSites: sites,
		Cipher:     cipher,
	})

	// 1. GET /newapi-snapshot
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/owned-sites/1/newapi-snapshot", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot status = %d body=%s", rec.Code, rec.Body.String())
	}
	var snapResp struct {
		Data ownedSiteNewAPISnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapResp); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	snap := snapResp.Data
	if snap.SourceMode != "api" || snap.Version != "v1.0.0-rc.52" || !snap.CanWrite {
		t.Fatalf("snapshot meta = mode:%q version:%q canWrite:%v", snap.SourceMode, snap.Version, snap.CanWrite)
	}
	if snap.Summary.Customers != 2 || snap.Summary.ActiveCustomers != 1 || snap.Summary.TodayActiveCustomers != 1 {
		t.Fatalf("customers summary = %+v", snap.Summary)
	}
	if snap.Summary.Channels != 4 || snap.Summary.ActiveChannels != 2 || snap.Summary.Tokens != 5 {
		t.Fatalf("channels/tokens summary = %+v", snap.Summary)
	}
	if snap.Summary.TodayRequests != 2 || snap.Summary.TodayRevenue != 7.5 || snap.Summary.TodayErrors != 1 {
		t.Fatalf("today metrics = %+v", snap.Summary)
	}
	// Enabled channels MUST come first, sorted by priority DESC (id=3 prio 10, then id=2 prio 1)
	if len(snap.Channels) != 4 || snap.Channels[0].ID != 3 || snap.Channels[1].ID != 2 {
		t.Fatalf("channel sort order wrong: %+v", snap.Channels)
	}
	if len(snap.RecentErrors) != 1 || !strings.Contains(snap.RecentErrors[0].Content, "429") {
		t.Fatalf("recent errors = %+v", snap.RecentErrors)
	}

	// 2. POST /newapi/test-connection
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/owned-sites/1/newapi/test-connection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("test-connection status = %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. POST /newapi/channels/2/status
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/owned-sites/1/newapi/channels/2/status", bytes.NewReader([]byte(`{"status":2}`)))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || toggledChannelStatus != 2 {
		t.Fatalf("toggle status = %d toggled=%d body=%s", rec.Code, toggledChannelStatus, rec.Body.String())
	}

	// 4. POST /newapi/channels/2/test
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/owned-sites/1/newapi/channels/2/test", nil))
	if rec.Code != http.StatusOK || !testedChannel {
		t.Fatalf("test channel = %d tested=%v body=%s", rec.Code, testedChannel, rec.Body.String())
	}

	// 5. POST /newapi/channels/2/balance
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/owned-sites/1/newapi/channels/2/balance", nil))
	if rec.Code != http.StatusOK || !refreshedBalance {
		t.Fatalf("refresh balance = %d refreshed=%v body=%s", rec.Code, refreshedBalance, rec.Body.String())
	}

	// 6. GET /pool-snapshot uses NewAPI Admin collector
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/owned-sites/1/pool-snapshot", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pool-snapshot status = %d body=%s", rec.Code, rec.Body.String())
	}
	var poolResp struct {
		Data ownedPoolSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &poolResp); err != nil {
		t.Fatalf("decode pool: %v", err)
	}
	if poolResp.Data.Summary.Total != 4 || poolResp.Data.Summary.Available != 2 || poolResp.Data.Summary.Error != 1 {
		t.Fatalf("pool summary = %+v", poolResp.Data.Summary)
	}
}

func TestOwnedSiteNewAPIAnalysisAnd24BucketStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newAPISiteSessionCache.Lock()
	newAPISiteSessionCache.items = make(map[string]newAPICachedSession)
	newAPISiteSessionCache.Unlock()

	nowUnix := time.Now().Unix()
	mockNewAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/status":
			_, _ = w.Write([]byte(`{"success":true,"data":{"quota_per_unit":500000,"version":"v1.0.0-rc.52"}}`))
		case r.URL.Path == "/api/channel/":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":1,"name":"OpenAI-Main","type":1,"group":"default","status":1,"priority":10,"balance":88,"used_quota":1500000,"response_time":450,"models":"gpt-4o,gpt-4o-mini","base_url":"https://up-a.example.com/v1"},
				{"id":2,"name":"Claude-Backup","type":14,"group":"vip","status":2,"priority":5,"balance":12,"used_quota":500000,"response_time":0,"models":"claude-3-7-sonnet","base_url":"https://up-b.example.com/v1"}
			],"total":2}}`))
		case r.URL.Path == "/api/user/":
			_, _ = w.Write([]byte(`{"success":true,"data":{"items":[
				{"id":1,"username":"root","role":100,"status":1},
				{"id":2,"username":"alice","role":1,"status":1}
			],"total":2}}`))
		case r.URL.Path == "/api/log/" && r.URL.Query().Get("type") == "2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 2,
					"items": []map[string]any{
						{"id": 10, "user_id": 2, "username": "alice", "created_at": nowUnix - 120, "type": 2, "channel_id": 1, "channel_name": "OpenAI-Main", "model_name": "gpt-4o", "quota": 5000000, "prompt_tokens": 500, "completion_tokens": 400, "use_time": 2000, "is_stream": true},
						{"id": 11, "user_id": 1, "username": "root", "created_at": nowUnix - 60, "type": 2, "channel_id": 1, "channel_name": "OpenAI-Main", "model_name": "gpt-4o", "quota": 1000000, "prompt_tokens": 100, "completion_tokens": 100, "use_time": 1000, "is_stream": false},
					},
				},
			})
		case r.URL.Path == "/api/log/" && r.URL.Query().Get("type") == "5":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 1,
					"items": []map[string]any{
						{"id": 12, "user_id": 2, "username": "alice", "created_at": nowUnix - 30, "type": 5, "channel_id": 1, "channel_name": "OpenAI-Main", "model_name": "gpt-4o", "content": "rate limit"},
					},
				},
			})
		case r.URL.Path == "/api/log/" && r.URL.Query().Get("type") == "1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 1,
					"items": []map[string]any{
						{"id": 13, "user_id": 2, "username": "alice", "created_at": nowUnix - 300, "type": 1, "quota": 25000000},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockNewAPI.Close()

	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret-key")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	credRaw, _ := json.Marshal(newAPISiteCredential{Mode: "api", UserID: "1", AccessToken: "tok"})
	encCred, _ := cipher.Encrypt(string(credRaw))
	sites := storage.NewOwnedSites(db)
	site := &storage.OwnedSite{
		Name:                  "NewAPI-Standalone",
		URL:                   mockNewAPI.URL + "/api/status",
		SiteKind:              "newapi",
		SiteRole:              "site",
		Enabled:               true,
		CollectorSecretCipher: encCred,
	}
	if err := sites.Create(site); err != nil {
		t.Fatalf("create site: %v", err)
	}

	// Create matching OPS upstream channel with 0.5 discount (50% cost) and a manual external cost ($1.5).
	channels := storage.NewChannels(db)
	rate05 := 0.5
	if err := channels.Create(&storage.Channel{
		InstanceID:   ownedInstanceID(site.ID),
		Name:         "Upstream-A",
		Type:         storage.ChannelTypeNewAPI,
		SiteURL:      "https://up-a.example.com",
		Username:     "u",
		DiscountRate: 0.5,
		QuotaCNYRate: &rate05,
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	todayStr := time.Now().In(ohlaoBillingLocation()).Format("2006-01-02")
	if err := db.Create(&storage.OHLaoBusinessExternalCost{
		CostDate: todayStr,
		Amount:   1.5,
		Currency: "USD",
		Label:    "Proxy",
	}).Error; err != nil {
		t.Fatalf("create external cost: %v", err)
	}

	router := gin.New()
	registerOwnedSites(router.Group("/api"), &Deps{
		DB:         db,
		OwnedSites: sites,
		Channels:   channels,
		Cipher:     cipher,
	})

	// 1. Test /newapi-analysis
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/owned-sites/1/newapi-analysis?range=today", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("analysis status = %d body=%s", rec.Code, rec.Body.String())
	}
	var aResp struct {
		Data ownedSiteNewAPIAnalysisResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &aResp); err != nil {
		t.Fatalf("decode analysis: %v", err)
	}
	// Customer revenue = $10, admin internal = $2, total = $12, matched 0.5x discount -> upstream cost = $6, external = $1.5 -> profit = $2.5, topup = $50
	if aResp.Data.Summary.CustomerRevenue != 10 || aResp.Data.Summary.InternalUsage != 2 || aResp.Data.Summary.UpstreamCost != 6 || aResp.Data.Summary.ExternalCost != 1.5 || aResp.Data.Summary.OperatingProfit != 2.5 || aResp.Data.Summary.TopupInflow != 50 {
		t.Fatalf("unexpected analysis summary: %+v", aResp.Data.Summary)
	}
	if len(aResp.Data.Daily) != 1 || len(aResp.Data.Channels) != 2 || aResp.Data.Channels[0].MatchedOPSChannelName != "Upstream-A" {
		t.Fatalf("unexpected daily/channels: daily=%+v channels=%+v", aResp.Data.Daily, aResp.Data.Channels)
	}

	// 2. Test /newapi-status (24-bucket health + TPS)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/owned-sites/1/newapi-status?window=1h", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d body=%s", rec.Code, rec.Body.String())
	}
	var sResp struct {
		Data ownedSiteNewAPIStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if len(sResp.Data.Channels) != 2 || len(sResp.Data.Channels[0].Buckets) != 24 {
		t.Fatalf("unexpected status channels/buckets: %+v", sResp.Data)
	}
	if sResp.Data.Summary.Requests != 2 || sResp.Data.Summary.Errors != 1 || sResp.Data.Channels[0].AvgTPS <= 0 {
		t.Fatalf("unexpected status metrics: summary=%+v ch0=%+v", sResp.Data.Summary, sResp.Data.Channels[0])
	}
}

func TestNewAPIChannelBalanceFormats(t *testing.T) {
	for _, tc := range []struct {
		body  string
		want  float64
		valid bool
	}{
		{`{"success":true,"balance":20}`, 20, true},
		{`{"success":true,"balance":0,"data":23}`, 0, true},
		{`{"success":true,"data":{"balance":1.75}}`, 1.75, true},
		{`{"success":true,"data":0}`, 0, true},
		{`{"success":true}`, 0, false},
		{`{"success":true,"data":null}`, 0, false},
		{`{"success":true,"data":{"balance":null}}`, 0, false},
		{`{"success":true,"data":"unknown"}`, 0, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/channel/update_balance/4" {
					t.Error(r.URL.Path)
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer s.Close()
			c := newNewAPIAdminClient(1, newAPISiteCredential{BaseURL: s.URL, UserID: "1", AccessToken: "synthetic"}, s.Client())
			balance, _, err := c.updateChannelBalance(context.Background(), 4)
			if (err == nil) != tc.valid || balance != tc.want {
				t.Fatalf("balance %v, error %v", balance, err)
			}
		})
	}
}

func TestNewAPILogChannelAliases(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":1,"channel":4,"quota":105},{"id":2,"channel_id":5,"channel":8},{"id":3,"channel_id":6}],"total":3}}`))
	}))
	defer s.Close()
	c := newNewAPIAdminClient(1, newAPISiteCredential{BaseURL: s.URL, UserID: "1", AccessToken: "synthetic"}, s.Client())
	check := func(rows []newAPIAdminLogRow, err error) {
		t.Helper()
		if err != nil || len(rows) != 3 || rows[0].ID != 1 || rows[0].Quota != 105 || rows[0].ChannelID != 4 || rows[1].ChannelID != 5 || rows[2].ChannelID != 6 {
			t.Fatalf("unexpected rows %+v, error %v", rows, err)
		}
	}
	recent, _, err := c.fetchLogs(context.Background(), 2, 0, 0, 20)
	check(recent, err)
	paged, _, _, err := c.fetchLogsPaged(context.Background(), 2, 0, 0, 2)
	check(paged, err)
}

func TestNewAPISmallChargesAcrossHistoricalChannels(t *testing.T) {
	const day = "2026-12-18"
	data := rawNewAPIAnalysisData{QuotaPerUnit: 500000, Rows: []rawNewAPIUsageDayChan{
		{Date: day, ChannelID: 4, Requests: 4, InternalQuota: 420},
		{Date: day, ChannelID: 7, Requests: 1, CustomerQuota: 105},
	}}
	out := buildOwnedSiteNewAPIAnalysis(context.Background(), nil, &storage.OwnedSite{ID: 1}, newAPIAnalyticsDateRange{DateLabels: []string{day}}, data)
	if len(out.Daily) != 1 || len(out.Channels) != 2 || out.Channels[0].Status != 0 || out.Summary.TotalUsage != quotaToCurrencyWithUnit(525, 0) || out.Summary.TotalUsage != 0.00105 || out.Summary.CustomerRevenue != 0.00021 || out.Summary.InternalUsage != 0.00084 {
		t.Fatalf("invalid small-charge summary %+v", out.Summary)
	}
}

func TestOwnedSiteHybridCredentialUpdateAndMeta(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d, _, _ := newQuickBootstrapTestDeps(t)
	r := gin.New()
	registerOwnedSites(r.Group("/api"), d)

	// 1. Create NewAPI site with Admin API token only.
	createPayload, _ := json.Marshal(gin.H{
		"name":             "Hybrid-NewAPI",
		"url":              "https://hybrid.example/api/status",
		"site_kind":        "newapi",
		"site_role":        "site",
		"enabled":          true,
		"collector_secret": `{"mode":"api","user_id":"7","access_token":"secret-token-xyz"}`,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/owned-sites", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "secret-token-xyz") {
		t.Fatalf("secret leaked in create response: %s", w.Body.String())
	}
	var createResp struct {
		Data storage.OwnedSite `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	site := createResp.Data
	if !site.CollectorAPIConfigured || site.CollectorDBConfigured || site.CollectorAuthKind != "token" || site.CollectorUserID != "7" {
		t.Fatalf("unexpected initial meta: %+v", site)
	}

	// 2. Add PG read-only DSN via PUT — must preserve existing Admin API token!
	addDSNPayload, _ := json.Marshal(gin.H{
		"collector_secret": `{"dsn":"postgres://ops_ro:supersecret@127.0.0.1:5432/newapi?sslmode=disable"}`,
	})
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/owned-sites/%d", site.ID), bytes.NewReader(addDSNPayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "supersecret") || strings.Contains(w.Body.String(), "secret-token-xyz") {
		t.Fatalf("secret leaked in update response: %s", w.Body.String())
	}
	var updateResp struct {
		Data storage.OwnedSite `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &updateResp); err != nil {
		t.Fatal(err)
	}
	if !updateResp.Data.CollectorAPIConfigured || !updateResp.Data.CollectorDBConfigured || updateResp.Data.CollectorUserID != "7" {
		t.Fatalf("expected hybrid meta after adding DSN, got %+v", updateResp.Data)
	}

	// 3. Clear only API credential — DB must remain intact.
	clearAPIPayload, _ := json.Marshal(gin.H{"clear_collector_api": true})
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/owned-sites/%d", site.ID), bytes.NewReader(clearAPIPayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("clear api status=%d body=%s", w.Code, w.Body.String())
	}
	var clearResp struct {
		Data storage.OwnedSite `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &clearResp); err != nil {
		t.Fatal(err)
	}
	if clearResp.Data.CollectorAPIConfigured || !clearResp.Data.CollectorDBConfigured {
		t.Fatalf("expected db-only meta after clearing API, got %+v", clearResp.Data)
	}
}

func TestNewAPICollectorURLPrecedenceAndHead404ProbeFallback(t *testing.T) {
	// 1. Explicit site.CollectorURL and overrideURL must override stale embedded base_url in old secret JSON.
	site := &storage.OwnedSite{
		URL:          "https://old.example/api/status",
		CollectorURL: "https://fresh-collector.example",
	}
	staleSecret := `{"mode":"api","base_url":"https://stale-embedded.example","username":"root","password":"pw"}`
	c1 := parseNewAPISiteCredential(site, staleSecret, "")
	if c1.BaseURL != "https://fresh-collector.example" {
		t.Fatalf("expected site.CollectorURL to override stale embedded base_url, got %q", c1.BaseURL)
	}
	c2 := parseNewAPISiteCredential(site, staleSecret, "https://unsaved-test.example/api/status")
	if c2.BaseURL != "https://unsaved-test.example" {
		t.Fatalf("expected overrideURL to take highest precedence, got %q", c2.BaseURL)
	}

	// 2. probeOwnedSite must fall back to GET when HEAD returns 404 (NewAPI v1.0 /api/status behavior).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/status" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	status, _, err := probeOwnedSite(context.Background(), srv.URL+"/api/status")
	if err != nil || status == nil || *status != http.StatusOK {
		t.Fatalf("expected GET fallback to return 200, got status=%v err=%v", status, err)
	}
}
