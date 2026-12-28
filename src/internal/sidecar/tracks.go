package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// tracks.json: the per-match grenade flight tracks — every thrown
// projectile's per-tick origin stream, change-compressed at extraction
// (extract grenadePathSampler: a resting projectile emits nothing after
// its arrival sample) and keyed by the projectile ENTITY id, the same id
// the throw/bounce/detonation rows carry in detail_json `entity`.
//
// Why a sidecar file and not rows: the tracks are derived replay
// geometry, they only ever serve the replay's draw path, and keeping them
// out of SQLite leaves the schema (and the utility_events.trajectory_ref
// hook) untouched. A match whose parse predates the stream — or that has
// no grenade flights at all — simply has no file: readers fail soft with
// ErrNoTracks and the replay draws the straight chord between the stored
// endpoints it already has (pre-release policy: absence is ordinary
// runtime behavior, never a version branch).
//
// Wire format (one JSON document, written at Writer.Close):
//
//	{"tracks":[{"e":<entityId>,"s":[[tick,x,y,z],…]},…]}
//
// tracks are ordered by entity id and samples by tick (deterministic:
// the same demo yields the same bytes). Coordinates are quantized to
// 0.01 u at the writer — sub-pixel at any radar zoom, and it keeps the
// document from carrying float32's full decimal tail (the same
// quantize-for-display reasoning as the q16 position stream, at a much
// finer grid).
const TracksName = "tracks.json"

// ErrNoTracks is ReadTracks' absence answer: the match directory has no
// tracks.json (a parse before the stream existed, or one with nothing to
// write). Absence is not corruption — callers fail soft.
var ErrNoTracks = errors.New("no recorded grenade flight paths for this match")

// wireTrack / wireTracks describe tracks.json (see the file header).
type wireTrack struct {
	Entity  int         `json:"e"`
	Samples [][]float64 `json:"s"` // [tick, x, y, z] per sample
}

type wireTracks struct {
	Tracks []wireTrack `json:"tracks"`
}

// AddGrenades appends one frame's changed projectile positions to the
// match's tracks (extract.GrenadePathSink). Samples are buffered in
// memory and serialized once at Close — the parse already holds every
// event row in memory, and one document at the end is simpler than a
// second block-compressed stream the frontend would need a decoder for.
// The caller's slice is consumed immediately, never retained.
func (w *Writer) AddGrenades(samples []extract.GrenadeSample) error {
	if w.closed {
		return errors.New("cannot add grenade samples after the writer is closed")
	}
	if len(samples) == 0 {
		return nil
	}
	if w.grenades == nil {
		w.grenades = make(map[int][]extract.GrenadeSample, 8)
	}
	for _, s := range samples {
		w.grenades[s.Entity] = append(w.grenades[s.Entity], s)
	}
	return nil
}

// writeTracks serializes the accumulated tracks to tracks.json (Close),
// or removes a stale file when this parse collected none. A marshal or
// write failure fails Close — a match whose tracks could not be written
// must not ship a stale previous parse's tracks under its id.
func (w *Writer) writeTracks() error {
	path := filepath.Join(w.dir, TracksName)
	if len(w.grenades) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("couldn't clear the grenade tracks: %w", err)
		}
		return nil
	}
	ids := make([]int, 0, len(w.grenades))
	for id := range w.grenades {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	out := wireTracks{Tracks: make([]wireTrack, 0, len(ids))}
	for _, id := range ids {
		samples := w.grenades[id]
		row := wireTrack{Entity: id, Samples: make([][]float64, 0, len(samples))}
		for _, s := range samples {
			row.Samples = append(row.Samples, []float64{
				float64(s.Tick), quantTrack(s.X), quantTrack(s.Y), quantTrack(s.Z),
			})
		}
		out.Tracks = append(out.Tracks, row)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("couldn't encode the grenade tracks: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("couldn't write the grenade tracks: %w", err)
	}
	return nil
}

// quantTrack rounds a coordinate onto the 0.01 u grid tracks.json stores.
func quantTrack(v float32) float64 {
	return math.Round(float64(v)*100) / 100
}

// ReadTracks reads a match's tracks.json as the raw JSON document the
// replay consumes (the wire format in the file header — no layer
// re-encodes it). ErrNoTracks is absence, not failure: a match directory
// without the file (a parse before the stream existed) answers it, and
// the caller fails soft.
func ReadTracks(dir string) (json.RawMessage, error) {
	if err := checkDirFormat(dir); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, TracksName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoTracks
		}
		return nil, fmt.Errorf("grenade tracks: %w", err)
	}
	return json.RawMessage(raw), nil
}
