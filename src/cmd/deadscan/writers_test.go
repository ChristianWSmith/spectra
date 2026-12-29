package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// requireGoCommand skips a test that loads a synthetic module the way the
// scanner does: packages.Load runs the go command. Only a machine without go
// on PATH skips (Wine's Windows test runs have none; GitHub's Windows runner
// has it).
func requireGoCommand(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("needs the go command on PATH: %v", err)
	}
}

// syntheticWriters builds a one-package module in a temp directory, loads it
// the way the scanner does, and returns the writer index as field key ->
// sorted writer function names.
func syntheticWriters(t *testing.T, src string) map[string][]string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/syn\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "syn.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := loadScan(dir)
	if err != nil {
		t.Fatalf("loadScan: %v", err)
	}
	out := map[string][]string{}
	for fk, writers := range s.writerIndex() {
		var names []string
		for w := range writers {
			// A writer key is "file:line name"; the name is the function.
			names = append(names, w[strings.LastIndex(w, " ")+1:])
		}
		sort.Strings(names)
		out[fk] = names
	}
	return out
}

// writersOf returns the writer function names of field of the synthetic
// type typ, or nil when no writer was recorded.
func writersOf(t *testing.T, writers map[string][]string, typ, field string) []string {
	t.Helper()
	var found []string
	n := 0
	for fk, ws := range writers {
		if strings.HasSuffix(fk, "."+typ+"."+field) || strings.HasSuffix(fk, typ+"."+field) {
			found = ws
			n++
		}
	}
	if n > 1 {
		t.Fatalf("field %s.%s has %d keys", typ, field, n)
	}
	return found
}

func assertWriters(t *testing.T, writers map[string][]string, typ, field string, want ...string) {
	t.Helper()
	got := writersOf(t, writers, typ, field)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("writers of %s.%s = %v, want %v", typ, field, got, want)
	}
}

// TestWriterIndexLiteralWritesFollowKeys proves the writer rule on a synthetic
// package: a keyed composite literal writes only its keyed fields, an unkeyed
// literal writes every field, and a whole-struct copy (a parameter spilled to
// its stack slot, a store of a zero value, a store of another value through a
// pointer) writes no field of its own.
func TestWriterIndexLiteralWritesFollowKeys(t *testing.T) {
	requireGoCommand(t)
	const src = `package syn

type F struct {
	Keyed   int
	Unkeyed int
	Other   int
}

type Outer struct {
	In  F
	Tag int
}

// buildKeyed writes Keyed only.
func buildKeyed() F { return F{Keyed: 1} }

// buildUnkeyed writes all three fields.
func buildUnkeyed() F { return F{1, 2, 3} }

// setKeyed writes Other through a pointer, keyed.
func setKeyed(p *F) { *p = F{Other: 4} }

// nested writes Outer.In (keyed) and F.Other (inside the nested literal).
func nested() Outer { return Outer{In: F{Other: 5}} }

// spill copies its parameter into an address-taken slot: no field write.
func spill(f F) int { return read(&f) }

func read(p *F) int { return p.Keyed }

// copyFrom stores a parameter through a pointer: no field write of its own.
func copyFrom(p *F, f F) { *p = f }

// zero stores a zero value through a pointer: no keyed field, no write.
func zero(p *F) { *p = F{} }

// direct writes through a field address, the plain case.
func direct(p *F) { p.Unkeyed = 7 }

var sink = []F{buildKeyed(), buildUnkeyed()}

func use() {
	_ = spill(F{})
	copyFrom(&sink[0], F{})
	zero(&sink[0])
	setKeyed(&sink[0])
	_ = nested()
	direct(&sink[0])
}
`
	w := syntheticWriters(t, src)
	assertWriters(t, w, "F", "Keyed", "buildKeyed", "buildUnkeyed")
	assertWriters(t, w, "F", "Unkeyed", "buildUnkeyed", "direct")
	assertWriters(t, w, "F", "Other", "buildUnkeyed", "nested", "setKeyed")
	assertWriters(t, w, "Outer", "In", "nested")
	assertWriters(t, w, "Outer", "Tag")
}

// TestWriterIndexAddressStoredThroughPointer proves that a field whose address
// is taken in production code and stored into memory counts as fed by the
// function that took it, even when the write happens later through the stored
// pointer (a deref store in another function). Passing the address to a call
// is already a write; storing it as a value must be too.
func TestWriterIndexAddressStoredThroughPointer(t *testing.T) {
	requireGoCommand(t)
	const src = `package syn

type Cam struct {
	Yaw   int
	Feet  [3]int
	Pitch int
}

type Slot struct {
	dst *int
}

// bind takes the address of c.Yaw and stores it in a slot: a write to Yaw is
// possible through the slot, so bind is the writer.
func bind(c *Cam, s *Slot) { s.dst = &c.Yaw }

// bindFeet takes the address of an element of the array field c.Feet: the
// element address is the field's address, so bindFeet writes Feet.
func bindFeet(c *Cam, s *Slot) { s.dst = &c.Feet[0] }

// apply writes through the stored pointer.
func apply(s *Slot, v int) { *s.dst = v }

// unrelated takes no field address and writes nothing.
func unrelated(c *Cam) int { return c.Pitch }

func use() {
	var c Cam
	var s Slot
	bind(&c, &s)
	bindFeet(&c, &s)
	apply(&s, 3)
	_ = unrelated(&c)
}
`
	w := syntheticWriters(t, src)
	assertWriters(t, w, "Cam", "Yaw", "bind")
	assertWriters(t, w, "Cam", "Feet", "bindFeet")
	assertWriters(t, w, "Cam", "Pitch")
}
