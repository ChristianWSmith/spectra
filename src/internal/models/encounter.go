package models

// WindowSample is one tick of an encounter window: both participants' eye and
// world positions. The enemy's eye is the canonical aim point (their head); the
// body midpoint is the midpoint of eye and world. Samples belong to the window,
// not to any one encounter.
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
	P1Yaw          float64 // degrees
	P2Yaw          float64
	// Smoked marks that the eye-to-eye segment between the pair passed
	// through a live smoke volume (sphere of encounter.SmokeRadius at its
	// detonation position) at this tick. Computed once at window build time
	// (extract.windowCollector.build → encounter.SmokedAt) and stored with
	// the row; consumers read the stored value — never thresholded at read
	// time. Blind/flash events play NO part (owner ruling 2026-12-05: smoke
	// aware, NOT blind aware).
	Smoked bool
}

// EncounterWindow is the high-fidelity span for one pair of players in one round:
// the union of the overlapping encounters between them. Its samples are the data
// every encounter over it reads. P1 is the lower steam id.
type EncounterWindow struct {
	Round      int
	P1, P2     string
	StartTick  int
	EndTick    int
	Samples    []WindowSample
	Encounters []Encounter
}

// Encounter is one side of a window: who shot at whom, over which span. Both
// sides of a mutual fight reference the same window.
type Encounter struct {
	Shooter   string // steam id (accumulator key)
	Enemy     string
	StartTick int
	EndTick   int
	SeedTick  int
}
