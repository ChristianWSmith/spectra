package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// MatchListOrder is one match's row in the heatmap event list: its map, its
// score line, the display names of its two teams, and its place in the
// app-wide match order.
type MatchListOrder struct {
	ID       int64
	Map      string
	ScoreCT  int
	ScoreT   int
	TickRate float64
	// CTName/TName are the teams rows' clan names ("" when the extract
	// recorded none) — the score line names TEAMS, never sides, so the
	// caller synthesizes `team_<player>` from RostersForMatches for the
	// names that are missing.
	CTName string
	TName  string
}

// MatchesInListOrder returns the given matches in the app-wide order —
// `(patch_version=0), patch_version, COALESCE(extracted_at, imported_at), id`
// (the clutch and library ordering) — with the map, score line and team
// names each row shows. Ids that do not name a match are dropped.
func (s *Store) MatchesInListOrder(matchIDs []int64) ([]MatchListOrder, error) {
	if len(matchIDs) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(matchIDs)), ",")
	args := make([]any, 0, len(matchIDs))
	for _, id := range matchIDs {
		args = append(args, id)
	}
	// The teams joins are the canonical matchSummaryFrom join (the one
	// projection shared with GetMatchSummary and GetTeamNames).
	rows, err := s.db.Query(`SELECT m.id, m.map, m.score_ct, m.score_t, COALESCE(m.tick_rate, 0),
		COALESCE(ct.name, ''), COALESCE(t.name, '')`+matchSummaryFrom+`
		WHERE m.id IN (`+placeholders+`)
		ORDER BY (m.patch_version = 0) ASC, m.patch_version ASC, COALESCE(m.extracted_at, m.imported_at) ASC, m.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't order the matches: %w", err)
	}
	defer rows.Close()
	var out []MatchListOrder
	for rows.Next() {
		var m MatchListOrder
		if err := rows.Scan(&m.ID, &m.Map, &m.ScoreCT, &m.ScoreT, &m.TickRate, &m.CTName, &m.TName); err != nil {
			return nil, fmt.Errorf("couldn't read the match order: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the match order: %w", err)
	}
	return out, nil
}

// EventDetailJSON returns the detail_json payload of one event row by its
// id ("" when the row has none). The list read asks it only for the rows it
// keeps, so the payload is read per returned row, never per scanned row.
func (s *Store) EventDetailJSON(eventID int64) (string, error) {
	var d sql.NullString
	err := s.db.QueryRow(`SELECT detail_json FROM events WHERE id = ?`, eventID).Scan(&d)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("couldn't read the event payload: %w", err)
	}
	return d.String, nil
}
