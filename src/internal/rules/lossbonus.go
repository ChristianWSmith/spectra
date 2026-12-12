package rules

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// ApplyLossBonuses stamps round_economy.loss_count / loss_bonus on every
// economy row, ONCE, at ingest. The CS2 loss-count rules (CS2.md "Loss
// bonus"; constants in thresholds):
//
//   - a per-TEAM loss count: +1 after a loss, -1 after a win (floor 0, cap
//     LossBonusMax — mp_consecutive_loss_aversion = 1, a win steps down);
//   - every half starts both teams at LossBonusStart (mp_starting_losses);
//   - a lost round pays LossBonusBase + LossBonusStep × count.
//
// The stored loss_count is the side's team count BEFORE the round (the
// level a loss this round would be paid at); loss_bonus is that level's
// bonus. Sides are not teams: they swap at every side switch, so the walk
// tracks two teams (A opens CT, B opens T) and maps sides per round. A
// switch is detected from the per-round exact sides (a player seen on the
// other side proves it; a round missing samples on either side of the
// boundary reports no switch).
//
// Rounds are the counted rounds in chronological order (out.Rounds). An
// economy row whose round has no entry in rounds keeps nil loss fields
// (stored NULL — never 0): every counted round has a round row, so this
// does not happen for a real ingest.
func ApplyLossBonuses(econ []models.RoundEconomy, rounds []models.Round, sides []models.RoundPlayerSide) {
	exact := make(map[int]map[string]string)
	for _, s := range sides {
		if exact[s.Round] == nil {
			exact[s.Round] = make(map[string]string)
		}
		exact[s.Round][s.SteamID] = s.Side
	}
	type sideLoss struct{ count, bonus int }
	pre := make(map[int]map[string]sideLoss, len(rounds))
	bonus := func(count int) int {
		if count > thresholds.LossBonusMax {
			count = thresholds.LossBonusMax
		}
		return thresholds.LossBonusBase + thresholds.LossBonusStep*count
	}
	stepDown := func(c int) int {
		if c > 0 {
			return c - 1
		}
		return 0
	}
	stepUp := func(c int) int {
		if c < thresholds.LossBonusMax {
			return c + 1
		}
		return thresholds.LossBonusMax
	}
	counts := [2]int{thresholds.LossBonusStart, thresholds.LossBonusStart} // team A, team B
	flip := false                                                          // sides swapped vs the first half
	for i, r := range rounds {
		if i > 0 && roundSidesFlipped(exact, rounds[i-1].Number, r.Number) {
			flip = !flip
			counts = [2]int{thresholds.LossBonusStart, thresholds.LossBonusStart}
		}
		// A opens CT: before the first switch CT names A, afterwards B.
		ctTeam, tTeam := 0, 1
		if flip {
			ctTeam, tTeam = 1, 0
		}
		pre[r.Number] = map[string]sideLoss{
			"ct": {count: counts[ctTeam], bonus: bonus(counts[ctTeam])},
			"t":  {count: counts[tTeam], bonus: bonus(counts[tTeam])},
		}
		switch r.Winner {
		case "ct":
			counts[ctTeam] = stepDown(counts[ctTeam])
			counts[tTeam] = stepUp(counts[tTeam])
		case "t":
			counts[tTeam] = stepDown(counts[tTeam])
			counts[ctTeam] = stepUp(counts[ctTeam])
		}
	}
	for i := range econ {
		if sl, ok := pre[econ[i].Round][econ[i].Side]; ok {
			count, bonus := sl.count, sl.bonus
			econ[i].LossCount = &count
			econ[i].LossBonus = &bonus
		}
	}
}

// roundSidesFlipped reports whether a player observed on both rounds sits on
// different sides, i.e. the side↔team mapping changed between them.
func roundSidesFlipped(exact map[int]map[string]string, prev, cur int) bool {
	p, c := exact[prev], exact[cur]
	if len(p) == 0 || len(c) == 0 {
		return false
	}
	for sid, ps := range p {
		if cs, ok := c[sid]; ok && ps != "" && cs != "" && ps != cs {
			return true
		}
	}
	return false
}
