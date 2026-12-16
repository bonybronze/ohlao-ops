package storage

import (
	"math"
	"testing"
)

func TestInferUpstreamModelVendor(t *testing.T) {
	cases := []struct {
		model    string
		platform string
		existing string
		want     string
	}{
		{"claude-sonnet-5-5", "anthropic", "", "Anthropic"},
		{"gpt-6-astra", "openai", "", "OpenAI"},
		{"o3-mini", "", "", "OpenAI"},
		{"gemini-4-hydrogen", "antigravity", "", "Google"},
		{"deepseek-v4-pro", "openai", "", "DeepSeek"},
		{"MiniMaxAI/MiniMax-M2.5", "openai", "", "MiniMax"},
		{"Qwen/Qwen3-14B", "openai", "", "Qwen"},
		{"NousResearch/Hermes-4-405B", "openai", "", "NousResearch"},
		{"grok-4.6", "openai", "", "xAI"},
		{"kimi-k3.1-pro", "openai", "", "Moonshot"},
		{"glm-4.5", "", "", "Zhipu"},
		{"doubao-seedance-1.0", "", "", "ByteDance"},
		{"kling-v2", "", "", "Kling"},
		{"custom-model", "openai", "", "OpenAI"},
		{"custom-model", "", "openai", "OpenAI"},
	}
	for _, tc := range cases {
		if got := InferUpstreamModelVendor(tc.model, tc.platform, tc.existing); got != tc.want {
			t.Errorf("InferUpstreamModelVendor(%q, %q, %q) = %q, want %q", tc.model, tc.platform, tc.existing, got, tc.want)
		}
	}
}

func TestUpstreamModelsDiffAndBackfill(t *testing.T) {
	db := openTestDB(t)
	store := NewUpstreamModels(db)

	// 1. 首次抓取作为基线，不批量标 added，且自动推断厂商与分组倍率
	baseline := []UpstreamModel{
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     302,
			GroupName:   "GPT 002",
			ModelName:   "gpt-6-astra",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.00001,
			OutputPrice: 0.00005,
			RawJSON:     `{"group":{"id":302,"name":"GPT 002","rate_multiplier":0.035}}`,
		},
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     192,
			GroupName:   "ChatGPT-Pro",
			ModelName:   "claude-sonnet-5-5",
			Platform:    "anthropic",
			BillingMode: "token",
			InputPrice:  0.000003,
			OutputPrice: 0.000015,
			RawJSON:     `{"group":{"id":192,"name":"ChatGPT-Pro","rate_multiplier":0.25}}`,
		},
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     200,
			GroupName:   "Legacy",
			ModelName:   "legacy-model",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.000002,
			OutputPrice: 0.000006,
			RawJSON:     `{"group":{"id":200,"name":"Legacy","rate_multiplier":0.5}}`,
		},
	}

	diff1, err := store.ReplaceChannelWithDiff(1, baseline)
	if err != nil {
		t.Fatalf("baseline ReplaceChannelWithDiff failed: %v", err)
	}
	if diff1.Total() != 0 {
		t.Fatalf("expected 0 baseline diff, got %+v", diff1)
	}

	rows1, err := store.ListAll(UpstreamModelFilter{ChannelID: 1})
	if err != nil || len(rows1) != 3 {
		t.Fatalf("expected 3 rows after baseline, got %d err=%v", len(rows1), err)
	}
	for _, r := range rows1 {
		if r.ModelName == "gpt-6-astra" {
			if r.Vendor != "OpenAI" || math.Abs(r.GroupRatio-0.035) > 1e-9 {
				t.Fatalf("unexpected normalized row: vendor=%q group_ratio=%v", r.Vendor, r.GroupRatio)
			}
		}
	}

	// 2. 第二轮抓取：GPT 002 涨价 (0.035 -> 0.05)、claude 降价 (0.25 -> 0.15)、新增 kimi-k3、下架 legacy-model
	round2 := []UpstreamModel{
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     302,
			GroupName:   "GPT 002",
			ModelName:   "gpt-6-astra",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.00001,
			OutputPrice: 0.00005,
			RawJSON:     `{"group":{"id":302,"name":"GPT 002","rate_multiplier":0.05}}`,
		},
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     192,
			GroupName:   "ChatGPT-Pro",
			ModelName:   "claude-sonnet-5-5",
			Platform:    "anthropic",
			BillingMode: "token",
			InputPrice:  0.000003,
			OutputPrice: 0.000015,
			RawJSON:     `{"group":{"id":192,"name":"ChatGPT-Pro","rate_multiplier":0.15}}`,
		},
		{
			ChannelID:   1,
			ChannelName: "SIX",
			GroupID:     303,
			GroupName:   "Kimi",
			ModelName:   "kimi-k3",
			Platform:    "openai",
			BillingMode: "token",
			InputPrice:  0.000001,
			OutputPrice: 0.000004,
			RawJSON:     `{"group":{"id":303,"name":"Kimi","rate_multiplier":0.1}}`,
		},
	}

	diff2, err := store.ReplaceChannelWithDiff(1, round2)
	if err != nil {
		t.Fatalf("round2 ReplaceChannelWithDiff failed: %v", err)
	}
	if diff2.PriceUp != 1 || diff2.PriceDown != 1 || diff2.Added != 1 || diff2.Removed != 1 {
		t.Fatalf("unexpected diff2: %+v", diff2)
	}

	// 3. 第三轮抓取数据不变：应继承 72h 内的变更标记，且本次不重复写新流水
	diff3, err := store.ReplaceChannelWithDiff(1, round2)
	if err != nil {
		t.Fatalf("round3 ReplaceChannelWithDiff failed: %v", err)
	}
	if diff3.Total() != 0 {
		t.Fatalf("expected 0 new diffs in round3, got %+v", diff3)
	}

	rows3, err := store.ListAll(UpstreamModelFilter{ChannelID: 1})
	if err != nil {
		t.Fatalf("list round3 failed: %v", err)
	}
	statusByModel := map[string]string{}
	for _, r := range rows3 {
		statusByModel[r.ModelName] = r.ChangeStatus
	}
	if statusByModel["gpt-6-astra"] != ModelChangePriceUp ||
		statusByModel["claude-sonnet-5-5"] != ModelChangePriceDown ||
		statusByModel["kimi-k3"] != ModelChangeAdded {
		t.Fatalf("expected retained 72h change statuses, got %+v", statusByModel)
	}

	changes, totalChanges, counts, err := store.ListChanges(UpstreamModelChangeFilter{ChannelID: 1, Limit: 20})
	if err != nil {
		t.Fatalf("ListChanges failed: %v", err)
	}
	if totalChanges != 4 || len(changes) != 4 || counts.Removed != 1 || counts.PriceUp != 1 || counts.PriceDown != 1 || counts.Added != 1 {
		t.Fatalf("unexpected change log: total=%d len=%d counts=%+v", totalChanges, len(changes), counts)
	}

	// 4. 验证 BackfillClassification 能自动修复历史缺失的 vendor 与 group_ratio
	if err := db.Model(&UpstreamModel{}).Where("channel_id = ?", 1).Updates(map[string]any{"vendor": "", "group_ratio": 0}).Error; err != nil {
		t.Fatalf("reset legacy fields failed: %v", err)
	}
	updated, err := store.BackfillClassification()
	if err != nil {
		t.Fatalf("BackfillClassification failed: %v", err)
	}
	if updated != 3 {
		t.Fatalf("expected 3 rows backfilled, got %d", updated)
	}
	vendors, err := store.VendorSummary(1)
	if err != nil || len(vendors) != 3 {
		t.Fatalf("expected 3 inferred vendors after backfill, got %+v err=%v", vendors, err)
	}
}
