package sidecar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
)

// doorWireDoc is the doors.json shape decoded for assertions: runs stay
// [][]any at the writer, so the test decodes each row's four fields
// through its own types (start/end/state int, yaw float64).
type doorWireDoc struct {
	Doors []struct {
		Class  string    `json:"c"`
		Origin []float64 `json:"o"`
		Runs   [][]any   `json:"r"`
	} `json:"doors"`
}

// The Writer is THE extract.DoorSink (library wires it into Parse — the
// type the parse's one delivery calls).
var _ extract.DoorSink = (*Writer)(nil)

func decodeDoorDoc(t *testing.T, raw json.RawMessage) doorWireDoc {
	t.Helper()
	var doc doorWireDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("doors.json does not decode: %v", err)
	}
	return doc
}

// doorTracks is the fixture: two physical doors, runs deliberately out
// of (class, origin) and (start) order in the delivery — the writer
// sorts both — with yaws on the 0.01° grid the wire format stores so the
// round trip is an identity.
func doorTracks() []encounter.DoorTrack {
	return []encounter.DoorTrack{
		{
			Class:  "prop_door_rotating",
			Origin: [3]float64{10.25, -3.5, 12},
			Runs: []encounter.DoorRun{
				{Start: 500, End: 512, State: 1, Yaw: -45.25},
				{Start: 100, End: 140, State: 0, Yaw: 90},
			},
		},
		{
			Class:  "func_door",
			Origin: [3]float64{100, 200, -495.01},
			Runs:   []encounter.DoorRun{{Start: 42, End: 42, State: -1, Yaw: 0.01}},
		},
		{
			// No runs: dropped (a track without pose evidence carries
			// nothing to replay).
			Class:  "prop_door_rotating",
			Origin: [3]float64{7, 7, 7},
		},
	}
}

// TestDoorTimelineRoundTrip pins the stream's contract: AddDoors copies
// the tracks (a later mutation of the caller's slice cannot rewrite the
// stored timeline), Close serializes them to doors.json sorted by
// (class, origin) and by start tick, origins on the 0.01 u grid and
// yaws on the 0.01° grid, and ReadDoors hands the same document back.
func TestDoorTimelineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	tracks := doorTracks()
	if err := w.AddDoors(tracks); err != nil {
		t.Fatalf("AddDoors: %v", err)
	}
	// The caller's slice is its own again the moment AddDoors returns.
	tracks[0].Class = "clobbered"
	tracks[0].Runs[0].Yaw = 12345
	tracks[1].Runs = nil
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadDoors(dir)
	if err != nil {
		t.Fatalf("ReadDoors: %v", err)
	}
	doc := decodeDoorDoc(t, raw)
	if len(doc.Doors) != 2 {
		t.Fatalf("want 2 doors (the run-less track dropped), got %d", len(doc.Doors))
	}
	// Sorted by class: "func_door" < "prop_door_rotating".
	if doc.Doors[0].Class != "func_door" || doc.Doors[1].Class != "prop_door_rotating" {
		t.Fatalf("doors not sorted by class: %q, %q", doc.Doors[0].Class, doc.Doors[1].Class)
	}
	d0 := doc.Doors[0]
	if !reflect.DeepEqual(d0.Origin, []float64{100, 200, -495.01}) {
		t.Fatalf("origin not quantized as delivered: %v", d0.Origin)
	}
	if len(d0.Runs) != 1 || d0.Runs[0][0].(float64) != 42 || d0.Runs[0][3].(float64) != 0.01 {
		t.Fatalf("run row wrong: %v", d0.Runs)
	}
	if int(d0.Runs[0][2].(float64)) != -1 {
		t.Fatalf("state not carried: %v", d0.Runs[0])
	}
	d1 := doc.Doors[1]
	if len(d1.Runs) != 2 {
		t.Fatalf("want 2 runs, got %d", len(d1.Runs))
	}
	// Runs sorted by start tick: 100 before 500 (delivered the other way).
	if int(d1.Runs[0][0].(float64)) != 100 || int(d1.Runs[1][0].(float64)) != 500 {
		t.Fatalf("runs not sorted by start: %v", d1.Runs)
	}
	if d1.Runs[0][3].(float64) != 90 || d1.Runs[1][3].(float64) != -45.25 {
		t.Fatalf("yaws wrong: %v", d1.Runs)
	}
	// The copy held: none of the caller's clobbering reached the file.
	if doc.Doors[1].Class == "clobbered" {
		t.Fatal("the writer retained the caller's track slice")
	}
}

// TestDoorTimelineDeterministic pins byte-level determinism: the same
// tracks written by two writers produce the same document (the sort
// keys make the order independent of delivery order and map iteration).
func TestDoorTimelineDeterministic(t *testing.T) {
	var docs []json.RawMessage
	for _, dir := range []string{t.TempDir(), t.TempDir()} {
		w, err := NewWriter(dir, 64)
		if err != nil {
			t.Fatalf("NewWriter: %v", err)
		}
		if err := w.AddDoors(doorTracks()); err != nil {
			t.Fatalf("AddDoors: %v", err)
		}
		if _, err := w.Close(64); err != nil {
			t.Fatalf("Close: %v", err)
		}
		raw, err := ReadDoors(dir)
		if err != nil {
			t.Fatalf("ReadDoors: %v", err)
		}
		docs = append(docs, raw)
	}
	if string(docs[0]) != string(docs[1]) {
		t.Fatalf("doors.json is not deterministic:\n%s\n%s", docs[0], docs[1])
	}
}

// TestDoorTimelineStaleAndAbsent pins the fail-soft absence rules: a
// parse that observed no doors leaves NO doors.json behind (a stale one
// from an earlier parse is removed at NewWriter — a failed reprocess
// must not serve the previous parse's poses), and a directory that never
// had the stream answers ErrNoDoors.
func TestDoorTimelineStaleAndAbsent(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if err := w.AddDoors(doorTracks()); err != nil {
		t.Fatalf("AddDoors: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, DoorsName)); err != nil {
		t.Fatalf("doors.json missing after a write: %v", err)
	}

	// Reprocess with no doors: the stale file goes at NewWriter and stays
	// gone at Close.
	w2, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter (reprocess): %v", err)
	}
	if _, err := w2.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := ReadDoors(dir); !errors.Is(err, ErrNoDoors) {
		t.Fatalf("want ErrNoDoors after a door-less reprocess, got %v", err)
	}

	// A directory that never carried the stream answers the same way.
	if _, err := ReadDoors(t.TempDir()); !errors.Is(err, ErrNoDoors) {
		t.Fatalf("want ErrNoDoors for an empty match dir, got %v", err)
	}
}

// TestDoorDestroyedSpansRoundTrip pins the "g" key: a destroyed door carries
// its [start,end) spans, a door never destroyed omits the key entirely, and a
// document written before the key existed decodes to no destroyed spans.
func TestDoorDestroyedSpansRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	tracks := []encounter.DoorTrack{
		{
			Class:  "prop_door_rotating",
			Origin: [3]float64{1, 2, 3},
			Runs:   []encounter.DoorRun{{Start: 10, End: 20, State: 0, Yaw: 0}},
			Gone:   []encounter.DoorSpan{{Start: 30, End: 40}, {Start: 50, End: 60}},
		},
		{
			Class:  "prop_door_rotating",
			Origin: [3]float64{4, 5, 6},
			Runs:   []encounter.DoorRun{{Start: 10, End: 20, State: 0, Yaw: 0}},
		},
	}
	if err := w.AddDoors(tracks); err != nil {
		t.Fatalf("AddDoors: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadDoors(dir)
	if err != nil {
		t.Fatalf("ReadDoors: %v", err)
	}
	var doc struct {
		Doors []struct {
			Gone [][]int `json:"g"`
		} `json:"doors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Doors) != 2 {
		t.Fatalf("doors = %d, want 2", len(doc.Doors))
	}
	if want := [][]int{{30, 40}, {50, 60}}; !reflect.DeepEqual(doc.Doors[0].Gone, want) {
		t.Fatalf("destroyed spans = %v, want %v", doc.Doors[0].Gone, want)
	}
	if !strings.Contains(string(raw), `"g":`) || doc.Doors[1].Gone != nil {
		t.Fatalf("the never-destroyed door carries a g key: %s", raw)
	}

	// A file from before the key existed: no g key, so no destroyed spans.
	var old wireDoors
	if err := json.Unmarshal([]byte(`{"doors":[{"c":"prop_door_rotating","o":[1,2,3],"r":[[10,20,0,0]]}]}`), &old); err != nil {
		t.Fatalf("old format does not decode: %v", err)
	}
	if len(old.Doors) != 1 || old.Doors[0].Gone != nil {
		t.Fatalf("old format read %+v, want no destroyed spans", old.Doors)
	}
}

// TestDoorDamagedSpansRoundTrip pins the "d" key beside "g": a damaged door
// carries its [start,end) spans, an intact door omits the key, and a file
// without the key reads as no damaged spans.
func TestDoorDamagedSpansRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir, 64)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	tracks := []encounter.DoorTrack{
		{
			Class:   "prop_door_rotating",
			Origin:  [3]float64{1, 2, 3},
			Runs:    []encounter.DoorRun{{Start: 10, End: 20, State: 0, Yaw: 0}},
			Damaged: []encounter.DoorSpan{{Start: 15, End: 18}},
		},
		{
			Class:  "prop_door_rotating",
			Origin: [3]float64{4, 5, 6},
			Runs:   []encounter.DoorRun{{Start: 10, End: 20, State: 0, Yaw: 0}},
		},
	}
	if err := w.AddDoors(tracks); err != nil {
		t.Fatalf("AddDoors: %v", err)
	}
	if _, err := w.Close(64); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := ReadDoors(dir)
	if err != nil {
		t.Fatalf("ReadDoors: %v", err)
	}
	var doc struct {
		Doors []struct {
			Damage [][]int `json:"d"`
		} `json:"doors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := [][]int{{15, 18}}; !reflect.DeepEqual(doc.Doors[0].Damage, want) {
		t.Fatalf("damaged spans = %v, want %v", doc.Doors[0].Damage, want)
	}
	if !strings.Contains(string(raw), `"d":`) || doc.Doors[1].Damage != nil {
		t.Fatalf("the intact door carries a d key: %s", raw)
	}
	var old wireDoors
	if err := json.Unmarshal([]byte(`{"doors":[{"c":"prop_door_rotating","o":[1,2,3],"r":[[10,20,0,0]],"g":[[30,40]]}]}`), &old); err != nil {
		t.Fatalf("old format does not decode: %v", err)
	}
	if old.Doors[0].Damage != nil {
		t.Fatalf("a file without d read %v, want none", old.Doors[0].Damage)
	}
}
