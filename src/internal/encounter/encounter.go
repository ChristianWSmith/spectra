// Package encounter builds shot-seeded visibility windows (tier-2 encounters).
//
// Rule (owner, 2026-11-22): a shot is a seed only when the shooter has a line of
// sight to an enemy at that tick. The window for the (shooter, enemy) pair
// extends backward and forward as far as the pair stays visible and alive,
// within its round. A shot whose tick falls inside an existing window of the
// same shooter is skipped as a seed.
package encounter

import (
	"fmt"
	"sort"
)

// BuildVersion is the manual code version of the encounter build rule (Build,
// BuildWindows, the smoke gate's wiring in encbuild, and every constant they
// read that is not a registry tunable: hullHalfWidth, the eye heights in
// eyeZ, the sample box in hullBox, DoorOriginTolerance). The stored encounters
// carry the EncounterBuild stamp (analytics.Derivations): a bump, or a change
// to a registry tunable the build reads (SMOKE_RADIUS), or to the geometry
// constants (GeometryConstantsCanonical, declared as its input), makes every
// match built under the old rule stale. A stale stamp recomputes from the
// analysis sidecar and the stored facts (encbuild.EncounterBuildStep), with no
// re-parse and no Reprocess.
//
// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at its introduction value of 1
// until the first release — NO contract version is ever bumped pre-release
// (developer data is disposable; wipe and re-import instead of declaring
// staleness). After 1.0, bump it when the windows or samples the build would
// store change for the same inputs.
const BuildVersion = 1

// Pos is one participant's sampled position at a frame.
type Pos struct {
	X, Y, Z float64
	Duck    bool
	Side    string  // "ct", "t" or ""
	Yaw     float64 // degrees; carried into the window samples
	Pitch   float64 // degrees, -90..90; carried into the window samples
	// Movement and state at this tick, carried into the window samples.
	Air    bool
	Speed  *float64 // horizontal units/s; nil when not derivable (first frame, round change)
	Weapon string   // canonical weapon name; "" when not sampled
}

// Frame is one sidecar frame: the participants alive at Tick.
type Frame struct {
	Tick    int
	Players map[uint64]Pos
}

// Shot is one weapon_fire event with a known shooter and round.
type Shot struct {
	Round   int
	Tick    int
	Shooter uint64
}

// Range is a round's tick span (inclusive).
type Range struct{ Start, End int }

// Occluder reports whether the segment between two points is blocked at a
// tick. The tick is part of the query, not of construction: the world's own
// geometry ignores it, while a door's leaf sits at the pose the demo
// transmitted at that tick (see doors.go). Callers always know the frame's
// tick, so binding it per query keeps one closure-free shape instead of a
// per-frame occluder factory.
type Occluder func(tick int, a, b [3]float64) bool

// WindowSample is one tick of a window: both participants' eye and world
// positions. The enemy's eye is the canonical aim point for crosshair metrics
// (the opponent's head); the body midpoint is the midpoint of eye and world.
// A sample belongs to its window, not to any one encounter.
type WindowSample struct {
	Tick           int
	P1Eye, P1World [3]float64
	P2Eye, P2World [3]float64
	P1Air, P2Air   bool
	P1Speed        *float64 // nil = not derivable at this tick
	P2Speed        *float64
	P1Weapon       string // "" = not sampled
	P2Weapon       string
	P1Pitch        float64 // degrees, -90..90
	P2Pitch        float64
	P1Yaw          float64 // degrees; with pitch, the view direction for crosshair metrics
	P2Yaw          float64
}

// Window is the high-fidelity span for one pair of players in one round: the
// union of the overlapping encounters between them (both directions). Its
// samples are the data every encounter over it reads.
type Window struct {
	Round      int
	P1, P2     uint64 // P1 < P2
	Start, End int
	Samples    []WindowSample
}

// Encounter is one visibility window for a shooter and an enemy.
type Encounter struct {
	Round      int
	Shooter    uint64
	Enemy      uint64
	Start, End int
	Seed       int // tick of the seeding shot
	// Window indexes the Window this encounter reads its samples from (set by
	// BuildWindows; -1 before that).
	Window int
}

// Stats summarizes one build.
type Stats struct {
	Shots, Seeds, SkippedCovered, NoLineOfSight int
}

// eyeZ is the eye height above the sampled origin (crouching or standing).
func eyeZ(p Pos) float64 {
	if p.Duck {
		return eyeCrouch
	}
	return eyeStanding
}

// The eye heights and the hull's top offset above the eye (see hullBox). They are
// geometry constants of the build rule: GeometryConstantsCanonical is their fingerprint
// form, declared as an EncounterBuild input, so a change to any of them moves the stamp.
const (
	eyeStanding   = 64.0
	eyeCrouch     = 46.0
	hullTopOffset = 8.0
)

// GeometryConstantsCanonical is the canonical text of the build's code constants
// that shape its samples (the hull half width, the eye heights, the hull top offset
// and the door origin tolerance). EncounterBuild declares it as an input.
func GeometryConstantsCanonical() string {
	return fmt.Sprintf("hull_half_width=%g;eye_standing=%g;eye_crouch=%g;hull_top_offset=%g;door_origin_tolerance=%g;",
		hullHalfWidth, eyeStanding, eyeCrouch, hullTopOffset, DoorOriginTolerance)
}

func eye(p Pos) [3]float64 { return [3]float64{p.X, p.Y, p.Z + eyeZ(p)} }

// Bounding box (CS:GO/CS2 mapping, sources in S18): 32 units wide, centered on
// the world origin, standing 72 high and crouching 54. The top of the box is the
// eye height plus 8 (eye 64 standing, 46 crouching, owner's rule). Width does not
// follow the eye, which is offset laterally. The sample box (hullBox in
// sampler.go) is built from hullHalfWidth and these heights.
const hullHalfWidth = 16.0

// Sampler is the visibility method: the enemy's sample points as seen from the
// shooter's eye, and how many of them must be clear for the pair to count as
// visible. Its ID and Params are fingerprinted by the EncounterBuild derivation,
// so a change to either moves the stamp and every match built under the old
// method goes behind.
type Sampler interface {
	// ID is the method's stable name (e.g. "visible-face-grid").
	ID() string
	// Params is the method's canonical parameter text ("" when it has none).
	Params() string
	// Points returns the enemy's sample points for one tick, seen from the
	// shooter's eye (a method may cull points the eye cannot see).
	Points(from [3]float64, enemy Pos) [][3]float64
	// Need is the number of points that must be clear for the pair to count as
	// visible, capped at the number of points returned for the view.
	Need() int
}

// anyClear reports whether the shooter's eye reaches at least Need() of the
// enemy's sample points (capped at the view's point count) without being blocked
// at tick. It stops as soon as the count is met, or once it cannot be met.
func anyClear(from [3]float64, enemy Pos, occ Occluder, tick int, s Sampler) bool {
	pts := s.Points(from, enemy)
	need := min(s.Need(), len(pts))
	if need <= 0 {
		return false
	}
	clear := 0
	for i, t := range pts {
		if !occ(tick, from, t) {
			clear++
			if clear >= need {
				return true
			}
		}
		if clear+len(pts)-i-1 < need {
			return false
		}
	}
	return false
}

// frameAt returns the index of the frame at tick, or the nearest one, or -1.
func frameAt(frames []Frame, tick int) int {
	i := sort.Search(len(frames), func(k int) bool { return frames[k].Tick >= tick })
	if i < len(frames) && frames[i].Tick == tick {
		return i
	}
	if i > 0 && (i == len(frames) || tick-frames[i-1].Tick <= frames[i].Tick-tick) {
		return i - 1
	}
	if i < len(frames) {
		return i
	}
	return -1
}

// visibleEnemies returns every enemy of the shooter visible at frame f, in
// ascending steam id order (deterministic). It is empty when none is visible.
func visibleEnemies(f Frame, shooter uint64, occ Occluder, m Sampler) []uint64 {
	s, present := f.Players[shooter]
	if !present || s.Side == "" {
		return nil
	}
	se := eye(s)
	ids := make([]uint64, 0, len(f.Players))
	for id := range f.Players {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var out []uint64
	for _, id := range ids {
		p := f.Players[id]
		if id == shooter || p.Side == "" || p.Side == s.Side {
			continue
		}
		if anyClear(se, p, occ, f.Tick, m) {
			out = append(out, id)
		}
	}
	return out
}

// pairVisibleAt reports whether the shooter and enemy are both present and
// the segment between them is clear at frame f.
func pairVisibleAt(f Frame, shooter, enemy uint64, occ Occluder, m Sampler) bool {
	s, ok1 := f.Players[shooter]
	e, ok2 := f.Players[enemy]
	if !ok1 || !ok2 || s.Side == "" || e.Side == "" || s.Side == e.Side {
		return false
	}
	return anyClear(eye(s), e, occ, f.Tick, m)
}

// Build returns the encounters for the shots, in shot order. frames must be
// sorted by Tick. maxHalf bounds how far a window may extend from its seed
// (ticks, each direction); 0 means no bound beyond the round.
//
// A kept seed walks every enemy visible at its tick, each as its own (shooter,
// enemy) pair. A seed is skipped as covered only when every visible enemy already
// has an encounter span of the shooter over that enemy covering the tick; a
// visible enemy not yet covered for its pair is still walked.
func Build(frames []Frame, shots []Shot, rounds map[int]Range, occ Occluder, maxHalf int, m Sampler) ([]Encounter, Stats) {
	sort.Slice(shots, func(i, j int) bool { return shots[i].Tick < shots[j].Tick })
	var st Stats
	var out []Encounter
	byShooter := map[uint64][]Encounter{}
	for _, sh := range shots {
		st.Shots++
		rng, ok := rounds[sh.Round]
		if !ok {
			continue
		}
		i := frameAt(frames, sh.Tick)
		if i < 0 {
			st.NoLineOfSight++
			continue
		}
		visible := visibleEnemies(frames[i], sh.Shooter, occ, m)
		if len(visible) == 0 {
			st.NoLineOfSight++
			continue
		}
		enemies := uncoveredPairs(byShooter[sh.Shooter], visible, sh.Tick)
		if len(enemies) == 0 {
			st.SkippedCovered++
			continue
		}
		st.Seeds++
		lo, hi := seedBounds(rng, sh.Tick, maxHalf)
		for _, enemy := range enemies {
			first, last := walkPair(frames, i, sh.Shooter, enemy, lo, hi, occ, m)
			enc := Encounter{Round: sh.Round, Shooter: sh.Shooter, Enemy: enemy,
				Start: frames[first].Tick, End: frames[last].Tick, Seed: sh.Tick, Window: -1}
			out = append(out, enc)
			byShooter[sh.Shooter] = append(byShooter[sh.Shooter], enc)
		}
	}
	return out, st
}

// uncoveredPairs returns the enemies whose pair with the shooter is not covered at
// tick by one of the shooter's encounters (enc spans of that same enemy).
func uncoveredPairs(encs []Encounter, enemies []uint64, tick int) []uint64 {
	var out []uint64
	for _, enemy := range enemies {
		if !pairCovered(encs, enemy, tick) {
			out = append(out, enemy)
		}
	}
	return out
}

// pairCovered reports whether one of encs is over enemy and spans tick.
func pairCovered(encs []Encounter, enemy uint64, tick int) bool {
	for _, e := range encs {
		if e.Enemy == enemy && tick >= e.Start && tick <= e.End {
			return true
		}
	}
	return false
}

// seedBounds returns the tick span a window of a seed at tick may cover: the round,
// bounded by maxHalf ticks each side when maxHalf > 0.
func seedBounds(rng Range, tick, maxHalf int) (lo, hi int) {
	lo, hi = rng.Start, rng.End
	if maxHalf > 0 {
		lo = max(lo, tick-maxHalf)
		hi = min(hi, tick+maxHalf)
	}
	return lo, hi
}

// walkPair walks the (shooter, enemy) pair outward from the seed frame i while the
// pair stays visible within [lo, hi], and returns the first and last frame indexes.
func walkPair(frames []Frame, i int, shooter, enemy uint64, lo, hi int, occ Occluder, m Sampler) (first, last int) {
	first = i
	for k := i - 1; k >= 0 && frames[k].Tick >= lo; k-- {
		if !pairVisibleAt(frames[k], shooter, enemy, occ, m) {
			break
		}
		first = k
	}
	last = i
	for k := i + 1; k < len(frames) && frames[k].Tick <= hi; k++ {
		if !pairVisibleAt(frames[k], shooter, enemy, occ, m) {
			break
		}
		last = k
	}
	return first, last
}
