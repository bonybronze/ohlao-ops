package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type sub2PreflightTableSpec = sub2api.PreflightTableSpec
type sub2DBPreflightIssue = sub2api.DBPreflightIssue
type sub2DBPreflightReport = sub2api.DBPreflightReport
type sub2Queryer = sub2api.Queryer

var sub2ReadPreflightSpecs = sub2api.ReadPreflightSpecs

func probeSub2TableColumns(ctx context.Context, q sub2Queryer, table string, cols ...string) (exists map[string]bool, readable map[string]bool, tableExists bool, err error) {
	return sub2api.ProbeTableColumns(ctx, q, table, cols...)
}

func buildSupplyPassthroughSQL(ctx context.Context, db *sql.DB) (string, error) {
	exists, readable, tableExists, err := sub2api.ProbeTableColumns(ctx, db, "accounts", "extra")
	if err != nil {
		return "", sub2api.TranslateDBError(err)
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
	return sub2api.TranslateDBError(err)
}

func translateSub2DBErrorString(err error, fallback string) string {
	return sub2api.TranslateDBErrorString(err, fallback)
}

func quotePGIdent(ident string) string {
	return sub2api.QuotePGIdent(ident)
}

func inspectSub2DBPermissions(ctx context.Context, db *sql.DB) sub2DBPreflightReport {
	return sub2api.InspectReadPermissions(ctx, db)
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
			Error:     sub2api.TranslateDBErrorString(err, err.Error()),
		}})
		return
	}
	report := sub2api.InspectReadPermissions(ctx, db)
	c.JSON(http.StatusOK, gin.H{"data": report})
}
