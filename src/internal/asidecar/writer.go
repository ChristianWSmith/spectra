package asidecar

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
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

	// Tick stream: pending counted ticks and the speed rule's state
	// (mirrors extract's window collector addTicks, exactly).
	prev     map[string]tickPrev
	tHave    bool
	tLast    int32
	tTicks   []int32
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
	flags               byte
}

// tickSample is one positioned counted sample: the weapon index and the
// horizontal speed (hasSpeed false means no speed was derivable — NULL, not 0).
type tickSample struct {
	key      uint32
	weapon   uint32
	hasSpeed bool
	inAir    bool
	speed    uint64
}

// Tick sample flag bits (the speed-flags byte of a tick group).
const (
	tickFlagSpeed = 1 << 0
	tickFlagAir   = 1 << 1
)

type tickPrev struct {
	tick  int32
	round int
	x, y  float64
}

// Meta summarizes a written analysis file.
type Meta struct {
	Path   string
	Frames int // frames written (every AddFrame call)
	Ticks  int // counted ticks written
	Keys   int // distinct player keys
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
		prev:   make(map[string]tickPrev),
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
// the five float columns as XOR planes, flags).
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

// AddTicks stores one counted frame's tick samples: the weapon and the
// horizontal speed the window builder reads. The speed rule is extract's
// addTicks rule verbatim (previous positioned sample of the same player, on
// the immediately preceding counted tick, same round), so the stored value
// equals the one the window samples carry. A repeated tick is dropped.
func (w *Writer) AddTicks(tick int32, round int, tickRate float64, samples []models.TickSample) error {
	if w.closed {
		return errors.New("asidecar: AddTicks after Close")
	}
	if w.tHave && tick == w.tLast {
		return nil
	}
	start := len(w.tSamples)
	for _, s := range samples {
		if !s.HasPosition {
			delete(w.prev, s.SteamID)
			continue
		}
		ts := tickSample{inAir: s.InAir}
		if p, ok := w.prev[s.SteamID]; ok && w.tHave && p.tick == w.tLast {
			if v, ok := models.TickSpeed(p.tick, p.round, p.x, p.y, tick, round, s.X, s.Y, tickRate); ok {
				ts.hasSpeed = true
				ts.speed = math.Float64bits(v)
			}
		}
		w.prev[s.SteamID] = tickPrev{tick: tick, round: round, x: s.X, y: s.Y}
		key, err := strconv.ParseUint(s.SteamID, 10, 64)
		if err != nil {
			continue
		}
		ts.key = w.keyOf(key)
		ts.weapon = w.weaponOf(s.Weapon)
		w.tSamples = append(w.tSamples, ts)
	}
	w.tTicks = append(w.tTicks, tick)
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
	raw := encodeTickBlock(w.tTicks, w.tCounts, w.tSamples)
	w.tBlocks = append(w.tBlocks, pendingBlock{first: w.tTicks[0], last: w.tTicks[len(w.tTicks)-1], n: len(w.tTicks)})
	w.tData = append(w.tData, compress(raw))
	w.tTicks, w.tCounts, w.tSamples = w.tTicks[:0], w.tCounts[:0], w.tSamples[:0]
}

// encodeTickBlock lays out one tick block: tick deltas, per-tick counts, then
// one group per player (key index, member count, tick deltas, slots within
// the tick, weapon indices, speed flags, speed bits as XOR planes).
func encodeTickBlock(ticks []int32, counts []int, samples []tickSample) []byte {
	b := binary.AppendUvarint(nil, uint64(len(ticks)))
	var prev int64
	for _, t := range ticks {
		b = binary.AppendVarint(b, int64(t)-prev)
		prev = int64(t)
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
		// Flags per sample: bit 0 hasSpeed, bit 1 in air (the window builder's Air).
		for _, m := range g {
			var f byte
			if samples[m].hasSpeed {
				f |= tickFlagSpeed
			}
			if samples[m].inAir {
				f |= tickFlagAir
			}
			b = append(b, f)
		}
		vals := make([]uint64, len(g))
		for k, m := range g {
			vals[k] = samples[m].speed
		}
		b = appendPlanes(b, vals, 8)
	}
	return b
}

// AddDoors stores the parse's complete door pose timeline at full precision
// (encounter.DoorTrack, JSON-encoded: float64 round-trips exactly). Called
// once at parse end.
func (w *Writer) AddDoors(tracks []encounter.DoorTrack) error {
	if w.closed {
		return errors.New("asidecar: AddDoors after Close")
	}
	raw, err := json.Marshal(tracks)
	if err != nil {
		return fmt.Errorf("asidecar: encode doors: %w", err)
	}
	w.doors = compress(raw)
	w.nDoors = len(tracks)
	return nil
}

// smokeWire is one smoke generation as the analysis file stores it: the
// journal bytes verbatim plus the detonation and expiry facts. The resolved
// cell stream (extract.SmokeVoxRecord.Cells) is not stored; it is
// materialized from Log by the canonical reconstruction.
type smokeWire struct {
	Entity  int        `json:"e"`
	Round   int        `json:"r"`
	DetTick int        `json:"dt"`
	ExpTick int        `json:"et"`
	Det     [3]float64 `json:"p"`
	Log     []byte     `json:"log"`
}

// AddSmokeVoxels stores every smoke generation's voxel journal. Called once
// at parse end.
func (w *Writer) AddSmokeVoxels(recs []extract.SmokeVoxRecord) error {
	if w.closed {
		return errors.New("asidecar: AddSmokeVoxels after Close")
	}
	wire := make([]smokeWire, 0, len(recs))
	for _, r := range recs {
		wire = append(wire, smokeWire{
			Entity: r.Entity, Round: r.Round, DetTick: r.DetTick, ExpTick: r.ExpTick,
			Det: [3]float64{r.DetX, r.DetY, r.DetZ}, Log: r.Log,
		})
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return fmt.Errorf("asidecar: encode smoke voxels: %w", err)
	}
	w.smokes = compress(raw)
	w.nSmokes = len(recs)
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
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return Meta{}, fmt.Errorf("asidecar: rename: %w", err)
	}
	return Meta{Path: path, Frames: w.fTotal, Ticks: w.tTotal, Keys: len(w.keys),
		Doors: w.nDoors, Smokes: w.nSmokes, Bytes: int64(len(out))}, nil
}
