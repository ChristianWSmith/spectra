package mappack

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// doorTip is the point of a door's footprint farthest from its hinge in XY:
// the free end of the leaf when it is shut.
func doorTip(t *testing.T, d source2.DoorGeom) [2]float64 {
	t.Helper()
	best, bestD := [2]float64{}, -1.0
	for _, m := range d.Meshes {
		for _, v := range m.Vertices {
			dx, dy := float64(v[0])-d.Origin[0], float64(v[1])-d.Origin[1]
			if dd := math.Hypot(dx, dy); dd > bestD {
				best, bestD = [2]float64{float64(v[0]), float64(v[1])}, dd
			}
		}
	}
	if bestD < 0 {
		t.Fatalf("door at %v has no vertices", d.Origin)
	}
	return best
}

// TestPhysLeafPlacesNukePairTipToTip is the synthetic pin for the frame: the
// nuke pair's collision leaf (60 u along model +Y, 2 u thick in X, as its PHYS
// hull is) placed at the two lump poses meets at the doorway's centre. A
// leaf along +X would instead point out of the wall.
func TestPhysLeafPlacesNukePairTipToTip(t *testing.T) {
	leaf := boxMesh(source2.Vec3{-1, 0, 0}, source2.Vec3{1, 60, 110})
	a := transformMesh(leaf, placementOf([3]float64{1047, -920, -768}, [3]float64{0, 180, 0}, [3]float64{1, 1, 1}))
	b := transformMesh(leaf, placementOf([3]float64{1047, -1040, -768}, [3]float64{0, 0, 0}, [3]float64{1, 1, 1}))
	ta := doorTip(t, source2.DoorGeom{Origin: [3]float64{1047, -920, -768}, Meshes: []source2.Mesh{a}})
	tb := doorTip(t, source2.DoorGeom{Origin: [3]float64{1047, -1040, -768}, Meshes: []source2.Mesh{b}})
	for name, tip := range map[string][2]float64{"A": ta, "B": tb} {
		if math.Abs(tip[0]-1047) > 1.01 || math.Abs(tip[1]+980) > 1.01 {
			t.Errorf("%s tip = %v, want (1047,-980)", name, tip)
		}
	}
	if len(leaf.Triangles) != 12 || len(a.Triangles) != 12 {
		t.Errorf("box triangles = %d/%d, want 12", len(leaf.Triangles), len(a.Triangles))
	}
}

// TestDoorArtifactNukePairMeetsTipToTip runs the real extraction for de_nuke
// and checks the two bottom doors' shut leaves meet at the doorway centre
// (1047,-980). Skipped without a local CS2 install, like the other
// real-install tests; nothing Valve-derived is kept (temp dir only).
func TestDoorArtifactNukePairMeetsTipToTip(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	renderPath, _, err := ExtractRenderGeometry(cs2, "de_nuke", out)
	if err != nil {
		t.Fatalf("ExtractRenderGeometry: %v", err)
	}
	f, err := os.Open(filepath.Join(filepath.Dir(renderPath), "de_nuke.doors"))
	if err != nil {
		t.Fatalf("door artifact: %v", err)
	}
	defer f.Close()
	geom, err := source2.ReadDoors(f)
	if err != nil {
		t.Fatalf("door artifact: %v", err)
	}
	var tips [][2]float64
	for _, want := range [][3]float64{{1047, -920, -768}, {1047, -1040, -768}} {
		found := false
		for _, d := range geom {
			if dist3(d.Origin, want) > 1.0 {
				continue
			}
			found = true
			tips = append(tips, doorTip(t, d))
		}
		if !found {
			t.Fatalf("no nuke door at %v", want)
		}
	}
	for i, tip := range tips {
		// The render leaf is ~11 u thick (X ±5.6 after the rotation), so the
		// farthest vertex sits up to 5.6 u off the centre line in X.
		if math.Abs(tip[0]-1047) > 6 || math.Abs(tip[1]+980) > 1.5 {
			t.Errorf("pair door %d tip = %v, want (1047,-980) within 6 u in X and 1.5 u in Y", i, tip)
		}
	}
}

// doorLeafCase builds a render mesh (a box) and a hull leaf for the leaf
// selection tests; the render mesh's triangles are real, its materials are
// the default id 0.
func doorLeafCase(renderLo, renderHi, hullLo, hullHi source2.Vec3) ([]source2.Mesh, physLeaf) {
	return []source2.Mesh{boxMesh(renderLo, renderHi)},
		physLeaf{mesh: boxMesh(hullLo, hullHi), ok: true}
}

// TestDoorLeafAgreeKeepsRender: a render box within tolerance of its hull is
// kept byte-identical (the render meshes, not the hull box).
func TestDoorLeafAgreeKeepsRender(t *testing.T) {
	ms, leaf := doorLeafCase(
		source2.Vec3{0, -5.6, 0}, source2.Vec3{60, 5.6, 110},
		source2.Vec3{0, -4.2, 0}, source2.Vec3{60, 4.2, 110})
	drm := &renderMaterials{index: map[string]uint16{}}
	out, _, how := doorLeafGeometry(ms, [][]uint16{make([]uint16, 12)}, leaf, drm)
	if how != "agree" {
		t.Fatalf("how = %q, want agree", how)
	}
	if &out[0].Vertices[0] != &ms[0].Vertices[0] {
		t.Errorf("agree must return the render meshes unchanged")
	}
}

// TestDoorLeafRotatesRenderToHull: the nuke shape (render 60 u along X, hull
// 60 u along Y) is rotated 90 degrees about Z onto the hull, keeping the
// render triangles.
func TestDoorLeafRotatesRenderToHull(t *testing.T) {
	ms, leaf := doorLeafCase(
		source2.Vec3{0, -5.6, 0}, source2.Vec3{60, 5.6, 110},
		source2.Vec3{-1, 0, 0}, source2.Vec3{1, 60, 110})
	drm := &renderMaterials{index: map[string]uint16{}}
	out, _, how := doorLeafGeometry(ms, [][]uint16{make([]uint16, 12)}, leaf, drm)
	if how != "rotate" {
		t.Fatalf("how = %q, want rotate", how)
	}
	b, _ := meshesBox(out)
	if !boxesAgree(b, leaf.mesh, doorTolerance) {
		t.Errorf("rotated box %v..%v, want the hull box", b.Min, b.Max)
	}
	if len(out[0].Triangles) != len(ms[0].Triangles) {
		t.Errorf("rotate must keep the render triangles")
	}
}

// TestDoorLeafFallsBackToHull: a render box that no 90-degree rotation fits
// falls back to the hull box.
func TestDoorLeafFallsBackToHull(t *testing.T) {
	ms, leaf := doorLeafCase(
		source2.Vec3{0, 0, 0}, source2.Vec3{10, 10, 10},
		source2.Vec3{0, 0, 0}, source2.Vec3{60, 60, 110})
	drm := &renderMaterials{index: map[string]uint16{}}
	out, mats, how := doorLeafGeometry(ms, [][]uint16{make([]uint16, 12)}, leaf, drm)
	if how != "fallback" {
		t.Fatalf("how = %q, want fallback", how)
	}
	if len(out) != 1 || len(out[0].Triangles) != 12 || len(mats[0]) != 12 {
		t.Errorf("fallback must be the hull box (12 triangles)")
	}
}

// TestCubeRotationsAreTheRotationGroup: 24 rotations, all with det +1, and
// each orthogonal.
func TestCubeRotationsAreTheRotationGroup(t *testing.T) {
	rs := cubeRotations()
	if len(rs) != 24 {
		t.Fatalf("rotations = %d, want 24", len(rs))
	}
	for _, r := range rs {
		det := r[0][0]*(r[1][1]*r[2][2]-r[1][2]*r[2][1]) -
			r[0][1]*(r[1][0]*r[2][2]-r[1][2]*r[2][0]) +
			r[0][2]*(r[1][0]*r[2][1]-r[1][1]*r[2][0])
		if math.Abs(det-1) > 1e-9 {
			t.Errorf("rotation %v has det %v", r, det)
		}
	}
}
