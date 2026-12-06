package elevzone

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The masked from-above march (march.go): stage 1 + the keep predicate,
// then the SAME stage 4 the other runners use. Fixtures are two stacked
// floors over one cell area (the disambiguation signal) beside a single-
// level floor the mask culls — the flag must fire only for the kept,
// stacked area, and one box's region semantics must be the pack format's.
func TestMarchFlagsKeptStackedSurfacesOnly(t *testing.T) {
	stackedLow := floorRect(0, 0, 64, 64, 0)    // cells gx,gy ∈ [0,3]
	stackedHigh := floorRect(0, 0, 64, 64, 300) // 300u apart → two levels
	single := floorRect(128, 128, 192, 192, 0)  // cells gx,gy ∈ [8,11]
	in := Input{Meshes: []source2.Mesh{stackedLow, stackedHigh, single}}

	// Mask: keep only x < 96 — the stacked area, not the single floor.
	keep := func(x, y float64) bool { return x < 96 }
	a, st, err := March(in, keep)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	if st.Cells != 32 {
		t.Errorf("Cells = %d, want 32 (both plates rasterized)", st.Cells)
	}
	if st.Kept != 16 {
		t.Errorf("Kept = %d, want 16 (mask culled the single-level plate)", st.Kept)
	}
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("flagged cells = %d, want 16 (only the kept stacked plate)", len(cells))
	}
	if len(boxes) != 1 {
		t.Fatalf("boxes = %d, want 1 (the stacked plate is one signature)", len(boxes))
	}
	b := boxes[0]
	zMin, zMax := -8.0, 308.0 // pair span ± Headroom
	if b.X != 0 || b.Y != 0 || b.W != 64 || b.H != 64 {
		t.Errorf("box XY = (%g,%g %gx%g), want (0,0 64x64)", b.X, b.Y, b.W, b.H)
	}
	if b.ReferenceZ != 150 || b.Above != 142 || b.Below != 142 {
		t.Errorf("thresholds ref=%g above=%g below=%g, want 150/142/142 (midpoint, half-gap − Headroom)",
			b.ReferenceZ, b.Above, b.Below)
	}
	if b.ZMin == nil || b.ZMax == nil || *b.ZMin != zMin || *b.ZMax != zMax {
		t.Errorf("z scope = %v..%v, want %g..%g (pair ± Headroom)", b.ZMin, b.ZMax, zMin, zMax)
	}
}

// A nil keep predicate keeps every cell — the march with no mask.
func TestMarchNilKeepKeepsEverything(t *testing.T) {
	stackedLow := floorRect(0, 0, 64, 64, 0)
	stackedHigh := floorRect(0, 0, 64, 64, 300)
	single := floorRect(128, 128, 192, 192, 0)
	singleHigh := floorRect(128, 128, 192, 192, 300)
	a, st, err := March(Input{Meshes: []source2.Mesh{stackedLow, stackedHigh, single, singleHigh}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	if st.Cells != 32 || st.Kept != 32 {
		t.Errorf("stats = %d/%d cells/kept, want 32/32", st.Cells, st.Kept)
	}
	_, boxes := a.Ambiguity(DefaultGap, nil)
	if len(boxes) != 2 {
		t.Errorf("boxes = %d, want 2 (both stacked plates flagged, no mask)", len(boxes))
	}
}
