package analytics

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// GrenadeLinks pairs each detonation with the throw of the same projectile. Both events
// carry the projectile entity id (detail_json `entity`), so the link is the entity, not a
// guess on tick and thrower: a detonation links to the latest throw of its entity that
// comes at or before it, within window ticks, in the same round, by the same thrower of the
// same utility kind. A throw links at most one detonation (the first that claims it, in tick
// order). An entity id recurs once its projectile is gone, so the round and the window bound
// the match. A row with no entity (-1) links to nothing.
// grenadeLinkTicks is GrenadeLinks' pairing window in ticks: the code window
// utilPairWindowS converted at the match's tick rate. ComputeContextDeferCareer and the matched
// throw pairing (matchedThrows) both take it from here.
func grenadeLinkTicks(cfg Config) int { return cfg.ticks(utilPairWindowS) }

func GrenadeLinks(ents []models.GrenadeEntity, window int) []models.GrenadeLink {
	var throws, dets []models.GrenadeEntity
	for _, e := range ents {
		if e.Entity < 0 {
			continue
		}
		switch e.Kind {
		case models.EventGrenadeThrow:
			throws = append(throws, e)
		case models.EventGrenade:
			dets = append(dets, e)
		}
	}
	byTick := func(list []models.GrenadeEntity) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Tick != list[j].Tick {
				return list[i].Tick < list[j].Tick
			}
			return list[i].Seq < list[j].Seq
		})
	}
	byTick(throws)
	byTick(dets)
	type projectile struct {
		round    int
		attacker string
		util     string
		entity   int
	}
	open := map[projectile][]int{} // throw indices not yet linked, in tick order
	for i, t := range throws {
		k := projectile{t.Round, t.Attacker, t.Util, t.Entity}
		open[k] = append(open[k], i)
	}
	var out []models.GrenadeLink
	for _, d := range dets {
		k := projectile{d.Round, d.Attacker, d.Util, d.Entity}
		cands := open[k]
		// the latest throw at or before the detonation, within the window
		pick := -1
		for j := len(cands) - 1; j >= 0; j-- {
			t := throws[cands[j]]
			if t.Tick > d.Tick {
				continue
			}
			if d.Tick-t.Tick > window {
				break
			}
			pick = j
			break
		}
		if pick < 0 {
			continue
		}
		t := throws[cands[pick]]
		out = append(out, models.GrenadeLink{ThrowSeq: t.Seq, DetSeq: d.Seq})
		open[k] = append(cands[:pick], cands[pick+1:]...)
	}
	return out
}
