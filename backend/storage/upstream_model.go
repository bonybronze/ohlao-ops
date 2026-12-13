package storage

import (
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

// UpstreamModelFilter 列表查询条件。
type UpstreamModelFilter struct {
	ChannelID uint
	Group     string
	Query     string
	Vendor    string
	Limit     int
	Offset    int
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
	if keyword := strings.TrimSpace(filter.Query); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("model_name LIKE ? OR description LIKE ? OR vendor LIKE ?", like, like, like)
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

// LastFetchedAt 返回渠道最近一次抓取时间。
func (s *UpstreamModels) LastFetchedAt(channelID uint) (time.Time, error) {
	var row UpstreamModel
	err := s.db.Where("channel_id = ?", channelID).Order("fetched_at desc").First(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return row.FetchedAt, nil
}
