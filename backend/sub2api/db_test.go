package sub2api

import (
	"context"
	"database/sql"
	"testing"
)

func TestDBPoolConfigConstantsAndOpenValidation(t *testing.T) {
	if sub2APIMaxOpenConns != 10 {
		t.Fatalf("sub2APIMaxOpenConns = %d, want 10", sub2APIMaxOpenConns)
	}
	if sub2APIMaxIdleConns != 4 {
		t.Fatalf("sub2APIMaxIdleConns = %d, want 4", sub2APIMaxIdleConns)
	}

	var closed []*sql.DB
	pool := NewDBPool(func(db *sql.DB) {
		closed = append(closed, db)
	})
	defer pool.Close()

	if _, err := pool.Open(context.Background(), "   "); err == nil {
		t.Fatalf("expected error for blank DSN")
	}
	if len(closed) != 0 {
		t.Fatalf("unexpected onClose calls: %d", len(closed))
	}
}
