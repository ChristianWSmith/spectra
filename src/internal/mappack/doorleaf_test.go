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
		if math.Abs(tip[0]-1047) > 1.5 || math.Abs(tip[1]+980) > 1.5 {
			t.Errorf("pair door %d tip = %v, want (1047,-980) within 1.5 u", i, tip)
		}
	}
}
