package api

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestClassifyUpstreamAccountError(t *testing.T) {
	cases := []struct {
		status  int
		message string
		class   string
		cleanup bool
	}{
		{403, "Access forbidden (403): insufficient balance", "insufficient_balance", false},
		{401, "invalid api key", "auth_invalid", false},
		{429, "rate limit exceeded", "rate_limited", false},
		{502, "bad gateway", "upstream_server_error", false},
		{404, "group not found", "upstream_group_removed", true},
		{504, "context deadline exceeded", "upstream_timeout", false},
		{400, "invalid model", "bad_request", false},
	}
	for _, tc := range cases {
		got := classifyUpstreamAccountError(tc.status, tc.message)
		if got == nil || got.Class != tc.class || got.ShouldCleanup != tc.cleanup {
			t.Fatalf("classify(%d,%q) = %+v, want class=%s cleanup=%v", tc.status, tc.message, got, tc.class, tc.cleanup)
		}
	}
}

func TestComputeUpstreamGroupCoverage(t *testing.T) {
	catalog := []storage.OHLaoUpstreamGroupSnapshot{
		{ChannelID: 1, GroupID: 10, Name: "gpt-a"},
		{ChannelID: 1, GroupID: 11, Name: "gpt-b"},
		{ChannelID: 1, GroupID: 12, Name: "gpt-c"},
	}
	snaps := []storage.OHLaoUpstreamKeySnapshot{
		{ChannelID: 1, UpstreamGroupID: 10, UpstreamGroup: "gpt-a", UpstreamStatus: 1},
		{ChannelID: 1, UpstreamGroupID: 99, UpstreamGroup: "deleted-group", UpstreamStatus: 1},
		{ChannelID: 1, UpstreamGroupID: 0, UpstreamGroup: "", UpstreamStatus: 1},
	}
	cov := computeUpstreamGroupCoverage(1, snaps, catalog)
	if cov.UpstreamGroupCount != 3 || cov.CoveredGroupCount != 1 || cov.MissingGroupCount != 2 || cov.OrphanKeyCount != 1 || cov.UngroupedKeyCount != 1 {
		t.Fatalf("unexpected coverage: %+v", cov)
	}
}

func TestEnrichSchedulerUpstreamStatusRenameSemantics(t *testing.T) {
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "ops.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	d := &Deps{DB: db}
	if err := db.Create(&storage.Channel{
		ID:         1,
		InstanceID: "main",
		Name:       "Relay",
		Type:       storage.ChannelTypeSub2API,
		SiteURL:    "https://example.com",
	}).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if err := db.Create(&storage.OHLaoUpstreamGroupSnapshot{
		ChannelID:    1,
		GroupID:      10,
		Name:         "gpt-new",
		PreviousName: "gpt-old",
	}).Error; err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	if err := db.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            1,
		ChannelName:          "Relay",
		UpstreamKeyID:        101,
		KeyName:              "old-key",
		UpstreamGroupID:      10,
		UpstreamGroup:        "gpt-old",
		UpstreamStatus:       1,
		LinkedAccountIDsJSON: "[1001]",
	}).Error; err != nil {
		t.Fatalf("seed old snap: %v", err)
	}
	if err := db.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            1,
		ChannelName:          "Relay",
		UpstreamKeyID:        102,
		KeyName:              "fresh-key",
		UpstreamGroupID:      10,
		UpstreamGroup:        "gpt-new",
		UpstreamStatus:       1,
		LinkedAccountIDsJSON: "[1002]",
	}).Error; err != nil {
		t.Fatalf("seed fresh snap: %v", err)
	}

	items := []ohlaoSchedulerAccount{
		{ID: 1001, Status: "active"},
		{ID: 1002, Status: "active"},
	}
	enrichSchedulerUpstreamStatus(context.Background(), d, items)

	if items[0].UpstreamGroupStatus != "renamed" || items[0].UpstreamGroup != "gpt-old" || items[0].UpstreamGroupCurrent != "gpt-new" {
		t.Fatalf("expected old key to report renamed, got %+v", items[0])
	}
	if items[1].UpstreamGroupStatus != "exists" || items[1].UpstreamGroup != "gpt-new" {
		t.Fatalf("expected newly provisioned key matching current name to report exists, got %+v", items[1])
	}

	// Empty refresh must never wipe the cached catalog.
	if err := refreshChannelUpstreamGroupCatalog(context.Background(), d, storage.Channel{ID: 1, Name: "Relay"}, nil); err != nil {
		t.Fatalf("empty refresh err: %v", err)
	}
	var remaining int64
	if err := db.Model(&storage.OHLaoUpstreamGroupSnapshot{}).Where("channel_id = ?", 1).Count(&remaining).Error; err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("expected cached catalog preserved on empty refresh, got %d rows", remaining)
	}
}
