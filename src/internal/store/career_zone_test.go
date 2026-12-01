package store

import (
	"context"
	"database/sql"
	"testing"
)

// TestCareerZoneKillsAreMapQualified: the career zone rows are partitioned by 'map|zone', so
// two maps that each have an 'A Site' zone give two rows for one player, one per map, and
// each carries only its own map's kill. Without the map in the dim the rows merged into one.
func TestCareerZoneKillsAreMapQualified(t *testing.T) {
	s := openROFileStore(t)
	const steam = "76561198000000001"

	// One zone per map, both labelled 'A Site': mirage's centre at the origin, dust2's at x = 1000.
	// No hulls, so each kill is placed at the nearest zone centre of its own map.
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO map_zones (map, zone_id, place, label, x, y, z, cx, cy, cz) VALUES
		('de_mirage', 0, 'a_site', 'A Site', 0, 0, 0, 0, 0, 0),
		('de_dust2', 0, 'a_site', 'A Site', 1000, 0, 0, 1000, 0, 0)`)
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES
		(1, 'mirage.dem', 'sha-mirage', 1024, 'de_mirage', 'ready', 0),
		(2, 'dust2.dem', 'sha-dust2', 1024, 'de_dust2', 'ready', 0)`)
	// The player kills once on each map, the killer standing at that map's A Site.
	exec(`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
		(1, 1, 100, 'kill', ?, 'V1', 5, 0, 0, 5, 0, 0),
		(2, 1, 100, 'kill', ?, 'V2', 1005, 0, 0, 1005, 0, 0)`, steam, steam)

	var expr string
	if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = 'career_zone_kills'`).Scan(&expr); err != nil {
		t.Fatalf("read career_zone_kills: %v", err)
	}
	res, err := s.QueryMetric(context.Background(), expr, []any{sql.Named("steam_id", steam)})
	if err != nil {
		t.Fatalf("run career_zone_kills: %v", err)
	}
	got := map[string]any{}
	for _, r := range res.Rows {
		got[r[1].(string)] = r[2]
	}
	if len(got) != 2 {
		t.Fatalf("zone rows = %v, want one row per map (de_dust2|A Site and de_mirage|A Site)", got)
	}
	for _, dim := range []string{"de_mirage|A Site", "de_dust2|A Site"} {
		if v, ok := got[dim]; !ok || v != int64(1) {
			t.Errorf("%s = %v (present %v), want 1", dim, v, ok)
		}
	}
}
