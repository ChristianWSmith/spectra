// Package models is the normalized domain vocabulary shared by the
// extraction engine (internal/extract, which produces these values from a
// parsed demo), the store (internal/extract persists), and the frontend
// services (which return them over the Wails bindings as JSON). No
// demoinfocs or SQL type may leak across package boundaries — these are the
// only shapes that flow.
package models

import (
	"sort"
	"time"
)

// Match lifecycle statuses (matches.status).
const (
	StatusQueued  = "queued"
	StatusParsing = "parsing"
	StatusReady   = "ready"
	StatusFailed  = "failed"
)

// Job lifecycle statuses (jobs.status).
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// Job stages (jobs.stage) — the progress event's coarse position. The
// stage names the pipeline step the job is in; Job.Progress carries the
// job-WIDE position (see Job). The table below gives each stage's OWN 0..1
// point (what the stage reports); StageRanges maps it onto the job-wide bar:
//
//	queued  0.00        claimed, nothing read yet (indeterminate)
//	hash    0 → 1       sha256 bytes read ÷ file size
//	copy    0 → 1       copy-on-import bytes written ÷ file size
//	decompress 0       zstd sniff (opens the parse run)
//	parse   0 → 1       stream bytes consumed ÷ file size (demoinfocs
//	                    pulls as it parses; frame totals are unknowable
//	                    mid-parse for CS2, frames only signal the end)
//	build   0           the parse ended; the match is being assembled (before sidecar)
//	sidecar 0 → 1       closing the replay and analysis sidecars and the match's position meta
//	store   0 → 1       persisting the extract (SaveExtracted)
//	details 0 → 1       writing the replay rows and event details documents
//	analyze_wait 0      waiting for the shared compute lock (before analyze)
//	analyze 0 → 1       post-import analytics pass (fractions per analytics step)
//	metrics 0 → 1       post-import metric compute pass (stored-metrics
//	                    design §4; only emitted when the importer has an
//	                    AfterAnalyze hook — a metric failure never fails
//	                    the job)
//	done    1.00
const (
	// StageHash is the sha256 pass over the source file (before any
	// match row exists — the synthetic Library rows key off it).
	StageHash = "hash"
	// StageCopy is copy-on-import: the raw demo landing in the managed
	// demo dir (skipped when the copy already exists, e.g. a reprocess of a
	// match whose copy was never freed).
	StageCopy   = "copy"
	StageQueued = "queued"
	// StageMemory is a queued job parked by the memory allowance: it has a
	// token's place in line but waits for free memory (budget.MemoryShort).
	StageMemory     = "memory"
	StageDecompress = "decompress"
	StageParse      = "parse"
	StageStore      = "store"
	// StageBuild is the tail of the parse: the frames are read and the
	// match is being assembled (extract.ParseOptions.OnBuild) before the
	// save. Indeterminate (progress 0).
	StageBuild = "build"
	// StageSidecar is the sidecar write after the build: the voice index,
	// the analysis file and the replay sidecar close, and the match's
	// position meta is mirrored onto the row. Its own bar (0 → 1).
	StageSidecar = "sidecar"
	// StageDetails is the replay documents written from the saved match:
	// rows.json and details.json, read back through the store. Its own bar
	// (0 → 1), after the store stage.
	StageDetails = "details"
	// StageAnalyzeWait is the wait for the shared compute lock before an
	// analyze pass starts (a metric sweep or RecomputeAll may hold it).
	StageAnalyzeWait = "analyze_wait"
	// StageAnalyze is the post-import analytics pass (M3, library worker).
	StageAnalyze = "analyze"
	// StageCareer is the one career rebuild a recompute batch runs after its
	// last member (analyticservice.go spawn): the player profiles are updated
	// from every match, which takes 16-34 s on a big library. Indeterminate.
	StageCareer = "career"
	StageDone   = "done"
)

// StageRange is one stage's span of the job-wide bar: the stage's own 0..1
// point maps to Lo + point*(Hi-Lo). A stage with no point of its own (build,
// analyze_wait) holds Lo until the next stage begins.
type StageRange struct{ Lo, Hi float64 }

// JobCeiling is the highest job-wide point a running job reaches. The last
// stage stops here, so the bar never reads full before the job is really done
// (the done stage is the only 1.00).
const JobCeiling = 0.98

// jobStageCost is each stage's share of a job's work, in seconds measured on
// the golden demo (one import per run, the real
// parser, a RAM-backed copy dir):
//
//	copy on  (total 122.8 s): hash 1.7 · copy 0.2 · parse 112.4 · build 2.6 · store 3.7 · analyze 2.3
//
// The weights are the rounded midpoints of the two runs; analyze_wait is zero
// (it only waits when another analysis holds the lock). A copy on a real disk
// costs more than the RAM figure, so copy is weighted a little above it.
//
// The measured store figure (3.7 s midpoint) is split three ways across the
// sidecar, store and details stages. The split is an ESTIMATE, not a
// measurement: the three weights sum to the measured 3.7, so the total and
// every other stage's proportion stay as measured, and only the bar's
// division inside the save changes. Re-measure when the save path changes.
//
// jobStageCost is the table StageRanges lays out.
var jobStageCost = []struct {
	stage string
	cost  float64
	copy  bool
}{
	{StageHash, 1.7, false},
	{StageCopy, 0.5, true},
	{StageDecompress, 0, false},
	{StageParse, 117, false},
	{StageBuild, 2.4, false},
	{StageSidecar, 1.6, false}, // estimate: share of the measured store 3.7
	{StageStore, 1.4, false},   // estimate: share of the measured store 3.7
	{StageDetails, 0.7, false}, // estimate: share of the measured store 3.7
	{StageAnalyzeWait, 0, false},
	{StageAnalyze, 3.4, false},
}

// StageRanges lays a job's stages over 0..JobCeiling in pipeline order, each
// stage's width proportional to its cost over the stages that run. copies says
// whether the job copies its demo (copy-on-import, or a reprocess that needs a
// new copy). A stage with zero cost sits at the point where it starts.
func StageRanges(copies bool) map[string]StageRange {
	total := 0.0
	for _, st := range jobStageCost {
		if st.copy && !copies {
			continue
		}
		total += st.cost
	}
	out := make(map[string]StageRange, len(jobStageCost))
	at := 0.0
	for _, st := range jobStageCost {
		if st.copy && !copies {
			continue
		}
		w := st.cost / total * JobCeiling
		out[st.stage] = StageRange{Lo: at, Hi: at + w}
		at += w
	}
	return out
}

// PlottedEventKinds is THE canonical list of the event kinds a map surface
// plots: kills, deaths and damage read events, and the per-grenade heatmaps
// read grenade_throw (the throw origin) and grenade (the blast). Zone linkage
// (analytics.ZoneLinks) writes rows for exactly these kinds, and the root
// heatmap test pins the kinds its heatmap registries read to this list.
var PlottedEventKinds = []string{EventKill, EventDamage, EventGrenadeThrow, EventGrenade}

// Event kinds (events.kind). The timeline filter and round views key off
// these strings; keep them stable once shipped.
const (
	EventKill        = "kill"
	EventDamage      = "damage"
	EventBlind       = "blind"
	EventBombPlant   = "bomb_plant"
	EventBombDefuse  = "bomb_defuse"
	EventBombExplode = "bomb_explode"
	EventBombDrop    = "bomb_drop"
	EventBombPickup  = "bomb_pickup"
	// The plant/defuse ATTEMPT lifecycle — the entity-derived demoinfocs
	// mimic events (BombPlantBegin / BombPlantAborted / BombDefuseStart /
	// BombDefuseAborted): a begin/start OPENS an attempt the frontend
	// closes with the matching bomb_plant / bomb_defuse completion or the
	// *_abort cancel. No stat counts them (rings + cue points only), and
	// the raw bomb_beginplant / bomb_begindefuse game events still ride
	// generic_events — the *_abort cancels have NO raw counterpart, so
	// these typed rows are the ONLY cancel signal. Verified on the golden
	// pool (extract's TestDiagPlantDefuseSequences: 92 plant + 32 defuse
	// attempts, an abort never co-occurs with a completion).
	EventBombPlantBegin  = "bomb_plant_begin"
	EventBombPlantAbort  = "bomb_plant_abort"
	EventBombDefuseStart = "bomb_defuse_start"
	EventBombDefuseAbort = "bomb_defuse_abort"
	EventGrenadeThrow    = "grenade_throw"
	EventGrenade         = "grenade"
	// weapon_drop / weapon_pickup — dropped-gun and dropped-utility
	// evidence for the replay map's drop layer (ONE kind pair for guns
	// and util; detail_json `cat` carries the "gun"|"util" split from
	// the CANONICAL util set models.IsUtilityWeapon). A weapon_drop row
	// is inferred at events.Kill (primary → secondary → no gun, plus at
	// most one util: last-held → most expensive — analytics.InferDeathDrops
	// owns the rule) and stores the victim's position at the kill tick;
	// a weapon_pickup row is the raw item_pickup event restricted to
	// gun/util items (the picker's position at that tick) — the
	// terminator the frontend evidence rule (lib/replay/drops.js) reads.
	// Raw game events for these kinds ride generic_events like every
	// other untyped source (the *_drop rows are inference, so they carry
	// no raw payload of their own).
	EventWeaponDrop   = "weapon_drop"
	EventWeaponPickup = "weapon_pickup"
	// EventDecoyActivated is the game's decoy_started: the decoy's
	// ACTIVATION, stored as the demo says it. It is NOT a detonation
	// (the EXPLOSION stays an EventGrenade row: decoy_detonate →
	// BaseGrenade.Explode). What the activation means is the consumer's
	// call: the Replay pairs it to the flight's rest and the noise window
	// (lib/replay/decoy.js); no analysis rule counts it as a detonation
	// (analytics and the heatmaps match EventGrenade exactly).
	EventDecoyActivated = "decoy_activated"
	// EventGrenadeBounce marks a grenade projectile BOUNCING off a
	// surface: a CMsgSosStartSoundEvent for one of the five grenade
	// bounce soundevents (HEGrenade.Bounce / Flashbang.Bounce /
	// SmokeGrenade.Bounce / Molotov.Bounce / IncGrenade.Bounce — no
	// decoy bounce exists), deduplicated per (source entity, tick, name)
	// because the game fires two SOS messages for most bounces (their
	// origins differ by <1 u; the first one wins). Row positions come
	// from packed_params — a bounce whose origin cannot be parsed is
	// SKIPPED, never stored without a guessed position (missing required
	// input ⇒ no row). Deliberately NOT an EventGrenade/EventDecoyActivated:
	// no stat or detonation/landing rule may count a bounce, and the
	// replay pairs throw → bounces → det by the projectile entity (the
	// `entity` key in detail_json, shared with grenade_throw/grenade).
	EventGrenadeBounce = "grenade_bounce"
	// EventExtinguish marks a fire being PUT OUT — the SOS
	// Molotov.Extinguish soundevent, the ONLY extinguish soundevent in the
	// install (no Incendiary variant: the same sound plays whether a
	// Molotov or an Incendiary fire dies, and in BOTH scenarios the owner
	// specified — smoke lands on a burning fire, or a firebomb lands
	// inside an active smoke and never ignites). Captured by extract's
	// third SOS wave (sos.go fireCueDefs) and played as an audio-only
	// replay cue (sfx.js fireCues) — deliberately claimed by NO landmark
	// CATEGORIES entry (owner: no feed visibility, 2026-11-12), so it is
	// fetched by the world draw set but never listed by the feed.
	EventExtinguish = "extinguish"
	// EventStartFailed marks a firebomb's AIR-BURST failure cue — the SOS
	// Molotov.StartFailed / IncGrenade.StartFailed soundevents (→
	// …_detonate_air_01.vsnd_c): the fire grenade blooms in the air and no
	// fire is emitted (owner ruling, 2026-11-12; corroborated by the asset
	// names and the Sept 29 2023 patch's in-air vs on-ground bloom
	// sounds). Audibly distinct from the extinguish cue; the row's weapon
	// ("Molotov" / "Incendiary Grenade" — from the soundevent name, never
	// guessed) selects which air-burst file plays. Captured and played
	// unconditionally: play what the demo recorded. Unclaimed like the
	// other cue kinds (no feed entry).
	EventStartFailed = "start_failed"
	// EventFadeOut marks Inferno.FadeOut — the fire fading out. It
	// co-fires at +0 from the SAME source entity as the extinguish cue at
	// suppressed landings (59/66 pool extinguish cues, 5/5 of the
	// land-in-no-fire cases) and also plays at every fire's death — so,
	// captured unconditionally, the replay plays it at fire expiry too
	// (what the demo recorded). Kept because the inventory DOES show it
	// firing at suppressed landings (the probe's carve-out). Unclaimed:
	// audio-only cue, no feed entry.
	EventFadeOut = "fade_out"
	// EventItemLand marks an item landing on a surface: the SOS
	// `weapon.<Category>.Impact` / `defuser.Impact` soundevents from the
	// world (CWorld source). Captured by extract's SOS handler (sos.go
	// itemLandDefs), deduped per (source entity, tick, name), origin-required
	// through packed_params. detail_json carries the category and the exact
	// soundevent name. Kill-correlated in the goldens (medium confidence it is
	// the landing itself); voluntary drops are not covered. Not a death drop
	// (that is the bomb/weapon_drop family). Unclaimed by any landmark
	// category, so it is audio/draw-only until the replay item opts in.
	EventItemLand   = "item_land"
	EventRoundStart = "round_start"
	EventRoundEnd   = "round_end"
	EventConnect    = "player_connect"
	EventDisconnect = "player_disconnect"
	// EventBotTakeover — a control re-assumption: a connected human's
	// controller takes a bot's pawn over (the per-frame
	// demoinfocsControls edge in extract.handlers — the same read the
	// position sink routes through, so the row's tick IS the frame of
	// the identity handoff). Written for the replay's coverage predicate
	// (playercard.js presentAt: coverage spans the human's disconnect →
	// re-assumption — owner report 2026-11-18). Records stay records:
	// a plain typed event beside connect/disconnect. Deliberately NOT
	// sourced from the events.BotTakenOver game event: it never fires
	// for reconnect-recovery (ground truth on the owner's demo
	// 2026-11-18 — zero BotTakenOver events across the whole parse).
	EventBotTakeover = "bot_takeover"
	// EventWeaponFire is one shot fired by a counted player (the
	// WeaponFire game event, the same gate as player_stats.shots): the
	// typed join partner for shots fired and hit rate — shots are
	// count(*) per attacker, hits are the damage rows joined to it.
	// Attacker and weapon only; no position (tick-state joins supply the
	// shooter's speed at the tick, keyed by (match, tick, steam)). The
	// raw payload stays in generic_events alone (no RawJSON pairing
	// here: a second copy per shot would double the row cost).
	// Deliberately NOT a feed or draw kind: no landmark category claims
	// it, so the feed never lists it (see frontend landmarks.js
	// typedKindsFor).
	EventWeaponFire = "weapon_fire"
)

// Sound-event kinds (sound_events.kind) — the classification of one player
// sound heard as a CMsgSosStartSoundEvent (footsteps, landings, jumps, fall
// damage). Extracted from the SOS NAME, never guessed (the material/team
// tokens ride beside them on the row). Keep them stable once shipped.
const (
	// SoundStep is a walking/running footstep: `<CT|T>_<Material>.StepLeft`
	// (the surfaceproperties walkleft/walkright vocabulary).
	SoundStep = "step"
	// SoundLand is a landing: `Land_<Material>.StepLeft`, `Land.Thud` and
	// `Default.Land`.
	SoundLand = "land"
	// SoundJump is a jump: `Gear.JumpLand.CT/.T` and `Default.WalkJump`.
	SoundJump = "jump"
	// SoundFall is fall damage: `Player.DamageFall*`.
	SoundFall = "fall"
)

// Match is the header/lifecycle row for one imported demo (matches table).
// Zero Status means "ready" for extract-produced values.
type Match struct {
	ID            int64   `json:"id"`
	Path          string  `json:"path"`
	SHA256        string  `json:"sha256"`
	Size          int64   `json:"size"`
	Map           string  `json:"map"`
	PatchVersion  int     `json:"patchVersion"`
	TickRate      float64 `json:"tickRate"`
	DurationTicks int     `json:"durationTicks"`
	PlaybackTimeS float64 `json:"playbackTimeS"`
	Frames        int     `json:"frames"`
	ServerName    string  `json:"serverName"`
	ClientName    string  `json:"clientName"`
	GameDir       string  `json:"gameDir"`
	NetProto      string  `json:"netProto"`
	IsPOV         bool    `json:"isPov"`
	RealRounds    int     `json:"realRounds"`
	ScoreCT       int     `json:"scoreCT"`
	ScoreT        int     `json:"scoreT"`
	HalfCT        int     `json:"halfCT"`
	HalfT         int     `json:"halfT"`
	SideSwitches  int     `json:"sideSwitches"`
	// WinnerTeam is the match's winning team key ('ct'|'t', '' tie/unknown),
	// written by the TeamSides derivation (analysis), never by the import.
	WinnerTeam     string    `json:"winnerTeam"`
	EntityClasses  int       `json:"entityClasses"`
	EndEntityCount int       `json:"endEntityCount"`
	ParserVersion  string    `json:"parserVersion"`
	ExtractedAt    time.Time `json:"extractedAt"`
	ParseMS        int64     `json:"parseMs"`
	WarningsCount  int       `json:"warningsCount"`
	Status         string    `json:"status"`
	Error          string    `json:"error"`
	// CTName/TName are the match's DISPLAY names for the score line, which
	// names TEAMS, never sides (sides switch at halftime): the clan name the
	// extract recorded, else `team_<captain>` resolved from team_captains
	// (store.teamDisplayName: clan → captain → ""), else "" — the caller's
	// neutral Team 1/Team 2. This read never guesses.
	CTName string `json:"ctName"`
	TName  string `json:"tName"`
	// Position sidecar mirror (matches.sample_rate / position_frames): 0
	// when the match has no sidecar. The sidecar meta.json is the source
	// of truth when present.
	SampleRate     int `json:"sampleRate"`
	PositionFrames int `json:"positionFrames"`
	// PositionEncoding is the sidecar's quantization scheme ("" = no sidecar).
	PositionEncoding string `json:"positionEncoding"`
	// EncryptedMessages counts svc_EncryptedData net-messages seen during
	// the parse (M4): encrypted chat is demoinfocs-internal (decrypted inner
	// messages dispatch as normal chat events when ParseOptions.NetKey is
	// set), so this counter is the only provenance the UI has for the "chat possibly encrypted" lock chip.
	EncryptedMessages int `json:"encryptedMessages"`
	// MpMaxRounds and MpStartingLosses are the server settings the demo carries
	// (the mp_maxrounds and mp_starting_losses convars, read at parse end). Nil =
	// the demo did not carry the convar: the value is unknown, never a default.
	MpMaxRounds      *int `json:"mpMaxRounds"`
	MpStartingLosses *int `json:"mpStartingLosses"`
}

// Team is one side's summary for a match (teams table).
type Team struct {
	Side  string `json:"side"` // "ct" | "t"
	Name  string `json:"name"`
	Flag  string `json:"flag"`
	Score int    `json:"score"`
}

// Player is identity/final-state data for one participant (players table).
// SteamID is the string form of the SteamID64 — the stable join key.
// FinalStatePresent records whether this row appeared in the final-state
// snapshot (provenance: rows false survived only via event-derived data —
// PRD §6.1, M1 risk "disappearing players").
type Player struct {
	MatchID           int64  `json:"matchId"`
	SteamID           string `json:"steamId"`
	Name              string `json:"name"`
	IsBot             bool   `json:"isBot"`
	Side              string `json:"side"` // "ct" | "t" (final side)
	ClanTag           string `json:"clanTag"`
	CrosshairCode     string `json:"crosshairCode"`
	Rank              int    `json:"rank"`
	RankType          int    `json:"rankType"`
	Wins              int    `json:"wins"`
	Ping              int    `json:"ping"`
	FinalAlive        bool   `json:"finalAlive"`
	FinalStatePresent bool   `json:"finalStatePresent"`
}

// PlayerStats is one player's aggregate for one match (player_stats table).
// Every field is computed by the extractor from events/final state; ratios
// like ADR/HS% are stored precomputed so reads never re-derive them.
type PlayerStats struct {
	MatchID int64  `json:"matchId"`
	SteamID string `json:"steamId"`
	Side    string `json:"side"`
	Name    string `json:"name"` // denormalized for display convenience
	// FlashAssists are AssistedFlash assists, split out of Assists —
	// external scoreboards exclude them from the assist column (the game's
	// own m_iAssists includes them; see models.Round/CS2 knowledge).
	MVPs  int `json:"mvps"`
	Score int `json:"score"`
}

// Round is one round's summary (rounds table). Number is the extractor's
// dense, counted-round index (first-half pistol = 1): knife/warmup/
// post-match rounds are discarded at ingest (extract.agg.roundStart), so
// every stored row is counted play. MVP/MVPReason are best-effort: some
// demos never emit round-MVP data (the golden demo does not) — empty
// means "absent", not zero.
type Round struct {
	MatchID int64  `json:"matchId"`
	Number  int    `json:"number"`
	Winner  string `json:"winner"` // "ct" | "t" | "" (unresolved)
	// WinnerTeam is the winning round's team key (rules.TeamKeyAt); written by
	// the TeamSides derivation (analysis), never by the import.
	WinnerTeam string `json:"winnerTeam"`
	Reason     string `json:"reason"` // CTWin | TerroristsWin | BombDefused | TargetBombed | …
	StartTick  int    `json:"startTick"`
	// WinTick is the tick the round was WON (the point scored), not the round's
	// end. Scoring reads it; spans and durations read RoundEndTick.
	WinTick int `json:"winTick"`
	// RoundEndTick is the round's last tick: the next round's StartTick - 1,
	// or the match's final tick for the last round (rounds.round_end_tick).
	RoundEndTick  int    `json:"roundEndTick"`
	MVP           string `json:"mvp"` // SteamID64, may be empty
	MVPReason     string `json:"mvpReason"`
	EquipCT       int    `json:"equipCT"`
	EquipT        int    `json:"equipT"`
	BombSite      string `json:"bombSite"` // "A" | "B" | ""
	FreezeEndTick int    `json:"freezeEndTick"`
}

// RoundEconomy is one side's economy sample for one round
// (round_economy table). Side is "ct" | "t".
// Spent is the side's real per-round spend: Σ over its players of the
// delta in the live cumulative money-spent counter
// (m_pInGameMoneyServices.m_iTotalCashSpent) between this round's
// freeze time end and the previous one (extract.agg.freezeEnd) — money
// spent on buys, not equipment value.
type RoundEconomy struct {
	MatchID         int64  `json:"matchId"`
	Round           int    `json:"round"`
	Side            string `json:"side"`
	EquipValue      int    `json:"equipValue"`
	MoneySampledSum int    `json:"moneySampledSum"`
	MoneySamples    int    `json:"moneySamples"`
	Spent           int    `json:"spent"`
}

// Event is one normalized typed event (events table). Seq is insertion
// order, assigned by the store. DetailJSON carries the extractor's derived
// detail; RawJSON the original game-event payload (PRD: never silently
// discard). Attacker/Victim/Assister are SteamID64 strings ("" if none).
// PosX/PosY/PosZ are the position the source event exposes — victim/hit
// position for damage/kill, throw position for grenade_throw, detonation
// position for grenade, bomb-entity position for bomb plant/defuse/explode
// — nil when the source lacks a position. AttackerPos* is the attacker's
// position at the source event (kill events — the "where the killer was"
// half of the kills heatmap; nil when the source lacks it).
type Event struct {
	Seq           int     `json:"seq"`
	Tick          int     `json:"tick"`
	Round         int     `json:"round"`
	Kind          string  `json:"kind"`
	Attacker      string  `json:"attacker"`
	Victim        string  `json:"victim"`
	Assister      string  `json:"assister"`
	Weapon        string  `json:"weapon"`
	Headshot      bool    `json:"headshot"`
	Wallbang      bool    `json:"wallbang"`
	Noscope       bool    `json:"noscope"`
	ThroughSmoke  bool    `json:"throughSmoke"`
	AttackerBlind bool    `json:"attackerBlind"`
	AssistedFlash bool    `json:"assistedFlash"`
	Distance      float64 `json:"distance"`
	Hitgroup      string  `json:"hitgroup"`
	Dmg           int     `json:"dmg"`
	// VictimHealth and VictimArmor are the victim's health and armor AFTER
	// the hit, as the demo's player_hurt reports them (damage rows only;
	// non-damage rows keep the zero value). The HP-capped credit is not
	// stored here: analytics.DamageCredit replays it over these facts.
	VictimHealth int `json:"victimHealth"`
	VictimArmor  int `json:"victimArmor"`
	// PostMatch is set at ingest when the row fell outside the real period (the
	// post-match tail); the event-derived folds exclude it (store post_match).
	PostMatch    bool     `json:"postMatch"`
	Site         string   `json:"site"`
	DetailJSON   string   `json:"detailJson"`
	RawJSON      string   `json:"rawJson"`
	PosX         *float64 `json:"posX,omitempty"`
	PosY         *float64 `json:"posY,omitempty"`
	PosZ         *float64 `json:"posZ,omitempty"`
	AttackerPosX *float64 `json:"attackerPosX,omitempty"`
	AttackerPosY *float64 `json:"attackerPosY,omitempty"`
	AttackerPosZ *float64 `json:"attackerPosZ,omitempty"`
	// AttackerInAir is the player_death payload's `attackerinair` (the
	// attacker was midair). demoinfocs' events.Kill has NO MidAir field
	// and dispatches BEFORE the raw GenericGameEvent, so the extractor
	// derives it from the paired payload at flush time (agg.flushRaw).
	// NIL = unknown: no paired payload, an unparseable one, a missing key or
	// a non-bool value. Every other kind also stores NIL (the flag is not
	// observed there). Never coerced to false.
	AttackerInAir *bool `json:"attackerInAir"`
}

// GenericEvent is one raw game-event (generic_events table) — the histogram
// + payload viewer source. RowID is the SQLite rowid (generic_events has no
// primary key; it is the stable record identity for landmark selection).
// Who/Label are service-side display fields built by the ONE generic-event
// labeler (eventlabels.go) — the ConVar/team payload parsing lives there,
// never in a second copy.
type GenericEvent struct {
	MatchID     int64  `json:"matchId"`
	RowID       int64  `json:"rowId"`
	Name        string `json:"name"`
	Tick        int    `json:"tick"`
	Round       int    `json:"round"`
	PayloadJSON string `json:"payloadJson"`
	Who         string `json:"who,omitempty"`
	Label       string `json:"label,omitempty"`
}

// Chat is one chat/system line (chat table).
type Chat struct {
	MatchID int64  `json:"matchId"`
	Tick    int    `json:"tick"`
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	Kind    string `json:"kind"` // "chat" | "system" | "saytext"
	// Channel is the chat channel of a row: "all" (reads [ALL]) or
	// "team" (the speaker's SIDE at that round — [T]/[CT]); "" for
	// system rows (kind "system"/"saytext") and unknown channels — a
	// missing channel never gets a guessed bracket downstream.
	Channel string `json:"channel"`
	// Decrypted marks a chat row recovered from svc_EncryptedData via the
	// .dem.info GC key. v1 always stores 0: decryption happens inside
	// demoinfocs during the parse (the inner messages dispatch as ordinary
	// chat events with no origin provenance), so the extractor cannot
	// honestly distinguish decrypted rows from plaintext ones — see
	// Match.EncryptedMessages for the real state.
	// Set only if an extractor-side provenance signal ever exists.
	Decrypted bool `json:"decrypted"`
}

// SoundEvent is one player sound row (sound_events table): a footstep,
// landing, jump or fall-damage sound a player pawn made, read from a
// CMsgSosStartSoundEvent during the parse. The SOS NAME carries the
// surface data (CS2 puts the material in the event name), so no VPK or
// surfaceproperties read is needed at import time — imports must work
// without CS2 installed.
//
// SteamID is the attributed participant's SteamID64 string — the SAME
// join key every other row uses (extract.playerKey; a bot keeps its
// synthetic 0xFF-prefixed key — this is an event-shaped read, bots are
// never dropped here). Attribution goes source entity → player pawn →
// m_hController → participant; a message whose source is -1 or resolves
// to no participant is SKIPPED — identity is never guessed. Material is
// the name's surface token exactly as the game spells it ("" when the
// name carries none: Gear.JumpLand.*, Default.WalkJump,
// Player.DamageFall*, Land.Thud, Default.Land); TeamPrefix is "ct"/"t"
// when the name carries a team prefix (CT_/T_/Gear.JumpLand.CT), else
// "" — the repo's lowercase side vocabulary. Kind is
// models.SoundStep/SoundLand/SoundJump/SoundFall.
type SoundEvent struct {
	MatchID    int64  `json:"matchId"`
	Tick       int    `json:"tick"`
	Round      int    `json:"round"`
	SteamID    string `json:"steamId"`
	Kind       string `json:"kind"`
	Material   string `json:"material"`
	TeamPrefix string `json:"teamPrefix"`
	SOSName    string `json:"sosName"`
}

// Job is one import/reprocess unit (jobs table). Progress is the job-wide
// 0..1 point: every stage maps its own point into its StageRange (StageRanges),
// so the value never moves backward and never reaches 1 before the job is
// done (JobCeiling). 0 means indeterminate, the UI's moving bar, and is only
// seen before the first stage starts (queued); a stage that starts at 0 still
// shows the same 0 point. The emitter is internal/library's progress reporter.
type Job struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"` // "import" | "reprocess"
	Path       string     `json:"path"`
	Status     string     `json:"status"`
	Progress   float64    `json:"progress"`
	Stage      string     `json:"stage"`
	Error      string     `json:"error"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	MatchID    int64      `json:"matchId"` // 0 until the job has a match row
}

// RoundPlayerSide is one player's side in one round (round_player_sides) —
// the extractor's freeze-end sample. Side is a per-round FACT, not a player
// identity: teams switch sides at halftime and between the knife round and
// the pistol, and the end-of-demo roster snapshot is unreliable (golden
// demo: 3/10 players present).
type RoundPlayerSide struct {
	MatchID int64  `json:"matchId"`
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Side    string `json:"side"` // "ct" | "t"
}

// RoundPlayerMoney is one player's round-end economy sample: the money
// they held when the round started (m_iStartAccount — before any buys),
// the equipment value they carried into it (m_unRoundStartEquipmentValue,
// before freeze-time buys) and what they spent during the round
// (m_iCashSpentThisRound — the game's own per-round counter, read at
// RoundEnd so buys made after freeze time are included). Sampled only
// for players connected at RoundEnd; a player-round without a sample
// keeps player_round_stats' money columns at the table's absence-as-zero
// default (same convention as kills/dmg for rounds not played).
type RoundPlayerMoney struct {
	MatchID    int64  `json:"matchId"`
	Round      int    `json:"round"`
	SteamID    string `json:"steamId"`
	MoneyStart int    `json:"moneyStart"`
	Equip      int    `json:"equip"`
	Spent      int    `json:"spent"`
}

// RoundFreezeEquip is one player's freeze-time-end equipment value
// (round_player_freeze_equip) — the per-player split of the side totals in
// round_economy.equip_value: sampled for every participant playing at the
// same instant the side totals are taken (extract.agg.freezeEnd), so a
// side's rows sum to its total. Side is a per-round fact (same sample as
// round_player_sides). THE Hero input: the round's classification counts
// how many players on one side reached the per-player full-buy threshold
// (models.BuyThresholds.PlayerFull*).
type RoundFreezeEquip struct {
	MatchID int64  `json:"matchId"`
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Side    string `json:"side"` // "ct" | "t"
	Equip   int    `json:"equip"`
}

// FreezeGearItem is ONE item type in one player's freeze-time-end loadout
// (round_player_freeze_gear): the canonical equipment name (demoinfocs'
// EquipmentType.String() — the same spelling the mappack icon table keys
// on) and how many of them the player held at that instant. The kit, armor
// and helmet ride as their own canonical names (DefuseKitName and the two
// Kevlar spellings) because Weapons() never carries them — extract reads
// them off the pawn's item services beside the inventory (extract
// freezeGearOf). Quantized (name → count), one row per item type per
// player per round; the set sampled at the same instant as
// RoundFreezeEquip, so the two row sets share their key.
type FreezeGearItem struct {
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Item    string `json:"item"`
	Qty     int    `json:"qty"`
	// OriginalOwner is the SteamID64 the held item was originally issued or
	// bought to (the weapon entity's original-owner props). It is recorded only
	// for a single held instance (Qty 1); '' = not recorded (a quantized row, or
	// the props were absent). An owner equal to SteamID is a self-owned item;
	// a different owner means the item was picked up from another player.
	OriginalOwner string `json:"originalOwner"`
}

// FreeSpawnPistolItems are the canonical names of the default sidearms the
// round start issues for free (CS2.md "Free spawn-issued default pistol"):
// USP-S / P2000 for CT, Glock-18 for T. The analysis values a held one at its
// extracted price (FreeSpawnPistolPrices, analytics.FreePistols).
var FreeSpawnPistolItems = []string{"USP-S", "P2000", "Glock-18"}

// DeathPosition is one participant's place at a death tick: the victim
// (Alive false) at the death position, or a living participant (Alive
// true). X/Y/Z are nil when the source had no position for that player.
// Persisted to death_positions (store.SaveExtracted).
type DeathPosition struct {
	Round   int      `json:"round"`
	Tick    int      `json:"tick"`
	SteamID string   `json:"steamId"`
	X       *float64 `json:"x,omitempty"`
	Y       *float64 `json:"y,omitempty"`
	Z       *float64 `json:"z,omitempty"`
	Alive   bool     `json:"alive"`
}

// InventoryItem is one entry of a player's inventory as the death-drop
// rule reads it: canonical name (EquipmentType.String() — the same
// spelling events.weapon carries) plus the gun's magazine/reserve ammo
// AT DEATH ("dropped weapons track their ammo/mag state" — authoritative
// on the weapon_drop row; util carries no ammo, so its fields stay 0).
// It is the rule's INPUT face (extract converts the dispatch-time
// inventory into it, analytics.InferDeathDrops consumes it);
// DeathInventoryItem is the stored per-item row.
type InventoryItem struct {
	Name    string
	Mag     int
	Reserve int
}

// DeathInventoryItem is one item the victim held at the kill tick — the
// full inventory a player carried at death, one row per item at the kill
// grain (the inferred weapon_drop events are a separate, unchanged fact).
// Kind is one of "primary", "secondary", "util", "knife_or_other" (knife,
// C4, unknown) or "kit" (the defuse kit, which is not inventory). Slot is
// the item's index in the inventory order; the kit row takes the slot
// after the inventory. Mag/Reserve are the gun's ammo at death and are 0
// for every non-gun row.
type DeathInventoryItem struct {
	Tick    int    `json:"tick"`
	Round   int    `json:"round"`
	SteamID string `json:"steamId"`
	Slot    int    `json:"slot"`
	Kind    string `json:"kind"`
	Item    string `json:"item"`
	Mag     int    `json:"mag"`
	Reserve int    `json:"reserve"`
}

// Voice presence states (match_voice.status).
const (
	// VoicePresent: raw voice messages were seen in the demo.
	VoicePresent = "present"
	// VoiceAbsent: no raw voice messages and no encrypted messages either.
	VoiceAbsent = "absent"
	// VoiceUnknown: no voice message was seen, but encrypted messages
	// arrived without a net key, so voice may sit inside them.
	VoiceUnknown = "unknown"
)

// VoiceProvenance is one match's voice facts from the import: the presence
// status and the counts behind it. VoiceMessages counts raw CSVCMsg_VoiceData
// messages (before any audio check and before the voice gate); Chunks counts
// the chunks the gate delivered to the analysis sidecar; Speakers and Casters
// are the distinct sender XUIDs among those chunks.
type VoiceProvenance struct {
	Status        string `json:"status"`
	VoiceMessages int    `json:"voiceMessages"`
	Chunks        int    `json:"chunks"`
	Speakers      int    `json:"speakers"`
	Casters       int    `json:"casters"`
}

// ExtractedMatch is the complete extract output for one demo — the single
// value internal/extract produces and internal/store persists in one
// transaction. Match fields filled here: everything except ID/Status/Error
// (the store joins it onto the existing lifecycle row).
type ExtractedMatch struct {
	Match Match `json:"match"`
	// ContentSHA256 is the match's content hash: SHA-256 of the decompressed demo
	// stream, taken by the import (match_content_identity). Empty only for callers
	// that never read the stream.
	ContentSHA256 string `json:"contentSha256"`
	// Voice is the match's voice provenance (the match_voice row).
	Voice        VoiceProvenance   `json:"voice"`
	Teams        []Team            `json:"teams"`
	Players      []Player          `json:"players"`
	PlayerStats  []PlayerStats     `json:"playerStats"`
	Rounds       []Round           `json:"rounds"`
	RoundEconomy []RoundEconomy    `json:"roundEconomy"`
	RoundSides   []RoundPlayerSide `json:"roundSides"`
	// RoundMoney are the round-end per-player economy samples
	// (RoundPlayerMoney — start account, carried equipment value, the
	// round's spend) that fill player_round_stats' money columns.
	RoundMoney []RoundPlayerMoney `json:"roundMoney"`
	// RoundFreezeEquip are the freeze-end per-player equipment values
	// (RoundFreezeEquip — one row per playing participant per round),
	// written to round_player_freeze_equip; the Hero classification input.
	RoundFreezeEquip []RoundFreezeEquip `json:"roundFreezeEquip"`
	// RoundFreezeGear are the freeze-end per-player loadouts
	// (FreezeGearItem — one row per item type per player per round),
	// written to round_player_freeze_gear: the gear list behind the Economy
	// rounds expansion's per-player loadout columns. Same sample instant
	// (and the same key) as RoundFreezeEquip; a match with no freeze-end
	// samples has no rows, so its expansion shows no gear (never a
	// guessed loadout).
	RoundFreezeGear []FreezeGearItem `json:"roundFreezeGear"`
	// DeathInventory is the full inventory each victim held at the kill
	// tick (DeathInventoryItem) — persisted to death_inventory.
	DeathInventory []DeathInventoryItem `json:"deathInventory"`
	// DeathPositions are the death-tick positions (DeathPosition) — persisted
	// to death_positions, the trade-opportunity input.
	DeathPositions []DeathPosition `json:"deathPositions"`
	Events         []Event         `json:"events"`
	GenericEvents  []GenericEvent  `json:"genericEvents"`
	Chat           []Chat          `json:"chat"`
	// SoundEvents are the player sounds (footsteps/lands/jumps/fall
	// damage) read from CMsgSosStartSoundEvent — persisted to the
	// sound_events table by SaveExtracted like every other child.
	SoundEvents []SoundEvent `json:"soundEvents"`
	Warnings    []string     `json:"warnings"`
}

// RoundLossBonus is one side's CS2 loss-bonus level for one round
// (round_loss_bonus, analytics.LossBonus): LossCount is the side's team loss
// count BEFORE the round (the level a loss this round pays at) and LossBonus
// is the bonus that count pays on a loss (thresholds.LossBonus*). A side with
// no row (its round was never counted, or no economy row) reads NULL — never 0.
type RoundLossBonus struct {
	Round     int    `json:"round"`
	Side      string `json:"side"`
	LossCount int    `json:"lossCount"`
	LossBonus int    `json:"lossBonus"`
}

// RoundFreePistols is one side's held free spawn-issued default-pistol value
// at one freeze end (round_free_pistols, analytics.FreePistols): granted, not
// bought, and counted INSIDE equipment value (CS2.md "Free spawn-issued
// default pistol"). Value is thresholds.FreePistolValue per held default
// pistol whose recorded original owner is the holder (or unrecorded).
type RoundFreePistols struct {
	Round int    `json:"round"`
	Side  string `json:"side"`
	Value int    `json:"value"`
}

// StampRoundEnds sets every round's RoundEndTick: the next round's StartTick
// - 1, or durationTicks for the last round (the match's final tick). Rounds
// may arrive in any order; the slice is stamped in place.
func StampRoundEnds(rounds []Round, durationTicks int) {
	order := make([]int, len(rounds))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return rounds[order[a]].StartTick < rounds[order[b]].StartTick })
	for k, i := range order {
		if k+1 < len(order) {
			rounds[i].RoundEndTick = rounds[order[k+1]].StartTick - 1
		} else {
			rounds[i].RoundEndTick = durationTicks
		}
	}
}
