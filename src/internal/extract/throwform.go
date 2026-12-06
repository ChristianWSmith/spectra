package extract

import (
	"encoding/json"
	"math"
)

// Inferred throw FORM (owner ruling: throw-type labels = YES, marked as
// inferred — never asserted). The demo records NONE of the four input
// forms (full / lob / medium / jump) or a run-throw directly (CS2.md,
// "Grenade throw mechanics"), so a label can only be DERIVED: from the
// projectile's first position samples (the release velocity v0) plus the
// thrower's air/speed state at the throw. The result is stamped onto the
// throw row's detail_json as `form` — one of "jump", "run", "full",
// "medium", "lob" — and the UI marks it with the badge-inferred chip.
//
// CALIBRATION (medium confidence, stated as heuristic): the |v0|
// thresholds were picked at the valleys of the measured distribution
// over the golden demo's 315 multi-sample flights (2026-12-05): the
// slow tail ends near 320 u/s (right-click lobs) and the main mass
// starts near 640 u/s (full throws; run-throws stack above it because
// the thrower's velocity is ADDED). v0z was measured too and does NOT
// separate the forms (every form's z spans the same range), so it is
// not part of the rule. No lineup ground truth was validated — the
// label says "inferred" for exactly that reason.
//
// Precedence is jump > run > power: an airborne release is a jump
// throw whatever its speed, a moving thrower (≥ runThrowSpeed) is a
// run-throw whatever its power, and only a grounded, standing throw is
// classified by |v0|. Every input is read fail-soft: a thrower the demo
// did not transmit (nil) stamps NOTHING (unknown ≠ stationary), and a
// projectile with fewer than two observable samples stamps nothing.

const (
	// lobMaxFullMin bound the power classes on |v0| in u/s (see the
	// calibration note above): below lobMax is a right-click lob, at or
	// above fullMin a full (left-click) throw, between them a medium.
	lobMax  = 320.0
	fullMin = 640.0

	// runThrowSpeed is the thrower's horizontal speed (u/s) at the throw
	// from which the release is labeled a run-throw — CS2's max run speed
	// is 250 u/s and shift-walking ~110, so 150 sits in the clear gap:
	// running adds the player's velocity to the grenade (CS2.md), while
	// a standing or walking release does not change class.
	runThrowSpeed = 150.0

	// throwFormMaxGap is the widest gap (ticks) between a projectile's
	// first two samples still read as the release velocity: further
	// apart and the pair spans a bounce or a PVS gap, whose Δp is not v0.
	throwFormMaxGap = 4
)

// throwFormState is one projectile's inference inputs while they
// accumulate: the thrower's release-time state (noteThrowerState, set
// once) and the first two observable samples (noteThrowSamples). stamped
// marks the attempt made, so a pair that cannot produce a label never
// retries with worse data.
type throwFormState struct {
	throwerSeen bool
	air         bool
	speed       float64
	s1, s2      GrenadeSample
	n           int
	tickRate    float64
	stamped     bool
}

// throwFormFor returns (creating on first use) an entity's inference
// state.
func (a *agg) throwFormFor(entity int) *throwFormState {
	if a.throwForms == nil {
		a.throwForms = map[int]*throwFormState{}
	}
	st := a.throwForms[entity]
	if st == nil {
		st = &throwFormState{}
		a.throwForms[entity] = st
	}
	return st
}

// noteThrowerState records the thrower's release-time state for one
// projectile (handlers.go, GrenadeProjectileThrow): airborne and
// horizontal speed. Only called when the demo named a thrower — a nil
// thrower records nothing, so the form stays unstamped rather than
// guessed as a standing throw.
func (a *agg) noteThrowerState(entity int, air bool, speed float64) {
	if entity <= 0 {
		return
	}
	st := a.throwFormFor(entity)
	st.throwerSeen = true
	st.air = air
	st.speed = speed
	a.tryStampThrowForm(entity)
}

// noteThrowSamples feeds the frame's track samples (the SAME list the
// sidecar sink receives) to the per-entity inference: the first two
// observable samples of a projectile are its release velocity. tickRate
// converts the per-tick displacement to u/s (≤ 0 falls back to CS2's
// fixed 64 — the demo's own rate once the parser knows it).
func (a *agg) noteThrowSamples(samples []GrenadeSample, tickRate float64) {
	if tickRate <= 0 {
		tickRate = 64
	}
	for i := range samples {
		s := samples[i]
		if s.Entity <= 0 {
			continue
		}
		st := a.throwFormFor(s.Entity)
		if st.tickRate == 0 {
			st.tickRate = tickRate
		}
		switch st.n {
		case 0:
			st.s1, st.n = s, 1
		case 1:
			st.s2, st.n = s, 2
		}
		a.tryStampThrowForm(s.Entity)
	}
}

// tryStampThrowForm stamps `form` onto the throw row once BOTH inputs
// exist (the thrower's state and two samples). One attempt per entity,
// and only when the row is already stored (grenadeThrown recorded its
// index) — a projectile with no stored throw row (a discarded round)
// never stamps.
func (a *agg) tryStampThrowForm(entity int) {
	st := a.throwForms[entity]
	if st == nil || st.stamped || st.n < 2 || !st.throwerSeen {
		return
	}
	row, ok := a.throwRowByEntity[entity]
	if !ok {
		return
	}
	st.stamped = true
	vx, vy, vz, ok := releaseVelocity(st.s1, st.s2, st.tickRate)
	if !ok {
		return // the pair spans a gap or a non-positive step: no label
	}
	form, ok := inferThrowForm(vx, vy, vz, st.speed, st.air)
	if !ok {
		return
	}
	a.stampThrowForm(row, form)
}

// releaseVelocity is v0 from the first two samples: Δp scaled to u/s.
// ok is false (never a guessed zero) when the step is non-positive,
// wider than throwFormMaxGap, or produced a non-finite velocity.
func releaseVelocity(s1, s2 GrenadeSample, tickRate float64) (vx, vy, vz float64, ok bool) {
	dt := float64(s2.Tick - s1.Tick)
	if dt <= 0 || dt > throwFormMaxGap || tickRate <= 0 {
		return 0, 0, 0, false
	}
	k := tickRate / dt
	vx = float64(s2.X-s1.X) * k
	vy = float64(s2.Y-s1.Y) * k
	vz = float64(s2.Z-s1.Z) * k
	if math.IsNaN(vx) || math.IsNaN(vy) || math.IsNaN(vz) ||
		math.IsInf(vx, 0) || math.IsInf(vy, 0) || math.IsInf(vz, 0) {
		return 0, 0, 0, false
	}
	return vx, vy, vz, true
}

// inferThrowForm maps the release velocity and the thrower's state onto
// one form label (see the calibration note in the file header). ok is
// false only for inputs that cannot produce a honest label (a
// non-positive |v0| — the samples did not move).
func inferThrowForm(vx, vy, vz, throwerSpeed float64, air bool) (string, bool) {
	if air {
		return "jump", true
	}
	if throwerSpeed >= runThrowSpeed {
		return "run", true
	}
	mag := math.Sqrt(vx*vx + vy*vy + vz*vz)
	if math.IsNaN(mag) || math.IsInf(mag, 0) || mag <= 0 {
		return "", false
	}
	switch {
	case mag < lobMax:
		return "lob", true
	case mag >= fullMin:
		return "full", true
	default:
		return "medium", true
	}
}

// stampThrowForm adds `form` to the stored throw row's detail_json —
// the additive R4 label (the row's other fields are untouched, which
// the grenade-row characterization pins: the digest is computed with
// `form` stripped, so it still equals the pre-label baseline). A row
// whose payload does not parse keeps NO label (never a rewritten guess).
func (a *agg) stampThrowForm(row int, form string) {
	if row < 0 || row >= len(a.events) {
		return
	}
	ev := &a.events[row]
	var m map[string]any
	if err := json.Unmarshal([]byte(ev.DetailJSON), &m); err != nil {
		return
	}
	m["form"] = form
	raw, err := json.Marshal(m)
	if err != nil {
		return
	}
	ev.DetailJSON = string(raw)
}
