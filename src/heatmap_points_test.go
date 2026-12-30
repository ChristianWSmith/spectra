package main

import (
	"math"
	"testing"
)

// heatStreamOf is a re-walkable point stream over two fixed populations: the
// extent walk visits ext, the deposit walk visits dep, each in batches of n.
func heatStreamOf(ext, dep []heatPoint, n int) heatStream {
	walk := func(pts []heatPoint, visit func([]heatPoint) error) error {
		for i := 0; i < len(pts); i += n {
			end := min(i+n, len(pts))
			if err := visit(pts[i:end]); err != nil {
				return err
			}
		}
		return nil
	}
	return func(extent bool, visit func([]heatPoint) error) error {
		if extent {
			return walk(ext, visit)
		}
		return walk(dep, visit)
	}
}

// plainPoints is n points on the same grid of world positions, weight w,
// layer 0, subject "100" in round 1 of match 1 with no Z.
func plainPoints(w float64, xs ...float64) []heatPoint {
	pts := make([]heatPoint, 0, len(xs))
	for i, x := range xs {
		pts = append(pts, heatPoint{X: x, Y: float64(i) * 10, Weight: w, MatchID: 1, Round: 1, Subject: "100"})
	}
	return pts
}

var noSides = func(int64, string, int) string { return "" }

// TestRasterPointsArbitraryWeights deposits the source's weight: doubling
// every weight doubles every cell exactly (a power-of-two scale is exact in
// float64), and Samples counts the landed points, not the weight.
func TestRasterPointsArbitraryWeights(t *testing.T) {
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	quarter := plainPoints(0.25, 0, 0, 40)
	half := plainPoints(0.5, 0, 0, 40)
	half[1].Weight = 3.5
	quarter[1].Weight = 1.75
	one, err := rasterPoints(heatStreamOf(quarter, quarter, 2), []string{"w"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	two, err := rasterPoints(heatStreamOf(half, half, 2), []string{"w"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	if one[0].Samples != 3 || two[0].Samples != 3 {
		t.Errorf("samples = %d and %d, want 3 each (landed points, whatever their weight)", one[0].Samples, two[0].Samples)
	}
	for i := range one[0].Cells {
		if two[0].Cells[i] != 2*one[0].Cells[i] {
			t.Fatalf("cell %d = %v, want exactly twice %v", i, two[0].Cells[i], one[0].Cells[i])
		}
	}
	if one[0].Kind != "w" || one[0].Pad != heatmapPad {
		t.Errorf("kind %q pad %v, want the layer kind and the kernel pad", one[0].Kind, one[0].Pad)
	}
}

// TestRasterPointsLayersAreIndependent routes two populations to two layers in
// one walk. Each layer's grid must equal the grid of that population rastered
// alone, bit for bit, and the layers keep their own kinds and samples.
func TestRasterPointsLayersAreIndependent(t *testing.T) {
	a := plainPoints(1, 0, 30, 60)
	b := plainPoints(2, 500, 520)
	b[0].Layer, b[1].Layer = 1, 1
	mixed := append(append([]heatPoint(nil), a...), b...)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	both, err := rasterPoints(heatStreamOf(mixed, mixed, 3), []string{"a", "b"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints two layers: %v", err)
	}
	onlyA, err := rasterPoints(heatStreamOf(a, a, 3), []string{"a"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints a: %v", err)
	}
	bAlone := plainPoints(2, 500, 520) // layer 0: the population rastered as its own grid
	onlyB, err := rasterPoints(heatStreamOf(bAlone, bAlone, 3), []string{"b"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints b: %v", err)
	}
	if goldenHash(both[0]) != goldenHash(onlyA[0]) {
		t.Errorf("layer a differs from the same population rastered alone")
	}
	if goldenHash(both[1]) != goldenHash(onlyB[0]) {
		t.Errorf("layer b differs from the same population rastered alone")
	}
	if both[0].Kind != "a" || both[1].Kind != "b" || both[0].Samples != 3 || both[1].Samples != 2 {
		t.Errorf("layers = (%q,%d) (%q,%d), want (a,3) (b,2)", both[0].Kind, both[0].Samples, both[1].Kind, both[1].Samples)
	}
}

// TestRasterPointsExtentOnlyVersusDepositOnly is the presence split: the
// extent walk sets the bounds from its own subset, the deposit walk sets the
// weights from a superset. A point only in the deposit walk deposits without
// widening the bounds; a point only in the extent walk widens them and deposits
// nothing.
func TestRasterPointsExtentOnlyVersusDepositOnly(t *testing.T) {
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	inExtent := plainPoints(1, 0)
	deposit := plainPoints(1, 0, 200) // 200 deposits but sets no bound (deposit-only)
	grids, err := rasterPoints(heatStreamOf(inExtent, deposit, 1), []string{"p"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	g := grids[0]
	if g.MinX != 0-heatmapPad || g.MaxX != 0+heatmapPad {
		t.Errorf("bounds x [%v,%v], want the extent walk's point 0 ± pad only", g.MinX, g.MaxX)
	}
	if g.Samples != 2 {
		t.Errorf("samples = %d, want 2 (the deposit-only point still deposits)", g.Samples)
	}
	// A deposit beyond the extent walk's bounds lands nowhere and never widens
	// them.
	outside := plainPoints(1, 900)
	grids, err = rasterPoints(heatStreamOf(inExtent, outside, 1), []string{"p"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints outside: %v", err)
	}
	if grids[0].Samples != 0 {
		t.Errorf("samples = %d, want 0 (a deposit outside the extent walk's bounds lands nowhere)", grids[0].Samples)
	}
	// An extent-only point sets the bounds and deposits nothing.
	grids, err = rasterPoints(heatStreamOf(plainPoints(1, 0, 300), plainPoints(1, 0), 1), []string{"p"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints extent-only: %v", err)
	}
	if grids[0].MaxX != 300+heatmapPad || grids[0].Samples != 1 {
		t.Errorf("extent-only point: maxX %v samples %d, want 300+pad and 1", grids[0].MaxX, grids[0].Samples)
	}
}

// TestRasterPointsNoSubjectUnderFilters drops a point with no subject under a
// player list, a single-player selector or a team filter, and keeps it when no
// player-scoped filter is set.
func TestRasterPointsNoSubjectUnderFilters(t *testing.T) {
	pts := plainPoints(1, 0)
	pts[0].Subject = ""
	sideAt := func(int64, string, int) string { return "ct" }
	cases := []struct {
		name string
		f    HeatmapFilter
		want int
	}{
		{"none", HeatmapFilter{RoundFrom: -1, RoundTo: -1}, 1},
		{"player", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "100"}, 0},
		{"list", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"100"}}, 0},
		{"emptyList", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{}}, 0},
		{"team", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}, 0},
	}
	for _, c := range cases {
		grids, err := rasterPoints(heatStreamOf(pts, pts, 1), []string{"p"}, c.f, sideAt)
		if err != nil {
			t.Fatalf("%s: rasterPoints: %v", c.name, err)
		}
		if grids[0].Samples != c.want {
			t.Errorf("%s: samples = %d, want %d", c.name, grids[0].Samples, c.want)
		}
	}
}

// TestRasterPointsTeamFilterNeedsASide keeps a point only when its own match
// resolves its subject to the team at its own round: a point whose round has no
// stored side is dropped, never guessed.
func TestRasterPointsTeamFilterNeedsASide(t *testing.T) {
	pts := plainPoints(1, 0, 10)
	pts[1].Round = 2 // round 2 has no stored side for subject 100
	sideAt := func(matchID int64, steamID string, round int) string {
		if matchID == 1 && steamID == "100" && round == 1 {
			return "ct"
		}
		return ""
	}
	grids, err := rasterPoints(heatStreamOf(pts, pts, 2), []string{"p"},
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}, sideAt)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	if grids[0].Samples != 1 {
		t.Errorf("samples = %d, want 1 (only the round with a stored ct side)", grids[0].Samples)
	}
}

// TestRasterPointsNonFiniteDropped drops a point whose X, Y or weight is NaN or
// infinite, from both walks, so no bound is ever NaN. A NaN Z is an unknown Z:
// it follows IncludeUnknownZ like a missing one.
func TestRasterPointsNonFiniteDropped(t *testing.T) {
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	good := plainPoints(1, 0)
	bad := []heatPoint{
		{X: math.NaN(), Y: 0, Weight: 1, Subject: "100", Round: 1},
		{X: 0, Y: math.Inf(1), Weight: 1, Subject: "100", Round: 1},
		{X: 5, Y: 5, Weight: math.Inf(-1), Subject: "100", Round: 1},
	}
	pts := append(append([]heatPoint(nil), bad...), good...)
	grids, err := rasterPoints(heatStreamOf(pts, pts, 2), []string{"p"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	clean, err := rasterPoints(heatStreamOf(good, good, 2), []string{"p"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints clean: %v", err)
	}
	if goldenHash(grids[0]) != goldenHash(clean[0]) {
		t.Errorf("non-finite points changed the grid; they must be dropped")
	}

	zNaN := plainPoints(1, 0)
	zNaN[0].Z, zNaN[0].HasZ = math.NaN(), true
	band := HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(100)}
	if g, _ := rasterPoints(heatStreamOf(zNaN, zNaN, 1), []string{"p"}, band, noSides); g[0].Samples != 0 {
		t.Errorf("NaN z under a band without IncludeUnknownZ: samples %d, want 0", g[0].Samples)
	}
	band.IncludeUnknownZ = true
	if g, _ := rasterPoints(heatStreamOf(zNaN, zNaN, 1), []string{"p"}, band, noSides); g[0].Samples != 1 {
		t.Errorf("NaN z with IncludeUnknownZ: samples %d, want 1", g[0].Samples)
	}
}

// TestRasterPointsEmptyStream yields the empty grid per layer: the kind, the
// wire shape, zero bounds and Max, and no error.
func TestRasterPointsEmptyStream(t *testing.T) {
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	grids, err := rasterPoints(heatStreamOf(nil, nil, 4), []string{"x", "y"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	if len(grids) != 2 {
		t.Fatalf("grids = %d, want one per layer (2)", len(grids))
	}
	for i, g := range grids {
		if g.Kind != []string{"x", "y"}[i] || g.Samples != 0 || g.Max != 0 || g.MinX != 0 || g.MaxX != 0 ||
			g.W != heatmapGridSide || g.H != heatmapGridSide || g.Pad != heatmapPad ||
			len(g.Cells) != heatmapGridSide*heatmapGridSide {
			t.Errorf("layer %d empty grid = %+v, want the zero-extent empty raster", i, g)
		}
	}
}

// TestRasterPointsNoExtentSkipsDepositWalk: with nothing admitted in the extent
// walk the deposit walk never runs (pooled presence would reload every sidecar).
func TestRasterPointsNoExtentSkipsDepositWalk(t *testing.T) {
	f := HeatmapFilter{RoundFrom: 5, RoundTo: -1}
	pts := plainPoints(1, 0, 40)
	inner := heatStreamOf(pts, pts, 2)
	deposits := 0
	stream := func(extent bool, visit func([]heatPoint) error) error {
		if !extent {
			deposits++
		}
		return inner(extent, visit)
	}
	grids, err := rasterPoints(stream, []string{"x"}, f, noSides)
	if err != nil {
		t.Fatalf("rasterPoints: %v", err)
	}
	if deposits != 0 || grids[0].Samples != 0 {
		t.Errorf("deposit walks = %d, samples = %d, want 0 and 0", deposits, grids[0].Samples)
	}
}
