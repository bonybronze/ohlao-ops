package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type sub2PreflightTableSpec struct {
	Table           string
	OptionalTable   bool
	RequiredColumns []string
	OptionalColumns []string
	Features        []string
}

type sub2DBPreflightIssue struct {
	Kind     string   `json:"kind"` // missing_table | missing_column | missing_privilege
	Optional bool     `json:"optional,omitempty"`
	Table    string   `json:"table"`
	Columns  []string `json:"columns,omitempty"`
	Features []string `json:"features"`
	Message  string   `json:"message"`
}

type sub2DBPreflightReport struct {
	Connected       bool                   `json:"connected"`
	OK              bool                   `json:"ok"`
	CheckedTables   int                    `json:"checked_tables"`
	Role            string                 `json:"role,omitempty"`
	Schema          string                 `json:"schema,omitempty"`
	Issues          []sub2DBPreflightIssue `json:"issues"`
	MinimalGrantSQL string                 `json:"minimal_grant_sql,omitempty"`
	Error           string                 `json:"error,omitempty"`
}

var sub2ReadPreflightSpecs = []sub2PreflightTableSpec{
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

type sub2Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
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

// probeSub2TableColumns inspects table existence, column existence, and SELECT privileges via
// PostgreSQL system catalogs without scanning business data or invoking whole-row to_jsonb().
func probeSub2TableColumns(ctx context.Context, q sub2Queryer, table string, cols ...string) (exists map[string]bool, readable map[string]bool, tableExists bool, err error) {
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

func buildSupplyPassthroughSQL(ctx context.Context, db *sql.DB) (string, error) {
	exists, readable, tableExists, err := probeSub2TableColumns(ctx, db, "accounts", "extra")
	if err != nil {
		return "", translateSub2DBError(err)
	}
	if !tableExists {
		return "", errors.New("主站数据库缺少 accounts 表")
	}
	if exists["extra"] && !readable["extra"] {
		return "", errors.New("主站数据库只读权限不足：缺少 accounts(extra) 的 SELECT 权限，请在系统设置运行只读权限自检")
	}
	if !exists["extra"] {
		return "false", nil
	}
	return `(coalesce(a.platform,'')='openai' and coalesce(a.extra->>'openai_passthrough',a.extra->>'openai_oauth_passthrough','false')='true' and coalesce(a.extra->>'openai_passthrough_model_filter','false')<>'true')`, nil
}

func translateSub2DBError(err error) error {
	if err == nil {
		return nil
	}
	msg := translateSub2DBErrorString(err, "")
	if msg == "" {
		return err
	}
	return errors.New(msg)
}

func translateSub2DBErrorString(err error, fallback string) string {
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

func quotePGIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func inspectSub2DBPermissions(ctx context.Context, db *sql.DB) sub2DBPreflightReport {
	report := sub2DBPreflightReport{
		Issues: []sub2DBPreflightIssue{},
	}
	if db == nil {
		report.Error = "主站数据库连接不可用"
		return report
	}
	var roleName, schemaName string
	if err := db.QueryRowContext(ctx, `SELECT current_user, COALESCE(current_schema(), '')`).Scan(&roleName, &schemaName); err != nil {
		report.Error = translateSub2DBErrorString(err, "无法识别当前数据库角色")
		return report
	}
	report.Connected = true
	report.Role = roleName
	report.Schema = schemaName
	if report.Schema == "" {
		report.Schema = "public"
	}

	grantLines := make([]string, 0)
	for _, spec := range sub2ReadPreflightSpecs {
		allCols := make([]string, 0, len(spec.RequiredColumns)+len(spec.OptionalColumns))
		allCols = append(allCols, spec.RequiredColumns...)
		allCols = append(allCols, spec.OptionalColumns...)
		// Probe each table independently outside a shared transaction so a single
		// catalog/permission failure cannot trigger PostgreSQL 25P02 cascades.
		exists, readable, tableExists, probeErr := probeSub2TableColumns(ctx, db, spec.Table, allCols...)
		report.CheckedTables++
		if probeErr != nil {
			report.Issues = append(report.Issues, sub2DBPreflightIssue{
				Kind:     "missing_privilege",
				Optional: spec.OptionalTable,
				Table:    spec.Table,
				Features: spec.Features,
				Message:  fmt.Sprintf("检查 %s 权限失败：%s", spec.Table, translateSub2DBErrorString(probeErr, probeErr.Error())),
			})
			continue
		}
		if !tableExists {
			if spec.OptionalTable {
				continue
			}
			report.Issues = append(report.Issues, sub2DBPreflightIssue{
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
			report.Issues = append(report.Issues, sub2DBPreflightIssue{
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
			report.Issues = append(report.Issues, sub2DBPreflightIssue{
				Kind:     "missing_privilege",
				Optional: spec.OptionalTable,
				Table:    spec.Table,
				Columns:  deniedCols,
				Features: spec.Features,
				Message:  fmt.Sprintf("表 %s 缺少列级 SELECT 权限：%s", spec.Table, strings.Join(deniedCols, ", ")),
			})
			quotedCols := make([]string, 0, len(deniedCols))
			for _, col := range deniedCols {
				quotedCols = append(quotedCols, quotePGIdent(col))
			}
			grantLines = append(grantLines, fmt.Sprintf(
				"GRANT SELECT (%s) ON TABLE %s.%s TO %s;",
				strings.Join(quotedCols, ", "),
				quotePGIdent(report.Schema),
				quotePGIdent(spec.Table),
				quotePGIdent(report.Role),
			))
		}
	}

	report.OK = len(report.Issues) == 0
	if len(grantLines) > 0 {
		report.MinimalGrantSQL = strings.Join(grantLines, "\n")
	}
	return report
}

func ohlaoAccountingSourcePreflight(c *gin.Context, _ *Deps) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	dsn := effectiveSub2APIDSN()
	if dsn == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"data": sub2DBPreflightReport{
			Connected: false,
			OK:        false,
			Issues:    []sub2DBPreflightIssue{},
			Error:     "SUB2API_DATABASE_DSN 未配置",
		}})
		return
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"data": sub2DBPreflightReport{
			Connected: false,
			OK:        false,
			Issues:    []sub2DBPreflightIssue{},
			Error:     translateSub2DBErrorString(err, err.Error()),
		}})
		return
	}
	report := inspectSub2DBPermissions(ctx, db)
	c.JSON(http.StatusOK, gin.H{"data": report})
}
