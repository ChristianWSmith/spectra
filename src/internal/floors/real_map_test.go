package floors_test

import (
	"os"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestBuildNukeFromWorldCol builds the floor map of de_nuke from a worldcol
// cache named by SPECTRA_FLOORS_WORLDCOL and checks the reference counts. It
// is skipped when the variable is unset, so no Valve data is needed to run
// the package tests.
func TestBuildNukeFromWorldCol(t *testing.T) {
	path := os.Getenv("SPECTRA_FLOORS_WORLDCOL")
	if path == "" {
		t.Skip("SPECTRA_FLOORS_WORLDCOL not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	meshes, hulls, err := source2.ReadShapes(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, st, err := floors.Build(floors.Input{Meshes: meshes, Hulls: hulls})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("surfaces=%d standable=%d floors=%d seconds=%.2f", st.Surfaces, st.Standable, st.Floors, st.Seconds)
	if st.Surfaces != 812821 || st.Standable != 669065 || st.Floors != 4467 {
		t.Fatalf("nuke counts surfaces=%d standable=%d floors=%d; want 812821 669065 4467",
			st.Surfaces, st.Standable, st.Floors)
	}
}
