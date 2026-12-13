package analytics

import (
	"github.com/ChristianWSmith/spectra/internal/models"
)

// DamageCredit derives the damage_credit rows: one row per LIVE damage event
// (the events the caller passes — the post-match tail is dropped at load,
// loadLiveEvents). It is THE which-damage-counts rule: the metric seeds that
// fold damage (edmg, dmg, the utility and flash damage folds) read the stored
// rows, so the rule exists once.
//
// Sides are the round's freeze-end samples (round_player_sides), the same
// source KillCredit reads. kills is the KillCredit output of the same events:
// converted reads the kill credit of the damage's own tick and pair.
func DamageCredit(events []models.Event, sides map[int]map[string]string, kills []models.KillCredit) []models.DamageCredit {
	credited := creditedKillKeys(events, kills)
	out := make([]models.DamageCredit, 0)
	for _, e := range events {
		if e.Kind != models.EventDamage {
			continue
		}
		out = append(out, damageCreditOf(e, resolveRoundSides(sides, e.Round), credited))
	}
	return out
}

// damageCreditOf is the per-damage rule (teamR = the damage's round sides,
// credited = creditedKillKeys of the match):
//
//	self_damage     attacker unset, or attacker = victim
//	team_damage     attacker and victim both on a known side, and equal (a
//	                self-damage with a known side is a team damage too)
//	counts          not self, and not team: the damage the metrics fold. A
//	                known attacker side against an UNKNOWN victim side counts
//	                neither (the seeds' three-valued NOT, kept so the values
//	                do not move); an unknown attacker side counts.
//	converted       a counted kill of the same tick, attacker and victim exists
//	                (the damage is the kill's own damage, not a lone hit)
func damageCreditOf(e models.Event, teamR map[string]string, credited map[damageKillKey]bool) models.DamageCredit {
	c := models.DamageCredit{Seq: e.Seq}
	aSide, vSide := teamR[e.Attacker], teamR[e.Victim]
	c.SelfDamage = e.Attacker == "" || e.Attacker == e.Victim
	c.TeamDamage = sameSide(aSide, vSide)
	c.Counts = !c.SelfDamage && (aSide == "" || (vSide != "" && aSide != vSide))
	c.Converted = credited[damageKillKey{e.Tick, e.Attacker, e.Victim}]
	return c
}

// damageKillKey is the (tick, attacker, victim) a damage row joins its kill on.
type damageKillKey struct {
	tick           int
	attacker, vict string
}

// creditedKillKeys is the set of (tick, attacker, victim) of the kill events
// whose kill credit counts (counts_as_kill).
func creditedKillKeys(events []models.Event, kills []models.KillCredit) map[damageKillKey]bool {
	counted := map[int]bool{}
	for _, c := range kills {
		if c.CountsAsKill {
			counted[c.Seq] = true
		}
	}
	keys := map[damageKillKey]bool{}
	for _, e := range events {
		if e.Kind == models.EventKill && counted[e.Seq] {
			keys[damageKillKey{e.Tick, e.Attacker, e.Victim}] = true
		}
	}
	return keys
}
