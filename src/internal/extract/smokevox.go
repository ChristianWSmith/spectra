package extract

import (
	"sort"
	"strings"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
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
// Storage: one record per smoke generation into the per-match sidecar
// (sidecar smokevoxels.go — the fires stream's sibling), never into
// SQLite: this is derived replay geometry, and a match without it simply
// draws the fixed-radius circle it draws today (pre-release policy:
// absence is ordinary runtime behavior).
//
// Pairing (detonation/expiry) is done at finish() against the lifecycle
// events by entity id and tick window — the same rule the format probe's
// nearestSmokeRec uses — because events may dispatch outside the frames
// the entity was observable in, and entity ids recycle across rounds.

// SmokeVoxRecord is one smoke generation's captured journal: the stored
// round it lived in, its entity id, the detonation tick and position
// (world = det + (cell − 15.5)·20 per axis, 20 u cells — the mapping
// pinned on golden), the expiry tick (0 when the demo never sent
// SmokeExpired for it), the log bytes verbatim (m_VoxelFrameData
// walked exactly to m_nVoxelFrameDataSize), and — materialized after the
// parse by the canonical reconstruction (internal/smokevox: decode →
// growth → HE carve) — the resolved cell delta stream the sidecar stores
// so the replay draws the SAME cells visibility stamped against.
type SmokeVoxRecord struct {
	Entity  int
	Round   int
	DetTick int
	ExpTick int
	DetX    float64
	DetY    float64
	DetZ    float64
	Log     []byte
	// Cells is the resolved +cell/−cell delta stream (smokevox.Delta,
	// ticks ascending). nil when the journal did not decode — the replay
	// then falls back to reconstructing from Log, and visibility fell
	// back to the sphere.
	Cells []smokevox.Delta
}

// SmokeVoxSink receives every captured smoke generation in ONE batch
// after the parse ends (the log is only final then — the entity must have
// left the stream or the demo ended). Implementations must not retain the
// slice's inner slices. An error returned aborts the parse's result,
// exactly like the other sinks' post-parse deliveries.
type SmokeVoxSink interface {
	AddSmokeVoxels(recs []SmokeVoxRecord) error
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

// noteDet / noteExp record the lifecycle events for finish()'s pairing.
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

// finish pairs every generation with its lifecycle events and returns the
// capture batch, deterministically ordered (round, entity, detonation
// tick) so the sidecar's bytes are stable across parses of the same demo.
// A generation with no log bytes, or with no detonation position anywhere
// (event origin or observable origin), is dropped — the replay cannot
// place cells without them, and guessing is forbidden.
func (s *smokeVoxSampler) finish() []SmokeVoxRecord {
	out := make([]SmokeVoxRecord, 0, len(s.gens))
	for _, g := range s.gens {
		if g.size <= 0 || int64(len(g.buf)) < g.size {
			continue // never observed a log frame
		}
		det := nearestVoxEvent(s.dets, g, -64, 0)
		rec := SmokeVoxRecord{
			Entity:  g.id,
			Round:   g.round,
			DetTick: det.tick,
			DetX:    det.x,
			DetY:    det.y,
			DetZ:    det.z,
			Log:     append([]byte(nil), g.buf[:g.size]...),
		}
		if det.tick == 0 {
			// No SmokeStart inside the window: the log's first frame is
			// pinned to detonation +[0..4] ticks on golden, so the first
			// observable tick IS the detonation for pairing purposes.
			rec.DetTick = g.firstTick
		}
		if !det.hasPos {
			if !g.haveOrigin {
				continue // no honest position: never a guessed one
			}
			rec.DetX, rec.DetY, rec.DetZ = g.lastX, g.lastY, g.lastZ
		}
		if exp := nearestVoxEvent(s.exps, g, 0, 64); exp.tick != 0 {
			rec.ExpTick = exp.tick
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		if out[i].Entity != out[j].Entity {
			return out[i].Entity < out[j].Entity
		}
		return out[i].DetTick < out[j].DetTick
	})
	return out
}

// nearestVoxEvent pairs a generation with the lifecycle event of the same
// entity id inside the tick window [g.firstTick+lo, g.lastTick+hi],
// preferring the closest to the generation's start — the format probe's
// nearestSmokeRec rule. Returns a zero-valued event when nothing pairs.
func nearestVoxEvent(recs []voxLifeEvent, g *smokeVoxGen, lo, hi int) voxLifeEvent {
	best, bestD := voxLifeEvent{}, int(^uint(0)>>1)
	for _, r := range recs {
		if r.id != g.id || r.tick < 0 {
			continue
		}
		if r.tick < g.firstTick+lo || r.tick > g.lastTick+hi {
			continue
		}
		d := r.tick - g.firstTick
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = r, d
		}
	}
	return best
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

// smokeVoxKey joins a captured journal to its window-build volume: the
// stored round plus the projectile entity id — the SAME key the replay's
// journal map uses (smokeVoxKey(round, entity) in smokevoxels.js), so the
// stamped visibility and the drawn cells address one smoke identically.
type smokeVoxKey struct {
	round, entity int
}

// materializeSmokeVoxels runs the canonical reconstruction
// (internal/smokevox) over every captured journal: decode → growth → HE
// carve, once, after the match's detonation rows exist. Each record gains
// its resolved cell delta stream (the sidecar's `cells` field), and the
// returned map gives the window stamping the SAME timelines — the owner's
// marriage ruling (2026-12-06): visibility and the replay's voxel
// propagation are one truth. A journal that does not decode keeps Cells
// nil (the replay falls back to reconstructing from Log; visibility falls
// back to the sphere) — absence is ordinary, never a guess.
func materializeSmokeVoxels(recs []SmokeVoxRecord, blasts []smokevox.Blast) map[smokeVoxKey]*smokevox.Timeline {
	out := make(map[smokeVoxKey]*smokevox.Timeline, len(recs))
	for i := range recs {
		r := &recs[i]
		frames, err := smokevox.DecodeLog(r.Log)
		if err != nil || len(frames) == 0 {
			continue
		}
		tl := smokevox.Reconstruct(frames, r.DetTick)
		if tl == nil {
			continue
		}
		tl.Det = [3]float64{r.DetX, r.DetY, r.DetZ}
		tl.ExpTick = r.ExpTick
		tl.ApplyBlasts(blasts)
		r.Cells = tl.Deltas()
		out[smokeVoxKey{round: r.Round, entity: r.Entity}] = tl
	}
	return out
}

// heBlasts is the carve's input: the match's HE detonation rows only
// (owner ruling 2026-12-06: HE `grenadeBlast` rows, C4 excluded v1).
// A row with no position cannot place a carve sphere — skipped, never a
// guessed origin.
func heBlasts(m *models.ExtractedMatch) []smokevox.Blast {
	var out []smokevox.Blast
	for _, e := range m.Events {
		if e.Kind != models.EventGrenade || models.UtilityWeaponKind(e.Weapon) != "he" {
			continue
		}
		if e.PosX == nil || e.PosY == nil || e.PosZ == nil {
			continue
		}
		out = append(out, smokevox.Blast{Tick: e.Tick, X: *e.PosX, Y: *e.PosY, Z: *e.PosZ})
	}
	return out
}
