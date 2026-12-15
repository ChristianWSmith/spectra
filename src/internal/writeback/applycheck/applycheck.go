// Package applycheck is the write-back plan's payload rule made
// mechanical (plan 4.4): a writeback op's apply must be a named
// function, never a func literal or a method value, so everything the
// apply uses arrives through the op's payload and nothing mutable is
// captured implicitly at the call site. The writer runs an apply after
// the caller has returned; a captured variable would be whatever it
// became by then, not what was enqueued.
//
// The analyzer runs in `make lint` (via cmd/applycheck) over every
// package in the module.
package applycheck

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// Analyzer rejects a func literal or a method value passed as an
// argument to writeback.Derived or writeback.Durable.
var Analyzer = &analysis.Analyzer{
	Name: "applycheck",
	Doc: "rejects func literals and method values passed to " +
		"writeback.Derived/writeback.Durable\n\n" +
		"A writeback op's apply must be a named function so its inputs " +
		"arrive through the op's payload (plan 4.4): the writer runs the " +
		"apply after the caller has returned, and a closure or a method " +
		"value would carry captured state the payload was supposed to own.",
	Run:      run,
	Requires: []*analysis.Analyzer{inspect.Analyzer},
}

// writebackPkgSuffix matches the constructors' package by suffix so the
// analyzer works both in the real module and on the analysistest
// fixture, whose GOPATH-style import path is just internal/writeback.
const writebackPkgSuffix = "internal/writeback"

// ctorNames are the constructors whose apply argument is checked.
var ctorNames = map[string]bool{"Derived": true, "Durable": true}

func run(pass *analysis.Pass) (any, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	insp.Preorder([]ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node) {
		call := n.(*ast.CallExpr)
		if !isWritebackCtor(pass, call.Fun) {
			return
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
	})
	return nil, nil
}

// isWritebackCtor reports whether fun is a call of writeback.Derived or
// writeback.Durable, resolving through parens and an explicit type
// instantiation (writeback.Derived[T](…)).
func isWritebackCtor(pass *analysis.Pass, fun ast.Expr) bool {
	for {
		switch f := fun.(type) {
		case *ast.ParenExpr:
			fun = f.X
		case *ast.IndexExpr:
			fun = f.X
		case *ast.IndexListExpr:
			fun = f.X
		default:
			goto resolved
		}
	}
resolved:
	var obj types.Object
	switch f := fun.(type) {
	case *ast.Ident:
		obj, _ = pass.TypesInfo.Uses[f]
	case *ast.SelectorExpr:
		obj, _ = pass.TypesInfo.Uses[f.Sel]
	}
	fn, ok := obj.(*types.Func)
	if !ok || !ctorNames[fn.Name()] {
		return false
	}
	pkg := fn.Pkg()
	return pkg != nil && strings.HasSuffix(pkg.Path(), writebackPkgSuffix)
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
