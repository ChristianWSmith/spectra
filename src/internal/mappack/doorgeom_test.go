package mappack

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// writeDoorArtifactAt writes one map's door artifact (the format
// contract source2.WriteDoors) into dir for the reader under test.
func writeDoorArtifactAt(t *testing.T, dir, mapName string, doors []source2.DoorGeom) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, mapName+".doors"))
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	if err := source2.WriteDoors(f, doors); err != nil {
		t.Fatalf("WriteDoors: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close artifact: %v", err)
	}
}

// doorDoc mirrors the wire format (see doorgeom.go's header): the
// payload the replay consumes.
type doorDoc struct {
	Doors []struct {
		Class  string      `json:"c"`
		Origin [3]float64  `json:"o"`
		Yaw    float64     `json:"y"`
		Hull   [][]float64 `json:"p"`
	} `json:"doors"`
}

// TestDoorGeometryJSON pins the served payload: the closed pose (origin
// + yaw) verbatim from the artifact, the leaf footprint as a 2D hull
// RELATIVE to the hinge (interior vertices dropped, coordinates on the
// 0.01 u grid), a door with no vertices omitted, and fs.ErrNotExist for
// a map with no artifact.
func TestDoorGeometryJSON(t *testing.T) {
	dir := t.TempDir()
	// The leaf in MAP space at the closed pose: a 2×1 rectangle around
	// the hinge at (100, 200) plus one interior vertex (must not reach
	// the hull).
	leaf := source2.Mesh{Vertices: []source2.Vec3{
		{100, 200, 0}, {102, 200, 0}, {102, 201, 0}, {100, 201, 0}, {101, 200.5, 0},
	}}
	writeDoorArtifactAt(t, dir, "de_test", []source2.DoorGeom{
		{
			Class:  "prop_door_rotating",
			Model:  "models/props/doors/door01.mdl",
			Origin: [3]float64{100, 200, -495},
			Angles: [3]float64{0, 37.5, 0},
			Meshes: []source2.Mesh{leaf},
		},
		{
			// No vertices: nothing drawable → omitted from the payload.
			Class:  "prop_door_rotating",
			Origin: [3]float64{10, 10, 0},
			Angles: [3]float64{0, 0, 0},
		},
	})

	raw, err := DoorGeometryJSON(dir, "de_test")
	if err != nil {
		t.Fatalf("DoorGeometryJSON: %v", err)
	}
	var doc doorDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("payload does not decode: %v", err)
	}
	if len(doc.Doors) != 1 {
		t.Fatalf("want 1 drawable door, got %d", len(doc.Doors))
	}
	d := doc.Doors[0]
	if d.Class != "prop_door_rotating" {
		t.Fatalf("class wrong: %q", d.Class)
	}
	if d.Origin != [3]float64{100, 200, -495} {
		t.Fatalf("closed origin wrong: %v", d.Origin)
	}
	if d.Yaw != 37.5 {
		t.Fatalf("closed yaw wrong: %v", d.Yaw)
	}
	if len(d.Hull) != 4 {
		t.Fatalf("want the 4 hull corners (interior vertex dropped), got %d: %v", len(d.Hull), d.Hull)
	}
	want := map[[2]float64]bool{{0, 0}: true, {2, 0}: true, {2, 1}: true, {0, 1}: true}
	for _, p := range d.Hull {
		if len(p) != 2 {
			t.Fatalf("hull point not a pair: %v", p)
		}
		key := [2]float64{p[0], p[1]}
		if !want[key] {
			t.Fatalf("unexpected hull point %v (hull %v)", key, d.Hull)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing hull points: %v", want)
	}

	// A map with no artifact → fs.ErrNotExist (the route's 404), never a
	// zero-value payload.
	if _, err := DoorGeometryJSON(dir, "de_missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want fs.ErrNotExist for a map with no artifact, got %v", err)
	}
}
