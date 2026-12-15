package extract

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// The demo side of pose-gated door occlusion: a per-door timeline collected
// while the parse runs, delivered at parse end — the pose runs to the replay
// stream (the DoorSink), the raw facts to the analysis sink. The analysis
// sidecar stores the facts; the encounter build applies the door state rule
// (doorrule.Derive) on read, which is what the sight-line occluder gets.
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
	// events is each physical door's raw deletion and model observations
	// (parallel to list), in tick order. The state rule (doorrule.Derive)
	// reads them; the import records them and nothing more.
	events [][]doorrule.Event
}

// doorObservation is one entity index's place in its physical door's
// timeline: which track it feeds, the frame it was last seen in (for the
// contiguity check) and the run currently open.
type doorObservation struct {
	track int // index into doorTimeline.list
	frame int // frame index of the last observation
	run   int // index into the track's Runs of the open run
	// haveBase is false until the first model observation of this entity
	// (the generation's baseline handle is that first observation).
	haveBase bool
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
	d.dropAbsent(func(id int) bool { _, ok := ents[id]; return ok })
	// Entity ids in ascending order: the track list is built in observation
	// order, so a map walk would make the track order (and the stored door
	// timeline's bytes) differ between parses of one demo.
	ids := make([]int, 0, len(ents))
	for id := range ents {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		ent := ents[id]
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
		if m, ok := modelHandle(ent); ok {
			d.model(id, m, d.tick)
		}
	}
}

// dropAbsent ends the observations of the tracked indices that are no longer
// in the entity stream (present reports membership). Such an index was
// DELETED — an entity that merely left the PVS stays in the stream with
// InPVS false — so its physical door goes missing from this tick until a door
// stands at its origin again; observe closes the span.
func (d *doorTimeline) dropAbsent(present func(id int) bool) {
	ids := make([]int, 0, len(d.byID))
	for id := range d.byID {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		o := d.byID[id]
		if present(id) {
			continue
		}
		d.events[o.track] = append(d.events[o.track], doorrule.Event{Tick: d.tick, Kind: doorrule.Absent})
		delete(d.byID, id)
	}
}

// modelHandle reads an entity's body model handle (CBodyComponent.m_hModel).
// The handle is a resource hash: it is compared for equality only, never
// decoded. ok is false when the demo carried no handle for the entity.
func modelHandle(ent *st.Entity) (uint64, bool) {
	v, ok := ent.PropertyValue("CBodyComponent.m_hModel")
	if !ok || v.Any == nil {
		return 0, false
	}
	switch n := v.Any.(type) {
	case uint64:
		return n, true
	case int64:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case int32:
		return uint64(n), true
	case int:
		return uint64(n), true
	}
	return 0, false
}

// model records one door observation's model handle at tick. The first
// handle of an entity generation is its baseline (First); the state rule
// reads the handles against it (doorrule.Derive).
func (d *doorTimeline) model(id int, m uint64, tick int) {
	o := d.byID[id]
	if o == nil {
		return
	}
	first := !o.haveBase
	o.haveBase = true
	d.events[o.track] = append(d.events[o.track],
		doorrule.Event{Tick: tick, Kind: doorrule.Model, Handle: m, First: first})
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
	d.events = append(d.events, nil)
	return len(d.list) - 1
}

// facts returns the parse's raw door facts: each track's pose runs and its
// deletion and model observations, with the round bounds and the last tick.
// The import stores these; the state rule is applied where they are read.
func (d *doorTimeline) facts(starts, ends []int) doorrule.Facts {
	f := doorrule.Facts{
		Starts:  append([]int(nil), starts...),
		Ends:    append([]int(nil), ends...),
		EndTick: d.tick,
		Tracks:  make([]doorrule.Track, len(d.list)),
	}
	for i := range d.list {
		f.Tracks[i] = doorrule.Track{
			Class:  d.list[i].Class,
			Origin: d.list[i].Origin,
			Runs:   append([]encounter.DoorRun(nil), d.list[i].Runs...),
			Events: append([]doorrule.Event(nil), d.events[i]...),
		}
	}
	return f
}

// tracks returns the timeline's POSE runs exactly as observed, with no rule
// applied: the door state rule (doorrule.Derive — destroyed and damaged
// spans) is analysis's, run on read over facts(). The replay stream carries
// the pose only (sidecar/doors.go).
func (d *doorTimeline) tracks() []encounter.DoorTrack {
	out := make([]encounter.DoorTrack, len(d.list))
	for i, t := range d.list {
		out[i] = encounter.DoorTrack{
			Class:  t.Class,
			Origin: t.Origin,
			Runs:   append([]encounter.DoorRun(nil), t.Runs...),
		}
	}
	return out
}

// DoorSink receives the parse's COMPLETE door pose timeline in one call
// at parse end (sidecar.Writer.AddDoors — doors.json, the stream the
// replay draws the animated leaves from). It carries the POSE runs only:
// no door state rule runs at import (doorrule.Derive is analysis's, run on
// read over the facts the analysis sink receives), so the analysis sink
// and this stream carry one timeline — and the sight-line occluder reads
// the ANALYSIS sidecar's raw facts with the rule applied on read
// (encbuild's ruleFacts), never this stream (sidecar/doors.go). An error
// returned from AddDoors fails the parse (a match whose timeline could
// not be stored must not ship half a sidecar).
//
// The timeline is collected when an analysis or a replay door sink is
// wired (ParseOptions.Analysis / Doors), so a parse with neither collects
// no timeline and delivers nothing: absence is the same answer a door-less
// demo gives.
type DoorSink interface {
	AddDoors(tracks []encounter.DoorTrack) error
}

// DoorFactSink receives the parse's RAW door facts once at parse end
// (doorrule.Facts: the pose runs, the deletions and model observations, the
// round bounds). The state rule is not applied at import.
type DoorFactSink interface {
	AddDoorFacts(f doorrule.Facts) error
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
