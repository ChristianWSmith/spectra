package extract

import (
	"sort"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
)

// Per-tick grenade flight paths: the TRUE trajectory of every thrown
// projectile, sampled DURING the parse from the projectile entity's live
// origin — the same capture-while-observable mechanism as the door pose
// timeline (extract/doors.go), with the same PVS rule: an entity that
// left the demo's entity stream keeps its last values in the parser, so
// reading those would freeze a stale position — those frames are simply
// NOT sampled, and a consumer interpolates across the gap instead of
// believing a frozen pose.
//
// Today the extractor stores only the flight's ENDPOINTS (throw row,
// bounces, detonation) and the replay draws straight chords between
// them; these samples are what lets it draw the path the grenade actually
// flew (arcs through the air, floor-crossing flights on their real z).
//
// Storage: the samples stream into the per-match sidecar (the
// player-frame stream's sibling — see sidecar.Writer.AddGrenades), never
// into SQLite: they are derived replay geometry, keyed by the throw row's
// projectile entity id, and a match without them simply draws the chord
// it draws today (pre-release policy: no version marker, no compat
// branch — absence is ordinary runtime behavior).

// GrenadeSample is one frame's observation of one live grenade projectile:
// the projectile ENTITY id (the same join key the throw/bounce/detonation
// rows carry in detail_json `entity`), the frame's tick, and the
// projectile's origin in world units as the demo transmitted it.
type GrenadeSample struct {
	Entity  int
	Tick    int
	X, Y, Z float32
}

// GrenadePathSink receives the frame's CHANGED grenade positions (the
// change-compressed delta — a projectile resting on the ground emits
// nothing after its first sample). Implementations must not retain the
// slice. An error returned aborts the parse, exactly like PositionSink.
type GrenadePathSink interface {
	AddGrenades(samples []GrenadeSample) error
}

// pathEpsilon is how far a projectile must move before the frame emits a
// new sample, in world units. The demo transmits a resting projectile's
// unchanged origin every frame; 0.1 u keeps every real movement (a
// grenade travels ~30 u/tick in flight) while collapsing a parked smoke
// or a settled decoy to its single arrival sample.
const pathEpsilon = 0.1

// grenadePathSampler holds the per-parse change-compression state: the
// last EMITTED position per projectile entity id. Keyed by entity id
// (never by anything else) because that is the id the rows join on; the
// id may be recycled by the demo for a later throw, which costs at most
// one skipped or extra sample at a throw whose first position coincides
// with the previous flight's last — the window filter on the consumer
// side keeps any such sample from ever joining the wrong flight.
type grenadePathSampler struct {
	last map[int][3]float32
}

// frame returns this frame's changed samples, in entity-id order (map
// iteration is non-deterministic — the sort keeps the sidecar byte-stable
// across parses of the same demo). A projectile is observed only while
// its entity is IN the demo's entity stream (InPVS) and carries the body
// cell/offset properties Entity.Position() dereferences: anything else is
// an unobservable frame and emits nothing, never a frozen pose.
func (g *grenadePathSampler) frame(tick int, gs *demoinfocs.GameState) []GrenadeSample {
	projs := gs.GrenadeProjectiles()
	ids := make([]int, 0, len(projs))
	for id, proj := range projs {
		if proj == nil || proj.Entity == nil || !proj.Entity.InPVS() {
			continue
		}
		if !bodyPositioned(proj.Entity) {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Ints(ids)
	var out []GrenadeSample
	for _, id := range ids {
		pos := projs[id].Entity.Position()
		cur := [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)}
		if prev, seen := g.last[id]; seen && !movedEnough(prev, cur) {
			continue
		}
		if g.last == nil {
			g.last = map[int][3]float32{}
		}
		g.last[id] = cur
		out = append(out, GrenadeSample{Entity: id, Tick: tick, X: cur[0], Y: cur[1], Z: cur[2]})
	}
	return out
}

// movedEnough reports whether a projectile crossed pathEpsilon on any
// axis since the last emitted sample.
func movedEnough(prev, cur [3]float32) bool {
	for i := range prev {
		d := cur[i] - prev[i]
		if d < 0 {
			d = -d
		}
		if d >= pathEpsilon {
			return true
		}
	}
	return false
}
