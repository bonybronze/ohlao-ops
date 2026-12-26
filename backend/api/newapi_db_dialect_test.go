package api

import (
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/newapiadmin"
)

func TestParseNewAPIDatabaseDSNPostgresAndMySQL(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantDriver string
		wantOK     bool
		contains   []string
	}{
		{
			name:       "postgres url",
			raw:        "postgres://ops_ro:secret@127.0.0.1:5432/newapi?sslmode=disable",
			wantDriver: "postgres",
			wantOK:     true,
			contains:   []string{"postgres://ops_ro:secret@127.0.0.1:5432/newapi"},
		},
		{
			name:       "mysql url with default port and tls",
			raw:        "mysql://ops_ro:secret@db.internal/newapi?sslmode=require",
			wantDriver: "mysql",
			wantOK:     true,
			contains:   []string{"ops_ro:secret@tcp(db.internal:3306)/newapi", "parseTime=true", "tls=true"},
		},
		{
			name:       "mysql native dsn",
			raw:        "ops_ro:secret@tcp(10.0.0.5:3306)/newapi",
			wantDriver: "mysql",
			wantOK:     true,
			contains:   []string{"@tcp(10.0.0.5:3306)/newapi", "parseTime=true", "charset=utf8mb4"},
		},
		{
			name:   "unsupported scheme",
			raw:    "sqlite:///tmp/newapi.db",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			driver, dsn, ok := newapiadmin.ParseDatabaseDSN(tc.raw)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (dsn=%q)", ok, tc.wantOK, dsn)
			}
			if !tc.wantOK {
				return
			}
			if driver != tc.wantDriver {
				t.Fatalf("driver = %q, want %q", driver, tc.wantDriver)
			}
			for _, sub := range tc.contains {
				if !strings.Contains(dsn, sub) {
					t.Fatalf("normalized dsn %q missing %q", dsn, sub)
				}
			}
		})
	}
}
