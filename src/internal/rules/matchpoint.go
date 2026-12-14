package rules

// MatchPoint is the CS2 MR12 + MR3-overtime clinch predicate over a scoreline of
// TEAM round wins: aAt reports that the team with a wins is ONE win from taking the
// match (before a round played at that scoreline), bAt the same for the team with b
// wins. The rule (CS2.md "MR12 regulation + MR3 overtime"):
//
//   - regulation, first to 13 capped at 24 rounds: a team at 12 with the opponent at
//     at most 11 is a point; 12-12 is not (overtime or a tie follows);
//   - overtime, MR3 blocks of 6 rounds, first to 4 block wins: inside the CURRENT
//     block a team at 3 block wins with the opponent at most 2 is a point. A
//     completed 3-3 block is unwound by subtracting 3 per side per tie.
//
// At most one of aAt and bAt is true. A negative or unreachable scoreline gives
// (false, false): never a guess. This is the ONE copy of the rule; the replay reads
// its result from the analysis stream (sidecar analysis.json "teams").
func MatchPoint(a, b int) (aAt, bAt bool) {
	if a < 0 || b < 0 {
		return false, false
	}
	if a <= 12 && b <= 12 {
		return a == 12 && b <= 11, b == 12 && a <= 11
	}
	if a < 12 || b < 12 {
		return false, false
	}
	x, y := a-12, b-12
	for x >= 3 && y >= 3 {
		x -= 3 // a completed 3-3 overtime block: +3 to each side, the next block starts 0-0
		y -= 3
	}
	return x == 3 && y <= 2, y == 3 && x <= 2
}
