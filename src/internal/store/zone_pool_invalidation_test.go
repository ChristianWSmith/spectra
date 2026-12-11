package store

// The zone-set write hook's reach over the metric side: the career and map
// zone pools (which read no zone table themselves) are marked behind through
// their metric_deps edges, a pool that reads no zone table is not, and the
// bump is per metric rather than per unit — every map and every player reads
// behind, deliberately.

import (
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// liveRuleVersion is the analysis rule version a freshness read is judged
// against (the config's own stamp).
func liveRuleVersion(t *testing.T, s *Store) int {
	t.Helper()
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	return cfg.RuleVersion
}

// seedCareerFresh stores ONE fresh career row for steam on the named metric:
// the player's own unit reads fresh until something marks the metric behind.
func seedCareerFresh(t *testing.T, s *Store, name, steam string, live int) {
	t.Helper()
	m := mustGetMetric(t, s, name)
	one := 1.0
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{SteamID: steam},
		[]RawMetricRow{{SubjectKey: steam, Dim: "de_mirage|0", Value: &one}}); err != nil {
		t.Fatalf("ReplaceRawMetricValues(%s): %v", name, err)
	}
}

// seedMapFresh stores ONE fresh map unit row for mapName on the named metric.
func seedMapFresh(t *testing.T, s *Store, name, mapName string, live int) {
	t.Helper()
	m := mustGetMetric(t, s, name)
	one := 1.0
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{Map: mapName},
		[]RawMetricRow{{SubjectKey: mapName, Dim: mapName + "|0", Value: &one}}); err != nil {
		t.Fatalf("ReplaceRawMetricValues(%s): %v", name, err)
	}
}

// careerFreshRows counts the named metric's fresh career rows for steam:
// 0 means that player's unit reads behind.
func careerFreshRows(t *testing.T, s *Store, name, steam string, live int) int {
	t.Helper()
	got, err := s.MetricFreshForPlayer(steam, live)
	if err != nil {
		t.Fatalf("MetricFreshForPlayer: %v", err)
	}
	return got[mustGetMetric(t, s, name).ID]
}

// mapFreshRows counts the named metric's fresh map unit rows for mapName:
// 0 means that map's unit reads behind.
func mapFreshRows(t *testing.T, s *Store, name, mapName string, live int) int {
	t.Helper()
	got, err := s.MetricFreshForMap(mapName, live)
	if err != nil {
		t.Fatalf("MetricFreshForMap: %v", err)
	}
	return got[mustGetMetric(t, s, name).ID]
}

// mustGetMetric loads a stored metric by name.
func mustGetMetric(t *testing.T, s *Store, name string) models.MetricRow {
	t.Helper()
	m, err := s.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	return m
}

// selectZoneSet makes name the map's zone set (a user set created for it).
func selectZoneSet(t *testing.T, s *Store, mapName, name, zoneName string) int64 {
	t.Helper()
	made, err := s.SaveUserZoneSet(models.ZoneSet{Name: name, Map: mapName, Zones: []models.Zone{squareZone(zoneName)}})
	if err != nil {
		t.Fatalf("SaveUserZoneSet(%s): %v", name, err)
	}
	if err := s.SetActiveZoneSet(mapName, made.ID); err != nil {
		t.Fatalf("SetActiveZoneSet(%s): %v", name, err)
	}
	return made.ID
}

// TestZoneSetWriteMarksZonePoolsBehind pins the crux the zone freshness rests
// on: a zone-set write reaches the CAREER and MAP zone pools, which read no
// zone table themselves and are reached only through their metric_deps edges
// (bumpRuleAffectedMetrics → bumpMetricAndDependents). invalidateCareerValues
// skips them by their touched set, so this cascade is their ONLY invalidation
// route — a pool whose edges disappear reads stale zone numbers forever. A
// pool-shaped metric that reads no zone table stays fresh.
func TestZoneSetWriteMarksZonePoolsBehind(t *testing.T) {
	s := openMem(t)
	saveZoneMapMatch(t, s, "de_mirage", "sha-zone-pools")
	live := liveRuleVersion(t, s)

	seedCareerFresh(t, s, "career_zone_kills", "100", live)
	seedMapFresh(t, s, "map_zone_kills", "de_mirage", live)
	seedMapFresh(t, s, "map_zone_all_kills", "de_mirage", live)
	seedCareerFresh(t, s, "career_kills", "100", live)
	if n := careerFreshRows(t, s, "career_zone_kills", "100", live); n == 0 {
		t.Fatal("the career zone pool is not fresh before the write")
	}
	if n := mapFreshRows(t, s, "map_zone_kills", "de_mirage", live); n == 0 {
		t.Fatal("the map zone pool is not fresh before the write")
	}
	if n := mapFreshRows(t, s, "map_zone_all_kills", "de_mirage", live); n == 0 {
		t.Fatal("the all-players map zone pool is not fresh before the write")
	}

	selectZoneSet(t, s, "de_mirage", "pools", "P")

	if n := careerFreshRows(t, s, "career_zone_kills", "100", live); n != 0 {
		t.Errorf("career zone pool after a zone-set write = %d fresh rows, want 0 (behind)", n)
	}
	if n := mapFreshRows(t, s, "map_zone_kills", "de_mirage", live); n != 0 {
		t.Errorf("map zone pool after a zone-set write = %d fresh rows, want 0 (behind)", n)
	}
	if n := mapFreshRows(t, s, "map_zone_all_kills", "de_mirage", live); n != 0 {
		t.Errorf("all-players map zone pool after a zone-set write = %d fresh rows, want 0 (behind)", n)
	}
	if n := careerFreshRows(t, s, "career_kills", "100", live); n == 0 {
		t.Errorf("a pool that reads no zone table went behind: %d fresh rows", n)
	}
}

// TestZonePoolMetricsDependOnMatchZoneMetrics pins the dependency edges the
// invalidation cascade walks (deriveBuiltinDeps, run on every Open): every
// career and map zone pool references its match-grain twin — the metric a
// zone-set write roots, because its touched set holds event_zones. Lose an
// edge and that pool stops being marked behind.
func TestZonePoolMetricsDependOnMatchZoneMetrics(t *testing.T) {
	s := openMem(t)
	// The 15 zone kinds, each pooling its own match-grain twin; K/D pools
	// both of its inputs instead.
	kinds := []string{
		"presence", "kills", "deaths", "damage",
		"he_thrown", "he_det", "flash_thrown", "flash_det",
		"smoke_thrown", "smoke_det", "molotov_thrown", "molotov_det",
		"decoy_thrown", "decoy_det",
	}
	want := map[string][]string{}
	for _, k := range kinds {
		want["career_zone_"+k] = []string{"match_zone_" + k}
		want["map_zone_"+k] = []string{"match_zone_" + k}
		// The all-players map pools fold their OWN match-grain twins: the
		// subject already left the match rows, so the map pool only sums them.
		want["map_zone_all_"+k] = []string{"match_zone_all_" + k}
	}
	want["career_zone_kd"] = []string{"match_zone_kills", "match_zone_deaths"}
	want["map_zone_kd"] = []string{"match_zone_kills", "match_zone_deaths"}
	want["map_zone_all_kd"] = []string{"match_zone_all_kills", "match_zone_all_deaths"}
	if len(want) != 45 {
		t.Fatalf("the pool list holds %d metrics, want 45", len(want))
	}

	rows, err := s.db.Query(`SELECT m.name, IFNULL(d.dep_name, '') FROM metrics m
		LEFT JOIN metric_deps d ON d.metric_id = m.id
		WHERE m.origin = 'builtin' ORDER BY m.name, d.dep_name`)
	if err != nil {
		t.Fatalf("metric_deps: %v", err)
	}
	defer rows.Close()
	pools := map[string]bool{}
	got := map[string][]string{}
	for rows.Next() {
		var name, dep string
		if err := rows.Scan(&name, &dep); err != nil {
			t.Fatalf("metric_deps: %v", err)
		}
		if !strings.HasPrefix(name, "career_zone_") && !strings.HasPrefix(name, "map_zone_") {
			continue
		}
		pools[name] = true
		if dep != "" {
			got[name] = append(got[name], dep)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("metric_deps: %v", err)
	}
	for name := range pools {
		if _, ok := want[name]; !ok {
			t.Errorf("pool metric %s is not in the pinned edge list — add its edges here", name)
		}
	}
	for name, wantDeps := range want {
		if !pools[name] {
			t.Errorf("%s is missing from the metric catalog", name)
			continue
		}
		gotDeps := got[name]
		slices.Sort(gotDeps)
		slices.Sort(wantDeps)
		if !slices.Equal(gotDeps, wantDeps) {
			t.Errorf("%s depends on %v, want %v", name, gotDeps, wantDeps)
		}
	}
}

// TestZoneSetWriteMarksEveryMapAndPlayerBehind pins the INTENDED breadth of the
// metric bump. The fingerprint delete is map-scoped, but the version bump is
// per METRIC, not per unit: a zone-set edit on de_mirage marks the zone pools
// behind for every other map and every player too, and they recompute to the
// same values on their next read (the marks are lazy, and EnsureZoneLinks
// short-circuits on a matching fingerprint). Scoping the bump to units would
// add a second cascade path with its own bug surface, so narrowing it is a
// contract change — caught here rather than silently.
func TestZoneSetWriteMarksEveryMapAndPlayerBehind(t *testing.T) {
	s := openMem(t)
	saveZoneMapMatch(t, s, "de_mirage", "sha-zone-breadth-mirage")
	saveZoneMapMatch(t, s, "de_dust2", "sha-zone-breadth-dust2")
	live := liveRuleVersion(t, s)

	// Fresh units for the OTHER map and for the player, plus non-zone pools.
	seedCareerFresh(t, s, "career_zone_kills", "100", live)
	seedMapFresh(t, s, "map_zone_kills", "de_dust2", live)
	seedCareerFresh(t, s, "career_kills", "100", live)
	seedMapFresh(t, s, "map_matches", "de_dust2", live)

	selectZoneSet(t, s, "de_mirage", "breadth", "B")

	if n := careerFreshRows(t, s, "career_zone_kills", "100", live); n != 0 {
		t.Errorf("career zone pool after a zone-set write on another map = %d fresh rows, want 0", n)
	}
	if n := mapFreshRows(t, s, "map_zone_kills", "de_dust2", live); n != 0 {
		t.Errorf("the other map's zone pool = %d fresh rows, want 0 (the bump is per metric, not per unit)", n)
	}
	if n := careerFreshRows(t, s, "career_kills", "100", live); n == 0 {
		t.Errorf("a career pool reading no zone table went behind: %d fresh rows", n)
	}
	if n := mapFreshRows(t, s, "map_matches", "de_dust2", live); n == 0 {
		t.Errorf("a map pool reading no zone table went behind: %d fresh rows", n)
	}
}
