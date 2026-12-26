package newapiadmin

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"
)

const defaultMaxCachedPools = 16

// DBPoolCache manages bounded, health-checked PostgreSQL/MySQL pools for owned NewAPI instances.
type DBPoolCache struct {
	mu       sync.Mutex
	pools    map[string]*sql.DB
	maxPools int
}

// NewDBPoolCache creates a new bounded pool cache.
func NewDBPoolCache() *DBPoolCache {
	return &DBPoolCache{
		pools:    make(map[string]*sql.DB),
		maxPools: defaultMaxCachedPools,
	}
}

// Open returns a cached or newly opened & pinged *sql.DB for dsn, registering its SQL dialect.
func (c *DBPoolCache) Open(ctx context.Context, dsn string) (*sql.DB, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("NewAPI instance data source is not configured")
	}
	driver, normalizedDSN, ok := ParseDatabaseDSN(dsn)
	if !ok {
		return nil, errors.New("不支持的 NewAPI 数据库连接串格式（仅支持 PostgreSQL postgres:// 或 MySQL mysql:// / user:pass@tcp(host:3306)/db）")
	}
	cacheKey := driver + "|" + normalizedDSN

	c.mu.Lock()
	if existing, ok := c.pools[cacheKey]; ok && existing != nil {
		c.mu.Unlock()
		return existing, nil
	}
	c.mu.Unlock()

	db, err := sql.Open(driver, normalizedDSN)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	RegisterDialect(db, driver)

	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.pools[cacheKey]; ok && existing != nil {
		UnregisterDialect(db)
		_ = db.Close()
		return existing, nil
	}
	if len(c.pools) >= c.maxPools {
		for k, old := range c.pools {
			UnregisterDialect(old)
			_ = old.Close()
			delete(c.pools, k)
			break
		}
	}
	c.pools[cacheKey] = db
	return db, nil
}

// CloseAll closes and unregisters all cached database pools.
func (c *DBPoolCache) CloseAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, db := range c.pools {
		if db != nil {
			UnregisterDialect(db)
			_ = db.Close()
		}
		delete(c.pools, k)
	}
}
