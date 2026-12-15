package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The fault-injection seam's own tests (faultinject.go): the selector
// grammar, and that a seeded random run of drop decisions is
// reproducible — the differential test (plan 6.8) logs its seed and must
// be able to replay the same drops.

func TestParseDropFault(t *testing.T) {
	sels, prob, seed := parseDropFault("couldn't save the derivation:5:RoundAttribution, map-geometry-hash:de_dust2, p=0.25, seed=99")
	if prob != 0.25 || seed != 99 {
		t.Fatalf("prob/seed = %v/%d, want 0.25/99", prob, seed)
	}
	want := []dropSelector{
		{tenant: "couldn't save the derivation", key: "5:RoundAttribution"},
		{tenant: "map-geometry-hash", key: "de_dust2"},
	}
	if len(sels) != len(want) {
		t.Fatalf("selectors = %+v, want %+v", sels, want)
	}
	for i, sel := range sels {
		if sel != want[i] {
			t.Errorf("selector %d = %+v, want %+v", i, sel, want[i])
		}
	}
	// A tenant-only selector names every key of that tenant.
	sels, _, _ = parseDropFault("update job progress")
	if len(sels) != 1 || sels[0].tenant != "update job progress" || sels[0].key != "" {
		t.Fatalf("tenant-only selector = %+v", sels)
	}
}

// TestDropFaultSeededSequenceIsReproducible: with p and seed fixed, the
// same sequence of Derived ops yields the same drop decisions — the
// property the differential test relies on to log a seed and replay.
func TestDropFaultSeededSequenceIsReproducible(t *testing.T) {
	const env = "p=0.5,seed=1234"
	sequence := func() []bool {
		t.Helper()
		// Reparse from scratch: the parse cache is keyed by the env
		// string, which is deliberately unchanged here.
		dropFault.mu.Lock()
		dropFault.env = ""
		dropFault.mu.Unlock()
		t.Setenv(testDropEnv, env)
		out := make([]bool, 0, 64)
		for i := 0; i < 64; i++ {
			op := writeback.Derived[any]("tenant", "", nil, struct{}{}, failInjectedApply)
			out = append(out, dropFaultHit(&op))
		}
		return out
	}
	a, b := sequence(), sequence()
	hits := 0
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("drop decision %d differs between runs: %v vs %v", i, a[i], b[i])
		}
		if a[i] {
			hits++
		}
	}
	if hits == 0 || hits == len(a) {
		t.Fatalf("p=0.5 produced %d/%d drops, want a mix", hits, len(a))
	}
	// No switch set: nothing is ever selected.
	dropFault.mu.Lock()
	dropFault.env = ""
	dropFault.mu.Unlock()
	t.Setenv(testDropEnv, "")
	op := writeback.Derived[any]("tenant", "", nil, struct{}{}, failInjectedApply)
	if dropFaultHit(&op) {
		t.Fatal("an empty switch selected an op")
	}
}
