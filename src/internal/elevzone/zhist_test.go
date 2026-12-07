package elevzone

import (
	"math"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The z-histogram (stage 3.4, zhist.go): one area-weighted histogram of
// walkable surface over z per map — peaks are the global planes, valleys
// the band boundaries — feeding ONE level rule (splitLevelClusters) that
// Ambiguity and the island cull both consume. Pins: the derived stats on
// a controlled fixture, the valley-straddle cut (surfaces within the gap
// that the histogram still splits), the half-open boundary convention,
// and the no-structure no-op (byte-identical stage 4).

// zhistFixture is a five-plane map: a dominant ground, two mid levels, a
// roof, and — apart from the rest — a two-plate stack whose z's sit
// INSIDE one DefaultGap on either side of the valley between the ground
// band and the mid band (150 < 162.5 < 175). Bin masses are chosen so
// the MAD threshold keeps the valley bin below full while both
// neighbouring planes pass (the numbers asserted in the first test).
func zhistFixture() Input {
	return Input{Meshes: []source2.Mesh{
		floorRect(0, 0, 1024, 1024, 0),    // ground  — 4096 cells, bin 0
		floorRect(0, 0, 256, 256, 100),    // mid low — 256 cells, bin 1
		floorRect(0, 0, 512, 512, 200),    // mid high — 1024 cells, bin 3
		floorRect(0, 0, 512, 512, 600),    // roof    — 1024 cells, bin 9
		floorRect(2048, 0, 2112, 64, 150), // stack lo — 16 cells, bin 2
		floorRect(2048, 0, 2112, 64, 175), // stack hi — 16 cells, bin 2
	}}
}

// stackFlagged reports whether any cell in the stack's footprint
// (gx 128..131, gy 0..3) contributes a pair.
func stackFlagged(cells []AmbCell) int {
	n := 0
	for _, c := range cells {
		if c.GX >= 128 && c.GX <= 131 && c.GY >= 0 && c.GY <= 3 && len(c.Pairs) > 0 {
			n++
		}
	}
	return n
}

// The histogram's structure on the fixture: area mass over DefaultGap
// bins, the MAD full-bin threshold, three components (ground+low-mid are
// one component, the valley bin below full), their valley boundaries and
// peak centres — the exact partition the seam cuts at.
func TestZHistogramBandsAndPeaks(t *testing.T) {
	a, _, err := March(zhistFixture(), nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	stats := a.BuildZBands()
	if stats.Surfaces != 6432 {
		t.Errorf("Surfaces = %d, want 6432 (every counted plane instance)", stats.Surfaces)
	}
	if stats.Bins != 10 {
		t.Errorf("Bins = %d, want 10 (z 0..600 at DefaultGap 65)", stats.Bins)
	}
	if stats.Full != 4 {
		t.Errorf("Full = %d, want 4 (bins 0,1,3,9 over the MAD threshold)", stats.Full)
	}
	if stats.Bands != 3 {
		t.Errorf("Bands = %d, want 3 (connected components of full bins)", stats.Bands)
	}
	wantBounds := []float64{162.5, 292.5}
	if !reflect.DeepEqual(stats.Bounds, wantBounds) {
		t.Errorf("Bounds = %v, want %v (valley-bin centres)", stats.Bounds, wantBounds)
	}
	wantPeaks := []float64{32.5, 227.5, 617.5}
	if !reflect.DeepEqual(stats.Peaks, wantPeaks) {
		t.Errorf("Peaks = %v, want %v (peak-bin centres)", stats.Peaks, wantPeaks)
	}
	if got := a.ZBandStats(); !reflect.DeepEqual(got.Bounds, wantBounds) {
		t.Errorf("ZBandStats().Bounds = %v, want %v (stored audit)", got.Bounds, wantBounds)
	}
	if !(stats.Threshold > 8192 && stats.Threshold < 65536) {
		t.Errorf("Threshold = %v, want (8192, 65536) — valley bin below it, the low mid level above", stats.Threshold)
	}
}

// The seam: the stack's two plates are 25u apart (inside the gap — one
// cluster today) but straddle the histogram's valley at 162.5, so with
// the partition the cell splits and flags; without it (or before
// BuildZBands) it never does. Every other cell's flags are untouched —
// the seam only ever adds the valley cut.
func TestZHistogramSeamSplitsValleyStraddle(t *testing.T) {
	a, _, err := March(zhistFixture(), nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	before, _ := a.Ambiguity(DefaultGap, nil)
	if n := stackFlagged(before); n != 0 {
		t.Fatalf("stack cells flagged before the histogram = %d, want 0", n)
	}
	a.BuildZBands()
	after, _ := a.Ambiguity(DefaultGap, nil)
	if n := stackFlagged(after); n != 16 {
		t.Errorf("stack cells flagged after the histogram = %d, want 16 (one per stack cell)", n)
	}
	if len(after) != len(before)+16 {
		t.Errorf("flagged cells %d → %d, want +%d (the valley cut only)", len(before), len(after), 16)
	}
	for _, c := range after {
		if c.GX == 128 && c.GY == 0 {
			if !reflect.DeepEqual(c.Z, []int{150, 175}) || !reflect.DeepEqual(c.Pairs, [][2]int{{150, 175}}) {
				t.Errorf("stack cell levels/pairs = %v/%v, want [150 175]/[[150 175]]", c.Z, c.Pairs)
			}
			return
		}
	}
	t.Fatal("stack cell (128,0) not flagged after the histogram")
}

// The no-structure pin: a map whose histogram resolves to no band (the
// MAD threshold passes no bin) keeps nil bounds and stage 4 is
// byte-identical — H changes nothing there, exactly as a map run without
// the flag.
func TestZHistogramNoStructuresNoOp(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		floorRect(0, 0, 256, 256, 0),
		floorRect(0, 0, 256, 256, 100),
	}}
	a, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	cellsBefore, boxesBefore := a.Ambiguity(DefaultGap, nil)
	stats := a.BuildZBands()
	if stats.Bands > 1 {
		t.Fatalf("Bands = %d, want ≤1 (the threshold passes no bin here)", stats.Bands)
	}
	if len(a.zBounds) != 0 {
		t.Fatalf("zBounds = %v, want nil (no partition stored)", a.zBounds)
	}
	cellsAfter, boxesAfter := a.Ambiguity(DefaultGap, nil)
	if !reflect.DeepEqual(cellsBefore, cellsAfter) {
		t.Error("flagged cells changed with no band structure")
	}
	if !reflect.DeepEqual(boxesBefore, boxesAfter) {
		t.Error("boxes changed with no band structure (byte-identity pin)")
	}
}

// The seam rule itself, one canonical split: bounds add a cut at a band
// boundary and never remove the gap cut; nil bounds are the island-cull
// wave's behavior; a boundary value belongs to the band above it.
func TestSplitLevelClustersSeam(t *testing.T) {
	bounds := []float64{162.5, 292.5}
	cases := []struct {
		name   string
		zs     []float64
		bounds []float64
		want   [][]float64
	}{
		{"nil bounds chains the straddle", []float64{150, 175}, nil,
			[][]float64{{150, 175}}},
		{"valley cuts the straddle", []float64{150, 175}, bounds,
			[][]float64{{150}, {175}}},
		{"gap still cuts inside one band", []float64{0, 100}, bounds,
			[][]float64{{0}, {100}}},
		{"boundary value belongs above", []float64{162.4, 162.5}, bounds,
			[][]float64{{162.4}, {162.5}}},
		{"one band, no cut", []float64{150, 160, 170}, []float64{400},
			[][]float64{{150, 160, 170}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitLevelClusters(tc.zs, DefaultGap, tc.bounds)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("splitLevelClusters(%v, %d, %v) = %v, want %v",
					tc.zs, DefaultGap, tc.bounds, got, tc.want)
			}
		})
	}
	if bandOfZ(162.4, bounds) != 0 || bandOfZ(162.5, bounds) != 1 {
		t.Errorf("bandOfZ at the boundary = %d/%d, want 0/1 (half-open, bands.go)",
			bandOfZ(162.4, bounds), bandOfZ(162.5, bounds))
	}
	if bandOfZ(-1e9, bounds) != 0 || bandOfZ(1e9, bounds) != len(bounds) {
		t.Error("outer bands must extend to ±Inf (every z assigned)")
	}
	if got := splitLevelClusters(nil, DefaultGap, bounds); got != nil {
		t.Errorf("empty input = %v, want nil", got)
	}
	if math.IsNaN(binCentre(0)) {
		t.Error("binCentre NaN")
	}
}
