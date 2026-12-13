package encbuild

import (
	"encoding/json"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// Smoke lifetimes for the encounter windows (owner ruling 2026-12-05: smoke
// aware, NOT blind-aware). A cloud's live span is the demo's own pairing of
// smokegrenade_detonate → smokegrenade_expired by entityid + round, the same
// pairing the replay frontend applies (world.js loadAreaEnds).
const (
	smokeGenericStart = "smokegrenade_detonate"
	smokeGenericEnd   = "smokegrenade_expired"
)

type smokeStart struct {
	tick int
	pos  [3]float64
	have bool // a position was recorded; a volume is never built without one
}

// smokeEntityPayload is the raw payload fields read here. Pointers = presence.
type smokeEntityPayload struct {
	EntityID *float64 `json:"entityid"`
	X        *float64 `json:"x"`
	Y        *float64 `json:"y"`
	Z        *float64 `json:"z"`
}

// SmokeVolumesOf pairs a match's raw smoke rows into live volumes (the rules
// the import applied, mirroring world.js loadAreaEnds):
//
//   - an entityid that is absent, non-numeric or <= 0 never pairs;
//   - pairing is FIFO per (round, entityid), in row order;
//   - an end that precedes or equals its earliest waiting start is discarded;
//   - an end with no waiting start is ignored;
//   - a detonation with no recorded position yields no volume.
//
// The position is the typed grenade row of the same (round, tick) when one
// exists, else the raw payload's x/y/z. events and generic are in row order.
func SmokeVolumesOf(events []models.Event, generic []models.GenericEvent) []encounter.SmokeVolume {
	type roundTick struct{ round, tick int }
	typedPos := make(map[roundTick][3]float64)
	for _, e := range events {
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
	for _, g := range generic {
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
				continue // end precedes its start: not this area's end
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

// parseSteamID parses a decimal steam id; ok is false for anything else.
func parseSteamID(s string) (uint64, bool) {
	id, err := strconv.ParseUint(s, 10, 64)
	return id, err == nil
}
