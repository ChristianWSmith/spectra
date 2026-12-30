package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// decl is one top-level declaration in a production (non-test) file.
type decl struct {
	key, file, name, kind string
	line                  int
}

// scan holds the loaded module, its SSA program, the two reachability runs
// and the per-symbol facts the report is built from.
type scan struct {
	root  string
	fset  *token.FileSet
	prog  *ssa.Program
	pkgs  []*packages.Package
	plain []*packages.Package // module packages without their test variants
	// plainT marks the types.Package of each plain package.
	plainT map[*types.Package]bool

	decls    []decl
	declared map[string]bool

	prodRoots []*ssa.Function
	testRoots []*ssa.Function
	prodRes   *rta.Result
	testRes   *rta.Result
	// prodSet / testSet hold the declaration keys (see keyOf) of every
	// top-level function reached from production / test roots.
	prodSet map[string]bool
	testSet map[string]bool
	// testCallers maps a callee key to its call sites in the test run.
	testCallers map[string][]string

	// prodUse / testUse record references to non-function declarations
	// (types, vars, consts) from production and test code.
	prodUse map[string]bool
	testUse map[string][]string

	// reflFed holds "pkg.Type.field" keys of module fields written by code the
	// SSA stores do not show: Wails decoding bound-method arguments, values
	// handed to calls outside the module (encoding/json, database scanning),
	// and fields set by a production composite literal.
	reflFed map[string]bool

	// ifaceSat maps a method key to the production-used interfaces it
	// satisfies.
	ifaceSat map[string][]string

	// embedKeys marks package-level vars backed by a go:embed directive;
	// embedReaders marks the non-test functions whose bodies read one.
	embedKeys    map[string]bool
	embedReaders map[string]bool
	// infra holds the keys of test-only functions that exist to feed tests
	// (see markTestInfra).
	infra map[string]bool
	// testOnlyDir marks the module-relative directories of packages that no
	// production package imports: their declarations exist for tests.
	testOnlyDir map[string]bool
	// useFuncs lists, per non-function declaration, the test-reached
	// functions that use it; testFileUse marks declarations a _test.go file
	// uses. A declaration used only by infrastructure is infrastructure.
	useFuncs    map[string][]string
	testFileUse map[string]bool

	// bound maps "Type.Method" to every exported method of a Wails service
	// registered with application.NewService.
	bound      map[string]*boundMethod
	boundTypes map[string]bool

	// relMemo and relMemoOut together are relPos's per-file memo, keyed by
	// absolute file name: relMemo holds the module-relative slash path of a
	// file inside the module, relMemoOut marks a file outside it, and a file
	// in neither has not been looked up yet. Positions repeat over a few
	// thousand files and filepath.Rel ran for every one of them; the line
	// still comes from the position.
	relMemo    map[string]string
	relMemoOut map[string]bool

	// fieldMemo caches fieldKey's successful answers: the struct type, then
	// the field index. fieldKey ran for every field-shaped instruction of the
	// program, once per bound method before, and the relPos and
	// types.TypeString work behind it was the scan's largest single source of
	// allocation. A miss re-derives the answer (a false one is cheap now that
	// relPos is memoized) and a success is stored.
	fieldMemo map[types.Type]map[int]string

	// reachSet and reachStack are the visited set and the traversal stack of
	// reach, shared by every walk and cleared per call instead of
	// reallocated: the production graph is walked once per bound method, and
	// a fresh map per walk was the scan's largest source of garbage. Reach
	// walks must not nest — a caller must consume the returned set before the
	// next walk starts.
	reachSet   map[*ssa.Function]bool
	reachStack []*ssa.Function
}

// keyOf is the identity of a declaration: file, line and name. SSA functions
// and AST declarations of the same source produce the same key, so the
// plain and test-variant copies of a package share keys.
func keyOf(file string, line int, name string) string {
	return fmt.Sprintf("%s:%d %s", file, line, name)
}

// relPos maps a position to a module-relative slash path and line. It
// reports false for positions outside the module (stdlib, module cache).
// The per-file answer is memoized (relMemo / relMemoOut): the same few
// thousand files supply every position in the scan, and filepath.Rel ran for
// each of them before.
func (s *scan) relPos(pos token.Pos) (string, int, bool) {
	if !pos.IsValid() {
		return "", 0, false
	}
	p := s.fset.Position(pos)
	if rel, ok := s.relMemo[p.Filename]; ok {
		return rel, p.Line, true
	}
	if s.relMemoOut[p.Filename] {
		return "", 0, false
	}
	rel, err := filepath.Rel(s.root, p.Filename)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		s.relMemoOut[p.Filename] = true
		return "", 0, false
	}
	rel = filepath.ToSlash(rel)
	s.relMemo[p.Filename] = rel
	return rel, p.Line, true
}

func isTestFile(file string) bool { return strings.HasSuffix(file, "_test.go") }

// topFn returns the top-level function a closure belongs to.
func topFn(fn *ssa.Function) *ssa.Function {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	return fn
}

// fnKey is the declaration key of a declared function or method. An
// instance of a generic function keys by its origin declaration — a call
// site reaches nn[[]T], and the declaration that must count as live is nn.
// It reports false for synthetic functions (wrappers, package
// initializers) and for functions outside the module.
func (s *scan) fnKey(fn *ssa.Function) (string, bool) {
	top := topFn(fn)
	if origin := top.Origin(); origin != nil {
		top = origin
	}
	if top.Synthetic != "" || top.Object() == nil {
		return "", false
	}
	file, line, ok := s.relPos(top.Pos())
	if !ok {
		return "", false
	}
	return keyOf(file, line, top.Name()), true
}

func loadScan(root string) (*scan, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{Mode: packages.LoadAllSyntax, Dir: abs, Tests: true}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		return nil, fmt.Errorf("%d package errors; the tree must build before the scan runs", n)
	}
	s := &scan{
		root:         abs,
		pkgs:         pkgs,
		plainT:       map[*types.Package]bool{},
		declared:     map[string]bool{},
		prodSet:      map[string]bool{},
		testSet:      map[string]bool{},
		testCallers:  map[string][]string{},
		prodUse:      map[string]bool{},
		reflFed:      map[string]bool{},
		testUse:      map[string][]string{},
		ifaceSat:     map[string][]string{},
		embedKeys:    map[string]bool{},
		embedReaders: map[string]bool{},
		infra:        map[string]bool{},
		testOnlyDir:  map[string]bool{},
		useFuncs:     map[string][]string{},
		testFileUse:  map[string]bool{},
		bound:        map[string]*boundMethod{},
		boundTypes:   map[string]bool{},
		relMemo:      map[string]string{},
		relMemoOut:   map[string]bool{},
		fieldMemo:    map[types.Type]map[int]string{},
		reachSet:     map[*ssa.Function]bool{},
	}
	if len(pkgs) > 0 {
		s.fset = pkgs[0].Fset
	}
	for _, p := range pkgs {
		if isPlain(p) {
			s.plain = append(s.plain, p)
			s.plainT[p.Types] = true
		}
	}
	prog, _ := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	s.prog = prog
	// The dependencies' syntax and type information exist only to build their
	// SSA bodies from source, which is what ssautil.AllPackages does. Nothing
	// after this reads them — the module's own packages are the load's
	// initial packages and keep theirs — and holding them kept most of the
	// parsed and type-checked dependency graph alive for the whole scan.
	initial := make(map[*packages.Package]bool, len(pkgs))
	for _, p := range pkgs {
		initial[p] = true
	}
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if !initial[p] {
			p.Syntax, p.TypesInfo = nil, nil
		}
	})
	return s, nil
}

// isPlain reports whether p is a package's own build, not its test variant
// (pkg [pkg.test]) or the generated test main (pkg.test).
func isPlain(p *packages.Package) bool {
	if p.ForTest != "" || strings.HasSuffix(p.ID, ".test") {
		return false
	}
	for _, f := range p.GoFiles {
		if isTestFile(f) {
			return false // an external test package (pkg_test) with no test variant marker
		}
	}
	return true
}

// collectDecls lists the top-level declarations of production files.
// Generated files and init functions are skipped.
func (s *scan) collectDecls() {
	for _, p := range s.plain {
		for _, f := range p.Syntax {
			file, _, ok := s.relPos(f.Pos())
			if !ok || isTestFile(file) || isGenerated(f) {
				continue
			}
			for _, d := range f.Decls {
				switch x := d.(type) {
				case *ast.FuncDecl:
					name := x.Name.Name
					if name == "init" || name == "_" {
						continue
					}
					kind, display := "func", name
					if x.Recv != nil && len(x.Recv.List) > 0 {
						kind, display = "method", recvName(x.Recv.List[0].Type)+"."+name
					}
					s.addDecl(file, x.Name.Pos(), name, display, kind)
				case *ast.GenDecl:
					for _, sp := range x.Specs {
						switch sp := sp.(type) {
						case *ast.TypeSpec:
							s.addDecl(file, sp.Name.Pos(), sp.Name.Name, sp.Name.Name, "type")
						case *ast.ValueSpec:
							for _, nm := range sp.Names {
								if nm.Name != "_" {
									s.addDecl(file, nm.Pos(), nm.Name, nm.Name, strings.ToLower(x.Tok.String()))
									if hasEmbedDirective(sp.Doc) || hasEmbedDirective(x.Doc) {
										s.embedKeys[keyOf(file, s.fset.Position(nm.Pos()).Line, nm.Name)] = true
									}
								}
							}
						}
					}
				}
			}
		}
	}
	sort.Slice(s.decls, func(i, j int) bool {
		if s.decls[i].file != s.decls[j].file {
			return s.decls[i].file < s.decls[j].file
		}
		return s.decls[i].line < s.decls[j].line
	})
}

func (s *scan) addDecl(file string, pos token.Pos, name, display, kind string) {
	line := s.fset.Position(pos).Line
	k := keyOf(file, line, name)
	if s.declared[k] {
		return // the same file is in more than one plain package
	}
	s.declared[k] = true
	s.decls = append(s.decls, decl{key: k, file: file, name: display, kind: kind, line: line})
}

// isGenerated reports whether f carries the standard generated-code marker.
func isGenerated(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.Contains(c.Text, "Code generated") && strings.Contains(c.Text, "DO NOT EDIT") {
				return true
			}
		}
	}
	return false
}

// hasEmbedDirective reports whether a doc comment carries a go:embed directive.
func hasEmbedDirective(cg *ast.CommentGroup) bool {
	if cg == nil {
		return false
	}
	for _, c := range cg.List {
		if strings.HasPrefix(c.Text, "//go:embed") {
			return true
		}
	}
	return false
}

func recvName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvName(t.X)
	case *ast.IndexExpr:
		return recvName(t.X)
	case *ast.IndexListExpr:
		return recvName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return "?"
}

// collectRoots picks the two root sets. Production roots are main, init and
// package initializers of module packages, plus the Wails-bound methods
// (added by collectServices). Test roots are the top-level functions declared
// in _test.go files and the initializers of test variants.
func (s *scan) collectRoots() {
	for fn := range ssautil.AllFunctions(s.prog) {
		if fn.Parent() != nil {
			continue // closures are reached through their parents
		}
		plain := fn.Pkg != nil && s.plainT[fn.Pkg.Pkg]
		if fn.Synthetic == "package initializer" {
			if plain {
				s.prodRoots = append(s.prodRoots, fn)
			} else if fn.Pkg != nil {
				s.testRoots = append(s.testRoots, fn)
			}
			continue
		}
		if fn.Synthetic != "" || fn.Object() == nil {
			continue
		}
		file, _, ok := s.relPos(fn.Pos())
		if !ok {
			continue
		}
		if isTestFile(file) {
			s.testRoots = append(s.testRoots, fn)
			continue
		}
		if plain && (fn.Name() == "init" || (fn.Name() == "main" && fn.Pkg.Pkg.Name() == "main")) {
			s.prodRoots = append(s.prodRoots, fn)
		}
	}
}

// buildGraphs runs RTA once from production roots and once from test roots.
// RTA follows interface dispatch through the types instantiated by its roots.
// Reachability itself is then taken from call edges only (see reach): RTA also
// marks every exported method of an instantiated type reachable whenever
// reflection is reachable, and those methods have no caller in the graph.
func (s *scan) buildGraphs() {
	s.prodRes = analyze(dedupe(s.prodRoots))
	s.testRes = analyze(dedupe(s.testRoots))
	prodFns := s.reach(s.prodRes.CallGraph, s.prodRoots, map[*ssa.Function]bool{})
	testFns := s.reach(s.testRes.CallGraph, s.testRoots, map[*ssa.Function]bool{})
	s.prodSet = s.keysOf(prodFns)
	s.testSet = s.keysOf(testFns)
	for fn := range testFns {
		n := s.testRes.CallGraph.Nodes[fn]
		if n == nil {
			continue
		}
		// Only direct calls from test code are listed. RTA's dynamic-call edges
		// depend on the types the test roots instantiate, so they are candidates
		// rather than evidence of a call.
		callerName := fn.String()
		if k, ok := s.fnKey(fn); ok {
			callerName = k
		}
		if file, _, ok := s.relPos(topFn(fn).Pos()); !ok || !isTestFile(file) {
			continue
		}
		for _, e := range n.Out {
			if e.Site == nil || e.Site.Common().StaticCallee() == nil {
				continue // interface and function-value edges are RTA candidates, not calls
			}
			file, line, ok := s.relPos(e.Site.Pos())
			if !ok {
				continue
			}
			ck, ok := s.fnKey(e.Callee.Func)
			if !ok {
				continue
			}
			s.testCallers[ck] = appendUnique(s.testCallers[ck], fmt.Sprintf("%s:%d  called from %s", file, line, callerName))
		}
	}
}

// analyze runs RTA from roots. RTA yields no call graph for an empty root set,
// so that case gets an empty graph.
func analyze(roots []*ssa.Function) *rta.Result {
	if len(roots) == 0 {
		return &rta.Result{CallGraph: callgraph.New(nil)}
	}
	return rta.Analyze(roots, true)
}

// keysOf returns the declaration keys of the given functions.
func (s *scan) keysOf(fns map[*ssa.Function]bool) map[string]bool {
	out := map[string]bool{}
	for fn := range fns {
		if k, ok := s.fnKey(fn); ok {
			out[k] = true
		}
	}
	return out
}

// reach returns the functions reachable from roots over call-graph edges and
// anonymous-function nesting, recording them in seen. Dispatch edges come from
// RTA; reflection-only reachability has no edge and is not followed. The
// traversal stack is shared by every walk, so walks must not nest.
func (s *scan) reach(g *callgraph.Graph, roots []*ssa.Function, seen map[*ssa.Function]bool) map[*ssa.Function]bool {
	stack := s.reachStack[:0]
	stack = append(stack, roots...)
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[f] {
			continue
		}
		seen[f] = true
		stack = append(stack, f.AnonFuncs...)
		if n := g.Nodes[f]; n != nil {
			for _, e := range n.Out {
				stack = append(stack, e.Callee.Func)
			}
		}
	}
	s.reachStack = stack
	return seen
}

// reachFrom returns every function reachable from fn over the production call
// graph, including fn itself. The production graph is walked once per bound
// method, so the visited set is one map cleared per walk instead of a fresh
// map every time: reallocating it was the scan's largest source of garbage.
// The result must be consumed before the next walk starts.
func (s *scan) reachFrom(fn *ssa.Function) map[*ssa.Function]bool {
	clear(s.reachSet)
	return s.reach(s.prodRes.CallGraph, []*ssa.Function{fn}, s.reachSet)
}

func dedupe(fns []*ssa.Function) []*ssa.Function {
	seen := map[*ssa.Function]bool{}
	var out []*ssa.Function
	for _, fn := range fns {
		if !seen[fn] {
			seen[fn] = true
			out = append(out, fn)
		}
	}
	return out
}

func appendUnique(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	return append(xs, x)
}
