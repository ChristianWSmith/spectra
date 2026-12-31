// Command deadscan is a dead-code scan for the Go module. It never edits
// anything. It prints the full report and exits 1 when a finding is in a
// failing category (see failingCategories). Usage:
//
//	go run ./cmd/deadscan [-js frontend/src,frontend/test] [-root .]
//
// Classification is by reachability, not by name. The module's packages are
// loaded with their test variants and built into SSA; two Rapid Type Analysis
// call graphs (golang.org/x/tools/go/callgraph/rta) are computed, one from
// production roots and one from test roots. Roots:
//
//   - production: main.main of every package main, init and package
//     initializers of module packages, and every exported method of each type
//     passed to application.NewService (the Wails bindings);
//   - test: top-level functions declared in _test.go files and the
//     initializers of test variants.
//
// Each top-level declaration lands in exactly one category:
//
//   - live: reached from production roots (or, for types, vars and consts,
//     referenced from production code). Not listed.
//   - interface-satisfied: a method that satisfies an interface used as a type
//     in production code (types.Implements). Kept even with no direct caller.
//   - test infrastructure: test-only code that exists to feed tests real data:
//     a function that reads a go:embed-backed var (an embedded fixture), a
//     declaration of a package that no production package imports, and the
//     test-only declarations that only such code uses. Listed, not failing.
//   - test-only: not reached from production, reached from tests. Listed with
//     every test call site. A reviewer decides; it is not dead by default.
//   - unreachable: reached from neither root set.
//
// Wails services are checked against the frontend. Calls of the form
// Service.Method( in the -js directories are matched to bound methods. A bound
// method with no frontend caller is listed. A bound method the frontend calls
// is checked by the feed heuristic in frontend.go.
//
// The frontend side (unused modules, imports, declarations, CSS classes) is
// scripts/deadscan.mjs in the frontend directory.
//
// The builtin catalog (builtins.go): a seed metric no shipped source and no
// live metric reads, two seeds whose expanded statements are identical, and
// a builtin report template no surface mounts. A dynamic construction that
// feeds a metric name the scanner cannot enumerate makes a whole prefix
// family a stderr note, never a finding; one that only builds display text
// protects nothing.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

func main() {
	root := flag.String("root", ".", "module root to scan")
	jsDirs := flag.String("js", "", "comma-separated directories searched for Service.Method( calls from the frontend")
	flag.Parse()

	s, err := loadScan(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deadscan:", err)
		os.Exit(1)
	}
	s.collectDecls()
	s.collectRoots()
	s.collectServices()
	s.buildGraphs()
	s.collectUses()
	s.markTestInfra()
	s.testRes = nil // the test call graph is read only while infrastructure is marked
	s.markIfaceSatisfied()
	s.markProdLiterals()
	// Nothing after markProdLiterals reads a syntax tree or the type
	// checker's information: classification and the report work from
	// declarations, reachability and the SSA program. Holding both kept the
	// parsed module alive through the report, where the scan's heap peaked.
	for _, p := range s.pkgs {
		p.Syntax, p.TypesInfo = nil, nil
	}
	b := s.classify()
	failing := s.report(b, readFrontend(strings.Split(*jsDirs, ",")))
	// The builtin catalog sections (dead metrics, duplicates, dead reports)
	// work from the seed rows and the shipped corpora, not the call graph.
	bi := scanBuiltins(*root, strings.Split(*jsDirs, ","))
	failing += bi.print()
	if failing > 0 {
		fmt.Fprintf(os.Stderr, "deadscan: %d finding(s) in failing categories (see the failing list in the report above). Exit 1.\n", failing)
		fmt.Fprintln(os.Stderr, "A flagged item is a candidate, not a verdict. Check it by hand before deleting anything.")
		fmt.Fprintln(os.Stderr, "The rules in this scanner are the only way to clear a finding. Never add an exception list, an allowlist, an ignore entry, a name list, or a special case for a package or a class name.")
		fmt.Fprintln(os.Stderr, "A false positive is a bug in the scanner: fix the scanner with a general rule, never by changing the flagged code.")
		fmt.Fprintln(os.Stderr, "A missed dead item is also a scanner bug: add a general detection rule that proves it.")
		fmt.Fprintln(os.Stderr, "The scanner must not depend on which app it runs in: no names from this repo. A failing scan blocks the full test suite.")
		os.Exit(1)
	}
}

// failingCategories defines what makes the scan exit 1. The categories are:
//   - Go unreachable: no production or test path to the declaration;
//   - Go test-only: reached only from _test.go code;
//   - bound but nothing feeds it: a frontend-called bound method whose state is
//     written only by test code;
//   - bound, dead at the boundary: a bound method with no frontend caller and
//     no test caller.
//
// The builtin catalog findings (builtins.go) are counted beside this result
// in main, and exit 1 the same way.
//
// Interface-satisfied declarations are kept and never fail. Frontend calls to
// names that are not bound are reported but do not fail the scan. A dynamic
// metric family and any state the scanner cannot prove are stderr notes and
// never fail it.
func failingCategories(b buckets, unfed []string, deadBound []string) int {
	return len(b.unreached) + len(b.testOnly) + len(unfed) + len(deadBound)
}

// report prints the report and returns the number of findings in failing
// categories.
func (s *scan) report(b buckets, fe []feSite) int {
	fmt.Printf("== Go summary: %d declarations; live %d; interface-satisfied %d; test infrastructure %d; test-only %d; unreachable %d\n",
		len(s.decls), b.live, len(b.ifaceKept), len(b.infra), len(b.testOnly), len(b.unreached))

	fmt.Printf("\n== Go 1. unreachable: no production or test path (%d)\n", len(b.unreached))
	for _, f := range b.unreached {
		fmt.Printf("%s:%d  %s %s\n", f.d.file, f.d.line, f.d.kind, f.d.name)
	}

	fmt.Printf("\n== Go 1. test-only: reached only from _test.go code, not production; review before deleting (%d)\n", len(b.testOnly))
	for _, f := range b.testOnly {
		fmt.Printf("%s:%d  %s %s\n", f.d.file, f.d.line, f.d.kind, f.d.name)
		for _, c := range f.callers {
			fmt.Printf("      %s\n", c)
		}
		if len(f.callers) == 0 {
			fmt.Println("      (no direct call from a test function; reached through non-test code)")
		}
	}

	fmt.Printf("\n== Go 1. test infrastructure: test-only code that feeds tests real data (an embedded fixture, or a package only tests import) (%d)\n", len(b.infra))
	for _, f := range b.infra {
		fmt.Printf("%s:%d  %s %s\n", f.d.file, f.d.line, f.d.kind, f.d.name)
		for _, c := range f.callers {
			fmt.Printf("      %s\n", c)
		}
	}
	fmt.Printf("\n== Go 1. interface-satisfied: kept although no direct caller is needed (%d)\n", len(b.ifaceKept))
	for _, f := range b.ifaceKept {
		fmt.Printf("%s:%d  %s %s  satisfies %s\n", f.d.file, f.d.line, f.d.kind, f.d.name, strings.Join(f.ifaces, ", "))
	}

	writers := s.writerIndex()
	srcCalled := map[string]bool{}
	testCalled := map[string]bool{}
	for _, c := range fe {
		if c.test {
			testCalled[c.name] = true
		} else {
			srcCalled[c.name] = true
		}
	}

	unfed := s.unfedBound(srcCalled, writers)
	fmt.Printf("\n== Go 1. bound but nothing feeds it: frontend-called, reads state whose only writers are tests (%d)\n", len(unfed))
	for _, l := range unfed {
		fmt.Println(l)
	}

	var noFE, testOnlyBound []string
	names := make([]string, 0, len(s.bound))
	for n := range s.bound {
		names = append(names, n)
	}
	sort.Strings(names)
	goUsed := s.productionReached(srcCalled)
	for _, n := range names {
		bm := s.bound[n]
		if srcCalled[n] || goUsed[bm.fn] {
			continue
		}
		line := fmt.Sprintf("%s:%d  %s", bm.file, bm.line, n)
		if testCalled[n] || (bm.key != "" && s.testSet[bm.key]) {
			testOnlyBound = append(testOnlyBound, line+"  (called by tests only)")
		} else {
			noFE = append(noFE, line)
		}
	}
	fmt.Printf("\n== Go 2. bound methods with no frontend caller and no test caller: dead at the boundary (%d)\n", len(noFE))
	for _, l := range noFE {
		fmt.Println(l)
	}
	fmt.Printf("\n== Go 2. bound methods kept only by tests, no frontend caller (%d)\n", len(testOnlyBound))
	for _, l := range testOnlyBound {
		fmt.Println(l)
	}

	var stale []string
	for _, c := range fe {
		if c.test {
			continue
		}
		if !s.boundTypes[strings.SplitN(c.name, ".", 2)[0]] {
			continue // a service outside the module, e.g. the Wails KV store
		}
		if _, ok := s.bound[c.name]; !ok {
			stale = append(stale, fmt.Sprintf("%s:%d  %s", c.file, c.line, c.name))
		}
	}
	fmt.Printf("\n== Go 2. frontend calls to a module service method that is not bound (%d)\n", len(stale))
	for _, l := range stale {
		fmt.Println(l)
	}
	return failingCategories(b, unfed, noFE)
}
