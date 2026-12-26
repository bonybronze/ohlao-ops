package modelcatalog

import "testing"

func TestCanonicalModelKeyAndVendor(t *testing.T) {
	if got := CanonicalModelKey("MiniMaxAI/MiniMax-M2.5"); got != "minimax-m2.5" {
		t.Fatalf("CanonicalModelKey = %q, want minimax-m2.5", got)
	}
	if got := CanonicalModelKey("Qwen/Qwen3-14B"); got != "qwen3-14b" {
		t.Fatalf("CanonicalModelKey = %q, want qwen3-14b", got)
	}
	if got := InferVendor("claude-sonnet-4-5", "", ""); got != "Anthropic" {
		t.Fatalf("InferVendor(claude) = %q, want Anthropic", got)
	}
	if got := InferVendor("o3-mini", "", ""); got != "OpenAI" {
		t.Fatalf("InferVendor(o3-mini) = %q, want OpenAI", got)
	}
}

func TestClassifyAndCompareRows(t *testing.T) {
	spec := ModelSpec{
		ModelName:   "sora-2-pro",
		BillingMode: "per_second",
		ModelPrice:  0.5,
		GroupRatio:  1.0,
	}
	Normalize(&spec)
	if spec.Category != CategoryVideo || spec.BillingKind != BillingKindPerSecond || spec.Vendor != "OpenAI" {
		t.Fatalf("unexpected normalize result: %+v", spec)
	}

	next := spec
	next.ModelPrice = 0.6
	ct, _, _, _, pct := CompareRows(&spec, &next)
	if ct != ChangePriceUp || pct < 19.9 || pct > 20.1 {
		t.Fatalf("CompareRows = (%q, %.2f), want (%q, 20.0)", ct, pct, ChangePriceUp)
	}
}
