package analytics

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Trade counts of one match (DESIGN 4.4), stored in match_trade_opps (the
// forced subset beside it in match_trade_forced_opps) and in
// trade_kill_tags by ComputeContextDeferCareer. Every rules-derived value is STORED
// at analyze time (AGENTS.md "Analysis-rule derived values"); this file is
// the ONE implementation of the trade-kill rule and of its predicates.
//
// THE TRADE-KILL RULE (the only definition of a trade kill in Spectra):
//
//	A death is TRADED when a living human teammate of the victim, within
//	cfg.TradeOppDistance world units (default models.DefaultTradeOppDistance
//	= 1000u, inclusive) of the victim's death position at the death tick,
//	killed the killer within cfg.TradeWindowS seconds after the death
//	(default models.DefaultTradeWindowS = 5 s, converted to ticks by
//	cfg.ticks; the window is inclusive at its edge).
//	That teammate's kill is a TRADE KILL (one trade_kill_tags row).
//
// Both defaults are the constants in internal/models (analytics.go); the
// store's seeded DefaultConfig and every doc refer to them. The window and
// the radius are read from analysis_config, so a change moves the published fingerprints
// and RecomputeAll rewrites the stored counts.
//
// Definitions, with cfg.TradeWindowS (window, in ticks) and
// cfg.TradeOppDistance (radius, world units, inclusive):
//
//   - A TRADE OPPORTUNITY for a death is a teammate of the victim who was
//     alive at the death tick and within the radius of the victim's death
//     position. The death is an enemy kill in a counted round (killer and
//     victim both have freeze-end sides, in ct/t, and they differ). One
//     opportunity per teammate death; humans only.
//   - FORCED OPPORTUNITIES (owner, 2026-12-06): a teammate's kill of the
//     killer inside the window that the rule above did NOT credit —
//     outside the radius, an unknown death position, or no position row
//     for the teammate — is a success without an opportunity. It is
//     tallied as BOTH a forced opportunity (in opps, the forced subset
//     stored in match_trade_forced_opps) and a trade kill, so every
//     opportunity-denominated trade rate is ≤ 100% by construction, for
//     any opportunity model. The pair's evidence is the kill itself: no
//     range, distance or position is read — or fabricated — for it.
//   - opps: the opportunities of the player (radius-model + forced).
//   - attempts: opportunities in which the player damaged the killer within
//     the window after the death tick ('damage' events, player → killer).
//   - kills (trade_kill_tags rows with a_steam = the player): opportunities in which the player
//     killed the killer within the window ('kill' events, player → killer),
//     plus the forced successes above (a window kill that received no
//     opportunity). This is the trade-kill rule above, counted per
//     opportunity — so kills ≤ opps always.
//   - traded: the player's deaths that have a CREDITED trade (the same
//     predicate as the trade rows above: one answered death, however many
//     teammates answered it). KAST "T" (player_round_stats.traded) and the
//     KillTags 'traded' rows read the same set (AnsweredDeaths), so the three
//     agree by construction.
//   - mate_deaths: the player's deaths in counted rounds at which at least
//     one teammate was alive at the death tick.
//
// Liveness is read from death_positions: a participant has a row at a
// death tick iff it was alive then (the victim's own row is alive = 0). A
// participant killed at that same tick is not treated as alive, even if the
// same-tick snapshot recorded it. A row whose position is NULL is alive but
// cannot be within the radius.
//
// Zero counts write no row (ReplaceTradeOpps is sparse): a match with
// nothing to count leaves no rows, and every read treats "no row" as 0.

// DeathKey addresses one death of a counted round: the round and the victim
// (a player dies once per round).
type DeathKey struct {
	Round  int
	Victim string
}

// tradeOppCounts derives the per-player trade counts, the trade kills and the
// answered deaths of one match. Each credited opportunity yields ONE trade kill
// tag row, attributed to the kill it answers: the teammate's kill of the killer
// (a = teammate, b = killer) inside the window, written to trade_kill_tags. The
// per-player trade kills are counts of those same rows, so the chips and the
// totals come from one pass. answered holds every enemy death that has at least
// one such row: the ONE 'traded' predicate, which PlayerRounds and KillTags read.
// Inputs: the typed events (kills and damage), the counted rounds, the
// freeze-end sides, the death positions, the roster and the config (window
// and radius).
func tradeOppCounts(
	evs []models.Event,
	rounds []RoundInfo,
	sides map[int]map[string]string,
	deathPos []models.DeathPosition,
	players []PlayerRef,
	cfg Config,
) (counts map[string]store.TradeCounts, trades []KillTag, answered map[DeathKey]bool) {
	answered = map[DeathKey]bool{}
	humans := map[string]bool{}
	for _, p := range players {
		if !p.IsBot && p.SteamID != "" {
			humans[p.SteamID] = true
		}
	}
	counted := map[int]bool{}
	for _, r := range CountedRounds(rounds) {
		counted[r.Number] = true
	}
	window := cfg.ticks(cfg.TradeWindowS)
	radius := float64(cfg.TradeOppDistance)

	type tickKey struct {
		round int
		tick  int
	}
	type pairKey struct {
		round    int
		attacker string
		victim   string
	}
	// vicKey addresses the kills OF one player in one round — the scan a
	// forced opportunity runs over (the killer's deaths, answered or not).
	type vicKey struct {
		round  int
		victim string
	}

	// Death-tick snapshot: the rows of each tick, and who died at it.
	atTick := map[tickKey][]models.DeathPosition{}
	diedAt := map[tickKey]map[string]bool{}
	for _, d := range deathPos {
		k := tickKey{d.Round, d.Tick}
		atTick[k] = append(atTick[k], d)
	}
	// Damage and kill ticks per (round, attacker, victim) of counted rounds.
	damageTicks := map[pairKey][]int{}
	killEvs := map[pairKey][]models.Event{}
	killsByVictim := map[vicKey][]models.Event{}
	for _, e := range evs {
		if !counted[e.Round] || e.Attacker == "" || e.Victim == "" || e.Attacker == e.Victim {
			continue
		}
		pk := pairKey{e.Round, e.Attacker, e.Victim}
		switch e.Kind {
		case models.EventKill:
			killEvs[pk] = append(killEvs[pk], e)
			killsByVictim[vicKey{e.Round, e.Victim}] = append(killsByVictim[vicKey{e.Round, e.Victim}], e)
			k := tickKey{e.Round, e.Tick}
			if diedAt[k] == nil {
				diedAt[k] = map[string]bool{}
			}
			diedAt[k][e.Victim] = true
		case models.EventDamage:
			damageTicks[pk] = append(damageTicks[pk], e.Tick)
		}
	}
	// A victim of any kill at the same tick is not alive for that tick's
	// teammate checks.
	killedAtTick := func(k tickKey, sid string) bool { return diedAt[k][sid] }
	// hasTickIn reports whether any tick of the list lies in [lo, hi].
	hasTickIn := func(ticks []int, lo, hi int) bool {
		for _, t := range ticks {
			if t >= lo && t <= hi {
				return true
			}
		}
		return false
	}

	counts = map[string]store.TradeCounts{}
	names := nameOf(players)
	bump := func(sid string, f func(*store.TradeCounts)) {
		if !humans[sid] {
			return
		}
		c := counts[sid]
		f(&c)
		counts[sid] = c
	}

	// Teammates of the victim alive at the death tick, with their positions.
	type aliveRow struct {
		steam string
		pos   models.DeathPosition
	}
	aliveMates := func(k tickKey, side string, exclude string, sd map[string]string) []aliveRow {
		var out []aliveRow
		for _, d := range atTick[k] {
			if !d.Alive || d.SteamID == exclude || killedAtTick(k, d.SteamID) || sd[d.SteamID] != side {
				continue
			}
			out = append(out, aliveRow{steam: d.SteamID, pos: d})
		}
		return out
	}

	// Every death of a counted round: a teammate alive at the death tick
	// makes it a mate-death of the victim; an enemy kill feeds the
	// opportunity rule below.
	seenDeath := map[tickKey]map[string]bool{}
	for _, e := range evs {
		if e.Kind != models.EventKill || !counted[e.Round] || e.Victim == "" {
			continue
		}
		vs := sides[e.Round][e.Victim]
		if vs != "ct" && vs != "t" {
			continue
		}
		k := tickKey{e.Round, e.Tick}
		if seenDeath[k] == nil {
			seenDeath[k] = map[string]bool{}
		}
		if seenDeath[k][e.Victim] {
			continue // a duplicate kill row of the same death
		}
		seenDeath[k][e.Victim] = true
		if len(aliveMates(k, vs, e.Victim, sides[e.Round])) > 0 {
			bump(e.Victim, func(c *store.TradeCounts) { c.MateDeaths++ })
		}
	}
	// Opportunities: each enemy kill of a counted round, measured against the
	// victim's death position — then the FORCED pass (owner, 2026-12-06):
	// a window kill by a teammate that received no opportunity above is
	// tallied as BOTH a forced opportunity and a trade success, so every
	// trade rate (successes ÷ opportunities) is ≤ 100% whatever the
	// opportunity model. The forced pair's evidence is the kill itself —
	// no range or position is read, and none is fabricated.
	for _, e := range evs {
		if e.Kind != models.EventKill || !counted[e.Round] || e.Attacker == "" || e.Victim == "" || e.Attacker == e.Victim {
			continue
		}
		rs := sides[e.Round]
		ks, vs := rs[e.Attacker], rs[e.Victim]
		if (ks != "ct" && ks != "t") || (vs != "ct" && vs != "t") || ks == vs {
			continue
		}
		k := tickKey{e.Round, e.Tick}
		// credited: the (death, teammate) pairs that received an
		// opportunity below. The forced pass counts a pair at most once
		// and never one already credited, so a success is tallied exactly
		// once — normal or forced, never both.
		credited := map[string]bool{}
		var victimAt *models.DeathPosition
		for i := range atTick[k] {
			if atTick[k][i].SteamID == e.Victim {
				victimAt = &atTick[k][i]
				break
			}
		}
		lo, hi := e.Tick, e.Tick+window
		tradesBefore := len(trades)
		// An unknown death position means no radius-model opportunities for
		// this death — it does NOT suppress the forced pass below: the
		// window kill is the evidence.
		if victimAt != nil && victimAt.X != nil && victimAt.Y != nil && victimAt.Z != nil {
			deathAt := [3]float64{*victimAt.X, *victimAt.Y, *victimAt.Z}
			for _, m := range aliveMates(k, vs, e.Victim, rs) {
				if !humans[m.steam] || m.pos.X == nil || m.pos.Y == nil || m.pos.Z == nil {
					continue
				}
				if dist3(deathAt, [3]float64{*m.pos.X, *m.pos.Y, *m.pos.Z}) > radius {
					continue
				}
				pk := pairKey{e.Round, m.steam, e.Attacker}
				credited[m.steam] = true
				bump(m.steam, func(c *store.TradeCounts) { c.Opps++ })
				if hasTickIn(damageTicks[pk], lo, hi) {
					bump(m.steam, func(c *store.TradeCounts) { c.Attempts++ })
				}
				if ke, ok := firstKillIn(killEvs[pk], lo, hi); ok {
					trades = append(trades, KillTag{
						Tick:     ke.Tick,
						Round:    ke.Round,
						Kind:     KindTrade,
						ASteam:   m.steam,
						AName:    names[m.steam],
						BSteam:   e.Attacker,
						BName:    names[e.Attacker],
						Distance: ke.Distance,
						WonBy:    rs[m.steam],
					})
				}
			}
		}
		// FORCED OPPORTUNITIES: a human teammate of the victim (the same
		// side, never the victim himself) killed the killer inside the
		// window while the pair above credited no opportunity — out of
		// range, an unknown death position, or no position row for the
		// teammate. The kill proves the trade: tally the pair as one
		// forced opportunity and one trade success. The kill tag carries
		// the kill's own distance (as every trade tag does) — never a
		// fabricated distance to the death position.
		for _, ke := range killsByVictim[vicKey{e.Round, e.Attacker}] {
			if ke.Tick < lo || ke.Tick > hi {
				continue
			}
			m := ke.Attacker
			if m == e.Victim || !humans[m] || rs[m] != vs || credited[m] {
				continue
			}
			credited[m] = true // one tally per (death, teammate) pair
			bump(m, func(c *store.TradeCounts) { c.Opps++; c.Forced++ })
			trades = append(trades, KillTag{
				Tick:     ke.Tick,
				Round:    ke.Round,
				Kind:     KindTrade,
				ASteam:   m,
				AName:    names[m],
				BSteam:   e.Attacker,
				BName:    names[e.Attacker],
				Distance: ke.Distance,
				WonBy:    rs[m],
			})
		}
		// The death is answered when this pass wrote at least one trade row
		// for it; it is tallied once per death, whatever the answer count.
		dk := DeathKey{e.Round, e.Victim}
		if len(trades) > tradesBefore && !answered[dk] {
			answered[dk] = true
			bump(e.Victim, func(c *store.TradeCounts) { c.Traded++ })
		}
	}
	return counts, trades, answered
}

// firstKillIn returns the first kill of the list whose tick lies in [lo, hi].
func firstKillIn(kills []models.Event, lo, hi int) (models.Event, bool) {
	for _, k := range kills {
		if k.Tick >= lo && k.Tick <= hi {
			return k, true
		}
	}
	return models.Event{}, false
}

// dist3 is the Euclidean distance between two world positions.
func dist3(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}
