package analytics

import (
	"github.com/ChristianWSmith/spectra/internal/models"
)

// PlayerRounds derives per-player-per-round stats incl. the KAST
// decomposition from a match's typed events:
//
//	K        kill credited to the player (kill event attacker; suicides
//	         and teamkills excluded — no self-kill is ever kill credit,
//	         unknown sides included: e.Attacker != e.Victim is
//	         unconditional, ruling 2026-11-17)
//	A        plain assist on a counting kill (killCreditOf: never on a
//	         world, self or team kill; flash assists excluded — the
//	         external-scoreboard convention)
//	S        survived — no death event for them in the round (a leaver's
//	         disconnect self-kill is a death)
//	T        traded — their death has a credited trade (the ONE trade
//	         predicate, TradeOpps' answered set: a living human teammate
//	         killed the killer within cfg.TradeWindowS; enemy deaths only,
//	         a teamkill death is never traded)
//	kast     K || A || T || S
//
// A disconnect-time World self-kill (killer == victim, weapon World, the
// victim's player_disconnect on the same tick) is a REAL DEATH for the
// leaver (ruling 2026-11-28): a death, never a suicide, no kill credit.
// A leaver has rows only for the rounds they were in (see the emission loop).
//
// MoneyStart/Equip/Spent come from the extractor's round-end money
// samples (money — round → steamID → row, store.GetRoundPlayerMoney):
// MoneyStart is m_iStartAccount, the game's own snapshot of the account
// at round start before any buys (it carries the pistol/OT money
// resets); Equip is m_unRoundStartEquipmentValue, the equipment value
// carried into the round before freeze-time buys (free spawn pistol
// included); Spent is m_iCashSpentThisRound, the game's per-round spend
// counter read at RoundEnd once mp_buytime has closed. A player-round
// without a sample (player disconnected before round end, or the demo
// carried no start-account prop) keeps the table's absence-as-zero
// default — the same convention as kills/dmg for rounds not played,
// never a derived guess. The three props and the RoundEnd sample point
// are characterized by extract.TestDiagRoundMoneyProps; sources in
// CS2.md "Per-round money props".
// Rows are emitted for every HUMAN player × every counted round, except a
// leaver (ruling 2026-11-28: partial attendance is full attendance) who has
// no row for a round that starts after their disconnect and carries no
// freeze-end sample (round ASC, players sorted by SteamID for stable
// output) — bots are dropped entirely (ruling 2026-11-17: a bot's
// roster×round row existed in rounds it never played; every consumer of
// player_round_stats is per-player-addressed and no surface can address
// a bot, so presence-scoped bot rows would only ever be read by tests —
// see the emission loop). sides carries the extractor's exact per-round
// freeze-end side samples; a round without them leaves every side unknown —
// kills/assists stay permissive (an unknown side never matches) and no
// trade is claimed.
// KillTierCap is the highest multi-kill tier: a round of five or more counted
// kills is the 5K tier.
const KillTierCap = 5

// KillTierOf is the multi-kill tier of a round's counted kills: 0 below two
// kills, otherwise the kill count capped at KillTierCap. The 2K..5K metrics
// sum the stored tier, so the cap lives here once.
func KillTierOf(kills int) int {
	if kills < 2 {
		return 0
	}
	return min(kills, KillTierCap)
}

func PlayerRounds(events []models.Event, rounds []RoundInfo, players []PlayerRef, sides map[int]map[string]string, money map[int]map[string]models.RoundPlayerMoney, answered map[DeathKey]bool) []PlayerRound {
	real := CountedRounds(rounds)
	if len(real) == 0 {
		return nil
	}
	byRound := map[int][]models.Event{}
	for _, e := range sortedEvents(events) {
		byRound[e.Round] = append(byRound[e.Round], e)
	}
	// Leavers (ruling 2026-11-28): each player's last player_disconnect
	// tick. Only a leaver is gated by presence; everyone else keeps a row
	// for every counted round.
	leftAt := map[string]int{}
	for _, e := range events {
		if e.Kind == models.EventDisconnect && e.Attacker != "" {
			if t, ok := leftAt[e.Attacker]; !ok || e.Tick > t {
				leftAt[e.Attacker] = e.Tick
			}
		}
	}
	leavers := leaverDisconnectKeys(events)
	sorted := sortedPlayerRefs(players)

	out := make([]PlayerRound, 0, len(real)*len(sorted))
	for _, r := range real {
		teamR := resolveRoundSides(sides, r.Number)
		roundEvents := byRound[r.Number]
		var kills, assists, deaths = map[string]int{}, map[string]int{}, map[string]int{}
		for _, e := range roundEvents {
			switch e.Kind {
			case models.EventKill:
				// The kill credit is killCreditOf (killcredit.go), the one
				// rule kill_credit stores: enemy kills only (suicides and
				// teamkills excluded, an unknown side permissive), a plain
				// assist only on a counting kill (flash assists excluded —
				// the external-scoreboard convention), and a death for any
				// kill with a victim.
				c := killCreditOf(e, teamR, leavers)
				if c.CountsAsKill {
					kills[e.Attacker]++
				}
				if c.AssistKind == models.AssistPlain {
					assists[e.Assister]++
				}
				if c.CountsAsDeath {
					deaths[e.Victim]++
				}
			case models.EventDamage:
				// Enemy damage only (owner ruling 2026-11-17): both
				// sides known AND equal → same-side → skip; an
				// unknown side counts (the permissive rule — the
				// same predicate as the events.same_side stamp,
				// player_stats.total_damage and the replay
				// playhead's fold in lib/replay/livestats.js).
			}
		}
		for _, p := range sorted {
			// (d) ruling 2026-11-17: bots carry NO per-round rows. The
			// roster×rounds matrix is a HUMAN stats surface: every
			// consumer of player_round_stats is per-player-addressed
			// (the store's profile/ADR/KAST reads, the per-player metric
			// seeds, report.go's per-player round table) and no picker
			// can address a bot (frontend listedPlayers filters them), so
			// a bot's rows were read by nothing while claiming
			// survived/kast for rounds the bot never existed. Bots keep
			// their player_stats row (their real participation).
			if p.SteamID == "" || p.IsBot {
				continue
			}
			// Presence (ruling 2026-11-28): a LEAVER (a player_disconnect
			// row) has no row for a round that starts after they
			// disconnected and has no freeze-end sample (round_player_sides).
			// A round starting at or before the disconnect is one they were
			// in; a non-leaver is never gated, so a missing sample keeps the
			// row.
			if t, left := leftAt[p.SteamID]; left && r.StartTick > t && teamR[p.SteamID] == "" {
				continue
			}
			k := kills[p.SteamID] > 0
			a := assists[p.SteamID] > 0
			s := deaths[p.SteamID] == 0
			t := answered[DeathKey{r.Number, p.SteamID}]
			// The round-end money sample for this player-round (absent
			// → the zero value, i.e. the columns' absence-as-zero
			// default — see the function doc).
			rm := money[r.Number][p.SteamID]
			// The row's side stamp: the SAME freeze-end sample the side
			// splits join on (resolveRoundSides — exact, never a final-
			// side guess).
			side := teamR[p.SteamID]
			out = append(out, PlayerRound{
				Round:      r.Number,
				SteamID:    p.SteamID,
				Name:       p.Name,
				Traded:     t,
				KAST:       k || a || t || s,
				MoneyStart: rm.MoneyStart,
				Equip:      rm.Equip,
				Spent:      rm.Spent,
				Side:       side,
				KillTier:   KillTierOf(kills[p.SteamID]),
			})
		}
	}
	return out
}
