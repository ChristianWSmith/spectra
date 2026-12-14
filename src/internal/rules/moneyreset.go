package rules

import "fmt"

// The money-reset cadence (CS2.md "Money resets"): the game SETS every player's cash again at
// the first round of regulation half 2 (counted index MoneyResetFirstRound, $800) and at the
// first round of every 3-round OT sub-half (index MoneyResetOTFirstRound and every
// MoneyResetOTEvery rounds after it, $10,000). The reset at the OT start has NO side switch
// (see SwitchOTFirstRound), so the money-reset series is a superset of the side-switch series:
// 12, 24, 27, 30, ... against the switches 12, 27, 30, ...
//
// The series is the same boundary set the MR12 halftime and MR3 OT separators mark, so a
// consumer that draws the separator and a consumer that draws the money era read one stored flag.
const (
	MoneyResetFirstRound   = 12
	MoneyResetOTFirstRound = 24
	MoneyResetOTEvery      = 3
)

// MoneyResetCanonical is the canonical text of the money-reset cadence, the fingerprint form a
// derivation that stores the flag declares as its input (analytics InMoneyResetRule).
func MoneyResetCanonical() string {
	return fmt.Sprintf("first=%d;ot_first=%d;ot_every=%d;",
		MoneyResetFirstRound, MoneyResetOTFirstRound, MoneyResetOTEvery)
}

// MoneyResetIndexes returns the 0-based counted indexes at which a money era starts, for n
// COUNTED rounds, in ascending order. Index 0 is never listed (the match start is not a reset),
// and a boundary at or past n is dropped (a match ending exactly on a boundary starts no new era).
//
// The cadence is stored: the TeamSides derivation writes rounds.money_reset from this function, and
// the frontend reads the flag (moneyResetIndexes), never the cadence.
func MoneyResetIndexes(n int) []int {
	var out []int
	if n <= 0 {
		return out
	}
	if MoneyResetFirstRound < n {
		out = append(out, MoneyResetFirstRound)
	}
	for idx := MoneyResetOTFirstRound; idx < n; idx += MoneyResetOTEvery {
		out = append(out, idx)
	}
	return out
}
