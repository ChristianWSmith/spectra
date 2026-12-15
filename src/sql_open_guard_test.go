package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoSQLOpenOutsideStore fails when any non-test Go file outside
// internal/store opens a SQLite handle (sql.Open or sql.OpenDB) — the
// module-wide handle guard of the write-back plan (§4.0, step 2.12).
// Every connection belongs to the store: the writer owns the write
// handle, the read helpers fence through the read pool, and the export
// checkpoint runs on the writer (CheckpointForExport), so a second
// opener anywhere else would bypass the fence and the writer's
// ordering. internal/store is the one allowed package (its Open and
// openRO are the store's own handles); cmd/ and _test.go files are
// excluded — test fixtures and the dev tools are not app handles.
//
// The walk is deliberately fail-closed: it must reach internal/store
// and must see sql.Open somewhere (the store has both), or the scan
// itself is broken and passes by finding nothing.
func TestNoSQLOpenOutsideStore(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// skipDirs keeps the walk on Go source: generated/bulk dirs and the
	// excluded cmd/ tree (same exclusions as the other module walks).
	skipDirs := map[string]bool{
		"cmd": true, "dist": true, "bin": true, "bindings": true,
		"frontend": true, "node_modules": true, "testdata": true,
	}
	var (
		storeFiles   int // files seen under internal/store
		openCalls    int // sql.Open/sql.OpenDB calls seen anywhere
		offenders    []string
		visitedFiles int
	)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if perr != nil {
			return perr
		}
		visitedFiles++
		// The file's local name for database/sql ("" = not imported).
		sqlName := ""
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "database/sql" {
				sqlName = "sql"
				if imp.Name != nil {
					sqlName = imp.Name.Name
				}
				break
			}
		}
		if sqlName == "" {
			return nil
		}
		inStore := strings.HasPrefix(rel, "internal/store/")
		if inStore {
			storeFiles++
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != sqlName {
				return true
			}
			if sel.Sel.Name != "Open" && sel.Sel.Name != "OpenDB" {
				return true
			}
			openCalls++
			if !inStore {
				offenders = append(offenders, rel+": "+sqlName+"."+sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if visitedFiles == 0 {
		t.Fatal("the walk saw no Go source: it did not reach the module")
	}
	if storeFiles == 0 {
		t.Fatal("the walk saw no Go file under internal/store: it did not reach the store")
	}
	if openCalls == 0 {
		t.Fatal("found no sql.Open anywhere, not even in internal/store: the scan is broken")
	}
	for _, o := range offenders {
		t.Errorf("%s opens a SQL handle outside internal/store; every handle belongs to the store (plan §4.0)", o)
	}
}
