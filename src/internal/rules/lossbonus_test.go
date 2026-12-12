package rules

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// oracleLossBonuses is the retired read-path walk (store.applyLossBonuses +
// sideFlips, verbatim in behaviour), kept here ONLY as the equivalence
// oracle: ApplyLossBonuses must store exactly what the old reconstruction
// read back for every round and side.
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

// TestApplyLossBonusesMatchesReconstruction drives both walks over a long
// deterministic match with random winners and side switches (a switch is a
// per-player side flip in the exact samples) and requires identical stored
// bonuses on every round and side.
func TestApplyLossBonusesMatchesReconstruction(t *testing.T) {
	const rounds, players = 120, 10
	seed := uint32(2026)
	next := func() uint32 {
		seed = seed*1664525 + 1013904223
		return seed >> 8
	}
	var rs []models.Round
	var econ []models.RoundEconomy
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
		rs = append(rs, models.Round{Number: n, Winner: w})
		econ = append(econ, models.RoundEconomy{Round: n, Side: "ct"}, models.RoundEconomy{Round: n, Side: "t"})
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

	ApplyLossBonuses(econ, rs, sides)
	want := oracleLossBonuses(winners, flips)
	for i := 0; i < rounds; i++ {
		ct, tt := econ[2*i], econ[2*i+1]
		if ct.LossBonus == nil || tt.LossBonus == nil {
			t.Fatalf("round %d: loss bonus not stamped", i+1)
		}
		if *ct.LossBonus != want[i][0] || *tt.LossBonus != want[i][1] {
			t.Errorf("round %d: stored CT %d / T %d, reconstruction CT %d / T %d",
				i+1, *ct.LossBonus, *tt.LossBonus, want[i][0], want[i][1])
		}
		if ct.LossCount == nil || *ct.LossBonus != bonusOf(*ct.LossCount) {
			t.Errorf("round %d: CT loss_bonus %v does not follow loss_count %v", i+1, ct.LossBonus, ct.LossCount)
		}
	}
}

// bonusOf is the CS2 formula on a stored count (the same rule the walk uses).
func bonusOf(count int) int {
	if count > 4 {
		count = 4
	}
	return 1400 + 500*count
}

// TestApplyLossBonusesPinsPistolAndHalves pins the two facts that a count
// reset must honour: a half starts at count 1 ($1900 on a pistol loss), and
// a win steps the ladder down one rung.
func TestApplyLossBonusesPinsPistolAndHalves(t *testing.T) {
	rs := []models.Round{{Number: 1, Winner: "ct"}, {Number: 2, Winner: "t"}}
	econ := []models.RoundEconomy{{Round: 1, Side: "ct"}, {Round: 1, Side: "t"}, {Round: 2, Side: "ct"}, {Round: 2, Side: "t"}}
	sides := []models.RoundPlayerSide{
		{Round: 1, SteamID: "a", Side: "ct"}, {Round: 1, SteamID: "b", Side: "t"},
		{Round: 2, SteamID: "a", Side: "ct"}, {Round: 2, SteamID: "b", Side: "t"},
	}
	ApplyLossBonuses(econ, rs, sides)
	if *econ[0].LossBonus != 1900 || *econ[1].LossBonus != 1900 {
		t.Errorf("pistol round bonuses = %d/%d, want 1900/1900 (half start at count 1)", *econ[0].LossBonus, *econ[1].LossBonus)
	}
	// After CT won round 1, the T side has lost once: count 2 ⇒ $2400; CT stepped down to 0 ⇒ $1400.
	if *econ[2].LossBonus != 1400 || *econ[3].LossBonus != 2400 {
		t.Errorf("round 2 bonuses = CT %d / T %d, want 1400/2400", *econ[2].LossBonus, *econ[3].LossBonus)
	}
}

// TestApplyLossBonusesLeavesUnknownNil: an economy row whose round is not in
// the counted rounds keeps a NULL loss bonus (never 0).
func TestApplyLossBonusesLeavesUnknownNil(t *testing.T) {
	econ := []models.RoundEconomy{{Round: 9, Side: "ct"}}
	ApplyLossBonuses(econ, []models.Round{{Number: 1, Winner: "ct"}}, nil)
	if econ[0].LossBonus != nil || econ[0].LossCount != nil {
		t.Errorf("unknown round stamped: count %v bonus %v, want nil/nil", econ[0].LossCount, econ[0].LossBonus)
	}
}
