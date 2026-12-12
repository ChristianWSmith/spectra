package thresholds_test

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

var nameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// TestEntryNamesUnique pins that every name is unique and well-formed (SQL-style upper snake case).
func TestEntryNamesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range thresholds.All {
		if !nameRE.MatchString(e.Name) {
			t.Errorf("name %q is not UPPER_SNAKE_CASE", e.Name)
		}
		if seen[e.Name] {
			t.Errorf("duplicate threshold name %q", e.Name)
		}
		seen[e.Name] = true
		if e.Unit == "" || e.Doc == "" || e.Source.Ref == "" {
			t.Errorf("%s: unit, doc and source ref are required", e.Name)
		}
	}
}

// TestGameEntriesCiteCS2 pins that every game-sourced entry cites a CS2.md entry that exists:
// the Ref must open a bold entry, "- **<Ref>", at the start of a line.
func TestGameEntriesCiteCS2(t *testing.T) {
	raw, err := os.ReadFile("../../../CS2.md")
	if err != nil {
		t.Fatalf("read CS2.md: %v", err)
	}
	cs2 := string(raw)
	for _, e := range thresholds.All {
		if e.Source.Kind != thresholds.KindGame {
			continue
		}
		if !strings.Contains(cs2, "\n- **"+e.Source.Ref) {
			t.Errorf("%s: game source %q is not a CS2.md entry", e.Name, e.Source.Ref)
		}
	}
}

// TestAxesAndKindsAreKnown pins the closed vocabularies so a typo cannot hide an entry.
func TestAxesAndKindsAreKnown(t *testing.T) {
	axes := map[string]bool{thresholds.AxisAnalysisRule: true, thresholds.AxisMetricConst: true,
		thresholds.AxisCodeAnalysis: true, thresholds.AxisCodeConst: true}
	kinds := map[string]bool{thresholds.KindGame: true, thresholds.KindResearch: true,
		thresholds.KindOwner: true, thresholds.KindTuning: true}
	for _, e := range thresholds.All {
		if !axes[e.Axis] {
			t.Errorf("%s: unknown axis %q", e.Name, e.Axis)
		}
		if !kinds[e.Source.Kind] {
			t.Errorf("%s: unknown source kind %q", e.Name, e.Source.Kind)
		}
	}
}

// TestGeneratedJSIsCurrent fails when the checked-in frontend module is stale. Regenerate with
// `go generate` in src/internal/thresholds.
func TestGeneratedJSIsCurrent(t *testing.T) {
	got, err := os.ReadFile(thresholds.GeneratedJSPath)
	if err != nil {
		t.Fatalf("read %s: %v", thresholds.GeneratedJSPath, err)
	}
	if !bytes.Equal(got, thresholds.JSModule()) {
		t.Fatalf("%s is stale: run `go generate` in src/internal/thresholds", thresholds.GeneratedJSPath)
	}
}
