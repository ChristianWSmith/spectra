package analytics

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TeamSides is the side-switch derivation (registry entry "TeamSides"): the ONE place that
// turns the import's per-side facts into team keys. The extract stores which SIDE each round,
// player and round row was on and the round and match scores; this derivation applies the
// side-switch rule (rules.FlipIndexes / rules.TeamKeyAt, declared as InSideSwitchRule) and
// stores the results: rounds.winner_team, matches.winner_team, player_stats.team and won,
// round_economy.team and round_player_sides.team. Classify takes the switch rounds (Flips) and
// each side's team (SideTeam) from this output, so no other code maps a side to a team.
//
// The team key of a side is the team's FINAL side ('ct' | 't', ” for an unknown side); see
// rules.TeamKeyAt.
type TeamSidesOutput struct {
	// Flips are the counted indexes at which a side switch lands (rules.FlipIndexes over the
	// match's counted rounds). Classify places the pistol rounds with them.
	Flips []int
	// Rows is what store.ReplaceTeamSidesTx writes.
	Rows store.TeamSidesRows

	sideTeam map[teamSideKey]string
}

type teamSideKey struct {
	round int
	side  string
}

// SideTeam is the team key of the side a round's row names (” when no stored round carries
// that round number, or the side is unknown: a guessed team is never stored).
func (t TeamSidesOutput) SideTeam(round int, side string) string {
	return t.sideTeam[teamSideKey{round, side}]
}

// TeamSides computes the TeamSidesOutput of one match. rounds are the stored counted rounds in
// round order (the dense numbering makes a round's counted index its position), sides is
// round → steam → side (round_player_sides), econ is the economy rows (round_economy),
// playerSides is steam → side (player_stats), switches is the recorded side-switch count and
// scoreCT / scoreT the final score.
func TeamSides(rounds []RoundInfo, econ []models.RoundEconomyView, sides map[int]map[string]string,
	playerSides map[string]string, switches, scoreCT, scoreT, reg int) TeamSidesOutput {
	n := len(rounds)
	index := make(map[int]int, n)
	for i, r := range rounds {
		index[r.Number] = i
	}
	// teamOf maps a side in a round to its team key; a round no stored round carries gets no team.
	teamOf := func(side string, round int) string {
		idx, ok := index[round]
		if !ok {
			return ""
		}
		return rules.TeamKeyAt(side, idx, n, switches, reg)
	}

	out := TeamSidesOutput{
		Flips:    rules.FlipIndexes(n, switches, reg),
		sideTeam: map[teamSideKey]string{},
	}
	out.Rows.MatchWinnerTeam = matchWinnerTeam(scoreCT, scoreT)
	out.Rows.RoundWinners = make([]store.TeamKeyRound, 0, n)
	resets := make(map[int]bool, n)
	for _, idx := range rules.MoneyResetIndexes(n, reg) {
		resets[idx] = true
	}
	for i, r := range rounds {
		out.Rows.RoundWinners = append(out.Rows.RoundWinners, store.TeamKeyRound{
			Round:      r.Number,
			Team:       rules.TeamKeyAt(r.Winner, i, n, switches, reg),
			MoneyReset: resets[i],
		})
	}
	out.Rows.EconSides = make([]store.TeamKeySide, 0, len(econ))
	for _, e := range econ {
		team := teamOf(e.Side, e.Round)
		out.Rows.EconSides = append(out.Rows.EconSides, store.TeamKeySide{Round: e.Round, Side: e.Side, Team: team})
		out.sideTeam[teamSideKey{e.Round, e.Side}] = team
	}
	// Every counted round's two sides name a team too, so a side class for a round without an
	// economy row still resolves (classes are built from the same rounds).
	for _, r := range rounds {
		for _, side := range []string{"ct", "t"} {
			if _, ok := out.sideTeam[teamSideKey{r.Number, side}]; !ok {
				out.sideTeam[teamSideKey{r.Number, side}] = teamOf(side, r.Number)
			}
		}
	}
	for round, bySteam := range sides {
		for steam, side := range bySteam {
			out.Rows.RoundPlayers = append(out.Rows.RoundPlayers, store.TeamKeyRoundPlayer{
				Round: round, SteamID: steam, Team: teamOf(side, round),
			})
		}
	}
	// A whole-match row's team: its final side IS the team key, resolved through the last
	// counted round (any era does — the mapping is the identity at the final era).
	out.Rows.Players = make([]store.TeamKeyPlayer, 0, len(playerSides))
	for steam, side := range playerSides {
		out.Rows.Players = append(out.Rows.Players, store.TeamKeyPlayer{
			SteamID: steam,
			Team:    rules.TeamKeyAt(side, n-1, n, switches, reg),
			Won:     models.WinFor(side, scoreCT, scoreT),
		})
	}
	return out
}

// matchWinnerTeam is the match's winning team key from the final team scores (each team's key is
// the side it finished on): 'ct' or 't' for the higher score, ” for a tie.
func matchWinnerTeam(scoreCT, scoreT int) string {
	switch {
	case scoreCT > scoreT:
		return "ct"
	case scoreT > scoreCT:
		return "t"
	}
	return ""
}
