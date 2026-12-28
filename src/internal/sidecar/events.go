package sidecar

import (
	"bytes"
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
//	generic.json  generic rows Replay reads: buy-time boundaries, the
//	              lingering smoke/fire start and end records, and the buy rows
//	              the landmark feed lists (item_purchase). Only the fields
//	              Replay reads are stored (tick, round, name, entity id, x/y,
//	              the extracted row id, and for the feed's kinds the payload).
//
// Each document is written at import from the parsed match (library.ReplayEvents,
// built on the store helpers that mirror the SaveExtracted inserts) and served
// as raw JSON by /api/sidecar/<id>/<name>. An absent document is ErrNoStream: a
// match imported before the stream existed, which Replay reports as
// unavailable.
//
// After an analysis run the producer patches the round column of the three
// round-carrying documents (RewriteChatRounds, RewriteSoundRounds,
// RewriteGenericRounds): the import wrote the round it OBSERVED at dispatch,
// and RoundAttribution moves the boundary rows to the next stored round (owner
// ruling, 2026-12-14), so without the patch Replay scoped a boundary row to
// the previous round while the Match view showed the next one.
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
// boundary (world.js buytime_ended), the lingering-area start and end records
// (world.js AREA_END_JOBS) and the feed's fixed-name generic category (Buys,
// landmarks.js). Other generic kinds are not stored here.
var ReplayGenericNames = []string{
	"buytime_ended",
	"smokegrenade_detonate", "smokegrenade_expired",
	"inferno_startburn", "inferno_expire",
	"item_purchase",
}

// feedGenericNames are the generic names the landmark feed lists. Their rows
// carry the payload JSON the feed's detail view shows; the world kinds keep only
// the fields the world reads.
var feedGenericNames = map[string]bool{"item_purchase": true}

// StoresGenericPayload reports whether a generic row of this name carries its
// payload JSON in generic.json (the landmark feed's kinds).
func StoresGenericPayload(name string) bool { return feedGenericNames[name] }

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
	RowID    int64 // the 1-based position in the match's extracted generic events (the feed's row key)
	EntityID *float64
	X, Y     *float64
	Payload  string // the payload JSON, for StoresGenericPayload names only (Replay derives the who and label from it)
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

// genericDoc is generic.json: rows are [tick, round, nameIdx, entityId, x, y,
// rowId, payloadJson], with null for an absent entity, position or (for the
// names the feed lists) payload. The display label and who are Replay's
// (lib/replay/eventlabels.js), derived from the stored payload at read time.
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
		row := []any{g.Tick, g.Round, names.of(g.Name), nil, nil, nil, g.RowID, nil}
		if g.EntityID != nil {
			row[3] = *g.EntityID
		}
		if g.X != nil && g.Y != nil {
			row[4], row[5] = *g.X, *g.Y
		}
		if StoresGenericPayload(g.Name) {
			row[7] = g.Payload
		}
		gen.Rows = append(gen.Rows, row)
	}
	gen.Names = names.list
	return w.writeDocument(GenericName, gen)
}

// writeDocument marshals one document into the match directory, atomically (a
// temp file and a rename): a reader never catches a torn document, and a crash
// leaves the previous document (or none).
func (w *Writer) writeDocument(name string, doc any) error {
	raw, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("couldn't encode the replay events (%s): %w", name, err)
	}
	return writeFileAtomic(w.dir, name, raw)
}

// readDocument returns one replay event document as raw JSON; ErrNoStream when
// the match directory does not hold it.
func readDocument(dir, name string) (json.RawMessage, error) {
	if err := checkDirFormat(dir); err != nil {
		return nil, err
	}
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

// patchDocRounds is the one round-patch driver: it reads one round-carrying
// document, lets patch reshape it (raw JSON in, raw JSON out), and writes it
// back ATOMICALLY only when the bytes changed — a document whose rounds are
// already the attributed ones is not touched (no mtime churn on a repeat
// publish). ErrNoStream passes through untouched: an absent document is never
// created (absence is the import's honest answer), and every other error
// aborts the caller's publish (the match stays honestly pending).
func patchDocRounds(dir, name string, patch func(raw []byte) ([]byte, error)) error {
	raw, err := readDocument(dir, name)
	if err != nil {
		return err
	}
	out, err := patch(raw)
	if err != nil {
		return err
	}
	if bytes.Equal(raw, out) {
		return nil
	}
	return writeFileAtomic(dir, name, out)
}

// RewriteChatRounds patches events.json's chat rounds, keyed by chat id (the
// 1-based position in the match). The import writes the round it OBSERVED at
// dispatch; RoundAttribution (analysis) moves the boundary rows to the next
// stored round, so the analysis producer calls this after the run's DB
// commits — the document then agrees with the Match view's round. Every other
// field and the row order are kept as written: only the round column moves. A
// chat row the store does not list keeps its round.
func RewriteChatRounds(dir string, rounds map[int64]int) error {
	return patchDocRounds(dir, EventsName, func(raw []byte) ([]byte, error) {
		var doc eventsDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("couldn't decode the replay events (%s): %w", EventsName, err)
		}
		for i := range doc.Chat {
			if r, ok := rounds[doc.Chat[i].ID]; ok {
				doc.Chat[i].Round = r
			}
		}
		return json.Marshal(doc)
	})
}

// RewriteSoundRounds patches sounds.json's round column, one per row. The rows
// carry no id (they are dictionary-coded [tick, round, steamIdx, ...]), so the
// patch is positional over the order the document is written in — tick, then
// insertion (events.go's header), the order the store read below returns — and
// it REFUSES to patch when the row counts disagree rather than align the wrong
// rows: a count mismatch means the document and the store disagree about more
// than rounds, which is a failure the publish must not paper over.
func RewriteSoundRounds(dir string, rounds []int) error {
	return patchDocRounds(dir, SoundsName, func(raw []byte) ([]byte, error) {
		var doc soundsDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("couldn't decode the replay sounds: %w", err)
		}
		if len(doc.Rows) != len(rounds) {
			return nil, fmt.Errorf("sounds.json has %d rows, the store %d: refusing to patch rounds", len(doc.Rows), len(rounds))
		}
		for i, r := range rounds {
			if len(doc.Rows[i]) < 2 {
				return nil, fmt.Errorf("sounds.json row %d has %d columns, want at least 2", i, len(doc.Rows[i]))
			}
			doc.Rows[i][1] = r
		}
		return json.Marshal(doc)
	})
}

// RewriteGenericRounds patches generic.json's round column, keyed by the row
// id the document stores (the position among the match's generic rows — the
// key the feed reads rows by). A row the store does not list keeps its round.
func RewriteGenericRounds(dir string, rounds map[int64]int) error {
	return patchDocRounds(dir, GenericName, func(raw []byte) ([]byte, error) {
		var doc genericDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("couldn't decode the replay generic rows: %w", err)
		}
		for i := range doc.Rows {
			row := doc.Rows[i]
			if len(row) < 7 {
				return nil, fmt.Errorf("generic.json row %d has %d columns, want at least 7", i, len(row))
			}
			id, ok := row[6].(float64)
			if !ok {
				continue
			}
			if r, ok := rounds[int64(id)]; ok {
				row[1] = r
			}
		}
		return json.Marshal(doc)
	})
}

// ReadSounds returns sounds.json as raw JSON.
func ReadSounds(dir string) (json.RawMessage, error) { return readDocument(dir, SoundsName) }

// ReadGeneric returns generic.json as raw JSON.
func ReadGeneric(dir string) (json.RawMessage, error) { return readDocument(dir, GenericName) }
