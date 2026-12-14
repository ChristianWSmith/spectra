package extract

import (
	"fmt"
	"sort"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Per-frame inferno cell state: the firegrid behind every
// Molotov/Incendiary, sampled DURING the parse from the CInferno
// entity's networked props (m_fireCount, m_bFireIsBurning.NNNN,
// m_firePositions.NNNN — pinned populated on the golden demo by
// TestGoldenInfernoCellsNetworked), with the same capture-while-
// observable rule as the grenade tracks (grenadepath.go) and the door
// timeline (doors.go): an entity that left the demo's entity stream
// keeps its last values in the parser, so those frames are NOT sampled
// — never a frozen flag — and a cell whose flag or position is absent
// this frame emits nothing.
//
// What this buys the replay: cells ignite and DIE individually (the
// golden pin counts 9239 per-cell flips), so the replay can draw the
// area the fire actually occupies right now — including a partial
// extinguish (a smoke kills cells progressively; the area shrinks) —
// instead of one fixed-radius circle until expire.
//
// Storage: samples stream into the per-match sidecar (sidecar
// fires.go — the tracks stream's sibling, keyed by ROUND + inferno
// entity id), never into SQLite: this is derived replay geometry and a
// match without it simply draws the circle it draws today
// (pre-release policy: absence is ordinary runtime behavior).
//
// Round scoping: inferno entities die with their round, and entity
// ids are reused across the demo, so the sampler's change-compression
// state is keyed by the CURRENT stored round (build.renumber's dense
// 1..N — extract.go's sanitization gate delivers only counted rounds,
// whose stored number is len(a.rounds)) and reset whenever that round
// changes: a cell can never leak a previous round's burning state.

// FireCellSample is one change event for one inferno cell: the
// INFERNO entity id (the same id inferno_startburn/expire generic rows
// carry in payload `entityid` — NOT the projectile id the typed row
// carries), the cell index inside that inferno's firegrid, the frame's
// tick, the cell's absolute world position, and its burning flag AS
// CHANGED (the stream is change-compressed: a cell emits when it is
// first observed, when it ignites/dies, or when its position moves).
type FireCellSample struct {
	Entity  int
	Cell    int
	Tick    int
	X, Y, Z float32
	Burning bool
}

// FireCellSink receives the frame's CHANGED inferno cell states
// (round-scoped: samples are labeled with the stored round they belong
// to) and each fire's flame-out stamp (AddFireOut — events.InfernoFireOut,
// the frame the fire's LAST cell died, written to that fire's stream as
// fires.json's optional `o`). Implementations must not retain the slice.
// An error returned aborts the parse, exactly like PositionSink.
type FireCellSink interface {
	AddFireCells(round int, samples []FireCellSample) error
	// AddFireOut stamps ONE inferno's flame-out: the stored round, the
	// INFERNO entity id (the same key its cell samples carry) and the
	// frame's tick when events.InfernoFireOut dispatched — the active
	// set first reached zero, strictly before the entity's destruction
	// (demoinfocs dispatches it ONCE per inferno). Called only for
	// frames that passed the cell stream's gate, with the same round
	// label those samples got; a fire whose event never arrives simply
	// gets no stamp and its stream keeps no `o` (absence is ordinary —
	// the reader falls back to the end logic it has today).
	AddFireOut(round, entity, tick int) error
}

// fireOutRec is one buffered events.InfernoFireOut delivery waiting for
// its frame's FrameDone (extract.go): the INFERNO entity id and the
// frame's tick. The round is deliberately NOT resolved at event time —
// processInfernoFireOut runs BEFORE the frame's delayed handlers
// (RoundStart/RoundEnd), so stamping the round there could disagree with
// the stored round the frame's cell samples are labeled with; the flush
// stamps both together.
type fireOutRec struct {
	entity int
	tick   int
}

// cellGrid is the quantization grid (in world units) the sampler
// compares positions on: a cell's position is fixed for its inferno's
// life, so any movement larger than this is a real change (and anything
// smaller is float noise from the demo's fixed-point coords). 0.1 u is
// well under a radar pixel at any zoom.
const cellGrid = float32(0.1)

// fireCellKey identifies one cell's change-compression state: the
// inferno entity id and the cell index inside it, scoped to the
// sampler's current round (reset on round change — see the file header).
type fireCellKey struct {
	entity int
	cell   int
}

// fireCellState is the last EMITTED quantized state of one cell: the
// position grid points and the burning flag.
type fireCellState struct {
	x, y, z int32
	burning bool
}

// fireCellSampler holds the per-parse change-compression state (the
// grenadePathSampler's shape, keyed by entity+cell instead of entity
// alone, with round scoping bolted on because entity ids recycle).
type fireCellSampler struct {
	round int
	state map[fireCellKey]fireCellState
	// warn receives a diagnostic for a value that arrived with a type the
	// rule cannot read (the cell is skipped, never read as a default).
	warn func(message string)
}

// frame returns this frame's changed cell samples for round `round`, in
// entity-id then cell-index order (map iteration is non-deterministic —
// the sort keeps the sidecar byte-stable across parses of the same
// demo). An inferno is observed only while its entity is IN the demo's
// entity stream (InPVS) and carries readable props: anything else is an
// unobservable frame and emits nothing, never a frozen flag or a
// guessed position.
func (s *fireCellSampler) frame(round, tick int, gs *demoinfocs.GameState) []FireCellSample {
	if s.round != round {
		// New round: every inferno of the previous one is dead and its
		// entity id may be recycled — drop the state wholesale so a
		// recycled id can never inherit a previous round's flag.
		s.round = round
		s.state = nil
	}
	infs := gs.Infernos()
	if len(infs) == 0 {
		return nil
	}
	ids := make([]int, 0, len(infs))
	for id := range infs {
		ids = append(ids, id)
	}
	sort.Ints(ids)

	var out []FireCellSample
	for _, id := range ids {
		inf := infs[id]
		if inf == nil || inf.Entity == nil || !inf.Entity.InPVS() {
			continue
		}
		ent := inf.Entity
		cv, ok := ent.PropertyValue("m_fireCount")
		if !ok {
			continue // count never sent → unobservable frame, not "0 cells"
		}
		n, isInt := cv.Any.(int32)
		if !isInt {
			s.report(fmt.Sprintf("inferno %d: m_fireCount is %T, not int32; frame skipped", id, cv.Any))
			continue
		}
		if n <= 0 {
			continue
		}
		for i := int32(0); i < n; i++ {
			fv, ok := ent.PropertyValue(fmt.Sprintf("m_bFireIsBurning.%04d", i))
			if !ok {
				continue // flag never sent → no state, no diff across the gap
			}
			burning, isBool := fv.Any.(bool)
			if !isBool {
				s.report(fmt.Sprintf("inferno %d cell %d: m_bFireIsBurning is %T, not bool; cell skipped", id, i, fv.Any))
				continue
			}
			pos, ok := fireCellPos(ent, i)
			if !ok {
				continue // no absolute position → nothing honest to draw
			}
			cur := fireCellState{
				x: int32(pos[0] / cellGrid), y: int32(pos[1] / cellGrid), z: int32(pos[2] / cellGrid),
				burning: burning,
			}
			key := fireCellKey{entity: id, cell: int(i)}
			if prev, seen := s.state[key]; seen && prev == cur {
				continue // unchanged since the last emission (change-compression)
			}
			if s.state == nil {
				s.state = map[fireCellKey]fireCellState{}
			}
			s.state[key] = cur
			out = append(out, FireCellSample{
				Entity: id, Cell: int(i), Tick: tick,
				X: pos[0], Y: pos[1], Z: pos[2], Burning: burning,
			})
		}
	}
	return out
}

// report forwards a diagnostic to the parse's warnings (nil-safe).
func (s *fireCellSampler) report(message string) {
	if s.warn != nil {
		s.warn(message)
	}
}

// fireCellPos resolves one cell's absolute world position: the
// networked m_firePositions.NNNN when present (the golden demo resolves
// every cell that way), else origin + the m_fireX/Y/ZDelta.NNNN offsets.
// The offset path needs ALL THREE deltas, each an int32. demoinfocs'
// Inferno.Fires() reads a missing delta as 0; this rule does not: a
// missing or mistyped delta would place the cell on a guessed axis, so
// the cell has no position (ok=false, no row). ok=false also when
// neither path produced a value.
func fireCellPos(ent *st.Entity, i int32) ([3]float32, bool) {
	suffix := fmt.Sprintf("%04d", i)
	if pv, ok := ent.PropertyValue("m_firePositions." + suffix); ok {
		if v := pv.R3VecOrNil(); v != nil {
			return [3]float32{float32(v.X), float32(v.Y), float32(v.Z)}, true
		}
	}
	var d [3]int32
	for k, axis := range [3]string{"X", "Y", "Z"} {
		pv, ok := ent.PropertyValue("m_fire" + axis + "Delta." + suffix)
		if !ok {
			return [3]float32{}, false
		}
		v, isInt := pv.Any.(int32)
		if !isInt {
			return [3]float32{}, false
		}
		d[k] = v
	}
	o := ent.Position()
	return [3]float32{
		float32(o.X) + float32(d[0]),
		float32(o.Y) + float32(d[1]),
		float32(o.Z) + float32(d[2]),
	}, true
}
