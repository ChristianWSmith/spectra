package elevzone

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The side-view diagnostic reads (marchdiag.go): the raw per-cell surface
// stack with hull/mesh provenance, and the stage-2 placement rule for
// standability. Fixtures are the stacked-plate pair from march_test.go plus
// a low ceiling — an open floor is standable, the floor under the ceiling
// plate is not (the crouch probe [z+StepHeight, z+CrouchHeight] hits it).
func TestDiagCellSurfacesAndStandable(t *testing.T) {
	low := floorRect(0, 0, 64, 64, 0)
	high := floorRect(0, 0, 64, 64, 300)
	ceiling := floorRect(128, 192, 192, 256, 40) // floor at 0 is below it
	in := Input{Meshes: []source2.Mesh{low, high, ceiling}}
	a, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	// Cell (0,0) holds both plates: z descending, mesh provenance.
	zs, hull, ok := a.DiagCellSurfaces(0, 0)
	if !ok {
		t.Fatalf("DiagCellSurfaces(0,0): not found")
	}
	if len(zs) != 2 || zs[0] != 300 || zs[1] != 0 {
		t.Errorf("surfaces = %v, want [300 0] (descending)", zs)
	}
	if hull[0] || hull[1] {
		t.Errorf("hull = %v, want both false (mesh plates)", hull)
	}
	// A cell with no walkable surface: reported absent, never fabricated.
	if _, _, ok := a.DiagCellSurfaces(50, 50); ok {
		t.Errorf("DiagCellSurfaces(50,50): found, want absent")
	}
	// Open floors are standable at both placements; the floor under the
	// ceiling plate has no crouch clearance and is not.
	if !a.DiagStandable(32, 32, 0) {
		t.Errorf("DiagStandable open floor: false, want true")
	}
	if !a.DiagStandable(32, 32, 300) {
		t.Errorf("DiagStandable upper plate: false, want true")
	}
	if a.DiagStandable(160, 224, 0) {
		t.Errorf("DiagStandable floor under ceiling: true, want false")
	}
	if !a.DiagStandable(160, 224, 40) {
		t.Errorf("DiagStandable ceiling top: false, want true")
	}
}
