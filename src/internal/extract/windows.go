package extract

import (
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// windowPrev is the last positioned sample of one player on the tick stream —
// the state the speed rule needs (the rule the windows' speed values follow).
type windowPrev struct {
	tick  int32
	round int
	x, y  float64
}

// windowCollector gathers the match's frames as the parse runs (the same frames
// the position sink receives, at full precision) and builds the encounter
// windows once the parse is complete. The build needs events and rounds, which
// are only final at the end of the parse, so it runs there, before the match is
// returned.
type windowCollector struct {
	occ      encounter.Occluder
	frames   []encounter.Frame
	lastTick int32
	have     bool

	// doors is the per-door pose timeline the occluder reads at parse end
	// (see doors.go): collected on every frame the parse delivers, gated
	// only by the windows being on.
	doors doorTimeline

	// Tick-stream state: the dense per-tick values (speed, weapon, in-air)
	// the windows carry. Counted frames only, as the tick sink delivers them.
	prev       map[string]windowPrev
	lastSample int32
	haveSample bool

	// voxels are the canonical smoke timelines (internal/smokevox,
	// materialized post-parse in Parse — decode → growth → HE carve),
	// keyed (round, entity). Set before build; nil means every volume
	// stamps through the sphere fallback. This is the marriage: the
	// stamped flag and the replay's drawn cells read ONE reconstruction.
	voxels map[smokeVoxKey]*smokevox.Timeline
}

// add records one frame. A repeated tick (the parser re-observes a tick) is
// dropped, as the tick writer drops it.
func (c *windowCollector) add(tick int32, players []PositionPlayer) {
	if c.have && tick == c.lastTick {
		return
	}
	f := encounter.Frame{Tick: int(tick), Players: make(map[uint64]encounter.Pos, len(players))}
	for _, p := range players {
		f.Players[p.SteamID] = encounter.Pos{
			X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z),
			Duck: p.Duck, Side: p.Side, Yaw: float64(p.Yaw), Pitch: float64(p.Pitch),
		}
	}
	c.frames = append(c.frames, f)
	c.lastTick, c.have = tick, true
}

// addTicks merges one counted frame's tick samples into the frame collected
// at the same tick, by steam id: the weapon and in-air flag as read, and the
// horizontal speed from the previous positioned sample of the same player. A
// repeated tick is dropped, as the tick stream drops it.
func (c *windowCollector) addTicks(tick int32, round int, tickRate float64, samples []models.TickSample) {
	if c.haveSample && tick == c.lastSample {
		return
	}
	if c.prev == nil {
		c.prev = make(map[string]windowPrev)
	}
	var fr *encounter.Frame
	if n := len(c.frames); n > 0 && c.frames[n-1].Tick == int(tick) {
		fr = &c.frames[n-1]
	}
	for _, s := range samples {
		if !s.HasPosition {
			delete(c.prev, s.SteamID)
			continue
		}
		var speed *float64
		if p, ok := c.prev[s.SteamID]; ok && c.haveSample && p.tick == c.lastSample {
			if v, ok := models.TickSpeed(p.tick, p.round, p.x, p.y, tick, round, s.X, s.Y, tickRate); ok {
				speed = &v
			}
		}
		c.prev[s.SteamID] = windowPrev{tick: tick, round: round, x: s.X, y: s.Y}
		if fr == nil {
			continue
		}
		key, err := strconv.ParseUint(s.SteamID, 10, 64)
		if err != nil {
			continue
		}
		if pos, ok := fr.Players[key]; ok {
			pos.Air = s.InAir
			pos.Speed = speed
			pos.Weapon = s.Weapon
			fr.Players[key] = pos
		}
	}
	c.lastSample, c.haveSample = tick, true
}

// smokeGate wraps the map/door occluder with the smoke model — the owner's
// detection gate (2026-12-06: "the only thing smokes do is impact visibility
// DURING that detection"). A segment is blocked when geometry blocks it OR a
// live smoke cloud covers it (the canonical voxel reconstruction incl. the
// HE carve; the 144u sphere only as the no-journal fallback — encounter.
// SmokedAt is THE test, the same one the stored flag stamps with).
//
// Because smoke is an occluder here, the UNCHANGED detection logic does the
// rest: Build's visibleEnemy fails when every segment to the enemy is smoked
// → the shot seeds nothing (NoLineOfSight); pairVisibleAt fails the same way
// → a window stops extending at the tick the pair is fully enveloped (and a
// later clear tick can re-seed a new window — split falls out of the
// shot-seeded design). A blown-open (carved) cloud reads clear, so the
// sighting qualifies during the carve window.
//
// The occluder only carries a tick, so the volumes' round is resolved from
// it (rounds are tick-disjoint in production; the resolution also keeps a
// foreign round's cloud out of this round's windows when a fixture overlaps
// ranges — TestWindowBuildRoundScopesSmoke's pin). Volumes are indexed by
// round first: the occluder runs on every visibility segment of the parse,
// and only the tick's round's clouds are ever consulted.
func smokeGate(occ encounter.Occluder, rounds map[int]encounter.Range, smokes []encounter.SmokeVolume) encounter.Occluder {
	if len(smokes) == 0 {
		return occ
	}
	byRound := make(map[int][]encounter.SmokeVolume, len(smokes))
	for _, v := range smokes {
		byRound[v.Round] = append(byRound[v.Round], v)
	}
	spans := make([]roundSpan, 0, len(rounds))
	for r, rng := range rounds {
		spans = append(spans, roundSpan{round: r, start: rng.Start, end: rng.End})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return func(tick int, a, b [3]float64) bool {
		if occ(tick, a, b) {
			return true
		}
		r, ok := roundOfTick(spans, tick)
		if !ok {
			return false // outside every round: no window can live here
		}
		return encounter.SmokedAt(r, tick, a, b, byRound[r])
	}
}

// roundSpan is one counted round's tick range, for resolving a tick to its
// round inside the gate's occluder closure.
type roundSpan struct {
	round      int
	start, end int
}

// roundOfTick resolves tick to its round: the last span starting at or
// before the tick that also contains it (spans are tick-disjoint in
// production — one candidate; the backward walk only matters for
// overlapping fixtures and is bounded by the round count). ok=false when
// the tick is in no round.
func roundOfTick(spans []roundSpan, tick int) (int, bool) {
	for i := sort.Search(len(spans), func(k int) bool { return spans[k].start > tick }) - 1; i >= 0; i-- {
		if tick <= spans[i].end {
			return spans[i].round, true
		}
	}
	return 0, false
}

// shotSeeds extracts the shot seeds detection starts from: every
// weapon_fire event of a counted round with a parseable shooter.
func shotSeeds(m *models.ExtractedMatch) []encounter.Shot {
	var shots []encounter.Shot
	for _, e := range m.Events {
		if e.Kind != "weapon_fire" || e.Round <= 0 || e.Attacker == "" {
			continue
		}
		id, err := strconv.ParseUint(e.Attacker, 10, 64)
		if err != nil {
			continue
		}
		shots = append(shots, encounter.Shot{Round: e.Round, Tick: e.Tick, Shooter: id})
	}
	return shots
}

// roundRanges maps each counted round to its tick span, for the gate's
// tick→round resolution and Build's round bounds. A round owns every tick
// from its start up to the tick before the next round's start (inclusive
// range); the last round runs to the demo's last tick. EndTick is the win,
// not the round's end, so it is never the bound.
func roundRanges(m *models.ExtractedMatch) map[int]encounter.Range {
	rounds := make(map[int]encounter.Range, len(m.Rounds))
	sorted := append([]models.Round(nil), m.Rounds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartTick < sorted[j].StartTick })
	for i, r := range sorted {
		end := m.Match.DurationTicks - 1
		if i+1 < len(sorted) {
			end = sorted[i+1].StartTick - 1
		}
		if end < r.StartTick {
			end = r.EndTick
		}
		rounds[r.Number] = encounter.Range{Start: r.StartTick, End: end}
	}
	return rounds
}

// joinedSmokes pairs the match's raw smoke rows with their reconstructed
// voxel timelines by (round, entity) — the replay's own journal key. An
// unjoined volume keeps the documented sphere fallback.
func joinedSmokes(m *models.ExtractedMatch, voxels map[smokeVoxKey]*smokevox.Timeline) []encounter.SmokeVolume {
	smokes := smokeVolumes(m)
	for i := range smokes {
		if tl := voxels[smokeVoxKey{round: smokes[i].Round, entity: smokes[i].Entity}]; tl != nil {
			smokes[i].Cells = tl
		}
	}
	return smokes
}

// windowRows converts built windows + encounters into the stored rows,
// stamping the smoke flag per sample at build time (stored, never
// re-derived at read time) — the detection's recorded determination
// (data for replay/exports; metrics never read it).
func windowRows(wins []encounter.Window, encs []encounter.Encounter, smokes []encounter.SmokeVolume) []models.EncounterWindow {
	rows := make([]models.EncounterWindow, len(wins))
	for i, w := range wins {
		rows[i] = models.EncounterWindow{
			Round: w.Round, P1: strconv.FormatUint(w.P1, 10), P2: strconv.FormatUint(w.P2, 10),
			StartTick: w.Start, EndTick: w.End,
		}
		for _, sm := range w.Samples {
			rows[i].Samples = append(rows[i].Samples, models.WindowSample{
				Tick: sm.Tick, P1Eye: sm.P1Eye, P1World: sm.P1World, P2Eye: sm.P2Eye, P2World: sm.P2World,
				P1Air: sm.P1Air, P2Air: sm.P2Air, P1Speed: sm.P1Speed, P2Speed: sm.P2Speed,
				P1Weapon: sm.P1Weapon, P2Weapon: sm.P2Weapon,
				P1Pitch: sm.P1Pitch, P2Pitch: sm.P2Pitch,
				P1Yaw: sm.P1Yaw, P2Yaw: sm.P2Yaw,
				Smoked: encounter.SmokedAt(w.Round, sm.Tick, sm.P1Eye, sm.P2Eye, smokes),
			})
		}
	}
	for _, e := range encs {
		if e.Window < 0 || e.Window >= len(rows) {
			continue
		}
		rows[e.Window].Encounters = append(rows[e.Window].Encounters, models.Encounter{
			Shooter: strconv.FormatUint(e.Shooter, 10), Enemy: strconv.FormatUint(e.Enemy, 10),
			StartTick: e.Start, EndTick: e.End, SeedTick: e.Seed,
		})
	}
	return rows
}

// build writes the match's encounter windows into m.Windows. occ is the
// map/door occluder; smokeGate composes the smoke model into it (the
// owner's detection gate), so the UNCHANGED encounter.Build logic does
// the rest: a sighting whose every segment to the enemy is smoked seeds
// nothing, and a window stops extending where the pair is fully
// enveloped.
func (c *windowCollector) build(m *models.ExtractedMatch) {
	m.Windows, _ = c.detect(m, true)
}

// detect runs the detection pipeline and returns the stored window rows
// plus Build's sighting stats (seeds qualified / rejected). gate=false
// skips the smoke gate — the PRE-gate baseline the golden
// characterization compares against (same frames, same shots, same
// occluder; only smoke's participation in visibility differs). Production
// always calls detect(m, true).
func (c *windowCollector) detect(m *models.ExtractedMatch, gate bool) ([]models.EncounterWindow, encounter.Stats) {
	return c.detectWith(m, gate, joinedSmokes(m, c.voxels))
}

// detectWith is detect's body with the smoke volumes supplied — the test
// seam for clouds the voxels map cannot carry (fake SmokeClouds pin the
// HE-carve and eye-to-eye behavior without a full reconstruction).
func (c *windowCollector) detectWith(m *models.ExtractedMatch, gate bool, smokes []encounter.SmokeVolume) ([]models.EncounterWindow, encounter.Stats) {
	if len(c.frames) == 0 {
		return nil, encounter.Stats{}
	}
	shots := shotSeeds(m)
	rounds := roundRanges(m)
	occ := c.occ
	if gate {
		occ = smokeGate(c.occ, rounds, smokes)
	}
	encs, st := encounter.Build(c.frames, shots, rounds, occ, 0)
	wins, encs := encounter.BuildWindows(c.frames, encs)
	return windowRows(wins, encs, smokes), st
}
