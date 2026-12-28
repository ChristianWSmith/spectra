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

// fires.json: the per-match inferno CELL streams — the firegrid behind
// every Molotov/Incendiary, sampled per frame during the parse
// (extract firecells.go: change-compressed per cell — a cell emits at
// its birth, at each ignite/death and on any position move) and keyed
// by (round, inferno entity id): the SAME `entityid` the
// inferno_startburn/expire generic rows carry, scoped to the round
// because inferno entities die with their round while their entity ids
// are recycled across the demo.
//
// Why a sidecar file and not rows: this is derived replay geometry
// that only ever serves the replay's draw path (tracks.json's reasoning
// verbatim) — the schema stays untouched. A match whose parse predates
// the stream — or whose demo never caught fire — simply has no file:
// readers fail soft with ErrNoFires and the replay draws the
// fixed-radius circle it draws today (pre-release policy: absence is
// ordinary runtime behavior, never a version branch).
//
// Wire format (one JSON document, written at Writer.Close):
//
//	{"fires":[{"r":<round>,"e":<entityId>,"s":[[tick,cell,x,y,z,burning],…],"o":<fireOutTick>},…]}
//
// fires are ordered by (round, entity) and samples by (tick, cell)
// (deterministic: the same demo yields the same bytes). `burning` is
// 0/1. Coordinates are quantized to 0.1 u at the writer — sub-pixel at
// any radar zoom, and it keeps the document from carrying float32's
// decimal tail (the same quantize-for-display reasoning as the q16
// position stream, at a much coarser grid than tracks.json's 0.01 u —
// fire cells are ~50 u blobs, a tenth of a unit is invisible).
//
// `o` is the fire's FLAME-OUT tick — events.InfernoFireOut, the frame
// the fire's last cell died (AddFireOut), strictly before the inferno
// entity's destruction. It is ADDITIVE and OPTIONAL: a fire whose event
// never arrived (a parse before the stamp existed, an event the demo
// never sent) carries NO `o` key — the document byte-identical to what
// that parse wrote before the field existed — and the replay falls back
// to the end logic it has today. It is written only for a fire whose
// cell stream this document carries (an `o` with no `s` would describe
// a fire the document does not hold).
const FiresName = "fires.json"

// ErrNoFires is ReadFires' absence answer: the match directory has no
// fires.json (a parse before the stream existed, or one with no fire
// in a counted round). Absence is not corruption — callers fail soft.
var ErrNoFires = errors.New("no recorded inferno cell streams for this match")

// wireFire / wireFires describe fires.json (see the file header).
type wireFire struct {
	Round   int         `json:"r"`
	Entity  int         `json:"e"`
	Samples [][]float64 `json:"s"`           // [tick, cell, x, y, z, burning]
	FireOut *int        `json:"o,omitempty"` // flame-out tick (nil = never stamped → no key)
}

type wireFires struct {
	Fires []wireFire `json:"fires"`
}

// fireKey identifies one inferno's cell stream: the stored round plus
// the INFERNO entity id (never the projectile id the typed blast row
// carries — handlers.go records why the two differ for startburn).
type fireKey struct {
	round  int
	entity int
}

// AddFireCells appends one frame's changed inferno cell states to the
// match's fires (extract.FireCellSink). Samples are buffered in memory
// and serialized once at Close — the parse already holds every event row
// in memory, and one document at the end is simpler than a second
// block-compressed stream the frontend would need a decoder for.
// The caller's slice is consumed immediately, never retained.
func (w *Writer) AddFireCells(round int, samples []extract.FireCellSample) error {
	if w.closed {
		return errors.New("cannot add fire cell samples after the writer is closed")
	}
	if len(samples) == 0 {
		return nil
	}
	if w.fires == nil {
		w.fires = make(map[fireKey][]extract.FireCellSample, 32)
	}
	key := fireKey{round: round}
	for _, s := range samples {
		key.entity = s.Entity
		w.fires[key] = append(w.fires[key], s)
	}
	return nil
}

// AddFireOut stamps ONE inferno's flame-out tick onto its cell stream
// (extract.FireCellSink): the stored round plus the INFERNO entity id —
// the key its samples use. Buffered in memory and serialized once at
// Close like the samples. A record whose fire never delivered samples is
// dropped at writeFires (an `o` with no stream would describe a fire the
// document does not carry), and a repeat for the same key keeps the
// FIRST stamp (demoinfocs dispatches InfernoFireOut once per inferno;
// the first is the observed flame-out).
func (w *Writer) AddFireOut(round, entity, tick int) error {
	if w.closed {
		return errors.New("cannot add a fire-out stamp after the writer is closed")
	}
	if w.fireOuts == nil {
		w.fireOuts = make(map[fireKey]int, 32)
	}
	key := fireKey{round: round, entity: entity}
	if _, seen := w.fireOuts[key]; !seen {
		w.fireOuts[key] = tick
	}
	return nil
}

// writeFires serializes the accumulated cell streams to fires.json
// (Close), or removes a stale file when this parse collected none. A
// marshal or write failure fails Close — a match whose cells could not
// be written must not ship a stale previous parse's cells under its id.
func (w *Writer) writeFires() error {
	path := filepath.Join(w.dir, FiresName)
	if len(w.fires) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("couldn't clear the inferno cell streams: %w", err)
		}
		return nil
	}
	keys := make([]fireKey, 0, len(w.fires))
	for k := range w.fires {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].round != keys[j].round {
			return keys[i].round < keys[j].round
		}
		return keys[i].entity < keys[j].entity
	})
	out := wireFires{Fires: make([]wireFire, 0, len(keys))}
	for _, k := range keys {
		samples := append([]extract.FireCellSample(nil), w.fires[k]...)
		// (tick, cell) order regardless of delivery order — the writer
		// is the determinism boundary for the document's bytes.
		sort.SliceStable(samples, func(i, j int) bool {
			if samples[i].Tick != samples[j].Tick {
				return samples[i].Tick < samples[j].Tick
			}
			return samples[i].Cell < samples[j].Cell
		})
		row := wireFire{Round: k.round, Entity: k.entity,
			Samples: make([][]float64, 0, len(samples))}
		// The flame-out stamp joins only a stream this document carries
		// (see the header): an orphan AddFireOut — a fire that left the
		// gate's round, say — is dropped here, never written alone.
		if out, ok := w.fireOuts[k]; ok {
			row.FireOut = &out
		}
		for _, s := range samples {
			b := 0.0
			if s.Burning {
				b = 1
			}
			row.Samples = append(row.Samples, []float64{
				float64(s.Tick), float64(s.Cell),
				quantFire(s.X), quantFire(s.Y), quantFire(s.Z), b,
			})
		}
		out.Fires = append(out.Fires, row)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("couldn't encode the inferno cell streams: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("couldn't write the inferno cell streams: %w", err)
	}
	return nil
}

// quantFire rounds a coordinate onto the 0.1 u grid fires.json stores.
func quantFire(v float32) float64 {
	return math.Round(float64(v)*10) / 10
}

// ReadFires reads a match's fires.json as the raw JSON document the
// replay consumes (the wire format in the file header — no layer
// re-encodes it). ErrNoFires is absence, not failure: a match
// directory without the file (a parse before the stream existed)
// answers it, and the caller fails soft.
func ReadFires(dir string) (json.RawMessage, error) {
	if err := checkDirFormat(dir); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, FiresName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoFires
		}
		return nil, fmt.Errorf("inferno cell streams: %w", err)
	}
	return json.RawMessage(raw), nil
}
