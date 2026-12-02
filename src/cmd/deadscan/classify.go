package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"sort"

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
					container = keyOf(file, s.fset.Position(fd.Name.Pos()).Line, fd.Name.Name)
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
						line := s.fset.Position(id.Pos()).Line
						s.testUse[k] = appendUnique(s.testUse[k], fmt.Sprintf("%s:%d  used in %s", file, line, containerName(container)))
					} else if container == "" || s.prodSet[container] {
						s.prodUse[k] = true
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
	unreached, testOnly, ifaceKept []finding
	live                           int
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
		case len(s.testUse[d.key]) > 0:
			f.callers = s.testUse[d.key]
			b.testOnly = append(b.testOnly, f)
		default:
			b.unreached = append(b.unreached, f)
		}
	}
	return b
}

// reachFrom returns every function reachable from fn over the production
// call graph, including fn itself.
func (s *scan) reachFrom(fn *ssa.Function) map[*ssa.Function]bool {
	return reach(s.prodRes.CallGraph, []*ssa.Function{fn})
}
