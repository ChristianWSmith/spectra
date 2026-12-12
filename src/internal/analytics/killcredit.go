package analytics

import (
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// KillCredit derives the kill_credit rows: one row per LIVE kill event
// (the events the caller passes — the post-match tail is dropped at load,
// loadLiveEvents), keyed by the event's seq. It is THE kill / team-kill /
// death / assist credit rule; PlayerRounds, the stored kill_credit table
// and the metric seeds that read it all agree by construction.
//
// Sides are the round's freeze-end samples (round_player_sides), the same
// source the SQL k CTE joins. An unknown side never matches, so it is
// permissive: a kill with an unknown side counts.
func KillCredit(events []models.Event, sides map[int]map[string]string) []models.KillCredit {
	leavers := leaverDisconnectKeys(events)
	out := make([]models.KillCredit, 0)
	for _, e := range events {
		if e.Kind != models.EventKill {
			continue
		}
		out = append(out, killCreditOf(e, resolveRoundSides(sides, e.Round), leavers))
	}
	return out
}

// killCreditOf is the per-kill rule (teamR = the kill's round sides, leavers
// = leaverDisconnectKeys of the match):
//
//	counts_as_kill     attacker set, attacker ≠ victim, and not same-side
//	team_kill          attacker set, attacker ≠ victim, both sides known and equal
//	counts_as_death    victim set
//	is_leaver_self_kill attacker = victim, weapon World, and the victim's
//	                   player_disconnect on the same tick (the disconnect
//	                   self-kill; ruling 2026-11-28 — a real death, no credit)
//	assist_kind        only on a counting kill: assister set, assister ≠
//	                   victim, assister not on the victim's side; 'flash' when
//	                   the kill's assist is a flash assist, else 'plain'
func killCreditOf(e models.Event, teamR map[string]string, leavers map[string]bool) models.KillCredit {
	c := models.KillCredit{Seq: e.Seq}
	aSide, vSide, sSide := teamR[e.Attacker], teamR[e.Victim], teamR[e.Assister]
	if e.Attacker != "" && e.Attacker != e.Victim {
		if sameSide(aSide, vSide) {
			c.TeamKill = true
		} else {
			c.CountsAsKill = true
		}
	}
	c.CountsAsDeath = e.Victim != ""
	c.IsLeaverSelfKill = e.Attacker == e.Victim && e.Weapon == models.WorldWeapon &&
		leavers[leaverSelfKillKey(e.Victim, e.Tick)]
	if c.CountsAsKill && e.Assister != "" && e.Assister != e.Victim && !sameSide(vSide, sSide) {
		c.AssistKind = models.AssistPlain
		if e.AssistedFlash {
			c.AssistKind = models.AssistFlash
		}
	}
	return c
}

// leaverDisconnectKeys is the set of (player, tick) player_disconnect rows:
// a World self-kill on one of these keys is the leaver's disconnect self-kill.
func leaverDisconnectKeys(events []models.Event) map[string]bool {
	keys := map[string]bool{}
	for _, e := range events {
		if e.Kind == models.EventDisconnect && e.Attacker != "" {
			keys[leaverSelfKillKey(e.Attacker, e.Tick)] = true
		}
	}
	return keys
}

// leaverSelfKillKey keys a (player, tick) pair for the disconnect self-kill set.
func leaverSelfKillKey(steamID string, tick int) string {
	return steamID + "|" + strconv.Itoa(tick)
}
