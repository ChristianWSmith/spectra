package floorlearn

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// openStore opens a store in a temp dir.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "spectra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// addMatch creates a match row on mapName and returns its id.
func addMatch(t *testing.T, st *store.Store, name, mapName string) int64 {
	t.Helper()
	id, err := st.CreateMatchRow(name, name+"-sha", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExtracted(id, &models.ExtractedMatch{Match: models.Match{Map: mapName}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return id
}

// writeFloors writes f as <dir>/<map>.floors and returns the directory.
func writeFloors(t *testing.T, dir, mapName string, f *floors.File) {
	t.Helper()
	if err := floors.WriteFile(filepath.Join(dir, mapName+".floors"), f); err != nil {
		t.Fatal(err)
	}
}

// Two matches on one map add up: the second confirms only the floor the
// first did not.
func TestTwoMatchesAddUp(t *testing.T) {
	st := openStore(t)
	// Two decks, floor 0 at x 0..9 and floor 1 at x 20..29 (a gap, so two floors).
	f := &floors.File{Cell: 16, OffX: 8, OffY: 8, Floors: 2}
	for gx := 0; gx < 10; gx++ {
		f.Columns = append(f.Columns, floors.Column{GX: int32(gx), GY: 0, Heights: []int32{0}, Floors: []uint32{0}})
	}
	for gx := 20; gx < 30; gx++ {
		f.Columns = append(f.Columns, floors.Column{GX: int32(gx), GY: 0, Heights: []int32{0}, Floors: []uint32{1}})
	}
	m1 := addMatch(t, st, "one", "de_test")
	m2 := addMatch(t, st, "two", "de_test")

	known := Confirmed(f, nil)
	s1 := Confirm(f, known, "de_test", m1, []Frame{standing(8, 8, 0)}, 0, 1)
	if err := st.SaveFloorScan(m1, "prior", s1); err != nil {
		t.Fatal(err)
	}
	stored, _ := st.FloorSpots("de_test")
	known = Confirmed(f, stored)
	s2 := Confirm(f, known, "de_test", m2, []Frame{standing(328, 8, 0), standing(8, 8, 0)}, 0, 1)
	if err := st.SaveFloorScan(m2, "prior", s2); err != nil {
		t.Fatal(err)
	}
	stored, _ = st.FloorSpots("de_test")
	if got := len(Confirmed(f, stored)); got != 2 {
		t.Fatalf("confirmed floors after two matches = %d, want 2", got)
	}
	if len(s2) != 1 || s2[0].MatchID != m2 {
		t.Fatalf("second match added %+v, want one spot for its new floor", s2)
	}
}

// Spots belong to the map: deleting the match that found them keeps them.
func TestSpotsSurviveMatchDeletion(t *testing.T) {
	st := openStore(t)
	id := addMatch(t, st, "gone", "de_test")
	if err := st.SaveFloorScan(id, "prior", []store.FloorSpot{{Map: "de_test", X: 8, Y: 8, Z: 0, MatchID: id}}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMatchData(id); err != nil {
		t.Fatal(err)
	}
	spots, err := st.FloorSpots("de_test")
	if err != nil {
		t.Fatal(err)
	}
	if len(spots) != 1 {
		t.Fatalf("spots after deleting their match = %d, want 1", len(spots))
	}
}

// A spot resolves against a re-extracted file where floors were renumbered.
func TestSpotSurvivesRenumberedFloors(t *testing.T) {
	st := openStore(t)
	id := addMatch(t, st, "m", "de_test")
	f := deckFile(4, 0)
	if err := st.SaveFloorScan(id, "prior", []store.FloorSpot{{Map: "de_test", X: 24, Y: 8, Z: 0, MatchID: id}}); err != nil {
		t.Fatal(err)
	}
	stored, _ := st.FloorSpots("de_test")
	if n := len(Confirmed(f, stored)); n != 1 {
		t.Fatalf("confirmed before renumbering = %d, want 1", n)
	}
	g := deckFile(4, 0)
	for i := range g.Columns {
		g.Columns[i].Floors[0] = 3
	}
	g.Floors = 4
	if !Confirmed(g, stored)[3] {
		t.Fatal("the spot did not confirm floor 3 after renumbering")
	}
	// A file where the spot no longer lands on a floor: nothing confirmed, the
	// stored row is still there.
	empty := &floors.File{Cell: 16, OffX: 8, OffY: 8}
	if n := len(Confirmed(empty, stored)); n != 0 {
		t.Fatalf("confirmed on a file without the spot = %d, want 0", n)
	}
	if spots, _ := st.FloorSpots("de_test"); len(spots) != 1 {
		t.Fatal("a spot that no longer lands was deleted")
	}
}

// A pass scans a match once per floor file hash: no rescan while the hash is
// unchanged, a rescan when the file changes.
func TestRescanOnlyWhenHashChanges(t *testing.T) {
	st := openStore(t)
	floorDir := t.TempDir()
	matchDir := t.TempDir()
	addMatch(t, st, "m", "de_test")
	writeFloors(t, floorDir, "de_test", deckFile(2, 0))
	s := &Service{o: Options{Store: st, MatchesDir: matchDir, FloorsDir: floorDir}, kick: make(chan struct{}, 1), done: make(chan struct{})}

	n, err := s.Pass(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("first pass scanned %d (err %v), want 1", n, err)
	}
	if n, _ := s.Pass(context.Background()); n != 0 {
		t.Fatalf("second pass with the same hash scanned %d, want 0", n)
	}
	// A new floor file (new hash) makes the match stale again.
	writeFloors(t, floorDir, "de_test", deckFile(3, 0))
	if n, _ := s.Pass(context.Background()); n != 1 {
		t.Fatalf("pass after the floor file changed scanned %d, want 1", n)
	}
}

// A match with no sidecar is logged and recorded, so the next pass skips it.
func TestNoSidecarIsRecorded(t *testing.T) {
	st := openStore(t)
	floorDir := t.TempDir()
	id := addMatch(t, st, "m", "de_test")
	writeFloors(t, floorDir, "de_test", deckFile(2, 0))
	s := &Service{o: Options{Store: st, MatchesDir: t.TempDir(), FloorsDir: floorDir}}
	if _, err := s.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.FloorScanHash(id); !ok {
		t.Fatal("a match with no sidecar was not recorded")
	}
}

// A map with no floor file has nothing to scan against: no record is written.
func TestNoFloorFileWritesNoRecord(t *testing.T) {
	st := openStore(t)
	id := addMatch(t, st, "m", "de_test")
	s := &Service{o: Options{Store: st, MatchesDir: t.TempDir(), FloorsDir: t.TempDir()}}
	if n, err := s.Pass(context.Background()); err != nil || n != 0 {
		t.Fatalf("pass without a floor file scanned %d (err %v), want 0", n, err)
	}
	if _, ok, _ := st.FloorScanHash(id); ok {
		t.Fatal("a record was written for a map with no floor file")
	}
}

// A cancelled pass records nothing, so the interrupted match is retried.
func TestInterruptedScanIsNotRecorded(t *testing.T) {
	st := openStore(t)
	floorDir := t.TempDir()
	id := addMatch(t, st, "m", "de_test")
	writeFloors(t, floorDir, "de_test", deckFile(2, 0))
	s := &Service{o: Options{Store: st, MatchesDir: t.TempDir(), FloorsDir: floorDir}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Pass(ctx); err == nil {
		t.Fatal("a cancelled pass returned no error")
	}
	if _, ok, _ := st.FloorScanHash(id); ok {
		t.Fatal("an interrupted scan left a record")
	}
}

// Reprocessing a match clears its scan record, so it is scanned again.
func TestReprocessClearsScanRecord(t *testing.T) {
	st := openStore(t)
	id := addMatch(t, st, "m", "de_test")
	if err := st.SaveFloorScan(id, "abc", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExtracted(id, &models.ExtractedMatch{Match: models.Match{Map: "de_test"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.FloorScanHash(id); ok {
		t.Fatal("reprocessing left the floor scan record")
	}
}

// The scan writes nothing outside its temp dirs and leaves no stray files.
func TestFloorDirUntouchedOnNoFloorFile(t *testing.T) {
	floorDir := t.TempDir()
	st := openStore(t)
	addMatch(t, st, "m", "de_test")
	s := &Service{o: Options{Store: st, MatchesDir: t.TempDir(), FloorsDir: floorDir}}
	if _, err := s.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(floorDir); len(entries) != 0 {
		t.Fatalf("floor dir gained %d entries", len(entries))
	}
}

// writeOneFrameSidecar writes a match sidecar whose only frame has one player
// at (x, 8, 0): on the deck at x 8, off every floor at x 5000.
func writeOneFrameSidecar(t *testing.T, matchDir string, x float32) {
	t.Helper()
	w := asidecar.NewWriter(matchDir)
	if err := w.AddFrame(0, []extract.PositionPlayer{{SteamID: 1, X: x, Y: 8, Z: 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// A pass republishes exactly the maps whose scan stored floor spots: not a map
// whose scanned matches stored none, and not a map with no sidecar.
func TestPassRepublishesOnlyMapsThatStoredSpots(t *testing.T) {
	st := openStore(t)
	floorDir := t.TempDir()
	matchDir := t.TempDir()
	stored := addMatch(t, st, "stored", "de_stored")
	none := addMatch(t, st, "none", "de_none")
	addMatch(t, st, "nosidecar", "de_nosidecar") // no sidecar: scanned as nothing stored
	for _, mapName := range []string{"de_stored", "de_none", "de_nosidecar"} {
		writeFloors(t, floorDir, mapName, deckFile(2, 0))
	}
	writeOneFrameSidecar(t, filepath.Join(matchDir, fmt.Sprint(stored)), 8)
	writeOneFrameSidecar(t, filepath.Join(matchDir, fmt.Sprint(none)), 5000)

	var republished []string
	s := &Service{o: Options{
		Store: st, MatchesDir: matchDir, FloorsDir: floorDir,
		Republish: func(mapName string) error { republished = append(republished, mapName); return nil },
	}, kick: make(chan struct{}, 1), done: make(chan struct{})}
	if n, err := s.Pass(context.Background()); err != nil || n != 3 {
		t.Fatalf("pass scanned %d (err %v), want 3", n, err)
	}
	if want := []string{"de_stored"}; !reflect.DeepEqual(republished, want) {
		t.Fatalf("republished %v, want %v", republished, want)
	}
	if spots, _ := st.FloorSpots("de_none"); len(spots) != 0 {
		t.Fatalf("a map whose scan stored nothing has %d spots", len(spots))
	}
}
