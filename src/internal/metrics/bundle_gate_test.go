package metrics

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// noBuiltins is a builtin lookup that knows no metric: a bundle reads only its own names.
func noBuiltins(string) (bool, error) { return false, nil }

const plainStmt = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"

// TestCheckBundleResolvesRefsInBundle: a metric may read another metric the bundle carries,
// and the result carries its run form and its dependency edge.
func TestCheckBundleResolvesRefsInBundle(t *testing.T) {
	out, err := CheckBundle([]BundleMetric{
		{Name: "a", Expr: "SELECT subject_key, dim, value + 1 AS value FROM metric('b') WHERE :match_id > 0"},
		{Name: "b", Expr: plainStmt},
	}, noBuiltins)
	if err != nil {
		t.Fatalf("CheckBundle(a reads bundled b): %v", err)
	}
	if len(out) != 2 || len(out[0].Deps) != 1 || out[0].Deps[0] != "b" {
		t.Fatalf("deps = %+v, want a to depend on b", out)
	}
	if out[1].RunExpr != plainStmt {
		t.Errorf("run form of b = %q, want the plain statement", out[1].RunExpr)
	}
}

// TestCheckBundleRefOutsideBundleNamesTheFix: a reference to a metric the bundle does not carry
// is refused with the message that tells the user to include it.
func TestCheckBundleRefOutsideBundleNamesTheFix(t *testing.T) {
	_, err := CheckBundle([]BundleMetric{
		{Name: "a", Expr: "SELECT subject_key, dim, value FROM metric('user_only') WHERE :match_id > 0"},
	}, noBuiltins)
	if err == nil || !strings.Contains(err.Error(), `reads metric "user_only"`) ||
		!strings.Contains(err.Error(), "include that metric in the plugin") {
		t.Fatalf("CheckBundle(unbundled ref) = %v, want the include-that-metric message", err)
	}
}

// TestCheckBundleRefusesCyclesAndDuplicates: cycles among bundled metrics, a self reference,
// a repeated name and a name outside the manifest rule are each refused.
func TestCheckBundleRefusesCyclesAndDuplicates(t *testing.T) {
	ab := func(a, b string) []BundleMetric {
		return []BundleMetric{
			{Name: "a", Expr: "SELECT subject_key, dim, value FROM metric('" + b + "') WHERE :match_id > 0"},
			{Name: "b", Expr: "SELECT subject_key, dim, value FROM metric('" + a + "') WHERE :match_id > 0"},
		}
	}
	cases := []struct {
		name string
		ms   []BundleMetric
		want string
	}{
		{"two-cycle", ab("a", "b"), "cycle"},
		{"self", []BundleMetric{{Name: "a", Expr: "SELECT subject_key, dim, value FROM metric('a') WHERE :match_id > 0"}}, "cycle"},
		{"duplicate", []BundleMetric{{Name: "a", Expr: plainStmt}, {Name: "a", Expr: plainStmt}}, "listed twice"},
		{"bad-name", []BundleMetric{{Name: "My Metric", Expr: plainStmt}}, "must match"},
	}
	for _, c := range cases {
		if _, err := CheckBundle(c.ms, noBuiltins); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: CheckBundle = %v, want %q", c.name, err, c.want)
		}
	}
}

// TestBuiltinSeedsPassBundleGate is the invariant behind the shared gate: every built-in
// statement CheckRawSave accepts is accepted by the bundle gate too, carried with the built-in
// metrics it reads (a built-in that reads another built-in ships with that one).
func TestBuiltinSeedsPassBundleGate(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rows, err := st.ListMetrics()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.MetricRow{}
	for _, r := range rows {
		if r.Origin == "builtin" {
			byName[r.Name] = r
		}
	}
	if len(byName) == 0 {
		t.Fatal("no builtin metrics in the seeded store")
	}
	accepted := 0
	for name, row := range byName {
		g, perr, err := CheckRawSave(st, row.Expr)
		if err != nil || perr != nil {
			// A live-scope built-in (it binds :map and the like) is refused at save by design:
			// the invariant covers what the save accepts.
			continue
		}
		accepted++
		// The closure of the built-ins this one reads, in the bundle's terms.
		closure := []BundleMetric{{Name: name, Expr: row.Expr}}
		seen := map[string]bool{name: true}
		for queue := RefNames(g); len(queue) > 0; queue = queue[1:] {
			ref := queue[0]
			if seen[ref] {
				continue
			}
			seen[ref] = true
			dep, ok := byName[ref]
			if !ok {
				t.Fatalf("builtin %q reads %q, which is not a builtin", name, ref)
			}
			closure = append(closure, BundleMetric{Name: ref, Expr: dep.Expr})
			dg, _, _ := CheckRawSave(st, dep.Expr)
			queue = append(queue, RefNames(dg)...)
		}
		if _, err := CheckBundle(closure, BuiltinLookup(st)); err != nil {
			t.Errorf("builtin %q passes the save gate but not the bundle gate: %v", name, err)
		}
	}
	if accepted == 0 {
		t.Fatal("no builtin passed the save gate: the invariant checked nothing")
	}
}
