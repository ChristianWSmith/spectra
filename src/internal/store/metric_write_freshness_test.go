package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Write-side freshness: an import, a
// reprocess or a deletion of one match marks behind the metrics whose touched
// set holds a table that write changed. A library-wide metric goes behind as a
// whole; a per-match metric goes behind for that match only.

const libRawSQL = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE 1 = 0"
const matchesRawSQL = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE 1 = 0"
const matchRawSQL = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"
const zoneSetsRawSQL = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM zone_sets WHERE 1 = 0"

// rawRunVersion reads the stored metric_version of a per-match raw run record.
func rawRunVersion(t *testing.T, s *Store, metricID, matchID int64) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow(
		`SELECT metric_version FROM metric_runs WHERE metric_id = ? AND match_id = ? AND scope_steam_id = '' AND scope_round = 0`,
		metricID, matchID).Scan(&v); err != nil {
		t.Fatalf("metric_runs(%d, %d): %v", metricID, matchID, err)
	}
	return v
}

func createRaw(t *testing.T, s *Store, name, expr string, touched []string) models.MetricRow {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user",
		Expr: expr, Touched: touched,
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m
}

// (a) A match import marks behind a library-wide raw metric whose touched set
// includes events, and one that touches only the matches header: the import
// rewrites that header, so a metric reading it must recompute too.
func TestImportMarksLibraryMetricBehindByTouchedTable(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	seedReadyMatch(t, s, "import-a-1")
	evt := createRaw(t, s, "import_lib_events", libRawSQL, []string{"events"})
	fact := createRaw(t, s, "import_lib_matches", matchesRawSQL, []string{"matches"})
	for _, m := range []models.MetricRow{evt, fact} {
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", m.Name, err)
		}
	}
	if c := coverageOf(t, s, evt.ID, live); c.Behind {
		t.Fatalf("events metric before import = %+v, want fresh", c)
	}
	newID, err := s.CreateMatchRow("/d/import-a-2.dem", "import-a-2", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(newID, &models.ExtractedMatch{Events: []models.Event{{Seq: 0, Kind: "kill"}}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(newID, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if c := coverageOf(t, s, evt.ID, live); !c.Behind {
		t.Fatalf("events metric after import = %+v, want behind", c)
	}
	if c := coverageOf(t, s, fact.ID, live); !c.Behind {
		t.Fatalf("matches-only metric after import = %+v, want behind", c)
	}
}

// (b) A reprocess of match M marks behind M's per-match values only.
func TestReprocessMarksOnlyItsOwnMatchBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "reproc-m")
	n1 := seedReadyMatch(t, s, "reproc-n")
	m := createRaw(t, s, "reproc_per_match", matchRawSQL, []string{"events"})
	for _, id := range []int64{m1, n1} {
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: id}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%d): %v", id, err)
		}
	}
	if err := s.SaveExtracted(m1, &models.ExtractedMatch{Events: []models.Event{{Seq: 0, Kind: "kill"}}}); err != nil {
		t.Fatalf("SaveExtracted(M): %v", err)
	}
	if err := s.SetMatchStatus(m1, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if got := rawRunVersion(t, s, m.ID, n1); got != m.Version {
		t.Fatalf("match N run version = %d, want %d (untouched)", got, m.Version)
	}
	var mRuns int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM metric_runs WHERE metric_id = ? AND match_id = ?`, m.ID, m1).Scan(&mRuns); err != nil {
		t.Fatalf("count: %v", err)
	}
	if mRuns != 0 {
		t.Fatalf("M's run records = %d, want 0 after reprocess", mRuns)
	}
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Fatalf("after reprocess of M = %+v, want behind (M has no run)", c)
	}
}

// (c) Deleting a match marks behind the library-wide metrics it fed.
func TestDeleteMarksLibraryMetricBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	doomed := seedReadyMatch(t, s, "del-c-1")
	seedReadyMatch(t, s, "del-c-2")
	evt := createRaw(t, s, "delete_lib_events", libRawSQL, []string{"events"})
	if err := s.ReplaceRawMetricValues(evt.ID, evt.Version, live, RawScope{}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, evt.ID, live); c.Behind {
		t.Fatalf("before delete = %+v, want fresh", c)
	}
	if err := s.DeleteMatchData(doomed); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if c := coverageOf(t, s, evt.ID, live); !c.Behind {
		t.Fatalf("after delete = %+v, want behind", c)
	}
}

// (d) An import of match N does not change a per-match metric's state for an
// unrelated match M.
func TestImportLeavesUnrelatedMatchStateAlone(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "unrel-m")
	m := createRaw(t, s, "unrelated_per_match", matchRawSQL, []string{"events"})
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: m1}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	before := rawRunVersion(t, s, m.ID, m1)
	newID, err := s.CreateMatchRow("/d/unrel-n.dem", "unrel-n", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(newID, &models.ExtractedMatch{Events: []models.Event{{Seq: 0, Kind: "kill"}}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(newID, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if after := rawRunVersion(t, s, m.ID, m1); after != before {
		t.Fatalf("unrelated M run version %d -> %d, want unchanged", before, after)
	}
	if got := rawRunVersion(t, s, m.ID, m1); got != m.Version {
		t.Fatalf("unrelated M run version = %d, want current %d", got, m.Version)
	}
}

// Deleting a match marks behind the library-wide metrics that read the
// matches header, even when the statement's value cannot move: the metric
// below always returns the same row set (WHERE 1 = 0), and the mark still
// lands. Freshness is decided from the touched set at write time — the store
// never re-runs a metric's SQL inside a write transaction to see whether its
// value would have changed, which is the only way to know a statement is
// value-invariant.
func TestDeleteMarksMatchesOnlyLibraryMetricBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	doomed := seedReadyMatch(t, s, "del-b-1")
	seedReadyMatch(t, s, "del-b-2")
	fact := createRaw(t, s, "delete_lib_matches", matchesRawSQL, []string{"matches"})
	if err := s.ReplaceRawMetricValues(fact.ID, fact.Version, live, RawScope{}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, fact.ID, live); c.Behind {
		t.Fatalf("matches-only metric before delete = %+v, want fresh", c)
	}
	if err := s.DeleteMatchData(doomed); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if c := coverageOf(t, s, fact.ID, live); !c.Behind {
		t.Fatalf("matches-only metric after delete = %+v, want behind", c)
	}
}

// Reprocessing match M (the write, then the analysis rebuild a reprocess runs)
// does not change the state of a metric whose touched set holds none of the
// tables that reprocess writes. The metric reads zone_sets, which only a
// zone-set write changes, so the reprocess — header, children and career
// rebuild alike — leaves it fresh.
func TestReprocessLeavesUntouchedCareerMetricFresh(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "reproc-c-m")
	seedReadyMatch(t, s, "reproc-c-n")
	fact := createRaw(t, s, "reproc_career_zone_sets", zoneSetsRawSQL, []string{"zone_sets"})
	if err := s.ReplaceRawMetricValues(fact.ID, fact.Version, live, RawScope{}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if err := s.SaveExtracted(m1, &models.ExtractedMatch{Events: []models.Event{{Seq: 0, Kind: "kill"}}}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(m1, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if err := s.RebuildCareerForMatches([]int64{m1}); err != nil {
		t.Fatalf("RebuildCareerForMatches: %v", err)
	}
	if c := coverageOf(t, s, fact.ID, live); c.Behind {
		t.Fatalf("zone-set career metric after reprocess = %+v, want fresh", c)
	}
}

// A metric that reads the matches header goes behind when a match row is
// created, and again when that match's status flips: counting ready matches
// must not keep serving a library that just gained (or promoted) one. Each
// write is pinned on its own — the metric is recomputed between them, so a
// mark from one write cannot masquerade as the other's.
func TestCreateAndReadyMarkMatchesHeaderMetricBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	seedReadyMatch(t, s, "hdr-ready-1")
	count := createRaw(t, s, "header_ready_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready'",
		[]string{"matches"})
	// Recompute at the metric's CURRENT definition version: a whole bump
	// (the mark below) raises it, and storing an older version would leave
	// the unit behind by definition.
	recompute := func() {
		m, err := s.GetMetricByName("header_ready_count")
		if err != nil {
			t.Fatalf("GetMetricByName: %v", err)
		}
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues: %v", err)
		}
	}
	recompute()
	if c := coverageOf(t, s, count.ID, live); c.Behind {
		t.Fatalf("before the create = %+v, want fresh", c)
	}
	queued, err := s.CreateMatchRow("/d/hdr-new.dem", "hdr-new", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if c := coverageOf(t, s, count.ID, live); !c.Behind {
		t.Fatalf("after CreateMatchRow = %+v, want behind", c)
	}
	recompute()
	if c := coverageOf(t, s, count.ID, live); c.Behind {
		t.Fatalf("recomputed = %+v, want fresh", c)
	}
	if err := s.SetMatchStatus(queued, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	if c := coverageOf(t, s, count.ID, live); !c.Behind {
		t.Fatalf("after the ready flip = %+v, want behind", c)
	}
}

// Open's interrupted-match repair flips a stuck queued/parsing row to failed:
// the same logical status write SetMatchStatus makes, so it carries the same
// mark. Without it a crash-recovery restart leaves a metric that reads the
// matches header serving its pre-repair value fresh — until some unrelated
// header write bumps it.
func TestRestartRepairMarksMatchesHeaderMetricBehind(t *testing.T) {
	s, path := openFileStore(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	seedReadyMatch(t, s, "repair-ready")
	count := createRaw(t, s, "restart_failed_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'failed'",
		[]string{"matches"})
	// Recompute at the metric's CURRENT definition version (the same
	// discipline as TestCreateAndReadyMarkMatchesHeaderMetricBehind).
	recompute := func(handle *Store) {
		t.Helper()
		m, err := handle.GetMetricByName("restart_failed_count")
		if err != nil {
			t.Fatalf("GetMetricByName: %v", err)
		}
		if err := handle.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues: %v", err)
		}
	}
	recompute(s)
	if c := coverageOf(t, s, count.ID, live); c.Behind {
		t.Fatalf("before the stuck row = %+v, want fresh", c)
	}
	// A row a dead process left queued with no job of its own: CreateMatchRow
	// inserts exactly that state (status queued, no job), and its own mark
	// raises the metric — recompute so the restart repair is the only mark
	// under test.
	if _, err := s.CreateMatchRow("/d/repair-stuck.dem", "repair-stuck", 1); err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	recompute(s)
	if c := coverageOf(t, s, count.ID, live); c.Behind {
		t.Fatalf("before the restart = %+v, want fresh", c)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()
	if c := coverageOf(t, s2, count.ID, live); !c.Behind {
		t.Fatalf("after the restart repair = %+v, want behind", c)
	}
}

// A match-scoped metric that reads the matches header goes behind when that
// header is rewritten: the score columns are metric inputs, and a status write
// (a re-analysis re-flips a ready match) changes no child row, so the header
// mark alone has to carry the invalidation. SaveExtracted's own save leaves a
// match-bound unit behind by deleting the match's metric rows first (they are
// child rows), so the delete — not the mark — is what a save shows; the mark a
// save adds reaches the units the delete does not touch, the players' careers
// and the map's unit.
func TestMatchStatusRewriteMarksMatchUnitBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "hdr-save-m")
	m := createRaw(t, s, "match_score_ct",
		"SELECT '' AS subject_key, '' AS dim, score_ct AS value FROM matches WHERE id = :match_id",
		[]string{"matches"})
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: m1}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind {
		t.Fatalf("before the status write = %+v, want fresh", c)
	}
	if err := s.SetMatchStatus(m1, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Fatalf("after the status write = %+v, want behind", c)
	}
}

// A metric that reads one of the encounter tables goes behind when
// SaveEncounterWindows rewrites them, with NO SaveExtracted before it: the
// import pipeline runs the two back to back (SaveExtracted already marked
// matchDataTables, these three included), so the rewrite's own mark is what a
// reordered pipeline or a second caller depends on. The mark is table-granular
// — a match-bound metric reading an untouched table keeps its fresh rows.
func TestEncounterRewriteMarksEncounterReadersBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "enc-rewrite")
	enc := createRaw(t, s, "encounter_engagements",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM encounters WHERE match_id = :match_id",
		[]string{"encounters"})
	other := createRaw(t, s, "encounter_rewrite_unrelated", matchRawSQL, []string{"events"})
	for _, m := range []models.MetricRow{enc, other} {
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: m1}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", m.Name, err)
		}
	}
	if c := coverageOf(t, s, enc.ID, live); c.Behind {
		t.Fatalf("encounter metric before the rewrite = %+v, want fresh", c)
	}
	if err := s.SaveEncounterWindows(m1, []models.EncounterWindow{{
		Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60,
		Encounters: []models.Encounter{{Shooter: "100", Enemy: "200", StartTick: 1, EndTick: 60, SeedTick: 1}},
	}}); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	if c := coverageOf(t, s, enc.ID, live); !c.Behind {
		t.Errorf("encounter metric after the rewrite = %+v, want behind", c)
	}
	if c := coverageOf(t, s, other.ID, live); c.Behind {
		t.Errorf("unrelated events metric after the rewrite = %+v, want fresh", c)
	}
}

// A row created with matches.map = ” cannot name any map's unit, so the mark
// falls through to the WHOLE bump: every map-shaped reader's version moves
// and all of its rows read behind. The breadth is accepted on purpose
// (invalidateDependent's "deliberate maximum-work-for-safety"): the create
// changes no NAMED map's data, but it cannot be narrowed safely — the row
// joins the ” map bucket immediately (a metric bound to :map_name over an
// empty map name counts it), the same mark is what reaches a map metric's
// dependents, and a map's pool can only be proven untouched by enumerating it
// on every create. Over-marking costs a recompute; a skipped mark would serve
// a stale map number as fresh.
func TestMatchRowCreateWholeBumpsMapShapedMetrics(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	// A ready match on the map, so the map metric has exactly one unit to
	// judge freshness by before and after the create.
	seed := seedReadyMatch(t, s, "map-create-pool")
	if _, err := s.db.Exec(`UPDATE matches SET map = 'de_pin' WHERE id = ?`, seed); err != nil {
		t.Fatalf("set the match's map: %v", err)
	}
	m := createRaw(t, s, "map_ready_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready' AND map = :map_name",
		[]string{"matches"})
	before := currentVersion(t, s, m.ID)
	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	if err := s.ReplaceRawMetricValues(m.ID, before, live, RawScope{Map: "de_pin"}, row); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind {
		t.Fatalf("map metric before the create = %+v, want fresh", c)
	}
	if _, err := s.CreateMatchRow("/d/map-create.dem", "map-create", 1); err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	after := currentVersion(t, s, m.ID)
	if after != before+1 {
		t.Errorf("map metric version %d -> %d, want a whole bump (+1): a create with no map must still mark every map-shaped reader", before, after)
	}
	// The stored map rows keep their old stamp, so the map's unit reads
	// behind at the new version (the whole bump, not a per-unit mark).
	values, _ := storedStamps(t, s, m.ID, 0)
	if v, ok := values[0]; !ok || v >= after {
		t.Errorf("map unit stamp = %d (present %v), want the pre-create version %d < %d", v, ok, before, after)
	}
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Errorf("map metric after the create = %+v, want behind", c)
	}
}

// An analyze stamps matches.analyzed_rule_version (SetMatchRuleVersion, the
// ONE writer of the column) — a write to the matches header, so every metric
// whose touched set holds matches goes behind for the match. The mark is
// table-granular: a match-bound metric reading another table keeps its fresh
// rows. A metric reading score_ct does not move when the stamp lands, and the
// table-granular rule still sanctions the mark (matches is its table).
func TestAnalysisStampMarksMatchesReadersBehind(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "rule-stamp")
	score := createRaw(t, s, "stamp_match_score",
		"SELECT '' AS subject_key, '' AS dim, score_ct AS value FROM matches WHERE id = :match_id",
		[]string{"matches"})
	other := createRaw(t, s, "stamp_unrelated_events", matchRawSQL, []string{"events"})
	for _, m := range []models.MetricRow{score, other} {
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: m1}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", m.Name, err)
		}
	}
	if c := coverageOf(t, s, score.ID, live); c.Behind {
		t.Fatalf("header metric before the stamp = %+v, want fresh", c)
	}
	// The analyze's own stamp: same generation, still a header write.
	if err := s.SetMatchRuleVersion(m1, live); err != nil {
		t.Fatalf("SetMatchRuleVersion: %v", err)
	}
	if c := coverageOf(t, s, score.ID, live); !c.Behind {
		t.Errorf("header metric after the analysis stamp = %+v, want behind", c)
	}
	if c := coverageOf(t, s, other.ID, live); c.Behind {
		t.Errorf("events metric after the analysis stamp = %+v, want fresh", c)
	}
}
