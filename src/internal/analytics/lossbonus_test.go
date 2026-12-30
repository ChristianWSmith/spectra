package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// lossRulesGolden are the rules every golden demo carries: Base and Step from the
// thresholds, mp_starting_losses = 1 (the value the golden demos read).
var lossRulesGolden = LossBonusRules{Base: thresholds.LossBonusBase, Step: thresholds.LossBonusStep, Start: 1}

// oracleLossBonuses is the retired read-path walk (store.applyLossBonuses +
// sideFlips, verbatim in behaviour), kept here ONLY as the equivalence
// oracle: LossBonus must store exactly what the old reconstruction read back
// for every round and side.
func oracleLossBonuses(winners []string, flips []bool) [][2]int {
	const base, step, maxLoss, start = 1400, 500, 4, 1
	bonus := func(count int) int {
		if count > maxLoss {
			count = maxLoss
		}
		return base + step*count
	}
	stepDown := func(c int) int {
		if c > 0 {
			return c - 1
		}
		return 0
	}
	stepUp := func(c int) int {
		if c < maxLoss {
			return c + 1
		}
		return maxLoss
	}
	out := make([][2]int, len(winners))
	counts := [2]int{start, start}
	flip := false
	teamOn := func(side string) int {
		ctIsA := !flip
		if side == "ct" {
			if ctIsA {
				return 0
			}
			return 1
		}
		if ctIsA {
			return 1
		}
		return 0
	}
	for i, w := range winners {
		if i < len(flips) && flips[i] {
			flip = !flip
			counts = [2]int{start, start}
		}
		ct, t := teamOn("ct"), teamOn("t")
		out[i] = [2]int{bonus(counts[ct]), bonus(counts[t])}
		switch w {
		case "ct":
			counts[ct] = stepDown(counts[ct])
			counts[t] = stepUp(counts[t])
		case "t":
			counts[t] = stepDown(counts[t])
			counts[ct] = stepUp(counts[ct])
		}
	}
	return out
}

// exactOf builds LossBonus's exact-sides input from flat round-player rows.
func exactOf(sides []models.RoundPlayerSide) map[int]map[string]string {
	out := map[int]map[string]string{}
	for _, s := range sides {
		if out[s.Round] == nil {
			out[s.Round] = map[string]string{}
		}
		out[s.Round][s.SteamID] = s.Side
	}
	return out
}

// lossBonusAt indexes LossBonus's rows by (round, side).
func lossBonusAt(rows []models.RoundLossBonus) map[[2]any]models.RoundLossBonus {
	out := map[[2]any]models.RoundLossBonus{}
	for _, r := range rows {
		out[[2]any{r.Round, r.Side}] = r
	}
	return out
}

// TestLossBonusMatchesReconstruction drives both walks over a long
// deterministic match with random winners and side switches (a switch is a
// per-player side flip in the exact samples) and requires identical bonuses
// on every round and side.
func TestLossBonusMatchesReconstruction(t *testing.T) {
	const rounds, players = 120, 10
	seed := uint32(2026)
	next := func() uint32 {
		seed = seed*1664525 + 1013904223
		return seed >> 8
	}
	var rs []models.RoundInfo
	var eco []models.RoundEconomyView
	var sides []models.RoundPlayerSide
	var winners []string
	var flips []bool
	flip := false
	for n := 1; n <= rounds; n++ {
		step := n > 1 && next()%11 == 0 // occasional side switch
		if step {
			flip = !flip
		}
		flips = append(flips, step)
		w := "ct"
		if next()%2 == 0 {
			w = "t"
		}
		winners = append(winners, w)
		rs = append(rs, models.RoundInfo{Number: n, Winner: w})
		eco = append(eco, models.RoundEconomyView{Round: n, Side: "ct"}, models.RoundEconomyView{Round: n, Side: "t"})
		for p := 0; p < players; p++ {
			side := "ct"
			if (p < players/2) != flip {
				side = "t"
			}
			sides = append(sides, models.RoundPlayerSide{Round: n, SteamID: string(rune('a' + p)), Side: side})
		}
	}
	// The oracle's flip at index 0 is never set (no boundary before round 1).
	flips[0] = false

	got := lossBonusAt(LossBonus(eco, rs, exactOf(sides), lossRulesGolden))
	want := oracleLossBonuses(winners, flips)
	for i := 0; i < rounds; i++ {
		ct, ok1 := got[[2]any{i + 1, "ct"}]
		tt, ok2 := got[[2]any{i + 1, "t"}]
		if !ok1 || !ok2 {
			t.Fatalf("round %d: loss bonus row missing", i+1)
		}
		if ct.LossBonus != want[i][0] || tt.LossBonus != want[i][1] {
			t.Errorf("round %d: derived CT %d / T %d, reconstruction CT %d / T %d",
				i+1, ct.LossBonus, tt.LossBonus, want[i][0], want[i][1])
		}
		if ct.LossBonus != bonusOf(ct.LossCount) {
			t.Errorf("round %d: CT loss_bonus %d does not follow loss_count %d", i+1, ct.LossBonus, ct.LossCount)
		}
	}
}

// bonusOf is the CS2 formula on a count (the same rule the walk uses).
func bonusOf(count int) int {
	if count > 4 {
		count = 4
	}
	return 1400 + 500*count
}

// TestLossBonusPinsPistolAndHalves pins the two facts that a count reset must
// honour: a half starts at count 1 ($1900 on a pistol loss), and a win steps
// the ladder down one rung.
func TestLossBonusPinsPistolAndHalves(t *testing.T) {
	rs := []models.RoundInfo{{Number: 1, Winner: "ct"}, {Number: 2, Winner: "t"}}
	eco := []models.RoundEconomyView{{Round: 1, Side: "ct"}, {Round: 1, Side: "t"}, {Round: 2, Side: "ct"}, {Round: 2, Side: "t"}}
	sides := []models.RoundPlayerSide{
		{Round: 1, SteamID: "a", Side: "ct"}, {Round: 1, SteamID: "b", Side: "t"},
		{Round: 2, SteamID: "a", Side: "ct"}, {Round: 2, SteamID: "b", Side: "t"},
	}
	got := lossBonusAt(LossBonus(eco, rs, exactOf(sides), lossRulesGolden))
	if got[[2]any{1, "ct"}].LossBonus != 1900 || got[[2]any{1, "t"}].LossBonus != 1900 {
		t.Errorf("pistol round bonuses = %d/%d, want 1900/1900 (half start at count 1)",
			got[[2]any{1, "ct"}].LossBonus, got[[2]any{1, "t"}].LossBonus)
	}
	// After CT won round 1, the T side has lost once: count 2 ⇒ $2400; CT stepped down to 0 ⇒ $1400.
	if got[[2]any{2, "ct"}].LossBonus != 1400 || got[[2]any{2, "t"}].LossBonus != 2400 {
		t.Errorf("round 2 bonuses = CT %d / T %d, want 1400/2400",
			got[[2]any{2, "ct"}].LossBonus, got[[2]any{2, "t"}].LossBonus)
	}
}

// TestLossBonusNoRowForUncountedRound: an economy row whose round is not a
// counted round gets no row (the reader reads NULL, never 0).
func TestLossBonusNoRowForUncountedRound(t *testing.T) {
	rows := LossBonus([]models.RoundEconomyView{{Round: 9, Side: "ct"}}, []models.RoundInfo{{Number: 1, Winner: "ct"}}, nil, lossRulesGolden)
	if len(rows) != 0 {
		t.Errorf("uncounted round produced rows: %+v", rows)
	}
}

// TestFreePistolValue: only the free spawn-issued default sidearms (USP-S,
// P2000, Glock-18) count, at $200 each, and a pistol picked up from another
// player does not. Self-owned, unrecorded and rebought (self-owned) pistols
// count; a pistol on a holder with no side is dropped.
func TestFreePistolValue(t *testing.T) {
	sides := map[int]map[string]string{1: {"1": "ct", "2": "t", "3": "", "4": "ct", "5": "t"}}
	row := func(steam, item, owner string, qty int) models.FreezeGearItem {
		return models.FreezeGearItem{Round: 1, SteamID: steam, Item: item, Qty: qty, OriginalOwner: owner}
	}
	cases := []struct {
		name string
		gear []models.FreezeGearItem
		want map[string]int // side → value
	}{
		{"none", nil, map[string]int{"ct": 0, "t": 0}},
		{"self-owned USP-S counts", []models.FreezeGearItem{row("1", "USP-S", "1", 1)}, map[string]int{"ct": 200, "t": 0}},
		{"unrecorded owner counts", []models.FreezeGearItem{row("1", "USP-S", "", 1)}, map[string]int{"ct": 200, "t": 0}},
		{"owner absent from roster excluded", []models.FreezeGearItem{row("1", "USP-S", "99", 1)}, map[string]int{"ct": 0, "t": 0}},
		{"teammate's pistol still counts", []models.FreezeGearItem{row("1", "USP-S", "4", 1)}, map[string]int{"ct": 200, "t": 0}},
		{"teammate's dropped Glock counts", []models.FreezeGearItem{row("2", "Glock-18", "5", 1)}, map[string]int{"ct": 0, "t": 200}},
		{"enemy's pistol excluded", []models.FreezeGearItem{row("1", "USP-S", "5", 1)}, map[string]int{"ct": 0, "t": 0}},
		{"self-owned Glock counts", []models.FreezeGearItem{row("2", "Glock-18", "2", 1)}, map[string]int{"ct": 0, "t": 200}},
		{"bought pistol never free", []models.FreezeGearItem{row("1", "P250", "", 1)}, map[string]int{"ct": 0, "t": 0}},
		{"no side dropped", []models.FreezeGearItem{row("3", "P2000", "", 1)}, map[string]int{"ct": 0, "t": 0}},
		{"mixed: free + picked up", []models.FreezeGearItem{row("1", "USP-S", "1", 1), row("1", "P2000", "9", 1)}, map[string]int{"ct": 200, "t": 0}},
	}
	for _, c := range cases {
		got := map[string]int{"ct": 0, "t": 0}
		for _, r := range FreePistols(c.gear, sides) {
			got[r.Side] += r.Value
		}
		for side, want := range c.want {
			if got[side] != want {
				t.Errorf("%s: %s value = %d, want %d", c.name, side, got[side], want)
			}
		}
	}
}

// TestLossBonusHonoursMatchStart: the starting loss count is the match's own
// mp_starting_losses, not the golden 1. With Start 0 a side's first-round count
// is 0 and pays Base; with Start 3 it counts 3 and pays Base + 3 × Step. Base and
// Step come from the rules too, so a non-default pair flows through.
func TestLossBonusHonoursMatchStart(t *testing.T) {
	eco := []models.RoundEconomyView{{Round: 1, Side: "ct"}, {Round: 1, Side: "t"}}
	rs := []models.RoundInfo{{Number: 1, Winner: "ct"}}
	for _, tc := range []struct {
		name  string
		rules LossBonusRules
		count int
		bonus int
	}{
		{"start0", LossBonusRules{Base: 1000, Step: 250, Start: 0}, 0, 1000},
		{"start3", LossBonusRules{Base: 1000, Step: 250, Start: 3}, 3, 1750},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := LossBonus(eco, rs, nil, tc.rules)
			if len(rows) != 2 {
				t.Fatalf("rows = %d, want 2", len(rows))
			}
			for _, r := range rows {
				if r.LossCount != tc.count || r.LossBonus != tc.bonus {
					t.Errorf("%s: count %d bonus %d, want count %d bonus %d", r.Side, r.LossCount, r.LossBonus, tc.count, tc.bonus)
				}
			}
		})
	}
}
