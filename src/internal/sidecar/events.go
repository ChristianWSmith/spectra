package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The replay's import-time event streams, one optional document per kind so
// Replay loads only what a feature needs:
//
//	events.json   chat lines and blind flash durations (small; plain JSON)
//	sounds.json   player sound rows (footsteps, lands, jumps, fall damage):
//	              columnar, string columns dictionary-coded
//	generic.json  generic rows Replay reads: buy-time boundaries and the
//	              lingering smoke/fire start and end records. Only the fields
//	              Replay reads are stored (tick, round, name, entity id, x/y).
//
// Each document is written at import from the parsed match (library.ReplayEvents,
// built on the store helpers that mirror the SaveExtracted inserts) and served
// as raw JSON by /api/sidecar/<id>/<name>. An absent document is ErrNoStream: a
// match imported before the stream existed, which Replay reports as
// unavailable.
//
// Row order is the database read order the replay used (chat by tick, sounds by
// tick then insertion, generic rows in insertion order), so the same demo yields
// the same bytes. Chat ids are 1-based positions within the match.
//
// Deliberately NOT here: event rows (events table) with their kill-credit joins,
// death drops and global DB ids. Those are analysis output or identities the
// sidecar cannot reproduce; they are the later replay analysis stream.
const (
	EventsName  = "events.json"
	SoundsName  = "sounds.json"
	GenericName = "generic.json"
)

// ErrNoStream is the absence answer of the replay event readers: the match
// directory has no such document. Absence is not corruption.
var ErrNoStream = errors.New("no replay event stream for this match")

// ReplayGenericNames are the generic event names Replay reads: the buy-time
// boundary (world.js buytime_ended) and the lingering-area start and end
// records (world.js AREA_END_JOBS). Other generic kinds are not stored here.
var ReplayGenericNames = []string{
	"buytime_ended",
	"smokegrenade_detonate", "smokegrenade_expired",
	"inferno_startburn", "inferno_expire",
}

// ReplayEvents is the import-time payload of the three documents.
type ReplayEvents struct {
	Chat    []ChatFact
	Blinds  []BlindFact
	Sounds  []SoundFact
	Generic []GenericFact
}

// ChatFact is one chat row (models.ChatRow without a match id).
type ChatFact struct {
	ID        int64  `json:"id"`
	Tick      int    `json:"tick"`
	Round     int    `json:"round"`
	SteamID   string `json:"steamId"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	Kind      string `json:"kind"`
	Channel   string `json:"channel"`
	Decrypted bool   `json:"decrypted"`
}

// BlindFact is one blind event's recorded flash length, keyed by events.seq.
type BlindFact struct {
	Seq int `json:"seq"`
	Ms  int `json:"ms"`
}

// SoundFact is one sound_events row without a match id or the SOS name (Replay
// reads tick, round, steam id, kind, material and team prefix).
type SoundFact struct {
	Tick       int
	Round      int
	SteamID    string
	Kind       string
	Material   string
	TeamPrefix string
}

// GenericFact is one generic row Replay reads, with the payload fields Replay
// reads already extracted: EntityID is the payload's entityid when it is a
// positive number (nil otherwise), X and Y the detonation position when both
// are numbers (nil otherwise).
type GenericFact struct {
	Name     string
	Tick     int
	Round    int
	EntityID *float64
	X, Y     *float64
}

// eventsDoc is events.json.
type eventsDoc struct {
	Chat   []ChatFact  `json:"chat"`
	Blinds []BlindFact `json:"blinds"`
}

// soundsDoc is sounds.json: rows are [tick, round, steamIdx, kindIdx,
// materialIdx, teamIdx], indexing the dictionaries.
type soundsDoc struct {
	SteamIDs  []string `json:"steamIds"`
	Kinds     []string `json:"kinds"`
	Materials []string `json:"materials"`
	Teams     []string `json:"teams"`
	Rows      [][]int  `json:"rows"`
}

// genericDoc is generic.json: rows are [tick, round, nameIdx, entityId, x, y],
// with null for an absent entity or position.
type genericDoc struct {
	Names []string `json:"names"`
	Rows  [][]any  `json:"rows"`
}

// SetReplayEvents sets the streams written at Close.
func (w *Writer) SetReplayEvents(ev ReplayEvents) {
	w.events = &ev
}

// dictionary assigns first-seen indexes to strings.
type dictionary struct {
	index map[string]int
	list  []string
}

func newDictionary() *dictionary { return &dictionary{index: map[string]int{}, list: []string{}} }

func (d *dictionary) of(s string) int {
	if i, ok := d.index[s]; ok {
		return i
	}
	d.index[s] = len(d.list)
	d.list = append(d.list, s)
	return len(d.list) - 1
}

// writeReplayEvents serializes the three documents. A nil set writes empty
// documents, so every sidecar written by this code carries all three.
func (w *Writer) writeReplayEvents() error {
	ev := ReplayEvents{}
	if w.events != nil {
		ev = *w.events
	}
	chat := ev.Chat
	if chat == nil {
		chat = []ChatFact{}
	}
	blinds := ev.Blinds
	if blinds == nil {
		blinds = []BlindFact{}
	}
	if err := w.writeDocument(EventsName, eventsDoc{Chat: chat, Blinds: blinds}); err != nil {
		return err
	}

	steam, kind, mat, team := newDictionary(), newDictionary(), newDictionary(), newDictionary()
	sounds := soundsDoc{Rows: make([][]int, 0, len(ev.Sounds))}
	for _, s := range ev.Sounds {
		sounds.Rows = append(sounds.Rows, []int{s.Tick, s.Round, steam.of(s.SteamID), kind.of(s.Kind), mat.of(s.Material), team.of(s.TeamPrefix)})
	}
	sounds.SteamIDs, sounds.Kinds, sounds.Materials, sounds.Teams = steam.list, kind.list, mat.list, team.list
	if err := w.writeDocument(SoundsName, sounds); err != nil {
		return err
	}

	names := newDictionary()
	gen := genericDoc{Rows: make([][]any, 0, len(ev.Generic))}
	for _, g := range ev.Generic {
		row := []any{g.Tick, g.Round, names.of(g.Name), nil, nil, nil}
		if g.EntityID != nil {
			row[3] = *g.EntityID
		}
		if g.X != nil && g.Y != nil {
			row[4], row[5] = *g.X, *g.Y
		}
		gen.Rows = append(gen.Rows, row)
	}
	gen.Names = names.list
	return w.writeDocument(GenericName, gen)
}

// writeDocument marshals one document into the match directory.
func (w *Writer) writeDocument(name string, doc any) error {
	raw, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("couldn't encode the replay events (%s): %w", name, err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, name), raw, 0o644); err != nil { //nolint:gosec // per-match sidecar file
		return fmt.Errorf("couldn't write the replay events (%s): %w", name, err)
	}
	return nil
}

// readDocument returns one replay event document as raw JSON; ErrNoStream when
// the match directory does not hold it.
func readDocument(dir, name string) (json.RawMessage, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoStream
		}
		return nil, fmt.Errorf("replay events (%s): %w", name, err)
	}
	return json.RawMessage(raw), nil
}

// ReadEvents returns events.json (chat and blinds) as raw JSON.
func ReadEvents(dir string) (json.RawMessage, error) { return readDocument(dir, EventsName) }

// ReadSounds returns sounds.json as raw JSON.
func ReadSounds(dir string) (json.RawMessage, error) { return readDocument(dir, SoundsName) }

// ReadGeneric returns generic.json as raw JSON.
func ReadGeneric(dir string) (json.RawMessage, error) { return readDocument(dir, GenericName) }
