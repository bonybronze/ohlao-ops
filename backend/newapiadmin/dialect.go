// Package newapiadmin encapsulates owned NewAPI / One-API / Veloera database
// dialect handling, connection pooling, and admin session state outside HTTP handlers.
package newapiadmin

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync"

	mysqldriver "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

const MinimalMySQLReadOnlyGrantSQL = `CREATE USER 'ops_readonly'@'%' IDENTIFIED BY 'CHANGE_ME_STRONG_PASSWORD';
GRANT SELECT ON newapi.channels TO 'ops_readonly'@'%';
GRANT SELECT ON newapi.options TO 'ops_readonly'@'%';
GRANT SELECT ON newapi.logs TO 'ops_readonly'@'%';
GRANT SELECT ON newapi.users TO 'ops_readonly'@'%';
GRANT SELECT ON newapi.tokens TO 'ops_readonly'@'%';
FLUSH PRIVILEGES;`

var dbDialectMap sync.Map // map[*sql.DB]string ("postgres" | "mysql")

func RegisterDialect(db *sql.DB, driver string) {
	if db == nil {
		return
	}
	dbDialectMap.Store(db, strings.ToLower(strings.TrimSpace(driver)))
}

func UnregisterDialect(db *sql.DB) {
	if db == nil {
		return
	}
	dbDialectMap.Delete(db)
}

func IsMySQL(db *sql.DB) bool {
	if db == nil {
		return false
	}
	if v, ok := dbDialectMap.Load(db); ok {
		if s, ok := v.(string); ok {
			return s == "mysql"
		}
	}
	return false
}

func QuoteIdent(db *sql.DB, ident string) string {
	if IsMySQL(db) {
		return "`" + ident + "`"
	}
	return `"` + ident + `"`
}

func Placeholder(db *sql.DB, pos int) string {
	if IsMySQL(db) {
		return "?"
	}
	return fmt.Sprintf("$%d", pos)
}

func DayKeyExpr(db *sql.DB, column string) string {
	if IsMySQL(db) {
		// MySQL connections are opened with loc=UTC, so adding +28800s (UTC+8)
		// reliably formats Asia/Shanghai dates even when mysql.time_zone_name is empty.
		return fmt.Sprintf("DATE_FORMAT(FROM_UNIXTIME(%s + 28800), '%%Y-%%m-%%d')", column)
	}
	return fmt.Sprintf("to_char(to_timestamp(%s) at time zone 'Asia/Shanghai', 'YYYY-MM-DD')", column)
}

func IsLikelyPostgresDSN(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "postgres://") ||
		strings.HasPrefix(lower, "postgresql://") ||
		(strings.Contains(lower, "host=") && strings.Contains(lower, "dbname="))
}

func IsLikelyMySQLDSN(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "mysql://") || strings.HasPrefix(lower, "mysql2://") {
		return true
	}
	if strings.Contains(lower, "@tcp(") || strings.Contains(lower, "@unix(") {
		return true
	}
	return false
}

func IsLikelyDatabaseDSN(raw string) bool {
	return IsLikelyPostgresDSN(raw) || IsLikelyMySQLDSN(raw)
}

// ParseDatabaseDSN converts supported PostgreSQL or MySQL connection strings
// into (sqlDriverName, normalizedDSN, ok).
func ParseDatabaseDSN(raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	if IsLikelyPostgresDSN(trimmed) {
		return "postgres", trimmed, true
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "mysql://") || strings.HasPrefix(lower, "mysql2://") {
		normalizedURL := trimmed
		if strings.HasPrefix(lower, "mysql2://") {
			normalizedURL = "mysql://" + trimmed[len("mysql2://"):]
		}
		u, err := url.Parse(normalizedURL)
		if err != nil || u.Host == "" {
			return "", "", false
		}
		host := u.Host
		if !strings.Contains(host, ":") {
			host += ":3306"
		}
		dbName := strings.TrimPrefix(u.Path, "/")
		if dbName == "" {
			return "", "", false
		}
		cfg := mysqldriver.NewConfig()
		cfg.Net = "tcp"
		cfg.Addr = host
		cfg.DBName = dbName
		if u.User != nil {
			cfg.User = u.User.Username()
			cfg.Passwd, _ = u.User.Password()
		}
		cfg.ParseTime = true
		cfg.Params = map[string]string{"charset": "utf8mb4"}
		for k, vals := range u.Query() {
			if len(vals) == 0 {
				continue
			}
			v := strings.TrimSpace(vals[0])
			switch strings.ToLower(k) {
			case "tls", "sslmode", "ssl-mode":
				if strings.EqualFold(v, "require") || strings.EqualFold(v, "true") || strings.EqualFold(v, "verify-ca") || strings.EqualFold(v, "verify-full") {
					cfg.TLSConfig = "true"
				} else if strings.EqualFold(v, "skip-verify") || strings.EqualFold(v, "preferred") {
					cfg.TLSConfig = "skip-verify"
				}
			case "charset":
				if v != "" {
					cfg.Params["charset"] = v
				}
			}
		}
		return "mysql", cfg.FormatDSN(), true
	}
	if strings.Contains(lower, "@tcp(") || strings.Contains(lower, "@unix(") {
		cfg, err := mysqldriver.ParseDSN(trimmed)
		if err != nil {
			return "", "", false
		}
		cfg.ParseTime = true
		if cfg.Params == nil {
			cfg.Params = map[string]string{}
		}
		if _, ok := cfg.Params["charset"]; !ok {
			cfg.Params["charset"] = "utf8mb4"
		}
		return "mysql", cfg.FormatDSN(), true
	}
	return "", "", false
}
