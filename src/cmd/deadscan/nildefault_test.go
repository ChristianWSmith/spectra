package main

import (
	"go/types"
	"strings"
	"testing"
)

// The synthetic service holds three fields, each written only by a test. The
// clock is read behind a nil check whose nil branch computes a working default,
// so production needs no writer and it must not be reported. The hook is read
// behind a nil check whose nil branch returns an empty result, so no default
// exists and it must be reported. The limit is dereferenced with no check at
// all, and must be reported.
const nilDefaultSrc = `package syn

type Fetcher struct {
	Now   func() int64
	Hook  func() int64
	Limit *int64
}

func clock() int64 { return 7 }

// stamp reads Now; nil selects the default clock.
func (f *Fetcher) stamp() int64 {
	if f.Now != nil {
		return f.Now()
	}
	return clock()
}

// hooked reads Hook; nil returns an empty result, which is no default.
func (f *Fetcher) hooked() int64 {
	if f.Hook != nil {
		return f.Hook()
	}
	return 0
}

// budget reads Limit with no nil check.
func (f *Fetcher) budget() int64 { return *f.Limit }

type Service struct{ f Fetcher }

func (s *Service) Stamp() int64  { return s.f.stamp() }
func (s *Service) Hooked() int64 { return s.f.hooked() }
func (s *Service) Budget() int64 { return s.f.budget() }

func init() {
	var s Service
	_ = s.Stamp()
	_ = s.Hooked()
	_ = s.Budget()
}
`

const nilDefaultTestSrc = `package syn

import "testing"

func TestWriters(t *testing.T) {
	f := &Fetcher{}
	f.Now = func() int64 { return 3 }
	f.Hook = func() int64 { return 4 }
	f.Limit = new(int64)
}
`

// TestUnfedBoundNilDefaultIsNotUnfed proves the feed rule for nil checks: a
// field read behind a nil check whose nil branch supplies a value is not unfed
// when its writer is test-only, while a nil check whose nil branch returns an
// empty result, and an unchecked read, are still reported.
func TestUnfedBoundNilDefaultIsNotUnfed(t *testing.T) {
	requireGoCommand(t)
	dir := writeSynthetic(t, map[string]string{
		"syn.go":      nilDefaultSrc,
		"syn_test.go": nilDefaultTestSrc,
	})
	s, err := loadScan(dir)
	if err != nil {
		t.Fatalf("loadScan: %v", err)
	}
	s.collectRoots()
	s.buildGraphs()
	srcCalled := map[string]bool{}
	pkg := s.plain[0].Types
	ptr := types.NewPointer(pkg.Scope().Lookup("Service").Type())
	for _, name := range []string{"Stamp", "Hooked", "Budget"} {
		fn := s.prog.LookupMethod(ptr, pkg, name)
		if fn == nil {
			t.Fatalf("no method Service.%s", name)
		}
		s.bound["Service."+name] = &boundMethod{name: "Service." + name, fn: fn}
		srcCalled["Service."+name] = true
	}
	lines := s.unfedBound(srcCalled, s.writerIndex())
	want := []string{"Service.Budget ", "Service.Hooked "}
	if len(lines) != len(want) {
		t.Fatalf("unfedBound = %d lines, want %d (the unchecked limit and the empty-result hook): %q", len(lines), len(want), lines)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("unfedBound line %d = %q, want prefix %q", i, lines[i], prefix)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "Service.Stamp ") {
			t.Errorf("nil-default clock reported as unfed: %q", l)
		}
	}
}
