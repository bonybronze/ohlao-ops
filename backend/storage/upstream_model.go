package storage

import (
	"math"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/modelcatalog"
	"gorm.io/gorm"
)

// 模型分类常量，对应上游模型广场的「分类」筛选。
const (
	CategoryText      = modelcatalog.CategoryText
	CategoryImage     = modelcatalog.CategoryImage
	CategoryVideo     = modelcatalog.CategoryVideo
	CategoryAudio     = modelcatalog.CategoryAudio
	CategoryEmbedding = modelcatalog.CategoryEmbedding
	CategoryOther     = modelcatalog.CategoryOther
)

// 计费口径常量，对应上游模型广场的「计费方式」筛选。
const (
	BillingKindToken      = modelcatalog.BillingKindToken
	BillingKindPerRequest = modelcatalog.BillingKindPerRequest
	BillingKindPerSecond  = modelcatalog.BillingKindPerSecond
	BillingKindExpr       = modelcatalog.BillingKindExpr
	BillingKindOther      = modelcatalog.BillingKindOther
)

// 模型变更状态常量，用于模型广场列表高亮与近期异动流水。
const (
	ModelChangeAdded     = modelcatalog.ChangeAdded
	ModelChangePriceUp   = modelcatalog.ChangePriceUp
	ModelChangePriceDown = modelcatalog.ChangePriceDown
	ModelChangeChanged   = modelcatalog.ChangeChanged
	ModelChangeRemoved   = modelcatalog.ChangeRemoved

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

func upstreamModelToCatalogSpec(row *UpstreamModel) *modelcatalog.ModelSpec {
	if row == nil {
		return nil
	}
	return &modelcatalog.ModelSpec{
		ModelName:       row.ModelName,
		Platform:        row.Platform,
		Description:     row.Description,
		Vendor:          row.Vendor,
		BillingMode:     row.BillingMode,
		BillingExpr:     row.BillingExpr,
		Category:        row.Category,
		BillingKind:     row.BillingKind,
		Endpoints:       row.Endpoints,
		GroupRatio:      row.GroupRatio,
		InputPrice:      row.InputPrice,
		OutputPrice:     row.OutputPrice,
		CacheReadPrice:  row.CacheReadPrice,
		CacheWritePrice: row.CacheWritePrice,
		PerRequestPrice: row.PerRequestPrice,
		ModelRatio:      row.ModelRatio,
		CompletionRatio: row.CompletionRatio,
		ModelPrice:      row.ModelPrice,
		QuotaType:       row.QuotaType,
		PricingJSON:     row.PricingJSON,
		RawJSON:         row.RawJSON,
	}
}

// CanonicalUpstreamModelKey delegates to backend/modelcatalog.
func CanonicalUpstreamModelKey(modelName string) string {
	return modelcatalog.CanonicalModelKey(modelName)
}

func upstreamModelRowKey(groupName, modelName string) string {
	return strings.TrimSpace(groupName) + "\x00" + strings.TrimSpace(modelName)
}

// NormalizeUpstreamModelRow 补齐单行的分类、计费口径、分组倍率与厂商。
func NormalizeUpstreamModelRow(row *UpstreamModel) {
	if row == nil {
		return
	}
	spec := upstreamModelToCatalogSpec(row)
	modelcatalog.Normalize(spec)
	row.Category = spec.Category
	row.BillingKind = spec.BillingKind
	row.GroupRatio = spec.GroupRatio
	row.Vendor = spec.Vendor
}

// ExtractUpstreamGroupRatio delegates to backend/modelcatalog.
func ExtractUpstreamGroupRatio(row *UpstreamModel) float64 {
	return modelcatalog.ExtractGroupRatio(upstreamModelToCatalogSpec(row))
}

// InferUpstreamModelVendor delegates to backend/modelcatalog.
func InferUpstreamModelVendor(modelName, platform, existing string) string {
	return modelcatalog.InferVendor(modelName, platform, existing)
}

func compareUpstreamModelRows(prev, curr *UpstreamModel) (changeType, summary, beforeMetric, afterMetric string, deltaPct float64) {
	return modelcatalog.CompareRows(upstreamModelToCatalogSpec(prev), upstreamModelToCatalogSpec(curr))
}

func formatUpstreamPriceMetric(row *UpstreamModel) string {
	return modelcatalog.FormatPriceMetric(upstreamModelToCatalogSpec(row))
}

// ClassifyUpstreamModel delegates to backend/modelcatalog.
func ClassifyUpstreamModel(row *UpstreamModel) (category, billingKind string) {
	return modelcatalog.Classify(upstreamModelToCatalogSpec(row))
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
