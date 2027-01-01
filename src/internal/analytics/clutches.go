package analytics

import (
	"sort"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Clutches derives the clutches rows: one row per 1vN clutch situation of a
// match, the rule the clutch metrics, ClutchRows, the profile clutch list and
// the match report all read (through the stored table, never at read time).
//
// The inputs are the match's KillCredit rows (credits, the kill / death
// counting), its live events (events: the kill events the credits key, the
// player_disconnect and bomb rows), the round sides (sides: round_player_sides)
// and the rounds (rounds: start / end tick, winner, equipment).
//
// The rule, per counted round:
//   - Alive: a side's roster member (sides) is alive at a kill tick T when no
//     counting death of theirs is at or before T, and no player_disconnect of
//     theirs falls in [round start, T] (any round, as the stored events hold
//     them). A round with no rounds row has no disconnect window.
//   - Start: a kill tick where one side has exactly one alive (the clutcher,
//     solo) and the other side has n >= 1. The clutch belongs to (round, solo,
//     side) and starts at the first such tick; size is the other side's n then.
//   - Won: the clutch's first later kill tick where the other side has 0 alive.
//   - Lost: the clutcher's first counting death in the round, when it is at or
//     before the win tick (or there is no win tick).
//   - How: 'lost' (the death), else 'won' (the win tick), else 'round' (the
//     round's end tick). won is 1 for 'won', 0 for 'lost', else the round
//     winner equals the clutcher's side.
//   - Equip: the clutcher's side's round equipment value.
//   - BombState: from the round's bomb events at or before the start tick (the
//     last of each kind): planted (planted, not yet exploded or defused),
//     exploded or defused (the bomb's outcome by the start tick), dropped
//     (dropped after the last pickup), carried otherwise. A row with no bomb
//     plant before its start has no outcome, so it is never exploded or defused.
//   - KillTicks: the clutcher's counting kills after the start, up to the end
//     tick (the end tick itself only when the clutch was not lost), as a JSON
//     array text, or 'null' when there are none. A 'round' clutch has no
//     resolution tick, so its kills run to the round's real end: the tick
//     before the next round's start, or the match's last tick (the round's
//     end tick is only the point, and the round goes on past it).
func Clutches(events []models.Event, credits []models.KillCredit, sides map[int]map[string]string,
	rounds []models.RoundInfo, players []models.PlayerRef) []models.ClutchRecord {
	roundInfo := make(map[int]models.RoundInfo, len(rounds))
	for _, r := range rounds {
		roundInfo[r.Number] = r
	}
	names := make(map[string]string, len(players))
	for _, p := range players {
		if _, ok := names[p.SteamID]; !ok {
			names[p.SteamID] = p.Name
		}
	}
	bombs := map[int][]models.Event{}
	for _, e := range events {
		if isBombClutchKind(e.Kind) {
			bombs[e.Round] = append(bombs[e.Round], e)
		}
	}
	// The alive rule (alive.go) is the one copy: the counting deaths, the
	// disconnect windows and the roster alive at a kill tick.
	rule := newAliveRule(events, credits, sides, rounds)
	deathsBy, alive, killsBy := rule.deathsBy, rule.alive, rule.killsBy

	type start struct {
		round, tick, size int
		solo, side        string
	}
	matchEnd := 0
	for _, e := range events {
		matchEnd = max(matchEnd, e.Tick)
	}
	var out []models.ClutchRecord
	for _, r := range sortedRounds(deathsBy) {
		ri, hasRound := roundInfo[r]
		if !hasRound {
			continue
		}
		// The kill ticks of the round, ascending and distinct, with the alive
		// rosters at each (both sides, the same as the cnt substrate).
		tickSet := map[int]bool{}
		for _, d := range deathsBy[r] {
			tickSet[d.tick] = true
		}
		ticks := sortedInts(tickSet)
		aliveAt := make(map[int]map[string][]string, len(ticks))
		for _, t := range ticks {
			aliveAt[t] = map[string][]string{"ct": alive(r, t, "ct"), "t": alive(r, t, "t")}
		}
		// The first 1vN tick of each (solo, side) group.
		var starts []start
		seen := map[string]bool{}
		for _, t := range ticks {
			for _, side := range []string{"ct", "t"} {
				other := otherSide(side)
				own, opp := aliveAt[t][side], aliveAt[t][other]
				if len(own) != 1 || len(opp) < 1 {
					continue
				}
				key := own[0] + "|" + side
				if seen[key] {
					continue
				}
				seen[key] = true
				starts = append(starts, start{round: r, tick: t, size: len(opp), solo: own[0], side: side})
			}
		}
		for _, s := range starts {
			// The clutcher's first counting death in the round.
			deathTick, hasDeath := 0, false
			for _, d := range deathsBy[r] {
				if d.victim == s.solo && (!hasDeath || d.tick < deathTick) {
					deathTick, hasDeath = d.tick, true
				}
			}
			// The first later kill tick with the other side wiped.
			winTick, hasWin := 0, false
			for _, t := range ticks {
				if t > s.tick && len(aliveAt[t][otherSide(s.side)]) == 0 {
					winTick, hasWin = t, true
					break
				}
			}
			rec := models.ClutchRecord{Round: r, SteamID: s.solo, Name: names[s.solo], Side: s.side,
				Size: s.size, StartTick: s.tick, Equip: ri.EquipT}
			if s.side == "ct" {
				rec.Equip = ri.EquipCT
			}
			switch {
			case hasDeath && (!hasWin || deathTick <= winTick):
				rec.How, rec.EndTick = "lost", deathTick
			case hasWin:
				rec.How, rec.EndTick = "won", winTick
			default:
				rec.How, rec.EndTick = "round", ri.EndTick
			}
			switch rec.How {
			case "won":
				rec.Won = true
			case "lost":
				rec.Won = false
			default:
				rec.Won = ri.Winner == s.side
			}
			rec.BombState = bombStateAt(bombs[r], s.tick)
			killEnd := rec.EndTick
			if rec.How == "round" {
				killEnd = roundStopTick(rounds, ri, matchEnd)
			}
			rec.KillTicks = killTicksText(killsBy[r], s.solo, s.tick, killEnd, rec.How)
			out = append(out, rec)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		return out[i].StartTick < out[j].StartTick
	})
	return out
}

// roundStopTick is the last tick a round owns: the tick before the next
// round's start, or the match's last tick (or the round's end tick, when that
// is later) for the last round.
func roundStopTick(rounds []models.RoundInfo, ri models.RoundInfo, matchEnd int) int {
	next := 0
	for _, r := range rounds {
		if r.StartTick > ri.StartTick && (next == 0 || r.StartTick < next) {
			next = r.StartTick
		}
	}
	if next > 0 {
		return next - 1
	}
	return max(ri.EndTick, matchEnd)
}

// isBombClutchKind is the bomb event kinds the bomb state reads.
func isBombClutchKind(kind string) bool {
	switch kind {
	case models.EventBombPlant, models.EventBombExplode, models.EventBombDefuse,
		models.EventBombDrop, models.EventBombPickup:
		return true
	}
	return false
}

// bombStateAt is the clutch's bomb state at its start tick (see Clutches).
func bombStateAt(evs []models.Event, start int) string {
	p, en, dr, pu := -1, -1, -1, -1
	endKind := ""
	last := func(cur *int, t int) {
		if t > *cur {
			*cur = t
		}
	}
	for _, e := range evs {
		if e.Tick > start {
			continue
		}
		switch e.Kind {
		case models.EventBombPlant:
			last(&p, e.Tick)
		case models.EventBombExplode, models.EventBombDefuse:
			if e.Tick >= en {
				endKind = e.Kind
			}
			last(&en, e.Tick)
		case models.EventBombDrop:
			last(&dr, e.Tick)
		case models.EventBombPickup:
			last(&pu, e.Tick)
		}
	}
	switch {
	case p >= 0 && en < 0:
		return "planted"
	case p >= 0 && endKind == models.EventBombExplode:
		return "exploded"
	case p >= 0:
		return "defused"
	case dr >= 0 && dr > pu:
		return "dropped"
	}
	return "carried"
}

// killTicksText is the clutcher's counting kills in (start, end], as the JSON
// array text the clutches row stores ('null' for none).
func killTicksText(kills []models.Event, solo string, start, end int, how string) string {
	var ticks []int
	for _, k := range kills {
		if k.Attacker != solo || k.Tick <= start {
			continue
		}
		if k.Tick < end || (how != "lost" && k.Tick <= end) {
			ticks = append(ticks, k.Tick)
		}
	}
	if len(ticks) == 0 {
		return "null"
	}
	sort.Ints(ticks)
	parts := make([]string, len(ticks))
	for i, t := range ticks {
		parts[i] = strconv.Itoa(t)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// disconnectedBetween reports whether one of the player's disconnect ticks falls
// in [from, to].
func disconnectedBetween(ticks []int, from, to int) bool {
	for _, t := range ticks {
		if t >= from && t <= to {
			return true
		}
	}
	return false
}

// otherSide is the opposing side key of ct / t.
func otherSide(side string) string {
	if side == "ct" {
		return "t"
	}
	return "ct"
}

func sortedRounds[V any](m map[int]V) []int {
	out := make([]int, 0, len(m))
	for r := range m {
		out = append(out, r)
	}
	sort.Ints(out)
	return out
}

func sortedInts(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Ints(out)
	return out
}
