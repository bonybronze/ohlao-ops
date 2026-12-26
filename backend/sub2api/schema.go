package sub2api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
)

// Queryer abstracts *sql.DB / *sql.Conn / *sql.Tx for Sub2API catalog probes.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type PreflightTableSpec struct {
	Table           string
	OptionalTable   bool
	RequiredColumns []string
	OptionalColumns []string
	Features        []string
}

type DBPreflightIssue struct {
	Kind     string   `json:"kind"` // missing_table | missing_column | missing_privilege
	Optional bool     `json:"optional,omitempty"`
	Table    string   `json:"table"`
	Columns  []string `json:"columns,omitempty"`
	Features []string `json:"features"`
	Message  string   `json:"message"`
}

type DBPreflightReport struct {
	Connected       bool               `json:"connected"`
	OK              bool               `json:"ok"`
	CheckedTables   int                `json:"checked_tables"`
	Role            string             `json:"role,omitempty"`
	Schema          string             `json:"schema,omitempty"`
	Issues          []DBPreflightIssue `json:"issues"`
	MinimalGrantSQL string             `json:"minimal_grant_sql,omitempty"`
	Error           string             `json:"error,omitempty"`
}

var ReadPreflightSpecs = []PreflightTableSpec{
	{
		Table: "usage_logs",
		RequiredColumns: []string{
			"account_id", "created_at", "first_token_ms", "stream",
			"group_id", "requested_model", "model", "user_id",
			"subscription_id", "billing_type", "total_cost", "actual_cost",
		},
		OptionalColumns: []string{
			"id", "channel_id", "duration_ms", "account_stats_cost", "account_rate_multiplier",
			"upstream_model", "upstream_request_id", "upstream_model_mismatch",
			"billing_mode", "input_tokens", "output_tokens", "cache_read_tokens",
			"cache_creation_tokens", "cache_creation_5m_tokens", "cache_creation_1h_tokens",
			"image_count", "video_count", "long_context_billing_applied", "service_tier",
		},
		Features: []string{"经营核算", "客户样本毛利", "近 24h 首字与成功率统计"},
	},
	{
		Table: "groups",
		RequiredColumns: []string{
			"id", "name", "description", "platform", "rate_multiplier",
			"sort_order", "status", "is_exclusive", "subscription_type", "deleted_at",
		},
		OptionalColumns: []string{"model_allowlist"},
		Features:        []string{"分组体检矩阵", "动态调度", "货源准入"},
	},
	{
		Table: "accounts",
		RequiredColumns: []string{
			"id", "name", "type", "platform", "status", "schedulable",
			"priority", "concurrency", "rate_multiplier", "proxy_id",
			"credentials", "deleted_at", "temp_unschedulable_until",
			"rate_limit_reset_at", "overload_until",
		},
		OptionalColumns: []string{"extra", "error_message"},
		Features:        []string{"号池关联", "全网密钥池", "货源预览"},
	},
	{
		Table:           "account_groups",
		RequiredColumns: []string{"account_id", "group_id", "priority"},
		Features:        []string{"账号分组绑定", "分组体检矩阵"},
	},
	{
		Table:           "users",
		RequiredColumns: []string{"id", "email", "role", "status", "restrict_public_groups", "deleted_at"},
		Features:        []string{"内部号过滤", "专属倍率准入核验"},
	},
	{
		Table:           "user_group_rate_multipliers",
		RequiredColumns: []string{"user_id", "group_id", "rate_multiplier"},
		OptionalColumns: []string{"expires_at"},
		Features:        []string{"客户专属倍率", "保守毛利准入"},
	},
	{
		Table:           "user_allowed_groups",
		RequiredColumns: []string{"user_id", "group_id"},
		Features:        []string{"私密与受限分组可见性核验"},
	},
	{
		Table:           "ops_error_logs",
		OptionalTable:   true,
		RequiredColumns: []string{"account_id", "status_code", "created_at"},
		OptionalColumns: []string{
			"id", "group_id", "platform", "model", "requested_model", "upstream_model",
			"error_type", "error_owner", "error_source", "severity", "upstream_status_code",
			"error_message", "upstream_error_message", "upstream_error_detail", "error_body",
		},
		Features: []string{"近 24h 失败率统计"},
	},
}

func isNonPostgresCatalogError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such table: pg_catalog") ||
		strings.Contains(msg, "no such function") ||
		strings.Contains(msg, "near \"from\"") ||
		strings.Contains(msg, "syntax error")
}

// ProbeTableColumns inspects table existence, column existence, and SELECT privileges
// via PostgreSQL system catalogs without scanning business rows.
func ProbeTableColumns(ctx context.Context, q Queryer, table string, cols ...string) (exists map[string]bool, readable map[string]bool, tableExists bool, err error) {
	exists = make(map[string]bool, len(cols))
	readable = make(map[string]bool, len(cols))
	if q == nil {
		return exists, readable, false, errors.New("主站数据库连接不可用")
	}
	rows, err := q.QueryContext(ctx, `
		SELECT
			c.oid IS NOT NULL AS table_exists,
			COALESCE(a.attname, '') AS col_name,
			CASE WHEN a.attnum IS NOT NULL THEN pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT') ELSE false END AS can_select
		FROM (
			SELECT (
				SELECT cls.oid
				FROM pg_catalog.pg_class cls
				JOIN pg_catalog.pg_namespace ns ON ns.oid = cls.relnamespace
				WHERE ns.nspname = current_schema()
				  AND cls.relname = $1
				LIMIT 1
			) AS oid
		) c
		LEFT JOIN pg_catalog.pg_attribute a
			ON a.attrelid = c.oid
			AND a.attnum > 0
			AND NOT a.attisdropped
			AND a.attname = ANY($2::text[])
	`, table, pq.Array(cols))
	if err != nil {
		if isNonPostgresCatalogError(err) {
			for _, c := range cols {
				exists[c] = true
				readable[c] = true
			}
			return exists, readable, true, nil
		}
		return exists, readable, false, err
	}
	defer rows.Close()

	for rows.Next() {
		var tExists bool
		var colName string
		var canSelect bool
		if scanErr := rows.Scan(&tExists, &colName, &canSelect); scanErr != nil {
			return exists, readable, false, scanErr
		}
		if tExists {
			tableExists = true
		}
		if colName != "" {
			exists[colName] = true
			readable[colName] = canSelect
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return exists, readable, false, rowsErr
	}
	return exists, readable, tableExists, nil
}

// TranslateDBError converts PostgreSQL permission/schema errors into actionable user messages.
func TranslateDBError(err error) error {
	if err == nil {
		return nil
	}
	msg := TranslateDBErrorString(err, "")
	if msg == "" {
		return err
	}
	return errors.New(msg)
}

func TranslateDBErrorString(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		switch string(pqErr.Code) {
		case "42501":
			detail := strings.TrimSpace(pqErr.Message)
			if detail == "" {
				detail = "permission denied"
			}
			return fmt.Sprintf("主站数据库只读权限不足（%s），请前往「系统设置 → 上游请求 → 账务数据源状态」运行只读权限自检补齐最小列级授权", detail)
		case "42P01":
			return fmt.Sprintf("主站数据库缺少依赖表（%s），请检查 Sub2API 版本与表结构", strings.TrimSpace(pqErr.Message))
		case "42703":
			return fmt.Sprintf("主站数据库缺少依赖列（%s），请检查 Sub2API 版本与列结构", strings.TrimSpace(pqErr.Message))
		}
	}
	raw := strings.TrimSpace(err.Error())
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "permission denied") {
		return fmt.Sprintf("主站数据库只读权限不足（%s），请前往「系统设置 → 上游请求 → 账务数据源状态」运行只读权限自检补齐最小列级授权", raw)
	}
	if fallback != "" {
		return fallback
	}
	return raw
}

func QuotePGIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// InspectReadPermissions runs the full column-level read preflight across Sub2API tables.
func InspectReadPermissions(ctx context.Context, db *sql.DB) DBPreflightReport {
	report := DBPreflightReport{
		Issues: []DBPreflightIssue{},
	}
	if db == nil {
		report.Error = "主站数据库连接不可用"
		return report
	}
	var roleName, schemaName string
	if err := db.QueryRowContext(ctx, `SELECT current_user, COALESCE(current_schema(), '')`).Scan(&roleName, &schemaName); err != nil {
		report.Error = TranslateDBErrorString(err, "无法识别当前数据库角色")
		return report
	}
	report.Connected = true
	report.Role = roleName
	report.Schema = schemaName
	if report.Schema == "" {
		report.Schema = "public"
	}

	grantLines := make([]string, 0)
	for _, spec := range ReadPreflightSpecs {
		allCols := make([]string, 0, len(spec.RequiredColumns)+len(spec.OptionalColumns))
		allCols = append(allCols, spec.RequiredColumns...)
		allCols = append(allCols, spec.OptionalColumns...)
		exists, readable, tableExists, probeErr := ProbeTableColumns(ctx, db, spec.Table, allCols...)
		report.CheckedTables++
		if probeErr != nil {
			report.Issues = append(report.Issues, DBPreflightIssue{
				Kind:     "missing_privilege",
				Optional: spec.OptionalTable,
				Table:    spec.Table,
				Features: spec.Features,
				Message:  fmt.Sprintf("检查 %s 权限失败：%s", spec.Table, TranslateDBErrorString(probeErr, probeErr.Error())),
			})
			continue
		}
		if !tableExists {
			if spec.OptionalTable {
				continue
			}
			report.Issues = append(report.Issues, DBPreflightIssue{
				Kind:     "missing_table",
				Table:    spec.Table,
				Features: spec.Features,
				Message:  fmt.Sprintf("缺少必需表 %s.%s", report.Schema, spec.Table),
			})
			continue
		}

		missingCols := make([]string, 0)
		deniedCols := make([]string, 0)
		for _, col := range spec.RequiredColumns {
			if !exists[col] {
				missingCols = append(missingCols, col)
			} else if !readable[col] {
				deniedCols = append(deniedCols, col)
			}
		}
		for _, col := range spec.OptionalColumns {
			if exists[col] && !readable[col] && !slices.Contains(deniedCols, col) {
				deniedCols = append(deniedCols, col)
			}
		}
		if len(missingCols) > 0 {
			sort.Strings(missingCols)
			report.Issues = append(report.Issues, DBPreflightIssue{
				Kind:     "missing_column",
				Optional: spec.OptionalTable,
				Table:    spec.Table,
				Columns:  missingCols,
				Features: spec.Features,
				Message:  fmt.Sprintf("表 %s 缺少必需列：%s", spec.Table, strings.Join(missingCols, ", ")),
			})
		}
		if len(deniedCols) > 0 {
			sort.Strings(deniedCols)
			report.Issues = append(report.Issues, DBPreflightIssue{
				Kind:     "missing_privilege",
				Optional: spec.OptionalTable,
				Table:    spec.Table,
				Columns:  deniedCols,
				Features: spec.Features,
				Message:  fmt.Sprintf("表 %s 缺少列级 SELECT 权限：%s", spec.Table, strings.Join(deniedCols, ", ")),
			})
			quotedCols := make([]string, 0, len(deniedCols))
			for _, col := range deniedCols {
				quotedCols = append(quotedCols, QuotePGIdent(col))
			}
			grantLines = append(grantLines, fmt.Sprintf(
				"GRANT SELECT (%s) ON TABLE %s.%s TO %s;",
				strings.Join(quotedCols, ", "),
				QuotePGIdent(report.Schema),
				QuotePGIdent(spec.Table),
				QuotePGIdent(report.Role),
			))
		}
	}

	report.OK = len(report.Issues) == 0
	if len(grantLines) > 0 {
		report.MinimalGrantSQL = strings.Join(grantLines, "\n")
	}
	return report
}

const tableCacheTTL = 5 * time.Minute

type tableCacheEntry struct {
	expiresAt time.Time
	tables    map[string]bool
}

var (
	tableCacheMu sync.Mutex
	tableCache   = map[*sql.DB]tableCacheEntry{}
)

// ClearTableCache drops cached Sub2API table existence entries for db
// (or all cached DB pools when db is nil).
func ClearTableCache(db *sql.DB) {
	tableCacheMu.Lock()
	defer tableCacheMu.Unlock()
	if db == nil {
		clear(tableCache)
		return
	}
	delete(tableCache, db)
}

// ResolveTables batch-checks whether each table in names exists in public schema,
// caching results per *sql.DB pool for 5 minutes.
func ResolveTables(ctx context.Context, db *sql.DB, names []string) map[string]bool {
	now := time.Now()
	tableCacheMu.Lock()
	if entry, ok := tableCache[db]; ok && now.Before(entry.expiresAt) {
		allPresent := true
		out := make(map[string]bool, len(names))
		for _, name := range names {
			val, exists := entry.tables[name]
			if !exists {
				allPresent = false
				break
			}
			out[name] = val
		}
		if allPresent {
			tableCacheMu.Unlock()
			return out
		}
	}
	tableCacheMu.Unlock()

	has, ok := batchQueryTables(ctx, db, names)
	if !ok {
		has = make(map[string]bool, len(names))
		for _, tbl := range names {
			has[tbl] = TableExists(ctx, db, tbl)
		}
	}

	copied := make(map[string]bool, len(has))
	for k, v := range has {
		copied[k] = v
	}
	tableCacheMu.Lock()
	for cachedDB, entry := range tableCache {
		if !now.Before(entry.expiresAt) {
			delete(tableCache, cachedDB)
		}
	}
	tableCache[db] = tableCacheEntry{
		expiresAt: now.Add(tableCacheTTL),
		tables:    copied,
	}
	tableCacheMu.Unlock()
	return has
}

// TableColumns checks which column names exist in public.<table> via information_schema.
func TableColumns(ctx context.Context, db *sql.DB, table string, cols []string) map[string]bool {
	out := map[string]bool{}
	if db == nil || table == "" || len(cols) == 0 {
		return out
	}
	placeholders := make([]string, len(cols))
	args := make([]any, 0, len(cols)+1)
	args = append(args, table)
	for i, col := range cols {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, col)
	}
	qCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	query := "SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name IN (" + strings.Join(placeholders, ", ") + ")"
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var col string
		if rows.Scan(&col) == nil {
			out[col] = true
		}
	}
	return out
}

func batchQueryTables(ctx context.Context, db *sql.DB, names []string) (map[string]bool, bool) {
	if db == nil || len(names) == 0 {
		return nil, false
	}
	placeholders := make([]string, len(names))
	args := make([]any, len(names))
	for i, name := range names {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = name
	}
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	query := "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN (" + strings.Join(placeholders, ", ") + ")"
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = false
	}
	for rows.Next() {
		var tbl string
		if err := rows.Scan(&tbl); err == nil {
			out[tbl] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}
	return out, true
}

// TableExists checks whether public.<table> exists via to_regclass.
func TableExists(ctx context.Context, db *sql.DB, table string) bool {
	var exists bool
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := db.QueryRowContext(qCtx, "SELECT to_regclass('public.' || $1) IS NOT NULL", table).Scan(&exists); err != nil {
		return false
	}
	return exists
}
