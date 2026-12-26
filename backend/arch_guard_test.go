package backend_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "github.com/bejix/upstream-ops/"

// TestBackendArchitectureBoundaries enforces layered package boundaries and
// ratcheted coupling ceilings across the Go backend. Ceilings may only be
// lowered as later refactoring phases complete; new violations fail CI.
func TestBackendArchitectureBoundaries(t *testing.T) {
	fset := token.NewFileSet()

	type pkgMetrics struct {
		sqlFiles   int
		gormFiles  int
		pqFiles    int
		mysqlFiles int
		envCalls   []string
	}
	apiMetrics := &pkgMetrics{}
	sub2Metrics := &pkgMetrics{}

	forbiddenStorageImports := map[string]bool{
		modulePrefix + "backend/api":           true,
		modulePrefix + "backend/appserver":     true,
		modulePrefix + "backend/scheduler":     true,
		modulePrefix + "backend/jobs":          true,
		modulePrefix + "backend/dispatch":      true,
		modulePrefix + "backend/security":      true,
		modulePrefix + "backend/monitor":       true,
		modulePrefix + "backend/channel":       true,
		modulePrefix + "backend/notify":        true,
		modulePrefix + "backend/sub2api":       true,
		modulePrefix + "backend/connector":     true,
		"github.com/gin-gonic/gin":             true,
	}

	domainPackagesNoGinOrAPI := map[string]bool{
		"storage":      true,
		"dispatch":     true,
		"security":     true,
		"scheduler":    true,
		"monitor":      true,
		"channel":      true,
		"notify":       true,
		"sub2api":      true,
		"newapiadmin":  true,
		"controlplane": true,
		"modelcatalog": true,
		"connector":    true,
		"jobs":         true,
		"cpuguard":     true,
		"captcha":      true,
		"outbound":     true,
		"crypto":       true,
		"progress":     true,
	}

	pureDomainNoDB := map[string]bool{
		"modelcatalog": true,
	}

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		parts := strings.Split(rel, "/")
		topPkg := parts[0]

		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", rel, parseErr)
		}

		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)

			// 1. Storage must remain a pure persistence layer (no domain/transport imports).
			if topPkg == "storage" && forbiddenStorageImports[impPath] {
				t.Errorf("[storage-purity] %s must not import %s", rel, impPath)
			}

			// 2. Domain/gateway/infra packages must never import backend/api or Gin.
			if domainPackagesNoGinOrAPI[topPkg] || topPkg == "app" {
				if impPath == modulePrefix+"backend/api" || impPath == "github.com/gin-gonic/gin" {
					t.Errorf("[layer-inversion] %s must not import %s", rel, impPath)
				}
			}

			// 2b. Pure domain packages must stay persistence-free.
			if pureDomainNoDB[topPkg] {
				if impPath == "database/sql" || impPath == "gorm.io/gorm" || impPath == "github.com/lib/pq" || impPath == "github.com/go-sql-driver/mysql" {
					t.Errorf("[pure-domain] %s must not import persistence package %s", rel, impPath)
				}
			}

			// 3. Track ratcheted coupling counts inside backend/api.
			if topPkg == "api" {
				switch impPath {
				case "database/sql":
					apiMetrics.sqlFiles++
				case "gorm.io/gorm":
					apiMetrics.gormFiles++
				case "github.com/lib/pq":
					apiMetrics.pqFiles++
				case "github.com/go-sql-driver/mysql":
					apiMetrics.mysqlFiles++
				}
			}
		}

		// 4. Enforce zero direct os.Getenv / os.LookupEnv in api and sub2api
		// (all runtime environment reads must live in backend/config/env.go).
		if topPkg == "api" || topPkg == "sub2api" {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok || ident.Name != "os" {
					return true
				}
				if sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv" {
					pos := fset.Position(call.Pos())
					entry := rel + ":" + sel.Sel.Name + "@" + filepath.Base(pos.Filename)
					if topPkg == "api" {
						apiMetrics.envCalls = append(apiMetrics.envCalls, entry)
					} else {
						sub2Metrics.envCalls = append(sub2Metrics.envCalls, entry)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk backend: %v", err)
	}

	if len(apiMetrics.envCalls) > 0 {
		t.Errorf("[config-boundary] backend/api must read env vars via backend/config, found: %v", apiMetrics.envCalls)
	}
	if len(sub2Metrics.envCalls) > 0 {
		t.Errorf("[config-boundary] backend/sub2api must read env vars via backend/config, found: %v", sub2Metrics.envCalls)
	}

	// Ratcheted ceilings for backend/api leaky imports (Phase 3 drove mysql=0, pq=15; Phase 4 drove sql=34, pq=14).
	const (
		maxAPISQLFiles   = 34
		maxAPIGORMFiles  = 23
		maxAPIPQFiles    = 14
		maxAPIMySQLFiles = 0
	)
	if apiMetrics.sqlFiles > maxAPISQLFiles {
		t.Errorf("[api-ratchet] backend/api files importing database/sql = %d > max %d", apiMetrics.sqlFiles, maxAPISQLFiles)
	}
	if apiMetrics.gormFiles > maxAPIGORMFiles {
		t.Errorf("[api-ratchet] backend/api files importing gorm.io/gorm = %d > max %d", apiMetrics.gormFiles, maxAPIGORMFiles)
	}
	if apiMetrics.pqFiles > maxAPIPQFiles {
		t.Errorf("[api-ratchet] backend/api files importing github.com/lib/pq = %d > max %d", apiMetrics.pqFiles, maxAPIPQFiles)
	}
	if apiMetrics.mysqlFiles > maxAPIMySQLFiles {
		t.Errorf("[api-ratchet] backend/api files importing github.com/go-sql-driver/mysql = %d > max %d", apiMetrics.mysqlFiles, maxAPIMySQLFiles)
	}
	t.Logf("backend/api ratchets: sql=%d/%d gorm=%d/%d pq=%d/%d mysql=%d/%d",
		apiMetrics.sqlFiles, maxAPISQLFiles,
		apiMetrics.gormFiles, maxAPIGORMFiles,
		apiMetrics.pqFiles, maxAPIPQFiles,
		apiMetrics.mysqlFiles, maxAPIMySQLFiles,
	)
}
