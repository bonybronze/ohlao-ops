package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAssignedKeysGuardAndSync(t *testing.T) {
	t.Setenv("SUB2API_DATABASE_DSN", "disabled-test")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/token/":
			fmt.Fprint(w, `{"success":true,"data":{"total":2,"items":[{"id":11,"name":"ONLY_A","status":1,"remain_quota":500},{"id":22,"name":"ONLY_B","status":1,"remain_quota":500}]}}`)
		case "/api/status", "/api/user/self", "/api/user/self/groups", "/api/user/self/groups/":
			fmt.Fprint(w, `{"success":true,"data":{}}`)
		case "/api/token/11/key", "/api/token/22/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"synthetic-test-key"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	d, _, _ := newQuickBootstrapTestDeps(t)
	r := gin.New()
	Register(r, d)
	site := storage.OwnedSite{Name: "Lab", SiteKind: "newapi", SiteRole: "site", Enabled: true}
	if err := d.OwnedSites.Create(&site); err != nil {
		t.Fatal(err)
	}
	b := ownedInstanceID(site.ID)
	call := func(owner, method, path, body string, expect int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-OPS-Instance", owner)
		r.ServeHTTP(w, req)
		if w.Code != expect {
			t.Fatalf("%s %s %s status %d expected %d: %s", owner, method, path, w.Code, expect, w.Body.String())
		}
		return w.Body.String()
	}
	create := func(owner string, ids []int64, expect int) {
		t.Helper()
		raw, _ := json.Marshal(gin.H{"name": "shared", "type": "newapi", "site_url": upstream.URL, "credential_mode": "token", "token_credential": `{"user_id":"1","access_token":"synthetic"}`, "assigned_key_ids": ids, "monitor_enabled": true, "recharge_multiplier": 1})
		call(owner, "POST", "/channels", string(raw), expect)
	}
	create("main", nil, 200)
	initial, err := listAllChannelAPIKeys(context.Background(), d, 1)
	if err != nil || len(initial) != 2 {
		t.Fatal("expected two keys in original account", err)
	}
	snap := storage.OHLaoUpstreamKeySnapshot{ChannelID: 1, UpstreamKeyID: 22, KeyName: "ONLY_B", LinkedAccountIDsJSON: "[8]", MissingStreak: 1}
	if err := d.DB.Create(&snap).Error; err != nil {
		t.Fatal(err)
	}
	call("main", "PUT", "/channels/1", `{"assigned_key_ids":[11]}`, 400)
	if err := d.DB.Model(&snap).UpdateColumn("linked_account_ids_json", "[]").Error; err != nil {
		t.Fatal(err)
	}
	call("main", "PUT", "/channels/1", `{"assigned_key_ids":[11]}`, 200)
	var n int64
	if err := d.DB.Model(&snap).Where("channel_id=1 AND upstream_key_id=22").Count(&n).Error; err != nil || n != 0 {
		t.Fatal("out-of-scope snapshot retained", err)
	}
	create(b, []int64{11}, 400)
	create(b, []int64{22}, 200)
	for _, tc := range []struct {
		owner         string
		id            uint
		key, other    int64
		want, foreign string
	}{{"main", 1, 11, 22, "ONLY_A", "ONLY_B"}, {b, 2, 22, 11, "ONLY_B", "ONLY_A"}} {
		path := fmt.Sprintf("/channels/%d/api-keys", tc.id)
		body := call(tc.owner, "GET", path, "", 200)
		if !strings.Contains(body, tc.want) || strings.Contains(body, tc.foreign) || !strings.Contains(body, `"total":1`) {
			t.Fatal("unexpected list", body)
		}
		path += fmt.Sprintf("/%d", tc.other)
		call(tc.owner, "POST", path+"/reveal", "{}", 404)
		call(tc.owner, "PUT", path, `{"status":"disabled"}`, 404)
		call(tc.owner, "DELETE", path, "", 404)
		call(tc.owner, "POST", path+"/delete", `{"sub2api_action":"delete_account","account_ids":[8]}`, 404)
		call(tc.owner, "POST", path+"/sync-to-sub2api", "{}", 404)
		ctx := context.WithValue(context.Background(), channelOwnerKey{}, tc.owner)
		if _, err := d.ChannelSvc.UpdateAPIKey(ctx, tc.id, tc.other, connector.APIKeyUpdateRequest{}); err != channel.ErrUnassignedKey {
			t.Fatal(err)
		}
		if _, err := d.ChannelSvc.RevealAPIKey(ctx, tc.id, tc.other); err != channel.ErrUnassignedKey {
			t.Fatal(err)
		}
		if err := d.ChannelSvc.DeleteAPIKey(ctx, tc.id, tc.other); err != channel.ErrUnassignedKey {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			out, err := syncUpstreamKeyInventory(ctx, d, false)
			if err != nil || out.KeysUpserted != 1 || out.ChannelsFailed != 0 {
				t.Fatal("sync", out, err)
			}
		}
		var rows []storage.OHLaoUpstreamKeySnapshot
		if err := d.DB.Where("channel_id=?", tc.id).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].UpstreamKeyID != tc.key || rows[0].MissingStreak != 0 {
			t.Fatal("wrong local snapshots", err)
		}
	}
}

func TestPostgresKeyAssignmentConcurrency(t *testing.T) {
	_, _, dsn := newRateGuardPostgresFixture(t)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&storage.Channel{}, &storage.OHLaoSupplyEntry{}, &storage.OwnedSite{}, &storage.OHLaoUpstreamKeySnapshot{}); err != nil {
		t.Fatal(err)
	}
	d, _, _ := newQuickBootstrapTestDeps(t)
	repo := storage.NewChannels(db)
	svc := channel.NewService(repo, storage.NewAuthSessions(db), nil, nil, nil, d.Cipher)
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, owner := range []string{"main", "site:1"} {
		go func() {
			<-start
			_, err := svc.Create(channel.CreateInput{Type: storage.ChannelTypeNewAPI, InstanceID: owner, Name: "shared", SiteURL: "https://upstream.test", Username: "one", Password: "test", AssignedKeyIDs: []int64{20}})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil && second != nil || first == nil && second == nil || !errors.Is(errors.Join(first, second), channel.ErrInvalidInput) {
		t.Fatalf("expected one successful claim and one conflict: %v %v", first, second)
	}
	rows, err := repo.List()
	if err != nil || len(rows) != 1 {
		t.Fatal("wrong claim count", err)
	}
	for _, id := range []int64{21, 22} {
		go func() {
			results <- repo.AppendAssignedKey(&rows[0], id, func(*storage.Channel, []storage.Channel) error { return nil })
		}()
	}
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}
	current, err := repo.FindByID(rows[0].ID)
	if err != nil || !slices.Equal(current.AssignedKeyIDs, []int64{20, 21, 22}) {
		t.Fatal("lost concurrent key creation", err)
	}
	ids := []int64{20, 22}
	if _, err := svc.Update(current.ID, channel.UpdateInput{AssignedKeyIDs: &ids}); err != nil {
		t.Fatal(err)
	}
}
