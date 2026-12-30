// Package rules holds canonical Counter-Strike 2 rule arithmetic that more
// than one layer needs. It is a leaf package (no imports beyond stdlib) so
// internal/analytics, internal/store and the root services can share it
// without an import cycle — the same reason internal/models exists.
//
// Today it owns side parity: the counted round at which each of the S
// recorded side switches happens (S=1 for a regulation MR12 match, more
// when overtime ties), following the canonical CS2 cadence — after counted
// round 12, none at OT start, then after 27 and every 3 rounds while OTs
// tie (see CS2.md "MR12 regulation + MR3 overtime"). The fixture
// (testdata/sideparity.json, see sideparity_test.go) pins it, and TeamKeyAt is the stamp source
// for the stored `team` column on the round-scoped rows (round_economy,
// round_player_sides, round_side_classes).
//
// Production callers today: rules.OtherSide (the team stamp below) and
// rules.TeamKeyAt (the team stamp beside each row it describes). Every import stores round_player_sides, so data
// lacking exact per-round sides gets NO parity guess — there is no
// fallback pass. Replay reads the stored team rows and never re-derives a side or
// a team; do not reintroduce a fallback that re-expresses them.
package rules

import "fmt"

// The regulation length is the match's own mp_maxrounds (a server setting the demo
// carries), never a constant here. Every function below that needs it takes it as reg:
// an MR12 regulation has halves of reg/2, and index reg is the first overtime round (no
// overtime round is a pistol round, and no side switch lands at OT start). reg <= 0 is
// UNKNOWN: the functions derive no switch, team or money reset for that match.

// The side-switch cadence (see FlipIndexes): switch 1 lands after counted round reg/2 (the
// regulation half), switch 2 after round reg+SwitchOTGap (the first OT round's boundary is
// one OT round past regulation's end), and every SwitchOTEvery rounds after that. The OT
// rhythm is fixed CS2 (MR3); SideSwitchCanonical is the fingerprint form, so a derivation
// that reads the cadence declares it.
const (
	SwitchOTGap   = 3
	SwitchOTEvery = 3
)

// The MR12 regulation of a match whose mp_maxrounds is 24 (the golden value). IsSwitchRound
// is the ONLINE form used at RoundStart, before the match's regulation length is read
// (the demo's convars are read at parse end); it clears the gun baseline at these rounds only,
// so a match with another regulation length can misread the baseline at its half switch.
const (
	onlineSwitchFirstRound   = 12
	onlineSwitchOTFirstRound = 27
)

// SideSwitchCanonical is the canonical text of the side-switch rule (the switch cadence; the
// regulation length is the match's own value, carried in the stored matches row). Derivations
// that place side switches declare it as their input (analytics InSideSwitchRule).
func SideSwitchCanonical() string {
	return fmt.Sprintf("regulation=match;ot_gap=%d;ot_every=%d;",
		SwitchOTGap, SwitchOTEvery)
}

// FlipIndexes returns the 0-based indexes into a slice of n COUNTED rounds
// at which the match's side switches happen, in canonical CS2 cadence order
// (CS2.md, "MR12 regulation + MR3 overtime"): the first switch lands after
// counted round 12, there is NO switch at overtime start, and further
// switches follow after counted round 27 and every 3 rounds after that
// while the overtime blocks tie (side-switch rounds 12, 27, 30, 33, …).
// As a function of the 1-based switch index k, the boundary b(k) — the
// 0-based counted index of the FIRST round after switch k — is
//
//	b(1) = 12
//	b(k) = 27 + 3*(k-2)   for k >= 2      // 27, 30, 33, …
//
// Boundaries outside (0, n) are dropped — a match too short to reach the
// switch (or with no switch at all) yields no flip — and the result is
// ascending.
//
// IsSwitchRound reports whether the 0-based counted index idx is a side-switch
// round: the first round played on the new sides after a switch boundary, i.e.
// one of the b(k) values FlipIndexes produces for any match length (12, then
// 27, 30, 33, …). It is the online form of the same cadence, usable at
// RoundStart before the match length is known.
func IsSwitchRound(idx int) bool {
	if idx == onlineSwitchFirstRound {
		return true
	}
	return idx >= onlineSwitchOTFirstRound && (idx-onlineSwitchOTFirstRound)%SwitchOTEvery == 0
}

// Callers map an index back to a round NUMBER themselves (stored round
// numbers are dense 1..N since the knife/warmup discard — see
// extract.agg.renumber), e.g. halfSwitchRound = rounds[idx(1)].Number.
func FlipIndexes(n, switches, reg int) []int {
	if n <= 0 || switches <= 0 || reg <= 0 {
		return nil
	}
	out := make([]int, 0, switches)
	for k := 1; k <= switches; k++ {
		idx := reg / 2 // switch 1: after the regulation half
		if k >= 2 {
			// no switch at OT start; every SwitchOTEvery rounds after reg+SwitchOTGap
			idx = reg + SwitchOTGap + SwitchOTEvery*(k-2)
		}
		if idx > 0 && idx < n {
			out = append(out, idx)
		}
	}
	return out
}

// OtherSide returns the opposing side of "ct" | "t" ("" for anything else).
func OtherSide(side string) string {
	switch side {
	case "ct":
		return "t"
	case "t":
		return "ct"
	}
	return ""
}

// sideInEra returns the side the team that ENDED on finalSide played in
// half `era` (0 = first half): the team's side in the LAST era is
// finalSide, so era e is finalSide flipped (eras - 1 - e) times where
// eras = switches + 1 — only the parity of that count matters (and the
// absolute value ignores the sign, so an era past the last one still
// resolves). Unknown sides stay "".
func sideInEra(finalSide string, switches, era int) string {
	if finalSide != "ct" && finalSide != "t" {
		return ""
	}
	if switches < 0 {
		switches = 0 // negative switches normalize to "no flip"
	}
	flips := era - switches // (eras - 1) with eras = switches + 1
	if flips < 0 {
		flips = -flips
	}
	if flips%2 == 0 {
		return finalSide
	}
	return OtherSide(finalSide)
}

// TeamKeyAt maps the SIDE a team played in the counted round at `index`
// (0-based into the counted rounds — stored round numbers are dense, so
// index = round number - 1) to that TEAM's key: the team's FINAL side
// ('ct' | 't'), the team key convention of the stored team rows
// — the key lib/teams.js names and identity colors, the Economy view's
// per-team rollups and winnerTeamKey all resolve through. Sides swap at
// every half, so 'ct' names one team before a switch and the other after
// it: any per-TEAM rollup (never per-side) maps each round's side through
// this instead of treating a side as a team. `counted` is the match's
// counted-round count (FlipIndexes' n) and `switches` its recorded side
// switches.
//
// An unknown side maps to "": missing data never gets a guessed team, so
// a stamped row carries an empty team key and drops out of team-subject
// grouping (the sideparity rule — never a guessed team).
//
// TeamKeyAt is the stamp source for the stored `team` column on the
// round-scoped rows (round_economy / round_player_sides /
// round_side_classes — a round row itself carries BOTH teams and is
// deliberately never stamped). It is fixture-pinned on both sides of the
// testdata/sideparity.json's teamKeyCt column is asserted in sideparity_test.go, so the
// stamp cannot drift from the fixture.
func TeamKeyAt(side string, index, counted, switches, reg int) string {
	if side != "ct" && side != "t" {
		return ""
	}
	if reg <= 0 {
		return "" // unknown regulation length: no era can be placed, so no team
	}
	era := 0
	for _, fl := range FlipIndexes(counted, switches, reg) {
		if fl <= index {
			era++
		}
	}
	// The side the final-CT team played in this era IS `side` → the row
	// belongs to the final-CT team ('ct'), else to the final-T team.
	if sideInEra("ct", switches, era) == side {
		return "ct"
	}
	return "t"
}
