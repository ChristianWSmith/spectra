package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryWriteIsAnOp is the AST half of the write-back guards (plan §7
// step 8.2). writer_guard_test.go already pins that no production code
// reaches the write handle outside the sanctioned sites, and writeback's
// test-build audit pins each apply's declared Writes against what it
// actually changes — but neither catches a statement executed on some
// other transaction outside the writer. This scan closes that path: it
// parses this package's PRODUCTION files (never _test.go), finds every
// call to Exec/Prepare on any receiver (tx, stmt, a query seam, the
// write handle), and fails unless the calling function is reachable
// from a registered apply.
//
// Reachability is a call-graph walk from every apply this package hands
// to writeback: the LAST argument of a Derived/Durable/admitOp/
// registerKind/registerSlotKind call (the same constructors
// cmd/applycheck pins the named-apply rule on), the right-hand side of
// an `…Apply = …` assignment (faultinject's swap seam), the Stamped /
// StampedWith adapters whose returned closure becomes the apply, and
// every `store.X` argument of a Stamped/StampedWith/WriteDerivation
// call anywhere in the module — the derivation writers reach their
// applies cross-package (analytics and encbuild pass
// `store.Stamped(store.ReplaceXTx)` into store.WriteDerivation), so the
// scan reads the module's store-importing files and this package's own
// test files for those argument positions. Edges inside the package are
// matched by NAME — a callee, or a function-valued argument, whose name
// matches any declaration — which deliberately over-approximates: a
// helper the scan cannot fully resolve (passed as a function value,
// shadowed by a local) counts as reachable, so the scan can miss a
// violation behind an unresolvable edge but never invent one. What it
// must not do is go quiet: the sanity checks below fail the test if a
// root or write-site detector stops matching anything, so a refactor
// that drifts the patterns fails loudly here instead of weakening the
// guard silently.
func TestEveryWriteIsAnOp(t *testing.T) {
	fset := token.NewFileSet()
	// parseDir reads one directory's Go files by hand: the scan wants
	// every file of a package regardless of build tags (the deprecated
	// parser.ParseDir associates files by tag and is lint-rejected).
	parseDir := func(dir string, keep func(name string) bool) []*ast.File {
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		var out []*ast.File
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || !keep(e.Name()) {
				continue
			}
			f, perr := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
			if perr != nil {
				t.Fatalf("parse %s: %v", e.Name(), perr)
			}
			out = append(out, f)
		}
		return out
	}
	var prod []*ast.File
	for _, f := range parseDir(".", func(n string) bool { return !strings.HasSuffix(n, "_test.go") }) {
		if f.Name.Name == "store" {
			prod = append(prod, f)
		}
	}
	if len(prod) == 0 {
		t.Fatal("no production files of package store parsed")
	}

	// Every function declaration in the package, keyed by bare name.
	// A name can hold both a function and a method; the walk indexes
	// all of them under the name (the over-approximation above).
	type declInfo struct {
		name string
		fn   *ast.FuncDecl
	}
	byName := map[string][]*declInfo{}
	var decls []*declInfo
	for _, f := range prod {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			info := &declInfo{name: fd.Name.Name, fn: fd}
			decls = append(decls, info)
			byName[fd.Name.Name] = append(byName[fd.Name.Name], info)
		}
	}

	// The apply roots: the last argument of an op constructor, the
	// right-hand side of an Apply-field assignment (faultinject's swap
	// seam), and an ApplyDB field or assignment (the OutsideTx ops,
	// whose apply runs on the writer's handle outside a transaction).
	var leafName func(ast.Expr) string
	leafName = func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return x.Sel.Name
		case *ast.IndexExpr: // Stamped[T](…)
			return leafName(x.X)
		case *ast.IndexListExpr: // Stamped[A, B](…)
			return leafName(x.X)
		}
		return ""
	}
	applyCtors := map[string]bool{
		"Derived": true, "Durable": true, "admitOp": true,
		"registerKind": true, "registerSlotKind": true,
	}
	// The apply-shaped calls whose ARGUMENTS carry applies: the
	// constructors take the apply last; Stamped/StampedWith/WriteDerivation
	// take it (or the adapter that produces it) anywhere in the argument
	// list, including `store.X` selectors from other packages.
	applyShaped := map[string]bool{
		"Derived": true, "Durable": true, "admitOp": true,
		"registerKind": true, "registerSlotKind": true,
		"Stamped": true, "StampedWith": true, "WriteDerivation": true,
	}
	roots := map[*declInfo]bool{}
	addRootName := func(name string) {
		if name == "" {
			return
		}
		for _, d := range byName[name] {
			roots[d] = true
		}
	}
	// addRootArg roots one argument of an apply-shaped call. An Ident
	// only resolves inside this package (another package's local name is
	// not ours); a `store.X` selector is this package's X from outside.
	addRootArg := func(e ast.Expr, pkgName string) {
		switch x := e.(type) {
		case *ast.Ident:
			if pkgName == "store" {
				addRootName(x.Name)
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "store" {
				addRootName(x.Sel.Name)
			}
		}
	}
	scanRoots := func(f *ast.File, pkgName string) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				leaf := leafName(x.Fun)
				switch {
				case applyCtors[leaf] && len(x.Args) > 0:
					addRootArg(x.Args[len(x.Args)-1], pkgName)
				case applyShaped[leaf]:
					for _, arg := range x.Args {
						addRootArg(arg, pkgName)
					}
				}
				// The tx-body convention: a call whose FIRST argument is
				// the identifier `tx` invokes a transaction body —
				// analytics' applies call store.ReplaceXTx(tx, …) with the
				// batch transaction they were handed. The callee is
				// rooted here; if the caller itself is outside every
				// apply path, the caller is still reported below, so this
				// convention masks no finding. addRootName only ever
				// resolves names THIS package declares.
				if len(x.Args) > 0 {
					if id, ok := x.Args[0].(*ast.Ident); ok && id.Name == "tx" {
						addRootName(leafName(x.Fun))
					}
				}
			case *ast.AssignStmt:
				// Every right-hand side: `…Apply = f` (faultinject's
				// swap seam) and `apply := store.ReplaceXTx` — a value
				// bound to a name before it reaches an apply-shaped call.
				for _, rhs := range x.Rhs {
					addRootArg(rhs, pkgName)
				}
			case *ast.KeyValueExpr:
				// An op literal's Apply/ApplyDB field, and a registry
				// entry like {"AimFacts": store.ReplaceAimFactsTx}.
				addRootArg(x.Value, pkgName)
			}
			return true
		})
	}
	for _, f := range prod {
		scanRoots(f, "store")
	}
	// The Stamped/StampedWith adapters ARE applies: the closure they
	// return is what Derived receives (WriteDerivation forwards it from
	// its callers), so their bodies are apply bodies — that is how
	// writeStampTx, which only the adapters call, is reachable.
	for _, name := range []string{"Stamped", "StampedWith"} {
		addRootName(name)
	}
	// This package's test files pass applies into the same constructors
	// (fixtures that seed derivation rows through WriteDerivation).
	for _, f := range parseDir(".", func(n string) bool { return strings.HasSuffix(n, "_test.go") }) {
		scanRoots(f, f.Name.Name)
	}
	// Every module file that imports this package: the derivation
	// writers' applies arrive from other packages as
	// `store.Stamped(store.ReplaceXTx)` arguments.
	modRoot := moduleRoot(t)
	err := filepath.WalkDir(modRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "vendor", "node_modules", ".git", "bin", "dist", ".task", ".xdg", ".claude", "frontend", "golden":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || filepath.Dir(path) == filepath.Join(modRoot, "internal", "store") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.Contains(string(src), `"github.com/ChristianWSmith/spectra/internal/store"`) {
			return nil
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		scanRoots(f, f.Name.Name)
		return nil
	})
	if err != nil {
		t.Fatalf("scan module files: %v", err)
	}
	if len(roots) == 0 {
		t.Fatal("no apply roots found: the constructor detection no longer matches how this package builds ops")
	}
	// Named roots: if any one of these stops being detected, the root
	// walk has drifted and the scan would silently weaken.
	for _, name := range []string{"applySchemaOp", "applyRepairJobs", "applySeedConfigRow", "applyStampUnit",
		"ReplaceEncounterWindowsTx", "ReplaceTradeOppsTx", "writeStampTx"} {
		found := false
		for _, d := range byName[name] {
			if roots[d] {
				found = true
			}
		}
		if !found {
			t.Errorf("apply root not detected: %s", name)
		}
	}

	// The call graph: from each declaration, every name it mentions as
	// a callee or as a function-valued argument (over-approximation).
	edges := map[*declInfo][]*declInfo{}
	for _, d := range decls {
		seen := map[*declInfo]bool{}
		link := func(name string) {
			for _, target := range byName[name] {
				if target != d && !seen[target] {
					seen[target] = true
					edges[d] = append(edges[d], target)
				}
			}
		}
		ast.Inspect(d.fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if name := leafName(x.Fun); name != "" {
					link(name)
				}
				for _, arg := range x.Args {
					if name := leafName(arg); name != "" {
						link(name)
					}
				}
			}
			return true
		})
	}

	// Reachability: BFS from every root.
	reachable := map[*declInfo]bool{}
	queue := make([]*declInfo, 0, len(roots))
	for r := range roots {
		reachable[r] = true
		queue = append(queue, r)
	}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		for _, next := range edges[d] {
			if !reachable[next] {
				reachable[next] = true
				queue = append(queue, next)
			}
		}
	}

	// Every write site: Exec/Prepare (and the Context forms) on any
	// receiver, in any production function body, recorded against the
	// declaration that contains it.
	writeMethods := map[string]bool{
		"Exec": true, "ExecContext": true, "Prepare": true, "PrepareContext": true,
	}
	type writeSite struct {
		owner *declInfo
		pos   token.Pos
	}
	var sites []writeSite
	for _, d := range decls {
		ast.Inspect(d.fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if ok && writeMethods[sel.Sel.Name] {
				sites = append(sites, writeSite{owner: d, pos: call.Pos()})
			}
			return true
		})
	}
	if len(sites) < 50 {
		t.Fatalf("the scan found only %d write sites — the package has hundreds; the write-site detector has drifted", len(sites))
	}

	// The finding: a write in a function no apply reaches.
	violations := 0
	for _, site := range sites {
		if reachable[site.owner] {
			continue
		}
		violations++
		p := fset.Position(site.pos)
		t.Errorf("%s:%d: %s executes a write outside every apply path (not reachable from any registered apply)",
			p.Filename, p.Line, site.owner.name)
	}
	if violations > 0 {
		t.Errorf("%d write site(s) outside the apply path: every statement that writes must run inside an apply on the writer's transaction", violations)
	}
}

// moduleRoot walks up from this package's directory to the directory
// holding go.mod — the root every other store-importing file is found
// under.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the package directory")
		}
		dir = parent
	}
}
