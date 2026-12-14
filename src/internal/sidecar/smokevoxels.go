package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// smokevoxels.json: the per-match SMOKE VOXEL journals — every smoke
// generation's CSmokeGrenadeProjectile.m_VoxelFrameData log captured
// VERBATIM during the parse (extract smokevox.go: observable frames only,
// re-read on append-only growth, round-scoped), keyed by (round, entity)
// with the detonation pairing the capture derived.
//
// Why a sidecar file and not rows: this is derived replay geometry that
// only ever serves the replay's draw path (tracks.json's and fires.json's
// reasoning verbatim) — the schema stays untouched. A match whose parse
// predates the stream — or whose demo carried no smoke — simply has no
// file: readers fail soft with ErrNoSmokeVoxels and the replay draws the
// fixed-radius circle it draws today (pre-release policy: absence is
// ordinary runtime behavior, never a version branch).
//
// Wire format (one JSON document, written at Writer.Close):
//
//	{"smokes":[{"r":<round>,"e":<entityId>,"dt":<detTick>,
//	            "et":<expTick>,"p":[x,y,z],"log":"<base64>",
//	            "cells":[[<tick>,[<mortonIdx>,…],[<mortonIdx>,…]],…]},…]}
//
// `log` is the journal bytes EXACTLY as networked (m_VoxelFrameData walked
// to m_nVoxelFrameDataSize) — no decoding, no derived values, so a better
// decode or simulation can land later WITHOUT re-importing (r11 storage
// contract kept). `cells` is the RESOLVED cell delta stream the canonical
// Go reconstruction materializes at import (internal/smokevox: decode →
// growth → HE carve — the owner's marriage ruling 2026-12-06): ascending
// [tick, added, removed] entries of Morton indices (idx = spread5(x) |
// spread5(y)<<1 | spread5(z)<<2, the smokevoxels.js encoding), the first
// entry carrying the seed. `removed` covers the HE carve's temporary
// removals; a later `added` restores them (regrow). The replay consumes
// `cells` when present and falls back to reconstructing from `log` when a
// record predates the stream — absence is ordinary, never a version
// branch. `et` (expiry) is omitted when the demo never sent SmokeExpired
// for the smoke. Coordinates are quantized to 0.1 u at the writer (the
// fires.json rule — sub-pixel at any radar zoom, and it keeps the
// document from carrying float64's decimal tail).
//
// Records are ordered by (round, entity, detTick) and a smoke's log is
// byte-identical to what the parser read, so the same demo yields the
// same document bytes.
const SmokeVoxName = "smokevoxels.json"

// ErrNoSmokeVoxels is ReadSmokeVoxels' absence answer: the match directory
// has no smokevoxels.json (a parse before the stream existed, or a demo
// with no smoke in a counted round). Absence is not corruption — callers
// fail soft.
var ErrNoSmokeVoxels = errors.New("no recorded smoke voxel journals for this match")

// wireSmoke / wireSmokeVoxels describe smokevoxels.json (see the file
// header).
type wireSmoke struct {
	Round   int        `json:"r"`
	Entity  int        `json:"e"`
	DetTick int        `json:"dt"`
	ExpTick int        `json:"et,omitempty"` // 0 = never observed → no key
	Det     [3]float64 `json:"p"`
	Log     []byte     `json:"log"` // verbatim journal bytes (base64 in JSON)
	Cells   []wireCell `json:"cells,omitempty"`
}

// wireCell is one resolved delta entry: [tick, added, removed] with
// Morton cell indices (omitted when empty). See the file header.
type wireCell []any

type wireSmokeVoxels struct {
	Smokes []wireSmoke `json:"smokes"`
}

// AddSmokeVoxels buffers one parse's smoke journal batch
// (extract.SmokeVoxSink). The caller's slice is consumed immediately,
// never retained beyond the copy of the records' logs it makes here.
func (w *Writer) AddSmokeVoxels(recs []smokerule.SmokeVoxRecord) error {
	if w.closed {
		return errors.New("cannot add smoke voxel journals after the writer is closed")
	}
	if len(recs) == 0 {
		return nil
	}
	w.smokeVox = append(w.smokeVox, recs...)
	return nil
}

// writeSmokeVoxels serializes the captured journals to smokevoxels.json
// (Close), or removes a stale file when this parse collected none. A
// marshal or write failure fails Close — a match whose journals could not
// be written must not ship a stale previous parse's journals under its id.
func (w *Writer) writeSmokeVoxels() error {
	path := filepath.Join(w.dir, SmokeVoxName)
	if len(w.smokeVox) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("couldn't clear the smoke voxel journals: %w", err)
		}
		return nil
	}
	recs := append([]smokerule.SmokeVoxRecord(nil), w.smokeVox...)
	// (round, entity, detTick) order regardless of delivery order — the
	// writer is the determinism boundary for the document's bytes.
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].Round != recs[j].Round {
			return recs[i].Round < recs[j].Round
		}
		if recs[i].Entity != recs[j].Entity {
			return recs[i].Entity < recs[j].Entity
		}
		return recs[i].DetTick < recs[j].DetTick
	})
	out := wireSmokeVoxels{Smokes: make([]wireSmoke, 0, len(recs))}
	for _, r := range recs {
		out.Smokes = append(out.Smokes, wireSmoke{
			Round:   r.Round,
			Entity:  r.Entity,
			DetTick: r.DetTick,
			ExpTick: r.ExpTick,
			Det:     [3]float64{quantVox(r.DetX), quantVox(r.DetY), quantVox(r.DetZ)},
			Log:     r.Log,
			Cells:   wireCells(r.Cells),
		})
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("couldn't encode the smoke voxel journals: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("couldn't write the smoke voxel journals: %w", err)
	}
	return nil
}

// wireCells maps the materialized delta stream onto the wire shape
// (empty deltas never occur — Deltas only emits a change — but a nil
// stream stays an omitted field).
func wireCells(deltas []smokevox.Delta) []wireCell {
	if len(deltas) == 0 {
		return nil
	}
	out := make([]wireCell, 0, len(deltas))
	for _, d := range deltas {
		e := wireCell{d.Tick}
		if len(d.Added) > 0 {
			e = append(e, cellsToInts(d.Added))
		}
		if len(d.Removed) > 0 {
			for len(e) < 2 {
				e = append(e, []int{})
			}
			e = append(e, cellsToInts(d.Removed))
		}
		out = append(out, e)
	}
	return out
}

func cellsToInts(cs []smokevox.Cell) []int {
	out := make([]int, len(cs))
	for i, c := range cs {
		out[i] = int(c)
	}
	return out
}

// quantVox rounds a coordinate onto the 0.1 u grid smokevoxels.json
// stores (the fires.json quantFire rule).
func quantVox(v float64) float64 {
	return math.Round(v*10) / 10
}

// ReadSmokeVoxels reads a match's smokevoxels.json as the raw JSON
// document the replay consumes (the wire format in the file header — no
// layer re-encodes it). ErrNoSmokeVoxels is absence, not failure: a match
// directory without the file (a parse before the stream existed, or a
// demo with no smoke) answers it, and the caller fails soft.
func ReadSmokeVoxels(dir string) (json.RawMessage, error) {
	raw, err := os.ReadFile(filepath.Join(dir, SmokeVoxName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoSmokeVoxels
		}
		return nil, fmt.Errorf("smoke voxel journals: %w", err)
	}
	return json.RawMessage(raw), nil
}
