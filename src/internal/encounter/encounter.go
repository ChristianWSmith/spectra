// Package encounter builds shot-seeded visibility windows (tier-2 encounters).
//
// Rule (owner, 2026-11-22): a shot is a seed only when the shooter has a line of
// sight to an enemy at that tick. The window for the (shooter, enemy) pair
// extends backward and forward as far as the pair stays visible and alive,
// within its round. A shot whose tick falls inside an existing window of the
// same shooter is skipped as a seed.
package encounter

import "sort"

// BuildVersion is the manual code version of the encounter build rule (Build,
// BuildWindows, the smoke gate's wiring in extract, and every constant they
// read that is not a registry tunable: hullHalfWidth, the eye heights in
// eyeZ, the Targets box offsets, DoorOriginTolerance). Bump it when the windows
// or samples the import stores would change for the same demo. The stored
// encounters carry the EncounterBuild stamp (analytics.Derivations): a bump, or
// a change to a registry tunable the build reads (SMOKE_RADIUS), makes every
// match built under the old rule behind, and the fix is a re-parse
// (Reprocess), because the per-frame parser state is not kept.
const BuildVersion = 2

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
		return 46
	}
	return 64
}

func eye(p Pos) [3]float64 { return [3]float64{p.X, p.Y, p.Z + eyeZ(p)} }

// Bounding box (CS:GO/CS2 mapping, sources in S18): 32 units wide, centered on
// the world origin, standing 72 high and crouching 54. The top of the box is the
// eye height plus 8 (eye 64 standing, 46 crouching, owner's rule). Width does not
// follow the eye, which is offset laterally. Targets are the four corners at the
// top of the box and the four corners at mid height: 8 points per enemy.
const hullHalfWidth = 16.0

// Sampler is the visibility method: the enemy's sample points, and a line of
// sight counts as clear when it reaches any one of them. Its ID and Params are
// fingerprinted by the EncounterBuild derivation, so a change to either moves
// the stamp and every match built under the old method goes behind.
type Sampler interface {
	// ID is the method's stable name (e.g. "hull-corners-v1").
	ID() string
	// Params is the method's canonical parameter text ("" when it has none).
	Params() string
	// Points returns the enemy's sample points for one tick.
	Points(p Pos) [][3]float64
}

// HullCorners is method "hull-corners-v1", today's rule: the 4 corners of the
// enemy's bounding box at 2 heights (mid height and top), 8 points per enemy.
type HullCorners struct{}

// ID implements Sampler.
func (HullCorners) ID() string { return "hull-corners-v1" }

// Params implements Sampler: the rule has no parameters (its box is a game fact).
func (HullCorners) Params() string { return "" }

// Points implements Sampler.
func (HullCorners) Points(p Pos) [][3]float64 { return Targets(p) }

// Targets returns the enemy's bounding-box sample points (HullCorners).
func Targets(p Pos) [][3]float64 {
	top := eyeZ(p) + 8
	heights := []float64{top * 0.5, top}
	out := make([][3]float64, 0, 8)
	for _, hz := range heights {
		for _, dx := range []float64{-hullHalfWidth, hullHalfWidth} {
			for _, dy := range []float64{-hullHalfWidth, hullHalfWidth} {
				out = append(out, [3]float64{p.X + dx, p.Y + dy, p.Z + hz})
			}
		}
	}
	return out
}

// anyClear reports whether the shooter's eye reaches any of the enemy's sample
// points without being blocked at tick.
func anyClear(from [3]float64, enemy Pos, occ Occluder, tick int, s Sampler) bool {
	for _, t := range s.Points(enemy) {
		if !occ(tick, from, t) {
			return true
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

// visibleEnemy returns the first enemy of the shooter visible at frame f, or
// ok=false when none is.
func visibleEnemy(f Frame, shooter uint64, occ Occluder, m Sampler) (enemy uint64, ok bool) {
	s, present := f.Players[shooter]
	if !present || s.Side == "" {
		return 0, false
	}
	se := eye(s)
	// Deterministic order: lowest steam id first.
	ids := make([]uint64, 0, len(f.Players))
	for id := range f.Players {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		p := f.Players[id]
		if id == shooter || p.Side == "" || p.Side == s.Side {
			continue
		}
		if anyClear(se, p, occ, f.Tick, m) {
			return id, true
		}
	}
	return 0, false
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
func Build(frames []Frame, shots []Shot, rounds map[int]Range, occ Occluder, maxHalf int, m Sampler) ([]Encounter, Stats) {
	sort.Slice(shots, func(i, j int) bool { return shots[i].Tick < shots[j].Tick })
	var st Stats
	var out []Encounter
	byShooter := map[uint64][]Encounter{}
	covered := func(shooter uint64, tick int) bool {
		for _, e := range byShooter[shooter] {
			if tick >= e.Start && tick <= e.End {
				return true
			}
		}
		return false
	}
	for _, sh := range shots {
		st.Shots++
		if covered(sh.Shooter, sh.Tick) {
			st.SkippedCovered++
			continue
		}
		rng, ok := rounds[sh.Round]
		if !ok {
			continue
		}
		i := frameAt(frames, sh.Tick)
		if i < 0 {
			st.NoLineOfSight++
			continue
		}
		enemy, ok := visibleEnemy(frames[i], sh.Shooter, occ, m)
		if !ok {
			st.NoLineOfSight++
			continue
		}
		st.Seeds++
		lo := rng.Start
		hi := rng.End
		if maxHalf > 0 {
			if sh.Tick-maxHalf > lo {
				lo = sh.Tick - maxHalf
			}
			if sh.Tick+maxHalf < hi {
				hi = sh.Tick + maxHalf
			}
		}
		// Backward from the seed frame while the pair stays visible.
		first := i
		for k := i - 1; k >= 0 && frames[k].Tick >= lo; k-- {
			if !pairVisibleAt(frames[k], sh.Shooter, enemy, occ, m) {
				break
			}
			first = k
		}
		last := i
		for k := i + 1; k < len(frames) && frames[k].Tick <= hi; k++ {
			if !pairVisibleAt(frames[k], sh.Shooter, enemy, occ, m) {
				break
			}
			last = k
		}
		enc := Encounter{Round: sh.Round, Shooter: sh.Shooter, Enemy: enemy,
			Start: frames[first].Tick, End: frames[last].Tick, Seed: sh.Tick}
		enc.Window = -1
		out = append(out, enc)
		byShooter[sh.Shooter] = append(byShooter[sh.Shooter], enc)
	}
	return out, st
}
