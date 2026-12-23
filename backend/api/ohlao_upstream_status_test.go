package api

import (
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
