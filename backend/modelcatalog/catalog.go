// Package modelcatalog contains pure domain logic for upstream model
// classification, vendor inference, group-ratio extraction, and cross-platform
// price diffing, kept completely free of database/GORM or HTTP dependencies.
package modelcatalog

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// Model category constants for the Upstream Model Plaza filter.
const (
	CategoryText      = "text"
	CategoryImage     = "image"
	CategoryVideo     = "video"
	CategoryAudio     = "audio"
	CategoryEmbedding = "embedding"
	CategoryOther     = "other"
)

// Billing kind constants for the Upstream Model Plaza filter.
const (
	BillingKindToken      = "token"
	BillingKindPerRequest = "per_request"
	BillingKindPerSecond  = "per_second"
	BillingKindExpr       = "expr"
	BillingKindOther      = "other"
)

// Change status constants emitted when comparing upstream model snapshots.
const (
	ChangeAdded     = "added"
	ChangePriceUp   = "price_up"
	ChangePriceDown = "price_down"
	ChangeChanged   = "changed"
	ChangeRemoved   = "removed"
)

// ModelSpec is the pure persistence-agnostic projection of an upstream model
// row used for normalization, classification, vendor inference, and price diff.
type ModelSpec struct {
	ModelName       string
	Platform        string
	Description     string
	Vendor          string
	BillingMode     string
	BillingExpr     string
	Category        string
	BillingKind     string
	Endpoints       string
	GroupRatio      float64
	InputPrice      float64
	OutputPrice     float64
	CacheReadPrice  float64
	CacheWritePrice float64
	PerRequestPrice float64
	ModelRatio      float64
	CompletionRatio float64
	ModelPrice      float64
	QuotaType       int
	PricingJSON     string
	RawJSON         string
}

var canonicalVendorNames = map[string]string{
	"openai":            "OpenAI",
	"anthropic":         "Anthropic",
	"claude":            "Anthropic",
	"google":            "Google",
	"gemini":            "Google",
	"deepseek":          "DeepSeek",
	"deepseek-ai":       "DeepSeek",
	"xai":               "xAI",
	"x-ai":              "xAI",
	"moonshot":          "Moonshot",
	"moonshotai":        "Moonshot",
	"minimax":           "MiniMax",
	"minimaxai":         "MiniMax",
	"qwen":              "Qwen",
	"alibaba":           "Qwen",
	"aliyun":            "Qwen",
	"zhipu":             "Zhipu",
	"zhipuai":           "Zhipu",
	"zai-org":           "Zhipu",
	"bytedance":         "ByteDance",
	"volcengine":        "ByteDance",
	"doubao":            "ByteDance",
	"kling":             "Kling",
	"kuaishou":          "Kling",
	"meta":              "Meta",
	"meta-llama":        "Meta",
	"mistral":           "Mistral",
	"mistralai":         "Mistral",
	"nousresearch":      "NousResearch",
	"midjourney":        "Midjourney",
	"black-forest-labs": "Black Forest Labs",
	"bfl":               "Black Forest Labs",
	"stability":         "Stability",
	"stabilityai":       "Stability",
	"cohere":            "Cohere",
	"perplexity":        "Perplexity",
	"tencent":           "Tencent",
	"baidu":             "Baidu",
	"stepfun":           "StepFun",
	"01-ai":             "01.AI",
	"01.ai":             "01.AI",
	"baai":              "BAAI",
	"thudm":             "Zhipu",
	"google-deepmind":   "Google",
	"nvidia":            "NVIDIA",
	"microsoft":         "Microsoft",
	"amazon":            "Amazon",
}

// CanonicalModelKey builds a normalized model key for cross-channel aggregation
// and official-price alignment: lowercased, trimmed, with known vendor
// namespace prefixes stripped (e.g. "MiniMaxAI/MiniMax-M2.5" -> "minimax-m2.5").
func CanonicalModelKey(modelName string) string {
	key := strings.ToLower(strings.TrimSpace(modelName))
	if key == "" {
		return ""
	}
	if slash := strings.IndexByte(key, '/'); slash > 0 && slash < len(key)-1 {
		ns := key[:slash]
		rest := strings.TrimSpace(key[slash+1:])
		if rest != "" && vendorFromNamespace(ns) != "" {
			return rest
		}
	}
	return key
}

// Normalize fills Category, BillingKind, GroupRatio, and Vendor on spec.
func Normalize(spec *ModelSpec) {
	if spec == nil {
		return
	}
	spec.Category, spec.BillingKind = Classify(spec)
	if ratio := ExtractGroupRatio(spec); ratio > 0 {
		spec.GroupRatio = ratio
	}
	spec.Vendor = InferVendor(spec.ModelName, spec.Platform, spec.Vendor)
}

// ExtractGroupRatio extracts the effective group multiplier from structured
// fields, PricingJSON, or Sub2API RawJSON metadata.
func ExtractGroupRatio(spec *ModelSpec) float64 {
	if spec == nil {
		return 0
	}
	if raw := strings.TrimSpace(spec.RawJSON); raw != "" {
		var meta struct {
			Group struct {
				RateMultiplier       float64 `json:"rate_multiplier"`
				ImageRateIndependent bool    `json:"image_rate_independent"`
				ImageRateMultiplier  float64 `json:"image_rate_multiplier"`
				VideoRateIndependent bool    `json:"video_rate_independent"`
				VideoRateMultiplier  float64 `json:"video_rate_multiplier"`
			} `json:"group"`
		}
		if json.Unmarshal([]byte(raw), &meta) == nil {
			if spec.Category == CategoryImage && meta.Group.ImageRateIndependent && meta.Group.ImageRateMultiplier > 0 {
				return meta.Group.ImageRateMultiplier
			}
			if spec.Category == CategoryVideo && meta.Group.VideoRateIndependent && meta.Group.VideoRateMultiplier > 0 {
				return meta.Group.VideoRateMultiplier
			}
			if meta.Group.RateMultiplier > 0 {
				return meta.Group.RateMultiplier
			}
		}
	}
	if pricing := strings.TrimSpace(spec.PricingJSON); pricing != "" {
		var p struct {
			GroupRatio          float64 `json:"group_ratio"`
			ImageRateMultiplier float64 `json:"image_rate_multiplier"`
			VideoRateMultiplier float64 `json:"video_rate_multiplier"`
		}
		if json.Unmarshal([]byte(pricing), &p) == nil {
			if spec.Category == CategoryImage && p.ImageRateMultiplier > 0 {
				return p.ImageRateMultiplier
			}
			if spec.Category == CategoryVideo && p.VideoRateMultiplier > 0 {
				return p.VideoRateMultiplier
			}
			if p.GroupRatio > 0 {
				return p.GroupRatio
			}
		}
	}
	if spec.GroupRatio > 0 {
		return spec.GroupRatio
	}
	return 0
}

func effectiveGroupRatio(ratio float64) float64 {
	if ratio > 0 && !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
		return ratio
	}
	return 1
}

// InferVendor normalizes an existing vendor name or infers it from model name
// prefixes, keywords, or platform.
func InferVendor(modelName, platform, existing string) string {
	if normalized := normalizeVendorName(existing); normalized != "" {
		return normalized
	}
	name := strings.ToLower(strings.TrimSpace(modelName))
	if name == "" {
		return vendorFromPlatform(platform)
	}

	if slash := strings.IndexByte(name, '/'); slash > 0 {
		ns := name[:slash]
		if v := vendorFromNamespace(ns); v != "" {
			return v
		}
		name = name[slash+1:]
	}

	type vendorRule struct {
		vendor  string
		needles []string
	}
	rules := []vendorRule{
		{vendor: "Anthropic", needles: []string{"claude", "anthropic"}},
		{vendor: "OpenAI", needles: []string{"gpt-", "gpt4", "gpt5", "gpt6", "chatgpt", "codex", "dall-e", "sora", "whisper", "tts-", "text-embedding", "omni-moderation", "davinci", "babbage"}},
		{vendor: "Google", needles: []string{"gemini", "imagen", "veo", "gemma", "learnlm", "nano-banana", "banana"}},
		{vendor: "DeepSeek", needles: []string{"deepseek"}},
		{vendor: "xAI", needles: []string{"grok"}},
		{vendor: "Moonshot", needles: []string{"kimi", "moonshot"}},
		{vendor: "MiniMax", needles: []string{"minimax", "abab", "hailuo"}},
		{vendor: "Qwen", needles: []string{"qwen", "qwq", "qvq", "wan2", "wanx", "cosyvoice", "paraformer"}},
		{vendor: "Zhipu", needles: []string{"glm-", "glm4", "glm5", "chatglm", "cogvideo", "cogview", "codegeex", "zhipu"}},
		{vendor: "ByteDance", needles: []string{"doubao", "seedance", "seedream", "dola", "jimeng", "即梦", "豆包"}},
		{vendor: "Kling", needles: []string{"kling", "kolors", "可灵"}},
		{vendor: "Black Forest Labs", needles: []string{"flux"}},
		{vendor: "Midjourney", needles: []string{"midjourney", "mj-"}},
		{vendor: "Meta", needles: []string{"llama"}},
		{vendor: "Mistral", needles: []string{"mistral", "mixtral", "codestral", "pixtral", "ministral", "devstral"}},
		{vendor: "NousResearch", needles: []string{"hermes-"}},
		{vendor: "Suno", needles: []string{"suno"}},
		{vendor: "Runway", needles: []string{"runway", "gen-3", "gen-4"}},
		{vendor: "Vidu", needles: []string{"vidu"}},
		{vendor: "PixVerse", needles: []string{"pixverse"}},
		{vendor: "Tencent", needles: []string{"hunyuan", "混元"}},
		{vendor: "Baidu", needles: []string{"ernie", "wenxin"}},
		{vendor: "StepFun", needles: []string{"step-"}},
		{vendor: "01.AI", needles: []string{"yi-"}},
		{vendor: "Cohere", needles: []string{"command-r", "command-a", "embed-english", "embed-multilingual", "rerank-"}},
		{vendor: "Perplexity", needles: []string{"sonar", "pplx"}},
		{vendor: "Stability", needles: []string{"stable-diffusion", "sdxl", "sd3"}},
		{vendor: "BAAI", needles: []string{"bge-"}},
	}
	for _, rule := range rules {
		for _, needle := range rule.needles {
			if strings.Contains(name, needle) {
				return rule.vendor
			}
		}
	}

	for _, prefix := range []string{"o1", "o3", "o4"} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") || strings.HasPrefix(name, prefix+"_") {
			return "OpenAI"
		}
	}

	return vendorFromPlatform(platform)
}

func normalizeVendorName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if hit, ok := canonicalVendorNames[strings.ToLower(trimmed)]; ok {
		return hit
	}
	return trimmed
}

func vendorFromNamespace(ns string) string {
	return canonicalVendorNames[strings.ToLower(strings.TrimSpace(ns))]
}

func vendorFromPlatform(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "openai":
		return "OpenAI"
	case "anthropic":
		return "Anthropic"
	case "gemini", "google":
		return "Google"
	default:
		return ""
	}
}

// Classify infers the model category and billing kind from endpoints, model
// name, description, and pricing fields.
func Classify(spec *ModelSpec) (category, billingKind string) {
	if spec == nil {
		return CategoryOther, BillingKindOther
	}
	endpoints := strings.ToLower(spec.Endpoints)
	name := strings.ToLower(spec.ModelName)
	description := strings.ToLower(spec.Description)
	if raw := strings.TrimSpace(spec.RawJSON); raw != "" {
		var meta struct {
			DisplayCategory string `json:"display_category"`
			Tags            string `json:"tags"`
		}
		if json.Unmarshal([]byte(raw), &meta) == nil {
			endpoints += " " + strings.ToLower(meta.Tags)
			description += " " + strings.ToLower(meta.DisplayCategory)
		}
	}
	containsAny := func(hay string, needles ...string) bool {
		for _, needle := range needles {
			if strings.Contains(hay, needle) {
				return true
			}
		}
		return false
	}

	mode := strings.ToLower(spec.BillingMode)
	expr := strings.ToLower(spec.BillingExpr)
	switch {
	case mode == "per_second" || strings.Contains(expr, "second"):
		billingKind = BillingKindPerSecond
	case mode == "per_request" || spec.QuotaType == 1 || spec.ModelPrice > 0 || spec.PerRequestPrice > 0 ||
		strings.Contains(expr, "image_count") || strings.Contains(expr, "video_count") || strings.Contains(expr, "request_count"):
		billingKind = BillingKindPerRequest
	case mode == "token" || spec.QuotaType == 0 && (spec.ModelRatio > 0 || spec.InputPrice > 0 || spec.OutputPrice > 0):
		billingKind = BillingKindToken
	case strings.TrimSpace(spec.BillingExpr) != "":
		billingKind = BillingKindExpr
	default:
		billingKind = BillingKindOther
	}

	imageName := []string{"image", "dall-e", "midjourney", "mj-", "flux", "banana", "seedream", "imagen", "kolors", "stable-diffusion", "绘图", "生图", "图片", "图像", "即梦"}
	videoName := []string{"seedance", "sora", "kling", "veo", "runway", "pixverse", "hailuo", "cogvideo", "video", "happywan", "minimax-h3", "h3-", "mirr-vr", "图生视频", "文生视频"}
	audioName := []string{"audio", "tts", "whisper", "speech", "asr", "suno", "music", "语音", "配音", "音乐"}
	switch {
	case containsAny(endpoints, "video", "sora", "seedance", "kling", "veo", "runway", "pixverse", "hailuo", "vidu", "cogvideo"):
		category = CategoryVideo
	case containsAny(endpoints, "audio", "tts", "speech", "whisper", "transcri", "asr", "music", "suno", "voice"):
		category = CategoryAudio
	case containsAny(endpoints, "image", "dall-e", "midjourney", "flux", "banana", "imagen"):
		category = CategoryImage
	case containsAny(endpoints, "embedding", "rerank", "moderation"):
		category = CategoryEmbedding
	case containsAny(name, imageName...):
		category = CategoryImage
	case containsAny(name, audioName...):
		category = CategoryAudio
	case containsAny(name, videoName...):
		category = CategoryVideo
	case containsAny(name, "embedding", "rerank", "embed"):
		category = CategoryEmbedding
	case containsAny(description, "图生视频", "文生视频", "视频生成", "视频模型"):
		category = CategoryVideo
	case containsAny(description, "语音合成", "语音识别", "文字转语音", "tts", "音乐生成"):
		category = CategoryAudio
	case containsAny(description, "文生图", "图生图", "图像生成", "图片生成", "绘图"):
		category = CategoryImage
	case billingKind == BillingKindPerSecond:
		category = CategoryVideo
	default:
		category = CategoryText
	}
	if category == "" {
		category = CategoryOther
	}
	return category, billingKind
}

// NormalizeSortedCSV deduplicates, trims, and sorts comma-separated tokens.
func NormalizeSortedCSV(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
