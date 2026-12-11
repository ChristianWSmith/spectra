package macroopt

import (
	"strings"
	"testing"
)

// The representation accounting (cost.go): one function, both catalogs.
// The fixtures are hand-countable so every component's rule is pinned by
// an exact expected number.

// TestAccountingFixtureComponentsAreExact prices a two-statement,
// two-definition fixture whose every byte is countable by hand:
//
//	statement 1  "SELECT {{m1}} FROM t"        20 B = 14 plain + 6 invocation
//	statement 2  "SELECT {{m2:a:b}} FROM t"    24 B = 14 plain + 6 invocation
//	                                              + 2 argument + 2 separator
//	definition 1 "x = 1"                        5 B, no slot
//	definition 2 "y = {{1}} AND z = {{2}}"     23 B, 10 B of slots
func TestAccountingFixtureComponentsAreExact(t *testing.T) {
	statements := []string{
		"SELECT {{m1}} FROM t",
		"SELECT {{m2:a:b}} FROM t",
	}
	definitions := []Definition{
		{Name: "m1", Text: "x = 1"},
		{Name: "m2", Text: "y = {{1}} AND z = {{2}}"},
	}
	c := Measure(statements, definitions)
	want := Cost{
		Statements:      44,
		PlainSQL:        28,
		Invocations:     12,
		Arguments:       2,
		ParamSeparators: 2,
		Definitions:     28,
		ParamSlots:      10,
		StatementCount:  2,
		DefinitionCount: 2,
		Total:           72,
	}
	if c != want {
		t.Errorf("Measure = %+v, want %+v", c, want)
	}
	// The partition must hold: components sum back to their subtotals and
	// the subtotals to the total.
	if c.PlainSQL+c.Invocations+c.Arguments+c.ParamSeparators != c.Statements {
		t.Errorf("statement components %d+%d+%d+%d do not sum to %d",
			c.PlainSQL, c.Invocations, c.Arguments, c.ParamSeparators, c.Statements)
	}
	if c.Statements+c.Definitions != c.Total {
		t.Errorf("statements %d + definitions %d != total %d", c.Statements, c.Definitions, c.Total)
	}
}

// TestAccountingCountsStoredArgumentEscaping pins the ambiguity rule: an
// argument is priced exactly as stored, escape characters included.
func TestAccountingCountsStoredArgumentEscaping(t *testing.T) {
	c := Measure([]string{`{{m1:a\:b}}`}, nil)
	if c.Invocations != 6 || c.Arguments != 4 || c.ParamSeparators != 1 || c.PlainSQL != 0 {
		t.Errorf("invocations=%d arguments=%d separators=%d plain=%d, want 6/4/1/0",
			c.Invocations, c.Arguments, c.ParamSeparators, c.PlainSQL)
	}
	if c.Statements != len(`{{m1:a\:b}}`) {
		t.Errorf("statements=%d, want %d", c.Statements, len(`{{m1:a\:b}}`))
	}
}

// TestAccountingSameCatalogTwiceIsIdentical: measuring one catalog twice
// yields the same total (and the same component), so a difference between
// the report's two columns can only come from the catalogs.
func TestAccountingSameCatalogTwiceIsIdentical(t *testing.T) {
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		t.Fatalf("LoadBuiltinCorpus: %v", err)
	}
	o := New(docs, DefaultConfig())
	defs, err := captureToday(o.docs)
	if err != nil {
		t.Fatalf("captureToday: %v", err)
	}
	stmts := make([]string, 0, len(o.docs))
	for _, d := range o.docs {
		stmts = append(stmts, d.seedExpr)
	}
	first := Measure(stmts, defs)
	second := Measure(stmts, defs)
	if first != second {
		t.Errorf("same catalog measured twice: %+v vs %+v", first, second)
	}
	if first.Total != first.Statements+first.Definitions {
		t.Errorf("total %d != statements %d + definitions %d", first.Total, first.Statements, first.Definitions)
	}
}

// TestTodayCatalogAgainstItselfSavesNothing is the sanity check that the
// two sides of the headline are genuinely the same accounting: today's
// catalog priced against itself reports zero bytes and zero percent.
func TestTodayCatalogAgainstItselfSavesNothing(t *testing.T) {
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		t.Fatalf("LoadBuiltinCorpus: %v", err)
	}
	o := New(docs, DefaultConfig())
	defs, err := captureToday(o.docs)
	if err != nil {
		t.Fatalf("captureToday: %v", err)
	}
	stmts := make([]string, 0, len(o.docs))
	for _, d := range o.docs {
		stmts = append(stmts, d.seedExpr)
	}
	c := Measure(stmts, defs)
	saved, ratio := savings(c, c)
	if saved != 0 {
		t.Errorf("saved = %d bytes, want 0", saved)
	}
	if ratio != 0 {
		t.Errorf("ratio = %v, want 0", ratio)
	}
}

// TestReportShowsSavingsHeadlineAndExpandedReference: the report leads
// with absolute and percentage savings against today's catalog and keeps
// the expanded SQL as a clearly labelled reference that cannot move.
func TestReportShowsSavingsHeadlineAndExpandedReference(t *testing.T) {
	m := &Manifest{
		Corpus: CorpusInfo{Metrics: 2, ExpandedBytes: 1000},
		Stats: StatsSnapshot{
			OriginalBytes:        1000,
			OptimizedBytes:       110,
			SavingsBytes:         890,
			CompressionRatio:     0.89,
			MacrosDiscovered:     1,
			MacroInvocationSites: 3,
			Iterations:           2,
		},
		Representation: &RepresentationSnap{
			Today: Cost{
				Statements: 120, PlainSQL: 100, Invocations: 14, Arguments: 4, ParamSeparators: 2,
				Definitions: 80, ParamSlots: 10, StatementCount: 2, DefinitionCount: 1, Total: 200,
			},
			Proposed: Cost{
				Statements: 110, PlainSQL: 96, Invocations: 8, Arguments: 4, ParamSeparators: 2,
				Definitions: 40, ParamSlots: 5, StatementCount: 2, DefinitionCount: 1, Total: 150,
			},
			SavedBytes:       50,
			SavedRatio:       0.25,
			ExpandedSQLBytes: 1000,
		},
	}
	var b strings.Builder
	(&Optimizer{}).Report(&b, m, nil, 0)
	out := b.String()
	for _, want := range []string{
		"Catalog representation cost — proposed vs today (identical accounting)",
		"savings vs today's catalog:  50 B (+25.0%)",
		"today's catalog",
		"proposed catalog",
		"200 B",
		"150 B",
		"Reference — fully expanded SQL (NOT a saving):",
		"1,000 B before and after",
		"byte for byte",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}
