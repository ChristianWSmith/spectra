package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// writeDoorArtifact writes one map's door artifact (the format contract
// source2.WriteDoors) into dir: a single 2×1 leaf rectangle around a
// hinge at (10, 20), at a closed yaw of 90.
func writeDoorArtifact(t *testing.T, dir, mapName string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, mapName+".doors"))
	if err != nil {
		t.Fatal(err)
	}
	leaf := source2.Mesh{Vertices: []source2.Vec3{
		{10, 20, 0}, {12, 20, 0}, {12, 21, 0}, {10, 21, 0},
	}}
	if err := source2.WriteDoors(f, []source2.DoorGeom{{
		Class:  "prop_door_rotating",
		Origin: [3]float64{10, 20, 0},
		Angles: [3]float64{0, 90, 0},
		Meshes: []source2.Mesh{leaf},
	}}); err != nil {
		t.Fatalf("WriteDoors: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestServeDoorGeomServesArtifact: GET /api/doorgeom/<map> answers the
// artifact's doors as the wire JSON the replay consumes (mappack/
// doorgeom.go — closed pose verbatim, the hull relative to the hinge).
func TestServeDoorGeomServesArtifact(t *testing.T) {
	dir := t.TempDir()
	writeDoorArtifact(t, dir, "de_test")

	rec := httptest.NewRecorder()
	serveDoorGeom(rec, httptest.NewRequest("GET", "/api/doorgeom/de_test", nil), "de_test", dir)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var doc struct {
		Doors []struct {
			Class  string      `json:"c"`
			Origin [3]float64  `json:"o"`
			Yaw    float64     `json:"y"`
			Hull   [][]float64 `json:"p"`
		} `json:"doors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("body does not decode: %v", err)
	}
	if len(doc.Doors) != 1 {
		t.Fatalf("doors = %d, want 1", len(doc.Doors))
	}
	d := doc.Doors[0]
	if d.Class != "prop_door_rotating" || d.Origin != [3]float64{10, 20, 0} || d.Yaw != 90 {
		t.Fatalf("closed pose wrong: %+v", d)
	}
	if len(d.Hull) != 4 {
		t.Fatalf("hull = %d points, want the 4 corners", len(d.Hull))
	}
}

// TestServeDoorGeomAbsenceIs404: a map with no artifact is 404 (the
// replay draws no door) — absence, never a zero-value payload.
func TestServeDoorGeomAbsenceIs404(t *testing.T) {
	rec := httptest.NewRecorder()
	serveDoorGeom(rec, httptest.NewRequest("GET", "/api/doorgeom/de_missing", nil), "de_missing", t.TempDir())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestHandleDoorGeomGatesTheRequest: a non-GET or a map name outside the
// pack-name whitelist is 404 before any file access (the same gate
// handleMapPack applies — a crafted URL can't escape the data dir).
func TestHandleDoorGeomGatesTheRequest(t *testing.T) {
	cases := []struct {
		method string
		name   string
	}{
		{"POST", "de_test"},
		{"GET", "../etc"},
		{"GET", "de_test/../../etc"},
		{"GET", ""},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		handleDoorGeom(rec, httptest.NewRequest(c.method, "/api/doorgeom/"+c.name, nil), c.name)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %q: status = %d, want 404", c.method, c.name, rec.Code)
		}
	}
}
