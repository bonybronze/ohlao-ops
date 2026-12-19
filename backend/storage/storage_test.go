package storage

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := Open(DBConfig{
		Driver:       DBDriverSQLite,
		Path:         filepath.Join(t.TempDir(), "test.db"),
		MaxOpenConns: 20,
		MaxIdleConns: 5,
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	return db
}

func TestAggregateBalanceTrend(t *testing.T) {
	db := openTestDB(t)
	rates := NewRates(db)

	now := time.Now().In(trendLocation)
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation)
	day1 := day0.AddDate(0, 0, -1)
	day2 := day0.AddDate(0, 0, -2)

	snapshots := []BalanceSnapshot{
		{ChannelID: 1, Balance: 10, SampledAt: day2.Add(9 * time.Hour)},
		{ChannelID: 1, Balance: 20, SampledAt: day2.Add(12 * time.Hour)},
		{ChannelID: 2, Balance: 5, SampledAt: day2.Add(10 * time.Hour)},
		{ChannelID: 1, Balance: 7, SampledAt: day1.Add(11 * time.Hour)},
		{ChannelID: 2, Balance: 3, SampledAt: day1.Add(18 * time.Hour)},
		{ChannelID: 2, Balance: 9, SampledAt: day0.Add(8 * time.Hour)},
		{ChannelID: 2, Balance: 11, SampledAt: day0.Add(22 * time.Hour)},
	}
	for _, snapshot := range snapshots {
		snapshot := snapshot
		if err := rates.AppendBalance(&snapshot); err != nil {
			t.Fatalf("append balance: %v", err)
		}
	}

	got, err := rates.AggregateBalanceTrend(3)
	if err != nil {
		t.Fatalf("aggregate balance trend: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 days, got %d", len(got))
	}

	want := []DailyAggregate{
		{Day: day2, Balance: 25},
		{Day: day1, Balance: 10},
		{Day: day0, Balance: 11},
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) {
			t.Fatalf("day %d mismatch: got %s want %s", i, got[i].Day, want[i].Day)
		}
		if got[i].Balance != want[i].Balance {
			t.Fatalf("balance %d mismatch: got %v want %v", i, got[i].Balance, want[i].Balance)
		}
	}
}

func TestChannelProxyEnabledPersists(t *testing.T) {
	db := openTestDB(t)
	channels := NewChannels(db)
	ch := &Channel{
		Name:           "proxy-channel",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		ProxyEnabled:   true,
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	got, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("find channel: %v", err)
	}
	if !got.ProxyEnabled {
		t.Fatal("proxy_enabled = false, want true")
	}
}

func TestProxyEnabledPersistsForCaptchaAndNotification(t *testing.T) {
	db := openTestDB(t)

	captchas := NewCaptchas(db)
	cfg := &CaptchaConfig{
		Name:         "solver-proxy",
		Type:         CaptchaCapSolver,
		APIKeyCipher: "x",
		Enabled:      true,
		ProxyEnabled: true,
	}
	if err := captchas.Create(cfg); err != nil {
		t.Fatalf("create captcha: %v", err)
	}
	gotCaptcha, err := captchas.FindByID(cfg.ID)
	if err != nil {
		t.Fatalf("find captcha: %v", err)
	}
	if !gotCaptcha.ProxyEnabled {
		t.Fatal("captcha proxy_enabled = false, want true")
	}

	notifies := NewNotifications(db)
	notify := &NotificationChannel{
		Name:         "notify-proxy",
		Type:         NotifyTelegram,
		ConfigCipher: "x",
		Enabled:      true,
		ProxyEnabled: true,
	}
	if err := notifies.CreateChannel(notify); err != nil {
		t.Fatalf("create notification: %v", err)
	}
	gotNotify, err := notifies.FindChannel(notify.ID)
	if err != nil {
		t.Fatalf("find notification: %v", err)
	}
	if !gotNotify.ProxyEnabled {
		t.Fatal("notification proxy_enabled = false, want true")
	}
}

func TestCaptchaSpendStatsIgnoresRecharge(t *testing.T) {
	db := openTestDB(t)
	captchas := NewCaptchas(db)
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)

	cfg := &CaptchaConfig{
		Name:         "captcha-spend",
		Type:         CaptchaTwoCaptcha,
		APIKeyCipher: "x",
		Enabled:      true,
	}
	if err := captchas.Create(cfg); err != nil {
		t.Fatalf("create captcha: %v", err)
	}

	snapshots := []CaptchaBalanceSnapshot{
		{CaptchaConfigID: cfg.ID, Balance: 10, Unit: "usd", SampledAt: now.Add(-2 * time.Hour)},
		{CaptchaConfigID: cfg.ID, Balance: 9.75, Unit: "usd", SampledAt: now.Add(-90 * time.Minute)},
		{CaptchaConfigID: cfg.ID, Balance: 12, Unit: "usd", SampledAt: now.Add(-60 * time.Minute)},
		{CaptchaConfigID: cfg.ID, Balance: 11.5, Unit: "usd", SampledAt: now.Add(-30 * time.Minute)},
	}
	for _, snapshot := range snapshots {
		snapshot := snapshot
		if err := db.Create(&snapshot).Error; err != nil {
			t.Fatalf("create snapshot: %v", err)
		}
	}

	stats, err := captchas.SpendStats(cfg.ID, now)
	if err != nil {
		t.Fatalf("spend stats: %v", err)
	}
	if stats.Samples != len(snapshots) {
		t.Fatalf("samples = %d, want %d", stats.Samples, len(snapshots))
	}
	if diff := math.Abs(stats.TotalSpend - 0.75); diff > 0.000001 {
		t.Fatalf("total spend = %v, want 0.75", stats.TotalSpend)
	}
	if diff := math.Abs(stats.TodaySpend - 0.75); diff > 0.000001 {
		t.Fatalf("today spend = %v, want 0.75", stats.TodaySpend)
	}
	if diff := math.Abs(stats.SevenDaySpend - 0.75); diff > 0.000001 {
		t.Fatalf("seven day spend = %v, want 0.75", stats.SevenDaySpend)
	}
	if stats.LastSpend == nil || math.Abs(*stats.LastSpend-0.5) > 0.000001 {
		t.Fatalf("last spend = %#v, want 0.5", stats.LastSpend)
	}
	if stats.LastSpendAt == nil || !stats.LastSpendAt.Equal(snapshots[3].SampledAt) {
		t.Fatalf("last spend at = %#v, want %s", stats.LastSpendAt, snapshots[3].SampledAt)
	}
	if stats.SpendUnit != "usd" {
		t.Fatalf("spend unit = %q, want usd", stats.SpendUnit)
	}
}

func TestDeleteCaptchaCleansBalanceSnapshots(t *testing.T) {
	db := openTestDB(t)
	captchas := NewCaptchas(db)

	cfg := &CaptchaConfig{
		Name:         "captcha-delete",
		Type:         CaptchaTwoCaptcha,
		APIKeyCipher: "x",
		Enabled:      true,
	}
	if err := captchas.Create(cfg); err != nil {
		t.Fatalf("create captcha: %v", err)
	}
	if err := db.Create(&CaptchaBalanceSnapshot{
		CaptchaConfigID: cfg.ID,
		Balance:         1,
		Unit:            "usd",
		SampledAt:       time.Now(),
	}).Error; err != nil {
		t.Fatalf("create snapshot: %v", err)
	}

	if err := captchas.Delete(cfg.ID); err != nil {
		t.Fatalf("delete captcha: %v", err)
	}

	var count int64
	if err := db.Model(&CaptchaBalanceSnapshot{}).Where("captcha_config_id = ?", cfg.ID).Count(&count).Error; err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	if count != 0 {
		t.Fatalf("snapshot count = %d, want 0", count)
	}
}

func TestAggregateBalanceTrendFillsMissingDays(t *testing.T) {
	db := openTestDB(t)
	rates := NewRates(db)

	now := time.Now().In(trendLocation)
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation)
	day1 := day0.AddDate(0, 0, -1)
	day2 := day0.AddDate(0, 0, -2)

	snapshots := []BalanceSnapshot{
		{ChannelID: 1, Balance: 10, SampledAt: day2.Add(9 * time.Hour)},
		{ChannelID: 1, Balance: 20, SampledAt: day0.Add(12 * time.Hour)},
	}
	for _, snapshot := range snapshots {
		snapshot := snapshot
		if err := rates.AppendBalance(&snapshot); err != nil {
			t.Fatalf("append balance: %v", err)
		}
	}

	got, err := rates.AggregateBalanceTrend(3)
	if err != nil {
		t.Fatalf("aggregate balance trend: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 days, got %d", len(got))
	}

	want := []DailyAggregate{
		{Day: day2, Balance: 10},
		{Day: day1, Balance: 0},
		{Day: day0, Balance: 20},
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) {
			t.Fatalf("day %d mismatch: got %s want %s", i, got[i].Day, want[i].Day)
		}
		if got[i].Balance != want[i].Balance {
			t.Fatalf("balance %d mismatch: got %v want %v", i, got[i].Balance, want[i].Balance)
		}
	}
}

func TestAggregateCostTrend(t *testing.T) {
	db := openTestDB(t)
	rates := NewRates(db)

	now := time.Now().In(trendLocation)
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation)
	day1 := day0.AddDate(0, 0, -1)
	day2 := day0.AddDate(0, 0, -2)

	snapshots := []CostSnapshot{
		{ChannelID: 1, TodayCost: 1.1, SampledAt: day2.Add(9 * time.Hour)},
		{ChannelID: 1, TodayCost: 2.2, SampledAt: day2.Add(18 * time.Hour)},
		{ChannelID: 2, TodayCost: 0.8, SampledAt: day2.Add(10 * time.Hour)},
		{ChannelID: 1, TodayCost: 3.5, SampledAt: day1.Add(11 * time.Hour)},
		{ChannelID: 2, TodayCost: 1.2, SampledAt: day1.Add(13 * time.Hour)},
		{ChannelID: 2, TodayCost: 1.8, SampledAt: day1.Add(22 * time.Hour)},
		{ChannelID: 1, TodayCost: 4.0, SampledAt: day0.Add(8 * time.Hour)},
		{ChannelID: 2, TodayCost: 2.5, SampledAt: day0.Add(21 * time.Hour)},
	}
	for _, snapshot := range snapshots {
		snapshot := snapshot
		if err := rates.AppendCost(&snapshot); err != nil {
			t.Fatalf("append cost: %v", err)
		}
	}

	got, err := rates.AggregateCostTrend(3)
	if err != nil {
		t.Fatalf("aggregate cost trend: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 days, got %d", len(got))
	}

	want := []DailyCostAggregate{
		{Day: day2, Cost: 3.0},
		{Day: day1, Cost: 5.3},
		{Day: day0, Cost: 6.5},
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) {
			t.Fatalf("day %d mismatch: got %s want %s", i, got[i].Day, want[i].Day)
		}
		if got[i].Cost != want[i].Cost {
			t.Fatalf("cost %d mismatch: got %v want %v", i, got[i].Cost, want[i].Cost)
		}
	}
}

func TestAggregateCostTrendFillsMissingDays(t *testing.T) {
	db := openTestDB(t)
	rates := NewRates(db)

	now := time.Now().In(trendLocation)
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, trendLocation)
	day1 := day0.AddDate(0, 0, -1)
	day2 := day0.AddDate(0, 0, -2)

	snapshots := []CostSnapshot{
		{ChannelID: 1, TodayCost: 1.5, SampledAt: day2.Add(9 * time.Hour)},
		{ChannelID: 1, TodayCost: 2.5, SampledAt: day0.Add(12 * time.Hour)},
	}
	for _, snapshot := range snapshots {
		snapshot := snapshot
		if err := rates.AppendCost(&snapshot); err != nil {
			t.Fatalf("append cost: %v", err)
		}
	}

	got, err := rates.AggregateCostTrend(3)
	if err != nil {
		t.Fatalf("aggregate cost trend: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 days, got %d", len(got))
	}

	want := []DailyCostAggregate{
		{Day: day2, Cost: 1.5},
		{Day: day1, Cost: 0},
		{Day: day0, Cost: 2.5},
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) {
			t.Fatalf("day %d mismatch: got %s want %s", i, got[i].Day, want[i].Day)
		}
		if got[i].Cost != want[i].Cost {
			t.Fatalf("cost %d mismatch: got %v want %v", i, got[i].Cost, want[i].Cost)
		}
	}
}

func TestAggregateTrendUsesShanghaiDayBoundary(t *testing.T) {
	oldNow := trendNow
	trendNow = func() time.Time {
		return time.Date(2026, 6, 19, 16, 30, 0, 0, time.UTC)
	}
	t.Cleanup(func() { trendNow = oldNow })

	db := openTestDB(t)
	rates := NewRates(db)

	day0 := time.Date(2026, 6, 20, 0, 0, 0, 0, trendLocation)
	day1 := day0.AddDate(0, 0, -1)

	balanceSnapshots := []BalanceSnapshot{
		{ChannelID: 1, Balance: 10, SampledAt: time.Date(2026, 6, 19, 15, 59, 0, 0, time.UTC)},
		{ChannelID: 1, Balance: 20, SampledAt: time.Date(2026, 6, 19, 16, 1, 0, 0, time.UTC)},
	}
	for _, snapshot := range balanceSnapshots {
		snapshot := snapshot
		if err := rates.AppendBalance(&snapshot); err != nil {
			t.Fatalf("append balance: %v", err)
		}
	}

	costSnapshots := []CostSnapshot{
		{ChannelID: 1, TodayCost: 1.5, SampledAt: time.Date(2026, 6, 19, 15, 59, 0, 0, time.UTC)},
		{ChannelID: 1, TodayCost: 2.5, SampledAt: time.Date(2026, 6, 19, 16, 1, 0, 0, time.UTC)},
	}
	for _, snapshot := range costSnapshots {
		snapshot := snapshot
		if err := rates.AppendCost(&snapshot); err != nil {
			t.Fatalf("append cost: %v", err)
		}
	}

	balances, err := rates.AggregateBalanceTrend(2)
	if err != nil {
		t.Fatalf("aggregate balance trend: %v", err)
	}
	if len(balances) != 2 {
		t.Fatalf("balance days = %d, want 2", len(balances))
	}
	if !balances[0].Day.Equal(day1) || balances[0].Balance != 10 {
		t.Fatalf("previous shanghai day = %#v, want day %s balance 10", balances[0], day1)
	}
	if !balances[1].Day.Equal(day0) || balances[1].Balance != 20 {
		t.Fatalf("current shanghai day = %#v, want day %s balance 20", balances[1], day0)
	}

	costs, err := rates.AggregateCostTrend(2)
	if err != nil {
		t.Fatalf("aggregate cost trend: %v", err)
	}
	if len(costs) != 2 {
		t.Fatalf("cost days = %d, want 2", len(costs))
	}
	if !costs[0].Day.Equal(day1) || costs[0].Cost != 1.5 {
		t.Fatalf("previous shanghai day cost = %#v, want day %s cost 1.5", costs[0], day1)
	}
	if !costs[1].Day.Equal(day0) || costs[1].Cost != 2.5 {
		t.Fatalf("current shanghai day cost = %#v, want day %s cost 2.5", costs[1], day0)
	}
}

func TestDeleteCostSnapshotsBefore(t *testing.T) {
	db := openTestDB(t)
	rates := NewRates(db)

	now := time.Now()
	oldSnapshot := CostSnapshot{ChannelID: 1, TodayCost: 1.2, SampledAt: now.AddDate(0, 0, -10)}
	newSnapshot := CostSnapshot{ChannelID: 1, TodayCost: 2.3, SampledAt: now.AddDate(0, 0, -2)}
	if err := rates.AppendCost(&oldSnapshot); err != nil {
		t.Fatalf("append old cost: %v", err)
	}
	if err := rates.AppendCost(&newSnapshot); err != nil {
		t.Fatalf("append new cost: %v", err)
	}

	deleted, err := rates.DeleteCostSnapshotsBefore(now.AddDate(0, 0, -5))
	if err != nil {
		t.Fatalf("delete cost snapshots: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}

	var count int64
	if err := db.Model(&CostSnapshot{}).Count(&count).Error; err != nil {
		t.Fatalf("count cost snapshots: %v", err)
	}
	if count != 1 {
		t.Fatalf("remaining count = %d, want 1", count)
	}
}

func TestTryClaimCooldown(t *testing.T) {
	db := openTestDB(t)
	notifications := NewNotifications(db)

	ok, err := notifications.TryClaimCooldown(1, EventBalanceLow, time.Minute)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if !ok {
		t.Fatal("first claim should succeed")
	}

	ok, err = notifications.TryClaimCooldown(1, EventBalanceLow, time.Minute)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if ok {
		t.Fatal("second claim should be blocked by cooldown")
	}

	oldTime := time.Now().Add(-2 * time.Minute)
	if err := db.Model(&NotificationCooldown{}).
		Where("channel_id = ? AND event = ?", 1, EventBalanceLow).
		Updates(map[string]any{
			"last_sent_at": oldTime,
			"updated_at":   oldTime,
		}).Error; err != nil {
		t.Fatalf("age cooldown: %v", err)
	}

	ok, err = notifications.TryClaimCooldown(1, EventBalanceLow, time.Minute)
	if err != nil {
		t.Fatalf("third claim: %v", err)
	}
	if !ok {
		t.Fatal("third claim should succeed after cooldown expires")
	}
}

func TestTryClaimCooldownConcurrent(t *testing.T) {
	db := openTestDB(t)
	notifications := NewNotifications(db)

	var claimed int32
	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			ok, err := notifications.TryClaimCooldown(2, EventBalanceLow, time.Minute)
			if err != nil {
				t.Errorf("concurrent claim: %v", err)
				return
			}
			if ok {
				atomic.AddInt32(&claimed, 1)
			}
		}()
	}
	wg.Wait()

	if claimed != 1 {
		t.Fatalf("expected exactly one successful claim, got %d", claimed)
	}
}

func TestUpstreamAnnouncementsSyncDedupes(t *testing.T) {
	db := openTestDB(t)
	announcements := NewUpstreamAnnouncements(db)

	now := time.Now()
	items := []UpstreamAnnouncement{
		{SourceKey: "a", Title: "A", Content: "one", FirstSeenAt: now},
		{SourceKey: "a", Title: "A2", Content: "dup", FirstSeenAt: now.Add(time.Second)},
	}
	newItems, err := announcements.Sync(1, items)
	if err != nil {
		t.Fatalf("sync announcements: %v", err)
	}
	if len(newItems) != 1 {
		t.Fatalf("new items = %d, want 1", len(newItems))
	}

	count, err := announcements.CountByChannel(1)
	if err != nil {
		t.Fatalf("count by channel: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}

func TestUpstreamAnnouncementsListLatest(t *testing.T) {
	db := openTestDB(t)
	announcements := NewUpstreamAnnouncements(db)

	now := time.Now()
	publishedOld := now.Add(-3 * time.Hour)
	publishedNew := now.Add(-1 * time.Hour)
	items := []UpstreamAnnouncement{
		{ChannelID: 1, SourceKey: "a", Content: "body", PublishedAt: &publishedOld, FirstSeenAt: now.Add(3 * time.Minute)},
		{ChannelID: 1, SourceKey: "b", Content: "body", PublishedAt: &publishedNew, FirstSeenAt: now.Add(1 * time.Minute)},
		{ChannelID: 1, SourceKey: "c", Content: "body", FirstSeenAt: now.Add(4 * time.Minute)},
	}
	for _, item := range items {
		item := item
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("create announcement: %v", err)
		}
	}

	list, err := announcements.ListLatest(2)
	if err != nil {
		t.Fatalf("list latest: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2", len(list))
	}
	if list[0].SourceKey != "b" || list[1].SourceKey != "a" {
		t.Fatalf("unexpected order: %#v", list)
	}
}

func TestUpstreamAnnouncementsDeleteByChannel(t *testing.T) {
	db := openTestDB(t)
	announcements := NewUpstreamAnnouncements(db)

	now := time.Now()
	if _, err := announcements.Sync(1, []UpstreamAnnouncement{{
		SourceKey:   "a",
		Content:     "one",
		FirstSeenAt: now,
	}}); err != nil {
		t.Fatalf("sync announcements: %v", err)
	}
	if _, err := announcements.Sync(2, []UpstreamAnnouncement{{
		SourceKey:   "b",
		Content:     "two",
		FirstSeenAt: now,
	}}); err != nil {
		t.Fatalf("sync announcements: %v", err)
	}

	rows, err := announcements.DeleteByChannel(1)
	if err != nil {
		t.Fatalf("delete by channel: %v", err)
	}
	if rows != 1 {
		t.Fatalf("rows = %d, want 1", rows)
	}
	list, total, err := announcements.ListPage(1, 10)
	if err != nil {
		t.Fatalf("list page: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].ChannelID != 2 {
		t.Fatalf("unexpected remaining announcements: total=%d list=%#v", total, list)
	}
}

func TestUpstreamAnnouncementsDeleteBefore(t *testing.T) {
	db := openTestDB(t)
	announcements := NewUpstreamAnnouncements(db)

	oldTime := time.Now().AddDate(0, 0, -10)
	newTime := time.Now()
	if _, err := announcements.Sync(1, []UpstreamAnnouncement{{
		SourceKey:   "old",
		Content:     "old",
		FirstSeenAt: oldTime,
	}}); err != nil {
		t.Fatalf("sync announcements: %v", err)
	}
	if _, err := announcements.Sync(1, []UpstreamAnnouncement{{
		SourceKey:   "new",
		Content:     "new",
		FirstSeenAt: newTime,
	}}); err != nil {
		t.Fatalf("sync announcements: %v", err)
	}

	rows, err := announcements.DeleteBefore(time.Now().AddDate(0, 0, -5))
	if err != nil {
		t.Fatalf("delete before: %v", err)
	}
	if rows != 1 {
		t.Fatalf("rows = %d, want 1", rows)
	}
	list, total, err := announcements.ListPage(1, 10)
	if err != nil {
		t.Fatalf("list page: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].SourceKey != "new" {
		t.Fatalf("unexpected remaining announcements: total=%d list=%#v", total, list)
	}
}

func TestUpdateCosts(t *testing.T) {
	db := openTestDB(t)
	channels := NewChannels(db)

	c := &Channel{
		Name:           "test",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	if err := channels.Create(c); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	if err := channels.UpdateCosts(c.ID, 1.23, 9.87); err != nil {
		t.Fatalf("update costs: %v", err)
	}

	got, err := channels.FindByID(c.ID)
	if err != nil {
		t.Fatalf("find channel: %v", err)
	}
	if got.TodayCost == nil || *got.TodayCost != 1.23 {
		t.Fatalf("today cost mismatch: %#v", got.TodayCost)
	}
	if got.TotalCost == nil || *got.TotalCost != 9.87 {
		t.Fatalf("total cost mismatch: %#v", got.TotalCost)
	}
}

func TestChannelListsExcludeArchivedRows(t *testing.T) {
	db := openTestDB(t)
	channels := NewChannels(db)
	active := &Channel{Name: "active", Type: ChannelTypeNewAPI, SiteURL: "https://active.example.com", Username: "u", PasswordCipher: "x", MonitorEnabled: true}
	archived := &Channel{Name: "archived", Type: ChannelTypeNewAPI, SiteURL: "https://archived.example.com", Username: "u", PasswordCipher: "x", MonitorEnabled: true}
	if err := channels.Create(active); err != nil {
		t.Fatalf("create active channel: %v", err)
	}
	if err := channels.Create(archived); err != nil {
		t.Fatalf("create archived channel: %v", err)
	}
	now := time.Now()
	if err := db.Model(&Channel{}).Where("id = ?", archived.ID).Updates(map[string]any{
		"archived_at": now, "archive_reason": "merged_into:1",
	}).Error; err != nil {
		t.Fatalf("archive channel: %v", err)
	}

	list, err := channels.List()
	if err != nil || len(list) != 1 || list[0].ID != active.ID {
		t.Fatalf("active list = %#v, err = %v", list, err)
	}
	page, total, err := channels.ListPage(1, 10)
	if err != nil || total != 1 || len(page) != 1 || page[0].ID != active.ID {
		t.Fatalf("active page = %#v, total = %d, err = %v", page, total, err)
	}
	monitored, err := channels.ListMonitorEnabled()
	if err != nil || len(monitored) != 1 || monitored[0].ID != active.ID {
		t.Fatalf("monitored list = %#v, err = %v", monitored, err)
	}
	if got, err := channels.FindByID(archived.ID); err != nil || got.ArchiveReason != "merged_into:1" {
		t.Fatalf("archived audit row = %#v, err = %v", got, err)
	}
}

func TestHardDeleteAllowsReusingNames(t *testing.T) {
	db := openTestDB(t)

	channels := NewChannels(db)
	ch := &Channel{
		Name:           "demo",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := channels.Delete(ch.ID); err != nil {
		t.Fatalf("delete channel: %v", err)
	}
	ch = &Channel{
		Name:           "demo",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("recreate channel: %v", err)
	}

	captchas := NewCaptchas(db)
	cfg := &CaptchaConfig{
		Name:         "solver",
		Type:         CaptchaCapSolver,
		APIKeyCipher: "x",
		Enabled:      true,
	}
	if err := captchas.Create(cfg); err != nil {
		t.Fatalf("create captcha: %v", err)
	}
	if err := captchas.Delete(cfg.ID); err != nil {
		t.Fatalf("delete captcha: %v", err)
	}
	cfg = &CaptchaConfig{
		Name:         "solver",
		Type:         CaptchaCapSolver,
		APIKeyCipher: "x",
		Enabled:      true,
	}
	if err := captchas.Create(cfg); err != nil {
		t.Fatalf("recreate captcha: %v", err)
	}

	notifications := NewNotifications(db)
	notify := &NotificationChannel{
		Name:         "telegram",
		Type:         NotifyTelegram,
		ConfigCipher: "x",
		Enabled:      true,
	}
	if err := notifications.CreateChannel(notify); err != nil {
		t.Fatalf("create notification channel: %v", err)
	}
	if err := notifications.DeleteChannel(notify.ID); err != nil {
		t.Fatalf("delete notification channel: %v", err)
	}
	notify = &NotificationChannel{
		Name:         "telegram",
		Type:         NotifyTelegram,
		ConfigCipher: "x",
		Enabled:      true,
	}
	if err := notifications.CreateChannel(notify); err != nil {
		t.Fatalf("recreate notification channel: %v", err)
	}
}

func TestDeleteChannelCleansScopedState(t *testing.T) {
	db := openTestDB(t)

	channels := NewChannels(db)
	ch := &Channel{
		Name:           "demo",
		Type:           ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	now := time.Now()
	if err := db.Create(&AuthSession{ChannelID: ch.ID}).Error; err != nil {
		t.Fatalf("create auth session: %v", err)
	}
	if err := db.Create(&RateSnapshot{ChannelID: ch.ID, ModelName: "old", Ratio: 1, LastSeenAt: now}).Error; err != nil {
		t.Fatalf("create rate snapshot: %v", err)
	}
	if err := db.Create(&RateChangeLog{ChannelID: ch.ID, ModelName: "old", NewRatio: 1, ChangedAt: now}).Error; err != nil {
		t.Fatalf("create rate change: %v", err)
	}
	if err := db.Create(&BalanceSnapshot{ChannelID: ch.ID, Balance: 1, SampledAt: now}).Error; err != nil {
		t.Fatalf("create balance snapshot: %v", err)
	}
	if err := db.Create(&CostSnapshot{ChannelID: ch.ID, TodayCost: 1, SampledAt: now}).Error; err != nil {
		t.Fatalf("create cost snapshot: %v", err)
	}
	if err := db.Create(&MonitorLog{ChannelID: ch.ID, Job: MonitorJobBalance, Success: true, StartedAt: now, FinishedAt: now}).Error; err != nil {
		t.Fatalf("create monitor log: %v", err)
	}
	if err := db.Create(&NotificationCooldown{ChannelID: ch.ID, Event: EventBalanceLow, LastSentAt: now}).Error; err != nil {
		t.Fatalf("create cooldown: %v", err)
	}
	if err := db.Create(&NotificationLog{ChannelID: 99, UpstreamChannelID: ch.ID, Event: EventBalanceLow, Subject: "alert", Success: true, SentAt: now}).Error; err != nil {
		t.Fatalf("create notification log: %v", err)
	}
	if err := db.Create(&NotificationLog{ChannelID: 99, Event: EventBalanceLow, Subject: "demo 余额低于阈值", Success: true, SentAt: now}).Error; err != nil {
		t.Fatalf("create legacy notification log: %v", err)
	}
	if err := db.Create(&UpstreamAnnouncement{ChannelID: ch.ID, SourceKey: "a", Content: "deleted", FirstSeenAt: now}).Error; err != nil {
		t.Fatalf("create announcement: %v", err)
	}

	if err := channels.Delete(ch.ID); err != nil {
		t.Fatalf("delete channel: %v", err)
	}

	for _, tt := range []struct {
		name  string
		model any
	}{
		{"auth_sessions", &AuthSession{}},
		{"rate_snapshots", &RateSnapshot{}},
		{"rate_change_logs", &RateChangeLog{}},
		{"balance_snapshots", &BalanceSnapshot{}},
		{"cost_snapshots", &CostSnapshot{}},
		{"monitor_logs", &MonitorLog{}},
		{"notification_cooldowns", &NotificationCooldown{}},
		{"upstream_announcements", &UpstreamAnnouncement{}},
		{"notification_logs", &NotificationLog{}},
	} {
		var count int64
		q := db.Model(tt.model).Where("channel_id = ?", ch.ID)
		if tt.name == "notification_logs" {
			q = db.Model(tt.model).Where("upstream_channel_id = ? OR subject LIKE ?", ch.ID, "%"+ch.Name+"%")
		}
		if err := q.Count(&count).Error; err != nil {
			t.Fatalf("count %s: %v", tt.name, err)
		}
		if count != 0 {
			t.Fatalf("%s count = %d, want 0", tt.name, count)
		}
	}
}

func TestAutoMigrateDropsDeletedAtColumns(t *testing.T) {
	db := openTestDB(t)

	for _, ddl := range []string{
		"ALTER TABLE channels ADD COLUMN deleted_at datetime",
		"ALTER TABLE captcha_configs ADD COLUMN deleted_at datetime",
		"ALTER TABLE notification_channels ADD COLUMN deleted_at datetime",
		"CREATE INDEX idx_channels_deleted_at ON channels(deleted_at)",
		"CREATE INDEX idx_captcha_configs_deleted_at ON captcha_configs(deleted_at)",
		"CREATE INDEX idx_notification_channels_deleted_at ON notification_channels(deleted_at)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("exec %q: %v", ddl, err)
		}
	}

	now := time.Now()
	activeChannel := &Channel{
		Name:           "active-channel",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	deletedChannel := &Channel{
		Name:           "deleted-channel",
		Type:           ChannelTypeNewAPI,
		SiteURL:        "https://example.com",
		Username:       "u",
		PasswordCipher: "x",
		MonitorEnabled: true,
	}
	if err := db.Create(activeChannel).Error; err != nil {
		t.Fatalf("create active channel: %v", err)
	}
	if err := db.Create(deletedChannel).Error; err != nil {
		t.Fatalf("create deleted channel: %v", err)
	}
	if err := db.Table("channels").Where("id = ?", deletedChannel.ID).Update("deleted_at", now).Error; err != nil {
		t.Fatalf("mark deleted channel: %v", err)
	}

	activeCaptcha := &CaptchaConfig{Name: "active-captcha", Type: CaptchaCapSolver, APIKeyCipher: "x", Enabled: true}
	deletedCaptcha := &CaptchaConfig{Name: "deleted-captcha", Type: CaptchaCapSolver, APIKeyCipher: "x", Enabled: true}
	if err := db.Create(activeCaptcha).Error; err != nil {
		t.Fatalf("create active captcha: %v", err)
	}
	if err := db.Create(deletedCaptcha).Error; err != nil {
		t.Fatalf("create deleted captcha: %v", err)
	}
	if err := db.Table("captcha_configs").Where("id = ?", deletedCaptcha.ID).Update("deleted_at", now).Error; err != nil {
		t.Fatalf("mark deleted captcha: %v", err)
	}

	activeNotify := &NotificationChannel{Name: "active-notify", Type: NotifyTelegram, ConfigCipher: "x", Enabled: true}
	deletedNotify := &NotificationChannel{Name: "deleted-notify", Type: NotifyTelegram, ConfigCipher: "x", Enabled: true}
	if err := db.Create(activeNotify).Error; err != nil {
		t.Fatalf("create active notification channel: %v", err)
	}
	if err := db.Create(deletedNotify).Error; err != nil {
		t.Fatalf("create deleted notification channel: %v", err)
	}
	if err := db.Table("notification_channels").Where("id = ?", deletedNotify.ID).Update("deleted_at", now).Error; err != nil {
		t.Fatalf("mark deleted notification channel: %v", err)
	}

	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	for _, table := range []string{"channels", "captcha_configs", "notification_channels"} {
		hasColumn, err := tableHasColumn(db, table, "deleted_at")
		if err != nil {
			t.Fatalf("inspect %s.deleted_at: %v", table, err)
		}
		if hasColumn {
			t.Fatalf("%s.deleted_at still exists", table)
		}
	}

	var count int64
	if err := db.Model(&Channel{}).Count(&count).Error; err != nil {
		t.Fatalf("count channels: %v", err)
	}
	if count != 1 {
		t.Fatalf("channel count = %d, want 1", count)
	}
	if err := db.Model(&CaptchaConfig{}).Count(&count).Error; err != nil {
		t.Fatalf("count captchas: %v", err)
	}
	if count != 1 {
		t.Fatalf("captcha count = %d, want 1", count)
	}
	if err := db.Model(&NotificationChannel{}).Count(&count).Error; err != nil {
		t.Fatalf("count notification channels: %v", err)
	}
	if count != 1 {
		t.Fatalf("notification channel count = %d, want 1", count)
	}
}

func TestAuthSessionsFindUserIDsByChannelIDs(t *testing.T) {
	db := openTestDB(t)
	sessions := NewAuthSessions(db)

	empty, err := sessions.FindUserIDsByChannelIDs(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty input got=%v err=%v", empty, err)
	}

	if err := db.Create(&AuthSession{ChannelID: 101, UserID: "u-101"}).Error; err != nil {
		t.Fatalf("create session 101: %v", err)
	}
	if err := db.Create(&AuthSession{ChannelID: 102, UserID: "u-102"}).Error; err != nil {
		t.Fatalf("create session 102: %v", err)
	}

	got, err := sessions.FindUserIDsByChannelIDs([]uint{101, 999, 102})
	if err != nil {
		t.Fatalf("FindUserIDsByChannelIDs: %v", err)
	}
	if len(got) != 2 || got[101] != "u-101" || got[102] != "u-102" {
		t.Fatalf("got = %#v, want map[101:u-101 102:u-102]", got)
	}
}

func TestAtomicUpsertsConcurrency(t *testing.T) {
	db := openTestDB(t)
	secStore := NewSecurityStore(db)
	authSessions := NewAuthSessions(db)
	ownedSites := NewOwnedSites(db)
	rates := NewRates(db)

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers*6)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := secStore.UpsertEvent(SecurityEvent{
				Fingerprint: "fp-concurrent",
				Category:    "brute_force",
				Severity:    "high",
				Title:       "Brute Force",
				Summary:     fmt.Sprintf("worker-%d", idx),
				MetricValue: float64(idx + 1),
			}); err != nil {
				errs <- fmt.Errorf("UpsertEvent: %w", err)
			}
			if err := authSessions.Upsert(&AuthSession{
				ChannelID:         77,
				UserID:            fmt.Sprintf("user-%d", idx),
				AccessTokenCipher: fmt.Sprintf("tok-%d", idx),
			}); err != nil {
				errs <- fmt.Errorf("AuthSessions.Upsert: %w", err)
			}
			if err := ownedSites.UpsertAccountCost(&OwnedPoolAccountCost{
				SiteID:      88,
				AccountID:   "acc-1",
				AccountName: fmt.Sprintf("Account-%d", idx),
				ManualCost:  float64(idx + 1),
				Currency:    "USD",
			}); err != nil {
				errs <- fmt.Errorf("OwnedSites.UpsertAccountCost: %w", err)
			}
			if err := rates.UpsertChannelCostDaily(&ChannelCostDaily{
				ChannelID: 99,
				CostDate:  "2026-12-04",
				Cost:      float64(idx + 1),
				Source:    ChannelCostSourceUsageRecords,
			}); err != nil {
				errs <- fmt.Errorf("UpsertChannelCostDaily: %w", err)
			}
			if err := rates.UpsertChannelRechargeTotal(99, idx+1, float64(idx+1)*10, time.Now()); err != nil {
				errs <- fmt.Errorf("UpsertChannelRechargeTotal: %w", err)
			}
			if _, err := rates.FinalizeChannelCostDaily(100, "2026-12-03", "2026-12-04", time.Now()); err != nil {
				errs <- fmt.Errorf("FinalizeChannelCostDaily: %w", err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent upsert failed: %v", err)
	}

	var ev SecurityEvent
	if err := db.Where("fingerprint = ?", "fp-concurrent").First(&ev).Error; err != nil {
		t.Fatalf("load security event: %v", err)
	}
	if ev.OccurrenceCount != workers {
		t.Fatalf("SecurityEvent.OccurrenceCount = %d, want %d", ev.OccurrenceCount, workers)
	}

	// Verify an acknowledged event stays acknowledged while the condition persists at the same severity.
	ackAt := time.Now()
	if err := db.Model(&ev).Updates(map[string]any{"acknowledged": true, "acknowledged_at": &ackAt}).Error; err != nil {
		t.Fatalf("acknowledge security event: %v", err)
	}
	still, err := secStore.UpsertEvent(SecurityEvent{
		Fingerprint: "fp-concurrent",
		Category:    "brute_force",
		Severity:    "high",
		Title:       "Brute Force",
	})
	if err != nil {
		t.Fatalf("re-upsert security event: %v", err)
	}
	if !still.Acknowledged || still.OccurrenceCount != workers+1 {
		t.Fatalf("expected acknowledged event to stay acknowledged at same severity, got ack=%v count=%d", still.Acknowledged, still.OccurrenceCount)
	}
	// A severity upgrade re-opens the acknowledged event.
	reopened, err := secStore.UpsertEvent(SecurityEvent{
		Fingerprint: "fp-concurrent",
		Category:    "brute_force",
		Severity:    "critical",
		Title:       "Brute Force",
	})
	if err != nil {
		t.Fatalf("upgrade security event: %v", err)
	}
	if reopened.Acknowledged || reopened.OccurrenceCount != workers+2 {
		t.Fatalf("expected severity upgrade to re-open event, got ack=%v count=%d", reopened.Acknowledged, reopened.OccurrenceCount)
	}
}

func TestCaptchaSpendStatsBatch(t *testing.T) {
	db := openTestDB(t)
	captchas := NewCaptchas(db)
	now := time.Now()
	b1, b2 := 10.0, 7.5
	if err := captchas.UpdateBalance(1, &b1, "usd", "", now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := captchas.UpdateBalance(1, &b2, "usd", "", now.Add(-1*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b3 := 5.0
	if err := captchas.UpdateBalance(2, &b3, "usd", "", now.Add(-1*time.Hour)); err != nil {
		t.Fatal(err)
	}

	batch, err := captchas.SpendStatsBatch([]uint{1, 2, 3}, now)
	if err != nil {
		t.Fatalf("SpendStatsBatch: %v", err)
	}
	single1, err := captchas.SpendStats(1, now)
	if err != nil {
		t.Fatal(err)
	}
	if batch[1] == nil || math.Abs(batch[1].TotalSpend-single1.TotalSpend) > 1e-9 || batch[1].Samples != 2 {
		t.Fatalf("batch[1] = %+v, want %+v", batch[1], single1)
	}
	if batch[2] == nil || batch[2].Samples != 1 || batch[3] == nil || batch[3].Samples != 0 {
		t.Fatalf("unexpected batch stats: %+v", batch)
	}
}

func TestAdaptiveDispatchSaveManyBatchUpsertPreservesCreatedAt(t *testing.T) {
	db := openTestDB(t)
	store := NewAdaptiveDispatchStates(db)
	ctx := context.Background()

	initialRows := make([]AdaptiveDispatchState, 0, 130)
	for i := 1; i <= 130; i++ {
		initialRows = append(initialRows, AdaptiveDispatchState{
			AccountID:        int64(i),
			AccountName:      fmt.Sprintf("Acc-%d", i),
			Platform:         "openai",
			State:            "healthy",
			RecommendedState: "healthy",
			BaselinePriority: 100,
			ActualPriority:   100,
			LongTTFTP90Ms:    1200,
		})
	}
	if err := store.SaveMany(ctx, initialRows); err != nil {
		t.Fatalf("initial SaveMany: %v", err)
	}
	loaded1, err := store.List(ctx)
	if err != nil || len(loaded1) != 130 {
		t.Fatalf("loaded1 len=%d err=%v, want 130", len(loaded1), err)
	}
	createdByID := make(map[int64]time.Time, len(loaded1))
	updatedByID := make(map[int64]time.Time, len(loaded1))
	for _, r := range loaded1 {
		if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() {
			t.Fatalf("account %d missing timestamps: created=%v updated=%v", r.AccountID, r.CreatedAt, r.UpdatedAt)
		}
		createdByID[r.AccountID] = r.CreatedAt
		updatedByID[r.AccountID] = r.UpdatedAt
	}

	time.Sleep(15 * time.Millisecond)

	// Simulate subsequent 30s adaptive loop where existing rows come from List()
	// with non-zero CreatedAt/UpdatedAt (plus duplicate account_id safety).
	updatedRows := make([]AdaptiveDispatchState, 0, 133)
	for _, existing := range loaded1 {
		row := existing
		row.AccountName = fmt.Sprintf("Acc-Updated-%d", row.AccountID)
		row.State = "observe"
		row.RecommendedState = "observe"
		row.ActualPriority = 300
		row.LongTTFTP90Ms = 4500
		updatedRows = append(updatedRows, row)
	}
	for i := 131; i <= 132; i++ {
		updatedRows = append(updatedRows, AdaptiveDispatchState{
			AccountID:        int64(i),
			AccountName:      fmt.Sprintf("Acc-Updated-%d", i),
			Platform:         "openai",
			State:            "observe",
			RecommendedState: "observe",
			BaselinePriority: 100,
			ActualPriority:   300,
			LongTTFTP90Ms:    4500,
		})
	}
	// Duplicate AccountID in same batch must dedupe cleanly (last write wins).
	dup := updatedRows[0]
	dup.LongTTFTP90Ms = 4600
	updatedRows = append(updatedRows, dup)

	if err := store.SaveMany(ctx, updatedRows); err != nil {
		t.Fatalf("second SaveMany: %v", err)
	}
	loaded2, err := store.List(ctx)
	if err != nil || len(loaded2) != 132 {
		t.Fatalf("loaded2 len=%d err=%v, want 132", len(loaded2), err)
	}
	for _, r := range loaded2 {
		wantP90 := int64(4500)
		if r.AccountID == dup.AccountID {
			wantP90 = 4600
		}
		if r.State != "observe" || r.ActualPriority != 300 || r.LongTTFTP90Ms != wantP90 {
			t.Fatalf("account %d was not updated by batch upsert: %+v", r.AccountID, r)
		}
		if prevCreated, existed := createdByID[r.AccountID]; existed && !r.CreatedAt.Equal(prevCreated) {
			t.Fatalf("account %d created_at overwritten: got %v, want %v", r.AccountID, r.CreatedAt, prevCreated)
		}
		if prevUpdated, existed := updatedByID[r.AccountID]; existed && !r.UpdatedAt.After(prevUpdated) {
			t.Fatalf("account %d updated_at froze on batch upsert: got %v, prev %v", r.AccountID, r.UpdatedAt, prevUpdated)
		}
	}
}

func TestRunRetentionMaintenanceDeletesStringPKRateMonitorCache(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UTC()
	stale := OHLaoRateMonitorCache{
		CacheKey:    "stale-range-key",
		RangeKey:    "7d",
		RangeStart:  "2026-12-01",
		RangeEnd:    "2026-12-07",
		ChannelKey:  "all",
		PayloadJSON: "{}",
		CreatedAt:   now.AddDate(0, 0, -10),
		UpdatedAt:   now.AddDate(0, 0, -10),
	}
	fresh := OHLaoRateMonitorCache{
		CacheKey:    "fresh-range-key",
		RangeKey:    "24h",
		RangeStart:  "2026-12-19",
		RangeEnd:    "2026-12-20",
		ChannelKey:  "all",
		PayloadJSON: "{}",
		CreatedAt:   now.Add(-time.Hour),
		UpdatedAt:   now.Add(-time.Hour),
	}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatalf("create stale cache: %v", err)
	}
	if err := db.Model(&OHLaoRateMonitorCache{}).Where("cache_key = ?", stale.CacheKey).UpdateColumn("updated_at", now.AddDate(0, 0, -10)).Error; err != nil {
		t.Fatalf("backdate stale cache: %v", err)
	}
	if err := db.Create(&fresh).Error; err != nil {
		t.Fatalf("create fresh cache: %v", err)
	}

	deleted, err := RunRetentionMaintenance(context.Background(), db, now)
	if err != nil {
		t.Fatalf("RunRetentionMaintenance error: %v", err)
	}
	if deleted["ohlao_rate_monitor_caches"] != 1 {
		t.Fatalf("deleted ohlao_rate_monitor_caches = %d, want 1 (map=%v)", deleted["ohlao_rate_monitor_caches"], deleted)
	}
	var remaining []OHLaoRateMonitorCache
	if err := db.Find(&remaining).Error; err != nil {
		t.Fatalf("list remaining caches: %v", err)
	}
	if len(remaining) != 1 || remaining[0].CacheKey != fresh.CacheKey {
		t.Fatalf("unexpected remaining caches: %+v", remaining)
	}
}
