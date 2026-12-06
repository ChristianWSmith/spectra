package analytics

import (
	"fmt"
)

// buyClass classifies one side's buy for one round against that SIDE's
// configured equipment thresholds (transparent-rules requirement: the why
// string is REQUIRED and is what the UI shows). Rules:
//
//	pistol (by half position) → "pistol"
//	equip ≥ side's full threshold → "full"
//	equip ≥ side's force threshold → "force"
//	exactly one player ≥ side's PER-PLAYER full threshold → "hero"
//	else                      → "eco"
//
// The thresholds are side-specific (T and CT derive their own from their
// own loadouts — owner brief 2026-12-06), so `side` picks which pair the
// comparison uses; it never falls back to the other side's numbers. The
// PISTOL short-circuit is untouched: it takes precedence over every
// threshold, so a half-start round is "pistol" whatever the loadouts say.
//
// Hero (owner brief 2026-12-06) needs the per-player freeze-end equipment
// values of THAT side's players (players): a Hero buy is exactly one
// player at or above the side's PER-PLAYER full-buy loadout value
// (cfg.playerFull — unscaled: there is no connected-player scaling of this
// threshold anywhere), with the side's TEAM total still under the force
// threshold. The other four players' values are irrelevant to the
// qualifying count but still contribute to the team total that kept it
// under force. Ordering inside the rule: force detection takes precedence
// over Hero (owner's precedence ruling) — the `equip ≥ force` branch above
// is reached first — and the team being at or above the full threshold is
// a full buy, so Hero is only reachable in the below-force region
// (hero-vs-eco: a side with no qualifying player, or two or more, stays
// eco). A side with no stored per-player samples counts zero qualifying
// players and never claims a Hero it cannot evidence.
//
// Anti-eco and bonus classes are deferred: the rule
// set stays minimal and documented.
//
// This is THE one implementation of the eco rule: it runs only inside the
// analyze-time pass (Classify → store.ReplaceRoundSideClasses /
// ReplaceRoundClassifications) and has NO read-time caller — the retired
// read-time fill (EconomyRows) survives as a test-only reference oracle.
func buyClass(equip int, players []int, cfg Config, side string, pistol bool) (label, why string) {
	if pistol {
		return "pistol", fmt.Sprintf("half-start pistol round (equip %d)", equip)
	}
	force, full := cfg.thresholds(side)
	heroFull := cfg.playerFull(side)
	tag := "T"
	if side == "ct" {
		tag = "CT"
	}
	if equip >= full {
		return "full", fmt.Sprintf("equip %d ≥ %s full-buy threshold %d → full buy", equip, tag, full)
	}
	if equip >= force {
		return "force", fmt.Sprintf("equip %d ≥ %s force-buy threshold %d → force buy", equip, tag, force)
	}
	qualifying := 0
	for _, v := range players {
		if v >= heroFull {
			qualifying++
		}
	}
	if qualifying == 1 {
		return "hero", fmt.Sprintf(
			"equip %d < %s force threshold %d and exactly 1 of %d players ≥ %s per-player full-buy threshold %d → hero buy",
			equip, tag, force, len(players), tag, heroFull)
	}
	return "eco", fmt.Sprintf("equip %d < %s force threshold %d → eco", equip, tag, force)
}

// Classify derives one stored classification per non-warmup round, plus
// the per-side classes (round_side_classes) of the SAME pass — both are
// analysis-rule outputs written by Compute under the run's config, never
// re-derived at read time (AGENTS.md "Analysis-rule derived values").
// Pistol rounds are detected by position in the non-warmup sequence
// (MR12: index % 12 == 0). Every other round's label is the buy class of
// the LOWER-equip side (ties → CT) — an "eco"/"force" round is defined by
// the weaker side; both sides' reasoning lands in the explanation, and
// each side's class is judged against ITS OWN thresholds. freeze carries
// that round's per-player freeze-end equipment values (by side — the Hero
// input); an absent round counts zero qualifying players, so a Hero claim
// needs stored per-player samples and never a guess.
// Confidence is always 1.0 (deterministic rules).
//
// The returned side rows are ordered round ASC, then ct before t, for a
// deterministic insert order.
func Classify(eco []RoundEconomyView, rounds []RoundInfo, freeze map[int]map[string][]int, cfg Config) ([]Classification, []RoundSideClass) {
	// No usable prices → no thresholds → NO classes stored (never a guessed
	// threshold): every row stays absent and the Economy view shows its
	// honest "unknown" chip until prices land and a rule bump re-analyzes
	// the match (store.SetEquipmentPrices / a loadout save).
	if !cfg.Buy.Ready {
		return nil, nil
	}
	// Equip fallback: RoundInfo carries the sampled team equip; fall back
	// to the round_economy view when the round row has none.
	equipCT := map[int]int{}
	equipT := map[int]int{}
	for _, e := range eco {
		switch e.Side {
		case "ct":
			equipCT[e.Round] = e.EquipValue
		case "t":
			equipT[e.Round] = e.EquipValue
		}
	}
	// freeze (the Hero input) is keyed round → side and absent for a round
	// with no stored per-player samples.

	real := CountedRounds(rounds)
	out := make([]Classification, 0, len(real))
	sides := make([]RoundSideClass, 0, 2*len(real))
	for idx, r := range real {
		ctEquip, tEquip := r.EquipCT, r.EquipT
		if ctEquip == 0 {
			ctEquip = equipCT[r.Number]
		}
		if tEquip == 0 {
			tEquip = equipT[r.Number]
		}
		pistol := idx%pistolEvery == 0

		ct, ctWhy, t, tWhy := buyClassAllSides(ctEquip, tEquip, freeze[r.Number], cfg, pistol)
		label := ct
		if tEquip < ctEquip {
			label = t
		}
		explanation := fmtExplanation(ctWhy, tWhy, label)
		if pistol {
			explanation = fmt.Sprintf("non-warmup round index %d (MR12 half start): %s; CT: %s; T: %s",
				idx, explanation, ctWhy, tWhy)
		}
		out = append(out, Classification{
			Round:       r.Number,
			Label:       label,
			Confidence:  1.0,
			RuleVersion: cfg.RuleVersion,
			Explanation: explanation,
		})
		sides = append(sides,
			RoundSideClass{Round: r.Number, Side: "ct", Class: ct, Why: ctWhy},
			RoundSideClass{Round: r.Number, Side: "t", Class: t, Why: tWhy},
		)
	}
	return out, sides
}
