package storage

import (
	"context"
	"testing"
	"time"
)

func TestPendingDailyFreezeOnlyOnceEvenAfterRestart(t *testing.T) {
	now := time.Date(2026, 12, 13, 16, 1, 0, 0, time.UTC)
	for _, status := range []string{"success", "partial", "failed", "confirmed"} {
		t.Run(status, func(t *testing.T) {
			db := openRatesCostTestDB(t).db
			expired := now.Add(-time.Hour)
			if err := db.Create(&OHLaoDailyAccountingRawSnapshot{BusinessDate: "2026-12-10", CollectionStatus: "partial", NextRetryAt: &expired}).Error; err != nil {
				t.Fatal(err)
			}
			day, due, err := NewRates(db).PendingDailyFreeze(context.Background(), now)
			if err != nil || !due || day.Format(time.RFC3339) != "2026-12-13T00:00:00+08:00" {
				t.Fatalf("day=%v due=%v err=%v", day, due, err)
			}
			var row any = &OHLaoDailyAccountingRawSnapshot{BusinessDate: "2026-12-13", CollectionStatus: status, NextRetryAt: &expired}
			if status == "confirmed" {
				row = &OHLaoDailyAccountingClosure{BusinessDate: "2026-12-13", ConfirmedAt: now}
			}
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
			if _, due, err := NewRates(db).PendingDailyFreeze(context.Background(), now.Add(12*time.Hour)); err != nil || due {
				t.Fatalf("reopened %s day: due=%v err=%v", status, due, err)
			}
		})
	}
}
