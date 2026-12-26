package storage

import (
	"context"
	"fmt"
	"time"
)

// PendingDailyFreeze only considers yesterday. A first attempt, including a
// failed one, ends automatic collection even after an OPS restart.
func (r *Rates) PendingDailyFreeze(ctx context.Context, now time.Time) (time.Time, bool, error) {
	now = now.In(trendLocation)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation).AddDate(0, 0, -1)
	key := day.Format("2006-01-02")
	var exists bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM ohlao_daily_accounting_raw_snapshots WHERE business_date = ?
		UNION ALL SELECT 1 FROM ohlao_daily_accounting_closures WHERE business_date = ?
	)`, key, key).Scan(&exists).Error
	return day, err == nil && !exists, err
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
