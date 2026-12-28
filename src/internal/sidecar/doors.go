package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// doors.json: the per-match DOOR POSE TIMELINE — every physical door the
// demo's entity stream carried, as its run-compressed (start, end, state,
// absolute yaw) runs, delivered once at parse end (extract: the DoorSink
// fed from the same doorTimeline; the analysis sink receives the same
// tracks as raw facts, and the rule runs on read).
//
// Why a sidecar file and not rows: like tracks.json (the grenade flight
// tracks) the timeline is derived replay geometry that only ever serves
// the replay's draw path — this file's one reader is the sidecar HTTP
// route (main.go's "doors" case). The sight-line occluder reads the
// ANALYSIS sidecar's raw door facts with doorrule.Derive applied on read
// (encbuild's ruleFacts), never this file. Keeping it out of SQLite leaves
// the schema untouched. A match whose parse predates the stream — or that
// carried no door entities at all (the common case: whole maps' demos
// have none) — has no file: readers fail soft with ErrNoDoors and the
// replay draws every door of the map at its CLOSED lump pose, the same
// PVS-gap / unknown default the occluder uses (render_policy.go,
// encounter/doors.go).
//
// Wire format (one JSON document, written at Writer.Close):
//
//	{"doors":[{"c":<class>,"o":[x,y,z],"r":[[start,end,state,yaw],…]},…]}
//
// The file carries the POSE only: the raw pose runs of each door. The door
// state rule (destroyed and damaged spans, doorrule.Derive) is applied by the
// analysis, and its spans travel in analysis.json (the replay's door state
// block, sidecar/analysis.go). A file written by an earlier format that still
// carries "g" or "d" keys is read by the replay as pose only (the keys are
// ignored).
//
// tracks are ordered by (class, origin) and runs by start tick
// (deterministic: the same demo yields the same bytes). Origins are
// quantized to 0.01 u — far under the 1.0 u identity tolerance the
// timeline binds by (encounter.DoorOriginTolerance) — and yaws to 0.01°.
// `state` is the transmitted m_eDoorState kept for characterization;
// the POSE (yaw) is what places a leaf, never a state→pose rule
// (encounter/doors.go: the same door swings to ±90 depending on who
// opened it).
const DoorsName = "doors.json"

// ErrNoDoors is ReadDoors' absence answer: the match directory has no
// doors.json (a parse before the stream existed, or one with no door
// entities in its stream). Absence is not corruption — callers fail soft.
var ErrNoDoors = errors.New("no recorded door poses for this match")

// wireDoor / wireDoors describe doors.json (see the file header).
type wireDoor struct {
	Class  string    `json:"c"`
	Origin []float64 `json:"o"` // [x, y, z], quantized to 0.01 u
	Runs   [][]any   `json:"r"` // [start, end, state, yaw] per run
}

type wireDoors struct {
	Doors []wireDoor `json:"doors"`
}

// AddDoors buffers the parse's complete door timeline (extract.DoorSink)
// — called ONCE at parse end. The caller's tracks
// are copied (tracks + runs) immediately, never retained: the buffer is
// serialized once to doors.json at Close. Tracks with no runs are
// dropped (they carry no pose evidence).
func (w *Writer) AddDoors(tracks []encounter.DoorTrack) error {
	if w.closed {
		return errors.New("cannot add door tracks after the writer is closed")
	}
	if len(tracks) == 0 {
		return nil
	}
	for _, t := range tracks {
		if len(t.Runs) == 0 {
			continue
		}
		w.doorTracks = append(w.doorTracks, encounter.DoorTrack{
			Class:  t.Class,
			Origin: t.Origin,
			Runs:   append([]encounter.DoorRun(nil), t.Runs...),
		})
	}
	return nil
}

// writeDoors serializes the accumulated timeline to doors.json (Close),
// or removes a stale file when this parse collected none. A marshal or
// write failure fails Close — a match whose timeline could not be
// written must not ship a stale previous parse's timeline under its id.
func (w *Writer) writeDoors() error {
	path := filepath.Join(w.dir, DoorsName)
	if len(w.doorTracks) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("couldn't clear the door timeline: %w", err)
		}
		return nil
	}
	// Deterministic order: (class, origin), then runs by start tick —
	// the parse's first-sight order is stable for one demo, but the
	// explicit key makes the byte-level contract self-evident and
	// independent of map iteration or observation order.
	tracks := append([]encounter.DoorTrack(nil), w.doorTracks...)
	sort.Slice(tracks, func(i, j int) bool {
		if tracks[i].Class != tracks[j].Class {
			return tracks[i].Class < tracks[j].Class
		}
		for k := range tracks[i].Origin {
			if tracks[i].Origin[k] != tracks[j].Origin[k] {
				return tracks[i].Origin[k] < tracks[j].Origin[k]
			}
		}
		return false
	})
	out := wireDoors{Doors: make([]wireDoor, 0, len(tracks))}
	for _, t := range tracks {
		runs := append([]encounter.DoorRun(nil), t.Runs...)
		sort.SliceStable(runs, func(a, b int) bool { return runs[a].Start < runs[b].Start })
		row := wireDoor{
			Class:  t.Class,
			Origin: []float64{quantTrack(float32(t.Origin[0])), quantTrack(float32(t.Origin[1])), quantTrack(float32(t.Origin[2]))},
			Runs:   make([][]any, 0, len(runs)),
		}
		for _, r := range runs {
			row.Runs = append(row.Runs, []any{r.Start, r.End, r.State, quantYawDegrees(r.Yaw)})
		}
		out.Doors = append(out.Doors, row)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("couldn't encode the door timeline: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("couldn't write the door timeline: %w", err)
	}
	return nil
}

// quantYawDegrees rounds a yaw onto the 0.01° grid doors.json stores —
// two orders under the drawing resolution at any zoom, and it keeps the
// document from carrying float64's full decimal tail (the same
// quantize-for-display reasoning as tracks.json's coordinates).
func quantYawDegrees(deg float64) float64 {
	return math.Round(deg*100) / 100
}

// ReadDoors reads a match's doors.json as the raw JSON document the
// replay consumes (the wire format in the file header — no layer
// re-encodes it). ErrNoDoors is absence, not failure: a match directory
// without the file (a parse before the stream existed, or one with no
// door entities) answers it, and the caller fails soft.
func ReadDoors(dir string) (json.RawMessage, error) {
	if err := checkDirFormat(dir); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, DoorsName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoDoors
		}
		return nil, fmt.Errorf("door timeline: %w", err)
	}
	return json.RawMessage(raw), nil
}
