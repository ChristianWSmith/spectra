package mappack

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/zoneoracle"
)

// boxPlace is an axis-aligned box zone named name, with its hull planes and XY footprint as the
// extractor builds them.
func boxPlace(name string, x0, x1, y0, y1, z0, z1 float64) packPlace {
	planes := [][4]float64{
		{1, 0, 0, x1}, {-1, 0, 0, -x0},
		{0, 1, 0, y1}, {0, -1, 0, -y0},
		{0, 0, 1, z1}, {0, 0, -1, -z0},
	}
	return packPlace{
		Name:      name,
		Label:     name,
		Planes:    planes,
		Centroid:  [3]float64{(x0 + x1) / 2, (y0 + y1) / 2, (z0 + z1) / 2},
		Footprint: PlaneFootprint(planes),
	}
}

func TestHullFacePlanesCube(t *testing.T) {
	var pts [][3]float64
	for _, x := range []float64{0, 2} {
		for _, y := range []float64{0, 2} {
			for _, z := range []float64{0, 2} {
				pts = append(pts, [3]float64{x, y, z})
			}
		}
	}
	// Repeated corners must not change the result.
	pts = append(pts, pts[0], pts[7])
	planes, ok := hullFacePlanes(pts)
	if !ok || len(planes) != 6 {
		t.Fatalf("cube: ok=%v planes=%d, want 6 face planes", ok, len(planes))
	}
	for _, p := range pts {
		if !planesInside(planes, p) {
			t.Errorf("corner %v outside its own hull", p)
		}
	}
	if planesInside(planes, [3]float64{2.5, 1, 1}) {
		t.Error("point beyond the +x face counted inside")
	}
}

func TestHullFacePlanesTetra(t *testing.T) {
	pts := [][3]float64{{0, 0, 0}, {4, 0, 0}, {0, 4, 0}, {0, 0, 4}}
	planes, ok := hullFacePlanes(pts)
	if !ok || len(planes) != 4 {
		t.Fatalf("tetrahedron: ok=%v planes=%d, want 4", ok, len(planes))
	}
	if !planesInside(planes, [3]float64{1, 1, 1}) || planesInside(planes, [3]float64{3, 3, 3}) {
		t.Error("tetrahedron planes do not bound the tetrahedron")
	}
}

func TestHullFacePlanesDegenerate(t *testing.T) {
	cases := map[string][][3]float64{
		"empty":     nil,
		"one":       {{1, 2, 3}},
		"three":     {{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
		"coplanar":  {{0, 0, 5}, {4, 0, 5}, {0, 4, 5}, {4, 4, 5}, {2, 2, 5}},
		"collinear": {{0, 0, 0}, {1, 1, 1}, {2, 2, 2}, {3, 3, 3}},
	}
	for name, pts := range cases {
		if _, ok := hullFacePlanes(pts); ok {
			t.Errorf("%s: got a hull, want none", name)
		}
	}
}

func TestMergeTouchingBoxesIntoOneConvexZone(t *testing.T) {
	a := boxPlace("site", 0, 100, 0, 100, 0, 100)
	b := boxPlace("site", 100, 200, 0, 100, 0, 100)
	out := MergeSameName([]packPlace{a, b})
	if len(out) != 1 {
		t.Fatalf("touching same-name boxes: %d zones, want 1", len(out))
	}
	m := out[0]
	if len(m.Planes) != 6 {
		t.Errorf("merged box has %d planes, want 6", len(m.Planes))
	}
	for _, p := range append(corners(a), corners(b)...) {
		if !planesInside(m.Planes, p) {
			t.Errorf("merged zone misses piece corner %v", p)
		}
	}
	zones, _ := ZonesFromPlaces(out)
	z := 50.0
	for _, pt := range [][2]float64{{50, 50}, {150, 50}} {
		if i, ok := zoneoracle.ZoneAt(zones, pt[0], pt[1], &z); !ok || i != 0 {
			t.Errorf("ZoneAt(%v) = %d, %v; want the merged zone", pt, i, ok)
		}
	}
}

func TestMergeRefusesHullCoveringOtherName(t *testing.T) {
	tall := boxPlace("a", 0, 100, 0, 300, 0, 100)
	arm := boxPlace("a", 100, 300, 0, 50, 0, 100)
	// The hull of tall and arm cuts the empty corner at (150..250, 100..200); this zone sits there.
	other := boxPlace("b", 150, 250, 100, 200, 0, 100)
	out := MergeSameName([]packPlace{tall, arm, other})
	if n := countName(out, "a"); n != 2 {
		t.Errorf("L-shape whose hull covers zone b: %d zones named a, want 2", n)
	}
}

func TestMergeLShapeWithNoOtherNameIsOneConvexZone(t *testing.T) {
	tall := boxPlace("a", 0, 100, 0, 300, 0, 100)
	arm := boxPlace("a", 100, 300, 0, 50, 0, 100)
	out := MergeSameName([]packPlace{tall, arm})
	if len(out) != 1 {
		t.Fatalf("L-shape with no other name in its hull: %d zones, want 1", len(out))
	}
	for _, p := range append(corners(tall), corners(arm)...) {
		if !planesInside(out[0].Planes, p) {
			t.Errorf("merged L misses piece corner %v", p)
		}
	}
	if !planesInside(out[0].Planes, [3]float64{200, 25, 50}) {
		t.Error("the arm's interior is outside the merged hull")
	}
}

func TestMergeKeepsZonesOnOtherFloorsApart(t *testing.T) {
	low := boxPlace("site", 0, 100, 0, 100, 0, 100)
	high := boxPlace("site", 100, 200, 0, 100, 300, 400)
	if out := MergeSameName([]packPlace{low, high}); len(out) != 2 {
		t.Errorf("pieces on different floors: %d zones, want 2", len(out))
	}
}

func TestMergeDeterministicAcrossInputOrder(t *testing.T) {
	a := boxPlace("x", 0, 100, 0, 100, 0, 100)
	b := boxPlace("x", 100, 200, 0, 100, 0, 100)
	c := boxPlace("y", 400, 500, 400, 500, 0, 100)
	d := boxPlace("x", 200, 300, 0, 100, 0, 100)
	first, _ := json.Marshal(MergeSameName([]packPlace{a, b, c, d}))
	second, _ := json.Marshal(MergeSameName([]packPlace{d, c, b, a}))
	if string(first) != string(second) {
		t.Errorf("output depends on input order:\n%s\n%s", first, second)
	}
}

func TestConvexMinusAndIntersect(t *testing.T) {
	sq := [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}
	half := [][2]float64{{5, 0}, {15, 0}, {15, 10}, {5, 10}}
	if got := polyArea2(convexIntersect(sq, half)); math.Abs(got-50) > 1e-9 {
		t.Errorf("intersect area = %v, want 50", got)
	}
	var area float64
	for _, p := range convexMinus(sq, half) {
		area += polyArea2(p)
	}
	if math.Abs(area-50) > 1e-9 {
		t.Errorf("minus area = %v, want 50", area)
	}
}

func corners(p packPlace) [][3]float64 {
	return models.HullVertices(p.Planes)
}

func countName(ps []packPlace, name string) int {
	n := 0
	for _, p := range ps {
		if p.Name == name {
			n++
		}
	}
	return n
}
