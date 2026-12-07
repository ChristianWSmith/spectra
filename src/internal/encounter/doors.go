package encounter

import (
	"fmt"
	"math"
	"os"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The door half of the sight-line occluder. Doors are the one dynamic class
// re-admitted to the sight-line world (render_policy.go): the extracted
// artifact holds each door's geometry at its CLOSED lump pose, and the demo's
// timeline says where the leaf actually was at every tick, so a door blocks
// when it was closed and swings out of the way when it was open. The pose —
// never a state→pose rule — is the truth: the same door swings to ±90
// depending on who opened it (CS2.md, "Door entities in demos").

// DoorOriginTolerance is how far two origins may sit apart and still be the
// same physical door, in world units — it governs both bindings of a door's
// identity: a demo timeline entry to another (an index recycled) and a demo
// timeline entry to the extracted lump door. Basis: the demo transmits an
// entity's position as cell + float32 offset (demoinfocs coordFromCell),
// which measured at most 0.011 units off the lump value across the golden
// nuke doors; 1.0 unit keeps two orders of margin over that noise while
// staying far under the closest pair of distinct doors on any shipped map
// (62 units, de_nuke), so it can never merge two doors into one timeline.
const DoorOriginTolerance = 1.0

// DoorRun is one door's observed pose over a CONTINUOUS run of demo frames:
// from Start to End inclusive, the leaf carried State and the absolute world
// Yaw (degrees, CBodyComponent.m_angRotation's yaw). A run never bridges an
// unobserved frame — a frame where the door was not in the demo's entity
// stream ends the run, because "not transmitted" is not evidence of any pose.
type DoorRun struct {
	Start, End int
	State      int     // m_eDoorState / m_toggle_state as transmitted; -1 when the demo sent no door-state property
	Yaw        float64 // absolute world yaw, degrees
}

// DoorTrack is one physical door's timeline from the demo, keyed by classname
// (normalized to the entity-lump form) plus the door's origin — never by
// entity index, which the demo recycles when a door re-enters the PVS.
type DoorTrack struct {
	Class  string
	Origin [3]float64
	Runs   []DoorRun
	// Gone lists the spans the door was DESTROYED: its entity was deleted
	// mid-round and no door stood at its origin again (extract/doors.go).
	// A destroyed door blocks no sight line; it is not a closed door.
	Gone []DoorSpan
	// Damaged lists the spans the door's model was not the one it was created
	// with (extract/doors.go). Drawn yellow; it does not change the occluder.
	Damaged []DoorSpan
}

// DoorSpan is a half-open tick interval [Start, End): the door is absent
// from the world over it. End is the tick a door stood at the origin again
// (or the round's restart, or the parse's end).
type DoorSpan struct {
	Start, End int
}

// DoorGeometry is a map's extracted doors (the <map>.doors artifact): each
// leaf's geometry with a BVH over it, at the closed pose it was written in.
// It is map state, built once per map and reused across matches; the per-match
// timeline is applied by Occluder.
type DoorGeometry struct {
	doors []extractedDoor
}

// extractedDoor is one artifact door, ready to be posed.
type extractedDoor struct {
	class     string
	origin    [3]float64 // hinge origin in map space — the rotation centre
	closedYaw float64    // the lump yaw the mesh was written at, degrees
	trees     []*source2.BVH
	poses     []doorPose // the matched timeline's runs, as deltas from closedYaw
	gone      []DoorSpan // the matched timeline's destroyed spans
}

// doorPose is one run as a yaw DELTA from the door's closed pose.
type doorPose struct {
	start, end int
	yaw        float64
}

// LoadDoorGeometry reads a map's door artifact (written by the asset
// extraction beside the render cache). A map with no doors writes no file,
// so a missing artifact is (nil, nil) — the caller then composes no door
// half at all.
func LoadDoorGeometry(path string) (*DoorGeometry, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("door geometry %s: %w", path, err)
	}
	defer f.Close()
	geom, err := source2.ReadDoors(f)
	if err != nil {
		return nil, fmt.Errorf("door geometry %s: %w", path, err)
	}
	g := &DoorGeometry{doors: make([]extractedDoor, len(geom))}
	for i := range geom {
		d := &geom[i]
		ed := extractedDoor{class: d.Class, origin: d.Origin, closedYaw: d.Angles[1]}
		for j := range d.Meshes {
			ed.trees = append(ed.trees, source2.BuildBVH(&d.Meshes[j]))
		}
		g.doors[i] = ed
	}
	return g, nil
}

// Occluder returns the door half of the sight-line query for one match: each
// extracted door placed at the pose its timeline records at the query's tick.
// A door with no matching timeline, or no run covering the tick, sits at its
// closed lump pose — THE default for every unknown (PVS-absent frames, a
// brush door no local demo transmitted, a destroyed door: destructibility is
// unobservable, CS2.md). Returns nil when there is nothing to occlude with.
func (g *DoorGeometry) Occluder(tracks []DoorTrack) Occluder {
	if g == nil || len(g.doors) == 0 {
		return nil
	}
	doors := make([]extractedDoor, len(g.doors))
	for i := range g.doors {
		doors[i] = g.doors[i]
		doors[i].poses, doors[i].gone = matchTracks(g.doors[i], tracks)
	}
	return func(tick int, a, b [3]float64) bool {
		for i := range doors {
			if doors[i].blocked(tick, a, b) {
				return true
			}
		}
		return false
	}
}

// matchTracks binds a demo timeline to one extracted door: same classname and
// an origin within DoorOriginTolerance. Matching by identity rather than by
// entity index is what survives the demo recycling indices as doors leave and
// re-enter the PVS. Several tracks may match one door (they are all runs of
// the same physical door under recycled ids); a track matching no extracted
// door is ignored. Runs come out sorted by tick, so the pose lookup and the
// whole occluder stay deterministic.
func matchTracks(d extractedDoor, tracks []DoorTrack) ([]doorPose, []DoorSpan) {
	var out []doorPose
	var gone []DoorSpan
	for _, t := range tracks {
		if t.Class != d.class || dist3(t.Origin, d.origin) > DoorOriginTolerance {
			continue
		}
		gone = append(gone, t.Gone...)
		for _, r := range t.Runs {
			if r.End < r.Start {
				continue
			}
			out = append(out, doorPose{start: r.Start, end: r.End, yaw: wrapYaw(r.Yaw - d.closedYaw)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].start != out[j].start {
			return out[i].start < out[j].start
		}
		return out[i].end < out[j].end
	})
	return out, gone
}

// poseAt returns the door's yaw delta from its closed pose at tick and
// whether the demo observed it there. Not observed ⇒ (0, false): the caller
// leaves the door at its closed lump pose. Runs are exact-tick (the demo
// transmits the leaf every frame of a swing), so a covered tick reads its own
// sample and no interpolation is needed; a tick between runs — an unobserved
// frame — falls to the closed default rather than a guessed in-between pose.
func (d *extractedDoor) poseAt(tick int) (float64, bool) {
	i := sort.Search(len(d.poses), func(k int) bool { return d.poses[k].start > tick })
	if i == 0 {
		return 0, false
	}
	p := d.poses[i-1]
	if tick > p.end {
		return 0, false
	}
	return p.yaw, true
}

// destroyedAt reports whether the timeline has the door destroyed at tick.
func (d *extractedDoor) destroyedAt(tick int) bool {
	for _, g := range d.gone {
		if tick >= g.Start && tick < g.End {
			return true
		}
	}
	return false
}

// blocked reports whether the door's leaf meets the segment at tick.
func (d *extractedDoor) blocked(tick int, a, b [3]float64) bool {
	if len(d.trees) == 0 {
		return false // the model carried no render geometry: nothing to occlude with
	}
	if d.destroyedAt(tick) {
		return false // a destroyed door is gone from the world: it blocks nothing
	}
	yaw, _ := d.poseAt(tick) // unknown ⇒ 0 ⇒ the closed lump pose
	seg := segmentBetween(a, b)
	if yaw != 0 {
		// The mesh is stored at the closed pose; the world at this tick is
		// that pose rotated by yaw about the hinge. Rotating the QUERY by
		// the inverse is exact and costs two point rotations, versus
		// rebuilding every door BVH per tick.
		seg = rotateSegment(seg, d.origin, -yaw)
	}
	for _, t := range d.trees {
		if t.Blocked(seg) {
			return true
		}
	}
	return false
}

// rotateSegment rotates a segment about the Z axis through origin, by deg
// degrees (Source yaw convention: positive turns from +X toward +Y).
func rotateSegment(seg source2.Segment, origin [3]float64, deg float64) source2.Segment {
	r := deg * math.Pi / 180
	c, s := math.Cos(r), math.Sin(r)
	rot := func(p source2.Vec3) source2.Vec3 {
		x, y := float64(p[0])-origin[0], float64(p[1])-origin[1]
		return source2.Vec3{float32(origin[0] + x*c - y*s), float32(origin[1] + x*s + y*c), p[2]}
	}
	seg.A, seg.B = rot(seg.A), rot(seg.B)
	return seg
}

// wrapYaw wraps a yaw difference into (-180, 180]: the two ends of one
// rotation, so a door whose closed yaw reads 180 and a demo that transmits
// -180 differ by 0, not 360.
func wrapYaw(deg float64) float64 {
	w := math.Mod(deg, 360)
	if w > 180 {
		w -= 360
	}
	if w <= -180 {
		w += 360
	}
	return w
}

// dist3 is the Euclidean distance between two points.
func dist3(a, b [3]float64) float64 {
	var s float64
	for k := range a {
		d := a[k] - b[k]
		s += d * d
	}
	return math.Sqrt(s)
}
