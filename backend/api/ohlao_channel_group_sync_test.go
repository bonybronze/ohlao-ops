package api

import (
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestNormalizeChannelGroupSyncPolicy(t *testing.T) {
	p, err := normalizeChannelGroupSyncPolicy(channelGroupSyncPolicyInput{
		Enabled:      true,
		Mode:         "invalid",
		GroupPattern: `(?i)^gpt`,
		Platform:     " AUTO ",
		BaseURL:      "https://example.com/v1/",
		GroupIDs:     []int64{7, 7, 0, -1, 3},
		Priority:     -5,
		Concurrency:  999,
		KeyPrefix:    "",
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
	if p.Priority != 0 || p.Concurrency != 200 || p.KeyPrefix != "ops" {
		t.Fatalf("unexpected clamp/default: %+v", p)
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
	if got != "ops-GPT-高配-组" {
		t.Fatalf("unexpected sanitized key name %q", got)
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
	if got := channelGroupSyncBaseURL("", "https://example.com", "openai"); got != "https://example.com/v1" {
		t.Fatalf("openai fallback = %q", got)
	}
	if got := channelGroupSyncBaseURL("https://example.com/v1/", "https://other.example", "openai"); got != "https://example.com/v1" {
		t.Fatalf("explicit base = %q", got)
	}
	if got := channelGroupSyncBaseURL("", "https://example.com", "anthropic"); got != "https://example.com" {
		t.Fatalf("anthropic fallback = %q", got)
	}
}
