package asidecar

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// Reader serves one match's analysis file with range access. It
// reads the file once at Open; blocks are decoded on demand.
type Reader struct {
	data []byte
	ix   index
}

// Frame is one stored frame: the alive players at Tick, in the order the
// parser emitted them. Players is nil for an empty frame.
type Frame struct {
	Tick    int32
	Players []extract.PositionPlayer
}

// Open reads the analysis file of the match whose sidecar directory is
// matchDir. A missing file is reported with an error wrapping
// os.ErrNotExist; a malformed one wraps ErrCorrupt.
func Open(matchDir string) (*Reader, error) {
	data, err := os.ReadFile(Path(matchDir))
	if err != nil {
		return nil, err
	}
	idxOff, idxLen, err := checkHeader(data)
	if err != nil {
		return nil, err
	}
	var ix index
	if err := json.Unmarshal(data[idxOff:idxOff+idxLen], &ix); err != nil {
		return nil, fmt.Errorf("%w: index: %v", ErrCorrupt, err)
	}
	if ix.Version != Version {
		return nil, fmt.Errorf("%w: index version %d", ErrCorrupt, ix.Version)
	}
	r := &Reader{data: data, ix: ix}
	for _, refs := range [][]blockRef{ix.Frames, ix.Ticks} {
		for _, b := range refs {
			if b.Off < headerSize || b.Off > idxOff || b.Len > idxOff-b.Off {
				return nil, fmt.Errorf("%w: block out of range", ErrCorrupt)
			}
		}
	}
	// A file written before the voice section existed has no such section
	// in its index, and its tick blocks predate the alive, has-position and
	// Z fields. It must fail here, not decode as "no voice" or as dead players.
	if ix.Voice.Len == 0 {
		return nil, fmt.Errorf("%w: no voice section (written before the current layout)", ErrCorrupt)
	}
	return r, nil
}

// TickSample is one playing participant's counted-tick values: the alive bit, and the feet
// position at full precision with its Z when HasPosition (the analysis derives the speed from
// consecutive positions). Without a position, X, Y and Z are zero and must not be read as one.
type TickSample struct {
	SteamID     uint64
	Weapon      string
	InAir       bool
	Alive       bool
	HasPosition bool
	X, Y, Z     float64
}

// TickFrame is one counted tick's samples, in the order they were written
// (grouped per player on disk; restored to the written order here).
type TickFrame struct {
	Tick    int32
	Round   int
	Samples []TickSample
}

// VoiceFact is re-exported for readers of the voice section.
type VoiceFact = extract.VoiceFact

// Frames returns the stored frames whose tick lies in [from, to] (inclusive),
// in stored order. cb (when non-nil) is called before each frame block is
// walked and once at the end, with the blocks done and the blocks in the file.
func (r *Reader) Frames(from, to int32, cb func(done, total int)) ([]Frame, error) {
	var out []Frame
	for i, b := range r.ix.Frames {
		if cb != nil {
			cb(i, len(r.ix.Frames))
		}
		if b.Last < from || b.First > to {
			continue
		}
		raw, err := r.block(b)
		if err != nil {
			return nil, err
		}
		frames, err := decodeFrameBlock(raw, r.ix.Keys)
		if err != nil {
			return nil, err
		}
		for _, f := range frames {
			if f.Tick >= from && f.Tick <= to {
				out = append(out, f)
			}
		}
	}
	if cb != nil {
		cb(len(r.ix.Frames), len(r.ix.Frames))
	}
	return out, nil
}

// FrameCount is the number of stored frames (one per demo frame the parser
// emitted). Frame indexes run 0..FrameCount-1 in stored order.
func (r *Reader) FrameCount() int {
	n := 0
	for _, b := range r.ix.Frames {
		n += b.N
	}
	return n
}

// FramesAt returns the stored frames with index in [from, to), in stored
// order. Indexes are clamped to the file; a block is decoded only when it
// overlaps the range.
func (r *Reader) FramesAt(from, to int) ([]Frame, error) {
	var out []Frame
	base := 0
	for _, b := range r.ix.Frames {
		lo, hi := base, base+b.N
		base = hi
		if hi <= from || lo >= to {
			continue
		}
		raw, err := r.block(b)
		if err != nil {
			return nil, err
		}
		frames, err := decodeFrameBlock(raw, r.ix.Keys)
		if err != nil {
			return nil, err
		}
		if len(frames) != b.N {
			return nil, fmt.Errorf("%w: frame block count", ErrCorrupt)
		}
		start := max(from, lo) - lo
		end := min(to, hi) - lo
		out = append(out, frames[start:end]...)
	}
	return out, nil
}

// Ticks returns the counted tick samples whose tick lies in [from, to], keeping only the
// samples that carry a position: this is the view every analysis consumer reads (the
// encounter build's speed and windows). The participants without a position are on
// RawTicks. This is the one place that filters on HasPosition.
func (r *Reader) Ticks(from, to int32) ([]TickFrame, error) {
	raw, err := r.RawTicks(from, to)
	if err != nil {
		return nil, err
	}
	for i := range raw {
		kept := raw[i].Samples[:0]
		for _, s := range raw[i].Samples {
			if s.HasPosition {
				kept = append(kept, s)
			}
		}
		raw[i].Samples = kept
	}
	return raw, nil
}

// RawTicks returns every counted tick whose tick lies in [from, to] with all of its playing
// participants, including those without a position (Alive and HasPosition say which).
func (r *Reader) RawTicks(from, to int32) ([]TickFrame, error) {
	var out []TickFrame
	for _, b := range r.ix.Ticks {
		if b.Last < from || b.First > to {
			continue
		}
		raw, err := r.block(b)
		if err != nil {
			return nil, err
		}
		ticks, err := decodeTickBlock(raw, r.ix.Keys, r.ix.Weapons)
		if err != nil {
			return nil, err
		}
		for _, t := range ticks {
			if t.Tick >= from && t.Tick <= to {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// Voice returns the voice facts whose tick lies in [from, to]. Facts come grouped per speaker
// (first-appearance order), each group in tick order with equal ticks in delivery order, so
// Voice(MinInt32, MaxInt32) is the full section and a range read is its filtered subset.
func (r *Reader) Voice(from, to int32) ([]VoiceFact, error) {
	raw, err := r.section(r.ix.Voice)
	if err != nil {
		return nil, err
	}
	groups, err := decodeVoiceSection(raw)
	if err != nil {
		return nil, err
	}
	var out []VoiceFact
	for _, g := range groups {
		lo := sort.Search(len(g), func(i int) bool { return g[i].Tick >= from })
		hi := sort.Search(len(g), func(i int) bool { return g[i].Tick > to })
		out = append(out, g[lo:hi]...)
	}
	return out, nil
}

// decodeVoiceSection parses the voice section into one tick-ordered group per speaker. A group
// whose ticks decrease is corrupt: the writer never produces one.
func decodeVoiceSection(raw []byte) ([][]VoiceFact, error) {
	c := &cursor{b: raw}
	n, err := c.count(3)
	if err != nil {
		return nil, err
	}
	groups := make([][]VoiceFact, 0, n)
	for gi := 0; gi < n; gi++ {
		speaker, err := c.uvarint()
		if err != nil {
			return nil, err
		}
		m, err := c.count(3)
		if err != nil {
			return nil, err
		}
		ticks := make([]int64, m)
		var prev int64
		for k := range ticks {
			d, err := c.varint()
			if err != nil {
				return nil, err
			}
			if k > 0 && d < 0 {
				return nil, fmt.Errorf("%w: voice ticks out of order", ErrCorrupt)
			}
			prev += d
			if prev < math.MinInt32 || prev > math.MaxInt32 {
				return nil, fmt.Errorf("%w: voice tick out of range", ErrCorrupt)
			}
			ticks[k] = prev
		}
		sections := make([]uint64, m)
		for k := range sections {
			if sections[k], err = c.uvarint(); err != nil {
				return nil, err
			}
			if sections[k] > math.MaxUint32 {
				return nil, fmt.Errorf("%w: voice section out of range", ErrCorrupt)
			}
		}
		flags, err := c.take(m)
		if err != nil {
			return nil, err
		}
		g := make([]VoiceFact, m)
		for k := range g {
			g[k] = VoiceFact{
				Tick:    int32(ticks[k]),
				Speaker: speaker,
				Caster:  flags[k]&voiceFlagCaster != 0,
				Section: uint32(sections[k]),
			}
		}
		groups = append(groups, g)
	}
	if c.remaining() != 0 {
		return nil, fmt.Errorf("%w: voice section has trailing bytes", ErrCorrupt)
	}
	return groups, nil
}

// DoorFacts returns the stored raw door facts (the zero Facts when none were
// written: no tracks, no round bounds).
func (r *Reader) DoorFacts() (doorrule.Facts, error) {
	if r.ix.Doors.Len == 0 {
		return doorrule.Facts{}, nil
	}
	raw, err := r.section(r.ix.Doors)
	if err != nil {
		return doorrule.Facts{}, err
	}
	var f doorrule.Facts
	if err := json.Unmarshal(raw, &f); err != nil {
		return doorrule.Facts{}, fmt.Errorf("%w: doors: %v", ErrCorrupt, err)
	}
	return f, nil
}

// SmokeFacts returns the stored raw smoke facts (the zero Facts when none
// were written).
func (r *Reader) SmokeFacts() (smokerule.Facts, error) {
	if r.ix.Smokes.Len == 0 {
		return smokerule.Facts{}, nil
	}
	raw, err := r.section(r.ix.Smokes)
	if err != nil {
		return smokerule.Facts{}, err
	}
	var f smokerule.Facts
	if err := json.Unmarshal(raw, &f); err != nil {
		return smokerule.Facts{}, fmt.Errorf("%w: smoke facts: %v", ErrCorrupt, err)
	}
	return f, nil
}

func (r *Reader) section(s section) ([]byte, error) {
	if s.Off < headerSize || s.Off+s.Len > uint64(len(r.data)) {
		return nil, fmt.Errorf("%w: section out of range", ErrCorrupt)
	}
	return decompress(r.data[s.Off : s.Off+s.Len])
}

// FirstSightings returns players with each SteamID kept once, at its first
// sighting in the frame. The parser may emit one key twice in a frame; the
// replay sidecar kept the first, and consumers that must agree with it use
// this. A frame without duplicate keys is returned unchanged.
func FirstSightings(players []extract.PositionPlayer) []extract.PositionPlayer {
	for i := range players {
		for j := 0; j < i; j++ {
			if players[j].SteamID != players[i].SteamID {
				continue
			}
			kept := append([]extract.PositionPlayer(nil), players[:i]...)
			for _, p := range players[i+1:] {
				if !slices.ContainsFunc(kept, func(q extract.PositionPlayer) bool { return q.SteamID == p.SteamID }) {
					kept = append(kept, p)
				}
			}
			return kept
		}
	}
	return players
}

func (r *Reader) block(b blockRef) ([]byte, error) {
	return decompress(r.data[b.Off : b.Off+b.Len])
}

func decodeFrameBlock(raw []byte, keys []uint64) ([]Frame, error) {
	c := &cursor{b: raw}
	n, err := c.count(1)
	if err != nil {
		return nil, err
	}
	ticks := make([]int32, n)
	var prev int64
	for i := range ticks {
		d, err := c.varint()
		if err != nil {
			return nil, err
		}
		prev += d
		ticks[i] = int32(prev)
	}
	counts := make([]int, n)
	total := 0
	for i := range counts {
		v, err := c.count(0)
		if err != nil {
			return nil, err
		}
		counts[i] = v
		total += v
	}
	players := make([][]extract.PositionPlayer, n)
	for i, cnt := range counts {
		if cnt > 0 {
			players[i] = make([]extract.PositionPlayer, cnt)
		}
	}
	groups, err := c.count(1)
	if err != nil {
		return nil, err
	}
	filled := 0
	for g := 0; g < groups; g++ {
		kidx, err := c.uvarint()
		if err != nil {
			return nil, err
		}
		if kidx >= uint64(len(keys)) {
			return nil, fmt.Errorf("%w: key index", ErrCorrupt)
		}
		m, err := c.count(1)
		if err != nil {
			return nil, err
		}
		frames := make([]int, m)
		prevF := 0
		for k := range frames {
			d, err := c.uvarint()
			if err != nil {
				return nil, err
			}
			prevF += int(d)
			frames[k] = prevF
		}
		slots := make([]int, m)
		for k := range slots {
			s, err := c.uvarint()
			if err != nil {
				return nil, err
			}
			slots[k] = int(s)
		}
		var cols [6][]uint64
		for ci := range cols {
			cols[ci], err = c.planes(m, 4)
			if err != nil {
				return nil, err
			}
		}
		flags, err := c.take(m)
		if err != nil {
			return nil, err
		}
		for k := 0; k < m; k++ {
			f := frames[k]
			if f >= n || slots[k] >= counts[f] {
				return nil, fmt.Errorf("%w: sample position", ErrCorrupt)
			}
			side, err := sideString(flags[k] >> sideBit)
			if err != nil {
				return nil, err
			}
			players[f][slots[k]] = extract.PositionPlayer{
				SteamID: keys[kidx],
				X:       math.Float32frombits(uint32(cols[0][k])),
				Y:       math.Float32frombits(uint32(cols[1][k])),
				Z:       math.Float32frombits(uint32(cols[2][k])),
				Yaw:     math.Float32frombits(uint32(cols[3][k])),
				Pitch:   math.Float32frombits(uint32(cols[4][k])),
				Air:     flags[k]&flagAir != 0,
				Duck:    flags[k]&flagDuck != 0,
				Side:    side,
				EyeZ:    math.Float32frombits(uint32(cols[5][k])),
			}
			filled++
		}
	}
	if filled != total {
		return nil, fmt.Errorf("%w: sample count", ErrCorrupt)
	}
	out := make([]Frame, n)
	for i := range out {
		out[i] = Frame{Tick: ticks[i], Players: players[i]}
	}
	return out, nil
}

func decodeTickBlock(raw []byte, keys []uint64, weapons []string) ([]TickFrame, error) {
	c := &cursor{b: raw}
	n, err := c.count(1)
	if err != nil {
		return nil, err
	}
	ticks := make([]int32, n)
	var prev int64
	for i := range ticks {
		d, err := c.varint()
		if err != nil {
			return nil, err
		}
		prev += d
		ticks[i] = int32(prev)
	}
	rounds := make([]int, n)
	for i := range rounds {
		v, err := c.uvarint()
		if err != nil {
			return nil, err
		}
		rounds[i] = int(v)
	}
	counts := make([]int, n)
	total := 0
	for i := range counts {
		v, err := c.count(0)
		if err != nil {
			return nil, err
		}
		counts[i] = v
		total += v
	}
	samples := make([][]TickSample, n)
	for i, cnt := range counts {
		if cnt > 0 {
			samples[i] = make([]TickSample, cnt)
		}
	}
	groups, err := c.count(1)
	if err != nil {
		return nil, err
	}
	filled := 0
	for g := 0; g < groups; g++ {
		kidx, err := c.uvarint()
		if err != nil {
			return nil, err
		}
		if kidx >= uint64(len(keys)) {
			return nil, fmt.Errorf("%w: key index", ErrCorrupt)
		}
		m, err := c.count(1)
		if err != nil {
			return nil, err
		}
		ticksOf := make([]int, m)
		prevT := 0
		for k := range ticksOf {
			d, err := c.uvarint()
			if err != nil {
				return nil, err
			}
			prevT += int(d)
			ticksOf[k] = prevT
		}
		slots := make([]int, m)
		for k := range slots {
			s, err := c.uvarint()
			if err != nil {
				return nil, err
			}
			slots[k] = int(s)
		}
		weapon := make([]uint64, m)
		for k := range weapon {
			if weapon[k], err = c.uvarint(); err != nil {
				return nil, err
			}
		}
		flags, err := c.take(m)
		if err != nil {
			return nil, err
		}
		xs, err := c.planes(m, 8)
		if err != nil {
			return nil, err
		}
		ys, err := c.planes(m, 8)
		if err != nil {
			return nil, err
		}
		zs, err := c.planes(m, 8)
		if err != nil {
			return nil, err
		}
		for k := 0; k < m; k++ {
			ti := ticksOf[k]
			if ti >= n || slots[k] >= counts[ti] || weapon[k] >= uint64(len(weapons)) {
				return nil, fmt.Errorf("%w: tick sample position", ErrCorrupt)
			}
			samples[ti][slots[k]] = TickSample{
				SteamID:     keys[kidx],
				Weapon:      weapons[weapon[k]],
				InAir:       flags[k]&tickFlagAir != 0,
				Alive:       flags[k]&tickFlagAlive != 0,
				HasPosition: flags[k]&tickFlagHasPos != 0,
				X:           math.Float64frombits(xs[k]),
				Y:           math.Float64frombits(ys[k]),
				Z:           math.Float64frombits(zs[k]),
			}
			filled++
		}
	}
	if filled != total {
		return nil, fmt.Errorf("%w: tick sample count", ErrCorrupt)
	}
	out := make([]TickFrame, n)
	for i := range out {
		out[i] = TickFrame{Tick: ticks[i], Round: rounds[i], Samples: samples[i]}
	}
	return out, nil
}
