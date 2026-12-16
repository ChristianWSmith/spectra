package main

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// refSource is a per-match source metric whose value is its match id for
// each human player, so a reader can tell which match a value came from.
const refSource = "SELECT steam_id AS subject_key, '' AS dim, :match_id AS value FROM players WHERE match_id = :match_id AND is_bot = 0"

// (a) A statement reads metric('x') for the bound match and returns that
// match's stored value, carried with subject_key and dim.
func TestMetricRefReadsStoredValueForBoundMatch(t *testing.T) {
	f := newSeededFixture(t)
	x := f.save(t, models.MetricRow{Name: "ref_source_a", Expr: refSource})
	y := f.save(t, models.MetricRow{
		Name: "ref_reader_a",
		Expr: "SELECT subject_key, dim, value + 1000 AS value FROM metric('ref_source_a') WHERE :match_id > 0",
	})
	eagerCompute(t, f.st)
	xRows, yRows := rawStored(t, f.st, x.ID), rawStored(t, f.st, y.ID)
	if len(yRows) == 0 || len(yRows) != len(xRows) {
		t.Fatalf("reader rows = %d, source rows = %d; want equal and non-zero", len(yRows), len(xRows))
	}
	for _, r := range yRows {
		if r.Value == nil || *r.Value != float64(r.Match)+1000 {
			t.Fatalf("reader row %+v: want the match's stored value + 1000", r)
		}
	}
}

// (b) A reference to a missing metric is refused at save, naming it.
func TestMetricRefMissingNameRefusedAtSave(t *testing.T) {
	f := newSeededFixture(t)
	_, err := f.svc.SaveMetric(models.MetricRow{
		Name: "ref_missing_b", Expr: "SELECT subject_key, dim, value FROM metric('no_such_metric')",
		Format: "int",
	})
	if err == nil || !strings.Contains(err.Error(), `"no_such_metric"`) || !strings.Contains(err.Error(), "no metric has that name") {
		t.Fatalf("save error = %v, want a missing-metric refusal naming no_such_metric", err)
	}
	if _, gerr := f.st.GetMetricByName("ref_missing_b"); gerr == nil {
		t.Fatal("a refused metric row was written")
	}
}

// (c) A self-reference, and a two-metric loop, are refused as cycles.
func TestMetricRefSelfAndLoopRefusedAsCycle(t *testing.T) {
	f := newSeededFixture(t)
	x := f.save(t, models.MetricRow{Name: "ref_self_c", Expr: refSource})
	_, err := f.svc.SaveMetric(models.MetricRow{
		ID: x.ID, Name: x.Name, Format: "int",
		Expr: "SELECT subject_key, dim, value FROM metric('ref_self_c')",
	})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("self-reference error = %v, want a cycle refusal", err)
	}
	y := f.save(t, models.MetricRow{
		Name: "ref_loop_c_reader", Expr: "SELECT subject_key, dim, value FROM metric('ref_self_c')",
	})
	_, err = f.svc.SaveMetric(models.MetricRow{
		ID: x.ID, Name: x.Name, Format: "int",
		Expr: fmt.Sprintf("SELECT subject_key, dim, value FROM metric('%s')", y.Name),
	})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("loop error = %v, want a cycle refusal", err)
	}
	if got, _ := f.st.GetMetric(x.ID); got.Expr != refSource {
		t.Fatalf("refused save changed the stored expression to %q", got.Expr)
	}
}

// (d) A rename that would strand a metric() reference is refused, naming the
// referrers: edges are stored by the referenced NAME and are never rewritten,
// so the old name has to keep resolving. The refusal writes nothing — the
// definition keeps its name and the edge keeps its dep_name — and the
// dependent still goes behind when the source's data changes.
func TestMetricRefRenameRefusedWhileReferenced(t *testing.T) {
	f := newSeededFixture(t)
	// The source is deliberately LIBRARY-shaped (no :match_id): a data write to
	// its tables is then a whole change, which is exactly what this
	// library-shaped reader reads (the pairing rule's library↔library cell).
	// A match-scoped source's write would NOT reach a library reader — by
	// design, pinned in ref_pairing_test.go — so the fixture pairs the two
	// shapes the edge itself is being tested through.
	src := f.save(t, models.MetricRow{
		Name: "ref_rename_source_d",
		Expr: "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE is_bot = 0",
	})
	dep := f.save(t, models.MetricRow{
		Name: "ref_rename_reader_d", Expr: "SELECT subject_key, dim, value FROM metric('ref_rename_source_d')",
	})
	_, err := f.svc.SaveMetric(models.MetricRow{
		ID: src.ID, Name: "ref_rename_renamed_d", Format: "int",
		Expr: src.Expr, Doc: src.Doc,
	})
	if err == nil || !strings.Contains(err.Error(), "ref_rename_reader_d") {
		t.Fatalf("rename error = %v, want a refusal naming ref_rename_reader_d", err)
	}
	got, gerr := f.st.GetMetric(src.ID)
	if gerr != nil {
		t.Fatalf("GetMetric: %v", gerr)
	}
	if got.Name != "ref_rename_source_d" {
		t.Fatalf("refused rename changed the name to %q", got.Name)
	}
	deps, err := f.st.MetricDependents("ref_rename_source_d")
	if err != nil {
		t.Fatalf("MetricDependents: %v", err)
	}
	if len(deps) != 1 || deps[0].Name != "ref_rename_reader_d" {
		t.Fatalf("dependents = %+v, want only ref_rename_reader_d", deps)
	}
	// The edge still carries invalidation: a write to the source's table
	// bumps the source and reaches the dependent through that edge.
	before, err := f.st.GetMetric(dep.ID)
	if err != nil {
		t.Fatalf("GetMetric(dependent): %v", err)
	}
	matchID, err := f.st.CreateMatchRow("/d/ref-rename.dem", "ref-rename-d", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := f.st.SaveExtracted(matchID, &models.ExtractedMatch{
		Events: []models.Event{{Seq: 0, Kind: "kill"}},
	}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	after, err := f.st.GetMetric(dep.ID)
	if err != nil {
		t.Fatalf("GetMetric(dependent): %v", err)
	}
	if after.Version <= before.Version {
		t.Fatalf("dependent version %d -> %d, want a bump from the source's data change",
			before.Version, after.Version)
	}
}

// (e) A stored value that is behind, or missing, reads as NULL for its unit,
// never as 0.
func TestMetricRefBehindOrMissingReadsNull(t *testing.T) {
	f := newSeededFixture(t)
	x := f.save(t, models.MetricRow{Name: "ref_source_e", Expr: refSource})
	y := f.save(t, models.MetricRow{
		Name: "ref_reader_e",
		Expr: "SELECT p.steam_id AS subject_key, '' AS dim, " +
			"(SELECT v.value FROM metric('ref_source_e') v WHERE v.subject_key = p.steam_id) AS value " +
			"FROM players p WHERE p.match_id = :match_id AND p.is_bot = 0",
	})
	match := readyMatchIDs(t, f.st)[0]
	if err := metrics.RunRaw(t.Context(), f.st, x.ID, x.Version, x.RunExpr, store.RawScope{MatchID: match}); err != nil {
		t.Fatalf("RunRaw source: %v", err)
	}

	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", f.path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var behind, missing string
	if err := db.QueryRow(`SELECT steam_id FROM players WHERE match_id = ? AND is_bot = 0 ORDER BY steam_id LIMIT 1`, match).Scan(&behind); err != nil {
		t.Fatalf("pick behind player: %v", err)
	}
	if err := db.QueryRow(`SELECT steam_id FROM players WHERE match_id = ? AND is_bot = 0 ORDER BY steam_id LIMIT 1 OFFSET 1`, match).Scan(&missing); err != nil {
		t.Fatalf("pick missing player: %v", err)
	}
	if _, err := db.Exec(`UPDATE metric_values SET metric_version = 0 WHERE metric_id = ? AND match_id = ? AND subject_key = ?`, x.ID, match, behind); err != nil {
		t.Fatalf("make behind: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM metric_values WHERE metric_id = ? AND match_id = ? AND subject_key = ?`, x.ID, match, missing); err != nil {
		t.Fatalf("make missing: %v", err)
	}

	if err := metrics.RunRaw(t.Context(), f.st, y.ID, y.Version, y.RunExpr, store.RawScope{MatchID: match}); err != nil {
		t.Fatalf("RunRaw reader: %v", err)
	}
	seen := map[string]*float64{}
	for _, r := range rawStored(t, f.st, y.ID) {
		seen[r.Key] = r.Value
	}
	if v, ok := seen[behind]; !ok || v != nil {
		t.Errorf("behind player %s: value %v (present %v), want NULL", behind, v, ok)
	}
	if v, ok := seen[missing]; !ok || v != nil {
		t.Errorf("missing player %s: value %v (present %v), want NULL", missing, v, ok)
	}
	for k, v := range seen {
		if k == behind || k == missing {
			continue
		}
		if v == nil || *v != float64(match) {
			t.Errorf("fresh player %s: value %v, want %d", k, v, match)
		}
	}
}

// (f) An author statement that reads metric_values directly is refused.
func TestMetricRefAuthorCannotReadMetricValues(t *testing.T) {
	f := newSeededFixture(t)
	for name, expr := range map[string]string{
		"direct": "SELECT subject_key, dim, value FROM metric_values",
		"join":   "SELECT v.subject_key AS subject_key, '' AS dim, v.value AS value FROM players p JOIN metric_values v ON v.match_id = p.match_id",
	} {
		if _, err := f.svc.SaveMetric(models.MetricRow{Name: "ref_author_" + name, Expr: expr, Format: "int"}); err == nil {
			t.Errorf("%s: saved %q, want a refusal", name, expr)
		}
	}
}

// (g) A delete that would strand a metric() reference is refused, naming the
// referrers; once the referrer itself is gone the delete goes through, and
// neither the referrer's nor the deleted metric's own edge is left behind
// (metric_id's ON DELETE CASCADE).
func TestMetricRefDeleteRefusedWhileReferenced(t *testing.T) {
	f := newSeededFixture(t)
	src := f.save(t, models.MetricRow{Name: "ref_del_source_g", Expr: refSource})
	mid := f.save(t, models.MetricRow{
		Name: "ref_del_mid_g", Expr: "SELECT subject_key, dim, value FROM metric('ref_del_source_g')",
	})
	top := f.save(t, models.MetricRow{
		Name: "ref_del_top_g", Expr: "SELECT subject_key, dim, value FROM metric('ref_del_mid_g')",
	})
	err := f.svc.DeleteMetric(mid.ID)
	if err == nil || !strings.Contains(err.Error(), "ref_del_top_g") {
		t.Fatalf("delete error = %v, want a refusal naming ref_del_top_g", err)
	}
	if _, gerr := f.st.GetMetric(mid.ID); gerr != nil {
		t.Fatal("a refused delete removed the metric")
	}
	deps, err := f.st.MetricDependents(mid.Name)
	if err != nil {
		t.Fatalf("MetricDependents: %v", err)
	}
	if len(deps) != 1 || deps[0].Name != top.Name {
		t.Fatalf("dependents after the refused delete = %+v, want only %q", deps, top.Name)
	}
	if err := f.svc.DeleteMetric(top.ID); err != nil {
		t.Fatalf("delete of the referrer: %v", err)
	}
	if err := f.svc.DeleteMetric(mid.ID); err != nil {
		t.Fatalf("delete of the now-unreferenced metric: %v", err)
	}
	if _, gerr := f.st.GetMetric(src.ID); gerr != nil {
		t.Fatalf("the source metric did not survive: %v", gerr)
	}
	res, err := f.st.RunReadOnly(
		`SELECT COUNT(*) FROM metric_deps WHERE dep_name IN (?, ?, ?) OR metric_id IN (?, ?, ?)`,
		[]any{"ref_del_source_g", "ref_del_mid_g", "ref_del_top_g", src.ID, mid.ID, top.ID}, 1, 0)
	if err != nil {
		t.Fatalf("count metric_deps: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("metric_deps count rows = %d, want 1", len(res.Rows))
	}
	if n, ok := res.Rows[0][0].(int64); !ok || n != 0 {
		t.Fatalf("metric_deps holds %v row(s) naming the fixture's metrics after both deletes, want 0", res.Rows[0][0])
	}
}

// (h) A career metric that pools a match metric's rows goes behind when that
// match becomes ready, through the match's own store: storing the match's
// unit fans out to the match's players, so the career unit recomputes with
// the new match in its pool instead of serving the pool it had while the
// match was not ready.
func TestMetricRefMatchStoreReachesCareerDependent(t *testing.T) {
	f := newSeededFixture(t)
	metrics.InstallReadGate(f.st)
	src := f.save(t, models.MetricRow{
		Name: "ref_career_source_h",
		Expr: "SELECT steam_id AS subject_key, '' AS dim, 1.0 AS value FROM players WHERE match_id = :match_id AND is_bot = 0",
	})
	career := f.save(t, models.MetricRow{
		Name: "ref_career_reader_h",
		Expr: "SELECT :steam_id AS subject_key, '' AS dim, COUNT(value) AS value FROM metric('ref_career_source_h')",
	})
	humans, err := f.st.ReadyHumanSteamIDs()
	if err != nil || len(humans) == 0 {
		t.Fatalf("ReadyHumanSteamIDs = %v, %v", humans, err)
	}
	steamID := humans[0]

	// The new match is saved but not ready yet, so it belongs to no ready
	// pool and the career computed now must not contain it.
	matchID, err := f.st.CreateMatchRow("/d/ref-career.dem", "ref-career-h", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := f.st.SaveExtracted(matchID, &models.ExtractedMatch{
		Match:   models.Match{Path: "/d/ref-career.dem", SHA256: "ref-career-h", Map: "de_dust2", TickRate: 64},
		Players: []models.Player{{SteamID: steamID, Name: "dana", Side: "ct"}},
	}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	careerValue := func() float64 {
		t.Helper()
		rows, err := f.st.GetMetricValuesForPlayer(steamID, []int64{career.ID})
		if err != nil {
			t.Fatalf("GetMetricValuesForPlayer: %v", err)
		}
		if len(rows) != 1 || rows[0].Value == nil {
			t.Fatalf("career rows = %+v, want one non-null value", rows)
		}
		return *rows[0].Value
	}
	before := careerValue()

	// The match becomes ready, and reading its metric computes that match's
	// unit — the store of that unit is what has to reach the career.
	if err := f.st.SetMatchStatus(matchID, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	if _, err := f.st.GetMetricValuesForMatch(matchID, []int64{src.ID}); err != nil {
		t.Fatalf("GetMetricValuesForMatch: %v", err)
	}
	readyIDs, err := f.st.ReadyMatchIDsForPlayer(steamID)
	if err != nil {
		t.Fatalf("ReadyMatchIDsForPlayer: %v", err)
	}
	want := float64(len(readyIDs))
	if got := careerValue(); got != want {
		t.Fatalf("career value = %v after the match became ready, want %v (the match was missing from the pool)",
			got, want)
	}
	if want <= before {
		t.Fatalf("fixture: the new match added nothing (before = %v, want = %v)", before, want)
	}
}
