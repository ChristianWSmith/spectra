package models

import (
	"bytes"
	"os"
	"testing"
)

// TestGeneratedLoadoutJSIsCurrent fails when the checked-in frontend
// loadout sets are stale (the mirror of thresholds'
// TestGeneratedJSIsCurrent): regenerate with `go generate` in
// src/internal/models after changing primaryWeapons/secondaryWeapons.
func TestGeneratedLoadoutJSIsCurrent(t *testing.T) {
	got, err := os.ReadFile(GeneratedLoadoutJSPath)
	if err != nil {
		t.Fatalf("read %s: %v", GeneratedLoadoutJSPath, err)
	}
	if !bytes.Equal(got, LoadoutJSModule()) {
		t.Fatalf("%s is stale: run `go generate` in src/internal/models", GeneratedLoadoutJSPath)
	}
}

// TestLoadoutSplitDisjoint pins the classification's shape at the source:
// a name is never both a primary and a secondary (loadout.test.js pins
// the same against the generated copy).
func TestLoadoutSplitDisjoint(t *testing.T) {
	for n := range primaryWeapons {
		if _, ok := secondaryWeapons[n]; ok {
			t.Errorf("%q is both a primary and a secondary", n)
		}
	}
	if len(primaryWeapons) == 0 || len(secondaryWeapons) == 0 {
		t.Fatal("a side of the split is empty")
	}
}
