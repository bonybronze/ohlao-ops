package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestChannelInstances(t *testing.T) {
	d, _, _ := newQuickBootstrapTestDeps(t)
	d.UpstreamModels = storage.NewUpstreamModels(d.DB)
	d.Announcements = storage.NewUpstreamAnnouncements(d.DB)
	d.ChannelSvc = &channelKeysSvcStub{}
	router := gin.New()
	Register(router, d)
	site := storage.OwnedSite{Name: "lab", SiteKind: "newapi", SiteRole: "site", Enabled: true}
	pool := storage.OwnedSite{Name: "pool", SiteKind: "newapi", SiteRole: "pool", Enabled: true}
	for _, s := range []*storage.OwnedSite{&site, &pool} {
		if err := d.OwnedSites.Create(s); err != nil {
			t.Fatal(err)
		}
	}
	lab := ownedInstanceID(site.ID)
	call := func(method, path, owner string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if owner != "" {
			req.Header.Set("X-OPS-Instance", owner)
		}
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s %s: %d want %d %s", method, path, owner, w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	t.Setenv("SUB2API_DATABASE_DSN", "configured")
	seed := func(id uint, owner, marker string) {
		for _, v := range []any{&storage.Channel{ID: id, InstanceID: owner, Name: "same", Type: storage.ChannelTypeNewAPI, SiteURL: "https://same.example", MonitorEnabled: true}, &storage.OHLaoUpstreamKeySnapshot{ChannelID: id, UpstreamKeyID: 42, KeyName: marker, LinkedAccountIDsJSON: "[701]", LinkedGroupIDsJSON: "[902]", HealthFlag: "arbitrage", StandbyApproved: true, UpdatedAt: time.Now()}, &storage.UpstreamModel{ChannelID: id, ModelName: marker, GroupName: marker}, &storage.RateSnapshot{ChannelID: id, ModelName: marker}, &storage.UpstreamAnnouncement{ChannelID: id, Title: marker}, &storage.MonitorLog{ChannelID: id, ErrorMessage: marker}, &storage.RateChangeLog{ChannelID: id, ModelName: marker}} {
			if err := d.DB.Create(v).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	seed(1, "main", "ONLY_SUB")
	if !strings.Contains(call("GET", "/api/ohlao/key-hub/overview", lab, 200), `"total_keys":0`) {
		t.Fatal("empty site inherited inventory")
	}
	if !strings.Contains(call("POST", "/api/ohlao/key-hub/sync", lab, 200), `"channels_scanned":0`) {
		t.Fatal("empty sync escaped its target")
	}
	seed(2, lab, "ONLY_NEW")
	if err := d.DB.Create(&storage.OHLaoSupplyEntry{SiteID: site.ID, ChannelID: 2, KeyID: 42, State: "ready", SalesGroup: "retail", GroupID: 5, Source: "test", AccountID: 29}).Error; err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"", ownedInstanceID(pool.ID), "unknown"} {
		call("GET", "/api/channels", owner, 409)
	}
	for _, path := range []string{"/api/channels/1", "/api/channels/1/keys-workspace", "/api/channels/1/api-keys"} {
		call("GET", path, lab, 404)
	}
	call("POST", "/api/channels/1/disable", lab, 404)
	call("DELETE", "/api/channels/2", "main", 404)
	call("PUT", "/api/channels/2", "main", 404)
	call("POST", "/api/ohlao/upstream-models/sync?channel_ids=1", lab, 404)
	call("POST", "/api/ohlao/key-hub/keys/2/42/standby", "main", 404)
	call("GET", "/api/owned-sites/1/newapi-snapshot", "main", 409)
	call("GET", "/api/ohlao/autopilot/overview", lab, 409)
	for _, path := range []string{"ohlao/key-hub/overview", "ohlao/upstream-models", "ohlao/upstream-models/groups", "channels/rates", "announcements", "monitor-logs", "rate-changes"} {
		got := call("GET", "/api/"+path, lab, 200)
		if strings.Contains(got, "ONLY_SUB") || !strings.Contains(got, "ONLY_NEW") {
			t.Errorf("%s wrong scope %s", path, got)
		}
	}
	check := func(owner, marker string) {
		t.Helper()
		var result struct {
			Data ohlaoKeyHubOverview `json:"data"`
		}
		if err := json.Unmarshal([]byte(call("GET", "/api/ohlao/key-hub/overview", owner, 200)), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Data.Items) != 1 || result.Data.Items[0].KeyName != marker || result.Data.Summary.LinkedKeys != 1 {
			t.Fatalf("wrong station %+v", result.Data)
		}
		item := result.Data.Items[0]
		if marker == "ONLY_NEW" && (len(item.LinkedAccountIDs) != 0 || len(item.LinkedGroupIDs) != 0 || !item.Ready || len(item.Channels) != 1 || item.Channels[0] != 29 || item.HealthFlag != "ok") {
			t.Fatalf("NewAPI links %+v", item)
		}
	}
	check("main", "ONLY_SUB")
	check(lab, "ONLY_NEW")
	t.Setenv("SUB2API_DATABASE_DSN", "")
	check("", "ONLY_NEW")
	call("GET", "/api/channels", "main", 409)
	site.Enabled = false
	if err := d.OwnedSites.Update(&site); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUB2API_DATABASE_DSN", "configured")
	check("", "ONLY_SUB")
	call("GET", "/api/channels", lab, 409)
}
func TestLegacyChannelsAssignedOnce(t *testing.T) {
	d, _, _ := newQuickBootstrapTestDeps(t)
	t.Setenv("SUB2API_DATABASE_DSN", "")
	site := storage.OwnedSite{Name: "lab", SiteKind: "newapi", SiteRole: "site", Enabled: true}
	if err := d.OwnedSites.Create(&site); err != nil {
		t.Fatal(err)
	}
	ch := storage.Channel{Name: "before upgrade"}
	if err := d.Channels.Create(&ch); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Model(&ch).UpdateColumn("instance_id", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := AssignLegacyChannels(d); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUB2API_DATABASE_DSN", "configured")
	if err := AssignLegacyChannels(d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Channels.ForInstance(ownedInstanceID(site.ID)).FindByID(ch.ID); err != nil {
		t.Fatal(err)
	}
}
