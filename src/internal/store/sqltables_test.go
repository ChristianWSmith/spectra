package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestEveryStoreQueryResolves sweeps every read query the store and
// metrics packages spell as source through sqlTables and fails on any
// statement that could not be resolved to its tables. An unresolvable
// read makes the fence wait on every pending op (fail closed — safe but
// coarse), so this pin keeps the fallback rare; a statement that
// resolved SHORT would be the dangerous case, and the resolver's
// fail-closed refusals are what turn those into this failure list.
//
// The hook is the recording itself: sqlTables records into
// unresolvedQueries in test builds, so running the sweep exercises the
// exact path a fenced read will take (step 2.5's design; the runtime
// sweep over a live suite replaces this once fenced reads land in 2.6).
//
// Scope: production files. Standalone SELECT/WITH literals are tested as
// written; string concatenations whose parts are all literals are tested
// as their joined text; operands of a dynamic concatenation (a fragment
// joined to a variable, an fmt.Sprintf format) are not statements on
// their own and are skipped — the fence extracts their expansion per
// query at the helper when the final text exists (plan 6 item 10).
func TestEveryStoreQueryResolves(t *testing.T) {
	queries := sourceSQLQueries(t, ".")
	queries = append(queries, sourceSQLQueries(t, filepath.Join("..", "metrics"))...)
	if len(queries) < 50 {
		t.Fatalf("only %d SQL statements found in the store and metrics sources; the sweep proves nothing", len(queries))
	}
	for _, q := range queries {
		_ = sqlTables(q) // records into unresolvedQueries when it fails closed
	}
	var bad []string
	unresolvedQueries.Range(func(k, _ any) bool {
		bad = append(bad, k.(string))
		return true
	})
	if len(bad) > 0 {
		t.Errorf("%d of %d statements could not be resolved to tables (each fences on every pending op):",
			len(bad), len(queries))
		for _, q := range bad {
			t.Errorf("----\n%s", q)
		}
	}
}

// sourceSQLQueries walks one package's production files and returns the
// SQL text they spell: every standalone SELECT/WITH literal and every
// fully-literal string concatenation, deduplicated.
func sourceSQLQueries(t *testing.T, dir string) []string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	files := map[string]*ast.File{}
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if perr != nil {
			t.Fatalf("parse %s: %v", name, perr)
		}
		files[name] = f
	}
	if len(files) == 0 {
		t.Fatalf("no production go files in %s", dir)
	}

	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	{
		for _, file := range files {
			handled := map[*ast.BasicLit]bool{}
			parent := map[ast.Node]ast.Node{}
			// Parent map: one depth-first walk with an explicit stack;
			// ast.Inspect calls f(nil) after each node's children, which
			// pops the stack in step with the traversal.
			var stack []ast.Node
			ast.Inspect(file, func(n ast.Node) bool {
				if n == nil {
					if len(stack) > 0 {
						stack = stack[:len(stack)-1]
					}
					return false
				}
				if len(stack) > 0 {
					parent[n] = stack[len(stack)-1]
				}
				stack = append(stack, n)
				return true
			})

			// Concatenations: a fully-literal one is a statement in its
			// own right (added as joined text); any other one is dynamic,
			// and its literal operands are fragments (marked handled so
			// the standalone pass skips them).
			ast.Inspect(file, func(n ast.Node) bool {
				be, ok := n.(*ast.BinaryExpr)
				if !ok || be.Op != token.ADD {
					return true
				}
				if allLitsHandled(be, handled) {
					return true // an ancestor concatenation already covered this
				}
				if s, ok := fullyLiteralString(be); ok {
					if isSQLLead(s) {
						add(s)
					}
					markLits(be, handled)
					return true
				}
				markLits(be, handled)
				return true
			})

			// Standalone literals: complete statements as written.
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || handled[lit] {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil || !isSQLLead(s) {
					return true
				}
				if underSprintf(parent, lit) {
					return true // a format string, not query text
				}
				if kv, ok := parent[lit].(*ast.KeyValueExpr); ok && kv.Key == lit {
					return true // a map key (a keyword set), not a query
				}
				if queryFragment(s) {
					return true // a prefix assembled into a query elsewhere
				}
				add(s)
				return true
			})
		}
	}
	return out
}

// isSQLLead reports whether the text starts a SELECT or WITH statement
// (the shapes resolveSQLTables resolves).
func isSQLLead(s string) bool {
	s = strings.TrimLeft(s, " \t\r\n(")
	i := 0
	for i < len(s) && (s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9') {
		i++
	}
	switch strings.ToLower(s[:i]) {
	case "select", "with":
		return true
	}
	return false
}

// fragmentEndTokens are the tokens a query cannot end on: a literal
// whose last token is one of them (or an open paren or comma) is a
// prefix of a query assembled elsewhere — rollupOpenSQL and friends are
// concatenated with their bodies at the use site. The fence extracts the
// assembled text at the helper, so only complete statements are its
// business here.
var fragmentEndTokens = map[string]bool{
	"(": true, ",": true,
	"select": true, "distinct": true, "from": true, "as": true,
	"and": true, "or": true, "on": true, "join": true, "using": true,
	"left": true, "right": true, "inner": true, "outer": true, "cross": true,
	"where": true, "group": true, "order": true, "by": true, "having": true,
	"limit": true, "offset": true, "union": true, "intersect": true, "except": true,
	"values": true, "into": true, "set": true, "case": true, "when": true,
	"then": true, "else": true, "with": true, "over": true, "partition": true,
}

func queryFragment(s string) bool {
	toks, err := lexSQL(s)
	if err != nil || len(toks) == 0 {
		return false // not a trailing-shape fragment: let it be tested
	}
	return fragmentEndTokens[strings.ToLower(toks[len(toks)-1].text)]
}

// fullyLiteralString joins a concatenation of string literals.
func fullyLiteralString(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		a, ok := fullyLiteralString(x.X)
		if !ok {
			return "", false
		}
		b, ok := fullyLiteralString(x.Y)
		if !ok {
			return "", false
		}
		return a + b, true
	}
	return "", false
}

// markLits marks every string literal under e as handled.
func markLits(e ast.Expr, handled map[*ast.BasicLit]bool) {
	ast.Inspect(e, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			handled[lit] = true
		}
		return true
	})
}

// allLitsHandled reports whether every string literal under e is already
// handled — i.e. an ancestor concatenation claimed this subtree.
func allLitsHandled(e ast.Expr, handled map[*ast.BasicLit]bool) bool {
	anyLit := false
	ok := true
	ast.Inspect(e, func(n ast.Node) bool {
		if lit, isLit := n.(*ast.BasicLit); isLit && lit.Kind == token.STRING {
			anyLit = true
			if !handled[lit] {
				ok = false
			}
		}
		return true
	})
	return anyLit && ok
}

// underSprintf reports whether the literal is an argument of an
// fmt.Sprintf-style call — a format string, not the query text the fence
// will see (the expansion is extracted at the helper, per query).
func underSprintf(parent map[ast.Node]ast.Node, lit ast.Node) bool {
	n, ok := parent[lit]
	if !ok {
		return false
	}
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return false
	}
	var name string
	switch f := call.Fun.(type) {
	case *ast.Ident:
		name = f.Name
	case *ast.SelectorExpr:
		name = f.Sel.Name
	}
	return strings.EqualFold(name, "Sprintf")
}
