package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func callManualModelSync(t *testing.T, body any, status int) ohlaoModelSyncResult {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/ohlao/key-hub/sync-models", autopilotJSONBody(t, body))
	ohlaoSyncKeyHubModels(c, nil)
	if w.Code != status || strings.Contains(w.Body.String(), "fixture-key") || strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Fatalf("unexpected model sync response: status=%d want=%d, check sanitization", w.Code, status)
	}
	var response struct {
		Data ohlaoModelSyncResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response.Data
}

func TestManualModelSyncRequiresSelectionAndScope(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	t.Setenv("SUB2API_SCHEDULER_WRITE_SCOPES", "")
	s := modelSyncSelection{AccountID: 1, Version: "preview", Models: []string{"m"}}
	for _, body := range []any{gin.H{}, gin.H{"dry_run": false}, gin.H{"dry_run": true, "selections": []modelSyncSelection{s}}, gin.H{"dry_run": false, "selections": []modelSyncSelection{s, s}}, gin.H{"group_id": -1, "dry_run": true}} {
		callManualModelSync(t, body, 400)
	}
	callManualModelSync(t, gin.H{"dry_run": false, "selections": []modelSyncSelection{s}}, 403)
	if normalizeOHLaoAutopilotPolicy(OHLaoAutopilotPolicy{AutoModelSyncEnabled: true}).AutoModelSyncEnabled {
		t.Fatal("legacy auto-write policy enabled")
	}
	if got := missingUpstreamModels(map[string]string{"gpt-*": "custom"}, []string{"gpt-5", "all-*", "other"}); strings.Join(got, ",") != "other" {
		t.Fatalf("would shadow wildcard mapping: %v", got)
	}
}

func TestManualModelSyncPlan(t *testing.T) {
	current := map[string]string{"old": "retired", "family-*": "legacy"}
	upstream := []string{"next", "other", "family-a"}
	mixed := modelSyncSelection{Models: []string{"other"}, Mappings: []modelSyncMapping{{"public", "next"}, {"family-*", "next"}}, RemoveModels: []string{"old"}}
	patch, count, err := mixed.plan(current, upstream)
	if err != nil || count != 3 || patch.Map["public"] != "next" || patch.Map["family-*"] != "next" || patch.Remove[0] != "old" || patch.Add[0] != "other" || current["old"] != "retired" {
		t.Fatalf("incorrect mixed plan: %+v, %d, %v", patch, count, err)
	}
	for _, s := range []modelSyncSelection{
		{Models: []string{"family-a"}}, {Models: []string{"next", "next"}},
		{Models: []string{"next"}, Mappings: []modelSyncMapping{{"next", "other"}}},
		{Mappings: []modelSyncMapping{{"old", "next"}, {"old", "other"}}},
		{Mappings: []modelSyncMapping{{"other", "invalid*"}}},
		{Mappings: []modelSyncMapping{{" ", "next"}}}, {Mappings: []modelSyncMapping{{"family-**", "next"}}},
		{Mappings: []modelSyncMapping{{"old", "next"}}, RemoveModels: []string{"old"}},
		{RemoveModels: []string{"absent"}}, {RemoveModels: []string{"old", "old"}},
		{Mappings: []modelSyncMapping{{"bad*name", "next"}}},
	} {
		if _, _, err := s.plan(current, upstream); err == nil {
			t.Fatalf("accepted invalid selection %+v", s)
		}
	}
	custom := modelSyncSelection{Mappings: []modelSyncMapping{{"manual", "manual"}, {"client-*", "private"}}}
	if _, n, err := custom.plan(nil, nil); err != nil || n != 2 {
		t.Fatalf("manual entries should not require upstream discovery: %v", err)
	}
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	t.Setenv("SUB2API_SCHEDULER_WRITE_SCOPES", "model_mapping")
	mixed.AccountID, mixed.Version = 1, "preview"
	callManualModelSync(t, gin.H{"dry_run": false, "selections": []modelSyncSelection{mixed}}, 403)
}

func TestManualModelSyncRejectsLegacyGroupApply(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	d := openTestSQLiteGorm(t)
	a := storage.OHLaoAutopilotAction{Kind: autopilotKindModelDrift, GroupID: 4, Status: autopilotStatusPending, ActionPayloadJSON: `{"op":"sync_group_models"}`}
	if err := d.DB.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(a.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	ohlaoApplyAutopilotAction(c, d)
	if w.Code != 409 || d.DB.First(&a, a.ID).Error != nil || a.Status != autopilotStatusPending {
		t.Fatalf("legacy apply: %d %s", w.Code, a.Status)
	}
}

func TestManualModelSyncPostgres(t *testing.T) {
	db, _, dsn := newAutopilotPostgresFixture(t)
	t.Setenv("SUB2API_DATABASE_DSN", dsn)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	t.Setenv("SUB2API_SCHEDULER_WRITE_SCOPES", "")
	t.Cleanup(CloseExternalDatabases)
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	var changeDuringProbe atomic.Bool
	var removeModel atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" || !strings.HasSuffix(r.URL.Path, "/v1/models") {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/bad/v1/models":
			http.Error(w, "fixture-key", http.StatusServiceUnavailable)
			return
		case "/second/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"only-second"}]}`)
			return
		}
		if changeDuringProbe.Swap(false) {
			if _, err := db.Exec(`update accounts set credentials=jsonb_set(credentials,'{model_mapping,other}','"alias"') where id=1`); err != nil {
				t.Error(err)
			}
		}
		if removeModel.Load() {
			fmt.Fprint(w, `{"data":[{"id":"alias"}]}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"alias"},{"id":"family-v1"},{"id":"new"},{"id":"new"},{"id":"other"}]}`)
	}))
	defer upstream.Close()
	rateGuardExec(t, db, `alter table accounts add column last_used_at timestamptz;
        insert into accounts(id,name) values (1,'One'),(2,'Two'),(3,'Broken'),(4,'FREE-demo'),(5,'Paused');
        insert into groups(id,name) values(10,'selected'),(11,'elsewhere');
        insert into account_groups(account_id,group_id) values (1,10),(2,10),(3,11);
        update accounts set schedulable=false where id=5;`)
	rateGuardExec(t, db, `update accounts set credentials=jsonb_build_object('api_key','fixture-key','base_url',$1::text || case id when 2 then '/second/v1' when 3 then '/bad' else '' end,'unrelated',42,'model_mapping',case when id=2 then null else '{"old":"old","alias":"target","family-*":"alternate"}'::jsonb end)`, upstream.URL)
	preview := func(group int64) ohlaoModelSyncResult {
		return callManualModelSync(t, gin.H{"dry_run": true, "group_id": group}, 200)
	}
	apply := func(group int64, selections ...modelSyncSelection) ohlaoModelSyncResult {
		return callManualModelSync(t, gin.H{"dry_run": false, "group_id": group, "selections": selections}, 200)
	}
	assertOutbox := func(want int) {
		t.Helper()
		var got int
		if err := db.QueryRow(`select count(*) from scheduler_outbox where event_type='account_changed'`).Scan(&got); err != nil || got != want {
			t.Fatalf("outbox: %v want %d, err=%v", got, want, err)
		}
	}
	first := preview(0)
	if first.CanApply || first.Pending != 2 || first.Failed != 1 || first.Skipped != 1 || len(first.Items) != 4 || strings.Join(first.Items[0].AddedModels, ",") != "new,other" || first.Items[1].AddedModels[0] != "only-second" || first.Items[2].Error != "上游返回 HTTP 503" {
		t.Fatalf("unexpected preview: %+v", first)
	}
	assertOutbox(0)
	t.Setenv("SUB2API_SCHEDULER_WRITE_SCOPES", "model_mapping")
	group := preview(10)
	if !group.CanApply || group.Pending != 1 || group.Skipped != 1 || len(group.Items) != 2 {
		t.Fatalf("group preview: %+v", group)
	}
	one := modelSyncSelection{AccountID: 1, Version: first.Items[0].Version, Models: []string{"new"}}
	two := modelSyncSelection{AccountID: 2, Version: group.Items[1].Version, Models: []string{"only-second"}}
	removeModel.Store(true)
	if got := apply(0, one); got.Failed != 1 || got.Updated != 0 {
		t.Fatalf("stale upstream: %+v", got)
	}
	removeModel.Store(false)
	rateGuardExec(t, db, `update accounts set last_used_at=now() where id=1; delete from account_groups where account_id=2;`)
	if got := apply(10, two); got.Failed != 1 {
		t.Fatalf("moved account: %+v", got)
	}
	rateGuardExec(t, db, `update accounts set schedulable=false where id=2`)
	got := apply(0, one, two)
	if got.Updated != 1 || got.Failed != 1 || got.Checked != 2 || got.Items[0].NextCount != 4 {
		t.Fatalf("partial write: %+v", got)
	}
	var ok bool
	if err := db.QueryRow(`select credentials->'model_mapping'='{"old":"old","alias":"target","family-*":"alternate","new":"new"}'::jsonb and credentials->>'unrelated'='42' from accounts where id=1`).Scan(&ok); err != nil || !ok {
		t.Fatalf("mapping not preserved: %v", err)
	}
	if got := apply(0, one); got.Failed != 1 {
		t.Fatalf("replayed preview: %+v", got)
	}
	assertOutbox(1)
	one.Version = preview(0).Items[0].Version
	one.Models = []string{"other"}
	changeDuringProbe.Store(true)
	if got := apply(0, one); got.Failed != 1 {
		t.Fatalf("concurrent change: %+v", got)
	}
	assertOutbox(1)
	rateGuardExec(t, db, `update accounts set schedulable=true where id=2; insert into account_groups(account_id,group_id) values(2,10);alter table scheduler_outbox add constraint simulate_failure check(account_id<>2);`)
	if got := apply(10, two); got.Failed != 1 || got.Updated != 0 {
		t.Fatalf("expected outbox failure: %+v", got)
	}
	if recheck := preview(10); recheck.Pending != 1 || recheck.Items[1].Version != two.Version {
		t.Fatalf("mapping not rolled back: %+v", recheck)
	}
	rateGuardExec(t, db, `alter table scheduler_outbox drop constraint simulate_failure`)
	if got := apply(10, two); got.Updated != 1 || got.Failed != 0 {
		t.Fatalf("recovery: %+v", got)
	}
	assertOutbox(2)
	if got := preview(0); got.Unchanged != 2 || got.Pending != 0 {
		t.Fatalf("re-read: %+v", got)
	}
	t.Setenv("SUB2API_SCHEDULER_WRITE_SCOPES", "model_mapping_edit")
	state := preview(0)
	a := state.Items[0]
	if !state.CanEdit || a.Version == "" || a.CurrentMapping["alias"] != "target" || len(a.UpstreamModels) != 4 || len(a.AddedModels) != 0 {
		t.Fatalf("no-addition preview not editable: %+v", state)
	}
	mixed := modelSyncSelection{AccountID: 1, Version: a.Version, Mappings: []modelSyncMapping{{"alias", "new"}, {"public", "other"}}, RemoveModels: []string{"old"}}
	invalid := mixed
	invalid.Mappings = []modelSyncMapping{{"alias", "bad*"}}
	if r := apply(0, invalid); r.Failed != 1 {
		t.Fatalf("invalid mapping must reject entire account: %+v", r)
	}
	// Neither an invalid target nor an outbox failure may commit the deletion.
	rateGuardExec(t, db, `alter table scheduler_outbox add constraint simulate_failure check(account_id<>1) not valid`)
	if r := apply(0, mixed); r.Failed != 1 || preview(0).Items[0].Version != a.Version {
		t.Fatalf("mixed rollback: %+v", r)
	}
	assertOutbox(2)
	rateGuardExec(t, db, `alter table scheduler_outbox drop constraint simulate_failure`)
	clear := modelSyncSelection{AccountID: 2, Version: state.Items[1].Version, RemoveModels: []string{"only-second"}}
	if r := apply(0, mixed, clear); r.Updated != 2 || r.Failed != 0 || r.Items[1].NextCount != 0 || r.Items[0].NextCount != a.PrevCount || len(r.Items[0].Mappings) != 2 || len(r.Items[0].RemovedModels) != 1 {
		t.Fatalf("mixed commit and clear in one save: %+v", r)
	}
	if err := db.QueryRow(`select credentials->'model_mapping'='{"new":"new","other":"alias","alias":"new","public":"other","family-*":"alternate"}'::jsonb and credentials->>'unrelated'='42' from accounts where id=1`).Scan(&ok); err != nil || !ok {
		t.Fatalf("mixed patch did not preserve other rules: %v", err)
	}
	if preview(10).Pending != 1 {
		t.Fatal("cleared whitelist not empty on re-read")
	}
	if r := apply(0, mixed); r.Failed != 1 {
		t.Fatalf("stale edit replay: %+v", r)
	}
	offline := modelSyncSelection{AccountID: 3, Version: state.Items[2].Version, RemoveModels: []string{"old"}, Mappings: []modelSyncMapping{{"client-*", "custom-model"}}}
	if r := apply(0, offline); r.Updated != 1 || r.Items[0].NextCount != 3 {
		t.Fatalf("manual mapping and removal without upstream: %+v", r)
	}
	assertOutbox(5)
}

func TestManualModelKeyPostgres(t *testing.T) {
	db, d, dsn := newAutopilotPostgresFixture(t)
	t.Setenv("SUB2API_DATABASE_DSN", dsn)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	t.Cleanup(CloseExternalDatabases)
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	var probes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("wrong key or endpoint")
		}
		fmt.Fprint(w, `{"data":[{"id":"next"}]}`)
	}))
	defer upstream.Close()
	rateGuardExec(t, db, `insert into accounts(id,name) values(1,'First'),(2,'Second'),(3,'Other');`)
	rateGuardExec(t, db, `update accounts set credentials=jsonb_build_object('base_url',$1::text,'api_key','fixture-key','model_mapping',jsonb_build_object(name,name)) where id in (1,2)`, upstream.URL)
	if err := d.DB.Create(&storage.Channel{ID: 7, InstanceID: "main", Name: "relay", SiteURL: "https://relay.example"}).Error; err != nil {
		t.Fatal(err)
	}
	identity := autopilotAccountIdentity(ohlaoAccountKeyBaseline{BaseURL: upstream.URL, APIKey: "fixture-key"})
	raw, _ := json.Marshal(map[int64]string{1: identity, 2: identity})
	snap := storage.OHLaoUpstreamKeySnapshot{ChannelID: 7, UpstreamKeyID: 42, LinkedAccountIDsJSON: "[1]", LinkedCredentialsJSON: string(raw)}
	if err := d.DB.Create(&snap).Error; err != nil {
		t.Fatal(err)
	}
	call := func(key string, body gin.H, status int) ohlaoModelSyncResult {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "channel_id", Value: "7"}, {Key: "key_id", Value: key}}
		c.Request = httptest.NewRequest(http.MethodPost, "/", autopilotJSONBody(t, body))
		ohlaoKeyModels(c, d)
		if w.Code != status || strings.Contains(w.Body.String(), "fixture-key") || strings.Contains(w.Body.String(), "127.0.0.1") || strings.Contains(w.Body.String(), identity) {
			t.Fatalf("key response status=%d want %d; check sanitization", w.Code, status)
		}
		var response struct {
			Data ohlaoModelSyncResult `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	read := gin.H{"dry_run": true}
	call("43", read, 409)
	call("42", gin.H{"dry_run": true, "group_id": 1}, 400)
	initial := call("42", read, 200)
	if len(initial.Items) != 1 || initial.Items[0].CurrentMapping["First"] != "First" || initial.Items[0].Version == "" || probes.Load() != 0 {
		t.Fatalf("initial read: %+v, probes=%d", initial, probes.Load())
	}
	fetched := call("42", gin.H{"dry_run": true, "fetch_upstream": true}, 200)
	if len(fetched.Items) != 1 || strings.Join(fetched.Items[0].AddedModels, ",") != "next" || probes.Load() != 1 {
		t.Fatal("discovery was not scoped to the key")
	}
	change := modelSyncSelection{AccountID: 1, Version: initial.Items[0].Version, Mappings: []modelSyncMapping{{"alias", "custom"}}}
	save := func(s modelSyncSelection, status int) ohlaoModelSyncResult {
		return call("42", gin.H{"dry_run": false, "selections": []modelSyncSelection{s}}, status)
	}
	other := change
	other.AccountID = 2
	save(other, 409)
	bind := func(ids string) {
		t.Helper()
		if err := d.DB.Model(&snap).Update("linked_account_ids_json", ids).Error; err != nil {
			t.Fatal(err)
		}
	}
	bind("[]")
	call("42", read, 409)
	bind("[2]")
	save(change, 409)
	bind("[1,2]")
	if r := save(change, 200); r.Updated != 1 || r.Failed != 0 {
		t.Fatalf("save: %+v", r)
	}
	both := call("42", read, 200)
	if len(both.Items) != 2 || both.Items[0].CurrentMapping["alias"] != "custom" || len(both.Items[1].CurrentMapping) != 1 || both.Items[1].CurrentMapping["Second"] != "Second" {
		t.Fatalf("per-account mappings: %+v", both)
	}
	rateGuardExec(t, db, `update accounts set credentials=jsonb_set(credentials,'{api_key}','"rotated"') where id=1`)
	change.Version = both.Items[0].Version
	save(change, 409)
	call("42", gin.H{"dry_run": true, "fetch_upstream": true}, 409)
	var writes int
	if err := db.QueryRow(`select count(*) from scheduler_outbox`).Scan(&writes); err != nil || writes != 1 || probes.Load() != 1 {
		t.Fatalf("unexpected writes=%d probes=%d err=%v", writes, probes.Load(), err)
	}
}
