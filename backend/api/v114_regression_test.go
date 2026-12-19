package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestOHLaoRuntimeHotStateRedisKeyIncludesLimit(t *testing.T) {
	cfg := ohlaoRuntimeHotStateRedisConfig{KeyPrefix: "ops:hot"}
	w := ohlaoRuntimeWindowFromQuery("5m")
	k5 := ohlaoRuntimeHotStateRedisKey(cfg, w, 5)
	k25 := ohlaoRuntimeHotStateRedisKey(cfg, w, 25)
	if k5 == k25 {
		t.Fatalf("expected distinct Redis keys for different limits, both were %q", k5)
	}
	if k5 != "ops:hot:5m:5" || k25 != "ops:hot:5m:25" {
		t.Fatalf("unexpected keys: k5=%q k25=%q", k5, k25)
	}
}

func TestDeleteOwnedSiteRejectsReferencedInstance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "owned_sites_guard.db"),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	sites := storage.NewOwnedSites(db)
	channels := storage.NewChannels(db)
	target := &storage.OwnedSite{Name: "NewAPI-Alpha", URL: "https://alpha.example.com", SiteKind: "newapi", Enabled: true}
	if err := sites.Create(target); err != nil {
		t.Fatalf("create site: %v", err)
	}
	orphan := &storage.Channel{
		InstanceID:     ownedInstanceID(target.ID),
		Name:           "Alpha-Upstream",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://up.example.com",
		Username:       "u",
		PasswordCipher: "p",
	}
	if err := channels.Create(orphan); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	deps := &Deps{DB: db, OwnedSites: sites, Channels: channels}
	router := gin.New()
	router.DELETE("/api/owned-sites/:id", func(c *gin.Context) { deleteOwnedSite(c, deps) })

	// 1. Blocked with 409 while instance still owns a channel.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/owned-sites/1", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete with active channel status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	// Remove the channel, add a GatewayBinding from another OwnedSite referencing site:1 -> still 409.
	if err := channels.Delete(orphan.ID); err != nil {
		t.Fatalf("delete channel: %v", err)
	}
	poolSite := &storage.OwnedSite{
		Name:     "Pool-Site",
		URL:      "https://pool.example.com",
		SiteKind: "cpa",
		Enabled:  true,
		GatewayBindings: []storage.PoolGatewayBinding{
			{InstanceID: ownedInstanceID(target.ID), TargetID: 9},
		},
	}
	if err := sites.Create(poolSite); err != nil {
		t.Fatalf("create pool site: %v", err)
	}
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, httptest.NewRequest(http.MethodDelete, "/api/owned-sites/1", nil))
	if rec2.Code != http.StatusConflict {
		t.Fatalf("delete with gateway binding status = %d, want 409 (body=%s)", rec2.Code, rec2.Body.String())
	}

	// Remove binding -> deletion succeeds with 200.
	poolSite.GatewayBindings = nil
	if err := sites.Update(poolSite); err != nil {
		t.Fatalf("clear bindings: %v", err)
	}
	rec3 := httptest.NewRecorder()
	router.ServeHTTP(rec3, httptest.NewRequest(http.MethodDelete, "/api/owned-sites/1", nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("delete clean site status = %d, want 200 (body=%s)", rec3.Code, rec3.Body.String())
	}
}
