// Package sub2api encapsulates database access and administrative writes against
// the upstream Sub2API PostgreSQL database and Admin HTTP API.
package sub2api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "github.com/lib/pq"
)

// DBPool caches a health-checked *sql.DB keyed by DSN for Sub2API access.
type DBPool struct {
	mu      sync.Mutex
	dsn     string
	db      *sql.DB
	onClose func(*sql.DB)
}

// NewDBPool creates a Sub2API DB pool manager. onClose, if set, is invoked
// whenever an underlying *sql.DB is replaced or closed.
func NewDBPool(onClose func(*sql.DB)) *DBPool {
	return &DBPool{onClose: onClose}
}

const (
	// Keep pool sizes bounded so Sub2API remains strictly read-light while
	// supporting bounded concurrent runtime loaders without pool starvation.
	sub2APIMaxOpenConns = 10
	sub2APIMaxIdleConns = 4
)

// Open returns a cached *sql.DB for dsn, opening and pinging it if needed.
func (p *DBPool) Open(ctx context.Context, dsn string) (*sql.DB, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return nil, errors.New("SUB2API_DATABASE_DSN is not configured")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.db != nil && p.dsn == trimmed {
		return p.db, nil
	}
	if p.db != nil {
		ClearTableCache(p.db)
		if p.onClose != nil {
			p.onClose(p.db)
		}
		_ = p.db.Close()
		p.db = nil
		p.dsn = ""
	}

	db, err := sql.Open("postgres", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open sub2api db: %w", err)
	}
	db.SetMaxOpenConns(sub2APIMaxOpenConns)
	db.SetMaxIdleConns(sub2APIMaxIdleConns)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect sub2api db: %w", err)
	}
	p.dsn = trimmed
	p.db = db
	return db, nil
}

// Close closes the cached *sql.DB if open.
func (p *DBPool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.db != nil {
		ClearTableCache(p.db)
		if p.onClose != nil {
			p.onClose(p.db)
		}
		_ = p.db.Close()
		p.db = nil
		p.dsn = ""
	}
}

// DBProbeResult summarizes a one-shot Sub2API PostgreSQL connectivity and
// required-table readiness probe.
type DBProbeResult struct {
	OK            bool
	Error         string
	TablesOK      bool
	MissingTables []string
}

// ProbeDatabase opens an ephemeral PostgreSQL connection against dsn, pings it,
// verifies that every table in requiredTables exists under public schema, and
// closes the connection before returning.
func ProbeDatabase(ctx context.Context, dsn string, requiredTables []string) DBProbeResult {
	db, err := sql.Open("postgres", strings.TrimSpace(dsn))
	if err != nil {
		return DBProbeResult{Error: err.Error()}
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return DBProbeResult{Error: err.Error()}
	}
	missing := make([]string, 0)
	for _, tbl := range requiredTables {
		var exists bool
		if qErr := db.QueryRowContext(
			ctx,
			`select to_regclass($1) is not null`,
			"public."+tbl,
		).Scan(&exists); qErr != nil || !exists {
			missing = append(missing, tbl)
		}
	}
	return DBProbeResult{
		OK:            true,
		TablesOK:      len(missing) == 0,
		MissingTables: missing,
	}
}
