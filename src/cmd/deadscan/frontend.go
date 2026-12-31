package main

import (
	"fmt"
	"go/ast"
	"go/constant"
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
					var v ssa.Value
					switch in := in.(type) {
					case *ssa.FieldAddr:
						k, ok = s.fieldKey(in.X.Type(), in.Field)
						v = in
					case *ssa.Field:
						k, ok = s.fieldKey(in.X.Type(), in.Field)
						v = in
					}
					// A read the production code guards with a zero default needs
					// no writer: zero is the production state (see zeroDefaulted).
					if ok && !s.zeroDefaulted(f, v, k) {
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

// zeroDefaulted reports whether a field read (a FieldAddr or a Field value) of
// the field key is a zero-default read: every load it makes is either tested
// against zero only (zeroTested), or sits in a branch that a zero test of the
// same field selects for the non-zero case (zeroGuarded). Zero then means
// "take the default branch", so the field's absence is a normal production
// state, and a writer that only tests reach does not make the field unfed. A
// nil test counts the same way, but only when its nil branch computes a value
// (suppliesValue): a nil branch that returns nothing is no default. A field
// address with no load (a store or a call argument only) is never a zero-default
// read.
func (s *scan) zeroDefaulted(f *ssa.Function, read ssa.Value, key string) bool {
	var loads []ssa.Value
	switch read := read.(type) {
	case *ssa.FieldAddr:
		for _, r := range *read.Referrers() {
			if u, ok := r.(*ssa.UnOp); ok && u.Op == token.MUL && u.X == read {
				loads = append(loads, u)
			}
		}
	case *ssa.Field:
		loads = append(loads, read)
	}
	if len(loads) == 0 {
		return false
	}
	for _, ld := range loads {
		if s.zeroTested(ld, key) {
			continue
		}
		if s.zeroGuarded(f, ld.(ssa.Instruction).Block(), key) {
			continue
		}
		return false
	}
	return true
}

// zeroTest returns the comparison and the compared field value of a block that
// ends with an If on a numeric zero comparison, or nils otherwise.
func zeroTest(g *ssa.BasicBlock) (*ssa.BinOp, ssa.Value) {
	if len(g.Instrs) == 0 {
		return nil, nil
	}
	iff, ok := g.Instrs[len(g.Instrs)-1].(*ssa.If)
	if !ok {
		return nil, nil
	}
	bin, ok := iff.Cond.(*ssa.BinOp)
	if !ok {
		return nil, nil
	}
	ld := zeroCompared(bin)
	if ld == nil {
		return nil, nil
	}
	return bin, ld
}

// valueBranch returns the successor of the zero test g that takes the field's
// value (reads the field key, or uses the compared load ld), when exactly one
// successor does. The other successor is the default. It returns nil otherwise.
func (s *scan) valueBranch(g *ssa.BasicBlock, ld ssa.Value, key string) *ssa.BasicBlock {
	if len(g.Succs) != 2 {
		return nil
	}
	var value *ssa.BasicBlock
	n := 0
	for _, succ := range g.Succs {
		if s.blockReads(succ, key) || usesValue(succ, ld) {
			value = succ
			n++
		}
	}
	if n != 1 {
		return nil
	}
	// A nil test selects the value branch only when its nil branch computes a
	// working default. A nil branch that returns an empty result has no default,
	// so the field's absence is not a production state the scan can accept.
	if nilTested(g) {
		def := g.Succs[0]
		if def == value {
			def = g.Succs[1]
		}
		if !suppliesValue(def) {
			return nil
		}
	}
	return value
}

// nilTested reports whether blk ends with an If on a comparison against the nil
// constant.
func nilTested(blk *ssa.BasicBlock) bool {
	if len(blk.Instrs) == 0 {
		return false
	}
	iff, ok := blk.Instrs[len(blk.Instrs)-1].(*ssa.If)
	if !ok {
		return false
	}
	bin, ok := iff.Cond.(*ssa.BinOp)
	return ok && (isNilConst(bin.X) || isNilConst(bin.Y))
}

// suppliesValue reports whether the default branch blk computes a value: a
// return of a non-constant value is reached along a path that no other block
// joins. A branch that only returns nil (or a constant) supplies nothing, and a
// join block is not the default's own work, so it does not count.
func suppliesValue(blk *ssa.BasicBlock) bool {
	stack := []*ssa.BasicBlock{blk}
	seen := map[*ssa.BasicBlock]bool{}
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[b] {
			continue
		}
		seen[b] = true
		if len(b.Instrs) == 0 {
			continue
		}
		switch last := b.Instrs[len(b.Instrs)-1].(type) {
		case *ssa.Return:
			for _, v := range last.Results {
				if _, isConst := v.(*ssa.Const); !isConst {
					return true
				}
			}
		case *ssa.If, *ssa.Jump:
			for _, next := range b.Succs {
				if len(next.Preds) == 1 {
					stack = append(stack, next)
				}
			}
		}
	}
	return false
}

// zeroTested reports whether the load ld of the field key is used only by
// zero tests that select a value branch: each use is a numeric zero comparison
// that is the condition of an If with a value branch.
func (s *scan) zeroTested(ld ssa.Value, key string) bool {
	refs := *ld.Referrers()
	if len(refs) == 0 {
		return false
	}
	for _, r := range refs {
		bin, ok := r.(*ssa.BinOp)
		if !ok || zeroCompared(bin) != ld {
			return false
		}
		fed := false
		for _, c := range *bin.Referrers() {
			if iff, ok := c.(*ssa.If); ok && iff.Cond == bin && s.valueBranch(iff.Block(), ld, key) != nil {
				fed = true
			}
		}
		if !fed {
			return false
		}
	}
	return true
}

// zeroGuarded reports whether the block at is dominated by the value branch of
// a zero test of the field key in f.
func (s *scan) zeroGuarded(f *ssa.Function, at *ssa.BasicBlock, key string) bool {
	for _, g := range f.Blocks {
		_, ld := zeroTest(g)
		if ld == nil {
			continue
		}
		if k, ok := s.readKey(ld); !ok || k != key {
			continue
		}
		if vb := s.valueBranch(g, ld, key); vb != nil && vb.Dominates(at) {
			return true
		}
	}
	return false
}

// readKey returns the field key of a field read: a Field value, a FieldAddr,
// or a load through a FieldAddr.
func (s *scan) readKey(v ssa.Value) (string, bool) {
	switch v := v.(type) {
	case *ssa.Field:
		return s.fieldKey(v.X.Type(), v.Field)
	case *ssa.FieldAddr:
		return s.fieldKey(v.X.Type(), v.Field)
	case *ssa.UnOp:
		if v.Op == token.MUL {
			if fa, ok := v.X.(*ssa.FieldAddr); ok {
				return s.fieldKey(fa.X.Type(), fa.Field)
			}
		}
	}
	return "", false
}

// blockReads reports whether blk reads the field key directly.
func (s *scan) blockReads(blk *ssa.BasicBlock, key string) bool {
	for _, in := range blk.Instrs {
		if v, ok := in.(ssa.Value); ok {
			if k, ok := s.readKey(v); ok && k == key {
				return true
			}
		}
	}
	return false
}

// zeroCompared returns the operand of a comparison that is not a numeric
// constant zero, when the other operand is one, and nil otherwise. An equality
// test against nil is the same kind of default test: the nil value selects the
// default branch (see valueBranch for the requirement on that branch).
func zeroCompared(bin *ssa.BinOp) ssa.Value {
	if bin.Op == token.EQL || bin.Op == token.NEQ {
		if isNilConst(bin.Y) {
			return bin.X
		}
		if isNilConst(bin.X) {
			return bin.Y
		}
	}
	switch bin.Op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
	default:
		return nil
	}
	if isZeroConst(bin.Y) {
		return bin.X
	}
	if isZeroConst(bin.X) {
		return bin.Y
	}
	return nil
}

// isNilConst reports whether v is the nil constant of a nillable type (a
// pointer, func, map, slice, channel or interface).
func isNilConst(v ssa.Value) bool {
	c, ok := v.(*ssa.Const)
	return ok && c.Value == nil
}

// isZeroConst reports whether v is a numeric constant zero.
func isZeroConst(v ssa.Value) bool {
	c, ok := v.(*ssa.Const)
	if !ok || c.Value == nil {
		return false
	}
	return (c.Value.Kind() == constant.Int || c.Value.Kind() == constant.Float) && constant.Sign(c.Value) == 0
}

// usesValue reports whether blk uses v: an instruction of blk takes it as an
// operand, or a phi of a successor takes it on the edge from blk.
func usesValue(blk *ssa.BasicBlock, v ssa.Value) bool {
	for _, in := range blk.Instrs {
		for _, op := range in.Operands(nil) {
			if *op == v {
				return true
			}
		}
	}
	for _, next := range blk.Succs {
		for _, in := range next.Instrs {
			phi, ok := in.(*ssa.Phi)
			if !ok {
				break // phis lead a block
			}
			for i, p := range next.Preds {
				if p == blk && phi.Edges[i] == v {
					return true
				}
			}
		}
	}
	return false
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

// productionReached returns the functions production code uses without a
// frontend call, so a bound method in this set is kept by Go and is not
// test-only. The entry points are the production roots that are not bound
// methods (main, init, package initializers) and the bound methods the
// frontend calls. From them the scan follows call edges, and it also follows
// every function a reached function takes as a value (a method value such as
// svc.Method handed to a registry, or a method expression), since no call edge
// leads to it. Such a value is a use, because the reached code runs it. Bound
// methods that nothing reached takes or calls stay out of the set, so a bound
// method reached only from tests is still reported.
func (s *scan) productionReached(srcCalled map[string]bool) map[*ssa.Function]bool {
	bound := map[*ssa.Function]bool{}
	var roots []*ssa.Function
	for name, b := range s.bound {
		bound[b.fn] = true
		if srcCalled[name] {
			roots = append(roots, b.fn)
		}
	}
	for _, f := range s.prodRoots {
		if !bound[f] {
			roots = append(roots, f)
		}
	}
	g := s.prodRes.CallGraph
	seen := s.reach(g, roots, map[*ssa.Function]bool{})
	scanned := map[*ssa.Function]bool{}
	for {
		var taken []*ssa.Function
		for f := range seen {
			if !scanned[f] {
				scanned[f] = true
				taken = append(taken, functionValues(f)...)
			}
		}
		if len(taken) == 0 {
			return seen
		}
		s.reach(g, taken, seen)
	}
}

// functionValues returns the named functions an instruction of fn takes as an
// operand: a static callee (already a call edge, so harmless), a function
// stored or passed as a value, or the function of a closure. A MakeClosure
// lists its function among its operands, so it needs no case of its own.
func functionValues(fn *ssa.Function) []*ssa.Function {
	var out []*ssa.Function
	for _, blk := range fn.Blocks {
		for _, in := range blk.Instrs {
			for _, op := range in.Operands(nil) {
				if op == nil {
					continue
				}
				if f, ok := (*op).(*ssa.Function); ok {
					out = append(out, f)
				}
			}
		}
	}
	return out
}
