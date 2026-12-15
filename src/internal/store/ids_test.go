package store

import (
	"fmt"
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// idMax reads a table's highest id through the store's fenced read (the
// test reaches the table by name, so the name stays inside this file).
func idMax(t *testing.T, s *Store, table string) int64 {
	t.Helper()
	var id int64
	if err := s.queryRow(`SELECT COALESCE(MAX(id),0) FROM ` + table).Scan(&id); err != nil {
		t.Fatalf("MAX(id) on %s: %v", table, err)
	}
	return id
}

// idCreate makes one row on every table whose create takes an id from
// the allocator, and returns the id each create returned.
func idCreate(t *testing.T, s *Store, tag string) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}

	job, err := s.CreateJob("import", "/"+tag+".dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	ids["jobs"] = job

	match, err := s.CreateMatchRow("/"+tag+".dem", "sha-"+tag, 10)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	ids["matches"] = match

	q, err := s.SaveQuery("q-"+tag, "SELECT 1", "")
	if err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}
	ids["saved_queries"] = q.ID

	if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
		t.Fatalf("AppendQueryHistory: %v", err)
	}
	ids["query_history"] = idMax(t, s, "query_history")

	if _, err := s.SaveComponent("", "comp-"+tag, "<p/>", ComponentRefs{}); err != nil {
		t.Fatalf("SaveComponent: %v", err)
	}
	ids["components"] = idMax(t, s, "components")

	set, err := s.SaveUserZoneSet(models.ZoneSet{Name: "set-" + tag, Map: "de_mirage"})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	ids["zone_sets"] = set.ID

	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "m_" + tag, Title: tag, Origin: "user",
		Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	ids["metrics"] = m.ID
	return ids
}

// TestCreateIDsSeedAboveExistingRows pins the allocator's seed (plan 3.5
// step 8): after a restart the next ids sit above the rows the previous
// process stored, on every table a create mints an id for — so a restart
// never re-issues an id, whatever AUTOINCREMENT would have done with the
// tables' high-water mark.
func TestCreateIDsSeedAboveExistingRows(t *testing.T) {
	s, path := openFileStore(t)

	before := idCreate(t, s, "one")
	for _, table := range idTables {
		if got, want := idMax(t, s, table), before[table]; got != want {
			t.Errorf("%s: MAX(id) = %d, want the create's id %d", table, got, want)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	after := idCreate(t, reopened, "two")
	for _, table := range idTables {
		if after[table] <= before[table] {
			t.Errorf("%s: id after restart = %d, want > %d (the seed must sit above the stored rows)",
				table, after[table], before[table])
		}
	}
}

// TestConcurrentCreateIDsAreDistinct hands ids out from several
// goroutines at once: the allocator's mutex is what keeps two creates
// from receiving the same id (run under -race).
func TestConcurrentCreateIDsAreDistinct(t *testing.T) {
	s := openMem(t)
	const goroutines, each = 8, 5
	var (
		mu   sync.Mutex
		seen = map[int64]bool{}
	)
	var wait sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wait.Add(1)
		go func(g int) {
			defer wait.Done()
			for i := 0; i < each; i++ {
				id, err := s.CreateJob("import", fmt.Sprintf("/g%d-%d.dem", g, i))
				if err != nil {
					t.Errorf("CreateJob: %v", err)
					return
				}
				mu.Lock()
				if seen[id] {
					t.Errorf("job id %d handed out twice", id)
				}
				seen[id] = true
				mu.Unlock()
			}
		}(g)
	}
	wait.Wait()
	if len(seen) != goroutines*each {
		t.Fatalf("distinct ids = %d, want %d", len(seen), goroutines*each)
	}
}

// TestPluginReplaceAllocatesIDRanges pins the range allocation a
// multi-row replace needs (plan 4.5 item 2): every def's row is inserted
// with an id the enqueue reserved for it, and a second replace — which
// deletes the first round's rows — never reuses one of their ids.
func TestPluginReplaceAllocatesIDRanges(t *testing.T) {
	s := openMem(t)

	rounds := map[string]map[string][]int64{}
	for _, round := range []string{"a", "b"} {
		if err := s.ReplacePluginMetrics("ids-plugin", []PluginMetricDef{
			{Name: "ids_m1_" + round, Title: "One", Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`},
			{Name: "ids_m2_" + round, Title: "Two", Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`},
		}); err != nil {
			t.Fatalf("ReplacePluginMetrics(%s): %v", round, err)
		}
		if err := s.ReplacePluginComponents("ids-plugin", []PluginComponentDef{
			{Name: "ids_c1_" + round, Source: "<p/>"},
			{Name: "ids_c2_" + round, Source: "<p/>"},
		}); err != nil {
			t.Fatalf("ReplacePluginComponents(%s): %v", round, err)
		}
		if err := s.ReplacePluginZoneSets("ids-plugin", []models.ZoneSet{
			{Name: "ids_z1_" + round, Map: "de_mirage"},
			{Name: "ids_z2_" + round, Map: "de_dust2"},
		}); err != nil {
			t.Fatalf("ReplacePluginZoneSets(%s): %v", round, err)
		}
		rounds[round] = map[string][]int64{}
		for _, table := range []string{"metrics", "components", "zone_sets"} {
			rows, err := s.query(`SELECT id FROM ` + table + ` WHERE plugin_id = 'ids-plugin' ORDER BY id`)
			if err != nil {
				t.Fatalf("list %s: %v", table, err)
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					t.Fatalf("scan %s: %v", table, err)
				}
				rounds[round][table] = append(rounds[round][table], id)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				t.Fatalf("list %s: %v", table, err)
			}
			if got := len(rounds[round][table]); got != 2 {
				t.Errorf("%s round %s: %d plugin rows, want 2", table, round, got)
			}
		}
	}
	for _, table := range []string{"metrics", "components", "zone_sets"} {
		seen := map[int64]bool{}
		for _, round := range []string{"a", "b"} {
			for _, id := range rounds[round][table] {
				if id <= 0 {
					t.Errorf("%s round %s: id %d, want an allocated id", table, round, id)
				}
				if seen[id] {
					t.Errorf("%s: id %d handed out twice (round %s)", table, id, round)
				}
				seen[id] = true
			}
		}
	}
}
