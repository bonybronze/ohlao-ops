package storage

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestDueAccountingDatesFindsGapsAndHonoursRetryWindow(t *testing.T) {
	rates := openRatesCostTestDB(t)
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, trendLocation)
	nextRetry := now.Add(time.Hour)
	rows := []OHLaoDailyAccountingRawSnapshot{
		{BusinessDate: "2026-11-07", CollectionStatus: "success"},
		{BusinessDate: "2026-11-08", CollectionStatus: "partial", NextRetryAt: &nextRetry},
		{BusinessDate: "2026-11-10", CollectionStatus: "failed", LatestStatus: "success"},
		{BusinessDate: "2026-11-12", CollectionStatus: "success"},
	}
	if err := rates.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	dates, err := rates.DueAccountingDates(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, date := range dates {
		got = append(got, date.Format("2006-01-02"))
	}
	if want := []string{"2026-11-13", "2026-11-12", "2026-11-09"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	// Persisted delays survive another scheduler instance; older gaps get a turn.
	if err := rates.db.Create(&OHLaoDailyAccountingRawSnapshot{BusinessDate: "2026-11-13", CollectionStatus: "success", NextRetryAt: &nextRetry}).Error; err != nil {
		t.Fatal(err)
	}
	if err := rates.db.Model(&OHLaoDailyAccountingRawSnapshot{}).Where("business_date = ?", "2026-11-12").Update("next_retry_at", nextRetry).Error; err != nil {
		t.Fatal(err)
	}
	dates, err = NewRates(rates.db).DueAccountingDates(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, date := range dates {
		got = append(got, date.Format("2006-01-02"))
	}
	if want := []string{"2026-11-09", "2026-11-11"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestDueAccountingDatesDoesNotRepopulateConfirmedHistory(t *testing.T) {
	rates := openRatesCostTestDB(t)
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, trendLocation)
	rows := []OHLaoDailyAccountingRawSnapshot{
		{BusinessDate: "2026-08-16", CollectionStatus: "partial"},
		{BusinessDate: "2026-11-13", CollectionStatus: "success"},
		{BusinessDate: "2026-11-14", CollectionStatus: "partial"},
	}
	if err := rates.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	closures := []OHLaoDailyAccountingClosure{
		{BusinessDate: "2026-08-16", ConfirmedAt: now},
		{BusinessDate: "2026-08-17", ConfirmedAt: now},
		{BusinessDate: "2026-08-18"},
		{BusinessDate: "2026-11-13", ConfirmedAt: now},
	}
	if err := rates.db.Create(&closures).Error; err != nil {
		t.Fatal(err)
	}
	// Reload the queue as after a restart: partial/missing raw snapshots must
	// not reopen confirmed history; recent days and unconfirmed gaps still run.
	dates, err := NewRates(rates.db).DueAccountingDates(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, date := range dates {
		got = append(got, date.Format("2006-01-02"))
	}
	if want := []string{"2026-11-14", "2026-11-13", "2026-08-18"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
