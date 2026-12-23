package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type channelKeysSvcStub struct {
	apiKeyChannelServiceStub
	keysByQuery []connector.APIKey
	createFn    func(connector.APIKeyCreateRequest) (*connector.APIKey, error)
	revealFn    func(int64) (string, error)
	deletedIDs  []int64
}

func (s *channelKeysSvcStub) ListAPIKeys(_ context.Context, _ uint, q connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	s.lastQuery = q
	items := append([]connector.APIKey(nil), s.keysByQuery...)
	return &connector.APIKeyPage{
		Items:    items,
		Total:    int64(len(items)),
		Page:     1,
		PageSize: 100,
		Pages:    1,
	}, nil
}

func (s *channelKeysSvcStub) CreateAPIKey(_ context.Context, _ uint, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	if s.createFn != nil {
		return s.createFn(req)
	}
	return s.created, nil
}

func (s *channelKeysSvcStub) RevealAPIKey(_ context.Context, _ uint, keyID int64) (string, error) {
	if s.revealFn != nil {
		return s.revealFn(keyID)
	}
	return s.revealed, nil
}

func (s *channelKeysSvcStub) DeleteAPIKey(_ context.Context, _ uint, keyID int64) error {
	s.deletedIDs = append(s.deletedIDs, keyID)
	return nil
}

type channelKeysMonitorStub struct {
	refreshRateCalls int
}

func (m *channelKeysMonitorStub) RefreshBalance(context.Context, *storage.Channel) error { return nil }
func (m *channelKeysMonitorStub) RefreshRates(context.Context, *storage.Channel) error {
	m.refreshRateCalls++
	return nil
}
func (m *channelKeysMonitorStub) CheckSubscriptionUsageAlerts(context.Context, *storage.Channel) error {
	return nil
}

type channelKeysAdminStub struct {
	createdReq      *sub2api.CreateAccountRequest
	createdIdem     string
	createResp      *sub2api.AdminAccount
	createErr       error
	updatedGroups   []int64
	updatedConfirm  bool
	updateGroupsErr error
	statusCalls     []struct {
		accountID int64
		status    string
		groupIDs  *[]int64
	}
	deletedAccounts []int64
}

func (a *channelKeysAdminStub) CreateAccount(_ context.Context, req sub2api.CreateAccountRequest, idem string) (*sub2api.AdminAccount, error) {
	copyReq := req
	a.createdReq = &copyReq
	a.createdIdem = idem
	if a.createErr != nil {
		return nil, a.createErr
	}
	return a.createResp, nil
}

func (a *channelKeysAdminStub) UpdateAccountGroups(_ context.Context, _ int64, groupIDs []int64, confirm bool) (*sub2api.AdminAccount, error) {
	a.updatedGroups = append([]int64(nil), groupIDs...)
	a.updatedConfirm = confirm
	if a.updateGroupsErr != nil {
		return nil, a.updateGroupsErr
	}
	return &sub2api.AdminAccount{ID: 701, Name: "XT · VIP", Platform: "openai", Status: "active", GroupIDs: groupIDs}, nil
}

func (a *channelKeysAdminStub) RenameAccount(_ context.Context, accountID int64, name string) (*sub2api.AdminAccount, error) {
	return &sub2api.AdminAccount{ID: accountID, Name: name, Platform: "openai", Status: "active"}, nil
}

func (a *channelKeysAdminStub) SetAccountStatus(_ context.Context, accountID int64, status string, groupIDs *[]int64) (*sub2api.AdminAccount, error) {
	a.statusCalls = append(a.statusCalls, struct {
		accountID int64
		status    string
		groupIDs  *[]int64
	}{accountID: accountID, status: status, groupIDs: groupIDs})
	return &sub2api.AdminAccount{ID: accountID, Status: status}, nil
}

func (a *channelKeysAdminStub) DeleteAccount(_ context.Context, accountID int64) error {
	a.deletedAccounts = append(a.deletedAccounts, accountID)
	return nil
}

func setupChannelKeysWorkspaceTestEnv(t *testing.T, svc *channelKeysSvcStub, mon *channelKeysMonitorStub, admin sub2api.AccountAdminClient, sqlHandler func(query string, args []driver.NamedValue) mockSQLResponse) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	resetOHLaoRevealedAPIKeyCacheForTest()

	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)
	if err := channels.Create(&storage.Channel{
		Name:           "XT",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://xt.example.com",
		Username:       "u1",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := rates.Upsert(&storage.RateSnapshot{
		ChannelID:   1,
		ModelName:   "vip",
		Description: "VIP 分组",
		Ratio:       0.08,
	}); err != nil {
		t.Fatalf("upsert rate: %v", err)
	}

	var subDB *sql.DB
	if sqlHandler != nil {
		subDB = openMockSQLDB(t, &mockSQLRecorder{handler: sqlHandler})
	}

	origOpen := openChannelKeysSubDB
	origAdmin := resolveChannelKeysAdminClient
	openChannelKeysSubDB = func(context.Context) (*sql.DB, error) {
		if subDB == nil {
			return nil, errors.New("db not configured")
		}
		return subDB, nil
	}
	resolveChannelKeysAdminClient = func(context.Context, *Deps) (sub2api.AccountAdminClient, string, error) {
		return admin, "http://sub2api.local", nil
	}
	t.Cleanup(func() {
		openChannelKeysSubDB = origOpen
		resolveChannelKeysAdminClient = origAdmin
		resetOHLaoRevealedAPIKeyCacheForTest()
	})

	r := gin.New()
	registerChannels(r.Group("/api"), &Deps{
		Channels:   channels,
		Rates:      rates,
		ChannelSvc: svc,
		Monitor:    mon,
	})
	return r
}

func TestChannelKeysWorkspaceAndGroupUpdateAndSafeDelete(t *testing.T) {
	svc := &channelKeysSvcStub{
		apiKeyChannelServiceStub: apiKeyChannelServiceStub{
			groups: []connector.APIKeyGroup{
				{Name: "vip", Description: "VIP 描述", Ratio: 0.08},
				{Name: "claude", Description: "Claude-Kiro", Ratio: 0.18},
			},
		},
		keysByQuery: []connector.APIKey{
			{ID: 11, Name: "plus", Status: "active", Group: "vip", Key: "sk-plus****1234", GroupRatio: 0},
			{ID: 12, Name: "unsynced", Status: "active", Group: "claude", Key: "sk-unsy****9999", GroupRatio: 0.18},
		},
		revealFn: func(id int64) (string, error) {
			if id == 11 {
				return "sk-plus-full-1234", nil
			}
			return "sk-unsynced-full-9999", nil
		},
	}
	mon := &channelKeysMonitorStub{}
	admin := &channelKeysAdminStub{
		createResp: &sub2api.AdminAccount{ID: 702, Name: "XT · claude", Platform: "anthropic", Status: "active", GroupIDs: []int64{102}},
	}

	r := setupChannelKeysWorkspaceTestEnv(t, svc, mon, admin, func(query string, _ []driver.NamedValue) mockSQLResponse {
		lower := strings.ToLower(query)
		if strings.Contains(lower, "from groups") {
			return mockSQLResponse{
				columns: []string{"id", "name", "platform", "status", "rate_multiplier", "default_mapped_model"},
				rows: [][]driver.Value{
					{int64(101), "openai-vip", "openai", "active", float64(0.12), "gpt-5"},
					{int64(102), "claude-kiro", "anthropic", "active", float64(0.25), "claude-opus"},
				},
			}
		}
		if strings.Contains(lower, "from accounts a") {
			return mockSQLResponse{
				columns: []string{"id", "name", "platform", "base_url", "api_key", "status", "schedulable", "proxy_id", "concurrency", "priority", "rate_multiplier", "group_rates"},
				rows: [][]driver.Value{
					{int64(701), "XT · VIP", "openai", "https://xt.example.com/v1", "sk-plus-full-1234", "active", true, int64(3), int64(12), int64(5), float64(0.08), "101\topenai-vip\t0.12\topenai"},
				},
			}
		}
		return mockSQLResponse{}
	})

	// 1. Workspace load with sync_rates=1
	req := httptest.NewRequest(http.MethodGet, "/api/channels/1/keys-workspace?sync_rates=1", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace status = %d body = %s", rec.Code, rec.Body.String())
	}
	if mon.refreshRateCalls != 1 {
		t.Fatalf("expected RefreshRates called once, got %d", mon.refreshRateCalls)
	}
	if strings.Contains(rec.Body.String(), "sk-plus-full-1234") {
		t.Fatal("workspace response leaked plaintext api key")
	}
	var wsResp struct {
		Data channelKeyWorkspaceResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wsResp); err != nil {
		t.Fatalf("decode workspace: %v", err)
	}
	if !wsResp.Data.CanWrite || !wsResp.Data.Sub2APIConnected {
		t.Fatalf("expected connected & writable workspace, got %+v", wsResp.Data)
	}
	if wsResp.Data.Summary.TotalKeys != 2 || wsResp.Data.Summary.SyncedKeys != 1 || wsResp.Data.Summary.UnsyncedKeys != 1 {
		t.Fatalf("summary = %+v", wsResp.Data.Summary)
	}
	if wsResp.Data.Items[0].GroupRatio != 0.08 || len(wsResp.Data.Items[0].LinkedAccounts) != 1 || wsResp.Data.Items[0].LinkedAccounts[0].ID != 701 {
		t.Fatalf("first key mismatch = %+v", wsResp.Data.Items[0])
	}
	if groups := wsResp.Data.Items[0].LinkedAccounts[0].Groups; len(groups) != 1 || groups[0].ID != 101 || groups[0].Name != "openai-vip" || groups[0].RateMultiplier != 0.12 {
		t.Fatalf("first key bound groups mismatch = %+v", groups)
	}
	if len(wsResp.Data.PlatformDefaults) == 0 || wsResp.Data.PlatformDefaults[0].BaseURL != "https://xt.example.com/v1" {
		t.Fatalf("platform defaults = %+v", wsResp.Data.PlatformDefaults)
	}

	// 2. Sync already-linked key #11 -> 409 duplicate guard
	dupReq := httptest.NewRequest(http.MethodPost, "/api/channels/1/api-keys/11/sync-to-sub2api", strings.NewReader(`{"platform":"openai","base_url":"https://xt.example.com/v1","group_ids":[101]}`))
	dupReq.Header.Set("Content-Type", "application/json")
	dupRec := httptest.NewRecorder()
	r.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict || !strings.Contains(dupRec.Body.String(), `"existing_account_id":701`) {
		t.Fatalf("expected 409 duplicate guard, got %d body=%s", dupRec.Code, dupRec.Body.String())
	}

	// 3. Sync unsynced key #12 -> 200 success
	syncReq := httptest.NewRequest(http.MethodPost, "/api/channels/1/api-keys/12/sync-to-sub2api", strings.NewReader(`{"platform":"anthropic","base_url":"https://xt.example.com","group_ids":[102]}`))
	syncReq.Header.Set("Content-Type", "application/json")
	syncRec := httptest.NewRecorder()
	r.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK || admin.createdReq == nil || admin.createdReq.Credentials["api_key"] != "sk-unsynced-full-9999" {
		t.Fatalf("expected 200 sync existing key, got %d body=%s req=%#v", syncRec.Code, syncRec.Body.String(), admin.createdReq)
	}

	// 4. Group toggle conflict -> confirm retry
	admin.updateGroupsErr = &sub2api.MixedChannelConflictError{Code: "mixed_channel_warning", Message: "混合渠道警告"}
	gReq := httptest.NewRequest(http.MethodPut, "/api/channels/1/keys-workspace/accounts/701/groups", strings.NewReader(`{"group_ids":[101,102]}`))
	gReq.Header.Set("Content-Type", "application/json")
	gRec := httptest.NewRecorder()
	r.ServeHTTP(gRec, gReq)
	if gRec.Code != http.StatusConflict || !strings.Contains(gRec.Body.String(), `"mixed_channel_conflict":true`) {
		t.Fatalf("expected 409 conflict, got %d body=%s", gRec.Code, gRec.Body.String())
	}

	admin.updateGroupsErr = nil
	gReq2 := httptest.NewRequest(http.MethodPut, "/api/channels/1/keys-workspace/accounts/701/groups", strings.NewReader(`{"group_ids":[101,102],"confirm_mixed_channel_risk":true}`))
	gReq2.Header.Set("Content-Type", "application/json")
	gRec2 := httptest.NewRecorder()
	r.ServeHTTP(gRec2, gReq2)
	if gRec2.Code != http.StatusOK || !admin.updatedConfirm || len(admin.updatedGroups) != 2 {
		t.Fatalf("expected 200 retry success, got %d body=%s", gRec2.Code, gRec2.Body.String())
	}

	// 5. Linked safe delete: disable + unbind Sub2API account then delete upstream key
	delReq := httptest.NewRequest(http.MethodPost, "/api/channels/1/api-keys/11/delete", strings.NewReader(`{"sub2api_action":"disable_and_unbind","account_ids":[701]}`))
	delReq.Header.Set("Content-Type", "application/json")
	delRec := httptest.NewRecorder()
	r.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", delRec.Code, delRec.Body.String())
	}
	if len(admin.statusCalls) != 1 || admin.statusCalls[0].accountID != 701 || admin.statusCalls[0].status != "inactive" || admin.statusCalls[0].groupIDs == nil || len(*admin.statusCalls[0].groupIDs) != 0 {
		t.Fatalf("statusCalls = %#v", admin.statusCalls)
	}
	if len(svc.deletedIDs) != 1 || svc.deletedIDs[0] != 11 {
		t.Fatalf("deleted upstream keys = %v", svc.deletedIDs)
	}
}

func TestChannelKeysProvisionNewAPIFindsIDRevealsNormalizesAndHandlesPartialFailure(t *testing.T) {
	svc := &channelKeysSvcStub{
		createFn: func(req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
			return &connector.APIKey{Name: req.Name, Status: "active", Group: req.Group}, nil
		},
		keysByQuery: []connector.APIKey{
			{ID: 88, Name: "ohlao-vip", Status: "active", Group: "vip"},
		},
		revealFn: func(id int64) (string, error) {
			if id == 88 {
				return "rawhexwithoutprefix1234567890", nil
			}
			return "", errors.New("not found")
		},
	}
	admin := &channelKeysAdminStub{
		createResp: &sub2api.AdminAccount{ID: 902, Name: "XT · vip", Platform: "openai", Status: "active", GroupIDs: []int64{101}},
	}
	r := setupChannelKeysWorkspaceTestEnv(t, svc, &channelKeysMonitorStub{}, admin, nil)

	// Full success path: NewAPI missing ID/key on create -> lookup #88 -> reveal -> normalize sk- -> create Sub2API account
	body := `{"name":"ohlao-vip","group":"vip","unlimited_quota":true,"sync_to_sub2api":true,"sub2api":{"platform":"openai","base_url":"https://xt.example.com/v1","group_ids":[101],"concurrency":8,"priority":5}}`
	req := httptest.NewRequest(http.MethodPost, "/api/channels/1/keys-workspace/provision", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("provision status = %d body=%s", rec.Code, rec.Body.String())
	}
	if admin.createdReq == nil || admin.createdReq.Credentials["api_key"] != "sk-rawhexwithoutprefix1234567890" {
		t.Fatalf("expected normalized sk- key sent to Sub2API, got %#v", admin.createdReq)
	}
	if admin.createdIdem != "ohlao-ops-provision-1-88" {
		t.Fatalf("idempotency key = %q", admin.createdIdem)
	}
	if strings.Contains(rec.Body.String(), "rawhexwithoutprefix1234567890") {
		t.Fatal("provision response leaked plaintext key")
	}

	// Partial failure path: upstream key succeeds, Sub2API create fails -> returns partial=true without rollback
	admin.createErr = errors.New("sub2api temporarily unavailable")
	req2 := httptest.NewRequest(http.MethodPost, "/api/channels/1/keys-workspace/provision", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("partial provision status = %d body=%s", rec2.Code, rec2.Body.String())
	}
	var resp struct {
		Data channelKeyProvisionResponse `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode partial: %v", err)
	}
	if !resp.Data.Partial || resp.Data.UpstreamKey == nil || resp.Data.UpstreamKey.ID != 88 || resp.Data.Sub2APIAccount != nil {
		t.Fatalf("unexpected partial response: %+v", resp.Data)
	}
}
