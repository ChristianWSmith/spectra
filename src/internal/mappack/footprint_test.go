package mappack

import (
	"math"
	"testing"
)

// boxPlanes returns the six outward planes of an axis-aligned box.
func boxPlanes(x0, x1, y0, y1, z0, z1 float64) [][4]float64 {
	return [][4]float64{
		{1, 0, 0, x1}, {-1, 0, 0, -x0},
		{0, 1, 0, y1}, {0, -1, 0, -y0},
		{0, 0, 1, z1}, {0, 0, -1, -z0},
	}
}

// footprintArea is the shoelace area of a counter-clockwise polygon.
func footprintArea(poly [][2]float64) float64 {
	a := 0.0
	for i := range poly {
		j := (i + 1) % len(poly)
		a += poly[i][0]*poly[j][1] - poly[j][0]*poly[i][1]
	}
	return a / 2
}

func assertCCW(t *testing.T, poly [][2]float64) {
	t.Helper()
	if footprintArea(poly) <= 0 {
		t.Errorf("polygon %v is not counter-clockwise", poly)
	}
}

func TestPlaneFootprintBox(t *testing.T) {
	poly := PlaneFootprint(boxPlanes(10, 30, -5, 5, 100, 200))
	if len(poly) != 4 {
		t.Fatalf("box footprint has %d corners, want 4: %v", len(poly), poly)
	}
	assertCCW(t, poly)
	if got := footprintArea(poly); math.Abs(got-20*10) > 1e-6 {
		t.Errorf("box footprint area = %v, want 200", got)
	}
}

// A tetrahedron with corners at the origin and (2,0,0), (0,2,0), (0,0,2)
// projects to the triangle (0,0), (2,0), (0,2): the sloped face must not
// leak into the footprint as an extra corner.
func TestPlaneFootprintTetrahedron(t *testing.T) {
	s := 1 / math.Sqrt(3)
	planes := [][4]float64{
		{-1, 0, 0, 0},
		{0, -1, 0, 0},
		{0, 0, -1, 0},
		{s, s, s, 2 * s},
	}
	poly := PlaneFootprint(planes)
	if len(poly) != 3 {
		t.Fatalf("tetrahedron footprint has %d corners, want 3: %v", len(poly), poly)
	}
	assertCCW(t, poly)
	if got := footprintArea(poly); math.Abs(got-2) > 1e-6 {
		t.Errorf("tetrahedron footprint area = %v, want 2", got)
	}
}

// A slanted slab (a box sheared up in x) projects to the XY hull of its
// eight corners, which is wider than any single face.
func TestPlaneFootprintSlantedSlab(t *testing.T) {
	// Corners: (0,0,0),(10,0,0),(0,10,0),(10,10,0) at z=0 and the same
	// footprint shifted by +20 in x at z=10. Planes: z in [0,10], y in
	// [0,10], and the two slanted x-bounds through the corner pairs.
	planes := [][4]float64{
		{0, 0, -1, 0},
		{0, 0, 1, 10},
		{0, -1, 0, 0},
		{0, 1, 0, 10},
		// x >= y*2 - ... : the face through (0,0,0),(0,10,0),(20,0,10)
		// has normal (-1,0,2)/√5 and passes through the origin.
		{-1 / math.Sqrt(5), 0, 2 / math.Sqrt(5), 0},
		// Opposite face through (10,0,0),(10,10,0),(30,0,10): normal
		// (1,0,-2)/√5 with d = 10/√5.
		{1 / math.Sqrt(5), 0, -2 / math.Sqrt(5), 10 / math.Sqrt(5)},
	}
	poly := PlaneFootprint(planes)
	if len(poly) != 4 {
		t.Fatalf("slab footprint has %d corners, want 4: %v", len(poly), poly)
	}
	assertCCW(t, poly)
	// Projection: the bottom square x in [0,10] and the top square
	// x in [20,30] (both y in [0,10]); their hull spans x in [0,30], so the
	// footprint is 30 x 10 = 300.
	if got := footprintArea(poly); math.Abs(got-300) > 1e-3 {
		t.Errorf("slab footprint area = %v, want 300", got)
	}
}

func TestPlaneFootprintDegenerate(t *testing.T) {
	if got := PlaneFootprint(nil); got != nil {
		t.Errorf("no planes: got %v, want nil", got)
	}
	// A vertical sliver: x and y are pinned to a single value, so the
	// XY projection is a segment with no area.
	if got := PlaneFootprint(boxPlanes(5, 5, 7, 7, 0, 100)); got != nil {
		t.Errorf("vertical sliver: got %v, want nil", got)
	}
	// Fewer than four planes cannot bound a volume.
	if got := PlaneFootprint([][4]float64{{1, 0, 0, 1}, {-1, 0, 0, 0}, {0, 1, 0, 1}}); got != nil {
		t.Errorf("three planes: got %v, want nil", got)
	}
}

// Coplanar duplicate planes add corners that coincide with existing ones;
// the footprint must not repeat them.
func TestPlaneFootprintDuplicatePlanes(t *testing.T) {
	planes := append(boxPlanes(0, 4, 0, 4, 0, 4), boxPlanes(0, 4, 0, 4, 0, 4)...)
	poly := PlaneFootprint(planes)
	if len(poly) != 4 {
		t.Fatalf("duplicated planes: %d corners, want 4: %v", len(poly), poly)
	}
}
