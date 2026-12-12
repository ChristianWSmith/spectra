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
//     last of each kind): planted (planted, not exploded or defused), none
//     (planted and then exploded or defused), dropped (dropped after the last
//     pickup), carried otherwise.
//   - KillTicks: the clutcher's counting kills after the start, up to the end
//     tick (the end tick itself only when the clutch was not lost), as a JSON
//     array text, or 'null' when there are none.
func Clutches(events []models.Event, credits []models.KillCredit, sides map[int]map[string]string,
	rounds []models.RoundInfo, players []models.PlayerRef) []models.ClutchRecord {
	evBySeq := make(map[int]models.Event, len(events))
	for _, e := range events {
		evBySeq[e.Seq] = e
	}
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
	disconnects := map[string][]int{}
	bombs := map[int][]models.Event{}
	for _, e := range events {
		switch {
		case e.Kind == models.EventDisconnect && e.Attacker != "":
			disconnects[e.Attacker] = append(disconnects[e.Attacker], e.Tick)
		case isBombClutchKind(e.Kind):
			bombs[e.Round] = append(bombs[e.Round], e)
		}
	}
	// Counting deaths and counting kills of the credits, by round.
	type death struct {
		tick   int
		victim string
	}
	deathsBy := map[int][]death{}
	killsBy := map[int][]models.Event{}
	for _, c := range credits {
		e, ok := evBySeq[c.Seq]
		if !ok || e.Kind != models.EventKill {
			continue
		}
		if c.CountsAsDeath {
			deathsBy[e.Round] = append(deathsBy[e.Round], death{tick: e.Tick, victim: e.Victim})
		}
		if c.CountsAsKill {
			killsBy[e.Round] = append(killsBy[e.Round], e)
		}
	}

	// alive returns the roster members of one side alive at tick t of round r.
	alive := func(r, t int, side string) []string {
		var out []string
		ri, hasRound := roundInfo[r]
		for sid, s := range sides[r] {
			if s != side {
				continue
			}
			dead := false
			for _, d := range deathsBy[r] {
				if d.victim == sid && d.tick <= t {
					dead = true
					break
				}
			}
			if dead {
				continue
			}
			if hasRound && disconnectedBetween(disconnects[sid], ri.StartTick, t) {
				continue
			}
			out = append(out, sid)
		}
		sort.Strings(out)
		return out
	}

	type start struct {
		round, tick, size int
		solo, side        string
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
			rec.KillTicks = killTicksText(killsBy[r], s.solo, s.tick, rec.EndTick, rec.How)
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
	case p >= 0:
		return "none"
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
