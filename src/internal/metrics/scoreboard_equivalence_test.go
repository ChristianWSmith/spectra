package metrics

import (
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Value-equivalence proof (design §3.4 acceptance): the seeded metric
// rows a converted scoreboard cell renders must equal the columns today's
// scoreboard serves — the semantic proof the conversion moves no number
// (apart from Q1's ruled zero-denominator edge). Two corpora, because
// they prove different halves:
//
//   - TestFixtureCorpusScoreboardEquivalence runs the committed corpus
//     (testdata/seed.sql) at the SCOREBOARD's grain (scope match:<id>):
//     kast == kastPerMatchSQL and hs_pct == the stored ps.hs_pct hold
//     exactly. adr's stored column cannot serve as its oracle THERE —
//     seed.sql's adr column is an independent hand-written gradient
//     (player_stats carries total_damage=100 while the column says 55),
//     so that corpus pins adr against extract's FORMULA — damage ÷ the
//     match's counted rounds (the seed carries it as the `rounds`
//     denominator) — and the stored-column adr proof runs on the
//     extract-shaped corpus below.
//   - TestExtractShapedScoreboardEquivalence builds the corpus extract
//     actually writes (ADR = total_damage ÷ the match's counted rounds —
//     extract/build.go; HSPct = 100·hs/k — extract/helpers.go pct) and
//     proves the stored-column seeds (adr, hs_pct, kast) equal the
//     columns GetScoreboard serves — plus the kd seed against the
//     store's FLOORED per-match spelling, where Q1's one
//     deliberate divergence lives (zero deaths: ratio's NULLIF → value 0
//     beside N, where the floor MAX(deaths, 1) → the kill count) — and
//     the kda seed (w13d's conversion) against the FLOORED arithmetic
//     GetScoreboard's retired `match_kda` alias used to serve
//     ((kills+assists)/MAX(deaths, 1)). The floored seed CLOSES Q1's
//     edge for KDA: max(sum(deaths), 1) floors the denominator exactly
//     like that spelling, so the zero-death subject agrees on both
//     sides instead of diverging.

// seedDef reads a schema-seeded builtin's DEFINITION (its statement) from
// the store — the SEED is what these tests prove, never a test-local copy.
func seedDef(t *testing.T, st *store.Store, name string) string {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 1, 5000)
	if err != nil {
		t.Fatalf("read seed %q: %v", name, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("seed %q: %d rows, want 1", name, len(res.Rows))
	}
	return res.Rows[0][0].(string)
}

// previewAt runs one seeded statement at the given scope (the scoreboard's
// grain) and keys the rows by subject.
func previewAt(t *testing.T, st *store.Store, expr string, scope string) map[string]float64 {
	t.Helper()
	// One row per subject (no dims in these seeds).
	out := map[string]float64{}
	for _, r := range rawPreviewRows(t, st, expr, scope) {
		out[r.SubjectKey] = rawValue(r)
	}
	return out
}

// oracle runs one independent plain-SQL oracle over the store (the
// test's own query — no engine code involved).
func oracle(t *testing.T, st *store.Store, q string, args ...any) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(q, args, 500, 5000)
	if err != nil {
		t.Fatalf("oracle %q: %v", q, err)
	}
	out := map[string]float64{}
	for _, r := range res.Rows {
		out[r[0].(string)] = toFloat(r[1])
	}
	return out
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
