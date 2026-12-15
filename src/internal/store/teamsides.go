package store

import (
	"database/sql"
	"fmt"
)

// The TeamSides derivation's stored output (analytics.TeamSides computes it; this file writes it).
// The side-switch rule is analysis, so every team key below is written by the derivation in its
// own transaction with its stamp, never at import: the extract stores only the per-side facts
// (round_player_sides.side, round_economy.side, player_stats.side, rounds.winner side).

// TeamKeyRound is one round's winning team key (rounds.winner_team).
type TeamKeyRound struct {
	Round int
	Team  string
	// MoneyReset is true when the round is the first of a money era (rules.MoneyResetIndexes).
	MoneyReset bool
}

// TeamKeyPlayer is one player's team key and match result (player_stats.team, player_stats.won).
type TeamKeyPlayer struct {
	SteamID string
	Team    string
	Won     bool
}

// TeamKeySide is one round's side-row team key (round_economy.team for the round and side).
type TeamKeySide struct {
	Round int
	Side  string
	Team  string
}

// TeamKeyRoundPlayer is one round's per-player team key (round_player_sides.team).
type TeamKeyRoundPlayer struct {
	Round   int
	SteamID string
	Team    string
}

// TeamSidesRows is everything the TeamSides derivation writes for one match.
type TeamSidesRows struct {
	MatchWinnerTeam string
	RoundWinners    []TeamKeyRound
	Players         []TeamKeyPlayer
	EconSides       []TeamKeySide
	RoundPlayers    []TeamKeyRoundPlayer
}

// ReplaceTeamSidesTx overwrites the team keys of one match's per-side rows with the derivation's
// values (the rows themselves are the import's; only their team columns are derived). It runs
// inside the TeamSides stamp's transaction.
func ReplaceTeamSidesTx(tx *sql.Tx, matchID int64, rows TeamSidesRows) error {
	const op = "couldn't save the team sides"
	if _, err := tx.Exec(`UPDATE matches SET winner_team = ? WHERE id = ?`, rows.MatchWinnerTeam, matchID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := execEach(tx, op, `UPDATE rounds SET winner_team = ?, money_reset = ? WHERE match_id = ? AND number = ?`,
		len(rows.RoundWinners), func(stmt *sql.Stmt, i int) error {
			r := rows.RoundWinners[i]
			_, err := stmt.Exec(r.Team, b2i(r.MoneyReset), matchID, r.Round)
			return err
		}); err != nil {
		return err
	}
	if err := execEach(tx, op, `UPDATE player_stats SET team = ?, won = ? WHERE match_id = ? AND steam_id = ?`,
		len(rows.Players), func(stmt *sql.Stmt, i int) error {
			p := rows.Players[i]
			_, err := stmt.Exec(p.Team, b2i(p.Won), matchID, scrub(p.SteamID))
			return err
		}); err != nil {
		return err
	}
	if err := execEach(tx, op, `UPDATE round_economy SET team = ? WHERE match_id = ? AND round = ? AND side = ?`,
		len(rows.EconSides), func(stmt *sql.Stmt, i int) error {
			s := rows.EconSides[i]
			_, err := stmt.Exec(s.Team, matchID, s.Round, scrub(s.Side))
			return err
		}); err != nil {
		return err
	}
	return execEach(tx, op, `UPDATE round_player_sides SET team = ? WHERE match_id = ? AND round = ? AND steam_id = ?`,
		len(rows.RoundPlayers), func(stmt *sql.Stmt, i int) error {
			p := rows.RoundPlayers[i]
			_, err := stmt.Exec(p.Team, matchID, p.Round, scrub(p.SteamID))
			return err
		})
}

// execEach prepares query once and runs bind for each of the n rows.
func execEach(tx *sql.Tx, op, query string, n int, bind func(stmt *sql.Stmt, i int) error) error {
	if n == 0 {
		return nil
	}
	stmt, err := tx.Prepare(query)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer stmt.Close()
	for i := 0; i < n; i++ {
		if err := bind(stmt, i); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	return nil
}

// GetPlayerStatSides returns each player's stored player_stats side (steam_id → side): the final
// side the TeamSides derivation maps through the switch rule.
func (s *Store) GetPlayerStatSides(matchID int64) (map[string]string, error) {
	rows, err := s.rdb().Query(`SELECT steam_id, side FROM player_stats WHERE match_id = ?`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the player sides: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var steam, side string
		if err := rows.Scan(&steam, &side); err != nil {
			return nil, fmt.Errorf("couldn't read the player sides: %w", err)
		}
		out[steam] = side
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the player sides: %w", err)
	}
	return out, nil
}
