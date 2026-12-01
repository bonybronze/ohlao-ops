package api

import "testing"

func TestNormalizeOwnedSiteKindOpenSourceEcosystem(t *testing.T) {
	cases := []struct {
		kind string
		name string
		url  string
		want string
	}{
		{"sub2api", "主站", "https://sub.example.com", "sub2api"},
		{"newapi", "副站", "https://new.example.com", "newapi"},
		{"oneapi", "One-API", "https://one.example.com", "oneapi"},
		{"veloera", "Veloera", "https://vel.example.com", "veloera"},
		{"claude_relay", "CRS", "https://crs.example.com", "claude_relay"},
		{"litellm", "LiteLLM", "https://litellm.example.com", "litellm"},
		{"gptload", "GPT-Load", "https://gptload.example.com", "gptload"},
		{"openai_pool", "Chat2API", "https://chat2.example.com", "openai_pool"},
		{"", "One-Hub 备用号池", "https://hub.example.com", "oneapi"},
		{"", "Claude Relay Pool", "https://crs.example.com", "claude_relay"},
		{"", "LiteLLM Proxy", "https://llm.example.com", "litellm"},
		{"", "GPT-Load Cluster", "https://gl.example.com", "gptload"},
		{"", "VoAPI Gateway", "https://vo.example.com", "openai_pool"},
	}

	for _, tc := range cases {
		if got := normalizeOwnedSiteKind(tc.kind, tc.name, tc.url); got != tc.want {
			t.Fatalf("normalizeOwnedSiteKind(%q, %q, %q) = %q, want %q", tc.kind, tc.name, tc.url, got, tc.want)
		}
	}
}
