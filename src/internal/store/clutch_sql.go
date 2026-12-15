package store

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// aliveBodyTemplate is the alive-count CTE over the stored round_alive_counts rows
// (analytics.AliveCounts, written by ReplaceAliveCountsTx): one row per (round,
// kill tick, side) with the players of that side alive after the kill. The rule
// (the roster minus the counting deaths at or before the tick, minus the
// disconnects) is computed at analyze time, never here. The body is one
// comma-free CTE with no WITH: {{SCOPE}} is `match_id = :match_id` for the
// per-match form, or the match ids of a set CTE for the set form (see matchScope).
// The CTE is named cnt and carries the columns match_id, round, tick, side and n.
// The user macro {{ALIVE_CTE}} is the per-match form with its WITH; {{ALIVE_SET:n}}
// is the set form.
const aliveBodyTemplate = `cnt AS (SELECT ac.match_id AS match_id, ac.round AS round, ac.tick AS tick, ac.side AS side, ac.alive AS n FROM round_alive_counts ac WHERE {{SCOPE}})`

// aliveBody is the alive-count body with its match scope written in: the per-match
// form (set "") binds :match_id, a set name reads the matches of that CTE. The
// body has no WITH and no trailing comma (see aliveBodyTemplate).
func aliveBody(set string) string {
	return strings.NewReplacer("{{SCOPE}}", matchScope("ac.match_id", set)).Replace(aliveBodyTemplate)
}

// AliveCTE is the per-match alive-count CTE (:match_id), with its WITH: the text the
// {{ALIVE_CTE}} macro expands to. Its last CTE is cnt (match_id, round, tick, side, n).
var AliveCTE = "WITH " + aliveBody("")

// clutchBody is the clutch CTE over the stored clutches rows (analytics.Clutches,
// ReplaceClutches): the match scope is written in, the per-match form (set "")
// binds :match_id, a set name reads the matches of that CTE. The body has no WITH
// and no leading comma: a caller joins it to its own WITH list. The column names
// are the ones the clutch metric seeds read (steam_id, size, won, round, ...).
func clutchBody(set string) string {
	return "clutch AS (SELECT cl.match_id AS match_id, cl.round AS round, cl.steam_id AS steam_id, cl.side AS side, " +
		"cl.start_tick AS start_tick, cl.end_tick AS end_tick, cl.size AS size, cl.how AS how, cl.won AS won, " +
		"cl.equip AS equip, cl.bomb_state AS bomb_state, cl.kill_ticks AS kill_ticks, cl.name AS name " +
		"FROM clutches cl WHERE " + matchScope("cl.match_id", set) + ")"
}

// ClutchCTE is the per-match clutch CTE (:match_id), with its WITH: the text the
// {{CLUTCH_CTE}} placeholder expands to in the schema metric exprs.
var ClutchCTE = "WITH " + clutchBody("")

// ClutchSetFold is the clutch CTE body over the matches named by the set CTE
// set (no WITH, no leading comma), for a query that joins it to its own WITH
// list (the profile clutches read).
func ClutchSetFold(set string) string { return clutchBody(set) }

// clutchPlaceholder marks where the clutch CTE goes inside a schema.sql
// metric expr (a single-quoted SQL literal, so applySchema escapes the text).
const clutchPlaceholder = "{{CLUTCH_CTE}}"

// alivePlaceholder marks where the alive-count CTE goes inside a schema.sql metric expr.
const alivePlaceholder = "{{ALIVE_CTE}}"

// clutchRowsSQL is the clutch rows statement: one row per stored clutch of the
// match, in round and start_tick order.
const clutchRowsSQL = `SELECT c.round, c.size, c.steam_id, COALESCE(c.name, '') AS name, c.start_tick, c.end_tick, c.bomb_state, c.equip, c.won, c.kill_ticks FROM clutches c WHERE c.match_id = :match_id ORDER BY c.round, c.start_tick`

// ClutchRows returns a match's 1vN clutches by round and start_tick, read from the
// stored clutches table (analytics.Clutches derives them at analyze time).
func (s *Store) ClutchRows(matchID int64) ([]models.Clutch, error) {
	rows, err := s.rdb().Query(clutchRowsSQL, sql.Named("match_id", matchID))
	if err != nil {
		return nil, fmt.Errorf("couldn't load the clutches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []models.Clutch
	for rows.Next() {
		var r models.Clutch
		var won int
		if err := rows.Scan(&r.Round, &r.Size, &r.SteamID, &r.Name, &r.StartTick, &r.EndTick,
			&r.BombState, &r.Equip, &won, &r.KillTicks); err != nil {
			return nil, fmt.Errorf("couldn't load the clutches: %w", err)
		}
		r.MatchID = matchID
		r.Won = won != 0
		r.ReplayAnchor = r.StartTick
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the clutches: %w", err)
	}
	return out, nil
}
