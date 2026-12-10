package metrics

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapScopeFixtures adds ready and not-ready matches on maps that are and are
// not official defuse maps, so the map enumeration has something to exclude.
const mapScopeFixtures = `
INSERT INTO matches (id, path, sha256, size, map, status) VALUES
 (90, '/seed/w90.dem', 'w90', 1, 'workshop/123456/de_x', 'ready'),
 (91, '/seed/cs91.dem', 'c91', 1, 'cs_office', 'ready'),
 (92, '/seed/mirage92.dem', 'm92', 1, 'de_mirage', 'parsing');
`

// TestRawScopesMapEnumeratesOfficialReadyMapsOnly: a :map_name metric runs one
// unit per official map with a ready match. A workshop map, a cs_ map and a
// map whose only match is not ready are never units.
func TestRawScopesMapEnumeratesOfficialReadyMapsOnly(t *testing.T) {
	st := seededStoreWith(t, mapScopeFixtures)
	scopes, err := RawScopes(st, []string{":map_name"})
	if err != nil {
		t.Fatalf("RawScopes: %v", err)
	}
	var got []string
	for _, sc := range scopes {
		if sc.MatchID != 0 || sc.SteamID != "" || sc.Round != 0 {
			t.Errorf("map unit %+v carries a match, steam or round key", sc)
		}
		got = append(got, sc.Map)
	}
	want := []string{"de_dust2", "de_inferno", "de_mirage"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("map units = %v, want %v", got, want)
	}
}

// TestCheckRawShapeMapBind: :map_name alone is a valid map-scoped shape; it
// refuses any combination with a match, steam, round or live bind.
func TestCheckRawShapeMapBind(t *testing.T) {
	if err := checkRawShape([]string{":map_name"}); err != nil {
		t.Fatalf(":map_name alone refused: %v", err)
	}
	for _, binds := range [][]string{
		{":map_name", ":steam_id"},
		{":map_name", ":match_id"},
		{":map_name", ":match_id", ":round"},
		{":map_name", ":map"},
		{":map_name", ":window", ":steam_id"},
	} {
		if err := checkRawShape(binds); err == nil {
			t.Errorf("checkRawShape(%v) accepted a map bind combined with another scope", binds)
		}
	}
}

// TestMapMetricSavesAndReadsPerMap: the builtin map_matches counts the ready
// matches of each official map, and the map read serves exactly that value.
func TestMapMetricSavesAndReadsPerMap(t *testing.T) {
	st := seededStoreWith(t, mapScopeFixtures)
	InstallReadGate(st)
	id := lazyMetricID(t, st, "map_matches")

	for _, name := range []string{"de_mirage", "de_dust2", "de_inferno"} {
		rows, err := st.GetMetricValuesForMap(name, []int64{id})
		if err != nil {
			t.Fatalf("GetMetricValuesForMap(%s): %v", name, err)
		}
		if len(rows) != 1 {
			t.Fatalf("%s: %d rows, want 1", name, len(rows))
		}
		want := lazyCount(t, st, `SELECT COUNT(*) FROM matches WHERE status = 'ready' AND map = ?`, name)
		if got := fmt.Sprint(*rows[0].Value); got != want {
			t.Errorf("%s: value %s, want %s", name, got, want)
		}
		if rows[0].SubjectKey != "" || rows[0].Dim != "" {
			t.Errorf("%s: subject %q dim %q, want both empty", name, rows[0].SubjectKey, rows[0].Dim)
		}
	}
	// A workshop or cs_ name is not a map unit: it has no rows.
	for _, name := range []string{"workshop/123456/de_x", "cs_office"} {
		rows, err := st.GetMetricValuesForMap(name, []int64{id})
		if err != nil {
			t.Fatalf("GetMetricValuesForMap(%s): %v", name, err)
		}
		if len(rows) != 0 {
			t.Errorf("%s served %d rows, want none", name, len(rows))
		}
	}
	// The career read never serves a map row.
	career, err := st.GetMetricValuesForPlayer("", []int64{id})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer: %v", err)
	}
	if len(career) != 0 {
		t.Errorf("career read served %d map rows, want 0", len(career))
	}
}

// TestMatchStatusChangeMarksOnlyItsMapUnitBehind: a match's status change
// (the ready count of its map moves) marks that match's map unit behind for a
// map-bound metric; another map's unit stays fresh.
func TestMatchStatusChangeMarksOnlyItsMapUnitBehind(t *testing.T) {
	st := seededStoreWith(t, mapScopeFixtures)
	InstallReadGate(st)
	id := lazyMetricID(t, st, "map_matches")
	for _, name := range []string{"de_mirage", "de_dust2"} {
		if _, err := st.GetMetricValuesForMap(name, []int64{id}); err != nil {
			t.Fatalf("compute %s: %v", name, err)
		}
	}
	m, err := st.GetMetricByName("map_matches")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	touched := []string{"matches"}
	fresh := func(name string) bool {
		ok, err := st.UnitFresh(m.ID, m.Version, touched, cfg.RuleVersion, store.RawScope{Map: name})
		if err != nil {
			t.Fatalf("UnitFresh(%s): %v", name, err)
		}
		return ok
	}
	if !fresh("de_mirage") || !fresh("de_dust2") {
		t.Fatalf("units not fresh after compute")
	}
	// Match 1 is on de_mirage: its status change touches that map only.
	if err := st.SetMatchStatus(1, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	if fresh("de_mirage") {
		t.Errorf("de_mirage unit still fresh after its match's status changed")
	}
	if !fresh("de_dust2") {
		t.Errorf("de_dust2 unit went behind on a de_mirage match's change")
	}
}

// TestMapMetricCoverageSettles: the library-wide coverage of a map-bound metric
// is behind until every official map with a ready match has its unit, then
// settles fresh. A map that is not official owes nothing.
func TestMapMetricCoverageSettles(t *testing.T) {
	st := seededStoreWith(t, mapScopeFixtures)
	InstallReadGate(st)
	id := lazyMetricID(t, st, "map_matches")
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	behind := func() bool {
		cov, err := st.MetricCoverage(cfg.RuleVersion)
		if err != nil {
			t.Fatalf("MetricCoverage: %v", err)
		}
		for _, c := range cov {
			if c.MetricID == id {
				return c.Behind
			}
		}
		t.Fatalf("map_matches missing from coverage")
		return false
	}
	if !behind() {
		t.Fatalf("coverage fresh before any map unit was computed")
	}
	for _, name := range []string{"de_mirage", "de_dust2", "de_inferno"} {
		if _, err := st.GetMetricValuesForMap(name, []int64{id}); err != nil {
			t.Fatalf("compute %s: %v", name, err)
		}
	}
	if behind() {
		t.Errorf("coverage still behind after every official map's unit was computed")
	}
}
