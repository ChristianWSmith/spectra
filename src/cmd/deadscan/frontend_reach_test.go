package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The synthetic Wails service has four exported methods. Viaval is handed to a
// registry as a method value from a function main calls, so Go uses it. Outer
// is a frontend-called method that calls Inner, so Inner is used through a
// reached bound method. Testonly is called only by a test, and Deadm has no
// caller at all: both must stay flagged.
const reachAppSrc = `package application

func NewService(s any) int { return 0 }
`

const reachSynSrc = `package syn

type Svc struct{}

var registry []func() int

func register(f func() int) { registry = append(registry, f) }

// Start hands a method value to the registry; no call edge reaches Viaval.
func Start() {
	var s Svc
	register(s.Viaval)
}

func (s *Svc) Viaval() int { return 1 }

func (s *Svc) Outer() int { return s.Inner() }

func (s *Svc) Inner() int { return 2 }

func (s *Svc) Testonly() int { return 3 }

func (s *Svc) Deadm() int { return 4 }
`

const reachMainSrc = `package main

import (
	"example.com/syn/syn"
	"example.com/syn/wails/v3/pkg/application"
)

func main() {
	application.NewService(&syn.Svc{})
	syn.Start()
}
`

const reachTestSrc = `package syn

import "testing"

func TestTestonly(t *testing.T) {
	var s Svc
	if s.Testonly() != 3 {
		t.Fatal()
	}
	if s.Inner() != 2 {
		t.Fatal()
	}
}
`

// TestProductionReachedKeepsGoUsedBoundMethods proves the rule of the bound
// method check: a bound method that production code uses through a method value
// or through a frontend-called bound method is not reported, while a bound
// method only tests call, and a bound method nothing calls, are still reported.
func TestProductionReachedKeepsGoUsedBoundMethods(t *testing.T) {
	requireGoCommand(t)
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":                          "module example.com/syn\n\ngo 1.22\n",
		"main.go":                         reachMainSrc,
		"syn/syn.go":                      reachSynSrc,
		"syn/syn_test.go":                 reachTestSrc,
		"wails/v3/pkg/application/app.go": reachAppSrc,
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := loadScan(dir)
	if err != nil {
		t.Fatalf("loadScan: %v", err)
	}
	s.collectDecls()
	s.collectRoots()
	s.collectServices()
	s.buildGraphs()
	for _, name := range []string{"Svc.Viaval", "Svc.Outer", "Svc.Inner", "Svc.Testonly", "Svc.Deadm"} {
		if s.bound[name] == nil {
			t.Fatalf("%s is not bound", name)
		}
	}
	srcCalled := map[string]bool{"Svc.Outer": true}
	goUsed := s.productionReached(srcCalled)
	var flagged []string
	for name, bm := range s.bound {
		if !srcCalled[name] && !goUsed[bm.fn] {
			flagged = append(flagged, name)
		}
	}
	want := map[string]bool{"Svc.Testonly": true, "Svc.Deadm": true}
	if len(flagged) != len(want) {
		t.Fatalf("flagged = %v, want Svc.Testonly and Svc.Deadm", flagged)
	}
	for _, name := range flagged {
		if !want[name] {
			t.Errorf("%s flagged, want it kept by Go", name)
		}
	}
}
