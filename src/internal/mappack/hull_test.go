package mappack

import (
	"encoding/binary"
	"math"
	"testing"
)

// planeBlobOf encodes planes the way a vmdl hull stores m_Planes: four
// little-endian float32 values per plane.
func planeBlobOf(planes [][4]float64) []byte {
	b := make([]byte, 0, 16*len(planes))
	for _, p := range planes {
		for _, v := range p {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
		}
	}
	return b
}

// planesInside reports whether p satisfies n·p <= d for every plane.
func planesInside(planes [][4]float64, p [3]float64) bool {
	for _, pl := range planes {
		if pl[0]*p[0]+pl[1]*p[1]+pl[2]*p[2] > pl[3]+1e-6 {
			return false
		}
	}
	return true
}

// boxLocal is the axis-aligned box [-1, 1]^3 in model space.
var boxLocal = [][4]float64{
	{1, 0, 0, 1}, {-1, 0, 0, 1},
	{0, 1, 0, 1}, {0, -1, 0, 1},
	{0, 0, 1, 1}, {0, 0, -1, 1},
}

// prismLocal is a non-box convex prism: the triangle (0,0), (10,0), (0,10) in
// x-y, extruded over z in [0, 5].
var prismLocal = [][4]float64{
	{-1, 0, 0, 0},
	{0, -1, 0, 0},
	{1 / math.Sqrt2, 1 / math.Sqrt2, 0, 10 / math.Sqrt2},
	{0, 0, 1, 5},
	{0, 0, -1, 0},
}

func TestParsePlaneBlob(t *testing.T) {
	got, err := parsePlaneBlob(planeBlobOf(boxLocal))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 || got[0] != boxLocal[0] || got[5] != boxLocal[5] {
		t.Errorf("parsed planes = %v, want the box's six planes", got)
	}
	if _, err := parsePlaneBlob(make([]byte, 20)); err == nil {
		t.Error("20-byte blob: want error, not a whole number of planes")
	}
	if _, err := parsePlaneBlob(nil); err == nil {
		t.Error("empty blob: want error")
	}
}

// TestWorldPlanesContainment: a box and a non-box prism, placed at an origin
// and rotated 90 degrees about Z, contain exactly the points their hull
// contains in world space.
func TestWorldPlanesContainment(t *testing.T) {
	origin := [3]float64{100, 200, 300}
	// Yaw 90: local x maps to world +y, local y to world -x, z is unchanged.
	yaw90 := [3]float64{0, 90, 0}
	ones := [3]float64{1, 1, 1}

	box := worldPlanes(boxLocal, Place{Origin: origin, Angles: yaw90, Scales: ones})
	prism := worldPlanes(prismLocal, Place{Origin: origin, Angles: yaw90, Scales: ones})
	if len(box) != 6 || len(prism) != 5 {
		t.Fatalf("plane counts box=%d prism=%d, want 6 and 5", len(box), len(prism))
	}

	// local (x, y, z) maps to world origin + (-y, x, z).
	world := func(x, y, z float64) [3]float64 {
		return [3]float64{origin[0] - y, origin[1] + x, origin[2] + z}
	}
	cases := []struct {
		name      string
		planes    [][4]float64
		local     [3]float64
		wantInner bool
	}{
		{"box centre", box, [3]float64{0, 0, 0}, true},
		{"box corner inside", box, [3]float64{0.9, -0.9, 0.9}, true},
		{"box outside in x", box, [3]float64{1.5, 0, 0}, false},
		{"box outside in z", box, [3]float64{0, 0, -1.5}, false},
		{"prism inside", prism, [3]float64{1, 1, 2}, true},
		{"prism beyond slant", prism, [3]float64{9, 9, 2}, false},
		{"prism above top", prism, [3]float64{1, 1, 6}, false},
		{"prism below bottom", prism, [3]float64{1, 1, -1}, false},
		{"prism beside origin corner", prism, [3]float64{-1, 1, 2}, false},
	}
	for _, c := range cases {
		w := world(c.local[0], c.local[1], c.local[2])
		if got := planesInside(c.planes, w); got != c.wantInner {
			t.Errorf("%s: inside = %v, want %v (world %v)", c.name, got, c.wantInner, w)
		}
	}
}

// TestWorldPlanesScale: a scaled hull is stretched before rotation, so the
// normals are corrected by the inverse scale.
func TestWorldPlanesScale(t *testing.T) {
	planes := worldPlanes(boxLocal, Place{Scales: [3]float64{2, 1, 1}})
	if !planesInside(planes, [3]float64{1.9, 0, 0}) {
		t.Error("point at local x 0.95 of a 2x box: want inside")
	}
	if planesInside(planes, [3]float64{2.1, 0, 0}) {
		t.Error("point beyond the scaled x face: want outside")
	}
	if planesInside(planes, [3]float64{0, 1.1, 0}) {
		t.Error("unscaled y face still at 1: want outside past 1.1")
	}
}

func TestWorldPlanesZeroScaleHasNoVolume(t *testing.T) {
	if got := worldPlanes(boxLocal, Place{Scales: [3]float64{0, 1, 1}}); got != nil {
		t.Errorf("zero scale planes = %v, want nil", got)
	}
}

// TestHullPlanesOfVMDLPath reads the hull through the vmdl DATA layout the
// extractor walks: m_parts[0].m_rnShape.m_hulls[0].m_Hull.m_Planes.
func TestHullPlanesOfVMDLPath(t *testing.T) {
	root := map[string]any{
		"m_parts": []any{map[string]any{
			"m_rnShape": map[string]any{
				"m_hulls": []any{map[string]any{
					"m_Hull": map[string]any{"m_Planes": planeBlobOf(prismLocal)},
				}},
			},
		}},
	}
	got, err := hullPlanesOf(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Errorf("planes = %d, want 5", len(got))
	}
	if _, err := hullPlanesOf(map[string]any{}); err == nil {
		t.Error("no m_parts: want error")
	}
}

// TestPlaceHullsRealInstall reads the zone hulls of de_mirage, de_dust2 and
// de_inferno from a real CS2 install. Every zone with a model must yield a
// hull of unit normals, and the counts are logged. Skipped without an install.
func TestPlaceHullsRealInstall(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	for _, mapName := range []string{"de_mirage", "de_dust2", "de_inferno"} {
		places, err := EntityPlaces(cs2Dir, mapName)
		if err != nil {
			t.Fatalf("%s: EntityPlaces: %v", mapName, err)
		}
		hulls := PlaceHulls(cs2Dir, mapName, places)
		withModel, withHull, originIn := 0, 0, 0
		for i, p := range places {
			if p.Model == "" {
				continue
			}
			withModel++
			if len(hulls[i].Planes) == 0 {
				t.Errorf("%s %s (%s): no hull", mapName, p.PlaceName, p.Model)
				continue
			}
			withHull++
			if planesInside(hulls[i].Planes, p.Origin) {
				originIn++
			}
			for _, pl := range hulls[i].Planes {
				if n := math.Sqrt(pl[0]*pl[0] + pl[1]*pl[1] + pl[2]*pl[2]); math.Abs(n-1) > 1e-4 {
					t.Errorf("%s %s: normal length %v, want 1", mapName, p.PlaceName, n)
					break
				}
			}
		}
		t.Logf("%s: %d zones, %d with a model, %d with a hull, %d with the origin inside the hull", mapName, len(places), withModel, withHull, originIn)
	}
}
