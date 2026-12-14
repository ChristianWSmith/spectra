package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// Writer appends sampled frames to a match's positions.bin in ≤256-frame
// zstd blocks, then writes positions.idx and meta.json on Close. It
// implements extract.PositionSink (plus extract.RosterSink's teammate
// colors, folded into meta.json's slot table at Close). One Writer owns
// one match directory.
type Writer struct {
	dir      string
	events   *ReplayEvents // import-time replay event streams (events.go); nil = empty
	bin      *os.File
	enc      *zstd.Encoder
	tickRate float64

	buf        []byte // current block's raw frames
	comp       []byte // scratch for EncodeAll output
	blockFirst int    // first frame index of the current block
	frames     int
	offset     int64 // bytes written to positions.bin so far
	idx        []idxEntry

	slots  []uint64
	slotOf map[uint64]int
	// slots grow ON DEMAND in first-seen key order: the initial roster
	// claims slots at the first non-empty frame, a key seen later (a bot
	// covering a disconnected human joins mid-match — owner report
	// 2026-11-17) appends its own, and a handed-out slot number is never
	// renumbered (index stability for readers). Capped at maxSlots.
	skipped map[uint64]bool

	// colors is the end-of-demo roster's raw m_iCompTeammateColor per
	// accumulator key (extract.RosterSink — set once at the end of the
	// parse, after the slot table has grown through the stream),
	// resolved onto slot order at Close.
	colors map[uint64]int

	// st is the sparse player-state stream (state.go); its files are
	// created lazily by the first AddState — a parse without a State
	// sink ships no state.bin/idx at all.
	st stateStream

	// grenades are the per-tick projectile flight tracks (tracks.go):
	// buffered from AddGrenades, serialized once to tracks.json by Close.
	grenades map[int][]extract.GrenadeSample

	// fires are the per-frame inferno cell streams (fires.go): buffered
	// from AddFireCells, serialized once to fires.json by Close.
	fires map[fireKey][]extract.FireCellSample
	// fireOuts are the per-fire flame-out stamps (fires.go `o`), keyed
	// like the samples and joined onto a stream at writeFires.
	fireOuts map[fireKey]int

	// smokeVox are the per-smoke voxel journals (smokevoxels.go): the
	// parse's one capture batch, serialized once to smokevoxels.json by
	// Close.
	smokeVox []smokerule.SmokeVoxRecord

	// doorTracks is the parse's door pose timeline (doors.go): buffered
	// from the ONE AddDoors call at parse end, serialized once to
	// doors.json by Close.
	doorTracks []encounter.DoorTrack

	// facts are the match-level fields Close copies into meta.json
	// (SetMatchFacts; zero until the caller sets them).
	facts MatchFacts

	created time.Time
	closed  bool
}

// SetMatchFacts records the match-level facts (timeline length, roster
// names, voice header) that Close writes into meta.json. Call it before
// Close; a later call replaces the earlier one.
func (w *Writer) SetMatchFacts(f MatchFacts) { w.facts = f }

// NewWriter creates dir if needed and truncates any previous
// positions.bin/positions.idx (reprocessing replaces the sidecar in
// place). tickRate is the fallback recorded in meta.json when Close is
// called with tickRate <= 0.
func NewWriter(dir string, tickRate float64) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("couldn't create the match data folder: %w", err)
	}
	bin, err := os.Create(filepath.Join(dir, BinName))
	if err != nil {
		return nil, fmt.Errorf("couldn't create the positions file: %w", err)
	}
	// Truncate a stale index too — it is only rewritten at Close, and a
	// half-written sidecar must never keep old index bytes.
	if idx, err := os.Create(filepath.Join(dir, IdxName)); err != nil {
		_ = bin.Close()
		return nil, fmt.Errorf("couldn't create the positions index: %w", err)
	} else if err := idx.Close(); err != nil {
		_ = bin.Close()
		return nil, fmt.Errorf("couldn't close the positions index: %w", err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		_ = bin.Close()
		return nil, fmt.Errorf("couldn't compress the positions data: %w", err)
	}
	// Remove any stale state files: reprocessing replaces the sidecar in
	// place, and the state stream is recreated lazily (a reprocess whose
	// parse fails before AddState must not keep the old state.bin).
	_ = os.Remove(filepath.Join(dir, StateBinName))
	_ = os.Remove(filepath.Join(dir, StateIdxName))
	// Same for the grenade tracks: Close rewrites tracks.json only when
	// this parse collected samples, so a stale file must go now (a failed
	// reprocess must not serve the previous parse's tracks).
	_ = os.Remove(filepath.Join(dir, TracksName))
	// Same for the inferno cell streams: Close rewrites fires.json only
	// when this parse collected samples, so a stale file must go now.
	_ = os.Remove(filepath.Join(dir, FiresName))
	// Same for the smoke voxel journals: Close rewrites smokevoxels.json
	// only when this parse captured logs, so a stale file must go now.
	_ = os.Remove(filepath.Join(dir, SmokeVoxName))
	// Same for the door timeline: Close rewrites doors.json only when
	// this parse observed doors, so a stale file must go now (a failed
	// reprocess must not serve the previous parse's poses).
	_ = os.Remove(filepath.Join(dir, DoorsName))
	return &Writer{
		dir:      dir,
		bin:      bin,
		enc:      enc,
		tickRate: tickRate,
		buf:      make([]byte, 0, BlockFrames*96),
		slotOf:   make(map[uint64]int),
		skipped:  make(map[uint64]bool),
		st: stateStream{
			dir:     dir,
			enc:     enc,
			intern:  map[string]uint8{unknownWeaponName: 0},
			names:   []string{unknownWeaponName},
			skipped: make(map[uint64]bool),
		},
		created: time.Now().UTC(),
	}, nil
}

// AddFrame encodes one frame (extract.PositionSink). The slot table grows
// on demand in first-seen key order — the initial roster claims its
// slots at the first non-empty frame, a key seen later APPENDS a slot
// (a covering bot joins mid-match; its samples must reach the screen),
// and a handed-out slot number is never renumbered — the index must stay
// stable for readers. Keys arriving when the table is full (maxSlots)
// are skipped with a log line instead of failing the parse. Flushes a
// zstd block every BlockFrames frames. players must not be retained by
// the caller side — it is only read here.
func (w *Writer) AddFrame(tick int32, players []extract.PositionPlayer) error {
	if w.closed {
		return errors.New("cannot add a frame after the writer is closed")
	}
	var mask uint16
	var bySlot [maxSlots]extract.PositionPlayer
	for _, p := range players {
		slot, ok := w.slotOf[p.SteamID]
		if !ok {
			if len(w.slots) >= maxSlots {
				w.logSkip(p.SteamID, "slot table full")
				continue
			}
			slot = len(w.slots)
			w.slotOf[p.SteamID] = slot
			w.slots = append(w.slots, p.SteamID)
		}
		if mask&(1<<uint(slot)) != 0 {
			// Duplicate key in one frame: the first sighting wins the
			// slot (kept as the invariant from the SteamID-0 era, when
			// every bot collided on one key — bot keys are distinct now).
			continue
		}
		mask |= 1 << uint(slot)
		bySlot[slot] = p
	}
	w.buf = encodeFrame(w.buf, tick, mask, &bySlot)
	w.frames++
	if w.frames-w.blockFirst >= BlockFrames {
		if err := w.flushBlock(); err != nil {
			return err
		}
	}
	return nil
}

// SetPlayerColors records the end-of-demo roster's raw
// m_iCompTeammateColor per SteamID (extract.RosterSink — CS2.md "Player
// scoreboard/radar colors"). Called once after the parse, before Close;
// Close resolves the map onto the locked slot order (a SteamID outside
// the slot table is ignored, a slot whose SteamID never reported a color
// records -1). Copying is deliberate: the caller's map must not be
// retained.
func (w *Writer) SetPlayerColors(colors map[uint64]int) {
	if len(colors) == 0 {
		w.colors = nil
		return
	}
	w.colors = make(map[uint64]int, len(colors))
	for id, c := range colors {
		w.colors[id] = c
	}
}

// logSkip records an unusable SteamID once per Writer.
func (w *Writer) logSkip(steamID uint64, why string) {
	if w.skipped[steamID] {
		return
	}
	w.skipped[steamID] = true
	slog.Warn("sidecar: player skipped from position stream", "steamId", steamID, "reason", why)
}

// flushBlock compresses the buffered frames and appends them to
// positions.bin, recording the block's index entry.
func (w *Writer) flushBlock() error {
	if len(w.buf) == 0 {
		return nil
	}
	w.comp = w.enc.EncodeAll(w.buf, w.comp[:0])
	n, err := w.bin.Write(w.comp)
	w.offset += int64(n)
	if err != nil {
		return fmt.Errorf("couldn't write the positions data: %w", err)
	}
	w.idx = append(w.idx, idxEntry{
		firstFrame: uint32(w.blockFirst),
		byteOffset: uint64(w.offset - int64(n)),
		frameCount: uint16(w.frames - w.blockFirst),
	})
	w.buf = w.buf[:0]
	w.blockFirst = w.frames
	return nil
}

// Close flushes the final partial block, writes positions.idx and
// meta.json, and returns the recorded metadata. tickRate is the demo's
// tick rate (values <= 0 fall back to the rate given to NewWriter). Close
// is single-shot: a second call returns an error.
func (w *Writer) Close(tickRate float64) (Meta, error) {
	var meta Meta
	if w.closed {
		return meta, errors.New("the writer is already closed")
	}
	w.closed = true
	if err := w.flushBlock(); err != nil {
		return meta, err
	}
	// State stream: flush its final block before the shared encoder
	// closes, then close state.bin (close is a no-op when the stream was
	// never used — no state files ship).
	if err := w.st.close(); err != nil {
		return meta, err
	}
	// Grenade flight tracks (tracks.go): one JSON document, or no file at
	// all when this parse collected none (a stale one was already removed
	// at NewWriter).
	if err := w.writeTracks(); err != nil {
		return meta, err
	}
	// Inferno cell streams (fires.go): one JSON document, or no file at
	// all when this parse collected none (a stale one was already removed
	// at NewWriter).
	if err := w.writeFires(); err != nil {
		return meta, err
	}
	// Smoke voxel journals (smokevoxels.go): one JSON document, or no
	// file at all when this parse captured none (a stale one was already
	// removed at NewWriter).
	if err := w.writeSmokeVoxels(); err != nil {
		return meta, err
	}
	// Door pose timeline (doors.go): one JSON document, or no file at
	// all when this parse observed no door entities (a stale one was
	// already removed at NewWriter).
	if err := w.writeDoors(); err != nil {
		return meta, err
	}
	// Replay event streams (events.go): always written, so every sidecar
	// imported with them carries the file (an empty stream is still a stream).
	if err := w.writeReplayEvents(); err != nil {
		return meta, err
	}
	if err := w.bin.Close(); err != nil {
		return meta, fmt.Errorf("couldn't close the positions file: %w", err)
	}
	if w.st.bin != nil {
		if err := w.st.bin.Close(); err != nil {
			return meta, fmt.Errorf("couldn't close the state file: %w", err)
		}
	}
	if err := w.enc.Close(); err != nil {
		return meta, fmt.Errorf("couldn't close the compressor: %w", err)
	}

	var idxRaw []byte
	for _, e := range w.idx {
		idxRaw = appendIdxEntry(idxRaw, e)
	}
	if err := os.WriteFile(filepath.Join(w.dir, IdxName), idxRaw, 0o644); err != nil {
		return meta, fmt.Errorf("couldn't write the positions index: %w", err)
	}

	tr := tickRate
	if tr <= 0 {
		tr = w.tickRate
	}
	meta = Meta{
		TickRate:   tr,
		SampleRate: SampleRate,
		Frames:     w.frames,
		Encoding:   Encoding,
		Players:    w.slots,
		CreatedAt:  w.created,
	}
	// Teammate colors (extract.RosterSink) resolved onto slot order: a
	// slot outside the delivered roster (or a parse that delivered none)
	// leaves the row nil — meta.json then carries no playerColors key and
	// readers fail soft to "no color".
	if len(w.colors) > 0 {
		row := make([]int, len(w.slots))
		for i, id := range w.slots {
			c, ok := w.colors[id]
			if !ok {
				c = -1 // the demo reported no color for this slot
			}
			row[i] = c
		}
		meta.PlayerColors = row
	}
	meta.DurationTicks = w.facts.DurationTicks
	meta.Map = w.facts.Map
	meta.SideSwitches = w.facts.SideSwitches
	meta.TeamNames = w.facts.TeamNames
	meta.Roster = w.facts.Roster
	meta.Rounds = w.facts.Rounds
	meta.RoundSides = w.facts.RoundSides
	meta.Voice = w.facts.Voice
	// State stream capability (state.go): weaponNames is written iff the
	// stream exists — the honest capability marker. A match without the
	// stream carries no key, and readers fail soft to "no state".
	if w.st.bin != nil {
		meta.WeaponNames = w.st.names
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return Meta{}, fmt.Errorf("couldn't write the match metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, MetaName), append(raw, '\n'), 0o644); err != nil {
		return Meta{}, fmt.Errorf("couldn't write the match metadata: %w", err)
	}
	return meta, nil
}
