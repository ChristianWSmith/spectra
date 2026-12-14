// Package thresholds is the ONE place an analysis or metric threshold VALUE is written.
//
// Go consts, the SQL {{CONST:NAME}} macro (store.metricConstants), the AnalysisConfig
// defaults and the frontend copies all DERIVE from the entries below: a Go package that
// needs a threshold imports the typed const, the metric SQL reads the SQL-consumer rows,
// and the frontend imports thresholds.generated.js (written by `go generate` in this
// package from All). To add a threshold, see "Adding a threshold" in AGENTS.md.
//
// This package is a stdlib-only leaf: it imports nothing from the module, so any package
// may import it without a cycle.
package thresholds

// Source kinds: where a value comes from.
const (
	KindGame     = "game"     // a CS2 game fact; Ref names a CS2.md entry (bold topic)
	KindResearch = "research" // a measured or documented approximation; Ref names the evidence
	KindOwner    = "owner"    // an owner ruling; Ref names the in-repo text that carries the value
	KindTuning   = "tuning"   // a chosen engineering value; Ref names the reason
)

// Axis values: which layer of the analysis the threshold belongs to.
const (
	AxisAnalysisRule = "analysis-rule" // an AnalysisConfig default (owner-editable, stored per match)
	AxisMetricConst  = "metric-const"  // a {{CONST:NAME}} value read by metric SQL
	AxisCodeAnalysis = "code-analysis" // a fixed window or stride inside an analytics pass
	AxisCodeConst    = "code-const"    // any other code constant shared across layers
)

// Source says where a value comes from. Ref is a CS2.md entry topic for KindGame.
type Source struct {
	Kind string
	Ref  string
}

// Consumers says which layers read the value. The Go consumer is the typed const.
type Consumers struct {
	Go, SQL, JS bool
}

// Entry is one threshold: its name (unique, SQL-style), value, unit and provenance.
type Entry struct {
	Name      string
	Value     float64
	Unit      string
	Source    Source
	Consumers Consumers
	Axis      string
	Doc       string
}

// Typed consts: the Go side of each entry. Untyped, so each converts to the int or float64
// its consumer needs. Values here are the only written copies.
const (
	// Counter-strafing (CS2.md "Player movement speed for accuracy (horizontal vs 3-D)";
	// the counter-strafe rows in schema.sql carry the value): a shot counts as fired while
	// nearly stopped when its horizontal speed is below this fraction of the weapon's max run
	// speed. 0.34 is CS_PLAYER_SPEED_DUCK_MODIFIER. The 0.95 remap top is not a threshold.
	CounterStrafeFraction = 0.34

	// Utility metrics (FlashBlinds stores the floor flag and the capped blind time per
	// blind row; the floor is user-settable, the cap is a game fact). Whole milliseconds.
	UtilBlindFloorMS = 300
	UtilBlindCapMS   = 4870
	// UtilDefaultTickRate is the tick rate assumed when a match has none recorded, and the
	// CS2 fixed simulation rate (analytics.DefaultTickRate, heat-event fallback).
	UtilDefaultTickRate = 64

	// ProfileWindowMatches is the career profile's mean window: the last this many ranked
	// matches (the career_profile_window_mean_20 metric; the window is a stored-metric
	// constant, not a frontend setting).
	ProfileWindowMatches = 20

	// Aim metrics (the shared aim SQL in aim_sql.go; schema.sql's aim rows read them). Times are
	// whole milliseconds, angles whole degrees.
	AimEngageWindowMS = 2000
	AimShotConeDeg    = 10
	AimTTKKillGraceMS = 250
	BurstMinShots     = 4
	BurstGapMS        = 1000

	// Aim setting bounds: the largest value each aim setting accepts (its lower bound is 0,
	// the burst minimum's is BurstMinShotsMin). The persistence check (analyticservice
	// checkAimBound) and the Analysis Primitives inputs read these.
	AimEngageWindowMaxMS = 5000
	AimShotConeMaxDeg    = 90
	AimTTKGraceMaxMS     = 2000
	BurstGapMaxMS        = 2000
	BurstMinShotsMin     = 1
	BurstMinShotsMax     = 30

	// Movement step heights (CS2.md "Jump height: 56 moving vs 65 stationary crouch"): the zone
	// editor's bounds are expressed in jumps of these sizes (frontend zoneheights.js).
	JumpUnits       = 56
	CrouchJumpUnits = 65

	// Encounter visibility defaults (the EncounterBuild rule; owner addendum 2026-12-13,
	// ANALYSIS-VISIBILITY.md): the visible-face grid density and points required, and the
	// timeline rules (ticks; distance in world units, 0 = off).
	VisGridN = 2
	// VisGridNMin/VisGridNMax are the accepted bounds of that density: the sampler's
	// validation (encounter.NewVisibleFaceGrid), the SetAnalysisConfig check and the
	// Analysis Primitives inputs all read them here.
	VisGridNMin    = 2
	VisGridNMax    = 5
	VisRequired    = 1
	VisMinTicks    = 2
	VisGapTicks    = 4
	VisMaxDistance = 0

	// Utility pairing and attribution windows (seconds). UtilPairWindowS also bounds the
	// heat-event throw → detonation link.
	UtilPairWindowS  = 30.0
	UtilBurnWindowS  = 7.0
	UtilHEWindowS    = 4.0
	UtilFlashWindowS = 5.0

	// Grenade carry limits (game facts, Competitive/Premier/Wingman: CS2.md "Grenade purchase /
	// carry limits"): a player holds at most UtilCarryMax grenades in total and at most
	// UtilFlashCarryMax flashbangs. The loadout editor (lib/loadoutdefs.js) and the loadout
	// validation (analyticservice SetAnalysisConfig) read them.
	UtilCarryMax      = 4
	UtilFlashCarryMax = 2

	// Floor learning (internal/floorlearn): the sidecar's stored frame rate, the scan's
	// judged positions per second, the column reach in world units, and the step height
	// the floor map walks (the game fact, sv_stepsize). Every value is folded into the
	// floor_scans key (floorlearn.ScanKey) and the replay analysis stream fingerprint.
	FloorFrameRate        = 64
	FloorSamplesPerSecond = 8
	FloorReach            = 24
	FloorStepHeight       = 18
	// CrouchHeight is the crouched player hull height (CS2.md "Crouched player
	// hull height (54 units)"): the clearance a floor column needs above a deck
	// (internal/floors' clearance probe) and the smallest gap between two floor
	// heights that can hold a player between them (the replay's elevation level
	// split, LEVEL_GAP, and the zone editor's FLOOR_GAP read the JS copy).
	CrouchHeight = 54

	// Floor build (internal/floors): the clearance box the standability probe
	// raises (PlayerWidth wide, CrouchHeight tall — CS2.md "Player hull
	// dimensions (32 wide, 54 crouched)"), the owner-given walkable slope
	// bound, and the standability corner offset (±half the 16-unit lattice
	// cell: placementOffsets tries the cell centre and those four corners).
	FloorPlayerWidth     = 32
	FloorWalkableNormalZ = 0.7
	FloorCornerFit       = 8

	// Composed-coverage labelling (internal/mappack render_alpha): the
	// solid/clear majority point of a draw's mapped footprint, the Wilson
	// score interval's z the adaptive sampler decides on, and the smallest
	// sample count that interval may decide on.
	RenderCoverageThreshold  = 0.5
	RenderWilsonZ            = 3
	RenderMinAdaptiveSamples = 16

	// Trade-kill defaults (AnalysisConfig seeds): the window in seconds and the opportunity
	// radius in world units.
	TradeWindowS     = 5.0
	TradeOppDistance = 1000
	// The accepted trade-window range in seconds, inclusive: SetAnalysisConfig's check and
	// the Analysis Primitives input both read it here.
	TradeWindowMinS = 1.0
	TradeWindowMaxS = 30.0

	// SmokeRadius is the smoke cloud radius in world units. 144 is the CS:GO-documented value;
	// CS2's is unpublished, so it is an approximation (see encounter.SmokeRadius).
	SmokeRadius = 144.0

	// Loss bonus (CS2.md "Loss bonus"): a lost round pays LossBonusBase plus
	// LossBonusStep per loss in the team's count, the count capped at LossBonusMax.
	// Every half starts the count at LossBonusStart (mp_starting_losses).
	LossBonusBase  = 1400
	LossBonusStep  = 500
	LossBonusMax   = 4 // mp_consecutive_loss_max
	LossBonusStart = 1 // mp_starting_losses

	// FreePistolValue is the equipment value a free spawn-issued default
	// pistol (USP-S / P2000 / Glock-18) counts at when held at freeze time
	// end (CS2.md "Free spawn-issued default pistol").
	FreePistolValue = 200
)

// All is every threshold, in the order the generated files list them.
var All = []Entry{
	{
		Name: "COUNTER_STRAFE_FRACTION", Value: CounterStrafeFraction, Unit: "fraction",
		Source:    Source{Kind: KindGame, Ref: "Player movement speed for accuracy (horizontal vs 3-D)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "share of a weapon's max run speed below which a shot counts as fired while nearly stopped (counter-strafing)",
	},
	{
		Name: "UTIL_BLIND_FLOOR_MS", Value: UtilBlindFloorMS, Unit: "ms",
		Source:    Source{Kind: KindOwner, Ref: "0.3 s blind floor (owner-settable default, analysis_settings)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "default of the user-settable blind floor: a flash blind shorter than this is not counted as blinded (0.3 s)",
	},
	{
		Name: "UTIL_BLIND_CAP_MS", Value: UtilBlindCapMS, Unit: "ms",
		Source:    Source{Kind: KindOwner, Ref: "4.87 s blind cap (game maximum)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeAnalysis,
		Doc: "per enemy, teammate or self, per flash: summed blind time capped at this (4.87 s)",
	},
	{
		Name: "FLOOR_FRAME_RATE", Value: FloorFrameRate, Unit: "frames/s",
		Source:    Source{Kind: KindResearch, Ref: "sidecar position stream: one stored frame per demo frame at 64 a second"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "frame rate the floor scan's sample stride is taken from",
	},
	{
		Name: "FLOOR_SAMPLES_PER_SECOND", Value: FloorSamplesPerSecond, Unit: "samples/s",
		Source:    Source{Kind: KindTuning, Ref: "floor scan sample rate: 8 of the 64 stored frames a second, a chosen cost/coverage trade"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "how often a player's position is judged for a floor (per second of demo)",
	},
	{
		Name: "FLOOR_REACH", Value: FloorReach, Unit: "world units",
		Source:    Source{Kind: KindTuning, Ref: "floor column reach: a column centre within 24 units of the feet is judged for that player"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeAnalysis,
		Doc: "how far (strictly) in x and y a floor column centre may be from a player's feet (the replay's elevation touch radius)",
	},
	{
		Name: "FLOOR_STEP_HEIGHT", Value: FloorStepHeight, Unit: "world units",
		Source:    Source{Kind: KindGame, Ref: "Player step height (walk up without jumping)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeAnalysis,
		Doc: "the largest height change a player walks over without jumping (sv_stepsize); the floor a player stands on is the highest at or below their feet plus this",
	},
	{
		Name: "CROUCH_HEIGHT", Value: CrouchHeight, Unit: "world units",
		Source:    Source{Kind: KindGame, Ref: "Crouched player hull height (54 units)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "crouched player hull height: the clearance a floor deck needs and the smallest gap between two floor heights that can hold a player (54)",
	},
	{
		Name: "FLOOR_PLAYER_WIDTH", Value: FloorPlayerWidth, Unit: "world units",
		Source:    Source{Kind: KindGame, Ref: "Player hull dimensions (32 wide, 54 crouched)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "player hull width: the square clearance box the floor build's standability probe raises",
	},
	{
		Name: "FLOOR_WALKABLE_NORMAL_Z", Value: FloorWalkableNormalZ, Unit: "normal z",
		Source:    Source{Kind: KindOwner, Ref: "owner-given slope bound arccos(0.7) is about 45.6 degrees (floors/walkable.go)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "minimum face-normal z of a walkable surface (arccos(0.7) is about 45.6 degrees)",
	},
	{
		Name: "FLOOR_CORNER_FIT", Value: FloorCornerFit, Unit: "world units",
		Source:    Source{Kind: KindTuning, Ref: "standability corner placements at half the 16-unit lattice cell (floors/clearance.go placementOffsets)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "standing-point corner offset inside a lattice cell (plus or minus half the cell) the standability probe tries",
	},
	{
		Name: "RENDER_COVERAGE_THRESHOLD", Value: RenderCoverageThreshold, Unit: "fraction",
		Source:    Source{Kind: KindOwner, Ref: "composed-coverage label rule, owner-ratified 2026-12-04 (mappack/render_alpha.go)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "solid iff a draw's mapped footprint is at least this opaque (the composed-coverage label)",
	},
	{
		Name: "RENDER_WILSON_Z", Value: RenderWilsonZ, Unit: "standard deviations",
		Source:    Source{Kind: KindResearch, Ref: "Wilson score interval z of 3, a ~99.73% two-sided normal band (mappack/render_alpha.go)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "z of the Wilson score interval the adaptive composed-coverage sampler decides a label on",
	},
	{
		Name: "RENDER_MIN_ADAPTIVE_SAMPLES", Value: RenderMinAdaptiveSamples, Unit: "samples",
		Source:    Source{Kind: KindTuning, Ref: "smallest sample the Wilson interval may decide on (mappack/render_alpha.go)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "smallest sample count the Wilson interval may decide a material's composed-coverage label on",
	},
	{
		Name: "UTIL_CARRY_MAX", Value: UtilCarryMax, Unit: "grenades",
		Source:    Source{Kind: KindGame, Ref: "Grenade purchase / carry limits (per player, per round)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "most grenades one player may hold in a loadout, however they are split (Competitive: 4)",
	},
	{
		Name: "UTIL_FLASH_CARRY_MAX", Value: UtilFlashCarryMax, Unit: "flashbangs",
		Source:    Source{Kind: KindGame, Ref: "Grenade purchase / carry limits (per player, per round)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "most flashbangs one player may hold in a loadout (Competitive: 2); every other grenade kind is capped at one",
	},
	{
		Name: "UTIL_DEFAULT_TICK_RATE", Value: UtilDefaultTickRate, Unit: "ticks/s",
		Source:    Source{Kind: KindResearch, Ref: "CS2 fixed simulation rate, golden demo"},
		Consumers: Consumers{Go: true, SQL: true, JS: true}, Axis: AxisMetricConst,
		Doc: "tick rate assumed when a match has none recorded",
	},
	{
		Name: "PLANT_DURATION_S", Value: PlantDurationS, Unit: "s",
		Source:    Source{Kind: KindGame, Ref: "Plant / defuse durations (CS2)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "fixed game duration of a plant attempt (200 ticks at 64 — the ring's denominator, never the observed span)",
	},
	{
		Name: "DEFUSE_DURATION_S", Value: DefuseDurationS, Unit: "s",
		Source:    Source{Kind: KindGame, Ref: "Plant / defuse durations (CS2)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "fixed game duration of a defuse attempt without a kit (640 ticks at 64)",
	},
	{
		Name: "DEFUSE_KIT_DURATION_S", Value: DefuseKitDurationS, Unit: "s",
		Source:    Source{Kind: KindGame, Ref: "Plant / defuse durations (CS2)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "fixed game duration of a defuse attempt with a kit (320 ticks at 64); an unanswerable kit reads as no kit",
	},
	{
		Name: "C4_TIMER_S", Value: C4TimerS, Unit: "s",
		Source:    Source{Kind: KindGame, Ref: "Competitive round clock (freeze time, round time, C4 timer)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "planted C4 timer — bombEndTick's fallback when no terminator row is loaded (never a cap over a present row)",
	},
	{
		Name: "PROFILE_WINDOW_MATCHES", Value: ProfileWindowMatches, Unit: "matches",
		Source:    Source{Kind: KindTuning, Ref: "the career profile's mean window: the last 20 ranked matches"},
		Consumers: Consumers{Go: true, SQL: true}, Axis: AxisMetricConst,
		Doc: "how many of a player's most recent ranked matches the career window mean averages over",
	},
	{
		Name: "AIM_ENGAGE_WINDOW_MS", Value: AimEngageWindowMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "2 s engagement window (schema.sql aim rows)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "milliseconds after a sighting within which the player must damage or fire at the enemy for an engagement to count (2 s)",
	},
	{
		Name: "AIM_SHOT_CONE_DEG", Value: AimShotConeDeg, Unit: "deg",
		Source:    Source{Kind: KindTuning, Ref: "10° shot cone (schema.sql aim rows)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "degrees between the shot's view direction and the enemy's head within which a shot counts toward time to first shot",
	},
	{
		Name: "AIM_TTK_KILL_GRACE_MS", Value: AimTTKKillGraceMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "250 ms kill grace (aim_metrics_test.go)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "milliseconds after an encounter's last visible tick within which a kill still counts as inside that encounter (time to kill)",
	},
	{
		Name: "AIM_ENGAGE_WINDOW_MAX_MS", Value: AimEngageWindowMaxMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest aim engagement window a setting accepts",
	},
	{
		Name: "AIM_SHOT_CONE_MAX_DEG", Value: AimShotConeMaxDeg, Unit: "deg",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest aim shot cone a setting accepts",
	},
	{
		Name: "AIM_TTK_KILL_GRACE_MAX_MS", Value: AimTTKGraceMaxMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest aim kill grace a setting accepts",
	},
	{
		Name: "BURST_GAP_MAX_MS", Value: BurstGapMaxMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest burst gap a setting accepts",
	},
	{
		Name: "BURST_MIN_SHOTS_MIN", Value: BurstMinShotsMin, Unit: "shots",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "smallest burst minimum a setting accepts",
	},
	{
		Name: "BURST_MIN_SHOTS_MAX", Value: BurstMinShotsMax, Unit: "shots",
		Source:    Source{Kind: KindTuning, Ref: "aim setting bounds (analyticservice checkAimBound, Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest burst minimum a setting accepts",
	},
	{
		Name: "JUMP_UNITS", Value: JumpUnits, Unit: "units",
		Source:    Source{Kind: KindGame, Ref: "Jump height: 56 moving vs 65 stationary crouch"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "height a normal jump reaches, in world units (the zone editor's jump step)",
	},
	{
		Name: "CROUCH_JUMP_UNITS", Value: CrouchJumpUnits, Unit: "units",
		Source:    Source{Kind: KindGame, Ref: "Jump height: 56 moving vs 65 stationary crouch"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "height a stationary crouch jump reaches, in world units (the zone editor's crouch-jump step)",
	},
	{
		Name: "BURST_MIN_SHOTS", Value: BurstMinShots, Unit: "shots",
		Source:    Source{Kind: KindTuning, Ref: "4-shot burst minimum (schema.sql burst rows)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "consecutive shots by one player in one round that make a burst (spray accuracy)",
	},
	{
		Name: "VIS_GRID_N", Value: VisGridN, Unit: "points per edge",
		Source:    Source{Kind: KindTuning, Ref: "visible-face grid N=2 (owner addendum 2026-12-13)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "points per box edge of each visible face in the encounter visibility grid (bounded by VIS_GRID_N_MIN and VIS_GRID_N_MAX); cost grows with N squared",
	},
	{
		Name: "VIS_GRID_N_MIN", Value: VisGridNMin, Unit: "points per edge",
		Source:    Source{Kind: KindTuning, Ref: "visible-face grid bounds (encounter/sampler.go NewVisibleFaceGrid, the SetAnalysisConfig check, the Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "smallest visible-face grid density a setting accepts (points per box edge)",
	},
	{
		Name: "VIS_GRID_N_MAX", Value: VisGridNMax, Unit: "points per edge",
		Source:    Source{Kind: KindTuning, Ref: "visible-face grid bounds (encounter/sampler.go NewVisibleFaceGrid, the SetAnalysisConfig check, the Analysis Primitives inputs)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest visible-face grid density a setting accepts (points per box edge)",
	},
	{
		Name: "VIS_REQUIRED", Value: VisRequired, Unit: "points",
		Source:    Source{Kind: KindTuning, Ref: "any visible point (owner addendum 2026-12-13)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "visible points a viewer needs on a target for a sighting, capped per view at the points visible",
	},
	{
		Name: "VIS_MIN_TICKS", Value: VisMinTicks, Unit: "ticks",
		Source:    Source{Kind: KindTuning, Ref: "2-tick minimum visible duration (owner addendum 2026-12-13)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "shortest sighting that counts, in ticks (0 = off)",
	},
	{
		Name: "VIS_GAP_TICKS", Value: VisGapTicks, Unit: "ticks",
		Source:    Source{Kind: KindTuning, Ref: "4-tick gap tolerance (owner addendum 2026-12-13)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "invisible ticks two sightings of the same pair may have between them and still merge (0 = off)",
	},
	{
		Name: "VIS_MAX_DISTANCE", Value: VisMaxDistance, Unit: "units",
		Source:    Source{Kind: KindTuning, Ref: "unlimited by default (owner addendum 2026-12-13)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "farthest apart, in world units, two players may be and still count as a sighting (0 = unlimited)",
	},
	{
		Name: "BURST_GAP_MS", Value: BurstGapMS, Unit: "ms",
		Source:    Source{Kind: KindTuning, Ref: "1 s gap between burst shots (schema.sql burst rows)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "maximum milliseconds between neighbouring shots inside a burst (spray accuracy)",
	},
	{
		Name: "UTIL_PAIR_WINDOW_S", Value: UtilPairWindowS, Unit: "s",
		Source:    Source{Kind: KindTuning, Ref: "pairs a grenade_throw with its detonation in the same round"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "grenade_throw pairs with the nearest same-thrower / same-kind detonation at most this many seconds later in the same round; also bounds the heat-event link",
	},
	{
		Name: "UTIL_BURN_WINDOW_S", Value: UtilBurnWindowS, Unit: "s",
		Source:    Source{Kind: KindResearch, Ref: "molotov/incendiary burn, golden demo"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "damage attribution after a molotov or incendiary detonation",
	},
	{
		Name: "UTIL_HE_WINDOW_S", Value: UtilHEWindowS, Unit: "s",
		Source:    Source{Kind: KindResearch, Ref: "HE lands within ~3.3 s, golden demo"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "damage attribution after an HE detonation",
	},
	{
		Name: "UTIL_FLASH_WINDOW_S", Value: UtilFlashWindowS, Unit: "s",
		Source:    Source{Kind: KindTuning, Ref: "flash blind attribution (flashpairs.go)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "a blind the flash's thrower applies in [detonation, detonation + window] pairs with that flash",
	},
	{
		Name: "TRADE_WINDOW_S", Value: TradeWindowS, Unit: "s",
		Source:    Source{Kind: KindOwner, Ref: "trade-kill rule defaults (tradeopps.go)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "trade-kill window: a teammate kills the killer within this many seconds of the death",
	},
	{
		Name: "TRADE_WINDOW_MIN_S", Value: TradeWindowMinS, Unit: "s",
		Source:    Source{Kind: KindTuning, Ref: "trade window bounds (analyticservice SetAnalysisConfig, Analysis Primitives input)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "smallest trade window a setting accepts",
	},
	{
		Name: "TRADE_WINDOW_MAX_S", Value: TradeWindowMaxS, Unit: "s",
		Source:    Source{Kind: KindTuning, Ref: "trade window bounds (analyticservice SetAnalysisConfig, Analysis Primitives input)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "largest trade window a setting accepts",
	},
	{
		Name: "TRADE_OPP_DISTANCE", Value: TradeOppDistance, Unit: "world units",
		Source:    Source{Kind: KindOwner, Ref: "trade-kill rule defaults (tradeopps.go)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisAnalysisRule,
		Doc: "trade-opportunity radius in world units (inclusive) around the death position",
	},
	{
		Name: "SMOKE_RADIUS", Value: SmokeRadius, Unit: "world units",
		Source:    Source{Kind: KindResearch, Ref: "Smoke volume: the community voxel-flood-fill model (and one external solver's design doc)"},
		Consumers: Consumers{Go: true, JS: true}, Axis: AxisCodeConst,
		Doc: "smoke cloud radius; an approximation (CS:GO documented value), never a measured CS2 constant",
	},
	{
		Name: "KIT_LAMBDA", Value: KitLambda, Unit: "world units per s",
		Source:    Source{Kind: KindTuning, Ref: "nearest-death score time weight (analytics/defusekits.go kitScore)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "defuse-kit rule: world units added to a pickup's death-match score per second between the death and the pickup",
	},
	{
		Name: "KIT_MATCH_MAX", Value: KitMatchMax, Unit: "world units",
		Source:    Source{Kind: KindTuning, Ref: "hard candidate filter (analytics/defusekits.go DefuseKits)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "defuse-kit rule: a kit pickup further than this (2D) from a kit death drop never claims it",
	},
	{
		Name: "LOSS_BONUS_BASE", Value: LossBonusBase, Unit: "$",
		Source:    Source{Kind: KindGame, Ref: "Loss bonus"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "the CS2 loser bonus paid for a lost round at loss count 0 (cash_team_loser_bonus)",
	},
	{
		Name: "LOSS_BONUS_STEP", Value: LossBonusStep, Unit: "$",
		Source:    Source{Kind: KindGame, Ref: "Loss bonus"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "added per loss in the team's loss count (cash_team_loser_bonus_consecutive_rounds)",
	},
	{
		Name: "LOSS_BONUS_MAX", Value: LossBonusMax, Unit: "losses",
		Source:    Source{Kind: KindGame, Ref: "Loss bonus"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "the loss count is capped here (mp_consecutive_loss_max); the bonus tops out at $3400",
	},
	{
		Name: "LOSS_BONUS_START", Value: LossBonusStart, Unit: "losses",
		Source:    Source{Kind: KindGame, Ref: "Loss bonus"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "the loss count both teams start each half at (mp_starting_losses)",
	},
	{
		Name: "THROW_STRENGTH_LEFT", Value: ThrowStrengthLeft, Unit: "m_flThrowStrength",
		Source:    Source{Kind: KindTuning, Ref: "throw strength buckets (analytics ThrowFacts): a left click reads 1"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "a grenade's m_flThrowStrength at or above this is a full (left-click) throw",
	},
	{
		Name: "THROW_STRENGTH_RIGHT", Value: ThrowStrengthRight, Unit: "m_flThrowStrength",
		Source:    Source{Kind: KindTuning, Ref: "throw strength buckets (analytics ThrowFacts): a right click reads 0"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "a grenade's m_flThrowStrength at or below this is a lob (right-click) throw; strictly between the two is a middle throw",
	},
	{
		Name: "THROW_VEL_MAX_GAP_TICKS", Value: ThrowVelMaxGapTicks, Unit: "ticks",
		Source:    Source{Kind: KindTuning, Ref: "throw velocity differencing (analytics ThrowFacts)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "the widest tick gap between two of a thrower's sampled origins that is differenced into a velocity; wider spans may cross a pause in holding or a teleport",
	},
	{
		Name: "DOOR_BOUNDARY_WINDOW", Value: DoorBoundaryWindow, Unit: "ticks",
		Source:    Source{Kind: KindTuning, Ref: "door churn at round boundaries (doorrule.Derive)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "how close (ticks) a door deletion must be to a round start or end to count as that boundary's churn (the restart recreates the doors; a teardown lone deletion stays)",
	},
	{
		Name: "THROW_SNAP_MAX_TICKS", Value: ThrowSnapMaxTicks, Unit: "ticks",
		Source:    Source{Kind: KindTuning, Ref: "throw snapshot pairing (analytics ThrowFacts)"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeAnalysis,
		Doc: "the widest gap between a grenade throw and the thrower's last held-grenade snapshot that still describes the throw (the same grenade type only)",
	},
	{
		Name: "FREE_PISTOL_VALUE", Value: FreePistolValue, Unit: "$",
		Source:    Source{Kind: KindGame, Ref: "Free spawn-issued default pistol"},
		Consumers: Consumers{Go: true}, Axis: AxisCodeConst,
		Doc: "the equipment value a held free spawn-issued default pistol counts at (the game's price for the sidearm the round start issues)",
	},
}

// Defuse-kit rule (analytics/defusekits.go: the kit holds and the kit ground windows the replay
// analysis stream carries). KitLambda is the time weight of the nearest-death score, in world
// units per second of delay; KitMatchMax is the hard candidate filter (world units, 2D).
const (
	KitLambda   = 5
	KitMatchMax = 4096
)

// Throw facts (analytics ThrowFacts derives the strength bucket, the direction sector and the
// speed from the raw sampled values extract stores). The strength edges are the m_flThrowStrength
// values of a left and a right click.
const (
	ThrowStrengthLeft   = 1.0
	ThrowStrengthRight  = 0.0
	ThrowVelMaxGapTicks = 4
	ThrowSnapMaxTicks   = 4

	// DoorBoundaryWindow is how close (ticks) a door deletion must be to a round
	// boundary to count as that boundary's churn: two seconds at 64 ticks.
	DoorBoundaryWindow = 128
)

// Bomb attempt durations and the C4 timer (CS2 game facts, measured on the
// golden pool — CS2.md "Plant / defuse durations (CS2)" and "Competitive
// round clock (freeze time, round time, C4 timer)"). The JS consumers are
// lib/replay/bomb.js: actionDurationTicks' fixed ring denominators (never the
// attempt's own observed span) and bombEndTick's no-terminator fallback.
const (
	PlantDurationS     = 3.125
	DefuseDurationS    = 10
	DefuseKitDurationS = 5
	C4TimerS           = 40
)
