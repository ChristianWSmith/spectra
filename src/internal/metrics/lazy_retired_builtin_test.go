package metrics

import "testing"

// TestRetiredBuiltinDependentFailsVisibly: a user metric that reads a builtin schema.sql no longer
// seeds gets an error from its read, naming the missing metric, and stores no value for it.
func TestRetiredBuiltinDependentFailsVisibly(t *testing.T) {
	st := seededStore(t)
	InstallReadGate(st)
	m1 := lazyMatch(t, st)
	const retired = "career_clutch_avg_size"
	dep := lazyDependentMetric(t, st, "user_reads_retired",
		"SELECT k.subject_key AS subject_key, k.dim AS dim, k.value AS value FROM metric('"+retired+"') k WHERE k.match_id = :match_id",
		[]string{retired})

	rows, err := st.GetMetricValuesForMatch(m1, []int64{dep})
	if err == nil {
		t.Fatalf("read of a metric over the retired %s = %d rows, want an error", retired, len(rows))
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, dep); n != "0" {
		t.Errorf("dependent stored %s values", n)
	}
}
