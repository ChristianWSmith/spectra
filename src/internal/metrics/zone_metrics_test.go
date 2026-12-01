package metrics

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneSubject is the player whose kills and deaths the zone seeds count.
const zoneSubject = "76561198000000001"

// seedZoneFixture writes one match on de_test with three zones and the events
// below. Zone 0 (Bombsite A) has a box hull x, y, z in [-50, 50]; zone 1
// (Middle) has no hull; zone 2 (Long Jump) has a prism hull over x >= 2000,
// y >= 0, x + y <= 2010, z in [0, 100]. Kill events are counted by the
// killer's position (apos_*), death events by the victim's (pos_*).
//
//	seq  attacker victim  pos (victim side)  apos (killer side)
//	1    S       V1      (990, 0, 0)        (10, 5, 0)     kill: Bombsite A (killer in box)
//	2    S       V2      (10, 5, 0)         (990, 0, 0)    kill: Middle (nearest origin)
//	3    S       V3      NULL               NULL           kill: unplaced
//	4    O       S       (5, 0, 0)          (0, 0, 0)      death: Bombsite A (victim in box); other killer excluded from kills
//	5    V5      S       (1010, 0, 0)       (0, 0, 0)      death: Middle (nearest origin)
//	6    S       V6      (0, 0, 0)          (2001, 5, 50)  kill: Long Jump (inside prism)
//	7    S       V7      (0, 0, 0)          (2009, 5, 50)  kill: Long Jump (outside prism, nearest origin)
//	8    V8      S       (2001, 5, 50)      (0, 0, 0)      death: Long Jump (victim inside prism)
//
// S is zoneSubject. Expected: zone_kills {Bombsite A 1, Middle 1, Long Jump 2,
// unplaced 1}; zone_deaths {Bombsite A 1, Middle 1, Long Jump 1}.
func seedZoneFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'zone.dem', 'zone-sha', 1024, 'de_test', 'ready', 0)`)
	exec(`INSERT INTO map_zones (map, zone_id, place, label, x, y, z, cx, cy, cz) VALUES
		('de_test', 0, 'bombsite_a', 'Bombsite A', 0, 0, 0, 0, 0, 0),
		('de_test', 1, 'mid', 'Middle', 1000, 0, 0, 1000, 0, 0),
		('de_test', 2, 'long', 'Long Jump', 2000, 0, 0, 2003.3333333333, 3.3333333333, 50)`)
	exec(`INSERT INTO map_zone_planes (map, zone_id, plane, nx, ny, nz, d) VALUES
		('de_test', 0, 0, 1, 0, 0, 50), ('de_test', 0, 1, -1, 0, 0, 50),
		('de_test', 0, 2, 0, 1, 0, 50), ('de_test', 0, 3, 0, -1, 0, 50),
		('de_test', 0, 4, 0, 0, 1, 50), ('de_test', 0, 5, 0, 0, -1, 50),
		('de_test', 2, 0, -1, 0, 0, -2000), ('de_test', 2, 1, 0, -1, 0, 0),
		('de_test', 2, 2, 0.7071067811865476, 0.7071067811865476, 0, 1421.3203435596426),
		('de_test', 2, 3, 0, 0, 1, 100), ('de_test', 2, 4, 0, 0, -1, 0)`)
	exec(`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
		(1, 1, 100, 'kill', ?, 'V1', 990, 0, 0, 10, 5, 0),
		(1, 2, 200, 'kill', ?, 'V2', 10, 5, 0, 990, 0, 0),
		(1, 3, 300, 'kill', ?, 'V3', NULL, NULL, NULL, NULL, NULL, NULL),
		(1, 4, 400, 'kill', '76561198000000002', ?, 5, 0, 0, 0, 0, 0),
		(1, 5, 500, 'kill', 'V5', ?, 1010, 0, 0, 0, 0, 0),
		(1, 6, 600, 'kill', ?, 'V6', 0, 0, 0, 2001, 5, 50),
		(1, 7, 700, 'kill', ?, 'V7', 0, 0, 0, 2009, 5, 50),
		(1, 8, 800, 'kill', 'V8', ?, 2001, 5, 50, 0, 0, 0)`,
		zoneSubject, zoneSubject, zoneSubject, zoneSubject, zoneSubject, zoneSubject, zoneSubject, zoneSubject)
}

// runZoneSeed runs one seeded builtin's stored expr for the subject through
// the raw path: the gate with the binds a steam scope supplies, then the
// read-only run with :steam_id bound, then the reserved-column read.
func runZoneSeed(t *testing.T, st *store.Store, name string) map[string]float64 {
	t.Helper()
	return runZoneSeedFor(t, st, name, zoneSubject)
}

// runZoneSeedFor is runZoneSeed for an explicit subject.
func runZoneSeedFor(t *testing.T, st *store.Store, name, subject string) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 5, 5000)
	if err != nil {
		t.Fatalf("read %s expr: %v", name, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("%s: %d stored rows, want 1", name, len(res.Rows))
	}
	expr := res.Rows[0][0].(string)
	scope := store.RawScope{SteamID: subject}
	g, gperr, err := GateSQL(expr, rawExists(st), rawSuppliedFor(scope))
	if err != nil {
		t.Fatalf("gate %s: %v", name, err)
	}
	if gperr != nil {
		t.Fatalf("gate %s: %s", name, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		if b == rawBindSteam {
			args = append(args, sql.Named("steam_id", subject))
		}
	}
	out, err := st.QueryMetric(t.Context(), expr, args)
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	rows, err := rawResultRows(out)
	if err != nil {
		t.Fatalf("result %s: %v", name, err)
	}
	got := map[string]float64{}
	for _, r := range rows {
		if r.Value == nil {
			t.Fatalf("%s dim %q: NULL value", name, r.Dim)
		}
		got[r.Dim] = *r.Value
	}
	return got
}

// zoneLabels strips the map from each career zone dim ('map|zone', the zone rows are
// partitioned by map and zone), so the placement cases compare zone labels. The map
// qualifier itself is pinned by TestCareerZoneDimsAreMapQualified.
func zoneLabels(dims map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for dim, v := range dims {
		_, label, _ := strings.Cut(dim, "|")
		out[label] += v
	}
	return out
}

// TestCareerZoneDimsAreMapQualified: the career zone dim is 'map|zone', so a zone that
// shares its label with a zone on another map (both 'Bombsite A') stays two rows.
func TestCareerZoneDimsAreMapQualified(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zone.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedZoneFixture(t, path)

	wantKills := map[string]float64{"de_test|Bombsite A": 1, "de_test|Middle": 1, "de_test|Long Jump": 2, "de_test|unplaced": 1}
	if got := runZoneSeed(t, st, "career_zone_kills"); !sameDims(got, wantKills) {
		t.Errorf("zone_kills = %v, want %v", got, wantKills)
	}
	wantDeaths := map[string]float64{"de_test|Bombsite A": 1, "de_test|Middle": 1, "de_test|Long Jump": 1}
	if got := runZoneSeed(t, st, "career_zone_deaths"); !sameDims(got, wantDeaths) {
		t.Errorf("zone_deaths = %v, want %v", got, wantDeaths)
	}
}

func TestZoneKillsAndDeathsByHullThenNearestOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zone.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedZoneFixture(t, path)

	wantKills := map[string]float64{"Bombsite A": 1, "Middle": 1, "Long Jump": 2, "unplaced": 1}
	if got := zoneLabels(runZoneSeed(t, st, "career_zone_kills")); !sameDims(got, wantKills) {
		t.Errorf("zone_kills = %v, want %v", got, wantKills)
	}
	wantDeaths := map[string]float64{"Bombsite A": 1, "Middle": 1, "Long Jump": 1}
	if got := zoneLabels(runZoneSeed(t, st, "career_zone_deaths")); !sameDims(got, wantDeaths) {
		t.Errorf("zone_deaths = %v, want %v", got, wantDeaths)
	}
}

// TestZoneKillsUseKillerDeathsUseVictim: the kill at seq 1 has its killer
// inside Bombsite A and its victim far away, near Middle. zone_kills must
// place it by the killer, zone_deaths by the victim, so the victim-side
// position never counts for kills and the killer-side never for deaths.
func TestZoneKillsUseKillerDeathsUseVictim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zone.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedZoneFixture(t, path)

	// Seq 1 is the only kill of the subject whose killer is in the box and
	// whose victim is near Middle; the kill metric must see Bombsite A and
	// not Middle for it.
	kills := zoneLabels(runZoneSeed(t, st, "career_zone_kills"))
	if kills["Bombsite A"] != 1 {
		t.Errorf("zone_kills Bombsite A = %v, want 1 (killer position)", kills["Bombsite A"])
	}
	// Seq 2 is the mirror case: killer near Middle, victim inside the box.
	// A victim-side placement would count it in Bombsite A for kills.
	if kills["Middle"] != 1 {
		t.Errorf("zone_kills Middle = %v, want 1 (killer position)", kills["Middle"])
	}
	// Deaths: seq 4 has the victim inside the box while its killer is
	// elsewhere (the other player's kill); seq 5 has the victim at Middle
	// with its killer at the origin. Only victim positions count.
	deaths := zoneLabels(runZoneSeed(t, st, "career_zone_deaths"))
	if deaths["Bombsite A"] != 1 || deaths["Middle"] != 1 {
		t.Errorf("zone_deaths = %v, want Bombsite A 1 and Middle 1 (victim position)", deaths)
	}
}

// TestZoneNoHullFallsBackToNearestOrigin: a map whose zones have no hulls
// places every event by the nearest centroid, which for a zone with no hull
// is its origin, and an event with no position stays unplaced. Its own subject, so the de_test fixture does not count here.
func TestZoneNoHullFallsBackToNearestOrigin(t *testing.T) {
	const subject = "76561198000000009"
	path := filepath.Join(t.TempDir(), "nohull.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{
		`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'nohull.dem', 'nohull-sha', 1024, 'de_nohull', 'ready', 0)`,
		`INSERT INTO map_zones (map, zone_id, place, label, x, y, z, cx, cy, cz) VALUES ('de_nohull', 0, 'only', 'Only', 0, 0, 0, 0, 0, 0), ('de_nohull', 1, 'far', 'Far', 5000, 0, 0, 5000, 0, 0)`,
		`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
			(1, 1, 100, 'kill', '` + subject + `', 'V1', 0, 0, 0, 100, 0, 0),
			(1, 2, 200, 'kill', '` + subject + `', 'V2', 0, 0, 0, 4000, 0, 0),
			(1, 3, 300, 'kill', '` + subject + `', 'V3', NULL, NULL, NULL, NULL, NULL, NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	got := zoneLabels(runZoneSeedFor(t, st, "career_zone_kills", subject))
	want := map[string]float64{"Only": 1, "Far": 1, "unplaced": 1}
	if !sameDims(got, want) {
		t.Errorf("zone_kills without hulls = %v, want %v", got, want)
	}
}

// TestZoneOverlapPicksNearestCentroid: two hulls overlap and the kill's
// killer sits inside both. Alpha's origin is nearer the killer, but Bravo's
// hull centre is nearer, so the event belongs to Bravo. Origins are only
// label points; overlap is decided by the hull centres.
//
//	zone   origin       hull x-range   centroid
//	Alpha  (100, 0, 0)  [-400, 200]    (-100, 0, 0)
//	Bravo  (-50, 0, 0)  [-100, 400]    (150, 0, 0)
//
// The killer is at (50, 0, 0): origin distances 2500 (Alpha) vs 10000
// (Bravo), centroid distances 22500 (Alpha) vs 10000 (Bravo).
func TestZoneOverlapPicksNearestCentroid(t *testing.T) {
	const subject = "76561198000000011"
	path := filepath.Join(t.TempDir(), "overlap.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{
		`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'overlap.dem', 'overlap-sha', 1024, 'de_overlap', 'ready', 0)`,
		`INSERT INTO map_zones (map, zone_id, place, label, x, y, z, cx, cy, cz) VALUES
			('de_overlap', 0, 'alpha', 'Alpha', 100, 0, 0, -100, 0, 0),
			('de_overlap', 1, 'bravo', 'Bravo', -50, 0, 0, 150, 0, 0)`,
		`INSERT INTO map_zone_planes (map, zone_id, plane, nx, ny, nz, d) VALUES
			('de_overlap', 0, 0, 1, 0, 0, 200), ('de_overlap', 0, 1, -1, 0, 0, 400),
			('de_overlap', 0, 2, 0, 1, 0, 100), ('de_overlap', 0, 3, 0, -1, 0, 100),
			('de_overlap', 0, 4, 0, 0, 1, 100), ('de_overlap', 0, 5, 0, 0, -1, 100),
			('de_overlap', 1, 0, 1, 0, 0, 400), ('de_overlap', 1, 1, -1, 0, 0, 100),
			('de_overlap', 1, 2, 0, 1, 0, 100), ('de_overlap', 1, 3, 0, -1, 0, 100),
			('de_overlap', 1, 4, 0, 0, 1, 100), ('de_overlap', 1, 5, 0, 0, -1, 100)`,
		`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
			(1, 1, 100, 'kill', '` + subject + `', 'V1', 0, 0, 0, 50, 0, 0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	got := zoneLabels(runZoneSeedFor(t, st, "career_zone_kills", subject))
	want := map[string]float64{"Bravo": 1}
	if !sameDims(got, want) {
		t.Errorf("zone_kills with overlapping hulls = %v, want %v (nearest centroid, not origin)", got, want)
	}
}

// sameDims reports whether got and want hold the same dims with equal values.
func sameDims(got, want map[string]float64) bool {
	if len(got) != len(want) {
		return false
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			return false
		}
	}
	return true
}

// TestZoneWholeMapFallback: a map with no map_zones rows is one "Whole map"
// zone. Each positioned kill and death lands there, and an event with no
// position stays unplaced. Its own map and subject, so no zone rows leak in.
func TestZoneWholeMapFallback(t *testing.T) {
	const subject = "76561198000000021"
	path := filepath.Join(t.TempDir(), "wholemap.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{
		`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (1, 'vertigo.dem', 'vertigo-sha', 1024, 'de_vertigo', 'ready', 0)`,
		`INSERT INTO events (match_id, seq, tick, kind, attacker, victim, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z) VALUES
			(1, 1, 100, 'kill', '` + subject + `', 'V1', NULL, NULL, NULL, 10, 5, 0),
			(1, 2, 200, 'kill', '` + subject + `', 'V2', NULL, NULL, NULL, NULL, NULL, NULL),
			(1, 3, 300, 'kill', 'O1', '` + subject + `', 5, 0, 0, NULL, NULL, NULL),
			(1, 4, 400, 'kill', 'O2', '` + subject + `', NULL, NULL, NULL, NULL, NULL, NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	kills := zoneLabels(runZoneSeedFor(t, st, "career_zone_kills", subject))
	if want := map[string]float64{"Whole map": 1, "unplaced": 1}; !sameDims(kills, want) {
		t.Errorf("zone_kills on a zoneless map = %v, want %v", kills, want)
	}
	deaths := zoneLabels(runZoneSeedFor(t, st, "career_zone_deaths", subject))
	if want := map[string]float64{"Whole map": 1, "unplaced": 1}; !sameDims(deaths, want) {
		t.Errorf("zone_deaths on a zoneless map = %v, want %v", deaths, want)
	}
}
