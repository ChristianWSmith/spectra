package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// boundMethod is an exported method of a Wails service.
type boundMethod struct {
	name string // Type.Method, the name the frontend binding uses
	file string // declaration, as printed (may be outside the module)
	line int
	fn   *ssa.Function
	key  string // declaration key, "" when the method is not module code
}

// feSite is one frontend call of a service method, Service.Method(.
type feSite struct {
	file, name string
	line       int
	test       bool
}

var feCallRe = regexp.MustCompile(`\b([A-Z][A-Za-z0-9]*Service)\.([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

// collectServices finds every application.NewService(x) call in production
// code, takes the static type of x, and binds each exported method of that
// type. Bound methods become production roots: the binding is what makes
// them callable from the frontend.
func (s *scan) collectServices() {
	for _, p := range s.plain {
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "NewService" {
					return true
				}
				obj := p.TypesInfo.Uses[sel.Sel]
				if obj == nil || obj.Pkg() == nil || !strings.HasSuffix(obj.Pkg().Path(), "wails/v3/pkg/application") {
					return true
				}
				t := types.Unalias(p.TypesInfo.TypeOf(call.Args[0]))
				if ptr, ok := t.(*types.Pointer); ok {
					t = ptr.Elem()
				}
				if named, ok := t.(*types.Named); ok {
					s.bindService(named)
				}
				return true
			})
		}
	}
}

func (s *scan) bindService(named *types.Named) {
	if _, _, ok := s.relPos(named.Obj().Pos()); !ok {
		return // a service type from outside the module (e.g. the Wails KV store)
	}
	tname := named.Obj().Name()
	s.boundTypes[tname] = true
	ptr := types.NewPointer(named)
	mset := types.NewMethodSet(ptr)
	for i := 0; i < mset.Len(); i++ {
		fo, ok := mset.At(i).Obj().(*types.Func)
		if !ok || !fo.Exported() {
			continue
		}
		fn := s.prog.LookupMethod(ptr, fo.Pkg(), fo.Name())
		if fn == nil {
			continue
		}
		s.prodRoots = append(s.prodRoots, fn)
		if sig, ok := fo.Type().(*types.Signature); ok {
			for j := 0; j < sig.Params().Len(); j++ {
				s.markReflFed(sig.Params().At(j).Type(), map[types.Type]bool{})
			}
			for j := 0; j < sig.Results().Len(); j++ {
				s.markReflFed(sig.Results().At(j).Type(), map[types.Type]bool{})
			}
		}
		file, line, _ := s.relPos(fo.Pos())
		key, _ := s.fnKey(fn)
		s.bound[tname+"."+fo.Name()] = &boundMethod{
			name: tname + "." + fo.Name(), file: file, line: line, fn: fn, key: key,
		}
	}
}

// readFrontend lists every Service.Method( call in the given directories.
// A file counts as a test file when its path has a test segment or a .test.
// infix; test callers are reported separately from production callers.
func readFrontend(dirs []string) []feSite {
	var out []feSite
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".js") && !strings.HasSuffix(p, ".mjs") && !strings.HasSuffix(p, ".svelte") && !strings.HasSuffix(p, ".ts") {
				return nil
			}
			test := strings.Contains(filepath.ToSlash(p), "/test/") || strings.Contains(d.Name(), ".test.")
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			for i, line := range strings.Split(string(data), "\n") {
				for _, m := range feCallRe.FindAllStringSubmatch(line, -1) {
					out = append(out, feSite{file: p, line: i + 1, name: m[1] + "." + m[2], test: test})
				}
			}
			return nil
		})
	}
	return out
}

// fieldKey names a struct field of a module type as "pkg.Type.field".
// It reports false for fields of other types and for sync or channel fields,
// which are synchronisation state rather than data a writer feeds.
// The answer depends only on the type and the field index, and fieldKey runs
// for every field-shaped instruction of the program — once per bound method
// before — so a successful answer is memoized: the relPos and types.TypeString
// work behind it was the scan's largest single source of allocation. A miss
// re-derives the answer, which is cheap for a false one now that relPos is
// memoized.
func (s *scan) fieldKey(recv types.Type, idx int) (string, bool) {
	t := recv
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return "", false
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok || idx < 0 || idx >= st.NumFields() {
		return "", false
	}
	if key, hit := s.fieldMemo[named][idx]; hit {
		return key, true
	}
	if _, _, ok := s.relPos(named.Obj().Pos()); !ok {
		return "", false
	}
	f := st.Field(idx)
	if ts := types.TypeString(f.Type(), nil); strings.Contains(ts, "sync") || strings.HasPrefix(ts, "chan ") {
		return "", false
	}
	key := named.Obj().Pkg().Path() + "." + named.Obj().Name() + "." + f.Name()
	if s.fieldMemo[named] == nil {
		s.fieldMemo[named] = map[int]string{}
	}
	s.fieldMemo[named][idx] = key
	return key, true
}

// isWriteAddr reports whether the field address fa may be written: stored to,
// stored as a value (the address then lives in memory and a later store
// through it writes the field), used as the map of a map assignment or delete,
// or passed to a call (an address handed to a scanner such as sql Rows.Scan is
// a write).
func isWriteAddr(fa ssa.Value) bool {
	for _, r := range *fa.Referrers() {
		switch r := r.(type) {
		case *ssa.IndexAddr:
			// &s.F[i] is an element address of the field's array: the same field
			// is written through it, so follow it.
			if r.X == fa && isWriteAddr(r) {
				return true
			}
		case *ssa.Store:
			// Stored as the address (a write to the field), or stored as a value:
			// the address now lives in memory, and a later store through the
			// loaded pointer (*p = v) writes the field. The writer is the function
			// that took the address, so a production-reached taker counts as a feed.
			if r.Addr == fa || r.Val == fa {
				return true
			}
		case *ssa.MakeInterface:
			return true // the address goes into an interface, so a callee may write through it
		case *ssa.Call:
			for _, a := range r.Call.Args {
				if a == fa {
					return true
				}
			}
		case *ssa.UnOp:
			if r.Op != token.MUL || r.X != fa {
				continue
			}
			for _, rr := range *r.Referrers() {
				switch rr := rr.(type) {
				case *ssa.MapUpdate:
					if rr.Map == r {
						return true
					}
				case *ssa.Call:
					if b, ok := rr.Call.Value.(*ssa.Builtin); ok && b.Name() == "delete" {
						return true
					}
				}
			}
		}
	}
	return false
}

// markReflFed marks every module struct reachable from t (through pointers,
// slices, maps, arrays and fields) as written outside the SSA view.
func (s *scan) markReflFed(t types.Type, seen map[types.Type]bool) {
	t = types.Unalias(t)
	if seen[t] {
		return
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Pointer:
		s.markReflFed(t.Elem(), seen)
	case *types.Slice:
		s.markReflFed(t.Elem(), seen)
	case *types.Array:
		s.markReflFed(t.Elem(), seen)
	case *types.Map:
		s.markReflFed(t.Key(), seen)
		s.markReflFed(t.Elem(), seen)
	case *types.Named:
		if _, _, ok := s.relPos(t.Obj().Pos()); !ok {
			return
		}
		if st, ok := t.Underlying().(*types.Struct); ok {
			for i := 0; i < st.NumFields(); i++ {
				if fk, ok := s.fieldKey(t, i); ok {
					s.reflFed[fk] = true
				}
				s.markReflFed(st.Field(i).Type(), seen)
			}
		}
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			s.markReflFed(t.Field(i).Type(), seen)
		}
	}
}

// markCallEscapes marks structs whose pointer is passed to a call outside the
// module or to a dynamic call. Such a callee may write any field.
func (s *scan) markCallEscapes(fn *ssa.Function) {
	// One traversal guard for the whole function: marking is monotone, so a
	// type visited for one argument is already fully marked for the next,
	// and a fresh map per argument re-walked the same type graphs.
	seen := map[types.Type]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			ci, ok := in.(ssa.CallInstruction)
			if !ok {
				continue
			}
			c := ci.Common()
			if callee := c.StaticCallee(); callee != nil {
				if _, _, ok := s.relPos(callee.Pos()); ok {
					continue
				}
				// Wails registration (application.NewService) hands the service
				// over for binding; bound-method arguments are handled in
				// bindService, and the registration itself writes no fields.
				target := callee
				if o := callee.Origin(); o != nil { // NewService is generic
					target = o
				}
				if target.Pkg != nil && strings.HasSuffix(target.Pkg.Pkg.Path(), "wails/v3/pkg/application") {
					continue
				}
			}
			if _, isBuiltin := c.Value.(*ssa.Builtin); isBuiltin {
				continue
			}
			// A call through a function value is almost always a module closure,
			// whose body the SSA sees; only interface calls and static calls
			// into code outside the module can decode into the argument.
			if !c.IsInvoke() && c.StaticCallee() == nil {
				continue
			}
			for _, a := range c.Args {
				if mi, ok := a.(*ssa.MakeInterface); ok {
					a = mi.X // a value passed as any is seen by the callee's reflection
				}
				s.markReflFed(a.Type(), seen)
			}
		}
	}
}

// writerIndex maps each module struct field to the declaration keys of the
// functions that write it. A writer with no declaration key (a package
// initializer) is recorded with a "<" prefix and counts as production.
func (s *scan) writerIndex() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for fn := range ssautil.AllFunctions(s.prog) {
		wk, ok := s.fnKey(fn)
		if !ok {
			if topFn(fn).Synthetic == "" {
				continue
			}
			wk = "<" + topFn(fn).Synthetic + ">"
		}
		if file, _, ok := s.relPos(topFn(fn).Pos()); !ok || !isTestFile(file) {
			s.markCallEscapes(fn) // production code only: test decoding is not a feed
		}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				// A field is written only by a store through its address. A
				// composite literal builds its value in a temporary and stores each
				// element through a FieldAddr of that temporary: a keyed literal
				// stores its keyed fields, an unkeyed literal every field. A
				// whole-struct Store copies a value built elsewhere (a parameter
				// spilled to its stack slot, a call result, a zero constant), so it
				// writes no field of its own: the build site already counted those
				// writes, in the function that built the value.
				fa, ok := in.(*ssa.FieldAddr)
				if !ok || !isWriteAddr(fa) {
					continue
				}
				fk, ok := s.fieldKey(fa.X.Type(), fa.Field)
				if !ok {
					continue
				}
				if out[fk] == nil {
					out[fk] = map[string]bool{}
				}
				out[fk][wk] = true
			}
		}
	}
	return out
}

// unfedBound applies the feed heuristic to every bound method the frontend
// calls. The method's production closure (every function reachable from it on
// the RTA production graph) reads some module struct fields. A field is fed
// when a production-reached function writes it. A field with no production
// writer but a writer reached only from tests is reported: the feature's data
// exists only in tests. A field with no writer at all is not reported, because
// zero-valued configuration fields are normal and cannot be told apart.
//
// The closure over-approximates (RTA follows every interface call), so the
// report is a list of candidates to read, not a verdict.
func (s *scan) unfedBound(srcCalled map[string]bool, writers map[string]map[string]bool) []string {
	var names []string
	for n := range s.bound {
		if srcCalled[n] && s.bound[n].fn != nil {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var lines []string
	for _, n := range names {
		b := s.bound[n]
		reads := map[string]bool{}
		for f := range s.reachFrom(b.fn) {
			for _, blk := range f.Blocks {
				for _, in := range blk.Instrs {
					var k string
					var ok bool
					switch in := in.(type) {
					case *ssa.FieldAddr:
						k, ok = s.fieldKey(in.X.Type(), in.Field)
					case *ssa.Field:
						k, ok = s.fieldKey(in.X.Type(), in.Field)
					}
					if ok {
						reads[k] = true
					}
				}
			}
		}
		keys := make([]string, 0, len(reads))
		for k := range reads {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s.reflFed[k] {
				continue // written by code the SSA stores do not show
			}
			fed := false
			var testW []string
			for w := range writers[k] {
				if strings.HasPrefix(w, "<") || s.prodSet[w] {
					fed = true
					break
				}
				if s.testSet[w] {
					testW = append(testW, w)
				}
			}
			if fed || len(testW) == 0 {
				continue
			}
			sort.Strings(testW)
			lines = append(lines, fmt.Sprintf("%s (%s:%d): reads %s; its writers are reached only from tests: %s", n, b.file, b.line, k, strings.Join(testW, "; ")))
		}
	}
	return lines
}

// markProdLiterals marks the fields a production composite literal sets. The
// literal writes them, but SSA shows a whole-struct build, not field stores,
// for some literals (a value appended to a slice, for example).
func (s *scan) markProdLiterals() {
	for _, p := range s.plain {
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				named, ok := types.Unalias(p.TypesInfo.TypeOf(lit)).(*types.Named)
				if !ok {
					return true
				}
				for _, el := range lit.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					id, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					if st, ok := named.Underlying().(*types.Struct); ok {
						for i := 0; i < st.NumFields(); i++ {
							if st.Field(i).Name() == id.Name {
								if fk, ok := s.fieldKey(named, i); ok {
									s.reflFed[fk] = true
								}
							}
						}
					}
				}
				return true
			})
		}
	}
}
