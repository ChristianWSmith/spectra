package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// elevationFixture is a floor file with one column holding two confirmed
// heights a crouch apart (kept), one column with two heights too close to keep,
// one with a single confirmed height, and one whose second height is on a floor
// no spot confirms (not confirmed, so the column is dropped).
func elevationFixture() *floors.File {
	return &floors.File{
		Cell: 16, OffX: 8, OffY: 8, Floors: 3,
		Columns: []floors.Column{
			{GX: 0, GY: 0, Heights: []int32{0, 6400}, Floors: []uint32{0, 1}},
			{GX: 1, GY: 0, Heights: []int32{0}, Floors: []uint32{0}},
			{GX: 2, GY: 0, Heights: []int32{0, 3000}, Floors: []uint32{0, 0}},
			{GX: 3, GY: 0, Heights: []int32{6400, 12800}, Floors: []uint32{1, 2}},
		},
	}
}

// elevationStoreWithSpots opens a store holding confirmed spots for floors 0
// and 1 (the floor 1 spot sits at height 64 over the column centred 8,8).
func elevationStoreWithSpots(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spectra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveFloorScan(1, "seed", []store.FloorSpot{
		{Map: "de_test", X: 8, Y: 8, Z: 0, MatchID: 1},
		{Map: "de_test", X: 8, Y: 8, Z: 64, MatchID: 1},
		{Map: "de_test", X: 104, Y: 8, Z: 64, MatchID: 1},
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestElevationContractShape(t *testing.T) {
	dir := t.TempDir()
	if err := floors.WriteFile(filepath.Join(dir, "de_test.floors"), elevationFixture()); err != nil {
		t.Fatal(err)
	}
	st := elevationStoreWithSpots(t)
	learnElevation(t, st, dir)
	w := httptest.NewRecorder()
	serveElevation(w, httptest.NewRequest(http.MethodGet, "/api/elevation/de_test", nil), "de_test", dir, st)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type = %q", ct)
	}
	var doc struct {
		Cell    uint32              `json:"cell"`
		OffX    int32               `json:"offX"`
		OffY    int32               `json:"offY"`
		Columns [][]json.RawMessage `json:"columns"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("body is not the contract JSON: %v\n%s", err, w.Body.String())
	}
	if doc.Cell != 16 || doc.OffX != 8 || doc.OffY != 8 {
		t.Fatalf("header = cell %d offX %d offY %d", doc.Cell, doc.OffX, doc.OffY)
	}
	// Only column (0,0) qualifies: its heights are 0 and 64 (a crouch apart).
	// Column (3,0) has confirmed height 64 only (floor 2 is unconfirmed), and
	// columns (1,0) and (2,0) never reach a crouch-height gap.
	if len(doc.Columns) != 1 {
		t.Fatalf("columns = %s, want one", w.Body.String())
	}
	c := doc.Columns[0]
	if len(c) != 3 || string(c[0]) != "0" || string(c[1]) != "0" {
		t.Fatalf("column = %s, want [0,0,[...]]", w.Body.String())
	}
	var zs []float64
	if err := json.Unmarshal(c[2], &zs); err != nil || len(zs) != 2 || zs[0] != 0 || zs[1] != 64 {
		t.Fatalf("heights = %s (err %v), want [0,64]", string(c[2]), err)
	}
}

func TestElevationNotFoundAndBadName(t *testing.T) {
	dir := t.TempDir()
	st := elevationStoreWithSpots(t)
	cases := []struct {
		name, method, mapName string
		wantCode              int
	}{
		{"no floor file", http.MethodGet, "de_test", http.StatusNotFound},
		{"bad name", http.MethodGet, "Bad-Name", http.StatusNotFound},
		{"path traversal", http.MethodGet, "../x", http.StatusNotFound},
		{"wrong method", http.MethodPost, "de_test", http.StatusNotFound},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		serveElevation(w, httptest.NewRequest(c.method, "/api/elevation/"+c.mapName, nil), c.mapName, dir, st)
		if w.Code != c.wantCode {
			t.Errorf("%s: status = %d, want %d", c.name, w.Code, c.wantCode)
		}
	}
}

// learnElevation stands in for the floor learner's pass: it stores the map's document from the
// floor file in dir and the store's spots.
func learnElevation(t *testing.T, st *store.Store, dir string) {
	t.Helper()
	f, hash, err := floorlearn.LoadFloors(floorlearn.FloorsPath(dir, "de_test"))
	if err != nil {
		t.Fatal(err)
	}
	if err := floorlearn.StoreElevation(st, "de_test", f, hash); err != nil {
		t.Fatal(err)
	}
}

// The read serves the stored document only while its key matches the floor file and spots: a
// map the learner has not built is behind (503, never built by the read), a spot on an already
// confirmed floor keeps the document, and a new confirmed floor is behind until the learner
// stores the rebuilt document.
func TestElevationServesTheStoredDocument(t *testing.T) {
	dir := t.TempDir()
	if err := floors.WriteFile(filepath.Join(dir, "de_test.floors"), elevationFixture()); err != nil {
		t.Fatal(err)
	}
	st := elevationStoreWithSpots(t)
	get := func() (int, string) {
		w := httptest.NewRecorder()
		serveElevation(w, httptest.NewRequest(http.MethodGet, "/api/elevation/de_test", nil), "de_test", dir, st)
		return w.Code, w.Body.String()
	}
	if code, _ := get(); code != http.StatusServiceUnavailable {
		t.Fatalf("before the learner stores a document: status %d, want 503 (behind)", code)
	}
	learnElevation(t, st, dir)
	code, first := get()
	if code != http.StatusOK {
		t.Fatalf("after the learner stores it: status %d, want 200", code)
	}
	if err := st.SaveFloorScan(2, "seed", []store.FloorSpot{{Map: "de_test", X: 8, Y: 8, Z: 0, MatchID: 2}}); err != nil {
		t.Fatal(err)
	}
	learnElevation(t, st, dir)
	if _, again := get(); again != first {
		// A spot on an already confirmed floor must not change the output.
		t.Fatal("a spot on an already confirmed floor changed the document")
	}
	// A spot confirming floor 2 (the column centred 56,8 at height 128) makes
	// column (3,0) qualify, so the document must be rebuilt.
	if err := st.SaveFloorScan(2, "seed", []store.FloorSpot{{Map: "de_test", X: 56, Y: 8, Z: 128, MatchID: 2}}); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(); code != http.StatusServiceUnavailable {
		t.Fatalf("a new confirmed floor before the rebuild: status %d, want 503 (behind)", code)
	}
	learnElevation(t, st, dir)
	if _, rebuilt := get(); rebuilt == first {
		t.Fatal("a new confirmed floor did not rebuild the document")
	}
}
