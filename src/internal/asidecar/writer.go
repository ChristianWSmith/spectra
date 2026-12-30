package asidecar

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// Writer buffers one match's analysis streams during the parse and writes
// the file atomically on Close. It satisfies extract.AnalysisSink. It never
// retains the caller's slices.
//
// On a failed parse the caller drops the Writer and removes the match's
// sidecar directory (which contains this file), so nothing partial survives.
type Writer struct {
	path   string // the analysis file (Path of the match directory)
	closed bool

	keyIdx map[uint64]uint32
	keys   []uint64
	wIdx   map[string]uint32
	weapon []string

	// Frames: pending samples of the open block.
	fTicks   []int32
	fCounts  []int
	fSamples []frameSample
	fBlocks  []pendingBlock
	fData    [][]byte
	fTotal   int

	// Voice section: one fact per delivered voice chunk, in delivery order
	// (Close groups them per speaker and sorts each group by tick).
	voice []extract.VoiceFact

	// Tick stream: pending counted ticks (tick, round, positioned samples).
	tHave    bool
	tLast    int32
	tTicks   []int32
	tRounds  []int
	tCounts  []int
	tSamples []tickSample
	tBlocks  []pendingBlock
	tData    [][]byte
	tTotal   int

	doors           []byte // compressed doors section (nil: none delivered)
	smokes          []byte // compressed smoke section (nil: none delivered)
	nDoors, nSmokes int    // counts reported in Meta
}

// pendingBlock is a block's table row before its byte offset is known.
type pendingBlock struct {
	first, last int32
	n           int
}

// frameSample is one alive player's stored sample: the float bit patterns and
// the flags byte (air, duck, side). Its position in the frame is its slot.
type frameSample struct {
	key                 uint32
	x, y, z, yaw, pitch uint32
	eye                 uint32 // the eye height's float bits (0 bits = unknown)
	flags               byte
}

// tickSample is one playing participant's counted sample: the weapon index, the in-air
// flag, the alive and has-position bits, and the feet position at full precision (float64
// bits). A sample without a position stores zero bits and HasPosition false: no position is
// fabricated. The speed is not stored: the EncounterBuild derivation computes it from
// consecutive positions (encounter.TickSpeed).
type tickSample struct {
	key     uint32
	weapon  uint32
	inAir   bool
	alive   bool
	hasPos  bool
	x, y, z uint64
}

// Tick sample flag bits (the flags byte of a tick group).
const (
	tickFlagAir    = 1 << 0
	tickFlagAlive  = 1 << 1
	tickFlagHasPos = 1 << 2
)

// Meta summarizes a written analysis file.
type Meta struct {
	Path   string
	Frames int // frames written (every AddFrame call)
	Ticks  int // counted ticks written
	Keys   int // distinct player keys
	// Voices is the number of voice facts written (zero is a valid empty section).
	Voices int
	// Doors is the number of door tracks stored; Smokes the number of smoke
	// journals. Zero when the section was not written.
	Doors  int
	Smokes int
	Bytes  int64 // file size
}

// NewWriter starts an analysis capture for the match whose sidecar directory
// is matchDir. Nothing touches the disk until Close.
func NewWriter(matchDir string) *Writer {
	return &Writer{
		path:   Path(matchDir),
		keyIdx: make(map[uint64]uint32),
		wIdx:   make(map[string]uint32),
	}
}

func (w *Writer) keyOf(k uint64) uint32 {
	if i, ok := w.keyIdx[k]; ok {
		return i
	}
	i := uint32(len(w.keys))
	w.keyIdx[k] = i
	w.keys = append(w.keys, k)
	return i
}

func (w *Writer) weaponOf(name string) uint32 {
	if i, ok := w.wIdx[name]; ok {
		return i
	}
	i := uint32(len(w.weapon))
	w.wIdx[name] = i
	w.weapon = append(w.weapon, name)
	return i
}

// AddFrame stores one frame's alive-player samples at full precision
// (extract.PositionPlayer, exactly as the parser emitted it).
func (w *Writer) AddFrame(tick int32, players []extract.PositionPlayer) error {
	if w.closed {
		return errors.New("asidecar: AddFrame after Close")
	}
	for _, p := range players {
		side, err := sideCode(p.Side)
		if err != nil {
			return err
		}
		flags := side << sideBit
		if p.Air {
			flags |= flagAir
		}
		if p.Duck {
			flags |= flagDuck
		}
		w.fSamples = append(w.fSamples, frameSample{
			key:   w.keyOf(p.SteamID),
			x:     math.Float32bits(p.X),
			y:     math.Float32bits(p.Y),
			z:     math.Float32bits(p.Z),
			yaw:   math.Float32bits(p.Yaw),
			pitch: math.Float32bits(p.Pitch),
			eye:   math.Float32bits(p.EyeZ),
			flags: flags,
		})
	}
	w.fTicks = append(w.fTicks, tick)
	w.fCounts = append(w.fCounts, len(players))
	w.fTotal++
	if len(w.fTicks) == BlockSize {
		w.flushFrames()
	}
	return nil
}

func (w *Writer) flushFrames() {
	if len(w.fTicks) == 0 {
		return
	}
	raw := encodeFrameBlock(w.fTicks, w.fCounts, w.fSamples)
	w.fBlocks = append(w.fBlocks, pendingBlock{first: w.fTicks[0], last: w.fTicks[len(w.fTicks)-1], n: len(w.fTicks)})
	w.fData = append(w.fData, compress(raw))
	w.fTicks, w.fCounts, w.fSamples = w.fTicks[:0], w.fCounts[:0], w.fSamples[:0]
}

// encodeFrameBlock lays out one block: tick deltas, per-frame sample counts,
// then one group per player (key index, member count, frame deltas, slots,
// the six float columns as XOR planes — x, y, z, yaw, pitch, eye height — then flags).
func encodeFrameBlock(ticks []int32, counts []int, samples []frameSample) []byte {
	b := binary.AppendUvarint(nil, uint64(len(ticks)))
	var prev int64
	for _, t := range ticks {
		b = binary.AppendVarint(b, int64(t)-prev)
		prev = int64(t)
	}
	for _, c := range counts {
		b = binary.AppendUvarint(b, uint64(c))
	}
	frameOf := make([]int, len(samples))
	slotOf := make([]int, len(samples))
	keys := make([]uint32, len(samples))
	i := 0
	for f, c := range counts {
		for s := 0; s < c; s++ {
			frameOf[i], slotOf[i] = f, s
			keys[i] = samples[i].key
			i++
		}
	}
	order := groupOrder(keys)
	var groups [][]int
	for start := 0; start < len(order); {
		end := start
		for end < len(order) && keys[order[end]] == keys[order[start]] {
			end++
		}
		groups = append(groups, order[start:end])
		start = end
	}
	b = binary.AppendUvarint(b, uint64(len(groups)))
	for _, g := range groups {
		b = binary.AppendUvarint(b, uint64(keys[g[0]]))
		b = binary.AppendUvarint(b, uint64(len(g)))
		prevF := 0
		for _, m := range g {
			b = binary.AppendUvarint(b, uint64(frameOf[m]-prevF))
			prevF = frameOf[m]
		}
		for _, m := range g {
			b = binary.AppendUvarint(b, uint64(slotOf[m]))
		}
		for _, col := range []func(frameSample) uint32{
			func(s frameSample) uint32 { return s.x },
			func(s frameSample) uint32 { return s.y },
			func(s frameSample) uint32 { return s.z },
			func(s frameSample) uint32 { return s.yaw },
			func(s frameSample) uint32 { return s.pitch },
			func(s frameSample) uint32 { return s.eye },
		} {
			vals := make([]uint64, len(g))
			for k, m := range g {
				vals[k] = uint64(col(samples[m]))
			}
			b = appendPlanes(b, vals, 4)
		}
		for _, m := range g {
			b = append(b, samples[m].flags)
		}
	}
	return b
}

// AddTicks stores one counted frame's tick samples: the round, and every playing participant's
// alive bit, weapon, in-air flag and feet position at full precision (Z included) when it has
// one. A participant without a position is kept with HasPosition false and zero position bits.
// The speed is derived by the analysis (encounter.TickSpeed), never stored here. A repeated
// tick is dropped.
func (w *Writer) AddTicks(tick int32, round int, samples []models.TickSample) error {
	if w.closed {
		return errors.New("asidecar: AddTicks after Close")
	}
	if w.tHave && tick == w.tLast {
		return nil
	}
	start := len(w.tSamples)
	for _, s := range samples {
		ts := tickSample{inAir: s.InAir, alive: s.Alive, hasPos: s.HasPosition}
		if s.HasPosition {
			ts.x, ts.y, ts.z = math.Float64bits(s.X), math.Float64bits(s.Y), math.Float64bits(s.Z)
		}
		key, err := strconv.ParseUint(s.SteamID, 10, 64)
		if err != nil {
			continue
		}
		ts.key = w.keyOf(key)
		ts.weapon = w.weaponOf(s.Weapon)
		w.tSamples = append(w.tSamples, ts)
	}
	w.tTicks = append(w.tTicks, tick)
	w.tRounds = append(w.tRounds, round)
	w.tCounts = append(w.tCounts, len(w.tSamples)-start)
	w.tLast, w.tHave = tick, true
	w.tTotal++
	if len(w.tTicks) == BlockSize {
		w.flushTicks()
	}
	return nil
}

func (w *Writer) flushTicks() {
	if len(w.tTicks) == 0 {
		return
	}
	raw := encodeTickBlock(w.tTicks, w.tRounds, w.tCounts, w.tSamples)
	w.tBlocks = append(w.tBlocks, pendingBlock{first: w.tTicks[0], last: w.tTicks[len(w.tTicks)-1], n: len(w.tTicks)})
	w.tData = append(w.tData, compress(raw))
	w.tTicks, w.tRounds, w.tCounts, w.tSamples = w.tTicks[:0], w.tRounds[:0], w.tCounts[:0], w.tSamples[:0]
}

// encodeTickBlock lays out one tick block: tick deltas, per-tick rounds and counts, then
// one group per player (key index, member count, tick deltas, slots within the tick,
// weapon indices, flags, then X, Y and Z positions as XOR planes).
func encodeTickBlock(ticks []int32, rounds []int, counts []int, samples []tickSample) []byte {
	b := binary.AppendUvarint(nil, uint64(len(ticks)))
	var prev int64
	for _, t := range ticks {
		b = binary.AppendVarint(b, int64(t)-prev)
		prev = int64(t)
	}
	for _, r := range rounds {
		b = binary.AppendUvarint(b, uint64(r))
	}
	for _, c := range counts {
		b = binary.AppendUvarint(b, uint64(c))
	}
	tickOf := make([]int, len(samples))
	slotOf := make([]int, len(samples))
	keys := make([]uint32, len(samples))
	i := 0
	for ti, c := range counts {
		for s := 0; s < c; s++ {
			tickOf[i], slotOf[i] = ti, s
			keys[i] = samples[i].key
			i++
		}
	}
	order := groupOrder(keys)
	var groups [][]int
	for start := 0; start < len(order); {
		end := start
		for end < len(order) && keys[order[end]] == keys[order[start]] {
			end++
		}
		groups = append(groups, order[start:end])
		start = end
	}
	b = binary.AppendUvarint(b, uint64(len(groups)))
	for _, g := range groups {
		b = binary.AppendUvarint(b, uint64(keys[g[0]]))
		b = binary.AppendUvarint(b, uint64(len(g)))
		prevT := 0
		for _, m := range g {
			b = binary.AppendUvarint(b, uint64(tickOf[m]-prevT))
			prevT = tickOf[m]
		}
		for _, m := range g {
			b = binary.AppendUvarint(b, uint64(slotOf[m]))
		}
		for _, m := range g {
			b = binary.AppendUvarint(b, uint64(samples[m].weapon))
		}
		// Flags per sample: air (the window builder's Air), alive, has-position.
		for _, m := range g {
			var f byte
			if samples[m].inAir {
				f |= tickFlagAir
			}
			if samples[m].alive {
				f |= tickFlagAlive
			}
			if samples[m].hasPos {
				f |= tickFlagHasPos
			}
			b = append(b, f)
		}
		xs := make([]uint64, len(g))
		ys := make([]uint64, len(g))
		zs := make([]uint64, len(g))
		for k, m := range g {
			xs[k], ys[k], zs[k] = samples[m].x, samples[m].y, samples[m].z
		}
		b = appendPlanes(b, xs, 8)
		b = appendPlanes(b, ys, 8)
		b = appendPlanes(b, zs, 8)
	}
	return b
}

// AddVoice stores one accepted voice chunk's analysis fact (no payload). It is called on the
// same gate as the replay voice sink, in the same order, so the two agree chunk for chunk.
func (w *Writer) AddVoice(f extract.VoiceFact) error {
	if w.closed {
		return errors.New("asidecar: AddVoice after Close")
	}
	w.voice = append(w.voice, f)
	return nil
}

// encodeVoiceSection lays out the voice facts columnar, one group per speaker in
// first-appearance order: the speaker's XUID, the member count, tick deltas (the group is
// stable-sorted by tick, so equal ticks keep delivery order), section numbers, and one flag
// byte per member (bit 0 caster). An empty input is a valid one-byte section (zero speakers).
func encodeVoiceSection(facts []extract.VoiceFact) []byte {
	var speakers []uint64
	groupOf := make(map[uint64]int)
	var groups [][]extract.VoiceFact
	for _, f := range facts {
		gi, ok := groupOf[f.Speaker]
		if !ok {
			gi = len(speakers)
			groupOf[f.Speaker] = gi
			speakers = append(speakers, f.Speaker)
			groups = append(groups, nil)
		}
		groups[gi] = append(groups[gi], f)
	}
	b := binary.AppendUvarint(nil, uint64(len(groups)))
	for gi, g := range groups {
		slices.SortStableFunc(g, func(a, c extract.VoiceFact) int { return cmp.Compare(a.Tick, c.Tick) })
		b = binary.AppendUvarint(b, speakers[gi])
		b = binary.AppendUvarint(b, uint64(len(g)))
		var prev int64
		for _, f := range g {
			b = binary.AppendVarint(b, int64(f.Tick)-prev)
			prev = int64(f.Tick)
		}
		for _, f := range g {
			b = binary.AppendUvarint(b, uint64(f.Section))
		}
		for _, f := range g {
			var flag byte
			if f.Caster {
				flag |= voiceFlagCaster
			}
			b = append(b, flag)
		}
	}
	return b
}

// voiceFlagCaster is the caster bit of a voice member's flag byte.
const voiceFlagCaster = 1 << 0

// AddDoorFacts stores the parse's RAW door facts at full precision
// (doorrule.Facts, JSON-encoded: float64 round-trips exactly). The state rule
// is not applied here; encbuild applies it on read. Called once at parse end.
func (w *Writer) AddDoorFacts(f doorrule.Facts) error {
	if w.closed {
		return errors.New("asidecar: AddDoorFacts after Close")
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("asidecar: encode doors: %w", err)
	}
	w.doors = compress(raw)
	w.nDoors = len(f.Tracks)
	return nil
}

// AddSmokeFacts stores the parse's RAW smoke facts (smokerule.Facts, JSON;
// the byte fields base64-encode exactly). Pairing is not applied here; encbuild
// runs smokerule.Pair on read. Called once at parse end.
func (w *Writer) AddSmokeFacts(f smokerule.Facts) error {
	if w.closed {
		return errors.New("asidecar: AddSmokeFacts after Close")
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("asidecar: encode smoke facts: %w", err)
	}
	w.smokes = compress(raw)
	w.nSmokes = len(f.Gens)
	return nil
}

// Close flushes the open blocks and writes the file atomically (tmp + rename
// in the same directory). Calling Close twice is an error.
func (w *Writer) Close() (Meta, error) {
	if w.closed {
		return Meta{}, errors.New("asidecar: writer already closed")
	}
	w.closed = true
	w.flushFrames()
	w.flushTicks()
	voice := compress(encodeVoiceSection(w.voice))

	ix := index{Version: Version, Keys: w.keys, Weapons: w.weapon}
	if ix.Keys == nil {
		ix.Keys = []uint64{}
	}
	if ix.Weapons == nil {
		ix.Weapons = []string{}
	}
	out := make([]byte, headerSize)
	add := func(data []byte) (uint64, uint64) {
		off, n := uint64(len(out)), uint64(len(data))
		out = append(out, data...)
		return off, n
	}
	for i, d := range w.fData {
		off, n := add(d)
		ix.Frames = append(ix.Frames, blockRef{First: w.fBlocks[i].first, Last: w.fBlocks[i].last, N: w.fBlocks[i].n, Off: off, Len: n})
	}
	for i, d := range w.tData {
		off, n := add(d)
		ix.Ticks = append(ix.Ticks, blockRef{First: w.tBlocks[i].first, Last: w.tBlocks[i].last, N: w.tBlocks[i].n, Off: off, Len: n})
	}
	{
		off, n := add(voice)
		ix.Voice = section{Off: off, Len: n}
	}
	if w.doors != nil {
		off, n := add(w.doors)
		ix.Doors = section{Off: off, Len: n}
	}
	if w.smokes != nil {
		off, n := add(w.smokes)
		ix.Smokes = section{Off: off, Len: n}
	}
	idx, err := json.Marshal(&ix)
	if err != nil {
		return Meta{}, fmt.Errorf("asidecar: encode index: %w", err)
	}
	copy(out[:4], magic)
	putLE32(out[4:8], Version)
	putLE64(out[8:16], uint64(len(out)))
	putLE64(out[16:24], uint64(len(idx)))
	out = append(out, idx...)

	if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
		return Meta{}, fmt.Errorf("asidecar: mkdir: %w", err)
	}
	path := w.path
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return Meta{}, fmt.Errorf("asidecar: write: %w", err)
	}
	if err := atomicfile.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return Meta{}, fmt.Errorf("asidecar: rename: %w", err)
	}
	return Meta{Path: path, Frames: w.fTotal, Ticks: w.tTotal, Keys: len(w.keys),
		Voices: len(w.voice), Doors: w.nDoors, Smokes: w.nSmokes, Bytes: int64(len(out))}, nil
}
