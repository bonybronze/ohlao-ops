package storage

import (
	"context"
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
