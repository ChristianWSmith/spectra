package source2

import (
	"bytes"
	"testing"
)

// TestDoorArtifactRoundTrip pins the door-artifact format contract: what
// WriteDoors writes, ReadDoors reads back exactly (metadata and geometry),
// including a door whose mesh list is empty (a model with no embedded render
// meshes still records its presence).
func TestDoorArtifactRoundTrip(t *testing.T) {
	leaf := Mesh{
		Vertices: []Vec3{{0, 0, 0}, {64, 0, 0}, {64, 4, 0}, {0, 4, 0}},
		Triangles: []Triangle{
			{0, 1, 2},
			{0, 2, 3},
		},
	}
	leaf.Min, leaf.Max = Vec3{0, 0, 0}, Vec3{64, 4, 0}
	in := []DoorGeom{
		{Class: "prop_door_rotating", Model: "models/props/door.vmdl",
			Origin: [3]float64{1047, -920, -768}, Angles: [3]float64{0, 180.0000457763672, 0},
			Meshes: []Mesh{leaf}},
		{Class: "func_door_rotating", Model: "maps/de_vertigo/entities/door8.vmdl",
			Origin: [3]float64{-1861, -782, 11540.2998046875}, Angles: [3]float64{0, 0, 0}},
	}
	var buf bytes.Buffer
	if err := WriteDoors(&buf, in); err != nil {
		t.Fatalf("WriteDoors: %v", err)
	}
	out, err := ReadDoors(&buf)
	if err != nil {
		t.Fatalf("ReadDoors: %v", err)
	}
	if len(out) != len(in) {
		t.Fatalf("doors = %d, want %d", len(out), len(in))
	}
	for i := range in {
		got, want := out[i], in[i]
		if got.Class != want.Class || got.Model != want.Model {
			t.Errorf("door %d: class/model = %q/%q, want %q/%q", i, got.Class, got.Model, want.Class, want.Model)
		}
		if got.Origin != want.Origin || got.Angles != want.Angles {
			t.Errorf("door %d: pose = %v/%v, want %v/%v", i, got.Origin, got.Angles, want.Origin, want.Angles)
		}
		if len(got.Meshes) != len(want.Meshes) {
			t.Fatalf("door %d: meshes = %d, want %d", i, len(got.Meshes), len(want.Meshes))
		}
		for j := range want.Meshes {
			gm, wm := got.Meshes[j], want.Meshes[j]
			if len(gm.Vertices) != len(wm.Vertices) || len(gm.Triangles) != len(wm.Triangles) {
				t.Fatalf("door %d mesh %d: %d verts/%d tris, want %d/%d", i, j,
					len(gm.Vertices), len(gm.Triangles), len(wm.Vertices), len(wm.Triangles))
			}
			for k := range wm.Vertices {
				if gm.Vertices[k] != wm.Vertices[k] {
					t.Errorf("door %d mesh %d vertex %d = %v, want %v", i, j, k, gm.Vertices[k], wm.Vertices[k])
				}
			}
			for k := range wm.Triangles {
				if gm.Triangles[k] != wm.Triangles[k] {
					t.Errorf("door %d mesh %d triangle %d = %v, want %v", i, j, k, gm.Triangles[k], wm.Triangles[k])
				}
			}
		}
	}
}

// TestDoorArtifactRejectsForeignMagic: a file that is not a door artifact is
// refused rather than misread.
func TestDoorArtifactRejectsForeignMagic(t *testing.T) {
	if _, err := ReadDoors(bytes.NewReader([]byte("not a door artifact at all"))); err == nil {
		t.Error("ReadDoors accepted a non-artifact")
	}
}
