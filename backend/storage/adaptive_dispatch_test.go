package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestAdaptiveDispatchStatesSaveManyAndPruneInactive(t *testing.T) {
	db, err := Open(DBConfig{Driver: DBDriverSQLite, Path: filepath.Join(t.TempDir(), "adaptive.db")})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	defer sqlDB.Close()
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	store := NewAdaptiveDispatchStates(db)
	ctx := context.Background()
	rows := []AdaptiveDispatchState{
		{AccountID: 1, AccountName: "one", State: "healthy", RecommendedState: "healthy"},
		{AccountID: 2, AccountName: "two", State: "observe", RecommendedState: "observe"},
		{AccountID: 3, AccountName: "three-paused", State: "open", RecommendedState: "open", PauseApplied: true},
	}
	if err := store.SaveMany(ctx, rows); err != nil {
		t.Fatalf("save many: %v", err)
	}
	got, err := store.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("rows = %d, want 3", len(got))
	}
	pruned, err := store.PruneInactiveStates(ctx, []int64{1})
	if err != nil {
		t.Fatalf("prune inactive states: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned = %d, want 1 (account 2 removed, account 3 pause_applied preserved)", pruned)
	}
	got, err = store.List(ctx)
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rows after prune = %d, want 2", len(got))
	}
}

func TestAdaptiveDispatchEventsRecordListAndDelete(t *testing.T) {
	db, err := Open(DBConfig{Driver: DBDriverSQLite, Path: filepath.Join(t.TempDir(), "adaptive-events.db")})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	defer sqlDB.Close()
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	store := NewAdaptiveDispatchStates(db)
	ctx := context.Background()
	now := time.Now()
	if err := store.RecordEvent(ctx, &AdaptiveDispatchEvent{
		AccountID:        10,
		AccountName:      "ACC-OLD",
		Action:           "priority",
		PreviousPriority: 20,
		TargetPriority:   300,
		Reason:           "old event",
		Mode:             "priority",
		CreatedAt:        now.AddDate(0, 0, -20),
	}); err != nil {
		t.Fatalf("record old event: %v", err)
	}
	if err := store.RecordEvent(ctx, &AdaptiveDispatchEvent{
		AccountID:        11,
		AccountName:      "ACC-NEW",
		Action:           "pause",
		PreviousPriority: 300,
		TargetPriority:   999,
		Reason:           "new event",
		Mode:             "full",
		CreatedAt:        now,
	}); err != nil {
		t.Fatalf("record new event: %v", err)
	}
	events, err := store.ListEvents(ctx, 10)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 2 || events[0].AccountName != "ACC-NEW" {
		t.Fatalf("unexpected events order: %#v", events)
	}
	deleted, err := store.DeleteEventsBefore(ctx, now.AddDate(0, 0, -14))
	if err != nil {
		t.Fatalf("delete old events: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	events, err = store.ListEvents(ctx, 10)
	if err != nil {
		t.Fatalf("list remaining events: %v", err)
	}
	if len(events) != 1 || events[0].AccountName != "ACC-NEW" {
		t.Fatalf("unexpected remaining events: %#v", events)
	}
}
