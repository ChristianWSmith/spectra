package analytics

import (
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// aliveRuleVersion is the version of the shared alive rule (this file's
// aliveRule, newAliveRule and alive). Clutches and AliveCounts both read it,
// so both declare it as an input (InAliveRule, aliveRuleCanonical): a change
// to the rule's code bumps this constant and moves both fingerprints, which
// neither derivation's own Version or other inputs would do.
const aliveRuleVersion = 1

// aliveRuleCanonical is the fingerprint form of the shared alive rule.
func aliveRuleCanonical() string {
	return fmt.Sprintf("alive_rule version=%d", aliveRuleVersion)
}

// aliveDeath is one counting death: the kill event's seq, tick and victim.
type aliveDeath struct {
	seq    int
	tick   int
	victim string
}

// aliveRule is THE alive-count rule, read by Clutches (the clutch start, win
// and kill ticks) and by AliveCounts (the round_alive_counts rows the XvY
// metrics read). Its inputs are the counting deaths (the KillCredit rows whose
// events are kills), the player_disconnect events, the round sides and the
// rounds (see Clutches' doc for the rule in words).
type aliveRule struct {
	roundInfo   map[int]models.RoundInfo
	sides       map[int]map[string]string
	disconnects map[string][]int
	deathsBy    map[int][]aliveDeath
	killsBy     map[int][]models.Event
}

// newAliveRule gathers the rule's inputs for one match: the counting deaths and
// the counting kills of the credits (by round), and the disconnect ticks of
// every player.
func newAliveRule(events []models.Event, credits []models.KillCredit, sides map[int]map[string]string,
	rounds []models.RoundInfo) *aliveRule {
	evBySeq := make(map[int]models.Event, len(events))
	for _, e := range events {
		evBySeq[e.Seq] = e
	}
	a := &aliveRule{
		roundInfo:   make(map[int]models.RoundInfo, len(rounds)),
		sides:       sides,
		disconnects: map[string][]int{},
		deathsBy:    map[int][]aliveDeath{},
		killsBy:     map[int][]models.Event{},
	}
	for _, r := range rounds {
		a.roundInfo[r.Number] = r
	}
	for _, e := range events {
		if e.Kind == models.EventDisconnect && e.Attacker != "" {
			a.disconnects[e.Attacker] = append(a.disconnects[e.Attacker], e.Tick)
		}
	}
	for _, c := range credits {
		e, ok := evBySeq[c.Seq]
		if !ok || e.Kind != models.EventKill {
			continue
		}
		if c.CountsAsDeath {
			a.deathsBy[e.Round] = append(a.deathsBy[e.Round], aliveDeath{seq: e.Seq, tick: e.Tick, victim: e.Victim})
		}
		if c.CountsAsKill {
			a.killsBy[e.Round] = append(a.killsBy[e.Round], e)
		}
	}
	return a
}

// alive returns the roster members of one side alive at tick t of round r: a
// roster member (the round's sides) is alive when no counting death of theirs is
// at or before t and no player_disconnect of theirs falls in [round start, t]
// (a round with no rounds row has no disconnect window). Sorted by SteamID.
func (a *aliveRule) alive(r, t int, side string) []string {
	var out []string
	ri, hasRound := a.roundInfo[r]
	for sid, s := range a.sides[r] {
		if s != side {
			continue
		}
		dead := false
		for _, d := range a.deathsBy[r] {
			if d.victim == sid && d.tick <= t {
				dead = true
				break
			}
		}
		if dead {
			continue
		}
		if hasRound && disconnectedBetween(a.disconnects[sid], ri.StartTick, t) {
			continue
		}
		out = append(out, sid)
	}
	sort.Strings(out)
	return out
}

// AliveCounts derives the round_alive_counts rows: the alive count of each side
// at each counting kill tick, the substrate the XvY metrics read. One row per
// (round, kill tick, side) for every round that has a counting death: both sides
// at every such tick (a side with nobody alive reads 0). seq is the lowest
// counting death seq at the tick. The rule is aliveRule's, shared with Clutches.
func AliveCounts(events []models.Event, credits []models.KillCredit, sides map[int]map[string]string,
	rounds []models.RoundInfo) []models.AliveCount {
	rule := newAliveRule(events, credits, sides, rounds)
	var out []models.AliveCount
	for _, r := range sortedRounds(rule.deathsBy) {
		seqAt := map[int]int{}
		for _, d := range rule.deathsBy[r] {
			if s, ok := seqAt[d.tick]; !ok || d.seq < s {
				seqAt[d.tick] = d.seq
			}
		}
		ticks := sortedRounds(seqAt)
		for _, t := range ticks {
			for _, side := range []string{"ct", "t"} {
				out = append(out, models.AliveCount{Round: r, Tick: t, Seq: seqAt[t], Side: side,
					Alive: len(rule.alive(r, t, side))})
			}
		}
	}
	return out
}
