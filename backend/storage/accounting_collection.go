package storage

import (
	"context"
	"sort"
	"time"
)

// DueAccountingDates uses persisted attempts as the retry queue, including dates
// missed while OPS was offline. Each round handles recent days and an older gap.
// Confirmed history leaves this queue so retention cannot be undone by backfill.
func (r *Rates) DueAccountingDates(ctx context.Context, now time.Time) ([]time.Time, error) {
	now = now.In(trendLocation)
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation).AddDate(0, 0, -1)
	var rows []OHLaoDailyAccountingRawSnapshot
	if err := r.db.WithContext(ctx).Select("business_date", "collection_status", "latest_status", "next_retry_at").Order("business_date").Find(&rows).Error; err != nil {
		return nil, err
	}
	byDate := make(map[string]OHLaoDailyAccountingRawSnapshot, len(rows))
	start := yesterday
	for _, row := range rows {
		byDate[row.BusinessDate] = row
		date, err := time.ParseInLocation("2006-01-02", row.BusinessDate, trendLocation)
		if err != nil {
			return nil, err
		}
		if date.Before(start) {
			start = date
		}
	}
	var confirmedDates []string
	if err := r.db.WithContext(ctx).Model(&OHLaoDailyAccountingClosure{}).
		Where("business_date < ? AND confirmed_at > ?", yesterday.AddDate(0, 0, -1).Format("2006-01-02"), time.Time{}).
		Pluck("business_date", &confirmedDates).Error; err != nil {
		return nil, err
	}
	confirmed := make(map[string]bool, len(confirmedDates))
	for _, date := range confirmedDates {
		confirmed[date] = true
	}
	dates := []time.Time{}
	for day := start; !day.After(yesterday); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		if confirmed[date] {
			continue
		}
		row, found := byDate[date]
		if found {
			if row.NextRetryAt != nil && row.NextRetryAt.After(now) {
				continue
			}
			status := row.CollectionStatus
			if row.LatestStatus != "" {
				status = row.LatestStatus
			}
			if status == "success" && day.Before(yesterday.AddDate(0, 0, -1)) {
				continue
			}
		}
		dates = append(dates, day)
	}
	sort.Slice(dates, func(i, j int) bool {
		recentI, recentJ := !dates[i].Before(yesterday.AddDate(0, 0, -1)), !dates[j].Before(yesterday.AddDate(0, 0, -1))
		if recentI != recentJ {
			return recentI
		}
		if recentI {
			return dates[i].After(dates[j])
		}
		return dates[i].Before(dates[j])
	})
	if len(dates) > 3 {
		dates = dates[:3]
	}
	return dates, nil
}
