package metrics

import "testing"

// TestWeaponTotalsKnownAnswer pins the player-level weapon totals (the aim and combat
// summary cells) on the weapon duels fixture, match 1. They are the sums of the per-weapon
// rows of the table, so the summary of a column equals the sum of the rows the table shows:
// A kills 2+1+0 = 3, headshots 1+1+0 = 2, damage 0+100+0 = 100 (HP-capped: the AWP takes B to 0
// first, so A's later AK-47 and HE hits on B credit 0), shots 5+2 = 7, hits 3+1 = 4;
// B kills 1+1 = 2, headshots 0+1 = 1, damage 50+40 = 90, shots 4+3 = 7, hits 2+2 = 4.
// Headshot % is 2/3 for A and 1/2 for B; accuracy is 4/7 for both. C has no weapon rows.
func TestWeaponTotalsKnownAnswer(t *testing.T) {
	st := weaponDuelsStore(t)
	storeWeaponDuelsBases(t, st)
	f := func(v float64) *float64 { return &v }
	cases := map[string]map[string]*float64{
		"match_weapon_total_kills":     {wdA + "|": f(3), wdB + "|": f(2)},
		"match_weapon_total_headshots": {wdA + "|": f(2), wdB + "|": f(1)},
		"match_weapon_total_damage":    {wdA + "|": f(100), wdB + "|": f(90)},
		"match_weapon_total_shots":     {wdA + "|": f(7), wdB + "|": f(7)},
		"match_weapon_total_hits":      {wdA + "|": f(4), wdB + "|": f(4)},
		"match_weapon_total_hs_pct":    {wdA + "|": f(2.0 / 3.0), wdB + "|": f(0.5)},
		"match_weapon_total_accuracy":  {wdA + "|": f(4.0 / 7.0), wdB + "|": f(4.0 / 7.0)},
	}
	for name, want := range cases {
		wantWeaponDuels(t, name, runWeaponDuelsSeed(t, st, name), want)
	}
}
