package metrics

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestLibraryReadsWithoutSweepMatchEager (LAZY-METRICS-PLAN.md phase 6): on a
// seeded library with no sweep, every match-grain value comes back from reads
// alone, and each read equals the eager sweep-era row (RunRaw over the same
// units, eagertest's order) for the same match and metric. Nothing is stored
// before the first read. Metric ids differ per store, so rows compare on the
// metric name.
func TestLibraryReadsWithoutSweepMatchEager(t *testing.T) {
	lazy := seededStore(t)
	InstallReadGate(lazy)
	if n := lazyCount(t, lazy, `SELECT COUNT(*) FROM metric_values`); n != "0" {
		t.Fatalf("rows stored before any read = %s, want 0 (no sweep runs on open)", n)
	}

	eager := seededStore(t)
	if err := eagerAll(context.Background(), eager); err != nil {
		t.Fatalf("eagerAll: %v", err)
	}

	names := func(st *store.Store) map[int64]string {
		all, err := st.ListMetrics()
		if err != nil {
			t.Fatalf("ListMetrics: %v", err)
		}
		out := map[int64]string{}
		for _, m := range all {
			out[m.ID] = m.Name
		}
		return out
	}
	lazyNames, eagerNames := names(lazy), names(eager)
	keys := func(rows []models.MetricValue, byID map[int64]string) []string {
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			v := "NULL"
			if r.Value != nil {
				v = fmt.Sprint(*r.Value)
			}
			out = append(out, fmt.Sprintf("%s|%s|%s|%s|%s", byID[r.MetricID], r.SubjectKey, r.Dim, v, r.ValueKey))
		}
		sort.Strings(out)
		return out
	}

	res, err := lazy.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 1000, 5000)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(res.Rows) == 0 {
		t.Fatal("the seeded library has no matches")
	}
	total := 0
	for _, row := range res.Rows {
		matchID := row[0].(int64)
		got, err := lazy.GetMetricValuesForMatch(matchID, nil)
		if err != nil {
			t.Fatalf("lazy read of match %d: %v", matchID, err)
		}
		want, err := eager.GetMetricValuesForMatch(matchID, nil)
		if err != nil {
			t.Fatalf("eager read of match %d: %v", matchID, err)
		}
		g, w := keys(got, lazyNames), keys(want, eagerNames)
		if strings.Join(g, "\n") != strings.Join(w, "\n") {
			t.Fatalf("match %d: lazy rows differ from the eager rows\nlazy:  %v\neager: %v", matchID, g, w)
		}
		total += len(g)
	}
	if total == 0 {
		t.Fatal("no match-grain value was read on the seeded library")
	}
}
