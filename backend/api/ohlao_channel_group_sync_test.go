package api

import (
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestNormalizeChannelGroupSyncPolicy(t *testing.T) {
	p, err := normalizeChannelGroupSyncPolicy(channelGroupSyncPolicyInput{
		Enabled:                  true,
		Mode:                     "invalid",
		GroupPattern:             `(?i)^gpt`,
		GroupNames:               []string{" openai-vip ", "OPENAI-VIP", "claude-pro"},
		IntervalMinutes:          9999,
		AutoRenameKeys:           true,
		AutoCleanupStaleAccounts: true,
		AutoDeleteOrphanKeys:     true,
		Platform:                 " AUTO ",
		BaseURL:                  "https://example.com/v1/",
		GroupIDs:                 []int64{7, 7, 0, -1, 3},
		Priority:                 -5,
		Concurrency:              999,
		KeyPrefix:                "",
	}, 12)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if p.ChannelID != 12 || p.Mode != channelGroupSyncModeObserve {
		t.Fatalf("unexpected identity/mode: %+v", p)
	}
	if p.Platform != "" {
		t.Fatalf("expected auto platform normalized to empty string, got %q", p.Platform)
	}
	if p.BaseURL != "https://example.com/v1" {
		t.Fatalf("unexpected base url %q", p.BaseURL)
	}
	if p.Priority != 0 || p.Concurrency != 200 || p.KeyPrefix != "" || p.IntervalMinutes != 24*60 {
		t.Fatalf("unexpected clamp/default: %+v", p)
	}
	if p.AutoDeleteOrphanKeys {
		t.Fatal("AutoDeleteOrphanKeys must be forced false (alert-only)")
	}
	names := decodeChannelGroupSyncGroupNames(p.GroupNamesJSON)
	if len(names) != 2 || names[0] != "openai-vip" || names[1] != "claude-pro" {
		t.Fatalf("unexpected deduped group names: %v", names)
	}
	ids := decodeChannelGroupSyncGroupIDs(p.GroupIDsJSON)
	if len(ids) != 2 || ids[0] != 7 || ids[1] != 3 {
		t.Fatalf("unexpected deduped group ids: %v", ids)
	}
}

func TestChannelGroupSyncPolicyRejectsInvalidRegexAndMissingGroups(t *testing.T) {
	if _, err := normalizeChannelGroupSyncPolicy(channelGroupSyncPolicyInput{GroupPattern: "["}, 1); err == nil {
		t.Fatal("expected invalid regex error")
	}
	if _, err := channelGroupSyncPolicyFromInput(channelGroupSyncPolicyInput{Enabled: true, Mode: "apply"}, 1); err == nil {
		t.Fatal("expected missing local group error in apply mode")
	}
}

func TestSanitizeChannelGroupKeyName(t *testing.T) {
	got := sanitizeChannelGroupKeyName("", "GPT / 高配\t组")
	if got != "GPT-高配-组" {
		t.Fatalf("unexpected sanitized key name %q", got)
	}
	gotPrefixed := sanitizeChannelGroupKeyName("ops", "GPT / 高配\t组")
	if gotPrefixed != "ops-GPT-高配-组" {
		t.Fatalf("unexpected prefixed key name %q", gotPrefixed)
	}
	if got := expectedChannelGroupKeyName("", "Claude Pro"); got != "Claude Pro" {
		t.Fatalf("expected raw group name when prefix empty, got %q", got)
	}
	if got := expectedChannelGroupKeyName("ops", "Claude Pro"); got != "ops-Claude-Pro" {
		t.Fatalf("expected sanitized prefixed name, got %q", got)
	}
	long := sanitizeChannelGroupKeyName("ops", "123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890")
	if len([]rune(long)) > 80 {
		t.Fatalf("key name too long: %d", len([]rune(long)))
	}
}

func TestUpstreamKeyBelongsToGroupAndPattern(t *testing.T) {
	gid := int64(9)
	group := connector.APIKeyGroup{ID: &gid, Name: "GPT-Pro"}
	if !upstreamKeyBelongsToGroup(connector.APIKey{GroupID: &gid, Group: "ignored"}, group) {
		t.Fatal("expected match by group id")
	}
	if !upstreamKeyBelongsToGroup(connector.APIKey{GroupName: "gpt-pro"}, group) {
		t.Fatal("expected case-insensitive match by group name")
	}
	if upstreamKeyBelongsToGroup(connector.APIKey{Group: "other"}, group) {
		t.Fatal("unexpected match for other group")
	}
	if !upstreamGroupMatchesPattern("", "anything") {
		t.Fatal("empty pattern should match all")
	}
	if !upstreamGroupMatchesPattern(`(?i)^gpt`, "GPT-Pro") {
		t.Fatal("expected regex match")
	}
	if upstreamGroupMatchesPattern(`^claude`, "GPT-Pro") {
		t.Fatal("unexpected regex match")
	}
}

func TestChannelGroupSyncBaseURL(t *testing.T) {
	// Sub2API appends /v1 automatically for OpenAI accounts; root URL must stay verbatim.
	if got := channelGroupSyncBaseURL("", "https://example.com", "openai"); got != "https://example.com" {
		t.Fatalf("openai fallback = %q", got)
	}
	if got := channelGroupSyncBaseURL("https://example.com/v1/", "https://other.example", "openai"); got != "https://example.com/v1" {
		t.Fatalf("explicit base = %q", got)
	}
	if got := channelGroupSyncBaseURL("", "https://example.com", "anthropic"); got != "https://example.com" {
		t.Fatalf("anthropic fallback = %q", got)
	}
}

func TestParseOPSChannelOwnershipAndStrictStaleFiltering(t *testing.T) {
	cid, kid, ok := parseOPSChannelOwnership("ops_channel_id=7; upstream_key_id=42; upstream_group=vip")
	if !ok || cid != 7 || kid != 42 {
		t.Fatalf("parseOPSChannelOwnership = (%d, %d, %v)", cid, kid, ok)
	}
	if _, _, ok := parseOPSChannelOwnership("manually created account"); ok {
		t.Fatal("manual note without ops_channel_id must not match")
	}

	ch := storage.Channel{ID: 7, Type: storage.ChannelTypeSub2API, SiteURL: "https://relay.example.com"}
	liveKeys := []connector.APIKey{
		{ID: 42, Key: "sk-live****42"},
	}
	unmatched := []channelKeyAccountRow{
		// Manual account on same host (no ops_channel_id) -> MUST NOT be deleted.
		{Baseline: ohlaoAccountKeyBaseline{ID: 101, Name: "manual", BaseURL: "https://relay.example.com", APIKey: "sk-manual-1"}},
		// Account owned by another channel on same host -> MUST NOT be deleted.
		{Baseline: ohlaoAccountKeyBaseline{ID: 102, Name: "other-ch", BaseURL: "https://relay.example.com", APIKey: "sk-other-2"}},
		// Owned by ch=7 with upstream_key_id=42 which IS live (masked in list) -> MUST NOT be deleted.
		{Baseline: ohlaoAccountKeyBaseline{ID: 103, Name: "live-masked", BaseURL: "https://relay.example.com", APIKey: "sk-live-secret-42"}},
		// Owned by ch=7 with upstream_key_id=99 which is NOT in liveKeys -> MUST be detected as stale.
		{Baseline: ohlaoAccountKeyBaseline{ID: 104, Name: "deleted-key-acc", BaseURL: "https://relay.example.com", APIKey: "sk-deleted-99"}},
	}
	notes := map[int64]string{
		101: "manual note",
		102: "ops_channel_id=8; upstream_key_id=99",
		103: "ops_channel_id=7; upstream_key_id=42; upstream_group=vip",
		104: "ops_channel_id=7; upstream_key_id=99; upstream_group=old",
	}

	stale := filterStaleChannelAccountsWithNotes(ch, liveKeys, unmatched, notes, time.Now())
	if len(stale) != 1 || stale[0].Baseline.ID != 104 {
		t.Fatalf("expected only account #104 stale, got %+v", stale)
	}

	// Empty liveKeys must fail-closed (0 stale accounts).
	if emptyStale := filterStaleChannelAccountsWithNotes(ch, nil, unmatched, notes, time.Now()); len(emptyStale) != 0 {
		t.Fatalf("empty upstreamKeys must fail-closed, got %+v", emptyStale)
	}
}
