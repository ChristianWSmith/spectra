package metrics

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestStoredTouchedMatchesTheGateDerivedSet pins the two touched sources a
// freshness read judges on: the stored-value predicate (metricValueFreshCond)
// reads metrics.touched as it was stored, while the read gate's UnitFresh
// judges on the set plan re-derives from the same run_expr. The two agree
// because every path derives from that one statement — pinned here for the
// whole catalog (builtins included) plus a user save that reads a physical
// table AND a metric() reference, the shape where the derivations could
// most easily drift apart. The one sanctioned difference is the reference
// table itself (see the loop): metric_values is not an analysis table, so
// the rule axis both freshness spellings clamp on still agrees. A statement
// the engine gate refuses would drop out of the comparison while its stored
// set kept driving freshness, so refusals fail the pin instead of skipping.
func TestStoredTouchedMatchesTheGateDerivedSet(t *testing.T) {
	st := seededStoreWith(t, "")

	// A user save carrying the service's own derivation (CheckRawSave's gate
	// output stored on the row): a statement that reads a table and a
	// reference at once.
	gate, perr, err := CheckRawSave(st,
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id AND EXISTS (SELECT 1 FROM metric('match_trade_rate'))")
	if err != nil || perr != nil {
		t.Fatalf("CheckRawSave: err=%v perr=%v", err, perr)
	}
	if _, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "touched_table_and_ref", Title: "touched_table_and_ref",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id AND EXISTS (SELECT 1 FROM metric('match_trade_rate'))",
		// What metricservice.saveMetric stores: the gate's own touched set.
		Touched: gate.Touched, Origin: "user",
	}, RefNames(gate), false); err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}

	all, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("no metrics in the catalog")
	}
	// A statement the engine gate refuses has no plan, so a read skips it —
	// but its STORED touched set still drives metricValueFreshCond (the
	// stored-value predicate) and the bump selection, which is exactly what
	// this test compares. A skipped row would therefore escape the comparison
	// while its stale stored set keeps classifying freshness, so the skip set
	// is empty today and any entry is a failure: name the row and the refusal
	// rather than dropping it out of the loop.
	var refused []string
	for _, m := range all {
		// The read gate's derivation — plan's exact formula over the gate.
		gt, gerr, gerr2 := GateSQL(m.RunExpr, rawExists(st), engineRawBinds)
		if gerr != nil || gerr2 != nil {
			msg := "unknown refusal"
			if gerr != nil {
				msg = gerr.Message
			} else if gerr2 != nil {
				msg = gerr2.Error()
			}
			refused = append(refused, fmt.Sprintf("%s (%s)", m.Name, msg))
			continue
		}
		derived := store.StoredTouched(gt.Touched, len(gt.Refs) > 0)
		if slices.Equal(m.Touched, derived) {
			continue
		}
		// The sanctioned difference: the save gate adds metric_values to a
		// statement that carries a metric() reference, while the Open
		// backfill's StoredTouched formula adds it only when the statement
		// reads no table at all — so a mixed statement can be stored with
		// and without the reference table. Nothing else may differ.
		if !slices.Contains(derived, "metric_values") || slices.Contains(m.Touched, "metric_values") {
			t.Errorf("metric %s: stored touched = %v, gate derives %v", m.Name, m.Touched, derived)
			continue
		}
		withoutRefTable := make([]string, 0, len(derived))
		for _, table := range derived {
			if table != "metric_values" {
				withoutRefTable = append(withoutRefTable, table)
			}
		}
		if !slices.Equal(m.Touched, withoutRefTable) {
			t.Errorf("metric %s: stored touched = %v, gate derives %v (only metric_values may differ)",
				m.Name, m.Touched, derived)
		}
	}
	// The refusal set is empty today (every stored statement plans), so any
	// entry fails: a row the engine gate refuses never reaches the comparison
	// above, and its stored touched set is still what the stored-value
	// predicate and the bump selection read.
	if len(refused) > 0 {
		t.Errorf("the engine gate refuses %d stored statements, so their stored touched set was never compared: %s",
			len(refused), strings.Join(refused, "; "))
	}
}
