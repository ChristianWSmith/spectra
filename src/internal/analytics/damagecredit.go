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
//
// capped is the HP-capped credit of each hit (cappedHP): the raw damage
// clamped to the victim's remaining HP, replayed in seq order over every
// damage row, so it is computed from the events the caller passes in order.
func DamageCredit(events []models.Event, sides map[int]map[string]string, kills []models.KillCredit) []models.DamageCredit {
	credited := creditedKillKeys(events, kills)
	hp := &cappedHP{}
	out := make([]models.DamageCredit, 0)
	for _, e := range events {
		if e.Kind != models.EventDamage {
			continue
		}
		c := damageCreditOf(e, resolveRoundSides(sides, e.Round), credited)
		c.Capped = hp.credit(e)
		out = append(out, c)
	}
	return out
}

// cappedHP replays each victim's remaining health across one round, the
// rule that caps a hit at the HP the victim still had (external ADR and
// total-damage boards do not count overkill: a 115-damage AWP hit on a
// 10-HP player dealt 10 damage). Every player starts a round at 100 HP.
// A hit with no victim or no damage moves nothing. The HP after a hit is
// the demo's player_hurt health (VictimHealth), which is authoritative;
// when it reads 0 the simulated before-minus-damage is used if that is
// still positive, because a kill reports health 0 and an absent field
// reads the same way.
type cappedHP struct {
	round   int
	started bool
	hp      map[string]int
}

// credit returns the capped credit of one damage row and advances the
// victim's replayed health. The state resets when the round changes.
func (h *cappedHP) credit(e models.Event) int {
	if !h.started || e.Round != h.round {
		h.started, h.round, h.hp = true, e.Round, map[string]int{}
	}
	if e.Victim == "" || e.Dmg <= 0 {
		return 0
	}
	before, ok := h.hp[e.Victim]
	if !ok {
		before = 100
	}
	dealt := e.Dmg
	switch {
	case before <= 0:
		dealt = 0
	case dealt > before:
		dealt = before
	}
	after := e.VictimHealth
	if after < 0 {
		after = 0
	}
	if after == 0 {
		if sim := before - e.Dmg; sim > 0 {
			after = sim
		}
	}
	h.hp[e.Victim] = after
	return dealt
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
