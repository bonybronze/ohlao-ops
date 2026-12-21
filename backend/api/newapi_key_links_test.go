package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func openTestNewAPIMockDB(t *testing.T) *sql.DB {
	t.Helper()
	gdb, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "mock-newapi.db"),
	})
	if err != nil {
		t.Fatalf("open mock newapi db: %v", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	schema := `
		CREATE TABLE channels (
			id INTEGER PRIMARY KEY,
			name TEXT,
			type INTEGER,
			"group" TEXT,
			status INTEGER,
			base_url TEXT,
			key TEXT,
			models TEXT
		);
		CREATE TABLE options (
			key TEXT PRIMARY KEY,
			value TEXT
		);
	`
	if _, err := sqlDB.Exec(schema); err != nil {
		t.Fatalf("create mock newapi schema: %v", err)
	}
	return sqlDB
}

func TestNewAPIWorkspaceDirectDBAutoMatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d, _, _ := newQuickBootstrapTestDeps(t)
	d.UpstreamModels = storage.NewUpstreamModels(d.DB)

	mockNewAPIDB := openTestNewAPIMockDB(t)
	_, err := mockNewAPIDB.Exec(`
		INSERT INTO channels (id, name, type, "group", status, base_url, key, models) VALUES
			(11, 'XT-Primary', 1, 'default,vip', 1, 'https://xt.example.com', 'sk-exact-key-11111111111111111111', 'gpt-4o'),
			(12, 'XT-MultiKey', 1, 'pro', 1, 'https://xt.example.com', 'sk-other-999999999999999999' || char(10) || 'sk-second-key-2222222222222222222', 'gpt-4o-mini');
		INSERT INTO options (key, value) VALUES
			('GroupRatio', '{"default":1,"vip":1.2,"enterprise":2}');
	`)
	if err != nil {
		t.Fatalf("seed mock newapi db: %v", err)
	}

	origOpen := openNewAPIKeyLinkDB
	openNewAPIKeyLinkDB = func(context.Context, string) (*sql.DB, error) { return mockNewAPIDB, nil }
	t.Cleanup(func() { openNewAPIKeyLinkDB = origOpen })

	encSecret, err := d.Cipher.Encrypt(`{"mode":"db","dsn":"postgres://readonly@127.0.0.1/newapi"}`)
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	site := storage.OwnedSite{
		Name:                  "NewAPI-PG",
		SiteKind:              "newapi",
		SiteRole:              "site",
		URL:                   "https://newapi.example.com",
		CollectorSecretCipher: encSecret,
		Enabled:               true,
	}
	if err := d.OwnedSites.Create(&site); err != nil {
		t.Fatalf("create owned site: %v", err)
	}
	owner := ownedInstanceID(site.ID)

	ch := storage.Channel{
		InstanceID:     owner,
		Name:           "XT Upstream",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://xt.example.com",
		MonitorEnabled: true,
	}
	if err := d.Channels.Create(&ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	d.ChannelSvc = &channelKeysSvcStub{
		keysByQuery: []connector.APIKey{
			{ID: 101, Name: "primary-key", Key: "sk-exact-key-11111111111111111111", Status: "active", Group: "vip"},
			{ID: 102, Name: "second-key", Key: "sk-second-key-2222222222222222222", Status: "active", Group: "pro"},
		},
	}

	// Also seed a Key Hub snapshot with masked key only to verify Key Hub PG auto-match.
	if err := d.DB.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:     ch.ID,
		UpstreamKeyID: 101,
		ChannelName:   ch.Name,
		KeyName:       "primary-key",
		KeyMasked:     "sk-exact****1111",
		UpstreamGroup: "vip",
		HealthFlag:    "ok",
		UpdatedAt:     time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed key hub snapshot: %v", err)
	}

	router := gin.New()
	Register(router, d)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/channels/1/keys-workspace", nil)
	req.Header.Set("X-OPS-Instance", owner)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("keys-workspace status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode workspace: %v", err)
	}
	ws := resp.Data
	if !ws.NewAPIConnected || ws.NewAPISourceMode != "db" {
		t.Fatalf("expected db connected mode, got connected=%v mode=%q err=%q", ws.NewAPIConnected, ws.NewAPISourceMode, ws.NewAPIError)
	}
	if !slices.Contains(ws.NewAPIGroups, "enterprise") || !slices.Contains(ws.NewAPIGroups, "vip") {
		t.Fatalf("expected NewAPIGroups to include enterprise and vip, got %v", ws.NewAPIGroups)
	}
	if ws.Summary.SyncedKeys != 2 || ws.Summary.UnsyncedKeys != 0 {
		t.Fatalf("expected 2/2 synced keys, got %+v", ws.Summary)
	}
	byKeyID := map[int64]channelKeyWorkspaceItem{}
	for _, it := range ws.Items {
		byKeyID[it.ID] = it
	}
	k1 := byKeyID[101]
	if !slices.Equal(k1.Channels, []int64{11}) || !slices.Equal(k1.SalesGroups, []string{"default", "vip"}) {
		t.Fatalf("key 101 unexpected link: %+v", k1.newAPIKeyLink)
	}
	if len(k1.LinkedChannels) != 1 || k1.LinkedChannels[0].Name != "XT-Primary" || k1.LinkedChannels[0].MatchSource != "精确 key 匹配" {
		t.Fatalf("key 101 unexpected linked_newapi_channels: %+v", k1.LinkedChannels)
	}
	k2 := byKeyID[102]
	if !slices.Equal(k2.Channels, []int64{12}) || !slices.Equal(k2.SalesGroups, []string{"pro"}) {
		t.Fatalf("key 102 multi-line key did not match channel 12: %+v", k2.newAPIKeyLink)
	}

	// Verify Key Hub overview also picks up PG auto-matched channel via same-domain masked key match.
	hw := httptest.NewRecorder()
	hreq := httptest.NewRequest(http.MethodGet, "/api/ohlao/key-hub/overview", nil)
	hreq.Header.Set("X-OPS-Instance", owner)
	router.ServeHTTP(hw, hreq)
	if hw.Code != http.StatusOK {
		t.Fatalf("key-hub status=%d body=%s", hw.Code, hw.Body.String())
	}
	var hubResp struct {
		Data ohlaoKeyHubOverview `json:"data"`
	}
	if err := json.Unmarshal(hw.Body.Bytes(), &hubResp); err != nil {
		t.Fatalf("decode key hub: %v", err)
	}
	if hubResp.Data.Summary.LinkedKeys != 1 || len(hubResp.Data.Items) != 1 {
		t.Fatalf("expected key hub auto-match, got %+v", hubResp.Data)
	}
	if !slices.Equal(hubResp.Data.Items[0].Channels, []int64{11}) || !slices.Equal(hubResp.Data.Items[0].SalesGroups, []string{"default", "vip"}) {
		t.Fatalf("unexpected key hub item link: %+v", hubResp.Data.Items[0].newAPIKeyLink)
	}
}

func TestNewAPIWorkspaceAdminAPISuggestionClaimAndPush(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d, _, _ := newQuickBootstrapTestDeps(t)
	d.UpstreamModels = storage.NewUpstreamModels(d.DB)

	var probeCalls atomic.Int32
	var pushedBody map[string]any
	channels := []map[string]any{
		{"id": 23, "name": "XT-OpenAI", "type": 1, "group": "default,vip", "status": 1, "base_url": "https://xt.example.com", "models": "gpt-4o", "key": ""},
		{"id": 24, "name": "Other-Vendor", "type": 1, "group": "default", "status": 1, "base_url": "https://other.example.com", "models": "gpt-4o", "key": ""},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/channel/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"items": channels, "total": len(channels)}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/group/":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []string{"default", "vip", "plus"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/key"):
			probeCalls.Add(1)
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": "SECURITY_PROOF_REQUIRED", "message": "Additional verification required"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/channel/":
			_ = json.NewDecoder(r.Body).Decode(&pushedBody)
			channels = append(channels, map[string]any{
				"id": 25, "name": "XT · pushed", "type": 1, "group": "plus", "status": 2, "base_url": "https://xt.example.com", "models": "gpt-4o", "key": "",
			})
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"id": 25}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	encSecret, err := d.Cipher.Encrypt(`{"mode":"api","base_url":"` + srv.URL + `","user_id":"1","access_token":"tok-admin"}`)
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	site := storage.OwnedSite{
		Name:                  "NewAPI-API",
		SiteKind:              "newapi",
		SiteRole:              "site",
		URL:                   srv.URL,
		CollectorSecretCipher: encSecret,
		Enabled:               true,
	}
	if err := d.OwnedSites.Create(&site); err != nil {
		t.Fatalf("create site: %v", err)
	}
	owner := ownedInstanceID(site.ID)

	ch := storage.Channel{
		InstanceID:     owner,
		Name:           "XT Upstream",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://xt.example.com",
		MonitorEnabled: true,
	}
	if err := d.Channels.Create(&ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	d.ChannelSvc = &channelKeysSvcStub{
		keysByQuery: []connector.APIKey{
			{ID: 201, Name: "vip-key", Key: "sk-live-secret-20100000000000000", Status: "active", Group: "vip"},
		},
	}

	router := gin.New()
	Register(router, d)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-OPS-Instance", owner)
		router.ServeHTTP(w, req)
		return w
	}

	// 1. Workspace lists channels (same-domain first), detects keyReadBlocked after 1 probe, and suggests #23.
	w := doReq(http.MethodGet, "/api/channels/1/keys-workspace", "")
	if w.Code != http.StatusOK {
		t.Fatalf("workspace status=%d body=%s", w.Code, w.Body.String())
	}
	var wsResp struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wsResp); err != nil {
		t.Fatalf("decode workspace: %v", err)
	}
	ws := wsResp.Data
	if !ws.NewAPIConnected || ws.NewAPISourceMode != "api" || !ws.NewAPIKeyReadBlocked || !ws.NewAPICanWrite {
		t.Fatalf("unexpected api workspace meta: connected=%v mode=%q blocked=%v canWrite=%v", ws.NewAPIConnected, ws.NewAPISourceMode, ws.NewAPIKeyReadBlocked, ws.NewAPICanWrite)
	}
	if probeCalls.Load() != 1 {
		t.Fatalf("expected short-circuit after 1 probe, got %d", probeCalls.Load())
	}
	if len(ws.NewAPIChannels) != 2 || ws.NewAPIChannels[0].ID != 23 || !ws.NewAPIChannels[0].SameDomain {
		t.Fatalf("expected same-domain #23 sorted first, got %+v", ws.NewAPIChannels)
	}
	if len(ws.Items) != 1 || ws.Items[0].SuggestedChannel == nil || ws.Items[0].SuggestedChannel.ID != 23 {
		t.Fatalf("expected 1-click suggestion for #23, got %+v", ws.Items)
	}

	// 2. Claim #23 via PUT .../newapi-link.
	cw := doReq(http.MethodPut, "/api/channels/1/keys-workspace/newapi-link", `{"upstream_key_id":201,"newapi_channel_id":23}`)
	if cw.Code != http.StatusOK {
		t.Fatalf("claim status=%d body=%s", cw.Code, cw.Body.String())
	}
	w2 := doReq(http.MethodGet, "/api/channels/1/keys-workspace", "")
	var wsResp2 struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &wsResp2)
	if len(wsResp2.Data.Items[0].LinkedChannels) != 1 || !wsResp2.Data.Items[0].LinkedChannels[0].Claimed || wsResp2.Data.Items[0].LinkedChannels[0].Name != "XT-OpenAI" {
		t.Fatalf("expected claimed #23 hydrated with live name, got %+v", wsResp2.Data.Items[0].LinkedChannels)
	}
	if !slices.Equal(wsResp2.Data.Items[0].SalesGroups, []string{"default", "vip"}) {
		t.Fatalf("expected live sales groups [default vip], got %v", wsResp2.Data.Items[0].SalesGroups)
	}

	// 3. Unlink #23 cleanly.
	uw := doReq(http.MethodPut, "/api/channels/1/keys-workspace/newapi-link", `{"upstream_key_id":201,"newapi_channel_id":23,"unlink":true}`)
	if uw.Code != http.StatusOK {
		t.Fatalf("unlink status=%d body=%s", uw.Code, uw.Body.String())
	}

	// 4. Push new channel #25 via POST .../newapi-push.
	pw := doReq(http.MethodPost, "/api/channels/1/keys-workspace/newapi-push", `{"upstream_key_id":201,"name":"XT · pushed","group":"plus","models":"gpt-4o","enabled":false}`)
	if pw.Code != http.StatusOK {
		t.Fatalf("push status=%d body=%s", pw.Code, pw.Body.String())
	}
	if pushedBody == nil {
		t.Fatal("expected POST /api/channel/ to be called")
	}
	chMap, _ := pushedBody["channel"].(map[string]any)
	if chMap["key"] != "sk-live-secret-20100000000000000" || chMap["group"] != "plus" || chMap["status"] != float64(2) {
		t.Fatalf("unexpected pushed channel payload: %+v", chMap)
	}

	w3 := doReq(http.MethodGet, "/api/channels/1/keys-workspace", "")
	var wsResp3 struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &wsResp3)
	if !slices.Equal(wsResp3.Data.Items[0].Channels, []int64{25}) || !slices.Equal(wsResp3.Data.Items[0].SalesGroups, []string{"plus"}) {
		t.Fatalf("expected pushed #25 to be durably linked, got %+v", wsResp3.Data.Items[0].newAPIKeyLink)
	}

	// 5. Read-only write guard blocks push (403) while local claim still works (200).
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	blockedPush := doReq(http.MethodPost, "/api/channels/1/keys-workspace/newapi-push", `{"upstream_key_id":201,"group":"plus"}`)
	if blockedPush.Code != http.StatusForbidden {
		t.Fatalf("expected 403 under write lock, got %d body=%s", blockedPush.Code, blockedPush.Body.String())
	}
	allowedClaim := doReq(http.MethodPut, "/api/channels/1/keys-workspace/newapi-link", `{"upstream_key_id":201,"newapi_channel_id":23}`)
	if allowedClaim.Code != http.StatusOK {
		t.Fatalf("expected local claim to succeed under write lock, got %d body=%s", allowedClaim.Code, allowedClaim.Body.String())
	}
}

func TestNewAPIWorkspaceLegacyAdminAPIKeyAutoMatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d, _, _ := newQuickBootstrapTestDeps(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/channel/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": 31, "name": "Legacy-XT", "type": 1, "group": "default", "status": 1, "base_url": "https://xt.example.com", "key": ""},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/group/":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []string{"default"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/channel/31/key":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"key": "sk-legacy-3100000000000000000"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	encSecret, err := d.Cipher.Encrypt(`{"mode":"api","base_url":"` + srv.URL + `","user_id":"1","access_token":"tok-legacy"}`)
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	site := storage.OwnedSite{Name: "NewAPI-Legacy", SiteKind: "newapi", SiteRole: "site", URL: srv.URL, CollectorSecretCipher: encSecret, Enabled: true}
	if err := d.OwnedSites.Create(&site); err != nil {
		t.Fatalf("create site: %v", err)
	}
	owner := ownedInstanceID(site.ID)
	ch := storage.Channel{InstanceID: owner, Name: "XT", Type: storage.ChannelTypeNewAPI, SiteURL: "https://xt.example.com", MonitorEnabled: true}
	if err := d.Channels.Create(&ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	d.ChannelSvc = &channelKeysSvcStub{
		keysByQuery: []connector.APIKey{
			{ID: 301, Name: "legacy-key", Key: "sk-legacy-3100000000000000000", Status: "active", Group: "default"},
		},
	}

	router := gin.New()
	Register(router, d)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/channels/1/keys-workspace", nil)
	req.Header.Set("X-OPS-Instance", owner)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Data.NewAPIKeyReadBlocked {
		t.Fatalf("expected legacy NewAPI key read to succeed without block")
	}
	if len(resp.Data.Items) != 1 || !slices.Equal(resp.Data.Items[0].Channels, []int64{31}) || len(resp.Data.Items[0].LinkedChannels) != 1 || resp.Data.Items[0].LinkedChannels[0].MatchSource != "精确 key 匹配" {
		t.Fatalf("expected legacy auto-match on #31, got %+v", resp.Data.Items)
	}
}
