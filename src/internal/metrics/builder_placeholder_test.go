package metrics

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// builderExampleRE reads the metric editor's placeholder const out of its
// source: `const EXAMPLE = '…'` (escapes kept, the strings-audit
// HINT_EXEMPT extractor's own shape — frontend/src/lib/views/
// Builder.svelte#const:EXAMPLE). Reading THE live const keeps the pin on the
// string the app ships, never a copy of it.
var builderExampleRE = regexp.MustCompile(`const\s+EXAMPLE\s*=\s*'((?:[^'\\]|\\.)*)'`)

// TestBuilderExpressionPlaceholderPassesTheSaveGate pins that the SQL example
// the expression box shows while it is empty is a statement the save gate
// accepts, and that it is the metric-language manual's worked example
// verbatim: a placeholder on that power surface must teach a statement that
// saves (the old placeholder taught the retired sugar grammar, which the gate
// refuses).
func TestBuilderExpressionPlaceholderPassesTheSaveGate(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/lib/views/Builder.svelte")
	if err != nil {
		t.Fatalf("read Builder.svelte: %v", err)
	}
	m := builderExampleRE.FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("Builder.svelte no longer declares const EXAMPLE as a single-quoted string")
	}
	// The source text's escapes as JavaScript reads them.
	expr := strings.NewReplacer(`\'`, `'`, `\n`, "\n", `\\`, `\`).Replace(m[1])

	// Verbatim: the manual's Worked examples chapter carries the same text.
	manual, err := os.ReadFile("../../frontend/src/lib/docs/manuals/metric-language.js")
	if err != nil {
		t.Fatalf("read metric-language.js: %v", err)
	}
	if !strings.Contains(string(manual), expr) {
		t.Errorf("the placeholder example is not in the metric-language manual's worked examples verbatim:\n%s", expr)
	}

	// The gate: one read-only statement, the example's one reserved bind
	// supplied, no metric() reference to look up.
	_, gerr, err := GateSQL(expr, lookupOf(), map[string]bool{":match_id": true})
	if err != nil {
		t.Fatalf("gate lookup: %v", err)
	}
	if gerr != nil {
		t.Fatalf("the placeholder example is refused by the save gate: %s", gerr.Message)
	}
}
