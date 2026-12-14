package extract

import (
	"strings"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"

	"github.com/ChristianWSmith/spectra/internal/smokerule"
)

// Per-smoke voxel journal capture: CSmokeGrenadeProjectile's
// m_VoxelFrameData is an append-only framed log (pinned by
// TestGoldenSmokeVoxelFormat — u16 ordinal | u16 payloadLen | payload,
// carrying the smoke's simulation inputs: one seed occupancy list,
// per-frame rejection-word masks, a stop-seeding flag). This sampler keeps
// each smoke's FINAL log bytes VERBATIM — no decoding, no derived values
// — so a better decode or simulation can land later without re-importing
// (the r11 storage contract).
//
// Capture rules mirror the sibling streams (grenadepath.go, firecells.go):
//
//   - observable only: a smoke is sampled only while its entity is in the
//     demo's entity stream (InPVS) with readable props; an entity that
//     left keeps its last values in the parser, so those frames emit
//     nothing (never a frozen log);
//   - append-only growth: the log only ever grows (pinned), so the
//     buffer is re-read only when m_nVoxelFrameDataSize increases — the
//     final read IS the whole log;
//   - round-scoped: entity ids recycle across rounds, so the sampler's
//     generation state is labeled with the stored round (build.renumber's
//     dense 1..N) and a generation never inherits another round's id;
//   - gated exactly like the other sidecar streams (first counted round
//     on): a smoke outside the counted rounds has no stored row to join.
//
// Storage: the raw facts go to the analysis sidecar (asidecar, AddSmokeFacts);
// the pairing and the cell reconstruction are analysis's, and the replay's
// smoke cells are published in analysis.json. Nothing here reaches SQLite.
//
// Pairing (detonation/expiry) is analysis's, not the import's: encbuild runs
// smokerule.Pair over these stored facts on read, against the lifecycle events
// by entity id and tick window — because events may dispatch outside the
// frames the entity was observable in, and entity ids recycle across rounds.

// SmokeFactSink receives the parse's RAW smoke facts once at parse end
// (smokerule.Facts: the generations and the lifecycle events). Pairing and the
// cell reconstruction are analysis's (encbuild).
type SmokeFactSink interface {
	AddSmokeFacts(f smokerule.Facts) error
}

// voxLifeEvent is one lifecycle event (SmokeStart/SmokeExpired) kept for
// post-parse pairing: entity id, tick, and — for a start — the
// projectile's detonation position when the event carried one.
type voxLifeEvent struct {
	id      int
	tick    int
	x, y, z float64
	hasPos  bool
}

// smokeVoxGen is one smoke generation's capture state: the dense
// m_VoxelFrameData buffer (3072 slots — the networked array's fixed
// size), the walked size, and the observable window it lived in.
type smokeVoxGen struct {
	id        int
	round     int
	firstTick int
	lastTick  int
	size      int64
	buf       []byte
	// last origin seen while observable: the detonation-position fallback
	// (m_vSmokeDetonationPos and the SmokeStart projectile origin can both
	// be unavailable; the format probe accepts the same fallback).
	lastX, lastY, lastZ float64
	haveOrigin          bool
}

// smokeVoxSampler holds the per-parse capture state (one per Parse call).
type smokeVoxSampler struct {
	gens  []*smokeVoxGen
	alive map[int]*smokeVoxGen
	dets  []voxLifeEvent
	exps  []voxLifeEvent
}

const smokeVoxPrefix = "m_VoxelFrameData."

// noteDet / noteExp record the lifecycle events the analysis-side pairing
// reads (smokerule.Pair, run by encbuild on read).
func (s *smokeVoxSampler) noteDet(e events.SmokeStart, tick int) {
	rec := voxLifeEvent{id: e.GrenadeEntityID, tick: tick}
	if e.Projectile != nil {
		if o := e.Projectile.Position(); o.X != 0 || o.Y != 0 || o.Z != 0 {
			rec.x, rec.y, rec.z = o.X, o.Y, o.Z
			rec.hasPos = true
		}
	}
	s.dets = append(s.dets, rec)
}

func (s *smokeVoxSampler) noteExp(e events.SmokeExpired, tick int) {
	s.exps = append(s.exps, voxLifeEvent{id: e.GrenadeEntityID, tick: tick})
}

// frame observes every live smoke projectile this frame: a generation
// starts when its entity first appears in the stream, ends when it leaves
// (its last values stay in the parser — not observable), and its log
// buffer is refreshed only when the append-only size grew.
func (s *smokeVoxSampler) frame(round, tick int, gs *demoinfocs.GameState) {
	if s.alive == nil {
		s.alive = map[int]*smokeVoxGen{}
	}
	for id, g := range s.alive {
		if !smokeEntity(gs, id) {
			g.lastTick = tick
			delete(s.alive, id)
		}
	}
	for id, proj := range gs.GrenadeProjectiles() {
		ent := proj.Entity
		if ent == nil || ent.ServerClass() == nil ||
			!strings.Contains(ent.ServerClass().Name(), "SmokeGrenadeProjectile") ||
			!ent.InPVS() {
			continue
		}
		g := s.alive[id]
		if g == nil {
			g = &smokeVoxGen{id: id, round: round, firstTick: tick, lastTick: tick}
			s.alive[id] = g
			s.gens = append(s.gens, g)
		}
		g.lastTick = tick

		size, ok := smokeVoxNumProp(ent, "m_nVoxelFrameDataSize")
		if !ok || size <= 0 || size <= g.size {
			continue // no log yet, or append-only content below size is unchanged
		}
		buf := readSmokeVoxBuf(ent)
		if buf == nil {
			continue // no element resolved this frame: unobservable, never a frozen log
		}
		g.size = size
		g.buf = buf

		if o := ent.Position(); o.X != 0 || o.Y != 0 || o.Z != 0 {
			g.lastX, g.lastY, g.lastZ = o.X, o.Y, o.Z
			g.haveOrigin = true
		}
	}
}

// smokeEntity reports whether id is currently a smoke projectile in gs.
func smokeEntity(gs *demoinfocs.GameState, id int) bool {
	proj, ok := gs.GrenadeProjectiles()[id]
	if !ok || proj.Entity == nil || proj.Entity.ServerClass() == nil {
		return false
	}
	return strings.Contains(proj.Entity.ServerClass().Name(), "SmokeGrenadeProjectile")
}

// facts returns the capture as raw smoke facts (smokerule.Facts): every
// generation in creation order and every lifecycle event in event order. The
// pairing is NOT applied here (smokerule.Pair runs in analysis, on read).
// A generation's buffer is kept only up to its walked size: Pair reads
// nothing past it, and a buffer shorter than the size stays short, so the
// pairing's drops are unchanged.
func (s *smokeVoxSampler) facts() smokerule.Facts {
	gens := make([]smokerule.Generation, 0, len(s.gens))
	for _, g := range s.gens {
		gens = append(gens, g.raw())
	}
	return smokerule.Facts{Gens: gens, Dets: lifeRecs(s.dets), Exps: lifeRecs(s.exps)}
}

// raw is the generation's observation as the rule reads it.
func (g *smokeVoxGen) raw() smokerule.Generation {
	buf := g.buf
	if int64(len(buf)) > g.size {
		buf = buf[:g.size]
	}
	return smokerule.Generation{
		Entity: g.id, Round: g.round, FirstTick: g.firstTick, LastTick: g.lastTick,
		Size: g.size, Buf: buf,
		LastX: g.lastX, LastY: g.lastY, LastZ: g.lastZ, HaveOrigin: g.haveOrigin,
	}
}

// lifeRecs converts the captured lifecycle events to the rule's form.
func lifeRecs(recs []voxLifeEvent) []smokerule.Lifecycle {
	out := make([]smokerule.Lifecycle, 0, len(recs))
	for _, r := range recs {
		out = append(out, smokerule.Lifecycle{Entity: r.id, Tick: r.tick, X: r.x, Y: r.y, Z: r.z, HasPos: r.hasPos})
	}
	return out
}

// smokeVoxNumProp reads a numeric entity prop as int64 (the same value
// set demoinfocs exposes for integer sendtable props).
func smokeVoxNumProp(ent *st.Entity, name string) (int64, bool) {
	pv, ok := ent.PropertyValue(name)
	if !ok || pv.Any == nil {
		return 0, false
	}
	switch n := pv.Any.(type) {
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case uint8:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}

// readSmokeVoxBuf reads the networked m_VoxelFrameData element array into
// a dense 3072-slot buffer (index from the ".NNNN" suffix — the array's
// fixed slot count, pinned by TestGoldenSmokeVoxelNetworked). nil means no
// element resolved this frame (unobservable — never a zero-filled log).
func readSmokeVoxBuf(ent *st.Entity) []byte {
	buf := make([]byte, 3072)
	seen := 0
	for _, prop := range ent.Properties() {
		name := prop.Name()
		if !strings.HasPrefix(name, smokeVoxPrefix) {
			continue
		}
		idx, ok := smokeVoxElemIndex(name[len(smokeVoxPrefix):])
		if !ok || idx >= len(buf) {
			continue
		}
		pv := prop.Value()
		if pv.Any == nil {
			continue
		}
		v, ok := smokeVoxByteVal(pv.Any)
		if !ok {
			continue
		}
		buf[idx] = v
		seen++
	}
	if seen == 0 {
		return nil
	}
	return buf
}

func smokeVoxElemIndex(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

func smokeVoxByteVal(v any) (byte, bool) {
	switch n := v.(type) {
	case int8:
		return byte(n), true
	case int16:
		return byte(n), true
	case int32:
		return byte(n), true
	case int64:
		return byte(n), true
	case int:
		return byte(n), true
	case uint8:
		return n, true
	case uint16:
		return byte(n), true
	case uint32:
		return byte(n), true
	case uint64:
		return byte(n), true
	case uint:
		return byte(n), true
	case float32:
		return byte(n), true
	case float64:
		return byte(n), true
	default:
		return 0, false
	}
}
