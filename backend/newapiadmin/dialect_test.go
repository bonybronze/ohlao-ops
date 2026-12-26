package newapiadmin

import (
	"database/sql"
	"strings"
	"testing"
)

func TestParseDatabaseDSNAndDialectHelpers(t *testing.T) {
	driver, dsn, ok := ParseDatabaseDSN("mysql://ops_ro:secret@db.internal/newapi?sslmode=require")
	if !ok || driver != "mysql" || !strings.Contains(dsn, "tcp(db.internal:3306)/newapi") {
		t.Fatalf("ParseDatabaseDSN mysql failed: ok=%v driver=%q dsn=%q", ok, driver, dsn)
	}
	driver, _, ok = ParseDatabaseDSN("postgres://ops_ro:secret@127.0.0.1:5432/newapi?sslmode=disable")
	if !ok || driver != "postgres" {
		t.Fatalf("ParseDatabaseDSN postgres failed: ok=%v driver=%q", ok, driver)
	}
	if _, _, ok = ParseDatabaseDSN("sqlite:///tmp/nope.db"); ok {
		t.Fatalf("expected sqlite dsn to be rejected")
	}

	fakeDB := new(sql.DB)
	RegisterDialect(fakeDB, "mysql")
	t.Cleanup(func() { UnregisterDialect(fakeDB) })
	if !IsMySQL(fakeDB) || QuoteIdent(fakeDB, "group") != "`group`" || Placeholder(fakeDB, 2) != "?" {
		t.Fatalf("mysql dialect helpers mismatch")
	}
	UnregisterDialect(fakeDB)
	if IsMySQL(fakeDB) || QuoteIdent(fakeDB, "group") != `"group"` || Placeholder(fakeDB, 2) != "$2" {
		t.Fatalf("postgres fallback dialect helpers mismatch")
	}
}
