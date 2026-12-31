package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestOnlyTheUserDeleteCascadesNotes: DeleteMatchDataAndNotes is called from one place in the module,
// the library's DeleteMatch (the user's delete). Every other path that removes a match row (the
// cancelled-import discard, the reparse, the re-import) calls DeleteMatchData and keeps the notes.
func TestOnlyTheUserDeleteCascadesNotes(t *testing.T) {
	root := filepath.Join("..", "..")
	var callers []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "frontend" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return perr
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "DeleteMatchDataAndNotes" {
				callers = append(callers, filepath.Base(path))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(callers) != 1 || callers[0] != "libraryservice.go" {
		t.Fatalf("DeleteMatchDataAndNotes callers = %v, want only libraryservice.go (the user's delete)", callers)
	}
}
