package extract

import (
	"encoding/json"
	"testing"
)

// TestInferThrowForm pins the label rule (throwform.go): jump > run >
// power precedence, the |v0| classes at the calibrated thresholds, and
// the refusal to label a zero velocity.
func TestInferThrowForm(t *testing.T) {
	cases := []struct {
		name   string
		vx     float64
		speed  float64
		air    bool
		want   string
		wantOK bool
	}{
		{"airborne wins over everything", 50, 250, true, "jump", true},
		{"a moving thrower is a run-throw", 500, runThrowSpeed, false, "run", true},
		{"a standing slow release is a lob", 200, 0, false, "lob", true},
		{"a standing fast release is full", 700, 0, false, "full", true},
		{"the middle class is medium", 500, 0, false, "medium", true},
		{"lob threshold is exclusive", lobMax - 0.01, 0, false, "lob", true},
		{"full threshold is inclusive", fullMin, 0, false, "full", true},
		{"zero velocity labels nothing", 0, 0, false, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := inferThrowForm(c.vx, 0, 0, c.speed, c.air)
			if ok != c.wantOK || got != c.want {
				t.Errorf("inferThrowForm(%v, 0, 0, %v, %v) = (%q, %v), want (%q, %v)",
					c.vx, c.speed, c.air, got, ok, c.want, c.wantOK)
			}
		})
	}
}

// TestReleaseVelocity pins the v0 arithmetic and its refusals: the
// per-tick displacement scaled to u/s, and no label input out of a
// non-positive or too-wide step.
func TestReleaseVelocity(t *testing.T) {
	s1 := GrenadeSample{Entity: 1, Tick: 100, X: 0, Y: 0, Z: 0}
	s2 := GrenadeSample{Entity: 1, Tick: 101, X: 10, Y: -5, Z: 2}
	vx, vy, vz, ok := releaseVelocity(s1, s2, 64)
	if !ok {
		t.Fatal("adjacent samples must yield a velocity")
	}
	if vx != 640 || vy != -320 || vz != 128 {
		t.Errorf("v0 = (%v, %v, %v), want (640, -320, 128)", vx, vy, vz)
	}
	// A step out of throwFormMaxGap spans a bounce or a PVS gap: not v0.
	if _, _, _, ok := releaseVelocity(s1, GrenadeSample{Tick: 110}, 64); ok {
		t.Error("a 10-tick gap must not be read as the release velocity")
	}
	// Non-positive steps and unknown tick rates label nothing.
	if _, _, _, ok := releaseVelocity(s1, s1, 64); ok {
		t.Error("a zero step must not be read as the release velocity")
	}
	if _, _, _, ok := releaseVelocity(s1, s2, 0); ok {
		t.Error("an unknown tick rate must not be read as the release velocity")
	}
}

// TestThrowFormStamping drives the whole inference through the agg:
// throw row + thrower state + two samples → `form` on the row; a throw
// the demo named no thrower for (nil) and a discarded round's throw
// (never stored) stamp NOTHING — unknown is never a guessed label.
func TestThrowFormStamping(t *testing.T) {
	const entity = 512

	// Both inputs arrive → the row carries the label.
	a := newAgg()
	a.grenadeThrown(100, 76561198000000001, "donk", entity, "HE Grenade", nil, nil, nil)
	a.noteThrowerState(entity, false, 0)
	a.noteThrowSamples([]GrenadeSample{
		{Entity: entity, Tick: 100, X: 0, Y: 0, Z: 0},
		{Entity: entity, Tick: 101, X: 10, Y: 0, Z: 0}, // |v0| = 640 → full
	}, 64)
	form := throwFormAt(t, a, 0)
	if form != "full" {
		t.Errorf("form = %q, want full", form)
	}
	// Every OTHER detail field survived the stamp untouched.
	var d map[string]any
	if err := json.Unmarshal([]byte(a.events[0].DetailJSON), &d); err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d["thrower"] != "donk" || d["grenade"] != "HE Grenade" {
		t.Errorf("the stamp disturbed the row's other fields: %v", d)
	}

	// Airborne beats the power class.
	b := newAgg()
	b.grenadeThrown(100, 1, "donk", entity, "HE Grenade", nil, nil, nil)
	b.noteThrowerState(entity, true, 250)
	b.noteThrowSamples([]GrenadeSample{
		{Entity: entity, Tick: 100, X: 0, Y: 0, Z: 0},
		{Entity: entity, Tick: 101, X: 40, Y: 0, Z: 0},
	}, 64)
	if got := throwFormAt(t, b, 0); got != "jump" {
		t.Errorf("airborne form = %q, want jump", got)
	}

	// No thrower named → no label (unknown, never "standing").
	c := newAgg()
	c.grenadeThrown(100, 1, "donk", entity, "HE Grenade", nil, nil, nil)
	c.noteThrowSamples([]GrenadeSample{
		{Entity: entity, Tick: 100, X: 0, Y: 0, Z: 0},
		{Entity: entity, Tick: 101, X: 40, Y: 0, Z: 0},
	}, 64)
	if got := throwFormAt(t, c, 0); got != "" {
		t.Errorf("an unnamed thrower must stamp nothing, got %q", got)
	}

	// A discarded round's throw stores no row → nothing to stamp, and no
	// OTHER row may be stamped by mistake.
	d2 := newAgg()
	d2.discarding = true
	d2.grenadeThrown(100, 1, "donk", entity, "HE Grenade", nil, nil, nil)
	d2.discarding = false
	d2.grenadeThrown(200, 1, "donk", 999, "Smoke Grenade", nil, nil, nil)
	d2.noteThrowerState(entity, false, 0)
	d2.noteThrowSamples([]GrenadeSample{
		{Entity: entity, Tick: 100, X: 0, Y: 0, Z: 0},
		{Entity: entity, Tick: 101, X: 40, Y: 0, Z: 0},
	}, 64)
	if len(d2.events) != 1 {
		t.Fatalf("events = %d, want 1 (the discarded throw stores nothing)", len(d2.events))
	}
	if got := throwFormAt(t, d2, 0); got != "" {
		t.Errorf("a discarded throw must stamp nothing, got %q", got)
	}
}

// throwFormAt reads the `form` field off event i ("" = no label).
func throwFormAt(t *testing.T, a *agg, i int) string {
	t.Helper()
	var d struct {
		Form string `json:"form"`
	}
	if err := json.Unmarshal([]byte(a.events[i].DetailJSON), &d); err != nil {
		t.Fatalf("detail_json: %v", err)
	}
	return d.Form
}
