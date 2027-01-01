package storage

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	sqliteDriver "github.com/glebarez/sqlite"
	postgresDriver "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type DBDriver string

const (
	// SQLite is retained only for offline migration and unit tests. Production
	// deployments use PostgreSQL; the default is set in backend/config.
	DBDriverSQLite   DBDriver = "sqlite"
	DBDriverPostgres DBDriver = "postgres"
)

type DBConfig struct {
	Driver       DBDriver
	Path         string
	Host         string
	Port         int
	User         string
	Password     string
	Name         string
	SSLMode      string
	MaxOpenConns int
	MaxIdleConns int
}

func (c DBConfig) SQLitePath() string {
	if strings.TrimSpace(c.Path) != "" {
		return c.Path
	}
	return "./data/upstream-ops.db"
}

func (c DBConfig) PostgresDSN() string {
	sslMode := strings.TrimSpace(c.SSLMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	return (&url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.User, c.Password),
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:   "/" + c.Name,
		RawQuery: url.Values{
			"sslmode":                             {sslMode},
			"connect_timeout":                     {"5"},
			"statement_timeout":                   {"30000"},
			"idle_in_transaction_session_timeout": {"30000"},
		}.Encode(),
	}).String()
}

// newGormLogger 关掉 GORM 默认 logger 对 ErrRecordNotFound 的告警噪音。
//
// 业务代码（如 Rates.Upsert）显式处理了"找不到就插入"，这种情况下 GORM 默认仍会
// 把 record not found 当 Warn 打出来，造成日志看起来满是错误其实没问题。
// IgnoreRecordNotFoundError = true 可以静默这类预期内的"未找到"。
func newGormLogger() logger.Interface {
	return logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		},
	)
}

func Open(cfg DBConfig) (*gorm.DB, error) {
	driver := DBDriver(strings.ToLower(string(cfg.Driver)))
	if driver == "" {
		driver = DBDriverPostgres
	}

	var dialector gorm.Dialector
	switch driver {
	case DBDriverSQLite:
		path := cfg.SQLitePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite dir: %w", err)
		}
		dialector = sqliteDriver.Open(path)
	case DBDriverPostgres:
		dialector = postgresDriver.Open(cfg.PostgresDSN())
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.Driver)
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: newGormLogger(),
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}

	switch driver {
	case DBDriverSQLite:
		for _, pragma := range []string{
			"PRAGMA journal_mode=WAL",
			"PRAGMA busy_timeout=5000",
			"PRAGMA synchronous=NORMAL",
			"PRAGMA cache_size=-16000",
			"PRAGMA temp_store=MEMORY",
			"PRAGMA foreign_keys=ON",
			"PRAGMA wal_autocheckpoint=1000",
			"PRAGMA auto_vacuum=INCREMENTAL",
		} {
			if err := db.Exec(pragma).Error; err != nil {
				return nil, fmt.Errorf("set sqlite pragma (%s): %w", pragma, err)
			}
		}
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	default:
		maxOpen := cfg.MaxOpenConns
		if maxOpen <= 0 {
			maxOpen = 20
		}
		maxIdle := cfg.MaxIdleConns
		if maxIdle <= 0 {
			maxIdle = 5
		}
		sqlDB.SetMaxOpenConns(maxOpen)
		sqlDB.SetMaxIdleConns(maxIdle)
		sqlDB.SetConnMaxLifetime(15 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}

	return db, nil
}

// AutoMigrate 启动时自动同步表结构。
func AutoMigrate(db *gorm.DB) error {
	if err := dropDeletedAtColumns(db); err != nil {
		return err
	}
	if err := db.AutoMigrate(
		&Channel{},
		&OwnedSite{},
		&UpstreamModel{},
		&UpstreamModelChange{},
		&OwnedPoolAccountCost{},
		&ProxyPool{},
		&ProxyOutlet{},
		&AuthSession{},
		&CaptchaConfig{},
		&CaptchaBalanceSnapshot{},
		&RateSnapshot{},
		&RateChangeLog{},
		&UpstreamAnnouncement{},
		&BalanceSnapshot{},
		&ChannelReconciliationSnapshot{},
		&CostSnapshot{},
		&ChannelCostDaily{},
		&ChannelUsageCapture{},
		&ChannelUsageRecord{},
		&ChannelRechargeTotal{},
		&ChannelRechargeSnapshot{},
		&OHLaoAdaptiveAccountCostDaily{},
		&NotificationChannel{},
		&NotificationLog{},
		&NotificationCooldown{},
		&MonitorLog{},
		&OHLaoRateMonitorCache{},
		&OHLaoRateGuardStatus{},
		&OHLaoRateGuardGroupPause{},
		&OHLaoRateGuardEmergencyGroup{},
		&OHLaoRateGuardAccountExemption{},
		&OHLaoAutoPricingPolicyRecord{},
		&OHLaoAutoPricingGroupState{},
		&OHLaoAutoPricingEvent{},
		&OHLaoBusinessAttribution{},
		&OHLaoBusinessExternalCost{},
		&OHLaoChannelProfitReconciliation{},
		&OHLaoDailyAccountingClosure{},
		&OHLaoDailyAccountingRawSnapshot{},
		&AdaptiveDispatchState{},
		&AdaptiveDispatchRun{},
		&AdaptiveDispatchEvent{},
		&AIAdvisorConfig{},
		&AIAdvisorRun{},
		&SecurityEvent{},
		&SecurityPolicyRecord{},
		&OHLaoAutopilotPolicyRecord{},
		&OHLaoGroupSupplyContract{},
		&OHLaoSupplyEntry{},
		&NewAPISupplyContract{},
		&NewAPIAutopilotAction{},
		&OHLaoUpstreamKeySnapshot{},
		&OHLaoUpstreamGroupSnapshot{},
		&OHLaoAutopilotAction{},
		&OHLaoChannelGroupSyncPolicy{},
		&AdminTOTPState{},
		&OperationAuditLog{},
	); err != nil {
		return err
	}
	// Replace the pre-instance global uniqueness constraint only after the
	// composite index has been created successfully.
	if db.Migrator().HasIndex(&Channel{}, "idx_channels_name") {
		if err := db.Migrator().DropIndex(&Channel{}, "idx_channels_name"); err != nil {
			return err
		}
	}
	// Legacy PR/dev builds created a unique index on (channel_id, group_id) which
	// breaks upstreams returning group_id=0 for multiple named groups. Drop it once
	// during startup migration rather than executing DDL inside runtime transactions.
	if db.Migrator().HasIndex(&OHLaoUpstreamGroupSnapshot{}, "idx_ohlao_upstream_group_ch_gid") {
		if err := db.Migrator().DropIndex(&OHLaoUpstreamGroupSnapshot{}, "idx_ohlao_upstream_group_ch_gid"); err != nil {
			return err
		}
	}
	if err := db.Model(&Channel{}).Where("discount_rate IS NULL OR discount_rate <= 0").Update("discount_rate", 1).Error; err != nil {
		return err
	}
	return dropEmptyRetiredTable(db, "ohlao_channel_manual_costs")
}

func dropEmptyRetiredTable(db *gorm.DB, tableName string) error {
	if !db.Migrator().HasTable(tableName) {
		return nil
	}
	var cnt int64
	if err := db.Table(tableName).Count(&cnt).Error; err != nil {
		return nil
	}
	if cnt == 0 {
		_ = db.Migrator().DropTable(tableName)
	}
	return nil
}

// BatchDeleteByID deletes matching rows in bounded chunks (default 2000) to avoid
// holding long SQLite/Postgres locks or inflating WAL during daily retention runs.
func BatchDeleteByID(db *gorm.DB, model any, where string, args ...any) (int64, error) {
	return BatchDeleteByColumn[uint](db, model, "id", where, args...)
}

// BatchDeleteByColumn deletes matching rows in bounded chunks keyed by an explicit
// single-column primary key (such as "id" or "cache_key").
func BatchDeleteByColumn[K comparable](db *gorm.DB, model any, pkCol string, where string, args ...any) (int64, error) {
	if db == nil {
		return 0, nil
	}
	for i := 0; i < len(pkCol); i++ {
		ch := pkCol[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return 0, fmt.Errorf("invalid batch delete column %q", pkCol)
		}
	}
	if pkCol == "" {
		return 0, fmt.Errorf("empty batch delete column")
	}
	const batchSize = 2000
	var total int64
	orderExpr := pkCol + " asc"
	inExpr := pkCol + " IN ?"
	for {
		var keys []K
		q := db.Model(model).Where(where, args...).Order(orderExpr).Limit(batchSize)
		if err := q.Pluck(pkCol, &keys).Error; err != nil {
			return total, err
		}
		if len(keys) == 0 {
			return total, nil
		}
		res := db.Where(inExpr, keys).Delete(model)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(keys) < batchSize {
			return total, nil
		}
	}
}

// RunRetentionMaintenance prunes unbounded operational tables (terminal autopilot actions,
// auto-pricing events, stale rate monitor cache rows, daily account cost history, removed
// key snapshots, and expired model plaza change logs) in batches and runs SQLite maintenance.
func RunRetentionMaintenance(ctx context.Context, db *gorm.DB, now time.Time) (map[string]int64, error) {
	deleted := map[string]int64{}
	if db == nil {
		return deleted, nil
	}
	gdb := db.WithContext(ctx)

	type cleanupTask struct {
		name     string
		model    any
		stringPK string
		where    string
		args     []any
	}
	tasks := []cleanupTask{
		{
			name:  "ohlao_autopilot_actions",
			model: &OHLaoAutopilotAction{},
			where: "status IN ? AND updated_at < ?",
			args:  []any{[]string{"resolved", "expired", "dismissed", "rolled_back"}, now.AddDate(0, 0, -30)},
		},
		{
			name:  "ohlao_auto_pricing_events",
			model: &OHLaoAutoPricingEvent{},
			where: "created_at < ?",
			args:  []any{now.AddDate(0, 0, -90)},
		},
		{
			name:     "ohlao_rate_monitor_caches",
			model:    &OHLaoRateMonitorCache{},
			stringPK: "cache_key",
			where:    "updated_at < ?",
			args:     []any{now.AddDate(0, 0, -7)},
		},
		{
			name:  "ohlao_adaptive_account_cost_daily",
			model: &OHLaoAdaptiveAccountCostDaily{},
			where: "cost_date < ?",
			args:  []any{now.AddDate(0, 0, -90).Format("2006-01-02")},
		},
		{
			name:  "ohlao_upstream_key_snapshots_removed",
			model: &OHLaoUpstreamKeySnapshot{},
			where: "upstream_status = ? AND updated_at < ?",
			args:  []any{-1, now.AddDate(0, 0, -30)},
		},
		{
			name:  "upstream_model_changes",
			model: &UpstreamModelChange{},
			where: "detected_at < ?",
			args:  []any{now.Add(-modelChangeLogRetention)},
		},
	}

	var firstErr error
	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		if !gdb.Migrator().HasTable(task.model) {
			continue
		}
		var (
			n   int64
			err error
		)
		if task.stringPK != "" {
			n, err = BatchDeleteByColumn[string](gdb, task.model, task.stringPK, task.where, task.args...)
		} else {
			n, err = BatchDeleteByID(gdb, task.model, task.where, task.args...)
		}
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", task.name, err)
			}
			continue
		}
		if n > 0 {
			deleted[task.name] = n
		}
	}

	if gdb.Dialector.Name() == "sqlite" && ctx.Err() == nil {
		_ = gdb.Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error
		_ = gdb.Exec("PRAGMA incremental_vacuum(200)").Error
		_ = gdb.Exec("PRAGMA optimize").Error
	}
	return deleted, firstErr
}

func dropDeletedAtColumns(db *gorm.DB) error {
	targets := []struct {
		table string
		model any
	}{
		{table: "channels", model: &Channel{}},
		{table: "captcha_configs", model: &CaptchaConfig{}},
		{table: "notification_channels", model: &NotificationChannel{}},
	}

	for _, target := range targets {
		if !db.Migrator().HasTable(target.model) {
			continue
		}
		hasColumn, err := tableHasColumn(db, target.table, "deleted_at")
		if err != nil {
			return fmt.Errorf("inspect %s.deleted_at: %w", target.table, err)
		}
		if !hasColumn {
			continue
		}
		if err := db.Exec("DELETE FROM " + target.table + " WHERE deleted_at IS NOT NULL").Error; err != nil {
			return fmt.Errorf("delete soft-deleted rows from %s: %w", target.table, err)
		}
		if db.Migrator().HasIndex(target.model, "idx_"+target.table+"_deleted_at") {
			if err := db.Migrator().DropIndex(target.model, "idx_"+target.table+"_deleted_at"); err != nil {
				return fmt.Errorf("drop %s deleted_at index: %w", target.table, err)
			}
		}
		if err := db.Migrator().DropColumn(target.model, "deleted_at"); err != nil {
			return fmt.Errorf("drop %s.deleted_at: %w", target.table, err)
		}
		hasColumn, err = tableHasColumn(db, target.table, "deleted_at")
		if err != nil {
			return fmt.Errorf("inspect %s.deleted_at after drop: %w", target.table, err)
		}
		if hasColumn && db.Dialector.Name() == "sqlite" {
			if err := db.Exec("ALTER TABLE " + target.table + " DROP COLUMN deleted_at").Error; err != nil {
				return fmt.Errorf("drop sqlite %s.deleted_at: %w", target.table, err)
			}
		}
	}
	return nil
}

func tableHasColumn(db *gorm.DB, table, column string) (bool, error) {
	columns, err := db.Migrator().ColumnTypes(table)
	if err != nil {
		return false, err
	}
	for _, c := range columns {
		if strings.EqualFold(c.Name(), column) {
			return true, nil
		}
	}
	return false, nil
}
