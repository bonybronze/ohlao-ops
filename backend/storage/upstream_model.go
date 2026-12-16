package storage

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

// UpstreamModel 上游模型广场抓取结果，一行 = 渠道 × 分组 × 模型。
type UpstreamModel struct {
	ID          uint   `gorm:"primaryKey"`
	ChannelID   uint   `gorm:"index:idx_upstream_model_key,unique"`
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

	FetchedAt time.Time `gorm:"index"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// UpstreamModels 上游模型广场仓储。
type UpstreamModels struct{ db *gorm.DB }

func NewUpstreamModels(db *gorm.DB) *UpstreamModels { return &UpstreamModels{db: db} }

// ReplaceChannel 用一次抓取结果整体替换某个渠道的模型清单。
// 注意：rate_snapshots 由倍率监控（分组倍率）维护，模型广场不再往里投影，避免两张口径互相覆盖。
func (s *UpstreamModels) ReplaceChannel(channelID uint, rows []UpstreamModel) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel_id = ?", channelID).Delete(&UpstreamModel{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 200).Error
	})
}

// 模型分类常量，对应模型广场的「分类」筛选。
const (
	CategoryText      = "text"
	CategoryImage     = "image"
	CategoryVideo     = "video"
	CategoryAudio     = "audio"
	CategoryEmbedding = "embedding"
	CategoryOther     = "other"
)

// 计费口径常量，对应模型广场的「计费方式」筛选。
const (
	BillingKindToken      = "token"
	BillingKindPerRequest = "per_request"
	BillingKindPerSecond  = "per_second"
	BillingKindExpr       = "expr"
	BillingKindOther      = "other"
)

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

// BackfillClassification 启动时按最新规则重算全部分类的分类 / 计费口径（数据量小，幂等）。
func (s *UpstreamModels) BackfillClassification() (int64, error) {
	var rows []UpstreamModel
	if err := s.db.Limit(5000).Find(&rows).Error; err != nil {
		return 0, err
	}
	var updated int64
	for i := range rows {
		category, billingKind := ClassifyUpstreamModel(&rows[i])
		if rows[i].Category == category && rows[i].BillingKind == billingKind {
			continue
		}
		res := s.db.Model(&UpstreamModel{}).Where("id = ?", rows[i].ID).Updates(map[string]any{"category": category, "billing_kind": billingKind})
		if res.Error != nil {
			return updated, res.Error
		}
		updated += res.RowsAffected
	}
	return updated, nil
}

// UpstreamModelFilter 列表查询条件。
type UpstreamModelFilter struct {
	ChannelID   uint
	Group       string
	Query       string
	Vendor      string
	Category    string
	BillingKind string
	Limit       int
	Offset      int
}

// List 按条件分页查询。
func (s *UpstreamModels) List(filter UpstreamModelFilter) ([]UpstreamModel, int64, error) {
	query := s.db.Model(&UpstreamModel{})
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
	if keyword := strings.TrimSpace(filter.Query); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		query = query.Where("LOWER(model_name) LIKE ? OR LOWER(description) LIKE ? OR LOWER(vendor) LIKE ?", like, like, like)
	}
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
	var rows []UpstreamModelGroupSummary
	err := query.Order("channel_name asc, group_name asc").Scan(&rows).Error
	return rows, err
}

// UpstreamModelFacet 分类 / 计费口径的维度计数。
type UpstreamModelFacet struct {
	Key    string `json:"key"`
	Models int64  `json:"models"`
}

// FacetSummary 按分类、计费口径统计模型数量（随渠道筛选联动）。
func (s *UpstreamModels) FacetSummary(channelID uint) (categories, billings []UpstreamModelFacet, err error) {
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
	return categories, billings, nil
}

// VendorSummary 厂商维度统计。
func (s *UpstreamModels) VendorSummary(channelID uint) ([]map[string]any, error) {
	query := s.db.Model(&UpstreamModel{}).
		Select("vendor, count(*) as models").
		Where("vendor <> ''").
		Group("vendor")
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	var rows []struct {
		Vendor string
		Models int64
	}
	if err := query.Order("models desc").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"vendor": row.Vendor, "models": row.Models})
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
