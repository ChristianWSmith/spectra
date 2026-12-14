package analytics

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Kill tag kinds produced by v1. The opening kind is the round's first kill
// (the entry attribution the scoreboard reads through EntryStreaks). A
// position-based "committed onto site" entry rule needs map packs the pure
// pass does not own, so it stays out (documented re-scope).
const (
	KindOpening  = "opening"
	KindTrade    = "trade"
	KindTraded   = "traded"
	KindUntraded = "untraded"
)

// Kill tags detects per-round kill tag events:
//
//	opening   the round's first kill (a = killer, b = victim; suicides
//	          excluded)
//	traded    a death ANSWERED: a teammate of the victim killed the
//	          victim's killer within cfg.TradeWindowS after the death
//	          (a = killer, b = victim). The natural pair of untraded,
//	          sharing its vocabulary with player_round_stats.traded /
//	          KAST "T".
//	untraded  a death NOT answered: no teammate of the victim killed the
//	          victim's killer within cfg.TradeWindowS after the death
//	          (a = killer, b = victim)
//
// COVERAGE INVARIANT: every counted kill with known sides appears in at
// least one row — exactly one victim-side row (traded OR untraded) per
// kill, plus optional opening/trade killer-side rows. A kill that WAS
// answered is never dropped from the feed (it used to be: the victim
// side emitted only `untraded`, so an answered non-opening non-trade
// kill produced no row at all).
// The trade kind is NOT computed here. A trade row is produced by
// tradeOppCounts (tradeopps.go), the ONE definition of a trade kill: a death
// is traded when a living human teammate of the victim, within
// cfg.TradeOppDistance, killed the killer within cfg.TradeWindowS. Each
// credited opportunity yields one trade row on the teammate's kill, written
// to trade_kill_tags (NOT here: kill_tags keeps only the rows KillTags
// detects). The trade rows are read back beside these through GetKillTags.
// One kill can yield multiple rows (kinds are independent detections: the
// first kill can also be untraded or traded per victim). Kills of a discarded round
// never reach this pass (the extractor does not store knife/warmup round
// rows); kills with an unknown-side killer or victim are skipped (team
// attribution uses the per-round sides — sides carries the extractor's
// exact samples; a round without them yields no kill tag rows).
func KillTags(events []models.Event, rounds []RoundInfo, cfg Config, players []PlayerRef, sides map[int]map[string]string) []KillTag {
	real := CountedRounds(rounds)
	if len(real) == 0 {
		return nil
	}
	realSet := map[int]bool{}
	for _, r := range real {
		realSet[r.Number] = true
	}
	byRound := map[int][]models.Event{}
	for _, e := range sortedEvents(events) {
		if realSet[e.Round] {
			byRound[e.Round] = append(byRound[e.Round], e)
		}
	}
	names := nameOf(players)
	window := cfg.ticks(cfg.TradeWindowS)

	var out []KillTag
	emit := func(e models.Event, kind, aSteam, bSteam, wonBy string) {
		out = append(out, KillTag{
			Tick:     e.Tick,
			Round:    e.Round,
			Kind:     kind,
			ASteam:   aSteam,
			AName:    names[aSteam],
			BSteam:   bSteam,
			BName:    names[bSteam],
			Distance: e.Distance,
			WonBy:    wonBy,
		})
	}

	for _, r := range real {
		teamR := resolveRoundSides(sides, r.Number)
		roundEvents := byRound[r.Number]
		firstKillDone := false
		for _, e := range roundEvents {
			// Suicides (attacker == victim) are not kill tags.
			if e.Kind != models.EventKill || e.Victim == "" || e.Attacker == "" || e.Attacker == e.Victim {
				continue
			}
			kt, vt := teamR[e.Attacker], teamR[e.Victim]
			if kt == "" || vt == "" {
				continue
			}
			// answered: a teammate of the victim killed the killer inside the
			// window (the traded row of this kill; the untraded row otherwise).
			answered := false
			for _, later := range roundEvents {
				if later.Kind != models.EventKill || later.Tick <= e.Tick || later.Tick-e.Tick > window {
					continue
				}
				if later.Victim == e.Attacker && teamR[later.Attacker] == vt {
					answered = true
					break
				}
			}
			if !firstKillDone {
				firstKillDone = true
				// The opening row carries whether its kill was answered and
				// the kill's weapon (kill_tags.traded / weapon): the opening
				// metrics read them, not the events.
				emit(e, KindOpening, e.Attacker, e.Victim, kt)
				out[len(out)-1].Traded = answered
				out[len(out)-1].Weapon = e.Weapon
			}
			// Victim-side row: every kill with known sides gets exactly
			// one — traded (a teammate of the victim answered inside
			// the window) or untraded (nobody did). Without the
			// positive branch an answered kill emitted nothing at all.
			if answered {
				emit(e, KindTraded, e.Attacker, e.Victim, kt)
			} else {
				emit(e, KindUntraded, e.Attacker, e.Victim, kt)
			}
		}
	}
	sortKillTags(out)
	return out
}

// sortKillTags orders kill tags by round, tick and kind (stable).
func sortKillTags(out []KillTag) {
	kindOrder := map[string]int{KindOpening: 0, KindTrade: 1, KindTraded: 2, KindUntraded: 3}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		if out[i].Tick != out[j].Tick {
			return out[i].Tick < out[j].Tick
		}
		return kindOrder[out[i].Kind] < kindOrder[out[j].Kind]
	})
}
