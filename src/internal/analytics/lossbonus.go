package analytics

import (
	"slices"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// LossBonusRules are the loss bonus numbers one LossBonus walk runs under: Base is the bonus
// at loss count 0 (cash_team_loser_bonus), Step the amount added per loss in the count
// (cash_team_loser_bonus_consecutive_rounds), Start the count both teams begin each half at
// (the match's mp_starting_losses). Base and Step are extracted from the game files; Start is
// the match's own.
type LossBonusRules struct {
	Base, Step, Start int
}

// LossBonusRulesFor is the one constructor of LossBonusRules: Base and Step from the extracted
// game settings, Start from the match's mp_starting_losses (nil = unknown). It returns false
// when any of the three is unknown, and the walk then stores no rows, never a guess.
func LossBonusRulesFor(settings map[string]int, startingLosses *int) (LossBonusRules, bool) {
	base, okBase := settings[models.GameSettingLossBonus]
	step, okStep := settings[models.GameSettingLossBonusStep]
	if !okBase || !okStep || startingLosses == nil {
		return LossBonusRules{}, false
	}
	return LossBonusRules{Base: base, Step: step, Start: *startingLosses}, true
}

// lossBonusFor is the LossBonus derivation's entry under a Config and the match's starting
// count: the walk runs under the extracted amounts (cfg.GameSettings) and the match's
// mp_starting_losses. Any unknown value stores no rows.
func lossBonusFor(cfg Config, startingLosses *int, eco []models.RoundEconomyView, rounds []models.RoundInfo, exact map[int]map[string]string) []models.RoundLossBonus {
	rules, ok := LossBonusRulesFor(cfg.GameSettings, startingLosses)
	if !ok {
		return nil
	}
	return LossBonus(eco, rounds, exact, rules)
}

// freePistolsFor is the FreePistols derivation's entry under a Config: the sidearms are
// valued at cfg.FreePistolPrices.
func freePistolsFor(cfg Config, gear []models.FreezeGearItem, exact map[int]map[string]string) []models.RoundFreePistols {
	return FreePistols(gear, exact, cfg.FreePistolPrices)
}

// LossBonus derives round_loss_bonus: for every economy row (round, side)
// whose round is a counted round, the side's CS2 loss-bonus level — the
// team's loss count BEFORE the round and the bonus that count pays on a loss
// (CS2.md "Loss bonus"; the amounts are the extracted rules and the match's starting count, the
// cap is thresholds.LossBonusMax, declared by the LossBonus derivation).
//
// The walk:
//   - a per-TEAM loss count: +1 after a loss, -1 after a win (floor 0, cap
//     LossBonusMax — mp_consecutive_loss_aversion = 1, a win steps down);
//   - every half starts both teams at rules.Start (the match's mp_starting_losses);
//   - a lost round pays rules.Base + rules.Step × count.
//
// Sides are not teams: they swap at every side switch, so the walk tracks
// two teams (A opens CT, B opens T) and maps sides per round. A switch is
// detected from the per-round exact sides (exact[round][steamID] = side: a
// player seen on the other side proves it; a round missing samples on either
// side of the boundary reports no switch). rounds are the counted rounds in
// chronological order. An economy row whose round is not a counted round
// gets NO row: the reader's LEFT JOIN reads NULL, never 0.
func LossBonus(eco []models.RoundEconomyView, rounds []models.RoundInfo, exact map[int]map[string]string, rules LossBonusRules) []models.RoundLossBonus {
	type sideLoss struct{ count, bonus int }
	pre := make(map[int]map[string]sideLoss, len(rounds))
	bonus := func(count int) int {
		if count > thresholds.LossBonusMax {
			count = thresholds.LossBonusMax
		}
		return rules.Base + rules.Step*count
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
	counts := [2]int{rules.Start, rules.Start} // team A, team B
	flip := false                              // sides swapped vs the first half
	for i, r := range rounds {
		if i > 0 && roundSidesFlipped(exact, rounds[i-1].Number, r.Number) {
			flip = !flip
			counts = [2]int{rules.Start, rules.Start}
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
	var out []models.RoundLossBonus
	for _, e := range eco {
		if sl, ok := pre[e.Round][e.Side]; ok {
			out = append(out, models.RoundLossBonus{Round: e.Round, Side: e.Side, LossCount: sl.count, LossBonus: sl.bonus})
		}
	}
	return out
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

// FreePistols derives round_free_pistols: per (round, side) the value of the
// free spawn-issued default pistols held at freeze-time end (CS2.md "Free
// spawn-issued default pistol"). A held default sidearm (models.FreeSpawnPistolItems)
// counts at its extracted price (prices, models.FreeSpawnPistolPrices) each unless
// its recorded original owner is known and was NOT on the holder's side that round: a
// pistol originally owned by an enemy (picked up from a kill) is not this side's free
// gear, while one whose owner played on the holder's side (a teammate's dropped
// pistol) still is. An owner absent from the round's roster is not a teammate, so it
// is excluded. An unrecorded owner (empty) counts as free, as does a self-owned one
// (owner == holder); a rebought pistol carries the buyer's own SteamID and so still
// counts (no demo signal separates it). A gear row whose holder has no side in exact
// is dropped. A side with a counted sidearm that has no extracted price gets NO row
// (the reader shows NULL), never a partial sum.
func FreePistols(gear []models.FreezeGearItem, exact map[int]map[string]string, prices map[string]int) []models.RoundFreePistols {
	isDefault := make(map[string]bool, len(models.FreeSpawnPistolItems))
	for _, n := range models.FreeSpawnPistolItems {
		isDefault[n] = true
	}
	type key struct {
		round int
		side  string
	}
	values := map[key]int{}
	unpriced := map[key]bool{}
	for r, bySteam := range exact {
		for _, side := range bySteam {
			if side == "" {
				continue
			}
			values[key{r, side}] += 0 // a side observed this round has a row (0 when no pistol)
		}
	}
	for _, g := range gear {
		if !isDefault[g.Item] {
			continue
		}
		side := exact[g.Round][g.SteamID]
		if side == "" {
			continue
		}
		if g.OriginalOwner != "" && g.OriginalOwner != g.SteamID &&
			exact[g.Round][g.OriginalOwner] != side {
			continue // originally another side's (or absent from the roster): not this side's free gear
		}
		price, ok := prices[g.Item]
		if !ok || price <= 0 { // no price is absence, never $0
			unpriced[key{g.Round, side}] = true
			continue
		}
		values[key{g.Round, side}] += price * g.Qty
	}
	var out []models.RoundFreePistols
	for k, v := range values {
		if unpriced[k] {
			continue // a counted sidearm with no price: the side's value is unknown
		}
		out = append(out, models.RoundFreePistols{Round: k.round, Side: k.side, Value: v})
	}
	slices.SortFunc(out, func(a, b models.RoundFreePistols) int {
		if a.Round != b.Round {
			return a.Round - b.Round
		}
		return strings.Compare(a.Side, b.Side)
	})
	return out
}
