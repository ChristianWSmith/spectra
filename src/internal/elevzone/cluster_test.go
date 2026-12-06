package elevzone

// Stage-4c clustering pins (cluster.go): the rule (same band, centre
// proximity, single linkage), the recomputed region semantics, the
// verbatim passthrough for a group of one, determinism, and the
// coverage-monotonicity contract (clustering only ever adds XY area, so
// the reference area the output fails to cover can never grow).

import (
	"encoding/json"
	"testing"
)

func fp(v float64) *float64 { return &v }

// clusterBox builds a stage-4-shaped region: scope [z0, z1) with the
// thresholds mergeCells derives from it.
func clusterBox(x, y, w, h, z0, z1 float64) Region {
	return Region{
		X: x, Y: y, W: w, H: h,
		ReferenceZ: (z0 + z1) / 2,
		Above:      (z1-z0)/2 - Headroom,
		Below:      (z1-z0)/2 - Headroom,
		ZMin:       fp(z0), ZMax: fp(z1),
	}
}

func regionsJSON(t *testing.T, rs []Region) string {
	t.Helper()
	b, err := json.Marshal(rs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestClusterRegionsGroupsSameBandNeighbours(t *testing.T) {
	bands := []Band{{ZMin: -495, ZMax: 10000}, {ZMin: -10000, ZMax: -495}}
	// Two Upper boxes whose centres sit one cell apart (≤ ClusterRadius),
	// plus a Lower box between them and a far Upper box.
	near := clusterBox(0, 0, 16, 16, -412, -124)
	near2 := clusterBox(16, 0, 16, 16, -412, -124)
	lower := clusterBox(32, 0, 16, 16, -764, -636)
	far := clusterBox(1024, 0, 16, 16, -412, -124)
	in := []Region{near, near2, lower, far}

	got := ClusterRegions(in, bands, ClusterRadius)
	if len(got) != 3 {
		t.Fatalf("got %d regions, want 3 (pair merged, Lower separate, far separate): %+v",
			len(got), got)
	}
	// The pair became one bounding rectangle with the union's thresholds.
	var merged *Region
	for i := range got {
		if got[i].W == 32 && got[i].H == 16 {
			merged = &got[i]
		}
	}
	if merged == nil {
		t.Fatalf("no 32x16 merged region in %+v", got)
	}
	if merged.X != 0 || merged.Y != 0 {
		t.Errorf("merged origin = (%v,%v), want (0,0)", merged.X, merged.Y)
	}
	if merged.ReferenceZ != -268 {
		t.Errorf("merged reference_z = %v, want -268 (midpoint of the union scope)", merged.ReferenceZ)
	}
	if merged.ZMin == nil || *merged.ZMin != -412 || merged.ZMax == nil || *merged.ZMax != -124 {
		t.Errorf("merged scope = [%v,%v], want [-412,-124)",
			deref(merged.ZMin), deref(merged.ZMax))
	}
	if want := (-124.0 - -412.0)/2 - Headroom; merged.Above != want || merged.Below != want {
		t.Errorf("merged above/below = %v/%v, want %v", merged.Above, merged.Below, want)
	}
	// The Lower box and the far box pass through verbatim.
	if !hasRegion(got, lower) {
		t.Error("Lower-band box was absorbed — band separation violated")
	}
	if !hasRegion(got, far) {
		t.Error("distant box was absorbed — radius violated")
	}
}

func TestClusterRegionsRadiusBoundaryAndBands(t *testing.T) {
	bands := []Band{{ZMin: -495, ZMax: 10000}, {ZMin: -10000, ZMax: -495}}
	a := clusterBox(0, 0, 16, 16, -412, -124)
	// Centres 48 apart: outside 2·CellSize (32), inside 64.
	b := clusterBox(48, 0, 16, 16, -412, -124)
	// Same XY as b, other band.
	c := clusterBox(48, 0, 16, 16, -764, -636)

	if got := ClusterRegions([]Region{a, b}, bands, ClusterRadius); len(got) != 2 {
		t.Errorf("radius boundary: %d regions, want 2 (centres 48 > %v)", len(got), ClusterRadius)
	}
	if got := ClusterRegions([]Region{a, b}, bands, 64); len(got) != 1 {
		t.Errorf("radius 64: %d regions, want 1", len(got))
	}
	if got := ClusterRegions([]Region{a, c}, bands, 64); len(got) != 2 {
		t.Errorf("cross-band: %d regions, want 2 (bands never merge)", len(got))
	}
	// radius 0 disables grouping entirely — the input comes back as-is.
	in := []Region{a, b}
	if got := ClusterRegions(in, bands, 0); len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Errorf("radius 0 changed the list: %+v", got)
	}
}

func TestClusterRegionsDeterministicAndCoverageMonotone(t *testing.T) {
	bands := []Band{{ZMin: -495, ZMax: 10000}, {ZMin: -10000, ZMax: -495}}
	var in []Region
	// A chain of same-band boxes one cell apart (single linkage must walk
	// it) interleaved with a cross-band box.
	for i := 0; i < 24; i++ {
		z0, z1 := -412.0, -124.0
		if i%5 == 0 {
			z0, z1 = -764, -636
		}
		in = append(in, clusterBox(float64(i*16), 0, 16, 16, z0, z1))
	}
	a := ClusterRegions(in, bands, ClusterRadius)
	b := ClusterRegions(in, bands, ClusterRadius)
	if regionsJSON(t, a) != regionsJSON(t, b) {
		t.Error("two runs over the same input differ — clustering is not byte-stable")
	}
	if len(a) >= len(in) {
		t.Errorf("chain did not merge: %d -> %d regions", len(in), len(a))
	}
	// Coverage monotone: every reference rectangle the input failed to
	// cover is still covered (members ⊆ bounding rectangle), so FN never
	// grows for ANY reference.
	refs := []Rect{{X: -100, Y: -50, W: 600, H: 200}, {X: 0, Y: 0, W: 16, H: 16}}
	inRects, outRects := toRects(in), toRects(a)
	for k, ref := range refs {
		fnIn := SymDiff(inRects, []Rect{ref}).FN
		fnOut := SymDiff(outRects, []Rect{ref}).FN
		if fnOut > fnIn {
			t.Errorf("ref %d: FN grew %v -> %v — coverage regressed", k, fnIn, fnOut)
		}
	}
}

func hasRegion(rs []Region, want Region) bool {
	for _, r := range rs {
		if r.X == want.X && r.Y == want.Y && r.W == want.W && r.H == want.H &&
			r.ReferenceZ == want.ReferenceZ {
			return true
		}
	}
	return false
}

func toRects(rs []Region) []Rect {
	out := make([]Rect, len(rs))
	for i, r := range rs {
		out[i] = Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	}
	return out
}
