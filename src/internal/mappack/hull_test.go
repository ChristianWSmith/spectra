package mappack

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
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

// zonePhysStructure reports how many parts and hulls one zone model's PHYS
// block holds — the structure hullObjectOf walks (m_parts[0] … m_hulls[0]).
// hasPHYS is false when the model carries no PHYS block at all.
func zonePhysStructure(t *testing.T, v resourceReader, model string) (parts, hulls int, hasPHYS bool) {
	t.Helper()
	data, found, err := v.read(model + "_c")
	if err != nil || !found {
		t.Fatalf("%s: read: found=%v err=%v", model, found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		t.Fatalf("%s: parse: %v", model, err)
	}
	d, ok := source2.FindBlock(blocks, "PHYS")
	if !ok {
		return 0, 0, false
	}
	kv, err := source2.Decode(d)
	if err != nil {
		t.Fatalf("%s: decode: %v", model, err)
	}
	root, _ := kv.Root.(map[string]any)
	if ps, ok := root["m_parts"].([]any); ok {
		parts = len(ps)
	}
	hs, _, err := source2.PhysicsShapes(kv)
	if err != nil {
		t.Fatalf("%s: PhysicsShapes: %v", model, err)
	}
	return parts, len(hs), true
}

// TestZoneModelPhysicsStructureRealInstall inspects the PHYS structure of
// every zone model on three real maps. hullObjectOf reads only
// m_parts[0].m_rnShape.m_hulls[0], so this pins the source-data reality
// that choice rests on: every zone model must be a single part with a
// single hull (and carry a PHYS block at all). Skipped without an install.
func TestZoneModelPhysicsStructureRealInstall(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	for _, mapName := range []string{"de_mirage", "de_dust2", "de_inferno"} {
		places, err := EntityPlaces(cs2Dir, mapName)
		if err != nil {
			t.Fatalf("%s: EntityPlaces: %v", mapName, err)
		}
		mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
		if err != nil {
			t.Fatalf("%s: open map vpk: %v", mapName, err)
		}
		shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
		if err != nil {
			mv.close()
			t.Fatalf("open pak01: %v", err)
		}
		v := chainedVPK{mv, shared}
		seen := map[string]bool{}
		for _, p := range places {
			if p.Model == "" || !strings.HasSuffix(p.Model, ".vmdl") || seen[p.Model] {
				continue
			}
			seen[p.Model] = true
			parts, hulls, hasPHYS := zonePhysStructure(t, v, p.Model)
			t.Logf("%s %s: parts=%d hulls=%d phys=%v", mapName, p.Model, parts, hulls, hasPHYS)
			switch {
			case !hasPHYS:
				t.Errorf("%s %s: no PHYS block (PlaceHulls would find no hull)", mapName, p.Model)
			case parts != 1 || hulls != 1:
				t.Errorf("%s %s: %d part(s), %d hull(s) — hullObjectOf reads only m_parts[0].m_hulls[0]",
					mapName, p.Model, parts, hulls)
			}
		}
		mv.close()
		shared.close()
	}
}

// TestPlaceHullsFailsLoudly pins the error paths: a missing archive, or a
// zone model that cannot be read, is an error — never an empty hull list
// shipped as success (the extraction fails that map's pack).
func TestPlaceHullsFailsLoudly(t *testing.T) {
	if _, err := PlaceHulls(t.TempDir(), "de_missing", nil); err == nil {
		t.Error("no map vpk: want an error, not an empty hull list")
	}

	// Both archives open; the zone's model simply is not in them.
	cs2 := t.TempDir()
	maps := filepath.Join(cs2, "maps")
	if err := os.MkdirAll(maps, 0o755); err != nil {
		t.Fatal(err)
	}
	mapDir := buildVPK(t, maps, map[string][]byte{"entities/keep.txt": []byte("x")})
	if err := os.Rename(mapDir, filepath.Join(maps, "de_test.vpk")); err != nil {
		t.Fatal(err)
	}
	buildVPK(t, cs2, map[string][]byte{"shared/keep.txt": []byte("y")})
	places := []Place{{PlaceName: "BombsiteA", Model: "models/not_there.vmdl", Scales: [3]float64{1, 1, 1}}}
	if _, err := PlaceHulls(cs2, "de_test", places); err == nil {
		t.Error("unreadable zone model: want an error, not an empty hull")
	}
}

// TestWorldPointAppliesTheFullTransform: the zone centroid moves through the
// place's rotation and scale, the way the hull's planes and vertices do, and
// is origin + local under an identity placement (what it always wrote).
func TestWorldPointAppliesTheFullTransform(t *testing.T) {
	origin := [3]float64{100, 200, 300}
	ones := [3]float64{1, 1, 1}
	if got := worldPoint([3]float64{1, 2, 3}, Place{Origin: origin, Scales: ones}); got != [3]float64{101, 202, 303} {
		t.Errorf("identity placement: centroid = %v, want origin + local", got)
	}
	// Yaw 90 maps local x to world +y (the same convention TestWorldPlanesContainment
	// pins); the scale doubles local x first.
	got := worldPoint([3]float64{1, 0, 0}, Place{Origin: origin, Angles: [3]float64{0, 90, 0}, Scales: [3]float64{2, 1, 1}})
	if want := [3]float64{100, 202, 300}; !close3(got, want, 1e-9) {
		t.Errorf("rotated + scaled centroid = %v, want %v", got, want)
	}
}

// TestWorldPointMatchesTransformMesh pins the centroid's transform to the one
// the hull's vertices get: world = origin + R·(s⊙p) in both, so a centroid
// can never drift from its hull.
func TestWorldPointMatchesTransformMesh(t *testing.T) {
	places := []Place{
		{Origin: [3]float64{10, -20, 30}, Scales: [3]float64{1, 1, 1}},
		{Origin: [3]float64{10, -20, 30}, Angles: [3]float64{0, 90, 0}, Scales: [3]float64{1, 1, 1}},
		{Origin: [3]float64{-5, 7, 0}, Angles: [3]float64{10, 45, -20}, Scales: [3]float64{2, 1, 0.5}},
	}
	pts := [][3]float64{{0, 0, 0}, {1, 2, 3}, {-4.5, 0.25, 9}}
	for _, p := range places {
		tf := placementOf(p.Origin, p.Angles, p.Scales)
		for _, pt := range pts {
			got := worldPoint(pt, p)
			m := transformMesh(source2.Mesh{Vertices: []source2.Vec3{
				{float32(pt[0]), float32(pt[1]), float32(pt[2])},
			}}, tf)
			want := [3]float64{float64(m.Vertices[0][0]), float64(m.Vertices[0][1]), float64(m.Vertices[0][2])}
			if !close3(got, want, 1e-3) {
				t.Errorf("place %+v point %v: worldPoint = %v, transformMesh = %v", p, pt, got, want)
			}
		}
	}
}

func close3(a, b [3]float64, tol float64) bool {
	for k := 0; k < 3; k++ {
		if math.Abs(a[k]-b[k]) > tol {
			return false
		}
	}
	return true
}

// TestPlaceHullsRealInstall reads the zone hulls of de_mirage, de_dust2 and
// de_inferno from a real CS2 install. Every zone with a model must yield a
// hull of unit normals, and the counts are logged — with the placements'
// angles and scales, the identity worldPoint's transform is a no-op under
// (every zone checked). Skipped without an install.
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
		hulls, err := PlaceHulls(cs2Dir, mapName, places)
		if err != nil {
			t.Fatalf("%s: PlaceHulls: %v", mapName, err)
		}
		withModel, withHull, originIn, nonIdentity := 0, 0, 0, 0
		for i, p := range places {
			if p.Angles != [3]float64{} || p.Scales != [3]float64{1, 1, 1} {
				nonIdentity++
			}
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
		t.Logf("%s: %d zones, %d with a model, %d with a hull, %d with the origin inside the hull, %d with non-zero angles or non-unit scales",
			mapName, len(places), withModel, withHull, originIn, nonIdentity)
	}
}
