// Package applycheck is the write-back plan's payload rule made
// mechanical (plan 4.4): a writeback op's apply must be a named
// function, never a func literal or a method value, so everything the
// apply uses arrives through the op's payload and nothing mutable is
// captured implicitly at the call site. The writer runs an apply after
// the caller has returned; a captured variable would be whatever it
// became by then, not what was enqueued.
//
// It also enforces plan 4.5 item 1's admission rule: a Durable op may
// only be constructed inside an admit callback, because that is where
// the validation and the enqueue run as one critical section (a
// construction anywhere else would enqueue without the admission locks).
//
// The analyzer runs in `make lint` (via cmd/applycheck) over every
// package in the module.
package applycheck

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// Analyzer rejects a func literal or a method value passed as an
// argument to writeback.Derived or writeback.Durable, and a Durable
// construction outside an admit callback.
var Analyzer = &analysis.Analyzer{
	Name: "applycheck",
	Doc: "rejects func literals and method values passed to " +
		"writeback.Derived/writeback.Durable, and a Durable op " +
		"constructed outside an admit callback\n\n" +
		"A writeback op's apply must be a named function so its inputs " +
		"arrive through the op's payload (plan 4.4): the writer runs the " +
		"apply after the caller has returned, and a closure or a method " +
		"value would carry captured state the payload was supposed to own. " +
		"A Durable op's validation and enqueue must be one critical " +
		"section (plan 4.5 item 1), which only an admit callback gives.",
	Run: run,
}

// writebackPkgSuffix matches the constructors' package by suffix so the
// analyzer works both in the real module and on the analysistest
// fixture, whose GOPATH-style import path is just internal/writeback.
const writebackPkgSuffix = "internal/writeback"

// ctorNames are the constructors whose apply argument is checked.
var ctorNames = map[string]bool{"Derived": true, "Durable": true}

// admitFuncs are the store's admission entry points (internal/store's
// admit and its typed convenience admitOp): a Durable construction is
// legal only inside one of their callbacks. Matched by name — the
// analyzer is a lint heuristic, and the store is the only package that
// admits.
var admitFuncs = map[string]bool{"admit": true, "admitOp": true}

// decoderFuncs are the journal's kind registrars: their callbacks build
// an op for REPLAY (DecodeRecord rebuilds it from the journal), not for
// enqueue, so they are the one place outside admit a Durable op may be
// constructed. Matched by name, like admitFuncs.
var decoderFuncs = map[string]bool{
	"RegisterKind":     true,
	"registerKind":     true,
	"registerSlotKind": true,
}

func run(pass *analysis.Pass) (any, error) {
	// The writer's own package sits BELOW admission: admit is layered on
	// top of its Enqueue, so writeback's unit tests and its replay
	// decoders are the gate's own business, not a violation of it.
	if strings.HasSuffix(pass.Pkg.Path(), writebackPkgSuffix) {
		return nil, nil
	}
	for _, file := range pass.Files {
		// Test files are exempt from the ADMISSION rule only: they
		// construct Durable ops directly to drive the writer's drain,
		// the admission locks, or the slow-apply switch with no store
		// in the way — the same reason the writeback package itself is
		// exempt above. Admission governs code that ships. The
		// no-func-literal payload rule still applies to tests: a
		// closure in a fixture hides its inputs just as thoroughly.
		isTest := strings.HasSuffix(pass.Fset.File(file.Pos()).Name(), "_test.go")
		// The ancestor stack: ast.Inspect calls f(nil) after a node's
		// children, and only when f returned true for the node, so the
		// pop-on-nil bookkeeping stays paired.
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			stack = append(stack, n)
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			ctor, ok := writebackCtor(pass, call.Fun)
			if !ok {
				return true
			}
			for _, arg := range call.Args {
				switch a := unparen(arg).(type) {
				case *ast.FuncLit:
					pass.Reportf(a.Pos(), "writeback apply must be a named function, not a func literal; the op payload carries its inputs")
				case *ast.SelectorExpr:
					// A method value captures its receiver; a package-level
					// function (pkg.Name) is the named form and stays legal.
					if obj, _ := pass.TypesInfo.Uses[a.Sel].(*types.Func); obj != nil && obj.Signature().Recv() != nil {
						pass.Reportf(a.Pos(), "writeback apply must be a named function, not a method value; the op payload carries its inputs")
					}
				}
			}
			if ctor == "Durable" && !isTest && !enclosedBy(pass, stack, admitFuncs) && !enclosedBy(pass, stack, decoderFuncs) {
				pass.Reportf(call.Pos(), "writeback.Durable must be enqueued through an admit callback (plan 4.5 item 1); wrap its construction in admit or admitOp")
			}
			return true
		})
	}
	return nil, nil
}

// enclosedBy reports whether any ancestor call in stack is a call of a
// function named in names — the admit callback the Durable construction
// sits in, or the kind registrar a replay decoder sits in.
func enclosedBy(pass *analysis.Pass, stack []ast.Node, names map[string]bool) bool {
	for _, n := range stack {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			continue
		}
		if name := calleeName(pass, call.Fun); name != "" && names[name] {
			return true
		}
	}
	return false
}

// calleeName is the called function's name, resolving through parens and
// an explicit type instantiation (pkg.Fn[T](…)); "" when it is not a
// plain named call.
func calleeName(pass *analysis.Pass, fun ast.Expr) string {
	var obj types.Object
	switch f := unwrapCtor(fun).(type) {
	case *ast.Ident:
		obj, _ = pass.TypesInfo.Uses[f]
	case *ast.SelectorExpr:
		obj, _ = pass.TypesInfo.Uses[f.Sel]
	}
	fn, ok := obj.(*types.Func)
	if !ok {
		return ""
	}
	return fn.Name()
}

// writebackCtor reports the constructor name when fun is a call of
// writeback.Derived or writeback.Durable, resolving through parens and
// an explicit type instantiation (writeback.Derived[T](…)).
func writebackCtor(pass *analysis.Pass, fun ast.Expr) (string, bool) {
	fn := writebackCtorObject(pass, fun)
	if fn == nil {
		return "", false
	}
	return fn.Name(), true
}

// writebackCtorObject is writebackCtor's resolution: the *types.Func of
// the called function when it is one of the two constructors.
func writebackCtorObject(pass *analysis.Pass, fun ast.Expr) *types.Func {
	var obj types.Object
	switch f := unwrapCtor(fun).(type) {
	case *ast.Ident:
		obj, _ = pass.TypesInfo.Uses[f]
	case *ast.SelectorExpr:
		obj, _ = pass.TypesInfo.Uses[f.Sel]
	}
	fn, ok := obj.(*types.Func)
	if !ok || !ctorNames[fn.Name()] {
		return nil
	}
	pkg := fn.Pkg()
	if pkg == nil || !strings.HasSuffix(pkg.Path(), writebackPkgSuffix) {
		return nil
	}
	return fn
}

// unwrapCtor strips parens and an explicit type instantiation.
func unwrapCtor(fun ast.Expr) ast.Expr {
	for {
		switch f := fun.(type) {
		case *ast.ParenExpr:
			fun = f.X
		case *ast.IndexExpr:
			fun = f.X
		case *ast.IndexListExpr:
			fun = f.X
		default:
			return fun
		}
	}
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}
