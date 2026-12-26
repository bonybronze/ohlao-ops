package api

import (
	"database/sql"

	"github.com/bejix/upstream-ops/backend/newapiadmin"
)

const newAPIMinimalMySQLReadOnlyGrantSQL = newapiadmin.MinimalMySQLReadOnlyGrantSQL

func registerNewAPIDBDialect(db *sql.DB, driver string) {
	newapiadmin.RegisterDialect(db, driver)
}

func unregisterNewAPIDBDialect(db *sql.DB) {
	newapiadmin.UnregisterDialect(db)
}

func newAPIDBIsMySQL(db *sql.DB) bool {
	return newapiadmin.IsMySQL(db)
}

func newAPIQuoteIdent(db *sql.DB, ident string) string {
	return newapiadmin.QuoteIdent(db, ident)
}

func newAPIPlaceholder(db *sql.DB, pos int) string {
	return newapiadmin.Placeholder(db, pos)
}

func newAPIDayKeyExpr(db *sql.DB, column string) string {
	return newapiadmin.DayKeyExpr(db, column)
}

func isLikelyMySQLDSN(raw string) bool {
	return newapiadmin.IsLikelyMySQLDSN(raw)
}

func isLikelyNewAPIDatabaseDSN(raw string) bool {
	return newapiadmin.IsLikelyDatabaseDSN(raw)
}

func parseNewAPIDatabaseDSN(raw string) (string, string, bool) {
	return newapiadmin.ParseDatabaseDSN(raw)
}
