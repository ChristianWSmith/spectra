package store

import (
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The stored catalog's two derived columns: run_expr is the expansion of the
// macro form the editor shows, and metric_deps holds exactly the metric()
// references that run_expr carries. Both are derived once (at Open for the
// builtins' run forms and edges, at save for a user's or plugin's row) and
// then read by every gate, run and dependency cascade — so a rewrite of one
// side without the other is silent: reads run SQL the row never showed, and
// the cascade walks edges that no longer name what the statement references.

// TestRunExprIsTheExpandedMacroForm pins expr ⇄ run_expr for EVERY row of
// metrics (builtin, user, plugin): ExpandMetricMacros(m.Expr) is m.RunExpr,
// byte for byte. The two forms are written together on every path that can
// write a row (Open's fillRunExprs, SaveMetricWithDeps, ReplacePluginMetrics),
// so this passes by construction — a failure is real drift, not a loose
// assertion: the stored run form is what every read, gate and dependency walk
// executes, and if it is not the expansion of the stored macro form the
// editor's formula no longer describes what runs.
func TestRunExprIsTheExpandedMacroForm(t *testing.T) {
	s := mustOpenMemory(t)
	seedUserAndPluginRows(t, s)
	checkRunExprs(t, s)
}

// checkRunExprs is the run-form assertion over an already-opened catalog.
func checkRunExprs(t *testing.T, s *Store) {
	t.Helper()
	all, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	// Vacuity floor: a catalog too small to hold the shipped seeds would
	// make this pass over an empty loop (same floor TestBuiltinsDeriveTouchedAtOpen
	// holds on the builtin count).
	if len(all) < 447 {
		t.Fatalf("catalog has %d metrics, want at least the 447 shipped builtins", len(all))
	}
	for _, m := range all {
		run, err := ExpandMetricMacros(m.Expr)
		if err != nil {
			t.Errorf("metric %q (origin %s): its stored macro form does not expand: %v", m.Name, m.Origin, err)
			continue
		}
		if run == m.RunExpr {
			continue
		}
		at := firstDivergence(run, m.RunExpr)
		t.Errorf("metric %q (origin %s): run_expr diverges from its macro form at byte %d\nmacro form here: %s\nrun_expr here:   %s",
			m.Name, m.Origin, at, divergenceWindow(run, at), divergenceWindow(m.RunExpr, at))
	}
}

// divergenceWindow is ±48 bytes around an offset, for a failure message a
// reader can act on without dumping a whole statement.
func divergenceWindow(s string, at int) string {
	const half = 48
	lo, hi := at-half, at+half
	if lo < 0 {
		lo = 0
	}
	if hi > len(s) {
		hi = len(s)
	}
	return "…" + s[lo:hi] + "…"
}

// firstDivergence is the byte offset where two strings first differ (the
// length of the shorter when one is a prefix of the other).
func firstDivergence(a, b string) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return i
}

// TestStoredDependencyEdgesMatchRunExprRefs pins metric_deps ⇄ run_expr for
// EVERY row: the stored edge set is exactly the set of metric() references
// AnalyzeMetricSQL derives from the row's run form. The cascade
// (dependentsOfName → invalidateDependents) walks metric_deps and nothing
// else, while the references live in the SQL — so a run_expr rewritten after
// save (a tool re-rendering stored metric SQL) leaves user and plugin edges
// frozen at the pre-rewrite ref set: a rule edit that should mark a dependent
// behind does not, and stale numbers read fresh (under-invalidation — the
// loop's original defect class). The opposite
// direction (an edge with no matching ref) over-invalidates, which is only a
// wasted recompute, but is asserted too: the two sets are one contract.
// A run form the gate refuses cannot be walked at all, so it fails here with
// the refusal rather than being skipped.
func TestStoredDependencyEdgesMatchRunExprRefs(t *testing.T) {
	s := mustOpenMemory(t)
	seedUserAndPluginRows(t, s)
	checkDepEdges(t, s)
}

// seedUserAndPluginRows adds one user row and one plugin row to the shipped
// catalog, each referencing another metric, so the catalog-wide assertions
// run over every origin that can hold a row instead of only the builtins
// Open derives. The edges are derived from the run form the same way the
// service and the plugin loader do (their refs come from the statement
// gate), and the run forms are left for the save path to fill in, exactly
// as a save stores them.
func seedUserAndPluginRows(t *testing.T, s *Store) {
	t.Helper()
	const userExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id AND EXISTS (SELECT 1 FROM metric('match_trade_rate'))"
	if _, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "user_metric_reading_a_builtin", Title: "user_metric_reading_a_builtin",
		Expr: userExpr, Origin: "user",
	}, refsOf(t, userExpr), false); err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	const pluginExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id AND EXISTS (SELECT 1 FROM metric('match_adr'))"
	if err := s.ReplacePluginMetrics("fixture-plugin", []PluginMetricDef{{
		Name: "plugin_metric_reading_a_builtin", Title: "plugin_metric_reading_a_builtin",
		Expr: pluginExpr, Deps: refsOf(t, pluginExpr),
	}}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
}

// refsOf is the deduplicated metric() reference set of a statement, derived
// through the statement gate — the same derivation the save path stores as
// metric_deps edges.
func refsOf(t *testing.T, expr string) []string {
	t.Helper()
	run, err := ExpandMetricMacros(expr)
	if err != nil {
		t.Fatalf("expand %q: %v", expr, err)
	}
	st, gerr := AnalyzeMetricSQL(run, nil)
	if gerr != nil {
		t.Fatalf("gate %q: %s", expr, gerr.Message)
	}
	var out []string
	for _, r := range st.Refs {
		if !slices.Contains(out, r.Name) {
			out = append(out, r.Name)
		}
	}
	return out
}

// checkDepEdges is the dependency-edge assertion over an already-opened catalog.
func checkDepEdges(t *testing.T, s *Store) {
	t.Helper()
	all, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	if len(all) < 447 {
		t.Fatalf("catalog has %d metrics, want at least the 447 shipped builtins", len(all))
	}
	edges, err := s.ListMetricEdges()
	if err != nil {
		t.Fatalf("ListMetricEdges: %v", err)
	}
	for _, m := range all {
		st, gerr := AnalyzeMetricSQL(m.RunExpr, nil)
		if gerr != nil {
			t.Errorf("metric %q (origin %s): run form refused by the gate (%s) — its references cannot be derived, so no edge set can be right",
				m.Name, m.Origin, gerr.Message)
			continue
		}
		want := map[string]bool{}
		for _, r := range st.Refs {
			want[r.Name] = true
		}
		got := map[string]bool{}
		for _, d := range edges[m.Name] {
			got[d] = true
		}
		var missing, extra []string
		for n := range want {
			if !got[n] {
				missing = append(missing, n)
			}
		}
		for n := range got {
			if !want[n] {
				extra = append(extra, n)
			}
		}
		if len(missing) == 0 && len(extra) == 0 {
			continue
		}
		slices.Sort(missing)
		slices.Sort(extra)
		t.Errorf("metric %q (origin %s): stored edges %v do not match its run form's references (missing %v, extra %v)",
			m.Name, m.Origin, edges[m.Name], missing, extra)
	}
}
