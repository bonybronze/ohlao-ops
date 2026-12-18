package storage

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Rates struct {
	db    *gorm.DB
	owner string
}

func (r *Rates) ForInstance(id string) *Rates { return &Rates{db: InstanceRows(r.db, id), owner: id} }

func NewRates(db *gorm.DB) *Rates { return &Rates{db: db} }

const (
	ChannelCostSourceUsageRecords          = "usage_records_local"
	ChannelCostSourcePendingReconciliation = "pending_reconciliation"
	ChannelCostSourceBalanceReconciled     = "balance_reconciled"
	dailyCostEpsilon                       = 0.0000001
)

var trendNow = time.Now
var trendLocation = loadTrendLocation()

func loadTrendLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return loc
}

// List returns current snapshots for the channel grid in one database read.
func (r *Rates) List() ([]RateSnapshot, error) {
	list := make([]RateSnapshot, 0)
	err := r.db.Model(&RateSnapshot{}).Select("rate_snapshots.*").
		Joins("JOIN channels ON channels.id = rate_snapshots.channel_id").
		Order("rate_snapshots.channel_id, rate_snapshots.model_name").Find(&list).Error
	return list, err
}

// ListByChannel 返回渠道当前所有倍率快照。
func (r *Rates) ListByChannel(channelID uint) ([]RateSnapshot, error) {
	var list []RateSnapshot
	if err := r.db.Where("channel_id = ?", channelID).Order("model_name ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// Upsert 更新或插入倍率快照，返回此前的记录（若有），调用方据此判断是否变化。
func (r *Rates) Upsert(snapshot *RateSnapshot) (*RateSnapshot, error) {
	var prev RateSnapshot
	err := r.db.
		Where("channel_id = ? AND model_name = ?", snapshot.ChannelID, snapshot.ModelName).
		First(&prev).Error
	switch {
	case err == nil:
		old := prev
		if snapshot.UpstreamGroupID > 0 {
			prev.UpstreamGroupID = snapshot.UpstreamGroupID
		}
		prev.Ratio = snapshot.Ratio
		prev.CompletionRatio = snapshot.CompletionRatio
		prev.Description = snapshot.Description
		prev.LastSeenAt = snapshot.LastSeenAt
		if err := r.db.Save(&prev).Error; err != nil {
			return nil, err
		}
		return &old, nil
	case err == gorm.ErrRecordNotFound:
		snapshot.FirstSeenAt = snapshot.LastSeenAt
		if err := r.db.Create(snapshot).Error; err != nil {
			return nil, err
		}
		return nil, nil
	default:
		return nil, err
	}
}

func (r *Rates) AppendChange(log *RateChangeLog) error {
	if log.ChangedAt.IsZero() {
		log.ChangedAt = time.Now()
	}
	return r.db.Create(log).Error
}

func (r *Rates) DeleteSnapshot(channelID uint, modelName string) error {
	return r.db.Where("channel_id = ? AND model_name = ?", channelID, modelName).Delete(&RateSnapshot{}).Error
}

// RateSyncBatch 描述单次倍率扫描后的增量持久化计划。
type RateSyncBatch struct {
	CompleteGroupIDs bool
	Renames          []RateRename
	CreateSnapshots  []RateSnapshot
	UpdateSnapshots  []RateSnapshot
	TouchModelNames  []string
	Changes          []RateChangeLog
	DeleteModels     []string
	SyncedAt         time.Time
}

type RateRename struct {
	ID               uint
	GroupID          int64
	OldName, NewName string
}

const rateBatchChunkSize = 400

// SyncChannelRates 在单个事务中批量完成倍率快照的新增、变更、活跃时间刷新、删除与变更日志写入。
func (r *Rates) SyncChannelRates(channelID uint, batch RateSyncBatch) error {
	if len(batch.CreateSnapshots) == 0 &&
		len(batch.UpdateSnapshots) == 0 &&
		len(batch.TouchModelNames) == 0 &&
		len(batch.Changes) == 0 &&
		len(batch.DeleteModels) == 0 {
		return nil
	}
	syncedAt := batch.SyncedAt
	if syncedAt.IsZero() {
		syncedAt = time.Now()
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(batch.DeleteModels); start += rateBatchChunkSize {
			end := start + rateBatchChunkSize
			if end > len(batch.DeleteModels) {
				end = len(batch.DeleteModels)
			}
			if err := tx.Where("channel_id = ? AND model_name IN ?", channelID, batch.DeleteModels[start:end]).
				Delete(&RateSnapshot{}).Error; err != nil {
				return err
			}
		}

		// Free the unique names before applying a swap or a rename chain.
		for _, rename := range batch.Renames {
			result := tx.Model(&RateSnapshot{}).Where("channel_id = ? AND id = ? AND upstream_group_id = ? AND model_name = ?", channelID, rename.ID, rename.GroupID, rename.OldName).
				Update("model_name", fmt.Sprintf("__ops_rename_%d_%d", syncedAt.UnixNano(), rename.ID))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("rate snapshot changed during rename: %d", rename.ID)
			}
			if err := tx.Model(&OHLaoUpstreamKeySnapshot{}).
				Where("channel_id = ? AND (upstream_group_id = ? OR (upstream_group_id = 0 AND upstream_group = ?))", channelID, rename.GroupID, rename.OldName).
				Updates(map[string]any{"upstream_group_id": rename.GroupID, "upstream_group": rename.NewName}).Error; err != nil {
				return err
			}
		}

		for i := range batch.UpdateSnapshots {
			snap := &batch.UpdateSnapshots[i]
			lastSeen := snap.LastSeenAt
			if lastSeen.IsZero() {
				lastSeen = syncedAt
			}
			q := tx.Model(&RateSnapshot{})
			if snap.ID != 0 {
				q = q.Where("channel_id = ? AND id = ?", channelID, snap.ID)
			} else {
				q = q.Where("channel_id = ? AND model_name = ?", channelID, snap.ModelName)
			}
			if err := q.Updates(map[string]any{
				"model_name":        snap.ModelName,
				"upstream_group_id": snap.UpstreamGroupID,
				"description":       snap.Description,
				"ratio":             snap.Ratio,
				"completion_ratio":  snap.CompletionRatio,
				"last_seen_at":      lastSeen,
			}).Error; err != nil {
				return err
			}
		}

		for start := 0; start < len(batch.TouchModelNames); start += rateBatchChunkSize {
			end := start + rateBatchChunkSize
			if end > len(batch.TouchModelNames) {
				end = len(batch.TouchModelNames)
			}
			if err := tx.Model(&RateSnapshot{}).
				Where("channel_id = ? AND model_name IN ?", channelID, batch.TouchModelNames[start:end]).
				Update("last_seen_at", syncedAt).Error; err != nil {
				return err
			}
		}

		if len(batch.CreateSnapshots) > 0 {
			creates := make([]RateSnapshot, len(batch.CreateSnapshots))
			copy(creates, batch.CreateSnapshots)
			for i := range creates {
				creates[i].ChannelID = channelID
				if creates[i].LastSeenAt.IsZero() {
					creates[i].LastSeenAt = syncedAt
				}
				if creates[i].FirstSeenAt.IsZero() {
					creates[i].FirstSeenAt = creates[i].LastSeenAt
				}
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model_name"}},
				DoUpdates: clause.AssignmentColumns([]string{"upstream_group_id", "description", "ratio", "completion_ratio", "last_seen_at"}),
			}).CreateInBatches(&creates, 200).Error; err != nil {
				return err
			}
		}

		if len(batch.Changes) > 0 {
			changes := make([]RateChangeLog, len(batch.Changes))
			copy(changes, batch.Changes)
			for i := range changes {
				changes[i].ChannelID = channelID
				if changes[i].ChangedAt.IsZero() {
					changes[i].ChangedAt = syncedAt
				}
			}
			if err := tx.CreateInBatches(&changes, 200).Error; err != nil {
				return err
			}
		}
		if batch.CompleteGroupIDs {
			return reconcileGroupAlerts(tx, channelID, syncedAt)
		}
		return nil
	})
}

// ListChanges 倒序拉取倍率变化日志。channelID 为 0 表示不过滤。
func (r *Rates) ListChanges(channelID uint, limit int) ([]RateChangeLog, error) {
	if limit <= 0 {
		limit = 50
	}
	q := r.db.Model(&RateChangeLog{}).Order("changed_at DESC").Limit(limit)
	if channelID != 0 {
		q = q.Where("channel_id = ?", channelID)
	}
	var list []RateChangeLog
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *Rates) CountChangesBetween(start, end time.Time) (int64, error) {
	var count int64
	err := r.db.Model(&RateChangeLog{}).
		Where("changed_at >= ? AND changed_at < ?", start, end).
		Count(&count).Error
	return count, err
}

func (r *Rates) ListChangesPage(channelID uint, page, pageSize int) ([]RateChangeLog, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	q := r.db.Model(&RateChangeLog{})
	if channelID != 0 {
		q = q.Where("channel_id = ?", channelID)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var list []RateChangeLog
	if err := q.Order("changed_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *Rates) AppendBalance(s *BalanceSnapshot) error {
	if s.SampledAt.IsZero() {
		s.SampledAt = time.Now()
	}
	return r.db.Create(s).Error
}

// CaptureChannelReconciliationSnapshot stores one immutable snapshot for a
// calendar-day boundary. Retrying the job never changes an existing boundary.
func (r *Rates) CaptureChannelReconciliationSnapshot(s *ChannelReconciliationSnapshot) (bool, error) {
	if r == nil || r.db == nil || s == nil || s.ChannelID == 0 || s.BoundaryDate == "" {
		return false, fmt.Errorf("invalid reconciliation snapshot")
	}
	if s.SampledAt.IsZero() {
		s.SampledAt = time.Now()
	}
	result := r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}, {Name: "boundary_date"}},
		DoNothing: true,
	}).Create(s)
	return result.RowsAffected == 1, result.Error
}

func (r *Rates) AppendCost(s *CostSnapshot) error {
	if s.SampledAt.IsZero() {
		s.SampledAt = time.Now()
	}
	return r.db.Create(s).Error
}

// TotalCostDelta returns the positive cumulative-cost increments inside a
// local business-day window. It is independent of the upstream's own
// "today" reset timezone.
func (r *Rates) TotalCostDelta(channelID uint, start, end time.Time) (float64, bool, error) {
	if r == nil || r.db == nil || channelID == 0 || !end.After(start) {
		return 0, false, nil
	}

	var baseline CostSnapshot
	err := r.db.
		Where("channel_id = ? AND sampled_at < ? AND total_cost IS NOT NULL", channelID, start).
		Order("sampled_at DESC, id DESC").
		First(&baseline).Error
	if err == gorm.ErrRecordNotFound {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if baseline.TotalCost == nil {
		return 0, false, nil
	}

	var rows []CostSnapshot
	if err := r.db.
		Where("channel_id = ? AND sampled_at >= ? AND sampled_at < ? AND total_cost IS NOT NULL", channelID, start, end).
		Order("sampled_at ASC, id ASC").
		Find(&rows).Error; err != nil {
		return 0, false, err
	}
	if len(rows) == 0 {
		return 0, false, nil
	}

	const epsilon = 0.0000001
	previous := *baseline.TotalCost
	total := 0.0
	for _, row := range rows {
		if row.TotalCost == nil {
			continue
		}
		current := *row.TotalCost
		if delta := current - previous; delta > epsilon {
			total += delta
		}
		previous = current
	}
	return total, true, nil
}

// TodayCostDelta sums every positive segment of the upstream day counter.
// Recharge and upstream reset events may move the counter backwards; the next
// positive segment still belongs to the same local business day.
func (r *Rates) TodayCostDelta(channelID uint, start, end time.Time) (float64, bool, error) {
	if r == nil || r.db == nil || channelID == 0 || !end.After(start) {
		return 0, false, nil
	}

	var previous *float64
	var baseline CostSnapshot
	err := r.db.
		Where("channel_id = ? AND sampled_at < ?", channelID, start).
		Order("sampled_at DESC, id DESC").
		First(&baseline).Error
	if err == nil {
		value := baseline.TodayCost
		previous = &value
	} else if err != gorm.ErrRecordNotFound {
		return 0, false, err
	}

	var rows []CostSnapshot
	if err := r.db.
		Where("channel_id = ? AND sampled_at >= ? AND sampled_at < ?", channelID, start, end).
		Order("sampled_at ASC, id ASC").
		Find(&rows).Error; err != nil {
		return 0, false, err
	}
	if len(rows) == 0 {
		return 0, false, nil
	}
	const coverageTolerance = time.Hour
	if rows[0].SampledAt.After(start.Add(coverageTolerance)) {
		return 0, false, nil
	}
	if rows[len(rows)-1].SampledAt.Before(end.Add(-coverageTolerance)) {
		return 0, false, nil
	}

	total := 0.0
	for _, row := range rows {
		current := row.TodayCost
		if previous == nil {
			if current > dailyCostEpsilon {
				total += current
			}
		} else {
			delta := current - *previous
			switch {
			case delta > dailyCostEpsilon:
				total += delta
			case delta < -dailyCostEpsilon && current > dailyCostEpsilon:
				total += current
			}
		}
		value := current
		previous = &value
	}
	return total, true, nil
}

func (r *Rates) UpsertChannelCostDaily(s *ChannelCostDaily) error {
	if r == nil || r.db == nil || s == nil || s.ChannelID == 0 || s.CostDate == "" {
		return fmt.Errorf("invalid channel daily cost")
	}
	if s.SyncedAt.IsZero() {
		s.SyncedAt = time.Now()
	}

	return r.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}, {Name: "cost_date"}},
			DoNothing: true,
		}).Create(s)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			return nil
		}

		var existing ChannelCostDaily
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("channel_id = ? AND cost_date = ?", s.ChannelID, s.CostDate).
			First(&existing).Error; err != nil {
			return err
		}
		// Counter samples can miss usage between the last scan and midnight.
		// They may fill an empty day but must never replace a positive daily cost.
		if s.Source == ChannelCostSourceBalanceReconciled && existing.Cost > dailyCostEpsilon {
			return nil
		}
		// A successful usage-record import is immutable. If the upstream later
		// removes its records, keep the locally observed result rather than
		// replacing it with a guessed zero.
		if existing.Source == ChannelCostSourceUsageRecords && existing.Cost > dailyCostEpsilon && s.Source != ChannelCostSourceUpstreamUsageStats {
			// Historical captures are immutable, but the open business day is
			// intentionally refreshed as more upstream pages arrive.
			if s.CostDate != time.Now().In(trendLocation).Format("2006-01-02") {
				return nil
			}
		}
		// A later zero is never evidence that an observed non-zero day disappeared.
		if s.Cost <= dailyCostEpsilon && existing.Cost > dailyCostEpsilon {
			return nil
		}
		return tx.Model(&existing).Updates(map[string]any{
			"cost":       s.Cost,
			"source":     s.Source,
			"synced_at":  s.SyncedAt,
			"updated_at": time.Now(),
		}).Error
	})
}

type UsageRecordInput struct {
	RequestID       string
	Model           string
	UpstreamUsageID int64
	APIKeyID        int64
	OccurredAt      time.Time
	ActualCost      float64
	Cost            float64
}

// CaptureChannelUsageRecords appends newly observed immutable records. Retrying
// a page or collecting late records never duplicates costs or deletes history.
func (r *Rates) CaptureChannelUsageRecords(channelID uint, costDate string, records []UsageRecordInput, capturedAt time.Time) (bool, error) {
	if channelID == 0 || costDate == "" {
		return false, fmt.Errorf("invalid usage capture")
	}
	if len(records) == 0 {
		return false, nil
	}
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}
	rows := make([]ChannelUsageRecord, 0, len(records))
	for _, record := range records {
		if record.UpstreamUsageID <= 0 || record.APIKeyID < 0 || record.OccurredAt.IsZero() || record.OccurredAt.In(trendLocation).Format("2006-01-02") != costDate {
			return false, fmt.Errorf("invalid upstream usage record or capture date")
		}
		rows = append(rows, ChannelUsageRecord{ChannelID: channelID, UpstreamUsageID: record.UpstreamUsageID, RequestID: record.RequestID, Model: record.Model, APIKeyID: record.APIKeyID, CostDate: costDate, OccurredAt: record.OccurredAt, ActualCost: record.ActualCost, Cost: record.Cost, CapturedAt: capturedAt})
	}
	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 100)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		created = true
		var totals struct {
			RecordCount int64
			Cost        float64
		}
		if err := tx.Model(&ChannelUsageRecord{}).Where("channel_id = ? AND cost_date = ?", channelID, costDate).Select("count(*) AS record_count, coalesce(sum(actual_cost), 0) AS cost").Scan(&totals).Error; err != nil {
			return err
		}
		capture := ChannelUsageCapture{ChannelID: channelID, CostDate: costDate, RecordCount: totals.RecordCount, Cost: totals.Cost, CapturedAt: capturedAt}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "channel_id"}, {Name: "cost_date"}}, DoUpdates: clause.AssignmentColumns([]string{"record_count", "cost", "captured_at", "updated_at"})}).Create(&capture).Error; err != nil {
			return err
		}
		var daily ChannelCostDaily
		err := tx.Where("channel_id = ? AND cost_date = ?", channelID, costDate).First(&daily).Error
		if err == gorm.ErrRecordNotFound {
			return tx.Create(&ChannelCostDaily{ChannelID: channelID, CostDate: costDate, Cost: totals.Cost, Source: ChannelCostSourceUsageRecords, SyncedAt: capturedAt}).Error
		}
		if err != nil {
			return err
		}
		if daily.Source != ChannelCostSourceUpstreamUsageStats {
			return tx.Model(&daily).Updates(map[string]any{"cost": totals.Cost, "source": ChannelCostSourceUsageRecords, "synced_at": capturedAt}).Error
		}
		return nil
	})
	return created, err
}

func (r *Rates) FindChannelCostDaily(channelID uint, date string) (*ChannelCostDaily, error) {
	var row ChannelCostDaily
	err := r.db.Where("channel_id = ? AND cost_date = ?", channelID, date).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &row, err
}

func (r *Rates) FindChannelUsageCapture(channelID uint, date string) (*ChannelUsageCapture, error) {
	var capture ChannelUsageCapture
	err := r.db.Where("channel_id = ? AND cost_date = ?", channelID, date).First(&capture).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &capture, err
}

// DeleteArchivedUsageRecordsBefore removes detailed usage rows before cutoff
// only when their business date has an operator-confirmed daily closure. The
// aggregate capture, daily cost and closure rows are intentionally retained.
// Deletes are chunked to bound each transaction's work.
func (r *Rates) DeleteArchivedUsageRecordsBefore(cutoff string) (int64, error) {
	if _, err := time.Parse("2006-01-02", cutoff); err != nil {
		return 0, fmt.Errorf("invalid usage retention cutoff: %w", err)
	}
	const batchSize = 5000
	var deleted int64
	for {
		var ids []uint
		if err := r.db.Raw(`
			SELECT r.id
			FROM channel_usage_records r
			WHERE r.cost_date < ?
			  AND EXISTS (
				SELECT 1
				FROM ohlao_daily_accounting_closures c
				WHERE c.business_date = r.cost_date
				  AND c.confirmed_at > ?
			  )
			ORDER BY r.id
			LIMIT ?`, cutoff, time.Time{}, batchSize).Scan(&ids).Error; err != nil {
			return deleted, err
		}
		if len(ids) == 0 {
			return deleted, nil
		}
		result := r.db.Where("id IN ?", ids).Delete(&ChannelUsageRecord{})
		if result.Error != nil {
			return deleted, result.Error
		}
		deleted += result.RowsAffected
		if result.RowsAffected == 0 {
			return deleted, nil
		}
	}
}

func (r *Rates) UpsertChannelRechargeTotal(channelID uint, completedOrders int, totalAmount float64, sampledAt time.Time) error {
	if r == nil || r.db == nil || channelID == 0 || completedOrders < 0 || totalAmount < 0 {
		return fmt.Errorf("invalid channel recharge total")
	}
	if sampledAt.IsZero() {
		sampledAt = time.Now()
	}
	row := ChannelRechargeTotal{
		ChannelID:       channelID,
		CompletedOrders: completedOrders,
		TotalAmount:     totalAmount,
		SampledAt:       sampledAt,
	}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"completed_orders", "total_amount", "sampled_at", "updated_at"}),
	}).Create(&row).Error
}

// RecordChannelRechargeSnapshot appends a baseline or a cumulative-total
// change. Repeated observations with the same total are intentionally ignored.
func (r *Rates) RecordChannelRechargeSnapshot(snapshot *ChannelRechargeSnapshot) (bool, error) {
	if r == nil || r.db == nil || snapshot == nil || snapshot.ChannelID == 0 || snapshot.TotalAmount < 0 {
		return false, fmt.Errorf("invalid channel recharge snapshot")
	}
	if snapshot.SampledAt.IsZero() {
		snapshot.SampledAt = time.Now()
	}

	created := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var previous ChannelRechargeSnapshot
		err := tx.Where("channel_id = ?", snapshot.ChannelID).
			Order("sampled_at DESC, id DESC").
			First(&previous).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}

		if err == gorm.ErrRecordNotFound {
			snapshot.Kind = "baseline"
			snapshot.DeltaAmount = 0
		} else {
			delta := snapshot.TotalAmount - previous.TotalAmount
			if delta > -dailyCostEpsilon && delta < dailyCostEpsilon {
				return nil
			}
			snapshot.DeltaAmount = delta
			if delta > 0 {
				snapshot.Kind = "recharge"
			} else {
				snapshot.Kind = "correction"
			}
		}

		if err := tx.Create(snapshot).Error; err != nil {
			return err
		}
		created = true
		return nil
	})
	return created, err
}

// FinalizeChannelCostDaily preserves any positive settled cost and otherwise
// marks the day for later reconciliation.
func (r *Rates) FinalizeChannelCostDaily(channelID uint, costDate, closingBoundaryDate string, now time.Time) (string, error) {
	if r == nil || r.db == nil || channelID == 0 || costDate == "" || closingBoundaryDate == "" {
		return "", fmt.Errorf("invalid daily cost finalization")
	}
	if now.IsZero() {
		now = time.Now()
	}

	var resultSource string
	err := r.db.Transaction(func(tx *gorm.DB) error {
		row := ChannelCostDaily{
			ChannelID: channelID,
			CostDate:  costDate,
			Cost:      0,
			Source:    ChannelCostSourcePendingReconciliation,
			SyncedAt:  now,
		}
		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}, {Name: "cost_date"}},
			DoNothing: true,
		}).Create(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			resultSource = ChannelCostSourcePendingReconciliation
			return nil
		}

		var existing ChannelCostDaily
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("channel_id = ? AND cost_date = ?", channelID, costDate).
			First(&existing).Error; err != nil {
			return err
		}
		if existing.Cost > dailyCostEpsilon {
			resultSource = existing.Source
			return nil
		}
		if err := tx.Model(&existing).Updates(map[string]any{
			"cost":       0,
			"source":     ChannelCostSourcePendingReconciliation,
			"synced_at":  now,
			"updated_at": time.Now(),
		}).Error; err != nil {
			return err
		}
		resultSource = ChannelCostSourcePendingReconciliation
		return nil
	})
	return resultSource, err
}

func (r *Rates) saveChannelCostDaily(channelID uint, costDate string, cost float64, source string, syncedAt time.Time) (string, error) {
	row := ChannelCostDaily{
		ChannelID: channelID,
		CostDate:  costDate,
		Cost:      cost,
		Source:    source,
		SyncedAt:  syncedAt,
	}
	if err := r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}, {Name: "cost_date"}},
		DoUpdates: clause.AssignmentColumns([]string{"cost", "source", "synced_at", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return "", err
	}
	return source, nil
}

// DeleteBalanceSnapshotsBefore 分批删除 sampled_at < cutoff 的余额快照，返回删除行数。
func (r *Rates) DeleteBalanceSnapshotsBefore(cutoff time.Time) (int64, error) {
	return BatchDeleteByID(r.db, &BalanceSnapshot{}, "sampled_at < ?", cutoff)
}

// DeleteCostSnapshotsBefore 分批删除 sampled_at < cutoff 的消费快照，返回删除行数。
func (r *Rates) DeleteCostSnapshotsBefore(cutoff time.Time) (int64, error) {
	return BatchDeleteByID(r.db, &CostSnapshot{}, "sampled_at < ?", cutoff)
}

func (r *Rates) DeleteChannelReconciliationSnapshotsBefore(cutoff time.Time) (int64, error) {
	return BatchDeleteByID(r.db, &ChannelReconciliationSnapshot{}, "sampled_at < ?", cutoff)
}

// BalanceHistory 倒序拉取余额历史。
func (r *Rates) BalanceHistory(channelID uint, limit int) ([]BalanceSnapshot, error) {
	if limit <= 0 {
		limit = 100
	}
	var list []BalanceSnapshot
	if err := r.db.
		Where("channel_id = ?", channelID).
		Order("sampled_at DESC").
		Limit(limit).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// CostHistory 倒序拉取消费采样历史。
func (r *Rates) CostHistory(channelID uint, limit int) ([]CostSnapshot, error) {
	if limit <= 0 {
		limit = 100
	}
	var list []CostSnapshot
	if err := r.db.
		Where("channel_id = ?", channelID).
		Order("sampled_at DESC").
		Limit(limit).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// DailyAggregate 一天的聚合余额（所有渠道之和）。
type DailyAggregate struct {
	Day     time.Time `json:"day"`
	Balance float64   `json:"balance"`
}

// DailyCostAggregate 一天的聚合消费（所有渠道之和）。
type DailyCostAggregate struct {
	Day  time.Time `json:"day"`
	Cost float64   `json:"cost"`
}

// AggregateBalanceTrend 取最近 N 天的"日内最后一次余额"按渠道之和，作为总余额趋势。
//
// 实现：对每个 (channel_id, day) 取该天最后一次 BalanceSnapshot 的余额，再按 day 求和，
// 然后补齐窗口内缺失的日期。窗口内完全没有采样时返回空数组。
func (r *Rates) AggregateBalanceTrend(days int) ([]DailyAggregate, error) {
	if days <= 0 {
		days = 7
	}
	today := dayStart(trendNow())
	since := today.AddDate(0, 0, -(days - 1))

	byDay, found, err := r.aggregateDailyLatest(days, since, "balance_snapshots", "balance")
	if err != nil {
		return nil, err
	}
	if !found {
		return []DailyAggregate{}, nil
	}

	out := make([]DailyAggregate, 0, days)
	for day := since; !day.After(today); day = day.AddDate(0, 0, 1) {
		out = append(out, DailyAggregate{Day: day, Balance: byDay[dayKey(day)]})
	}
	return out, nil
}

// AggregateCostTrend 取最近 N 天的"日内最后一次今日消费"按渠道之和，作为总消费趋势。
func (r *Rates) AggregateCostTrend(days int) ([]DailyCostAggregate, error) {
	if days <= 0 {
		days = 7
	}
	today := dayStart(trendNow())
	since := today.AddDate(0, 0, -(days - 1))

	byDay, found, err := r.aggregateDailyLatest(days, since, "cost_snapshots", "today_cost")
	if err != nil {
		return nil, err
	}
	if !found {
		return []DailyCostAggregate{}, nil
	}

	out := make([]DailyCostAggregate, 0, days)
	for day := since; !day.After(today); day = day.AddDate(0, 0, 1) {
		out = append(out, DailyCostAggregate{Day: day, Cost: byDay[dayKey(day)]})
	}
	return out, nil
}

type dailyLatestValue struct {
	Day   string  `gorm:"column:day"`
	Total float64 `gorm:"column:total"`
}

// aggregateDailyLatest lets the database discard intraday samples and returns
// at most one value per channel/day to Go. Table and valueColumn are internal constants.
func (r *Rates) aggregateDailyLatest(days int, since time.Time, table, valueColumn string) (map[string]float64, bool, error) {
	byDay := make(map[string]float64, days)
	end := since.AddDate(0, 0, days)
	var query string
	var args []any
	switch r.db.Dialector.Name() {
	case "sqlite":
		dayExpr := "strftime('%Y-%m-%d', sampled_at, '+8 hours')"
		query = fmt.Sprintf(`
SELECT day, COALESCE(SUM(value), 0) AS total
FROM (
  SELECT %s AS day, %s AS value,
    ROW_NUMBER() OVER (
      PARTITION BY channel_id, %s
      ORDER BY datetime(sampled_at) DESC, id DESC
    ) AS row_num
  FROM %s
  WHERE datetime(sampled_at) >= datetime(?) AND datetime(sampled_at) < datetime(?)
) AS ranked
WHERE row_num = 1
GROUP BY day
ORDER BY day`, dayExpr, valueColumn, dayExpr, table)
		args = []any{since.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano)}
	case "mysql":
		query = fmt.Sprintf(`
SELECT day, COALESCE(SUM(value), 0) AS total
FROM (
  SELECT DATE(sampled_at) AS day, %s AS value,
    ROW_NUMBER() OVER (
      PARTITION BY channel_id, DATE(sampled_at)
      ORDER BY sampled_at DESC, id DESC
    ) AS row_num
  FROM %s
  WHERE sampled_at >= ? AND sampled_at < ?
) AS ranked
WHERE row_num = 1
GROUP BY day
ORDER BY day`, valueColumn, table)
		args = []any{since, end}
	case "postgres":
		dayExpr := "to_char(sampled_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD')"
		query = fmt.Sprintf(`
SELECT day, COALESCE(SUM(value), 0) AS total
FROM (
  SELECT %s AS day, %s AS value,
    ROW_NUMBER() OVER (
      PARTITION BY channel_id, %s
      ORDER BY sampled_at DESC, id DESC
    ) AS row_num
  FROM %s
  WHERE sampled_at >= ? AND sampled_at < ?
) AS ranked
WHERE row_num = 1
GROUP BY day
ORDER BY day`, dayExpr, valueColumn, dayExpr, table)
		args = []any{since, end}
	default:
		return nil, false, fmt.Errorf("unsupported trend database: %s", r.db.Dialector.Name())
	}

	if r.owner != "" {
		query = strings.Replace(query, "\n  WHERE ", "\n  WHERE channel_id IN (SELECT id FROM channels WHERE instance_id = ? AND archived_at IS NULL) AND ", 1)
		args = append([]any{r.owner}, args...)
	}
	var rows []dailyLatestValue
	if err := r.db.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	for _, row := range rows {
		byDay[row.Day] = row.Total
	}
	return byDay, len(rows) > 0, nil
}

func dayStart(t time.Time) time.Time {
	local := t.In(trendLocation)
	y, m, d := local.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, trendLocation)
}

func dayKey(t time.Time) string {
	return t.Format("2006-01-02")
}
