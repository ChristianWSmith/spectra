package metrics

import (
	"database/sql"
	"testing"
)

// aliveExample2vX is the macro documentation's 2vX example (metric-language.js, Macros):
// the kill ticks where one side has two players alive and the other has three or more,
// per side and round. It must pass the same save gate as a user metric, and run.
const aliveExample2vX = `{{ALIVE_CTE}} SELECT a.side AS subject_key, CAST(a.round AS TEXT) AS dim, COUNT(*) AS value FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.match_id = :match_id AND a.n = 2 AND b.n >= 3 GROUP BY a.side, a.round`

// TestAliveMacroExampleSavesAndRuns: the documented ALIVE_CTE example is accepted by
// CheckRawSave (the save gate, macros expanded first) and runs on every match of the corpus.
func TestAliveMacroExampleSavesAndRuns(t *testing.T) {
	st := seededStore(t)
	g, gerr, err := CheckRawSave(st, aliveExample2vX)
	if err != nil {
		t.Fatalf("CheckRawSave: %v", err)
	}
	if gerr != nil {
		t.Fatalf("CheckRawSave refused the documented example: %s", gerr.Message)
	}
	for _, b := range g.Binds {
		if b != ":match_id" {
			t.Fatalf("binds = %v, want only :match_id", g.Binds)
		}
	}
	total := 0
	for _, id := range corpusMatchIDs(t, st) {
		res, err := st.QueryMetric(t.Context(), g.Expanded, []any{sql.Named("match_id", id)})
		if err != nil {
			t.Fatalf("run example on match %d: %v", id, err)
		}
		total += len(res.Rows)
	}
	t.Logf("2vX example: %d subject-dim rows over the corpus", total)
}
