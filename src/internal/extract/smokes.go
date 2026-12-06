package extract

import (
	"encoding/json"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// Smoke lifetimes for the encounter windows (owner ruling 2026-12-05: smoke
// aware, NOT blind-aware). A cloud's live span is the demo's own pairing of
// smokegrenade_detonate → smokegrenade_expired by entityid + round — the SAME
// pairing rule the replay frontend applies (frontend/src/lib/replay/world.js
// loadAreaEnds), so the stored flag and the replay's drawn cloud share one
// truth. Blind/flash events (player_blind, flashbang_explode, …) never reach
// this file: only the two smokegrenade_* names are read.

// smokeGenericStart / smokeGenericEnd are the two raw game-event names whose
// rows pair into one smoke lifetime (CS2.md "Smoke ⇄ fire interactions": the
// entityid + round pair is verified on the golden demo).
const (
	smokeGenericStart = "smokegrenade_detonate"
	smokeGenericEnd   = "smokegrenade_expired"
)

// smokeStart is one detonation waiting for its expiry.
type smokeStart struct {
	tick int
	pos  [3]float64
	have bool // a position was recorded; a volume is never built without one
}

// smokeEntityPayload is the pair of raw payload fields read here: entityid is
// the game event's own pairing key, x/y/z the detonation position the event
// carries. Pointers = presence: a missing field is unknown, never a zero.
type smokeEntityPayload struct {
	EntityID *float64 `json:"entityid"`
	X        *float64 `json:"x"`
	Y        *float64 `json:"y"`
	Z        *float64 `json:"z"`
}

// smokeVolumes pairs a match's raw smoke rows into live volumes. The rules,
// mirroring world.js loadAreaEnds exactly:
//
//   - a row whose entityid is absent / non-numeric / <= 0 can never honestly
//     pair — skipped, never a guessed id;
//   - pairing is FIFO per (round, entityid): starts and ends come back in row
//     order (chronological), one live entity id cannot repeat inside a round;
//   - an end that PRECEDES (or equals) its earliest waiting start is
//     discarded, never force-matched, and leaves the start still waiting;
//   - an end with no waiting start is ignored;
//   - a detonation with no recorded position yields no volume (unknown is
//     absent, never a guessed 0,0,0).
//
// Position: the typed `grenade` row for the SAME game event at the same
// (round, tick) — demoinfocs dispatches the typed handler and then
// GenericGameEvent inside one handleGameEvent call, so the ticks are equal by
// construction (world.js AREA_END_JOBS comment, verified 123/123 on the dev
// library). The raw payload's own x/y/z is the fallback when no typed row
// exists (e.g. a deduped blast).
func smokeVolumes(m *models.ExtractedMatch) []encounter.SmokeVolume {
	type roundTick struct{ round, tick int }
	typedPos := make(map[roundTick][3]float64)
	for _, e := range m.Events {
		if e.Kind == models.EventGrenade && models.UtilityWeaponKind(e.Weapon) == "smoke" &&
			e.PosX != nil && e.PosY != nil && e.PosZ != nil {
			key := roundTick{e.Round, e.Tick}
			if _, dup := typedPos[key]; !dup {
				typedPos[key] = [3]float64{*e.PosX, *e.PosY, *e.PosZ}
			}
		}
	}
	type entKey struct{ round, entity int }
	waiting := make(map[entKey][]smokeStart)
	var out []encounter.SmokeVolume
	for _, g := range m.GenericEvents {
		if g.Round <= 0 {
			continue
		}
		var p smokeEntityPayload
		if err := json.Unmarshal([]byte(g.PayloadJSON), &p); err != nil ||
			p.EntityID == nil || *p.EntityID <= 0 {
			continue
		}
		entity := int(*p.EntityID)
		switch g.Name {
		case smokeGenericStart:
			st := smokeStart{tick: g.Tick}
			if pos, ok := typedPos[roundTick{g.Round, g.Tick}]; ok {
				st.pos, st.have = pos, true
			} else if p.X != nil && p.Y != nil && p.Z != nil {
				st.pos, st.have = [3]float64{*p.X, *p.Y, *p.Z}, true
			}
			key := entKey{g.Round, entity}
			waiting[key] = append(waiting[key], st)
		case smokeGenericEnd:
			key := entKey{g.Round, entity}
			q := waiting[key]
			if len(q) == 0 {
				continue
			}
			if g.Tick <= q[0].tick {
				continue // end precedes its start → not this area's end
			}
			if q[0].have {
				out = append(out, encounter.SmokeVolume{
					Round: g.Round, Start: q[0].tick, End: g.Tick,
					X: q[0].pos[0], Y: q[0].pos[1], Z: q[0].pos[2],
					Entity: entity,
				})
			}
			waiting[key] = q[1:]
		}
	}
	return out
}
