package storage

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
)

func TestPostgresDSNPreservesCredentials(t *testing.T) {
	want := DBConfig{Host: "::1", Port: 5432, User: "ops", Password: "s p@ss'\\=word", Name: "ohlao_ops"}
	got, err := pgx.ParseConfig(want.PostgresDSN())
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != want.Host || got.User != want.User || got.Password != want.Password || got.Database != want.Name {
		t.Fatal("PostgreSQL DSN changed the endpoint or credentials")
	}
	if got.RuntimeParams["statement_timeout"] != "30000" || got.RuntimeParams["idle_in_transaction_session_timeout"] != "30000" {
		t.Fatalf("expected safe PG session timeouts in DSN, got %+v", got.RuntimeParams)
	}
}

// This opt-in check runs against a disposable migrated database, never production.
func TestPostgresMigratedStorageLifecycle(t *testing.T) {
	name := os.Getenv("OPS_TEST_DATABASE")
	if name == "" {
		t.Skip("OPS_TEST_DATABASE is not set")
	}
	if !strings.HasSuffix(name, "_migration_test") {
		t.Fatal("test database must end in _migration_test")
	}
	db, err := Open(DBConfig{Driver: DBDriverPostgres, Host: os.Getenv("PGHOST"), Port: 5432,
		User: os.Getenv("PGUSER"), Password: os.Getenv("PGPASSWORD"), Name: name})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	var before int64
	if err := db.Model(&Channel{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("verify rollback")
	err = db.Transaction(func(tx *gorm.DB) error {
		balance := 123.456789123
		row := Channel{Name: "migration-lifecycle-check", Type: ChannelTypeSub2API,
			SiteURL: "https://example.invalid", Username: "migration", PasswordCipher: "test-only", LastBalance: &balance}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		var got Channel
		if err := tx.First(&got, row.ID).Error; err != nil {
			return err
		}
		if got.LastBalance == nil || *got.LastBalance != balance {
			return errors.New("amount precision lost")
		}
		at := time.Date(2026, 11, 15, 1, 2, 3, 0, time.FixedZone("CST", 8*3600))
		snapshot := BalanceSnapshot{ChannelID: row.ID, Balance: balance, SampledAt: at}
		if err := tx.Create(&snapshot).Error; err != nil {
			return err
		}
		var restored BalanceSnapshot
		if err := tx.First(&restored, snapshot.ID).Error; err != nil {
			return err
		}
		if restored.Balance != balance || !restored.SampledAt.Equal(at) {
			return errors.New("snapshot value or timestamp changed")
		}
		longError := strings.Repeat("upstream collection error; ", 100)
		raw := OHLaoDailyAccountingRawSnapshot{BusinessDate: "2099-11-15", CollectedAt: at,
			ChannelDetailsJSON: "[]", CollectionError: longError, LatestError: longError}
		if err := tx.Create(&raw).Error; err != nil {
			return err
		}
		var restoredRaw OHLaoDailyAccountingRawSnapshot
		if err := tx.First(&restoredRaw, raw.ID).Error; err != nil {
			return err
		}
		if restoredRaw.CollectionError != longError || restoredRaw.LatestError != longError {
			return errors.New("accounting retry evidence was truncated")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("lifecycle: %v", err)
	}
	var after int64
	if err := db.Model(&Channel{}).Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("rolled back write remained in database")
	}
}
