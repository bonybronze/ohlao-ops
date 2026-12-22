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
	ohlaoSyncKeyHubModels(c)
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
	one := modelSyncSelection{1, first.Items[0].Version, []string{"new"}}
	two := modelSyncSelection{2, group.Items[1].Version, []string{"only-second"}}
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
}
