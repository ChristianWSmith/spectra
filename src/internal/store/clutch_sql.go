package store

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// aliveBodyTemplate is the ONE Go copy of the alive-count substrate (dogfood/PLAN.md
// rulings 19 and 53): the kill ticks of the match (kt), the two sides (the
// {{SIDE_DOMAIN}} fragment, sd), the players alive at each kill tick (alv: the
// roster round_player_sides for the side, minus the players killed in the round
// at or before the kill tick, or with a player_disconnect from the round start
// through that tick, inclusive) and the alive count per side per kill tick (cnt).
// It is general: every XvY count reads it, and the clutch CTEs add the 1vN
// narrowing on top (clutchBodyTemplate).
//
// The body is one comma-free list of CTEs with no WITH: {{SCOPE_E}} is
// `match_id = :match_id` for the per-match form, or the match ids of a set CTE
// for the set form (see matchScope). The CTEs carry the columns match_id, round
// and tick through every key, so one statement reads every counted round of every
// match in scope. The user macro {{ALIVE_CTE}} is the per-match form with its
// WITH; {{ALIVE_SET:n}} is the set form.
const aliveBodyTemplate = `kt AS (SELECT DISTINCT e.match_id AS match_id, e.round AS round, e.tick AS tick FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE {{SCOPE_E}} AND kc.counts_as_death = 1),
{{SIDE_DOMAIN}},
alv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k JOIN kill_credit kc ON kc.match_id = k.match_id AND kc.seq = k.seq WHERE k.match_id = kt.match_id AND k.round = kt.round AND kc.counts_as_death = 1 AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),
cnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd)`

// clutchBodyTemplate is the ONE Go copy of the 1vN clutch computation (dogfood/PLAN.md
// rulings 19 and 53): the alive-count substrate (aliveBodyTemplate) narrowed to a
// lone survivor, with the match and the round carried through every key, so one
// statement reads every counted round of every match in scope. The body ends in
// the CTE `clutch`, one row per clutch with the columns match_id, round, steam_id,
// side, start_tick, end_tick, size, how, won, equip, bomb_state, kill_ticks
// and name. Its scope is written in by clutchBody, as the alive body's is.
//
// The alive count and the survivor come from the roster rule (backlog S10):
// round_player_sides for the side, minus the players killed in the round at or
// before the kill tick, or with a player_disconnect from the round start
// through that tick (inclusive).
const clutchBodyTemplate = aliveBodyTemplate + ",\n" + `cand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),
starts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),
deaths AS (SELECT e.match_id AS match_id, e.round AS round, e.victim AS solo, MIN(e.tick) AS dtick FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE {{SCOPE_E}} AND kc.counts_as_death = 1 GROUP BY e.match_id, e.round, e.victim),
wont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),
ended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),
clutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev JOIN kill_credit kc ON kc.match_id = ev.match_id AND kc.seq = ev.seq WHERE ev.match_id = e.match_id AND ev.round = e.round AND kc.counts_as_kill = 1 AND ev.attacker = e.solo AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e)`

// aliveBody is the alive-count body with its match scope written in: the per-match
// form (set "") binds :match_id, a set name reads the matches of that CTE. The
// body has no WITH and no trailing comma (see aliveBodyTemplate).
func aliveBody(set string) string {
	return strings.NewReplacer("{{SCOPE_E}}", matchScope("e.match_id", set)).Replace(aliveBodyTemplate)
}

// aliveSQL is aliveBody with its sides CTE written in (the {{SIDE_DOMAIN}} fragment).
func aliveSQL(set string) string {
	return strings.ReplaceAll(aliveBody(set), sideDomainPlaceholder, sideDomainSQL)
}

// AliveCTE is the per-match alive-count CTE (:match_id), with its WITH: the text the
// {{ALIVE_CTE}} macro expands to. Its last CTE is cnt (match_id, round, tick, side, n).
var AliveCTE = "WITH " + aliveSQL("")

// clutchBody is the clutch CTE body with its match scope written in: the
// per-match form (set "") binds :match_id, a set name reads the matches of that
// CTE. The body has no WITH and no leading comma: a caller joins it to its own
// WITH list.
func clutchBody(set string) string {
	return strings.NewReplacer("{{SCOPE_E}}", matchScope("e.match_id", set)).Replace(clutchBodyTemplate)
}

// clutchSQL is clutchBody with its sides CTE written in (the {{SIDE_DOMAIN}} fragment), for the
// clutch statements that run the text as SQL (ClutchCTE, ClutchSetFold).
func clutchSQL(set string) string {
	return strings.ReplaceAll(clutchBody(set), sideDomainPlaceholder, sideDomainSQL)
}

// ClutchCTE is the per-match clutch CTE (:match_id), with its WITH. It is the
// text the production clutch reads and the schema metric exprs splice in;
// metric fixtures spell out a clutch expr with it.
var ClutchCTE = "WITH " + clutchSQL("")

// ClutchSetFold is the clutch CTE body over the matches named by the set CTE
// set (no WITH, no leading comma), for a query that joins it to its own WITH
// list (the profile clutches read). The same rules as the per-match clutch metrics.
func ClutchSetFold(set string) string { return clutchSQL(set) }

// clutchRowsSQL is the clutch rows statement: the CTE, then one row per clutch
// in round and start_tick order.
var clutchRowsSQL = ClutchCTE + ` SELECT c.round, c.size, c.steam_id, COALESCE(c.name, '') AS name, c.start_tick, c.end_tick, c.bomb_state, c.equip, c.won, c.kill_ticks FROM clutch c ORDER BY c.round, c.start_tick`

// clutchPlaceholder marks where the clutch CTE goes inside a schema.sql
// metric expr (a single-quoted SQL literal, so applySchema escapes the text).
const clutchPlaceholder = "{{CLUTCH_CTE}}"

// alivePlaceholder marks where the alive-count CTE goes inside a schema.sql metric expr.
const alivePlaceholder = "{{ALIVE_CTE}}"

// ClutchRows returns a match's 1vN clutches by round and start_tick, computed
// from the roster (round_player_sides) and events over every counted round (no stored rows).
func (s *Store) ClutchRows(matchID int64) ([]models.Clutch, error) {
	rows, err := s.db.Query(clutchRowsSQL, sql.Named("match_id", matchID))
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
