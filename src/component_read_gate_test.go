package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestComponentQueryRefusesMetricValuesMetricRefReadsFresh: the component
// read surface refuses metric_values by name and names the replacement,
// while a metric(...) reference (the freshness-checked read a component
// reaches through getMetricValuesForMatch) still returns the stored value.
// DATA-BOUNDARY-EXCEPTION-7 — A component may read RECORDS live through query(); a view never runs SQL for a STATISTIC; declared in PRODUCT.md carve-out 2 (component record reads).
func TestComponentQueryRefusesMetricValuesMetricRefReadsFresh(t *testing.T) {
	f := newSeededFixture(t)
	x := f.save(t, models.MetricRow{Name: "comp_gate_source", Expr: refSource})
	eagerCompute(t, f.st)

	qs := &QueryService{st: f.st}
	res, err := qs.ComponentQuery(fmt.Sprintf(`SELECT value FROM metric_values WHERE metric_id = %d`, x.ID))
	if err != nil {
		t.Fatalf("ComponentQuery transport error: %v", err)
	}
	if !strings.Contains(res.Err, "stored metric values") || !strings.Contains(res.Err, "use metric(...) so stale rows are excluded") {
		t.Fatalf("Err = %q, want a refusal naming stored metric values and the metric(...) replacement", res.Err)
	}

	for _, table := range []string{"metric_runs", "metric_deps"} {
		res, err := qs.ComponentQuery(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, table))
		if err != nil {
			t.Fatalf("ComponentQuery(%s) transport error: %v", table, err)
		}
		if !strings.Contains(res.Err, "stored metric values") || !strings.Contains(res.Err, "use metric(...) so stale rows are excluded") {
			t.Fatalf("%s Err = %q, want the same refusal as metric_values", table, res.Err)
		}
	}

	raw, err := qs.ComponentQuery(`SELECT COUNT(*) AS n FROM events`)
	if err != nil || raw.Err != "" {
		t.Fatalf("raw-table component read refused: err=%v res.Err=%q", err, raw.Err)
	}

	// The freeze-end loadout table (the gear expansion's read) is a fact
	// table like events: a component may read it directly, and only the
	// stored-value tables above are refused.
	gear, err := qs.ComponentQuery(`SELECT COUNT(*) AS n FROM round_player_freeze_gear`)
	if err != nil || gear.Err != "" {
		t.Fatalf("round_player_freeze_gear component read refused: err=%v res.Err=%q", err, gear.Err)
	}

	stored := rawStored(t, f.st, x.ID)
	if len(stored) == 0 {
		t.Fatal("sweep stored no rows for the source metric")
	}
	got, err := f.svc.GetMetricValuesForMatch(stored[0].Match, []int64{x.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("metric(...) freshness path returned no rows for a swept metric")
	}
}
