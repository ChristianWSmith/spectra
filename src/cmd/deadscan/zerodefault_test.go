package main

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The synthetic module has two knobs written only by a test. The interval is
// read through a zero-default guard (zero selects the default), so production
// never needs its writer and the field must not be reported. The limit is read
// with no guard, so its test-only writer is a real unfed state and must be
// reported.
const zeroDefaultSrc = `package syn

type Reporter struct {
	interval int64
	limit    int64
	enabled  int64
}

const defaultInterval int64 = 5

// throttle returns the interval; zero selects the default.
func (r *Reporter) throttle() int64 {
	if r.interval > 0 {
		return r.interval
	}
	return defaultInterval
}

// budget reads the limit with no default.
func (r *Reporter) budget() int64 { return r.limit * 2 }

// run is a feature switch with no default: a zero enabled skips the feature,
// and the non-zero branch never reads enabled again.
func (r *Reporter) run() int64 {
	if r.enabled > 0 {
		return 1
	}
	return 0
}

// setInterval, setLimit and setEnabled are writers that only tests reach.
func (r *Reporter) setInterval(d int64) { r.interval = d }
func (r *Reporter) setLimit(v int64)    { r.limit = v }
func (r *Reporter) setEnabled(v int64)  { r.enabled = v }

type Service struct{ rep Reporter }

func (s *Service) Tick() int64   { return s.rep.throttle() }
func (s *Service) Budget() int64 { return s.rep.budget() }
func (s *Service) Run() int64    { return s.rep.run() }

func init() {
	var s Service
	_ = s.Tick()
	_ = s.Budget()
	_ = s.Run()
}
`

const zeroDefaultTestSrc = `package syn

import "testing"

func TestWriters(t *testing.T) {
	var r Reporter
	r.setInterval(3)
	r.setLimit(4)
	r.setEnabled(1)
}
`

// writeSynthetic writes a one-package module with the given files and returns
// its directory.
func writeSynthetic(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/syn\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestUnfedBoundZeroDefaultGuardIsNotUnfed proves the feed rule on a synthetic
// module: a field read only through a zero-default guard is not unfed even
// when its writer is reached only from tests, while an unguarded field with a
// test-only writer is still reported.
func TestUnfedBoundZeroDefaultGuardIsNotUnfed(t *testing.T) {
	requireGoCommand(t)
	dir := writeSynthetic(t, map[string]string{
		"syn.go":      zeroDefaultSrc,
		"syn_test.go": zeroDefaultTestSrc,
	})
	s, err := loadScan(dir)
	if err != nil {
		t.Fatalf("loadScan: %v", err)
	}
	s.collectRoots()
	s.buildGraphs()
	srcCalled := map[string]bool{}
	// The module's own package, as bindService looks methods up: the test
	// variant of the package holds a second copy of each function.
	pkg := s.plain[0].Types
	ptr := types.NewPointer(pkg.Scope().Lookup("Service").Type())
	for _, name := range []string{"Tick", "Budget", "Run"} {
		fn := s.prog.LookupMethod(ptr, pkg, name)
		if fn == nil {
			t.Fatalf("no method Service.%s", name)
		}
		s.bound["Service."+name] = &boundMethod{name: "Service." + name, fn: fn}
		srcCalled["Service."+name] = true
	}
	lines := s.unfedBound(srcCalled, s.writerIndex())
	want := []string{"Service.Budget ", "Service.Run "}
	if len(lines) != len(want) {
		t.Fatalf("unfedBound = %d lines, want %d (the unguarded limit and the feature switch): %q", len(lines), len(want), lines)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("unfedBound line %d = %q, want prefix %q", i, lines[i], prefix)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "Service.Tick ") {
			t.Errorf("zero-default knob reported as unfed: %q", l)
		}
	}
}
