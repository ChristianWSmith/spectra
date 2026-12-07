package extract

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// The demo side of pose-gated door occlusion: a per-door timeline collected
// while the parse runs, handed to the sight-line occluder at parse end
// (Parse's WindowOccluder call). Nothing is stored — the timeline lives in
// memory beside the encounter frames it serves, exactly like they do.
//
// Two rules make the timeline trustworthy (CS2.md, "Door entities in demos"):
// it is keyed by classname + origin, never by entity index (the demo recycles
// indices as doors leave and re-enter the PVS), and a door is observed only
// while it is IN the demo's entity stream (InPVS) — an entity that left the
// PVS keeps its last values in the parser, and reading those would freeze a
// stale pose. A frame with no observation ends the door's run, so "not in the
// stream" never becomes evidence of a pose: the consumer's default (closed at
// the lump pose) covers it.

// doorTimeline gathers one match's door poses frame by frame.
type doorTimeline struct {
	frame int                      // frames begun so far
	tick  int                      // the current frame's tick
	byID  map[int]*doorObservation // entity index → what that index is doing now
	list  []encounter.DoorTrack    // physical doors, in first-sight order
}

// doorObservation is one entity index's place in its physical door's
// timeline: which track it feeds, the frame it was last seen in (for the
// contiguity check) and the run currently open.
type doorObservation struct {
	track int // index into doorTimeline.list
	frame int // frame index of the last observation
	run   int // index into the track's Runs of the open run
}

// beginFrame advances the frame counter for the parse's next frame, whose
// door observations are all at tick. Called once per parsed frame.
func (d *doorTimeline) beginFrame(tick int) {
	d.frame++
	d.tick = tick
}

// observeEntities records the frame's door entities: every entity whose
// server class names a door AND that is in the demo's entity stream at this
// frame, with its pose. An entity that left the PVS keeps its last values in
// the parser (demoinfocs Entity.InPVS) — skipping those is what ends a run
// instead of freezing a stale pose, so "not in the stream" reaches the
// consumer as unknown rather than as a remembered pose.
func (d *doorTimeline) observeEntities(ents map[int]*st.Entity) {
	for id, ent := range ents {
		if ent == nil || ent.ServerClass() == nil || !ent.InPVS() {
			continue
		}
		name := ent.ServerClass().Name()
		if !strings.Contains(strings.ToLower(name), "door") {
			continue
		}
		// Without an origin there is no identity to key the timeline by, and
		// without a transmitted yaw there is no pose: either way the door
		// stays on its conservative default (closed at the lump pose).
		if !bodyPositioned(ent) {
			continue
		}
		ang, ok := ent.PropertyValue("CBodyComponent.m_angRotation")
		if !ok || ang.Any == nil {
			continue
		}
		yaw, ok := doorYaw(ang.Any)
		if !ok {
			continue
		}
		// The door-state property is carried for characterization (which
		// states the demo showed); the POSE is what places the leaf.
		state := -1
		if v, ok := ent.PropertyValue("m_eDoorState"); ok && v.Any != nil {
			state = doorStateInt(v.Any)
		} else if v, ok := ent.PropertyValue("m_toggle_state"); ok && v.Any != nil {
			state = doorStateInt(v.Any) // brush doors (unproven: no local demo has one)
		}
		pos := ent.Position()
		d.observe(d.tick, id, doorServerClass(name),
			[3]float64{pos.X, pos.Y, pos.Z}, state, yaw)
	}
}

// bodyPositioned reports whether an entity carries the body cell/offset
// properties demoinfocs' Entity.Position() reads (it dereferences them
// unguarded, so the pointers are checked first).
func bodyPositioned(ent *st.Entity) bool {
	for _, n := range [...]string{
		"CBodyComponent.m_cellX", "CBodyComponent.m_cellY", "CBodyComponent.m_cellZ",
		"CBodyComponent.m_vecX", "CBodyComponent.m_vecY", "CBodyComponent.m_vecZ",
	} {
		if ent.Property(n) == nil {
			return false
		}
	}
	return true
}

// doorYaw reads a body rotation's yaw (the second component of the
// pitch/yaw/roll triple the decoder delivered).
func doorYaw(v any) (float64, bool) {
	switch a := v.(type) {
	case [3]float32:
		return float64(a[1]), true
	case []float32:
		if len(a) >= 2 {
			return float64(a[1]), true
		}
	}
	return 0, false
}

// observe records one door entity observed in PVS at the current frame's
// tick: class (normalized to the lump form), origin, the door-state property
// as transmitted (-1 when the demo sent none) and the leaf's absolute yaw.
//
// The pose is appended as a run: an observation continuing the previous
// frame's run with the same state and yaw extends it, anything else (first
// sight, a pose change, a frame where this id was absent — a PVS gap or an
// index recycle) starts a new run. Runs therefore never bridge an unobserved
// frame, which is what lets the consumer treat a gap as unknown.
func (d *doorTimeline) observe(tick, id int, class string, origin [3]float64, state int, yaw float64) {
	if d.byID == nil {
		d.byID = map[int]*doorObservation{}
	}
	o := d.byID[id]
	if o == nil || d.list[o.track].Class != class ||
		doorDist(d.list[o.track].Origin, origin) > encounter.DoorOriginTolerance {
		// First sight, or this index now carries a different door (the demo
		// recycles indices): start observing it as its own physical door.
		o = &doorObservation{track: d.trackFor(class, origin), run: -1}
		d.byID[id] = o
	}
	t := &d.list[o.track]
	if o.run >= 0 && o.frame == d.frame-1 &&
		t.Runs[o.run].State == state && t.Runs[o.run].Yaw == yaw {
		t.Runs[o.run].End = tick
	} else {
		o.run = len(t.Runs)
		t.Runs = append(t.Runs, encounter.DoorRun{Start: tick, End: tick, State: state, Yaw: yaw})
	}
	o.frame = d.frame
}

// trackFor returns the index of the physical door with this class and origin,
// creating it on first sight. Two observations are the same door when they
// agree on classname and sit within encounter.DoorOriginTolerance of each
// other — the same identity rule the occluder matches the artifact with.
func (d *doorTimeline) trackFor(class string, origin [3]float64) int {
	for i := range d.list {
		if d.list[i].Class == class && doorDist(d.list[i].Origin, origin) <= encounter.DoorOriginTolerance {
			return i
		}
	}
	d.list = append(d.list, encounter.DoorTrack{Class: class, Origin: origin})
	return len(d.list) - 1
}

// tracks returns the collected timeline for the parse's occluder, each
// track's runs in tick order (they are appended in frame order; the sort
// keeps that guarantee explicit and deterministic).
func (d *doorTimeline) tracks() []encounter.DoorTrack {
	out := make([]encounter.DoorTrack, len(d.list))
	copy(out, d.list)
	for i := range out {
		runs := out[i].Runs
		sort.SliceStable(runs, func(a, b int) bool { return runs[a].Start < runs[b].Start })
	}
	return out
}

// DoorSink receives the parse's COMPLETE door pose timeline in one call
// at parse end (sidecar.Writer.AddDoors — doors.json, the stream the
// replay draws the animated leaves from). It is fed from the same
// doorTimeline tracks the sight-line occluder gets, so the stored stream
// and the in-memory occluder can never disagree about a pose. An error
// returned from AddDoors fails the parse (a match whose timeline could
// not be stored must not ship half a sidecar).
//
// The timeline is collected while the window collector runs
// (ParseOptions.WindowOccluder — every import path wires it), so a
// parse with no window occluder collects no timeline and delivers
// nothing: absence is the same answer a door-less demo gives.
type DoorSink interface {
	AddDoors(tracks []encounter.DoorTrack) error
}

// doorServerClass normalizes a demo server class name to the entity-lump
// classname form so a timeline key matches the extracted door artifact:
// a leading "C" of a C-style name is dropped when a capital follows
// ("CPropDoorRotating" → "PropDoorRotating"), then each CamelCase word break
// becomes an underscore and everything lowercases (→ "prop_door_rotating").
// An already-lump name passes through unchanged, so the function is
// idempotent.
func doorServerClass(name string) string {
	if len(name) > 1 && name[0] == 'C' && unicode.IsUpper(rune(name[1])) {
		name = name[1:]
	}
	var b strings.Builder
	b.Grow(len(name) + 4)
	for i := 0; i < len(name); i++ {
		r := rune(name[i])
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(rune(name[i-1])) || unicode.IsDigit(rune(name[i-1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// doorStateInt reads a door-state enum property as an int whatever integer
// width the decoder chose (m_eDoorState arrives as uint64 on current builds);
// -1 for a value that is not an integer.
func doorStateInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	case float64:
		return int(n)
	default:
		return -1
	}
}

// doorDist is the Euclidean distance between two origins (world units).
func doorDist(a, b [3]float64) float64 {
	var s float64
	for k := range a {
		d := a[k] - b[k]
		s += d * d
	}
	return math.Sqrt(s)
}
