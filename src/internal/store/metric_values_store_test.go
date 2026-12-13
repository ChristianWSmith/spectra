package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// W3 — the metric_values VALUE surface (stored-metrics design §4):
// THE behind predicate's clause matrix, the two-phase writers' crash
// boundaries (per-metric tx atomicity — no half-written rows), the
// per-metric delete scope, and the cascade version-bump walk. No schema
// is asserted here beyond what the baseline already ships (W1's
// metric_values / metric_deps — zero DDL in this wave is pinned by the
// schema tests elsewhere).

// seedValueMetric inserts a bare metric definition (the row the writers
// and the coverage query key off) and returns it.
func seedValueMetric(t *testing.T, s *Store, name, scope string) models.MetricRow {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Expr: rawCountSQL("events", scope),
		Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	markTouched(t, s, m.ID)
	return m
}

// markTouched gives a fixture metric a known touched set, as the save gate
// would. A metric with an unknown set (”) reads behind by design (B4), so
// every fixture that tests the sugar or raw predicate must set one.
func markTouched(t *testing.T, s *Store, id int64) {
	t.Helper()
	if err := s.SetMetricTouched(id, []string{"events", "players"}); err != nil {
		t.Fatalf("SetMetricTouched(%d): %v", id, err)
	}
}

// seedReadyMatch inserts a match row and flips it to ready (the
// match-scope unit the behind predicate enumerates).
func seedReadyMatch(t *testing.T, s *Store, sha string) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/d/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	stampAnalyzedRuleVersion(t, s, id)
	if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	return id
}

// stampAnalyzedRuleVersion stands in for the analyze stage, which stamps a
// match's analysis rule version (analytics.Compute → SetMatchRuleVersion)
// before the import flips it to ready: a ready match in production has been
// analyzed under SOME rule version, so a fixture that only flips the status
// would leave 0/never — which every analysis-dependent freshness read
// (metricValueFreshCond, UnitFresh, AnalysisPending) treats as behind.
func stampAnalyzedRuleVersion(t *testing.T, s *Store, matchID int64) {
	t.Helper()
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := s.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	// The analyze stage stamps the derivations under the live fingerprints;
	// publish them first (a fixture's rules are the seeded ones) so the stamps
	// are current, as Compute would leave them.
	fps := testFingerprints(cfg, loadouts)
	if err := s.PublishFingerprints(fps); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	stampMatchAt(t, s, matchID, fps)
	if err := s.SetMatchRuleVersion(matchID, cfg.RuleVersion); err != nil {
		t.Fatalf("SetMatchRuleVersion: %v", err)
	}
}

// coverageOf returns the single metric's coverage row.
func coverageOf(t *testing.T, s *Store, metricID int64, liveRule int) MetricCoverage {
	t.Helper()
	all, err := s.MetricCoverage()
	if err != nil {
		t.Fatalf("MetricCoverage: %v", err)
	}
	for _, c := range all {
		if c.MetricID == metricID {
			return c
		}
	}
	t.Fatalf("metric %d missing from coverage", metricID)
	return MetricCoverage{}
}

// storedCount counts one metric's physical rows (stamps ignored — the
// crash-matrix "present but invisible" probe needs the raw count).
func storedCount(t *testing.T, s *Store, metricID int64) int {
	t.Helper()
	res, err := s.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{metricID}, 1, 0)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("count rows = %d", len(res.Rows))
	}
	n, _ := res.Rows[0][0].(int64)
	return int(n)
}

// TestMetricCoverageBehindPredicate pins THE clause matrix (design §4's
// one spelling): absent / metric_version behind / rule_version behind /
// all-live, plus the library-empty guards that make an empty library
// no-data instead of permanent behindness.
func TestMetricCoverageBehindPredicate(t *testing.T) {
	s, _ := openFileStore(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion

	matchID := seedReadyMatch(t, s, "cov-1")
	m := seedValueMetric(t, s, "cov_match", "match")

	// (1) Never computed: a ready match exists and has no rows → behind.
	if c := coverageOf(t, s, m.ID, live); !c.Behind || c.FreshRows != 0 {
		t.Errorf("absent = %+v, want behind with 0 fresh rows", c)
	}

	// (2) All-live: a row stamped with the current versions covers the
	// unit → not behind, one fresh row (and the OUTDATED rows are what
	// count as invisible — see (4)).
	if err := s.InsertMetricValues(m.ID, m.Version, live, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 3},
	}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	stampRun(t, s, m.ID, matchID, m.Version, live)
	if c := coverageOf(t, s, m.ID, live); c.Behind || c.FreshRows != 1 {
		t.Errorf("live = %+v, want fresh (not behind)", c)
	}

	// (3) Rule axis: a rules bump (SetConfig's rule_version + 1) moves no
	// fact-only metric. This fixture reads only facts (events, players), so
	// its row stays fresh across the bump, with NO write of its own. The
	// analysis-touched case is pinned in metric_scope_test.go.
	cfg.RuleVersion = live + 1
	if _, _, err := s.setConfigT(cfg, models.DefaultBuyLoadouts()); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live+1); c.Behind || c.FreshRows != 1 {
		t.Errorf("fact-only across a rules bump = %+v, want fresh with its row", c)
	}
	if n := storedCount(t, s, m.ID); n != 1 {
		t.Errorf("physical rows after rules bump = %d, want 1 (no write — deletion is the sweep's alone)", n)
	}

	// (4) Version axis: re-stamp under the live rule version, then bump
	// the METRIC's version (the save-side cascade walk) — the row fails
	// metric_version < version → behind again.
	clearMetricValues(t, s, m.ID)
	if err := s.InsertMetricValues(m.ID, m.Version, live+1, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 3},
	}); err != nil {
		t.Fatalf("reinsert: %v", err)
	}
	stampRun(t, s, m.ID, matchID, m.Version, live+1)
	if c := coverageOf(t, s, m.ID, live+1); c.Behind {
		t.Errorf("re-stamped = %+v, want fresh", c)
	}
	if _, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: m.ID, Name: m.Name, Title: m.Title, Expr: rawCountSQL("events", "match"),
		Origin: "user",
	}, nil, true); err != nil {
		t.Fatalf("semantic save: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live+1); !c.Behind || c.FreshRows != 0 {
		t.Errorf("version-behind = %+v, want behind with 0 fresh", c)
	}

	// (5) Profile guard: a profile metric with NO rows and an EMPTY
	// library (no player_stats) is NOT behind — nothing to compute is
	// no-data, never an infinite recompute loop.
	// The raw predicate's library-wide unit exists once a match is ready
	// (cov-1 is ready here), so the career bucket owes a run even though
	// no player_stats row exists yet.
	p := seedValueMetric(t, s, "cov_profile", "profile")
	if c := coverageOf(t, s, p.ID, live+1); !c.Behind {
		t.Errorf("profile over a ready match with no run = %+v, want behind", c)
	}
	// With library data present, the cleared career bucket IS behind.
	pid := seedReadyMatch(t, s, "cov-2")
	if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, ?)`,
		pid, "76561198000000002"); err != nil {
		t.Fatalf("seed player_stats: %v", err)
	}
	if c := coverageOf(t, s, p.ID, live+1); !c.Behind {
		t.Errorf("profile with data, no career rows = %+v, want behind", c)
	}

	// (6) Match-scope absence on a SECOND ready match: a new import
	// leaves the old rows live but the new unit uncovered → behind (the
	// import trigger's whole point).
	seedReadyMatch(t, s, "cov-3")
	if c := coverageOf(t, s, m.ID, live+1); !c.Behind {
		t.Errorf("new uncovered match = %+v, want behind", c)
	}
}

// TestInsertMetricValuesRollsBackAtomically is the crash-matrix pin
// (design §4): phase 2 is ONE transaction — a failure mid-insert (here a
// primary-key conflict inside the batch) rolls the WHOLE set back, so a
// failed compute never leaves half-written rows. Re-running the phase
// (the next sweep) completes it — strict fresh-or-nothing at rest.
func TestInsertMetricValuesRollsBackAtomically(t *testing.T) {
	s, _ := openFileStore(t)
	matchID := seedReadyMatch(t, s, "crash-1")
	m := seedValueMetric(t, s, "crash_metric", "match")

	// A clean set lands.
	good := []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 1},
		{MatchID: matchID, SubjectKey: "76561198000000002", Value: 2},
	}
	if err := s.InsertMetricValues(m.ID, m.Version, 1, good); err != nil {
		t.Fatalf("insert good: %v", err)
	}
	if n := storedCount(t, s, m.ID); n != 2 {
		t.Fatalf("rows after good insert = %d, want 2", n)
	}

	// A set with an internal duplicate key fails on the SECOND row —
	// after the first row of the same tx already executed. The tx must
	// roll back everything, INCLUDING that first row: no half-written
	// metric, no partially replaced generation.
	bad := []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000003", Value: 9},
		{MatchID: matchID, SubjectKey: "76561198000000003", Value: 10}, // PK conflict
	}
	if err := s.InsertMetricValues(m.ID, m.Version, 1, bad); err == nil {
		t.Fatal("duplicate-key insert succeeded, want a constraint error")
	}
	if n := storedCount(t, s, m.ID); n != 2 {
		t.Errorf("rows after failed insert = %d, want 2 (the whole tx rolled back — no half-written batch)", n)
	}
	res, err := s.RunReadOnly(`SELECT subject_key, value FROM metric_values WHERE metric_id = ? ORDER BY subject_key`, []any{m.ID}, 10, 0)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(res.Rows) != 2 || res.Rows[0][0] != "76561198000000001" {
		t.Errorf("rows = %+v, want the original two untouched", res.Rows)
	}

	// Re-running the full unit — phase 1 then the corrected phase 2 —
	// completes the replace: the interrupted-compute re-run the crash
	// matrix promises (absent after phase 1, exactly the fresh set after
	// phase 2 commits).
	clearMetricValues(t, s, m.ID)
	if n := storedCount(t, s, m.ID); n != 0 {
		t.Fatalf("rows after re-run phase 1 = %d, want 0 (absent → behind)", n)
	}
	if err := s.InsertMetricValues(m.ID, m.Version, 1, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000003", Value: 9},
	}); err != nil {
		t.Fatalf("re-run insert: %v", err)
	}
	if n := storedCount(t, s, m.ID); n != 1 {
		t.Errorf("rows after re-run = %d, want 1 (phase 2 replaced the set)", n)
	}
}

// TestBumpMetricAndDependentsCascade pins the save-side version walk
// (design §4): the edited metric AND every TRANSITIVE dependent bump by
// exactly 1 in the caller's transaction, forward-only (a hand-edited
// cycle terminates instead of looping), and non-dependents never move.
// The semantic-vs-display decision lives at the service (SaveMetric) —
// this pins the walk itself.
func TestBumpMetricAndDependentsCascade(t *testing.T) {
	s, _ := openFileStore(t)

	up := seedValueMetric(t, s, "bump_up", "match")
	mid := seedValueMetric(t, s, "bump_mid", "match")
	leaf := seedValueMetric(t, s, "bump_leaf", "match")
	other := seedValueMetric(t, s, "bump_other", "match")
	// Edges: leaf → mid → up (save the DEPS the service would derive).
	for _, e := range []struct {
		m     models.MetricRow
		edges []string
	}{
		{mid, []string{"bump_up"}},
		{leaf, []string{"bump_mid"}},
	} {
		if _, err := s.SaveMetricWithDeps(models.MetricRow{
			ID: e.m.ID, Name: e.m.Name, Title: e.m.Title, Expr: e.m.Expr,
			Origin: "user",
		}, e.edges, false); err != nil {
			t.Fatalf("wire edges for %s: %v", e.m.Name, err)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := bumpMetricAndDependents(tx, up.ID); err != nil {
		t.Fatalf("bump: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	for _, tc := range []struct {
		m    models.MetricRow
		want int
	}{
		{up, 2}, {mid, 2}, {leaf, 2}, {other, 1}, // other is not downstream
	} {
		now, err := s.GetMetric(tc.m.ID)
		if err != nil {
			t.Fatalf("GetMetric(%s): %v", tc.m.Name, err)
		}
		if now.Version != tc.want {
			t.Errorf("%s version = %d, want %d", tc.m.Name, now.Version, tc.want)
		}
	}

	// Cycle safety: a hand-edited cycle (up → other → up) terminates the
	// walk and bumps each member once — never a hang, never a loop. Run
	// synchronously: a hang is caught by the test binary's own timeout,
	// and no tx is left racing a watchdog rollback.
	if _, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: up.ID, Name: up.Name, Title: up.Title, Expr: up.Expr,
		Origin: "user",
	}, []string{"bump_other"}, false); err != nil {
		t.Fatalf("wire cycle edge: %v", err)
	}
	if _, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: other.ID, Name: other.Name, Title: other.Title, Expr: other.Expr,
		Origin: "user",
	}, []string{"bump_up"}, false); err != nil {
		t.Fatalf("wire cycle edge 2: %v", err)
	}
	tx2, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin 2: %v", err)
	}
	defer func() { _ = tx2.Rollback() }()
	if err := bumpMetricAndDependents(tx2, up.ID); err != nil {
		t.Fatalf("cycle bump: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatalf("commit 2: %v", err)
	}
	// Every member of the cycle bumped exactly once more (up and other
	// were both live rows; mid/leaf are downstream and follow).
	up2, err := s.GetMetric(up.ID)
	if err != nil {
		t.Fatalf("GetMetric(up): %v", err)
	}
	other2, err := s.GetMetric(other.ID)
	if err != nil {
		t.Fatalf("GetMetric(other): %v", err)
	}
	if up2.Version != 3 || other2.Version != 2 {
		t.Errorf("cycle bump versions: up=%d other=%d, want up=3 other=2 (each member once)", up2.Version, other2.Version)
	}
}

// rawCountSQL is the fixture statement for a count metric over one table:
// one row per match for a match-scope metric (bound to :match_id), or the
// library-wide row for a profile-scope metric. The coverage predicate reads
// the statement's binds and touched set, so the fixtures are raw statements.
func rawCountSQL(table, scope string) string {
	if scope == "profile" {
		return "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM " + table
	}
	return "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM " + table + " WHERE match_id = :match_id"
}

// stampRun writes the run record a raw match-scope unit leaves behind: the
// raw behind predicate reads metric_runs, not the stored rows alone. Every
// fixture that inserts a value for a match-scope metric stamps its run too.
func stampRun(t *testing.T, s *Store, metricID, matchID int64, version, rule int) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO metric_runs
		(metric_id, match_id, scope_steam_id, scope_round, metric_version, rule_version, computed_at)
		VALUES (?, ?, '', 0, ?, ?, CURRENT_TIMESTAMP)`, metricID, matchID, version, rule); err != nil {
		t.Fatalf("stamp run: %v", err)
	}
}

// TestWholeVersionBumpDuringStoreReadsBehind pins the stamp guard's OTHER
// half: a whole-metric version bump landing between the stamp and the store
// does NOT skip the store — the mark axis deliberately does not move for it
// (metrics.version carries that case). The run stores the pre-bump version
// it planned under, and the row then reads behind: a wasted compute, never
// a stale serve. A mechanism that aborted on every bump would fail the
// first assertion here; a mechanism that let the row read fresh would fail
// the second.
func TestWholeVersionBumpDuringStoreReadsBehind(t *testing.T) {
	s, _ := openFileStore(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m := seedValueMetric(t, s, "bump_during_store", "match")
	matchID := seedReadyMatch(t, s, "bump-during-store")
	scope := RawScope{MatchID: matchID}

	stamp, err := s.StampUnit(m.ID, scope)
	if err != nil {
		t.Fatalf("StampUnit: %v", err)
	}
	// The whole-version bump lands mid-compute — after the stamp, before
	// the store (a cascade save is what does this in production).
	if _, err := s.db.Exec(`UPDATE metrics SET version = version + 1 WHERE id = ?`, m.ID); err != nil {
		t.Fatalf("bump: %v", err)
	}
	one := 1.0
	rows := []RawMetricRow{{SubjectKey: "76561198000000003", Value: &one}}
	// Store under the plan's pre-bump version, the way RunRaw does.
	if err := s.ReplaceRawMetricValuesIfUnmoved(m.ID, m.Version, live, scope, rows, stamp); err != nil {
		t.Fatalf("store: %v", err)
	}
	if n := storedCount(t, s, m.ID); n != 1 {
		t.Fatalf("stored rows after a mid-store version bump = %d, want 1 (the bump must not skip the store)", n)
	}
	bumped, err := s.GetMetric(m.ID)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if fresh, err := s.UnitFresh(m.ID, bumped.Version, []string{"events", "players"}, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v after its row was stamped under the pre-bump version; want behind",
			fresh, err)
	}
}
