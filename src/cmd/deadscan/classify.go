package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"path"
	"sort"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// collectUses records references to module-declared types, vars and consts.
// A use inside a top-level function counts as production use only when that
// function is reached from production roots; a use in a package-level
// declaration (a var or type initializer) counts as production use.
func (s *scan) collectUses() {
	for _, p := range s.pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, f := range p.Syntax {
			file, _, ok := s.relPos(f.Pos())
			if !ok {
				continue
			}
			testFile := isTestFile(file)
			for _, d := range f.Decls {
				container := ""
				if fd, ok := d.(*ast.FuncDecl); ok {
					// A package init runs in every production process (collectRoots
					// makes it a production root), but it has no types.Object, so
					// fnKey never puts it in prodSet. A use inside it is production
					// use, the same as a package-level initializer.
					isInit := fd.Recv == nil && fd.Name.Name == "init" && !testFile
					if !isInit {
						container = keyOf(file, s.fset.Position(fd.Name.Pos()).Line, fd.Name.Name)
					}
				}
				ast.Inspect(d, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					obj := p.TypesInfo.Uses[id]
					if obj == nil || obj.Pkg() == nil {
						return true
					}
					if _, isFunc := obj.(*types.Func); isFunc {
						return true
					}
					ofile, oline, ok := s.relPos(obj.Pos())
					if !ok {
						return true
					}
					k := keyOf(ofile, oline, obj.Name())
					if !s.declared[k] {
						return true
					}
					if testFile {
						s.testFileUse[k] = true
						line := s.fset.Position(id.Pos()).Line
						s.testUse[k] = appendUnique(s.testUse[k], fmt.Sprintf("%s:%d  used in %s", file, line, containerName(container)))
					} else if container == "" || s.prodSet[container] {
						s.prodUse[k] = true
					} else if s.testSet[container] {
						// A use inside a function that only tests reach is a test use:
						// the declaration is kept for tests and nothing in production
						// can reach it.
						line := s.fset.Position(id.Pos()).Line
						s.testUse[k] = appendUnique(s.testUse[k], fmt.Sprintf("%s:%d  used in %s (reached only from tests)", file, line, container))
						s.useFuncs[k] = appendUnique(s.useFuncs[k], container)
					}
					if s.embedKeys[k] && !testFile && container != "" {
						s.embedReaders[container] = true
					}
					return true
				})
			}
		}
	}
}

func containerName(k string) string {
	if k == "" {
		return "package-level declaration"
	}
	return k
}

// markTestInfra finds the test-only functions that exist to feed tests real
// data, and classifies them as test infrastructure rather than test-only dead
// code. Two sources seed the set, both by structure rather than by name:
//
//   - a function whose body reads a go:embed-backed var (an embedded fixture
//     loaded for tests, such as a seed database);
//   - a function of a package that no production package imports (a helper
//     package that exists only for tests);
//   - a byte-codec driver: a test-only function that takes a []byte and calls
//     directly a production function that also takes a []byte, in a package
//     where production code also returns a []byte (the encoder side of the
//     same format). Such a driver decodes what production wrote, for an
//     oracle; see codecDriver.
//
// The set then covers every function the test call graph reaches from a seed.
// A seed that is itself production-reached is never infrastructure: the
// production reach wins in classify.
func (s *scan) markTestInfra() {
	testOnlyPkg := map[string]bool{}
	imported := map[string]bool{}
	for _, p := range s.plain {
		for path := range p.Imports {
			imported[path] = true
		}
	}
	for _, p := range s.plain {
		if p.Name != "main" && !imported[p.PkgPath] {
			testOnlyPkg[p.PkgPath] = true
			for _, f := range p.Syntax {
				if file, _, ok := s.relPos(f.Pos()); ok {
					s.testOnlyDir[path.Dir(file)] = true
				}
			}
		}
	}
	if s.testRes == nil {
		return
	}
	byteWriterPkgs := s.productionByteWriterPkgs()
	var seeds []*ssa.Function
	for fn := range s.testRes.CallGraph.Nodes {
		k, ok := s.fnKey(fn)
		if !ok {
			continue
		}
		if s.prodSet[k] {
			continue
		}
		if s.embedReaders[k] || (fn.Pkg != nil && testOnlyPkg[fn.Pkg.Pkg.Path()]) || s.codecDriver(fn, byteWriterPkgs) {
			seeds = append(seeds, fn)
		}
	}
	for fn := range staticReach(s.testRes.CallGraph, seeds) {
		if k, ok := s.fnKey(fn); ok {
			s.infra[k] = true
		}
	}
	// A test-support function that only DELEGATES to infrastructure is
	// infrastructure too: the synchronous wrapper over a batched path, whose
	// body is a call into already-classified test support and production
	// calls. Marking it re-seeds the forward reach — what it calls becomes
	// infrastructure as well (the moved-checked store the wrapper used to
	// reach directly) — so iterate to a fixpoint. A wrapper with no
	// delegated call is not covered, and classify still reports an
	// unreached or test-only function on its own callers, so nothing dead
	// hides here.
	for {
		changed := false
		for fn := range s.testRes.CallGraph.Nodes {
			k, ok := s.fnKey(fn)
			if !ok || s.prodSet[k] || s.infra[k] {
				continue
			}
			delegated := 0
			wrapped := true
			node := s.testRes.CallGraph.Nodes[fn]
			if node == nil {
				continue
			}
			for _, e := range node.Out {
				if e.Site == nil {
					continue
				}
				callee := e.Site.Common().StaticCallee()
				if callee == nil {
					continue
				}
				ck, ok := s.fnKey(callee)
				if !ok || s.prodSet[ck] {
					continue // untracked or production: not delegation
				}
				if !s.infra[ck] {
					wrapped = false
					break
				}
				delegated++
			}
			if !wrapped || delegated == 0 {
				continue
			}
			s.infra[k] = true
			changed = true
			for r := range staticReach(s.testRes.CallGraph, []*ssa.Function{fn}) {
				if rk, ok := s.fnKey(r); ok {
					s.infra[rk] = true
				}
			}
		}
		if !changed {
			break
		}
	}
}

var byteSliceType = types.NewSlice(types.Typ[types.Byte])

// hasByteSlice reports whether a parameter or result tuple holds a []byte.
func hasByteSlice(t *types.Tuple) bool {
	for i := 0; i < t.Len(); i++ {
		if types.Identical(t.At(i).Type(), byteSliceType) {
			return true
		}
	}
	return false
}

// productionByteWriterPkgs returns, by import path (plain and test-variant
// copies of a package differ as types.Package values), the packages in which
// production code returns a []byte: the encoder side of a byte format.
func (s *scan) productionByteWriterPkgs() map[string]bool {
	out := map[string]bool{}
	if s.prodRes == nil {
		return out
	}
	for fn := range s.prodRes.CallGraph.Nodes {
		if fn.Pkg == nil || fn.Signature == nil {
			continue
		}
		if k, ok := s.fnKey(fn); ok && s.prodSet[k] && hasByteSlice(fn.Signature.Results()) {
			out[fn.Pkg.Pkg.Path()] = true
		}
	}
	return out
}

// codecDriver reports whether fn is a test-only byte-codec driver: it is not
// production-reached, takes a []byte, and calls directly a production-reached
// function that also takes a []byte, in a package whose production code also
// produces a []byte (the inverse side of the same format). A whole-stream
// walker over a record decoder is the case: production's encoder writes the
// records the driver decodes, so the driver exists to check the format.
func (s *scan) codecDriver(fn *ssa.Function, byteWriterPkgs map[string]bool) bool {
	if fn.Signature == nil || !hasByteSlice(fn.Signature.Params()) {
		return false
	}
	if k, ok := s.fnKey(fn); !ok || s.prodSet[k] {
		return false
	}
	n := s.testRes.CallGraph.Nodes[fn]
	if n == nil {
		return false
	}
	for _, e := range n.Out {
		if e.Site == nil {
			continue
		}
		callee := e.Site.Common().StaticCallee()
		if callee == nil || callee.Pkg == nil || callee.Signature == nil {
			continue
		}
		if !byteWriterPkgs[callee.Pkg.Pkg.Path()] || !hasByteSlice(callee.Signature.Params()) {
			continue
		}
		if k, ok := s.fnKey(callee); ok && s.prodSet[k] {
			return true
		}
	}
	return false
}

// isTestInfraDecl reports whether a non-function declaration exists only to
// feed tests: an embed-backed var, a declaration of a package that no
// production package imports (the rule markTestInfra applies to functions), or
// a declaration that no test file uses directly and that only test
// infrastructure uses.
func (s *scan) isTestInfraDecl(d decl) bool {
	k := d.key
	if s.embedKeys[k] || s.testOnlyDir[path.Dir(d.file)] {
		return true
	}
	if s.testFileUse[k] || len(s.useFuncs[k]) == 0 {
		return false
	}
	for _, fk := range s.useFuncs[k] {
		if !s.infra[fk] {
			return false
		}
	}
	return true
}

// staticReach is reach over direct calls only: RTA's dynamic-dispatch edges
// are candidates, and a fixture loader must not pull in everything a candidate
// might call.
func staticReach(g *callgraph.Graph, roots []*ssa.Function) map[*ssa.Function]bool {
	seen := map[*ssa.Function]bool{}
	stack := append([]*ssa.Function(nil), roots...)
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
				if e.Site == nil || e.Site.Common().StaticCallee() == nil {
					continue
				}
				stack = append(stack, e.Callee.Func)
			}
		}
	}
	return seen
}

// collectIfaces returns the non-empty interfaces that production code uses. Two
// sources count: type expressions in module packages, and the interface types
// that production code converts a value into (an ssa MakeInterface). The second
// source matters because an interface such as http.ResponseWriter is often
// never written as a type in module code; it appears only where a
// *responseBuffer is passed as one. Results are keyed by printed name.
func (s *scan) collectIfaces() map[string]types.Type {
	out := map[string]types.Type{}
	qual := func(q *types.Package) string { return q.Name() }
	add := func(t types.Type) {
		if it, ok := t.Underlying().(*types.Interface); ok && it.NumMethods() > 0 {
			out[types.TypeString(t, qual)] = t
		}
	}
	for _, p := range s.plain {
		for _, tv := range p.TypesInfo.Types {
			if tv.IsType() {
				add(tv.Type)
			}
		}
	}
	for fn := range ssautil.AllFunctions(s.prog) {
		if fn.Pkg == nil || !s.plainT[fn.Pkg.Pkg] {
			continue
		}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if mi, ok := in.(*ssa.MakeInterface); ok {
					add(mi.Type())
				}
			}
		}
	}
	return out
}

// markIfaceSatisfied marks every method declared on a module type that
// satisfies a production-used interface. Such a method is kept even with no
// direct caller, because the interface value is what calls it.
func (s *scan) markIfaceSatisfied() {
	ifaces := s.collectIfaces()
	names := make([]string, 0, len(ifaces))
	for n := range ifaces {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, p := range s.plain {
		scope := p.Types.Scope()
		for _, nm := range scope.Names() {
			tn, ok := scope.Lookup(nm).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			if _, isI := named.Underlying().(*types.Interface); isI {
				continue
			}
			ptr := types.NewPointer(named)
			mset := types.NewMethodSet(ptr)
			if mset.Len() == 0 {
				continue
			}
			for _, iname := range names {
				it := ifaces[iname].Underlying().(*types.Interface)
				if !types.Implements(ptr, it) {
					continue
				}
				for i := 0; i < it.NumMethods(); i++ {
					m := it.Method(i)
					sel := mset.Lookup(m.Pkg(), m.Name())
					if sel == nil {
						continue
					}
					fo, ok := sel.Obj().(*types.Func)
					if !ok {
						continue
					}
					file, line, ok := s.relPos(fo.Pos())
					if !ok {
						continue
					}
					k := keyOf(file, line, fo.Name())
					s.ifaceSat[k] = appendUnique(s.ifaceSat[k], iname)
				}
			}
		}
	}
}

// finding is one declaration with its category and evidence.
type finding struct {
	d       decl
	callers []string
	ifaces  []string
}

// buckets are the report categories for module declarations.
type buckets struct {
	unreached, testOnly, ifaceKept, infra []finding
	live                                  int
}

// classify assigns each production declaration to exactly one category:
// live (reached from production roots or used by production code), interface
// satisfied, test-only, or unreachable. Order matters: production reach wins,
// then interface satisfaction, then test reach.
func (s *scan) classify() buckets {
	var b buckets
	for _, d := range s.decls {
		var f finding
		f.d = d
		isFunc := d.kind == "func" || d.kind == "method"
		if isFunc {
			switch {
			case len(s.ifaceSat[d.key]) > 0:
				f.ifaces = s.ifaceSat[d.key]
				b.ifaceKept = append(b.ifaceKept, f)
			case s.prodSet[d.key]:
				b.live++
				continue
			case s.testSet[d.key] && s.infra[d.key]:
				f.callers = s.testCallers[d.key]
				b.infra = append(b.infra, f)
			case s.testSet[d.key]:
				f.callers = s.testCallers[d.key]
				b.testOnly = append(b.testOnly, f)
			default:
				b.unreached = append(b.unreached, f)
			}
			continue
		}
		switch {
		case s.prodUse[d.key]:
			b.live++
		case len(s.testUse[d.key]) > 0 && s.isTestInfraDecl(d):
			f.callers = s.testUse[d.key]
			b.infra = append(b.infra, f)
		case len(s.testUse[d.key]) > 0:
			f.callers = s.testUse[d.key]
			b.testOnly = append(b.testOnly, f)
		default:
			b.unreached = append(b.unreached, f)
		}
	}
	return b
}
