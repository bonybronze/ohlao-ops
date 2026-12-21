package storage

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 模型分类常量，对应上游模型广场的「分类」筛选。
const (
	CategoryText      = "text"
	CategoryImage     = "image"
	CategoryVideo     = "video"
	CategoryAudio     = "audio"
	CategoryEmbedding = "embedding"
	CategoryOther     = "other"
)

// 计费口径常量，对应上游模型广场的「计费方式」筛选。
const (
	BillingKindToken      = "token"
	BillingKindPerRequest = "per_request"
	BillingKindPerSecond  = "per_second"
	BillingKindExpr       = "expr"
	BillingKindOther      = "other"
)

// 模型变更状态常量，用于模型广场列表高亮与近期异动流水。
const (
	ModelChangeAdded     = "added"
	ModelChangePriceUp   = "price_up"
	ModelChangePriceDown = "price_down"
	ModelChangeChanged   = "changed"
	ModelChangeRemoved   = "removed"

	modelChangeRetentionWindow = 72 * time.Hour
	modelChangeLogRetention    = 14 * 24 * time.Hour
)

// UpstreamModel 上游模型广场抓取结果，一行 = 渠道 × 分组 × 模型。
type UpstreamModel struct {
	ID          uint   `gorm:"primaryKey"`
	ChannelID   uint   `gorm:"index:idx_upstream_model_key,unique;index:idx_upstream_model_ch_fetched;index:idx_upstream_model_ch_change"`
	GroupName   string `gorm:"size:191;index:idx_upstream_model_key,unique"`
	ModelName   string `gorm:"size:191;index:idx_upstream_model_key,unique"`
	ChannelName string `gorm:"size:191;index"`
	SiteURL     string `gorm:"size:255"`
	Platform    string `gorm:"size:64;index"`
	GroupID     int64
	Description string `gorm:"type:text"`
	Vendor      string `gorm:"size:128;index"`
	BillingMode string `gorm:"size:64"`
	BillingExpr string `gorm:"type:text"`
	Category    string `gorm:"size:32;index"`
	BillingKind string `gorm:"size:32;index"`
	Endpoints   string `gorm:"type:text"`
	Groups      string `gorm:"type:text"`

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

	PricingJSON  string `gorm:"type:text"`
	OfficialJSON string `gorm:"type:text"`
	RawJSON      string `gorm:"type:text"`

	ChangeStatus    string `gorm:"size:24;index;index:idx_upstream_model_ch_change"`
	ChangeSummary   string `gorm:"type:text"`
	PrevGroupRatio  float64
	PrevInputPrice  float64
	PrevOutputPrice float64
	PrevModelRatio  float64
	PrevModelPrice  float64
	ChangedAt       *time.Time `gorm:"index"`

	FetchedAt time.Time `gorm:"index;index:idx_upstream_model_ch_fetched"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// UpstreamModelChange 记录上游模型广场每次抓取发现的新增、涨价、降价、配置变更与下架流水。
type UpstreamModelChange struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ChannelID     uint      `gorm:"index;index:idx_upstream_model_change_ch_det" json:"channel_id"`
	ChannelName   string    `gorm:"size:191;index" json:"channel_name"`
	GroupID       int64     `json:"group_id"`
	GroupName     string    `gorm:"size:191;index" json:"group_name"`
	ModelName     string    `gorm:"size:191;index" json:"model_name"`
	Vendor        string    `gorm:"size:128;index" json:"vendor"`
	Category      string    `gorm:"size:32;index" json:"category"`
	ChangeType    string    `gorm:"size:24;index;index:idx_upstream_model_change_type_det" json:"change_type"`
	ChangeSummary string    `gorm:"type:text" json:"change_summary"`
	BeforeMetric  string    `gorm:"size:191" json:"before_metric"`
	AfterMetric   string    `gorm:"size:191" json:"after_metric"`
	DeltaPct      float64   `json:"delta_pct"`
	DetectedAt    time.Time `gorm:"index;index:idx_upstream_model_change_ch_det;index:idx_upstream_model_change_type_det" json:"detected_at"`
}

// UpstreamModelDiffSummary 单次或汇总差分计数。
type UpstreamModelDiffSummary struct {
	Added     int `json:"added"`
	PriceUp   int `json:"price_up"`
	PriceDown int `json:"price_down"`
	Changed   int `json:"changed"`
	Removed   int `json:"removed"`
}

func (d UpstreamModelDiffSummary) Total() int {
	return d.Added + d.PriceUp + d.PriceDown + d.Changed + d.Removed
}

func (d *UpstreamModelDiffSummary) Add(other UpstreamModelDiffSummary) {
	d.Added += other.Added
	d.PriceUp += other.PriceUp
	d.PriceDown += other.PriceDown
	d.Changed += other.Changed
	d.Removed += other.Removed
}

// UpstreamModels 上游模型广场仓储。
type UpstreamModels struct{ db *gorm.DB }

func (s *UpstreamModels) ForInstance(id string) *UpstreamModels {
	return NewUpstreamModels(InstanceRows(s.db, id))
}
func NewUpstreamModels(db *gorm.DB) *UpstreamModels { return &UpstreamModels{db: db} }

// ReplaceChannel 用一次抓取结果整体替换某个渠道的模型清单，并自动计算与上一轮快照的变更。
// 注意：rate_snapshots 由倍率监控（分组倍率）维护，模型广场不再往里投影，避免两张口径互相覆盖。
func (s *UpstreamModels) ReplaceChannel(channelID uint, rows []UpstreamModel) error {
	_, err := s.ReplaceChannelWithDiff(channelID, rows)
	return err
}

// ReplaceChannelWithDiff 以增量方式同步指定渠道模型清单并返回本次抓取识别到的新增/涨价/降价/变更/下架统计。
// 保护策略：若库内已有基线而本次传入为空（上游临时空返回），保留原库存避免清空基线；
// 正常同步时仅增/改/删差异行，大幅降低 SQLite WAL 与 PostgreSQL dead tuples 写放大。
func (s *UpstreamModels) ReplaceChannelWithDiff(channelID uint, rows []UpstreamModel) (UpstreamModelDiffSummary, error) {
	var diff UpstreamModelDiffSummary
	now := time.Now()
	prepared := make([]UpstreamModel, len(rows))
	copy(prepared, rows)
	for i := range prepared {
		NormalizeUpstreamModelRow(&prepared[i])
		if prepared[i].FetchedAt.IsZero() {
			prepared[i].FetchedAt = now
		}
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		var prevRows []UpstreamModel
		if err := tx.Where("channel_id = ?", channelID).Find(&prevRows).Error; err != nil {
			return err
		}

		hasBaseline := len(prevRows) > 0
		if hasBaseline && len(prepared) == 0 {
			// 上游接口空返回保护：不清空原库存、不破坏历史基线。
			return nil
		}

		prevByKey := make(map[string]UpstreamModel, len(prevRows))
		for i := range prevRows {
			NormalizeUpstreamModelRow(&prevRows[i])
			prevByKey[upstreamModelRowKey(prevRows[i].GroupName, prevRows[i].ModelName)] = prevRows[i]
		}

		changes := make([]UpstreamModelChange, 0)
		seen := make(map[string]bool, len(prepared))
		toInsert := make([]UpstreamModel, 0)
		toUpdate := make([]UpstreamModel, 0)
		unchangedIDs := make([]uint, 0, len(prepared))

		for i := range prepared {
			row := &prepared[i]
			key := upstreamModelRowKey(row.GroupName, row.ModelName)
			seen[key] = true
			if !hasBaseline {
				row.ChangeStatus = ""
				row.ChangeSummary = ""
				row.ChangedAt = nil
				toInsert = append(toInsert, *row)
				continue
			}

			prev, existed := prevByKey[key]
			if !existed {
				ts := now
				row.ChangeStatus = ModelChangeAdded
				row.ChangeSummary = "新上架"
				row.ChangedAt = &ts
				diff.Added++
				changes = append(changes, UpstreamModelChange{
					ChannelID:     row.ChannelID,
					ChannelName:   row.ChannelName,
					GroupID:       row.GroupID,
					GroupName:     row.GroupName,
					ModelName:     row.ModelName,
					Vendor:        row.Vendor,
					Category:      row.Category,
					ChangeType:    ModelChangeAdded,
					ChangeSummary: "新上架",
					AfterMetric:   formatUpstreamPriceMetric(row),
					DetectedAt:    now,
				})
				toInsert = append(toInsert, *row)
				continue
			}

			row.ID = prev.ID
			row.CreatedAt = prev.CreatedAt
			changeType, summary, beforeMetric, afterMetric, deltaPct := compareUpstreamModelRows(&prev, row)
			if changeType != "" {
				ts := now
				row.ChangeStatus = changeType
				row.ChangeSummary = summary
				row.PrevGroupRatio = prev.GroupRatio
				row.PrevInputPrice = prev.InputPrice
				row.PrevOutputPrice = prev.OutputPrice
				row.PrevModelRatio = prev.ModelRatio
				row.PrevModelPrice = prev.ModelPrice
				row.ChangedAt = &ts
				switch changeType {
				case ModelChangePriceUp:
					diff.PriceUp++
				case ModelChangePriceDown:
					diff.PriceDown++
				case ModelChangeChanged:
					diff.Changed++
				}
				changes = append(changes, UpstreamModelChange{
					ChannelID:     row.ChannelID,
					ChannelName:   row.ChannelName,
					GroupID:       row.GroupID,
					GroupName:     row.GroupName,
					ModelName:     row.ModelName,
					Vendor:        row.Vendor,
					Category:      row.Category,
					ChangeType:    changeType,
					ChangeSummary: summary,
					BeforeMetric:  beforeMetric,
					AfterMetric:   afterMetric,
					DeltaPct:      deltaPct,
					DetectedAt:    now,
				})
				toUpdate = append(toUpdate, *row)
			} else if prev.ChangeStatus != "" && prev.ChangedAt != nil && now.Sub(*prev.ChangedAt) <= modelChangeRetentionWindow {
				// 保留 72 小时内的最近一次实质变动，防止小时级自动抓取抹掉当天涨跌提示。
				ts := *prev.ChangedAt
				row.ChangeStatus = prev.ChangeStatus
				row.ChangeSummary = prev.ChangeSummary
				row.PrevGroupRatio = prev.PrevGroupRatio
				row.PrevInputPrice = prev.PrevInputPrice
				row.PrevOutputPrice = prev.PrevOutputPrice
				row.PrevModelRatio = prev.PrevModelRatio
				row.PrevModelPrice = prev.PrevModelPrice
				row.ChangedAt = &ts
				if upstreamModelRowSubstantiallyEqual(&prev, row) {
					unchangedIDs = append(unchangedIDs, prev.ID)
				} else {
					toUpdate = append(toUpdate, *row)
				}
			} else {
				row.ChangeStatus = ""
				row.ChangeSummary = ""
				row.PrevGroupRatio = 0
				row.PrevInputPrice = 0
				row.PrevOutputPrice = 0
				row.PrevModelRatio = 0
				row.PrevModelPrice = 0
				row.ChangedAt = nil
				if upstreamModelRowSubstantiallyEqual(&prev, row) {
					unchangedIDs = append(unchangedIDs, prev.ID)
				} else {
					toUpdate = append(toUpdate, *row)
				}
			}
		}

		toDeleteIDs := make([]uint, 0)
		if hasBaseline && len(prepared) > 0 {
			for i := range prevRows {
				prev := prevRows[i]
				key := upstreamModelRowKey(prev.GroupName, prev.ModelName)
				if seen[key] {
					continue
				}
				toDeleteIDs = append(toDeleteIDs, prev.ID)
				diff.Removed++
				changes = append(changes, UpstreamModelChange{
					ChannelID:     prev.ChannelID,
					ChannelName:   prev.ChannelName,
					GroupID:       prev.GroupID,
					GroupName:     prev.GroupName,
					ModelName:     prev.ModelName,
					Vendor:        prev.Vendor,
					Category:      prev.Category,
					ChangeType:    ModelChangeRemoved,
					ChangeSummary: "上游分组已下架",
					BeforeMetric:  formatUpstreamPriceMetric(&prev),
					DetectedAt:    now,
				})
			}
		}

		for start := 0; start < len(toDeleteIDs); start += 500 {
			end := start + 500
			if end > len(toDeleteIDs) {
				end = len(toDeleteIDs)
			}
			if err := tx.Where("id IN ?", toDeleteIDs[start:end]).Delete(&UpstreamModel{}).Error; err != nil {
				return err
			}
		}
		if len(toInsert) > 0 {
			if err := tx.CreateInBatches(toInsert, 200).Error; err != nil {
				return err
			}
		}
		for i := range toUpdate {
			if err := tx.Save(&toUpdate[i]).Error; err != nil {
				return err
			}
		}
		for start := 0; start < len(unchangedIDs); start += 500 {
			end := start + 500
			if end > len(unchangedIDs) {
				end = len(unchangedIDs)
			}
			if err := tx.Model(&UpstreamModel{}).
				Where("id IN ?", unchangedIDs[start:end]).
				Updates(map[string]any{"fetched_at": now}).Error; err != nil {
				return err
			}
		}
		if len(changes) > 0 {
			if err := tx.CreateInBatches(changes, 200).Error; err != nil {
				return err
			}
		}
		cutoff := now.Add(-modelChangeLogRetention)
		if err := tx.Where("channel_id = ? AND detected_at < ?", channelID, cutoff).Delete(&UpstreamModelChange{}).Error; err != nil {
			return err
		}
		return nil
	})
	return diff, err
}

func upstreamModelRowSubstantiallyEqual(a, b *UpstreamModel) bool {
	if a == nil || b == nil {
		return false
	}
	return a.ChannelName == b.ChannelName &&
		a.SiteURL == b.SiteURL &&
		a.Platform == b.Platform &&
		a.GroupID == b.GroupID &&
		a.Description == b.Description &&
		a.Vendor == b.Vendor &&
		a.BillingMode == b.BillingMode &&
		a.BillingExpr == b.BillingExpr &&
		a.Category == b.Category &&
		a.BillingKind == b.BillingKind &&
		a.Endpoints == b.Endpoints &&
		a.Groups == b.Groups &&
		math.Abs(a.GroupRatio-b.GroupRatio) <= 1e-9 &&
		math.Abs(a.InputPrice-b.InputPrice) <= 1e-12 &&
		math.Abs(a.OutputPrice-b.OutputPrice) <= 1e-12 &&
		math.Abs(a.CacheReadPrice-b.CacheReadPrice) <= 1e-12 &&
		math.Abs(a.CacheWritePrice-b.CacheWritePrice) <= 1e-12 &&
		math.Abs(a.PerRequestPrice-b.PerRequestPrice) <= 1e-9 &&
		math.Abs(a.ModelRatio-b.ModelRatio) <= 1e-9 &&
		math.Abs(a.CompletionRatio-b.CompletionRatio) <= 1e-9 &&
		math.Abs(a.ModelPrice-b.ModelPrice) <= 1e-9 &&
		a.QuotaType == b.QuotaType &&
		a.PricingJSON == b.PricingJSON &&
		a.OfficialJSON == b.OfficialJSON &&
		a.RawJSON == b.RawJSON &&
		a.ChangeStatus == b.ChangeStatus &&
		a.ChangeSummary == b.ChangeSummary &&
		sameTimePtr(a.ChangedAt, b.ChangedAt)
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Equal(*b)
}

// CanonicalUpstreamModelKey 生成跨渠道聚合与官价对齐用的规范模型键：
// 小写去空白，若带有已知厂商命名空间前缀（如 MiniMaxAI/MiniMax-M2.5、Qwen/Qwen3-14B），剥离前缀统一对齐本体。
func CanonicalUpstreamModelKey(modelName string) string {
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

func upstreamModelRowKey(groupName, modelName string) string {
	return strings.TrimSpace(groupName) + "\x00" + strings.TrimSpace(modelName)
}

// NormalizeUpstreamModelRow 补齐单行的分类、计费口径、分组倍率与厂商。
func NormalizeUpstreamModelRow(row *UpstreamModel) {
	if row == nil {
		return
	}
	row.Category, row.BillingKind = ClassifyUpstreamModel(row)
	if ratio := ExtractUpstreamGroupRatio(row); ratio > 0 {
		row.GroupRatio = ratio
	}
	row.Vendor = InferUpstreamModelVendor(row.ModelName, row.Platform, row.Vendor)
}

// ExtractUpstreamGroupRatio 从字段、PricingJSON 或 Sub2API RawJSON 提取有效分组倍率。
func ExtractUpstreamGroupRatio(row *UpstreamModel) float64 {
	if row == nil {
		return 0
	}
	if raw := strings.TrimSpace(row.RawJSON); raw != "" {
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
			if row.Category == CategoryImage && meta.Group.ImageRateIndependent && meta.Group.ImageRateMultiplier > 0 {
				return meta.Group.ImageRateMultiplier
			}
			if row.Category == CategoryVideo && meta.Group.VideoRateIndependent && meta.Group.VideoRateMultiplier > 0 {
				return meta.Group.VideoRateMultiplier
			}
			if meta.Group.RateMultiplier > 0 {
				return meta.Group.RateMultiplier
			}
		}
	}
	if pricing := strings.TrimSpace(row.PricingJSON); pricing != "" {
		var p struct {
			GroupRatio          float64 `json:"group_ratio"`
			ImageRateMultiplier float64 `json:"image_rate_multiplier"`
			VideoRateMultiplier float64 `json:"video_rate_multiplier"`
		}
		if json.Unmarshal([]byte(pricing), &p) == nil {
			if row.Category == CategoryImage && p.ImageRateMultiplier > 0 {
				return p.ImageRateMultiplier
			}
			if row.Category == CategoryVideo && p.VideoRateMultiplier > 0 {
				return p.VideoRateMultiplier
			}
			if p.GroupRatio > 0 {
				return p.GroupRatio
			}
		}
	}
	if row.GroupRatio > 0 {
		return row.GroupRatio
	}
	return 0
}

func effectiveGroupRatio(ratio float64) float64 {
	if ratio > 0 && !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
		return ratio
	}
	return 1
}

// InferUpstreamModelVendor 规范化已有厂商名，或从模型名前缀 / 关键字 / 平台推断模型厂商。
func InferUpstreamModelVendor(modelName, platform, existing string) string {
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
		// 去掉组织前缀后继续用模型本体推断（如 accounts/fireworks/models/...）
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

	// OpenAI o1 / o3 / o4 推理系列（精准前缀避免误伤其他词）
	for _, prefix := range []string{"o1", "o3", "o4"} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") || strings.HasPrefix(name, prefix+"_") {
			return "OpenAI"
		}
	}

	return vendorFromPlatform(platform)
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

func isCNYModelPriceRow(row *UpstreamModel) bool {
	if row == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(row.Platform), "third_party_media")
}

func modelPriceCurrencySymbol(row *UpstreamModel) string {
	if isCNYModelPriceRow(row) {
		return "¥"
	}
	return "$"
}

func normalizeSortedCSV(raw string) string {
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

func compareUpstreamModelRows(prev, curr *UpstreamModel) (changeType, summary, beforeMetric, afterMetric string, deltaPct float64) {
	prevGR := effectiveGroupRatio(prev.GroupRatio)
	currGR := effectiveGroupRatio(curr.GroupRatio)
	sym := modelPriceCurrencySymbol(curr)

	// 1. 按次/按秒固定单价比较（第三方媒体 / NewAPI ModelPrice / Sub2API PerRequestPrice）
	if prev.ModelPrice > 0 || curr.ModelPrice > 0 {
		prevVal := prev.ModelPrice * prevGR
		currVal := curr.ModelPrice * currGR
		if prevVal > 0 && currVal > 0 {
			if math.Abs(currVal-prevVal)/prevVal > 0.001 {
				pct := (currVal - prevVal) / prevVal * 100
				beforeMetric = fmt.Sprintf("%s%.4f", sym, prevVal)
				afterMetric = fmt.Sprintf("%s%.4f", sym, currVal)
				if currVal > prevVal {
					return ModelChangePriceUp, fmt.Sprintf("单价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ModelChangePriceDown, fmt.Sprintf("单价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
		} else if (prev.ModelPrice > 0) != (curr.ModelPrice > 0) {
			return ModelChangeChanged, "计费模式切换（按次 ↔ 按量）", formatUpstreamPriceMetric(prev), formatUpstreamPriceMetric(curr), 0
		}
	}
	if prev.PerRequestPrice > 0 || curr.PerRequestPrice > 0 {
		prevVal := prev.PerRequestPrice * prevGR
		currVal := curr.PerRequestPrice * currGR
		if prevVal > 0 && currVal > 0 {
			if math.Abs(currVal-prevVal)/prevVal > 0.001 {
				pct := (currVal - prevVal) / prevVal * 100
				beforeMetric = fmt.Sprintf("$%.4f/次", prevVal)
				afterMetric = fmt.Sprintf("$%.4f/次", currVal)
				if currVal > prevVal {
					return ModelChangePriceUp, fmt.Sprintf("按次价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ModelChangePriceDown, fmt.Sprintf("按次价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
		} else if (prev.PerRequestPrice > 0) != (curr.PerRequestPrice > 0) {
			return ModelChangeChanged, "计费模式切换（按次 ↔ 按量）", formatUpstreamPriceMetric(prev), formatUpstreamPriceMetric(curr), 0
		}
	}

	// 2. Sub2API Token 折后单价比较（input_price / output_price × group_ratio + 缓存价）
	if (prev.InputPrice > 0 || prev.OutputPrice > 0) && (curr.InputPrice > 0 || curr.OutputPrice > 0) {
		prevIn := prev.InputPrice * 1_000_000 * prevGR
		prevOut := prev.OutputPrice * 1_000_000 * prevGR
		currIn := curr.InputPrice * 1_000_000 * currGR
		currOut := curr.OutputPrice * 1_000_000 * currGR
		prevSum := prevIn + prevOut
		currSum := currIn + currOut
		if prevSum > 0 && math.Abs(currSum-prevSum)/prevSum > 0.001 {
			pct := (currSum - prevSum) / prevSum * 100
			baseUnchanged := math.Abs(prev.InputPrice-curr.InputPrice) <= 1e-12 && math.Abs(prev.OutputPrice-curr.OutputPrice) <= 1e-12
			if baseUnchanged && math.Abs(prevGR-currGR) > 1e-6 {
				beforeMetric = fmt.Sprintf("%.4g× ($%.4g/$%.4g)", prevGR, prevIn, prevOut)
				afterMetric = fmt.Sprintf("%.4g× ($%.4g/$%.4g)", currGR, currIn, currOut)
				if currSum > prevSum {
					return ModelChangePriceUp, fmt.Sprintf("分组倍率 %.4g× → %.4g× (+%.1f%%)", prevGR, currGR, pct), beforeMetric, afterMetric, pct
				}
				return ModelChangePriceDown, fmt.Sprintf("分组倍率 %.4g× → %.4g× (%.1f%%)", prevGR, currGR, pct), beforeMetric, afterMetric, pct
			}
			beforeMetric = fmt.Sprintf("$%.4g / $%.4g", prevIn, prevOut)
			afterMetric = fmt.Sprintf("$%.4g / $%.4g", currIn, currOut)
			if currSum > prevSum {
				return ModelChangePriceUp, fmt.Sprintf("折后每百万 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ModelChangePriceDown, fmt.Sprintf("折后每百万 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		// 输入输出反向调价但总和抵消，不漏报
		inChanged := prevIn > 0 && math.Abs(currIn-prevIn)/prevIn > 0.001
		outChanged := prevOut > 0 && math.Abs(currOut-prevOut)/prevOut > 0.001
		if inChanged || outChanged {
			beforeMetric = fmt.Sprintf("$%.4g / $%.4g", prevIn, prevOut)
			afterMetric = fmt.Sprintf("$%.4g / $%.4g", currIn, currOut)
			return ModelChangeChanged, fmt.Sprintf("输入/输出结构调价 %s → %s", beforeMetric, afterMetric), beforeMetric, afterMetric, 0
		}
		// 缓存读/写价变更监测
		prevCache := (prev.CacheReadPrice + prev.CacheWritePrice) * 1_000_000 * prevGR
		currCache := (curr.CacheReadPrice + curr.CacheWritePrice) * 1_000_000 * currGR
		if prevCache > 0 && currCache > 0 && math.Abs(currCache-prevCache)/prevCache > 0.005 {
			pct := (currCache - prevCache) / prevCache * 100
			beforeMetric = fmt.Sprintf("缓存 $%.4g", prevCache)
			afterMetric = fmt.Sprintf("缓存 $%.4g", currCache)
			if currCache > prevCache {
				return ModelChangePriceUp, fmt.Sprintf("缓存价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ModelChangePriceDown, fmt.Sprintf("缓存价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
	}

	// 3. NewAPI 模型倍率 × 分组倍率（同时监测 CompletionRatio 输出倍率变化）
	if prev.ModelRatio > 0 && curr.ModelRatio > 0 {
		prevIn := prev.ModelRatio * prevGR
		currIn := curr.ModelRatio * currGR
		prevComp := prev.CompletionRatio
		currComp := curr.CompletionRatio
		prevEff := prevIn
		currEff := currIn
		if prevComp > 0 && currComp > 0 {
			prevEff = prevIn * (1 + prevComp)
			currEff = currIn * (1 + currComp)
		}
		if prevEff > 0 && math.Abs(currEff-prevEff)/prevEff > 0.001 {
			pct := (currEff - prevEff) / prevEff * 100
			if math.Abs(prevIn-currIn) <= 1e-9 && math.Abs(prevComp-currComp) > 1e-6 {
				beforeMetric = fmt.Sprintf("输出 %.4g×", prevComp)
				afterMetric = fmt.Sprintf("输出 %.4g×", currComp)
				if currEff > prevEff {
					return ModelChangePriceUp, fmt.Sprintf("补全倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ModelChangePriceDown, fmt.Sprintf("补全倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			beforeMetric = fmt.Sprintf("%.4g×", prevIn)
			afterMetric = fmt.Sprintf("%.4g×", currIn)
			if currEff > prevEff {
				return ModelChangePriceUp, fmt.Sprintf("有效倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ModelChangePriceDown, fmt.Sprintf("有效倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		if prevIn > 0 && math.Abs(currIn-prevIn)/prevIn > 0.001 {
			beforeMetric = fmt.Sprintf("%.4g× / 输出 %.4g×", prevIn, prevComp)
			afterMetric = fmt.Sprintf("%.4g× / 输出 %.4g×", currIn, currComp)
			return ModelChangeChanged, fmt.Sprintf("输入/补全倍率调整 %s → %s", beforeMetric, afterMetric), beforeMetric, afterMetric, 0
		}
	}

	// 4. 无单价行但分组倍率发生变化
	if prev.GroupRatio > 0 && curr.GroupRatio > 0 && math.Abs(curr.GroupRatio-prev.GroupRatio)/prev.GroupRatio > 0.001 {
		pct := (curr.GroupRatio - prev.GroupRatio) / prev.GroupRatio * 100
		beforeMetric = fmt.Sprintf("%.4g×", prev.GroupRatio)
		afterMetric = fmt.Sprintf("%.4g×", curr.GroupRatio)
		if curr.GroupRatio > prev.GroupRatio {
			return ModelChangePriceUp, fmt.Sprintf("分组倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		return ModelChangePriceDown, fmt.Sprintf("分组倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
	}

	// 5. 计费模式/表达式/端点实质变更（端点先排序去重防顺序抖动误报）
	if strings.TrimSpace(prev.BillingMode) != strings.TrimSpace(curr.BillingMode) ||
		strings.TrimSpace(prev.BillingExpr) != strings.TrimSpace(curr.BillingExpr) {
		return ModelChangeChanged, "计费规则变更", strings.TrimSpace(prev.BillingMode), strings.TrimSpace(curr.BillingMode), 0
	}
	if normalizeSortedCSV(prev.Endpoints) != normalizeSortedCSV(curr.Endpoints) {
		return ModelChangeChanged, "支持端点变更", normalizeSortedCSV(prev.Endpoints), normalizeSortedCSV(curr.Endpoints), 0
	}
	return "", "", "", "", 0
}

func formatUpstreamPriceMetric(row *UpstreamModel) string {
	if row == nil {
		return ""
	}
	gr := effectiveGroupRatio(row.GroupRatio)
	if row.ModelPrice > 0 {
		return fmt.Sprintf("%s%.4g", modelPriceCurrencySymbol(row), row.ModelPrice*gr)
	}
	if row.PerRequestPrice > 0 {
		return fmt.Sprintf("$%.4g/次", row.PerRequestPrice*gr)
	}
	if row.InputPrice > 0 || row.OutputPrice > 0 {
		return fmt.Sprintf("$%.4g / $%.4g (%.4g×)", row.InputPrice*1_000_000*gr, row.OutputPrice*1_000_000*gr, gr)
	}
	if row.ModelRatio > 0 {
		return fmt.Sprintf("%.4g×", row.ModelRatio*gr)
	}
	if row.GroupRatio > 0 {
		return fmt.Sprintf("分组 %.4g×", row.GroupRatio)
	}
	return ""
}

// ClassifyUpstreamModel 根据端点、模型名、描述推断模型分类；
// 根据计费模式、quota_type、价格字段推断计费口径。纯函数，便于回填历史数据。
func ClassifyUpstreamModel(row *UpstreamModel) (category, billingKind string) {
	endpoints := strings.ToLower(row.Endpoints)
	name := strings.ToLower(row.ModelName)
	description := strings.ToLower(row.Description)
	if raw := strings.TrimSpace(row.RawJSON); raw != "" {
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

	// 先判计费口径；按秒计费的基本都是视频模型，可作为分类兜底。
	mode := strings.ToLower(row.BillingMode)
	expr := strings.ToLower(row.BillingExpr)
	switch {
	case mode == "per_second" || strings.Contains(expr, "second"):
		billingKind = BillingKindPerSecond
	case mode == "per_request" || row.QuotaType == 1 || row.ModelPrice > 0 || row.PerRequestPrice > 0 ||
		strings.Contains(expr, "image_count") || strings.Contains(expr, "video_count") || strings.Contains(expr, "request_count"):
		billingKind = BillingKindPerRequest
	case mode == "token" || row.QuotaType == 0 && (row.ModelRatio > 0 || row.InputPrice > 0 || row.OutputPrice > 0):
		billingKind = BillingKindToken
	case strings.TrimSpace(row.BillingExpr) != "":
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
	// 模型名里的图片特征优先于视频特征：dola-seedream 是生图，dola2.x 是视频。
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

// BackfillClassification 启动时仅扫描缺失分类/计费口径/厂商或分组倍率的行并按单事务批量补齐，避免每次启动全表扫描与逐行提交。
func (s *UpstreamModels) BackfillClassification() (int64, error) {
	var rows []UpstreamModel
	if err := s.db.
		Where("category = '' OR billing_kind = '' OR vendor = '' OR group_ratio <= 0").
		Limit(10000).
		Find(&rows).Error; err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	var updated int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			origCat := rows[i].Category
			origBill := rows[i].BillingKind
			origVendor := rows[i].Vendor
			origGR := rows[i].GroupRatio

			category, billingKind := ClassifyUpstreamModel(&rows[i])
			rows[i].Category = category
			rows[i].BillingKind = billingKind
			groupRatio := ExtractUpstreamGroupRatio(&rows[i])
			vendor := InferUpstreamModelVendor(rows[i].ModelName, rows[i].Platform, rows[i].Vendor)

			if origCat == category && origBill == billingKind && origVendor == vendor && math.Abs(origGR-groupRatio) <= 1e-9 {
				continue
			}
			res := tx.Model(&UpstreamModel{}).Where("id = ?", rows[i].ID).Updates(map[string]any{
				"category":     category,
				"billing_kind": billingKind,
				"vendor":       vendor,
				"group_ratio":  groupRatio,
			})
			if res.Error != nil {
				return res.Error
			}
			updated += res.RowsAffected
		}
		return nil
	})
	return updated, err
}

// DeleteChangesBefore 全局分批清理超期模型异动流水（覆盖已停用或同步失败的渠道）。
func (s *UpstreamModels) DeleteChangesBefore(cutoff time.Time) (int64, error) {
	var total int64
	for {
		var ids []uint
		if err := s.db.Model(&UpstreamModelChange{}).
			Where("detected_at < ?", cutoff).
			Order("id asc").
			Limit(2000).
			Pluck("id", &ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		res := s.db.Where("id IN ?", ids).Delete(&UpstreamModelChange{})
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < 2000 {
			return total, nil
		}
	}
}

// UpstreamModelFilter 列表与聚合查询条件。
type UpstreamModelFilter struct {
	ChannelID    uint
	Group        string
	Query        string
	Vendor       string
	Category     string
	BillingKind  string
	ChangeStatus string
	Limit        int
	Offset       int
}

func (s *UpstreamModels) applyFilter(query *gorm.DB, filter UpstreamModelFilter) *gorm.DB {
	if filter.ChannelID > 0 {
		query = query.Where("channel_id = ?", filter.ChannelID)
	}
	if group := strings.TrimSpace(filter.Group); group != "" {
		query = query.Where("group_name = ?", group)
	}
	if vendor := strings.TrimSpace(filter.Vendor); vendor != "" {
		query = query.Where("vendor = ?", vendor)
	}
	if category := strings.TrimSpace(filter.Category); category != "" {
		query = query.Where("category = ?", category)
	}
	if billing := strings.TrimSpace(filter.BillingKind); billing != "" {
		query = query.Where("billing_kind = ?", billing)
	}
	if change := strings.TrimSpace(filter.ChangeStatus); change != "" {
		if change == "any" {
			query = query.Where("change_status <> ''")
		} else {
			query = query.Where("change_status = ?", change)
		}
	}
	if keyword := strings.TrimSpace(filter.Query); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		query = query.Where(
			"LOWER(model_name) LIKE ? OR LOWER(description) LIKE ? OR LOWER(vendor) LIKE ? OR LOWER(channel_name) LIKE ? OR LOWER(group_name) LIKE ?",
			like, like, like, like, like,
		)
	}
	return query
}

// List 按条件分页查询（明细模式）。
func (s *UpstreamModels) List(filter UpstreamModelFilter) ([]UpstreamModel, int64, error) {
	query := s.applyFilter(s.db.Model(&UpstreamModel{}), filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	var rows []UpstreamModel
	err := query.Order("channel_name asc, group_name asc, model_name asc").
		Limit(limit).Offset(filter.Offset).Find(&rows).Error
	return rows, total, err
}

// ListAll 拉取筛选后的全量明细供后端聚合比价与联动状态过滤使用。
func (s *UpstreamModels) ListAll(filter UpstreamModelFilter) ([]UpstreamModel, error) {
	query := s.applyFilter(s.db.Model(&UpstreamModel{}), filter)
	var rows []UpstreamModel
	err := query.Order("model_name asc, channel_name asc, group_name asc").Find(&rows).Error
	return rows, err
}

// UpstreamModelChangeFilter 变更流水查询条件。
type UpstreamModelChangeFilter struct {
	ChannelID  uint
	ChangeType string
	Query      string
	Limit      int
	Offset     int
}

// ListChanges 分页查询近期模型异动记录（含新增/涨价/降价/配置变更/下架）。
func (s *UpstreamModels) ListChanges(filter UpstreamModelChangeFilter) ([]UpstreamModelChange, int64, UpstreamModelDiffSummary, error) {
	var counts UpstreamModelDiffSummary
	base := s.db.Model(&UpstreamModelChange{})
	if filter.ChannelID > 0 {
		base = base.Where("channel_id = ?", filter.ChannelID)
	}
	if keyword := strings.TrimSpace(filter.Query); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		base = base.Where(
			"LOWER(model_name) LIKE ? OR LOWER(vendor) LIKE ? OR LOWER(channel_name) LIKE ? OR LOWER(group_name) LIKE ? OR LOWER(change_summary) LIKE ?",
			like, like, like, like, like,
		)
	}

	var typeRows []struct {
		ChangeType string
		Count      int
	}
	if err := base.Session(&gorm.Session{}).Select("change_type, count(*) as count").Group("change_type").Scan(&typeRows).Error; err != nil {
		return nil, 0, counts, err
	}
	for _, tr := range typeRows {
		switch tr.ChangeType {
		case ModelChangeAdded:
			counts.Added = tr.Count
		case ModelChangePriceUp:
			counts.PriceUp = tr.Count
		case ModelChangePriceDown:
			counts.PriceDown = tr.Count
		case ModelChangeChanged:
			counts.Changed = tr.Count
		case ModelChangeRemoved:
			counts.Removed = tr.Count
		}
	}

	filtered := base.Session(&gorm.Session{})
	if ct := strings.TrimSpace(filter.ChangeType); ct != "" && ct != "all" {
		filtered = filtered.Where("change_type = ?", ct)
	}
	var total int64
	if err := filtered.Count(&total).Error; err != nil {
		return nil, 0, counts, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	var rows []UpstreamModelChange
	err := filtered.Order("detected_at desc, id desc").Limit(limit).Offset(filter.Offset).Find(&rows).Error
	return rows, total, counts, err
}

// ActiveChangeCounts 返回当前在售表里仍在 72h 高亮期的变更计数，以及 72h 内当前确实不在售的下架计数。
func (s *UpstreamModels) ActiveChangeCounts(channelID uint) (UpstreamModelDiffSummary, error) {
	var counts UpstreamModelDiffSummary
	cutoff := time.Now().Add(-modelChangeRetentionWindow)
	q := s.db.Model(&UpstreamModel{}).
		Select("change_status, count(*) as count").
		Where("change_status <> '' AND changed_at IS NOT NULL AND changed_at >= ?", cutoff).
		Group("change_status")
	if channelID > 0 {
		q = q.Where("channel_id = ?", channelID)
	}
	var rows []struct {
		ChangeStatus string
		Count        int
	}
	if err := q.Scan(&rows).Error; err != nil {
		return counts, err
	}
	for _, r := range rows {
		switch r.ChangeStatus {
		case ModelChangeAdded:
			counts.Added = r.Count
		case ModelChangePriceUp:
			counts.PriceUp = r.Count
		case ModelChangePriceDown:
			counts.PriceDown = r.Count
		case ModelChangeChanged:
			counts.Changed = r.Count
		}
	}

	// 剔除 72h 内短暂下架后又恢复在售的闪断记录，避免同一模型既计入 added 又计入 removed。
	remQ := s.db.Model(&UpstreamModelChange{}).
		Where("change_type = ? AND detected_at >= ?", ModelChangeRemoved, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM upstream_models um WHERE um.channel_id = upstream_model_changes.channel_id AND um.group_name = upstream_model_changes.group_name AND um.model_name = upstream_model_changes.model_name)")
	if channelID > 0 {
		remQ = remQ.Where("channel_id = ?", channelID)
	}
	var removed int64
	if err := remQ.Count(&removed).Error; err != nil {
		return counts, err
	}
	counts.Removed = int(removed)
	return counts, nil
}

// DistinctModelCount 返回按大小写不敏感去重后的聚合模型总数。
func (s *UpstreamModels) DistinctModelCount(channelID uint) (int64, error) {
	query := s.db.Model(&UpstreamModel{}).Select("COUNT(DISTINCT LOWER(model_name))")
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	var count int64
	err := query.Scan(&count).Error
	return count, err
}

// UpstreamModelGroupSummary 分组维度统计。
type UpstreamModelGroupSummary struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	GroupName   string `json:"group_name"`
	Models      int64  `json:"models"`
}

// GroupSummary 按渠道 + 分组统计模型数量。
func (s *UpstreamModels) GroupSummary(channelID uint) ([]UpstreamModelGroupSummary, error) {
	query := s.db.Model(&UpstreamModel{}).
		Select("channel_id, channel_name, group_name, count(*) as models").
		Group("channel_id, channel_name, group_name")
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	rows := make([]UpstreamModelGroupSummary, 0)
	err := query.Order("channel_name asc, group_name asc").Scan(&rows).Error
	if rows == nil {
		rows = []UpstreamModelGroupSummary{}
	}
	return rows, err
}

// UpstreamModelFacet 分类 / 计费口径的维度计数。
type UpstreamModelFacet struct {
	Key    string `json:"key"`
	Models int64  `json:"models"`
}

// FacetSummary 按分类、计费口径统计模型数量（随渠道筛选联动）。
func (s *UpstreamModels) FacetSummary(channelID uint) (categories, billings []UpstreamModelFacet, err error) {
	categories = make([]UpstreamModelFacet, 0)
	billings = make([]UpstreamModelFacet, 0)
	base := func() *gorm.DB {
		query := s.db.Model(&UpstreamModel{})
		if channelID > 0 {
			query = query.Where("channel_id = ?", channelID)
		}
		return query
	}
	if err = base().Select("category as key, count(*) as models").Where("category <> ''").Group("category").Order("models desc").Scan(&categories).Error; err != nil {
		return nil, nil, err
	}
	if err = base().Select("billing_kind as key, count(*) as models").Where("billing_kind <> ''").Group("billing_kind").Order("models desc").Scan(&billings).Error; err != nil {
		return nil, nil, err
	}
	if categories == nil {
		categories = []UpstreamModelFacet{}
	}
	if billings == nil {
		billings = []UpstreamModelFacet{}
	}
	return categories, billings, nil
}

// VendorSummary 厂商维度统计（按去重模型数排序，同时返回报价条数）。
func (s *UpstreamModels) VendorSummary(channelID uint) ([]map[string]any, error) {
	query := s.db.Model(&UpstreamModel{}).
		Select("vendor, count(distinct lower(model_name)) as distinct_models, count(*) as models").
		Where("vendor <> ''").
		Group("vendor")
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	var rows []struct {
		Vendor         string
		DistinctModels int64
		Models         int64
	}
	if err := query.Order("distinct_models desc, models desc").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"vendor":          row.Vendor,
			"models":          row.Models,
			"distinct_models": row.DistinctModels,
		})
	}
	return out, nil
}

// DistinctGroups 返回渠道下出现过的分组名。
func (s *UpstreamModels) DistinctGroups(channelID uint) ([]string, error) {
	query := s.db.Model(&UpstreamModel{}).Distinct("group_name").Where("group_name <> ''")
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	var rows []string
	err := query.Order("group_name asc").Pluck("group_name", &rows).Error
	return rows, err
}

// LastFetchedAt 返回渠道（channelID=0 时为全部渠道）最近一次抓取时间。
func (s *UpstreamModels) LastFetchedAt(channelID uint) (time.Time, error) {
	query := s.db.Model(&UpstreamModel{})
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	var row UpstreamModel
	err := query.Order("fetched_at desc").First(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return row.FetchedAt, nil
}
