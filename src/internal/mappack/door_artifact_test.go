package mappack

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestDoorArtifactFromInstall runs the render extraction against a real local
// CS2 install for a door-bearing map and checks BOTH artifacts: the door
// artifact holds the map's doors (classname, closed pose, geometry), and the
// static render world carries none of it. Skipped without a local CS2
// install (CI never has one), like the other real-install tests; nothing
// Valve-derived is kept (temp dir only).
func TestDoorArtifactFromInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()

	renderPath, _, err := ExtractRenderGeometry(cs2, "de_nuke", out)
	if err != nil {
		t.Fatalf("ExtractRenderGeometry: %v", err)
	}
	if filepath.Ext(renderPath) != ".render" {
		t.Fatalf("render path = %q, want a .render file", renderPath)
	}

	// The door artifact exists beside the render cache and round-trips.
	doorPath := strings.TrimSuffix(renderPath, ".render") + ".doors"
	f, err := os.Open(doorPath)
	if err != nil {
		t.Fatalf("door artifact: %v", err)
	}
	defer f.Close()
	geom, err := source2.ReadDoors(f)
	if err != nil {
		t.Fatalf("door artifact: %v", err)
	}

	// de_nuke's lump carries four prop doors; the artifact must hold exactly
	// those, each with its closed pose and its own geometry.
	lumps, err := entityValues(cs2, "de_nuke")
	if err != nil {
		t.Fatalf("entity lumps: %v", err)
	}
	type lumpDoor struct {
		origin [3]float64
		angles [3]float64
	}
	var want []lumpDoor
	for _, ents := range lumps {
		for _, vs := range ents {
			class, _ := vs["classname"].(string)
			if class != "prop_door_rotating" {
				continue
			}
			o, ok := vec3Value(vs["origin"])
			if !ok {
				continue
			}
			want = append(want, lumpDoor{o, vec3Of(vs["angles"], [3]float64{})})
		}
	}
	if len(want) != 4 {
		t.Fatalf("lump doors = %d, want 4 (de_nuke)", len(want))
	}
	if len(geom) != len(want) {
		t.Fatalf("artifact doors = %d, want %d", len(geom), len(want))
	}
	matched := make([]bool, len(want))
	for _, d := range geom {
		if d.Class != "prop_door_rotating" {
			t.Errorf("door class = %q, want prop_door_rotating", d.Class)
		}
		if !strings.HasSuffix(d.Model, ".vmdl") {
			t.Errorf("%s: model %q does not end in .vmdl", d.Class, d.Model)
		}
		// The demo's origins sit up to 0.011 units off the lump values
		// (float32 cell/offset transmission); 1 unit is the matching
		// tolerance the occluder uses (encounter.DoorOriginTolerance).
		best, bestDist := -1, math.MaxFloat64
		for i, w := range want {
			dd := dist3(d.Origin, w.origin)
			if dd < bestDist {
				best, bestDist = i, dd
			}
		}
		if best < 0 || bestDist > 1.0 {
			t.Errorf("door at %v matches no lump door (nearest %v)", d.Origin, bestDist)
			continue
		}
		matched[best] = true
		if dy := wrapDeg(d.Angles[1] - want[best].angles[1]); math.Abs(dy) > 1e-3 {
			t.Errorf("closed yaw %v, lump yaw %v", d.Angles[1], want[best].angles[1])
		}
		if len(d.Meshes) == 0 {
			t.Errorf("%s: no geometry in the door artifact (the leaf can never occlude)", d.Class)
		}
		for _, m := range d.Meshes {
			if len(m.Triangles) == 0 {
				t.Errorf("%s: door mesh with no triangles", d.Class)
			}
		}
	}
	for i, ok := range matched {
		if !ok {
			t.Errorf("lump door %d (%v) has no artifact entry", i, want[i].origin)
		}
	}

	// The static world must carry none of the door. Both paths place the
	// same model the same way, so a leak would appear as a vertex-identical
	// leaf mesh in the static cache — this is the mechanical pin for
	// "the door mesh never lands in .render" (the material-name variant of
	// this check cannot work: the world legitimately textures some of its
	// own geometry with the door model's material files).
	renderMeshes := readMeshesFile(t, "de_nuke", renderPath)
	for _, d := range geom {
		for _, dm := range d.Meshes {
			for _, rm := range renderMeshes {
				if sameMesh(rm, dm) {
					t.Errorf("%s: the door leaf is in the static render cache (vertex-identical mesh)", d.Class)
				}
			}
		}
	}
}

// sameMesh reports whether two meshes carry the same vertices and triangles
// in the same order — the signature of one model placed identically twice.
func sameMesh(a, b source2.Mesh) bool {
	if len(a.Vertices) != len(b.Vertices) || len(a.Triangles) != len(b.Triangles) {
		return false
	}
	for i := range a.Vertices {
		if a.Vertices[i] != b.Vertices[i] {
			return false
		}
	}
	for i := range a.Triangles {
		if a.Triangles[i] != b.Triangles[i] {
			return false
		}
	}
	return true
}

// dist3 is the Euclidean distance between two points.
func dist3(a, b [3]float64) float64 {
	var s float64
	for k := range a {
		d := a[k] - b[k]
		s += d * d
	}
	return math.Sqrt(s)
}

// wrapDeg wraps a yaw difference into (-180, 180].
func wrapDeg(deg float64) float64 {
	w := math.Mod(deg, 360)
	if w > 180 {
		w -= 360
	}
	if w <= -180 {
		w += 360
	}
	return w
}
