package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// MatchListOrder is one match's row in the heatmap event list: its map, its
// score line, the display names of its two teams, its import date and its
// place in the app-wide match order.
type MatchListOrder struct {
	ID       int64
	Map      string
	ScoreCT  int
	ScoreT   int
	TickRate float64
	// ExtractedAt is matches.extracted_at (sql.NullTime: a match the extract
	// never stamped yields the zero time, which the frontend draws as the dash
	// through fmtDate). The ORDER BY below COALESCEs it with imported_at — this
	// field exposes the column, it never changes the order.
	ExtractedAt time.Time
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
	rows, err := s.rdb().Query(`SELECT m.id, m.map, m.score_ct, m.score_t, COALESCE(m.tick_rate, 0),
		m.extracted_at, COALESCE(ct.name, ''), COALESCE(t.name, '')`+matchSummaryFrom+`
		WHERE m.id IN (`+placeholders+`)
		ORDER BY (m.patch_version = 0) ASC, m.patch_version ASC, COALESCE(m.extracted_at, m.imported_at) ASC, m.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't order the matches: %w", err)
	}
	defer rows.Close()
	var out []MatchListOrder
	for rows.Next() {
		var m MatchListOrder
		var extracted sql.NullTime
		if err := rows.Scan(&m.ID, &m.Map, &m.ScoreCT, &m.ScoreT, &m.TickRate, &extracted, &m.CTName, &m.TName); err != nil {
			return nil, fmt.Errorf("couldn't read the match order: %w", err)
		}
		m.ExtractedAt = nullTime(extracted)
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
	err := s.rdb().QueryRow(`SELECT `+throwDetailMerged+` FROM events e`+throwFactsJoin+` WHERE e.id = ?`, eventID).Scan(&d)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("couldn't read the event payload: %w", err)
	}
	return d.String, nil
}

// EventZoneKey names one party of one stored event: the event's seq in its
// match and the role the zone-event linkage names for it (models.EventZoneRole
// — the attacker/victim of an event, the throw/det of a utility row).
type EventZoneKey struct {
	Seq  int
	Role string
}

// EventZoneLabels reads the stored zone label of each (seq, role) key asked
// for in one match — event_zones with src = event, one query for the whole
// page (the list read's precedent is RostersForMatches: batched, never one
// query per row). A key with no stored row, or a row whose zone is NULL (the
// honest unknown: no active zone set for the map, or no stored position for
// that party), yields no entry, so the caller shows the dash and never a
// guess. This read never resolves a zone: the linkages are written by analyze
// (analytics.ComputeContextProgress) and a zone-set write marks them behind (zoneSetChanged).
func (s *Store) EventZoneLabels(matchID int64, keys []EventZoneKey) (map[EventZoneKey]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	want := make(map[EventZoneKey]bool, len(keys))
	bySeq := make(map[int]bool, len(keys))
	for _, k := range keys {
		want[k] = true
		bySeq[k.Seq] = true
	}
	seqs := make([]int, 0, len(bySeq))
	for seq := range bySeq {
		seqs = append(seqs, seq)
	}
	sort.Ints(seqs)
	args := make([]any, 0, len(seqs)+1)
	args = append(args, matchID)
	for _, seq := range seqs {
		args = append(args, seq)
	}
	rows, err := s.rdb().Query(`SELECT seq, role, zone FROM event_zones
		WHERE match_id = ? AND src = 'event' AND zone IS NOT NULL
		AND seq IN (`+strings.TrimSuffix(strings.Repeat("?,", len(seqs)), ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	defer rows.Close()
	out := make(map[EventZoneKey]string, len(keys))
	for rows.Next() {
		var k EventZoneKey
		var zone string
		if err := rows.Scan(&k.Seq, &k.Role, &zone); err != nil {
			return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
		}
		// The query can only reach this match's event rows; the role filter
		// keeps the keys the caller actually asked for.
		if want[k] {
			out[k] = zone
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	return out, nil
}
