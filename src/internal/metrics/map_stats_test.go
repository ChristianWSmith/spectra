package metrics

import (
	"database/sql"
	"encoding/json"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapStatRaw is each map statistic's statement in its macro form, as the schema seeds it
// (quotes undoubled); mapStatExpr is the expanded form the seed stores.
var mapStatRaw = map[string]string{
	"map_rounds":            `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner, r.reason AS reason, r.start_tick AS start_tick, r.win_tick AS win_tick, r.bomb_site AS site FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')) SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rw`,
	"map_round_win_pct":     `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner, r.reason AS reason, r.start_tick AS start_tick, r.win_tick AS win_tick, r.bomb_site AS site FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')) SELECT '' AS subject_key, s.side AS dim, 1.0 * SUM(CASE WHEN rw.winner = s.side THEN 1 ELSE 0 END) / COUNT(*) AS value, COUNT(*) AS rounds FROM rw CROSS JOIN (SELECT 'ct' AS side UNION ALL SELECT 't') AS s GROUP BY s.side`,
	"map_role_win_pct":      `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')), pr AS (SELECT own.verdict AS role, CASE WHEN rw.winner = own.side THEN 1 ELSE 0 END AS won FROM rw JOIN round_side_classes AS own ON own.match_id = rw.match_id AND own.round = rw.round AND own.side IN ('ct', 't') WHERE own.verdict IS NOT NULL) SELECT '' AS subject_key, pr.role AS dim, 1.0 * SUM(pr.won) / COUNT(*) AS value, COUNT(*) AS rounds FROM pr GROUP BY pr.role`,
	"map_buy_class_win_pct": `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner, r.reason AS reason, r.start_tick AS start_tick, r.win_tick AS win_tick, r.bomb_site AS site FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')) SELECT '' AS subject_key, rsc.side || ':' || rsc.class AS dim, 1.0 * SUM(CASE WHEN rw.winner = rsc.side THEN 1 ELSE 0 END) / COUNT(*) AS value, COUNT(*) AS rounds FROM round_side_classes AS rsc JOIN rw ON rw.match_id = rsc.match_id AND rw.round = rsc.round WHERE rsc.class <> '' GROUP BY rsc.side, rsc.class`,
	"map_round_end_reasons": `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner, r.reason AS reason, r.start_tick AS start_tick, r.win_tick AS win_tick, r.bomb_site AS site FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')) SELECT '' AS subject_key, rw.reason AS dim, 1.0 * COUNT(*) / (SELECT COUNT(*) FROM rw) AS value, COUNT(*) AS n, (SELECT COUNT(*) FROM rw) AS total FROM rw WHERE rw.reason <> '' GROUP BY rw.reason`,
	"map_bomb_plant_sites":  `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner, r.reason AS reason, r.start_tick AS start_tick, r.win_tick AS win_tick, r.bomb_site AS site FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')), pl AS (SELECT e.match_id AS match_id, e.round AS round, e.site AS site FROM events AS e JOIN rw ON rw.match_id = e.match_id AND rw.round = e.round WHERE e.kind = 'bomb_plant' AND e.post_match = 0 AND e.site <> '') SELECT '' AS subject_key, pl.site AS dim, 1.0 * COUNT(*) / (SELECT COUNT(*) FROM pl) AS value, COUNT(*) AS n, (SELECT COUNT(*) FROM pl) AS total FROM pl GROUP BY pl.site`,
	"map_bomb_defuse_pct":   `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.number AS round FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')), pl AS (SELECT DISTINCT e.match_id AS match_id, e.round AS round, e.site AS site FROM events AS e JOIN rw ON rw.match_id = e.match_id AND rw.round = e.round WHERE e.kind = 'bomb_plant' AND e.post_match = 0 AND e.site <> ''), df AS (SELECT DISTINCT e.match_id AS match_id, e.round AS round FROM events AS e JOIN rw ON rw.match_id = e.match_id AND rw.round = e.round WHERE e.kind = 'bomb_defuse' AND e.post_match = 0), dd AS (SELECT pl.site AS site, COUNT(*) AS n FROM pl JOIN df ON df.match_id = pl.match_id AND df.round = pl.round GROUP BY pl.site) SELECT '' AS subject_key, pl.site AS dim, 1.0 * COALESCE(dd.n, 0) / COUNT(*) AS value, COALESCE(dd.n, 0) AS n, COUNT(*) AS rounds FROM pl LEFT JOIN dd ON dd.site = pl.site GROUP BY pl.site`,
	"map_avg_round_seconds": `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), rw AS (SELECT r.match_id AS match_id, r.start_tick AS start_tick, CASE WHEN EXISTS (SELECT 1 FROM rounds AS n WHERE n.match_id = r.match_id AND n.start_tick > r.start_tick) THEN r.round_end_tick + 1 ELSE r.round_end_tick END AS stop_tick FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')) SELECT '' AS subject_key, '' AS dim, AVG(1.0 * (rw.stop_tick - rw.start_tick) / COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}})) AS value, COUNT(*) AS rounds FROM rw JOIN matches AS m ON m.id = rw.match_id`,
	"map_xvy_win_pct":       `WITH ms AS (SELECT id AS match_id FROM matches WHERE status = 'ready' AND map = :map_name), {{ALIVE_SET:ms}}, rw AS (SELECT r.match_id AS match_id, r.number AS round, r.winner AS winner FROM rounds AS r JOIN ms ON ms.match_id = r.match_id WHERE r.winner IN ('ct', 't')), ros AS (SELECT rps.match_id AS match_id, rps.round AS round, rps.side AS side, COUNT(*) AS n FROM round_player_sides AS rps JOIN rw ON rw.match_id = rps.match_id AND rw.round = rps.round WHERE rps.side IN ('ct', 't') GROUP BY rps.match_id, rps.round, rps.side), st AS (SELECT ros.match_id AS match_id, ros.round AS round, SUM(CASE WHEN ros.side = 'ct' THEN ros.n ELSE 0 END) AS ct_n, SUM(CASE WHEN ros.side = 't' THEN ros.n ELSE 0 END) AS t_n FROM ros GROUP BY ros.match_id, ros.round), tk AS (SELECT cnt.match_id AS match_id, cnt.round AS round, cnt.tick AS tick, MAX(CASE WHEN cnt.side = 'ct' THEN cnt.n END) AS ct_n, MAX(CASE WHEN cnt.side = 't' THEN cnt.n END) AS t_n FROM cnt JOIN rw ON rw.match_id = cnt.match_id AND rw.round = cnt.round GROUP BY cnt.match_id, cnt.round, cnt.tick), reach AS (SELECT match_id, round, ct_n, t_n FROM st UNION SELECT match_id, round, ct_n, t_n FROM tk), per AS (SELECT 'ct' AS side, reach.ct_n AS own, reach.t_n AS other, CASE WHEN rw.winner = 'ct' THEN 1 ELSE 0 END AS won FROM reach JOIN rw ON rw.match_id = reach.match_id AND rw.round = reach.round UNION ALL SELECT 't' AS side, reach.t_n AS own, reach.ct_n AS other, CASE WHEN rw.winner = 't' THEN 1 ELSE 0 END AS won FROM reach JOIN rw ON rw.match_id = reach.match_id AND rw.round = reach.round) SELECT per.side AS subject_key, CAST(per.own AS TEXT) || 'v' || CAST(per.other AS TEXT) AS dim, 1.0 * SUM(per.won) / COUNT(*) AS value, COUNT(*) AS rounds FROM per GROUP BY per.side, per.own, per.other`,
}

var mapStatExpr = func() map[string]string {
	out := map[string]string{}
	for name, raw := range mapStatRaw {
		e, err := store.ExpandMetricMacros(raw)
		if err != nil {
			panic(err)
		}
		out[name] = e
	}
	return out
}()

// mapStatFixtures is a small synthetic map: ready matches 601 and 602 on de_ancient,
// plus a parsing match on de_ancient (603) and a ready match on de_inferno (604), which
// must not count. Round 601/4 has no known winner, so it contributes nothing. Rosters are 2v2 except 601 round 1 (3 CT) and 602 round 1
// (1 T); the kill ticks and the freeze-end roster drive the XvY states (see TestMapXvY).
const mapStatFixtures = `
INSERT INTO matches (id, path, sha256, size, map, tick_rate, duration_ticks, status) VALUES
 (601, '/seed/a601.dem', 'a601', 1, 'de_ancient', 64.0, 10640, 'ready'),
 (602, '/seed/a602.dem', 'a602', 1, 'de_ancient', 64.0, 3280, 'ready'),
 (603, '/seed/a603.dem', 'a603', 1, 'de_ancient', 64.0, 640, 'parsing'),
 (604, '/seed/a604.dem', 'a604', 1, 'de_inferno', 64.0, 640, 'ready');
INSERT INTO rounds (match_id, number, winner, reason, start_tick, win_tick) VALUES
 (601, 1, 'ct', 'elimination', 1000, 3000),
 (601, 2, 't', 'bomb_exploded', 4000, 4640),
 (601, 3, 't', 'elimination', 6000, 9000),
 (601, 4, '', '', 10000, 10640),
 (602, 1, 'ct', 'time', 0, 1280),
 (602, 2, 't', 'elimination', 2000, 3280),
 (603, 1, 'ct', 'elimination', 0, 640),
 (604, 1, 't', 'elimination', 0, 640);
INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES
 (601, 1, 'ct', 'pistol', 'ct'), (601, 1, 't', 'pistol', 't'),
 (601, 2, 'ct', 'eco', 'ct'), (601, 2, 't', 'full', 't'),
 (601, 3, 'ct', 'force', 'ct'), (601, 3, 't', 'eco', 't'),
 (601, 4, 'ct', 'pistol', 'ct'), (601, 4, 't', 'pistol', 't'),
 (602, 1, 'ct', 'pistol', 'ct'), (602, 1, 't', 'pistol', 't'),
 (602, 2, 'ct', 'full', 'ct'), (602, 2, 't', 'pistol', 't'),
 (603, 1, 'ct', 'pistol', 'ct'), (603, 1, 't', 'pistol', 't'),
 (604, 1, 'ct', 'pistol', 'ct'), (604, 1, 't', 'pistol', 't');
INSERT INTO round_player_sides (match_id, round, steam_id, side, team) VALUES
 (601, 1, 'c1', 'ct', 'ct'), (601, 1, 'c2', 'ct', 'ct'), (601, 1, 'c3', 'ct', 'ct'), (601, 1, 't1', 't', 't'), (601, 1, 't2', 't', 't'),
 (601, 2, 'c1', 'ct', 'ct'), (601, 2, 'c2', 'ct', 'ct'), (601, 2, 't1', 't', 't'), (601, 2, 't2', 't', 't'),
 (601, 3, 'c1', 'ct', 'ct'), (601, 3, 'c2', 'ct', 'ct'), (601, 3, 't1', 't', 't'), (601, 3, 't2', 't', 't'),
 (602, 1, 'c1', 'ct', 'ct'), (602, 1, 'c2', 'ct', 'ct'), (602, 1, 't1', 't', 't'),
 (602, 2, 'c1', 'ct', 'ct'), (602, 2, 't1', 't', 't'), (602, 2, 't2', 't', 't'),
 (603, 1, 'c1', 'ct', 'ct'), (603, 1, 't1', 't', 't'),
 (604, 1, 'c1', 'ct', 'ct'), (604, 1, 't1', 't', 't');
INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, site, post_match) VALUES
 (601, 1, 1500, 1, 'kill', 't1', 'c1', '', 0),
 (601, 2, 2000, 1, 'kill', 'c2', 't1', '', 0),
 (601, 3, 2500, 1, 'kill', 'c3', 't2', '', 0),
 (601, 4, 7000, 3, 'kill', 't1', 'c1', '', 0),
 (601, 5, 8000, 3, 'kill', 'c2', 't1', '', 0),
 (601, 6, 8500, 3, 'kill', 't2', 'c2', '', 0),
 (601, 7, 4200, 2, 'bomb_plant', '', '', 'A', 0),
 (601, 8, 6500, 3, 'bomb_plant', '', '', 'B', 0),
 (601, 9, 1200, 1, 'bomb_plant', '', '', 'B', 1),
 (601, 10, 10200, 4, 'bomb_plant', '', '', 'B', 0),
 (601, 11, 6600, 3, 'bomb_plant', '', '', '', 0),
 (601, 12, 1200, 1, 'bomb_plant', '', '', 'A', 0),
 (601, 13, 2000, 1, 'bomb_defuse', 'c1', '', 'A', 0),
 (601, 14, 2100, 3, 'bomb_defuse', 'c2', '', 'B', 1),
 (602, 1, 2500, 2, 'kill', 't1', 'c1', '', 0),
 (602, 2, 2400, 2, 'bomb_plant', '', '', 'A', 0),
 (602, 3, 100, 1, 'bomb_plant', '', '', '', 0),
 (603, 1, 300, 1, 'kill', 'c1', 't1', '', 0),
 (603, 2, 400, 1, 'bomb_plant', '', '', 'B', 0),
 (604, 1, 300, 1, 'kill', 'c1', 't1', '', 0),
 (604, 2, 400, 1, 'bomb_plant', '', '', 'B', 0);
UPDATE rounds SET round_end_tick = COALESCE((SELECT MIN(n.start_tick) FROM rounds n WHERE n.match_id = rounds.match_id AND n.start_tick > rounds.start_tick) - 1, (SELECT m.duration_ticks FROM matches m WHERE m.id = rounds.match_id), 0);
` + fixtureVerdictSQL

// mapStatRows runs a stored map statistic for one official map through the same
// statement path the map read uses (bind :map_name only) and returns its rows.
func mapStatRows(t *testing.T, st *store.Store, name, mapName string) []store.RawMetricRow {
	t.Helper()
	// The seeded run form, read from the metrics row, so the test runs what the app seeds.
	seeded, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 1, 5000)
	if err != nil || len(seeded.Rows) != 1 {
		t.Fatalf("seeded %s: rows=%d err=%v", name, len(seeded.Rows), err)
	}
	expr := seeded.Rows[0][0].(string)
	if _, perr, err := CheckRawSave(st, expr); err != nil || perr != nil {
		t.Fatalf("%s save gate: perr=%v err=%v", name, perr, err)
	}
	res, err := st.QueryMetric(t.Context(), expr, []any{sql.Named("map_name", mapName)})
	if err != nil {
		t.Fatalf("run %s on %s: %v", name, mapName, err)
	}
	rows, err := rawResultRows(res)
	if err != nil {
		t.Fatalf("result %s: %v", name, err)
	}
	return rows
}

// mapStatExpect is one expected row: value, and the extra denominator (or count) in row_json.
type mapStatExpect struct {
	value float64
	extra map[string]float64
}

// checkMapRows matches rows against want keyed by subject|dim, with exact row count.
func checkMapRows(t *testing.T, name string, rows []store.RawMetricRow, want map[string]mapStatExpect) {
	t.Helper()
	if len(rows) != len(want) {
		t.Errorf("%s: %d rows, want %d (%+v)", name, len(rows), len(want), rows)
	}
	for _, r := range rows {
		key := r.SubjectKey + "|" + r.Dim
		w, ok := want[key]
		if !ok {
			t.Errorf("%s: unexpected row %q (%+v)", name, key, r)
			continue
		}
		got := rawValue(r)
		if math.IsNaN(got) || math.Abs(got-w.value) > 1e-9 {
			t.Errorf("%s[%s] value = %v, want %v", name, key, got, w.value)
		}
		var extra map[string]float64
		if r.RowJSON != "" {
			if err := json.Unmarshal([]byte(r.RowJSON), &extra); err != nil {
				t.Fatalf("%s[%s] row_json %q: %v", name, key, r.RowJSON, err)
			}
		}
		for k, v := range w.extra {
			if extra[k] != v {
				t.Errorf("%s[%s] %s = %v, want %v", name, key, k, extra[k], v)
			}
		}
	}
}

// TestMapStatsRoundsAndWins: the statistics count the counted rounds
// (known winner) of ready matches on the bound map only: 601 and 602 on de_ancient, never
// the parsing match 603 or the de_inferno match 604.
func TestMapStatsRoundsAndWins(t *testing.T) {
	st := seededStoreWith(t, mapStatFixtures)
	rows := mapStatRows(t, st, "map_rounds", "de_ancient")
	checkMapRows(t, "map_rounds", rows, map[string]mapStatExpect{"|": {value: 5}})

	checkMapRows(t, "map_round_win_pct", mapStatRows(t, st, "map_round_win_pct", "de_ancient"), map[string]mapStatExpect{
		"|ct": {value: 0.4, extra: map[string]float64{"rounds": 5}},
		"|t":  {value: 0.6, extra: map[string]float64{"rounds": 5}},
	})
	// Role (both sides of each counted round pool, the rank pistol<eco<hero<force<full):
	// 601 r1 pistol v pistol (even, CT won), 601 r2 eco v full (CT underdog, T won),
	// 601 r3 force v eco (CT favorite, T won), 602 r1 pistol v pistol (even, CT won),
	// 602 r2 full v pistol (CT favorite, T won). Even: 2 of 4 side-rounds won; underdog:
	// 2 of 3 (601 r2 CT lost, 601 r3 T won, 602 r2 T won); favorite: 1 of 3.
	checkMapRows(t, "map_role_win_pct", mapStatRows(t, st, "map_role_win_pct", "de_ancient"), map[string]mapStatExpect{
		"|favorite": {value: 1.0 / 3, extra: map[string]float64{"rounds": 3}},
		"|underdog": {value: 2.0 / 3, extra: map[string]float64{"rounds": 3}},
		"|even":     {value: 0.5, extra: map[string]float64{"rounds": 4}},
	})
	checkMapRows(t, "map_buy_class_win_pct", mapStatRows(t, st, "map_buy_class_win_pct", "de_ancient"), map[string]mapStatExpect{
		"|ct:pistol": {value: 1, extra: map[string]float64{"rounds": 2}},
		"|t:pistol":  {value: 1.0 / 3, extra: map[string]float64{"rounds": 3}},
		"|ct:eco":    {value: 0, extra: map[string]float64{"rounds": 1}},
		"|t:full":    {value: 1, extra: map[string]float64{"rounds": 1}},
		"|ct:force":  {value: 0, extra: map[string]float64{"rounds": 1}},
		"|t:eco":     {value: 1, extra: map[string]float64{"rounds": 1}},
		"|ct:full":   {value: 0, extra: map[string]float64{"rounds": 1}},
	})
	checkMapRows(t, "map_round_end_reasons", mapStatRows(t, st, "map_round_end_reasons", "de_ancient"), map[string]mapStatExpect{
		"|elimination":   {value: 0.6, extra: map[string]float64{"n": 3, "total": 5}},
		"|bomb_exploded": {value: 0.2, extra: map[string]float64{"n": 1, "total": 5}},
		"|time":          {value: 0.2, extra: map[string]float64{"n": 1, "total": 5}},
	})
	// Plants: 601 r1 A, 601 r2 A, 601 r3 B, 602 r2 A count; the post-match (601 r1 B), unknown-winner
	// (601 r4 B) and no-site (601 r3, 602 r1) plants do not.
	checkMapRows(t, "map_bomb_plant_sites", mapStatRows(t, st, "map_bomb_plant_sites", "de_ancient"), map[string]mapStatExpect{
		"|A": {value: 3.0 / 4, extra: map[string]float64{"n": 3, "total": 4}},
		"|B": {value: 1.0 / 4, extra: map[string]float64{"n": 1, "total": 4}},
	})
	// Defuse: a planted round (counted, a live plant with a site) whose bomb a live defuse
	// ended. 601 r1 is the one defused plant at A (of the three A plants). The post-match defuse
	// at 601 r3 (B, planted there) does not count, so B has none.
	checkMapRows(t, "map_bomb_defuse_pct", mapStatRows(t, st, "map_bomb_defuse_pct", "de_ancient"), map[string]mapStatExpect{
		"|A": {value: 1.0 / 3, extra: map[string]float64{"n": 1, "rounds": 3}},
		"|B": {value: 0, extra: map[string]float64{"n": 0, "rounds": 1}},
	})
	// Round seconds run from a round's start to the next round's start (the last
	// round of a match to its end): 601 r1 3000, r2 2000, r3 4000 (r4 unknown, not
	// counted), 602 r1 2000, r2 1280 ticks at 64 per second.
	want := (3000.0 + 2000 + 4000 + 2000 + 1280) / 64 / 5
	checkMapRows(t, "map_avg_round_seconds", mapStatRows(t, st, "map_avg_round_seconds", "de_ancient"), map[string]mapStatExpect{
		"|": {value: want, extra: map[string]float64{"rounds": 5}},
	})
	// An official map with no ready match has no rows.
	if rows := mapStatRows(t, st, "map_round_win_pct", "de_nuke"); len(rows) != 0 {
		t.Errorf("de_nuke (no matches) served %d rows, want 0", len(rows))
	}
}

// TestMapXvY pins the XvY reach semantics. Round 601/1 (CT 3 v T 2 at start, CT won)
// reaches 3v2, 2v2 (kill at 1500), 2v1 (2000), 2v0 (2500). Round 601/2 (T won) reaches 2v2
// only. Round 601/3 (T won) reaches 2v2, 1v2, 1v1, 0v1. Round 602/1 (CT won) reaches 2v1 only.
// Round 602/2 (T won) reaches 1v2, 0v2.
func TestMapXvY(t *testing.T) {
	st := seededStoreWith(t, mapStatFixtures)
	rows := mapStatRows(t, st, "map_xvy_win_pct", "de_ancient")
	ct := func(v float64, n float64) mapStatExpect {
		return mapStatExpect{value: v, extra: map[string]float64{"rounds": n}}
	}
	checkMapRows(t, "map_xvy_win_pct", rows, map[string]mapStatExpect{
		"ct|3v2": ct(1, 1),
		"ct|2v2": ct(1.0/3, 3),
		"ct|2v1": ct(1, 2),
		"ct|2v0": ct(1, 1),
		"ct|1v2": ct(0, 2),
		"ct|1v1": ct(0, 1),
		"ct|0v1": ct(0, 1),
		"ct|0v2": ct(0, 1),
		"t|2v3":  ct(0, 1),
		"t|2v2":  ct(2.0/3, 3),
		"t|1v2":  ct(0, 2),
		"t|0v2":  ct(0, 1),
		"t|2v1":  ct(1, 2),
		"t|1v1":  ct(1, 1),
		"t|1v0":  ct(1, 1),
		"t|2v0":  ct(1, 1),
	})
}

// TestMapStatsRowExtrasReadBack: a map read carries each row's extra columns (row_json), the
// denominators a map panel shows beside its value.
func TestMapStatsRowExtrasReadBack(t *testing.T) {
	st := seededStoreWith(t, mapStatFixtures)
	InstallReadGate(st)
	id := lazyMetricID(t, st, "map_round_win_pct")
	rows, err := st.GetMetricValuesForMap("de_ancient", []int64{id})
	if err != nil {
		t.Fatalf("GetMetricValuesForMap: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("map_round_win_pct: %d rows, want 2", len(rows))
	}
	for _, r := range rows {
		var extra map[string]float64
		if err := json.Unmarshal([]byte(r.RowJSON), &extra); err != nil {
			t.Fatalf("row %q row_json %q: %v", r.Dim, r.RowJSON, err)
		}
		if extra["rounds"] != 5 {
			t.Errorf("row %q rounds = %v, want 5", r.Dim, extra["rounds"])
		}
	}
}
