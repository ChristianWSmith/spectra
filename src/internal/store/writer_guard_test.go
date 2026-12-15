package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The write-path guard tests (write-back plan §7 step 2.10): AST scans
// over the package's own sources that pin where the database handles
// may be touched and what schema.sql may define. They are the static
// half of the read fence: the fence covers a read only through the
// fenced helpers (2.6), so a raw handle escape or a view/trigger the
// table extractor cannot see would bypass it silently at runtime.
// Together with the module-wide TestNoSQLOpenOutsideStore (step 2.12,
// in package main) they nest: that one keeps sql.Open inside
// internal/store, these keep it inside Open and openRO.
//
// Scope of every rule below: PRODUCTION files of package store (the
// non-_test.go files beside this one, non-recursive — storetest is a
// test-fixture package, excluded the same way the module-wide guard
// excludes _test.go and cmd/). Each rule fails closed: if the scan
// cannot find the sites it is supposed to see, the test fails rather
// than passes by finding nothing.

// ---- the scan's shared pieces ----

// parsedSources is one package walk: a shared file set and every
// production file parsed from dir.
type parsedSources struct {
	fset  *token.FileSet
	files map[string]*ast.File
}

func loadProductionSources(t *testing.T, dir string) *parsedSources {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	src := &parsedSources{fset: token.NewFileSet(), files: map[string]*ast.File{}}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(src.fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if perr != nil {
			t.Fatalf("parse %s: %v", name, perr)
		}
		src.files[name] = f
	}
	if len(src.files) < 10 {
		t.Fatalf("only %d production files parsed from %s; the scan proves nothing", len(src.files), dir)
	}
	return src
}

// enclosingFunc is the function declaration pos sits in ("" at package
// level). The guard scopes its exceptions per file AND per function, so
// a new handle use anywhere else fails even inside an excepted file.
func (src *parsedSources) enclosingFunc(f *ast.File, pos token.Pos) string {
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fd.Pos() <= pos && pos <= fd.End() {
			return fd.Name.Name
		}
	}
	return ""
}

// selectorUse is one `s.<sel>` expression: where it was and which
// function it sits in.
type selectorUse struct {
	file string
	fn   string
	line int
}

func (src *parsedSources) uses(f *ast.File, file, sel string) []selectorUse {
	var out []selectorUse
	ast.Inspect(f, func(n ast.Node) bool {
		se, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := se.X.(*ast.Ident)
		if !ok || id.Name != "s" || se.Sel.Name != sel {
			return true
		}
		p := src.fset.Position(se.Pos())
		out = append(out, selectorUse{file: file, fn: src.enclosingFunc(f, se.Pos()), line: p.Line})
		return true
	})
	return out
}

// ---- rule 1: the write handle ----

// dbException is one sanctioned `s.db` use. fn "" covers the whole
// file; otherwise the use must sit in that function. The list is
// deliberately explicit: every entry names why the escape is safe (or
// why it is known debt), and any use outside it fails.
type dbException struct {
	file string
	fn   string
	why  string
}

// dbHandleExceptions is rule 1's scope. READ THIS BEFORE WIDENING IT:
// the plan's rule is "no s.db outside writer.go and readpool.go"; the
// entries below are the precise exceptions that rule has to list to
// pass on today's tree, each justified at its line.
var dbHandleExceptions = []dbException{
	{file: "readpool.go", fn: "", why: "rdb() is THE sanctioned accessor for the write handle (the plan names it)"},
	{file: "writer.go", fn: "", why: "the plan names writer.go beside readpool.go as the write path's own file"},
	{file: "store.go", fn: "Close", why: "Close's s.db.Close(): shutdown order — the writer is stopped first, so nothing can be mid-batch"},
	{file: "query_store.go", fn: "openRO", why: "openRO's PRAGMA database_list: reads no table rows (sqlTables gives a PRAGMA an empty set) and runs when the pool opens, before any op exists"},
	{file: "journal.go", fn: "prepareJournal", why: "Open's pre-writer read: single-goroutine, before the first op is enqueued, on the only handle (the read pool does not exist yet)"},
	{file: "journal.go", fn: "readMarkers", why: "Open's pre-writer read: same window as prepareJournal — nothing is pending to fence against"},
	// The four entries below are NOT sanctioned: they pass the write
	// handle to a shared rowQuerier helper, which is a read that never
	// takes the fence (the pattern zoneset_store.go's fencedQuerier
	// exists to avoid). They predate the fence conversion, are outside
	// this step's footprint, and are reported as debt — listed here so
	// they are PINNED (any NEW handle use fails) instead of hidden by a
	// wider scope, and so removing one when it is converted is a
	// deliberate edit to this list.
	{file: "component_refs.go", fn: "IsBuiltinComponent", why: "known debt: unfenced read of components on the write handle (pre-fence leftover; convert to fencedQuerier{s})"},
	{file: "maps_store.go", fn: "ReadyMatchIDsForMap", why: "known debt: unfenced read of matches on the write handle (pre-fence leftover; convert to s.query)"},
	{file: "metric_read_gate.go", fn: "ReadyMatchIDsForPlayer", why: "known debt: unfenced read of the ready-match set on the write handle (pre-fence leftover; convert to s.query)"},
	{file: "metric_scope.go", fn: "RebuildCareerForMatches", why: "known debt: the RMW read feeding RebuildCareerFor still runs on the write handle outside the op (step 1.2's marker class; moves into the op with it)"},
}

// TestNoWriteHandleEscapeOutsideWriterAndReadPool fails on any use of
// s.db outside writer.go, readpool.go and the exceptions above. The
// write handle belongs to the writer goroutine; a read on it runs past
// the fence (it waits for nothing) and a write on it bypasses the
// writer's ordering entirely.
func TestNoWriteHandleEscapeOutsideWriterAndReadPool(t *testing.T) {
	src := loadProductionSources(t, ".")
	var uses []selectorUse
	for _, name := range sortedFileNames(src.files) {
		uses = append(uses, src.uses(src.files[name], name, "db")...)
	}
	if len(uses) < 8 {
		t.Fatalf("only %d s.db uses found, want the known sites; the scan is broken", len(uses))
	}
	covered := make([]bool, len(dbHandleExceptions))
	var violations []string
	for _, u := range uses {
		matched := -1
		for i, ex := range dbHandleExceptions {
			if ex.file == u.file && (ex.fn == "" || ex.fn == u.fn) {
				matched = i
				break
			}
		}
		if matched >= 0 {
			covered[matched] = true
			continue
		}
		violations = append(violations, u.String()+" — the write handle escapes to a function the guard does not know")
	}
	for i, ex := range dbHandleExceptions {
		// A whole-file exception (fn "") is a permission, not a site:
		// writer.go legitimately has no s.db use today.
		if ex.fn != "" && !covered[i] {
			violations = append(violations, ex.file+": "+ex.fn+" — stale exception: this s.db use no longer exists, remove it from dbHandleExceptions")
		}
	}
	if len(violations) > 0 {
		t.Errorf("%d s.db use(s) outside the guard's scope:", len(violations))
		for _, v := range violations {
			t.Errorf("----\n%s", v)
		}
	}
}

// String renders a use as file:line in fn.
func (u selectorUse) String() string {
	return u.file + ":" + strconv.Itoa(u.line) + " in " + u.fn
}

// ---- rule 2: the read pool ----

// TestNoReadPoolAccessOutsideFencedHelpers fails on any s.rdb() use
// outside fenced.go and readpool.go. rdb hands out the pool handle; a
// caller outside the fenced helpers would read without taking the
// fence first, which is exactly the lag the fence exists to prevent.
func TestNoReadPoolAccessOutsideFencedHelpers(t *testing.T) {
	src := loadProductionSources(t, ".")
	var uses []selectorUse
	for _, name := range sortedFileNames(src.files) {
		uses = append(uses, src.uses(src.files[name], name, "rdb")...)
	}
	var violations []string
	seenFenced := false
	for _, u := range uses {
		switch u.file {
		case "fenced.go", "readpool.go":
			seenFenced = true
		default:
			violations = append(violations, u.String()+" — the read pool is reached outside the fenced helpers")
		}
	}
	if !seenFenced {
		t.Fatal("no s.rdb() use found in fenced.go; the scan is broken")
	}
	if len(violations) > 0 {
		t.Errorf("%d s.rdb() use(s) outside fenced.go/readpool.go:", len(violations))
		for _, v := range violations {
			t.Errorf("----\n%s", v)
		}
	}
}

// ---- rule 3: sql.Open inside the store ----

// sqlOpenExceptions is rule 3's scope: the two functions that open the
// store's own handles (the module-wide guard, step 2.12, keeps
// sql.Open inside internal/store; this keeps it inside Open and
// openRO).
var sqlOpenExceptions = map[string]string{
	"store.go":       "Open",
	"query_store.go": "openRO",
}

// TestNoSQLOpenOutsideOpenAndOpenRO fails on any sql.Open/sql.OpenDB
// call in package store outside Open and openRO. A second opener would
// be a handle the writer does not own and the fence does not know.
// Test files are out of scope (fixtures open their own databases), the
// same exclusion the module-wide guard applies.
func TestNoSQLOpenOutsideOpenAndOpenRO(t *testing.T) {
	src := loadProductionSources(t, ".")
	found := 0
	var violations []string
	for _, name := range sortedFileNames(src.files) {
		f := src.files[name]
		sqlName := sqlImportName(f)
		if sqlName == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			se, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := se.X.(*ast.Ident)
			if !ok || id.Name != sqlName || (se.Sel.Name != "Open" && se.Sel.Name != "OpenDB") {
				return true
			}
			found++
			fn := src.enclosingFunc(f, call.Pos())
			if want, ok := sqlOpenExceptions[name]; ok && want == fn {
				return true
			}
			violations = append(violations, src.fset.Position(call.Pos()).String()+" in "+fn+
				" — sql.Open outside Open/openRO (a handle the writer does not own)")
			return true
		})
	}
	if found < len(sqlOpenExceptions) {
		t.Fatalf("only %d sql.Open call(s) found, want at least the %d known ones; the scan is broken",
			found, len(sqlOpenExceptions))
	}
	for file, fn := range sqlOpenExceptions {
		if !hasOpenIn(src, file, fn) {
			violations = append(violations, file+": "+fn+" — stale exception: no sql.Open here anymore, remove it from sqlOpenExceptions")
		}
	}
	if len(violations) > 0 {
		t.Errorf("%d sql.Open call(s) outside the allowed functions:", len(violations))
		for _, v := range violations {
			t.Errorf("----\n%s", v)
		}
	}
}

// sqlImportName is the file's local name for database/sql ("" = not
// imported).
func sqlImportName(f *ast.File) string {
	for _, imp := range f.Imports {
		if strings.Trim(imp.Path.Value, `"`) == "database/sql" {
			if imp.Name != nil {
				return imp.Name.Name
			}
			return "sql"
		}
	}
	return ""
}

// hasOpenIn reports whether file's fn contains an sql.Open call (the
// stale-exception check for rule 3).
func hasOpenIn(src *parsedSources, file, fn string) bool {
	f, ok := src.files[file]
	if !ok {
		return false
	}
	sqlName := sqlImportName(f)
	if sqlName == "" {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		se, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := se.X.(*ast.Ident)
		if !ok || id.Name != sqlName || (se.Sel.Name != "Open" && se.Sel.Name != "OpenDB") {
			return true
		}
		if src.enclosingFunc(f, call.Pos()) == fn {
			found = true
			return false
		}
		return true
	})
	return found
}

// ---- rule 4: schema.sql defines tables, nothing else ----

// createStmt matches a CREATE VIEW / CREATE TRIGGER, TEMP forms
// included, after -- comments are stripped.
var createStmt = regexp.MustCompile(`(?i)\bCREATE\s+(?:TEMP(?:ORARY)?\s+)?(?:VIEW|TRIGGER)\b`)

// TestSchemaSQLHasNoViewsOrTriggers fails on a CREATE VIEW or CREATE
// TRIGGER in schema.sql. The fence extracts a read's tables from its
// final statement text (sqlTables); a view would hide its tables behind
// a name the extractor does not expand, and a trigger would write rows
// no declaration names. Neither may ship before its half of the fix:
// a view needs view expansion in sqlTables (sqltables.go), and a
// trigger needs its writes recorded in writeback's audit attribution
// (the update hook already records a trigger's row changes — pinned by
// writeback's TestPreUpdateHookReportsTableNames — so document it in
// internal/writeback/audit.go when one lands, plan §7 step 2.10).
func TestSchemaSQLHasNoViewsOrTriggers(t *testing.T) {
	raw, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatalf("read schema.sql: %v", err)
	}
	stripped := stripLineComments(string(raw))
	if n := strings.Count(strings.ToUpper(stripped), "CREATE TABLE"); n < 50 {
		t.Fatalf("only %d CREATE TABLE statements seen; the comment strip or the scan is broken", n)
	}
	if m := createStmt.FindString(stripped); m != "" {
		line := 1 + strings.Count(stripped[:strings.Index(stripped, m)], "\n")
		t.Errorf("schema.sql:%d defines %q: neither may exist before its fence support ships (see this test's comment)",
			line, strings.TrimSpace(m))
	}
}

// stripLineComments removes -- comments so a comment mentioning a
// forbidden CREATE cannot trip the scan. schema.sql has no string
// literal containing "--" (its DDL binds none), which is why the
// line-wise cut is enough.
func stripLineComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// ---- small shared helpers ----

// sortedFileNames is the deterministic file order for the scans.
func sortedFileNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
