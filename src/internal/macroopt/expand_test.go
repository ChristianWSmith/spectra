package macroopt

import (
	"strings"
	"testing"
)

// The provisional invocation syntax: escape/parse round-trips, definition
// rendering, nested references, and the fixpoint expander the validator
// runs before the production pipeline.

func TestEscapeArgRoundTrip(t *testing.T) {
	for _, s := range []string{
		"ps.steam_id",
		":match_id",
		"a.b = c AND d",
		"{{opt_001}}",
		"'it''s'",
		`weird \ text`,
		"}{}:",
	} {
		esc := escapeArg(s)
		if strings.ContainsAny(esc, ":{}") && !strings.Contains(esc, "\\") {
			t.Errorf("escapeArg(%q) = %q, not escaped", s, esc)
		}
		if got := unescapeArg(esc); got != s {
			t.Errorf("unescapeArg(escapeArg(%q)) = %q", s, got)
		}
	}
}

func TestInvocationParseRoundTrip(t *testing.T) {
	cases := []struct {
		inv  string
		name string
		args []string
	}{
		{"{{opt_001}}", "opt_001", nil},
		{"{{opt_002:ps}}", "opt_002", []string{"ps"}},
		{"{{opt_003:ps.kills:deaths}}", "opt_003", []string{"ps.kills", "deaths"}},
		{"{{opt_004:a\\:b:c\\:d}}", "opt_004", []string{`a\:b`, `c\:d`}},
	}
	for _, c := range cases {
		name, args, end, ok := parseInvocation(c.inv, 0)
		if !ok || end != len(c.inv) || name != c.name {
			t.Errorf("parseInvocation(%q) = (%q, %v, %d, %v)", c.inv, name, args, end, ok)
			continue
		}
		if len(args) != len(c.args) {
			t.Errorf("parseInvocation(%q) args = %v, want %v", c.inv, args, c.args)
			continue
		}
		for i := range args {
			if args[i] != c.args[i] {
				t.Errorf("parseInvocation(%q) arg %d = %q, want %q", c.inv, i, args[i], c.args[i])
			}
		}
		// Re-rendering the parsed pieces must reproduce the invocation.
		escaped := make([]string, len(args))
		for i, a := range args {
			escaped[i] = escapeArg(unescapeArg(a))
		}
		if got := invocation(c.name, escaped); got != c.inv {
			t.Errorf("re-render of %q = %q", c.inv, got)
		}
	}
}

func TestExpandProposedNestedAndFixpoint(t *testing.T) {
	macros := map[string]*proposedMacro{
		"opt_001": {ID: "opt_001", Definition: "match_id = :match_id"},
		"opt_002": {ID: "opt_002", Definition: "WHERE {{1}} AND {{opt_001}}", Params: 1},
	}
	// The definition references an older macro; the argument itself
	// carries another invocation (escaped in the expression, raw after
	// substitution) — both must expand, to a fixpoint.
	expr := `SELECT1 FROM t {{opt_002:ps.kills}}{{opt_002:\{\{opt_001\}\}}}`
	got, err := expandProposed(expr, macros)
	if err != nil {
		t.Fatalf("expandProposed: %v", err)
	}
	want := "SELECT1 FROM t WHERE ps.kills AND match_id = :match_idWHERE match_id = :match_id AND match_id = :match_id"
	if got != want {
		t.Errorf("expandProposed =\n%q\nwant\n%q", got, want)
	}
}

func TestExpandProposedRejectsArityMismatch(t *testing.T) {
	macros := map[string]*proposedMacro{
		"opt_001": {ID: "opt_001", Definition: "{{1}}", Params: 1},
	}
	if _, err := expandProposed(`x {{opt_001:a:b}}`, macros); err == nil {
		t.Error("want arity error for two arguments to a one-parameter macro")
	}
	if _, err := expandProposed(`x {{opt_999:a}}`, macros); err == nil {
		t.Error("want unknown-macro error")
	}
}

func TestRenderMacroSubstitutesRaw(t *testing.T) {
	m := &proposedMacro{ID: "opt_001", Definition: "A {{1}} B {{2}} C", Params: 2}
	got, err := renderMacro(m, []string{"x = 1", "y"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "A x = 1 B y C" {
		t.Errorf("renderMacro = %q", got)
	}
}

func TestValidateMacrosFlagsForwardReference(t *testing.T) {
	o := &Optimizer{byID: map[string]*proposedMacro{}}
	o.macros = []*proposedMacro{
		{ID: "opt_001", Definition: "ok {{1}}", Params: 1},
		{ID: "opt_002", Definition: "bad {{opt_002}}", Params: 0},
	}
	for _, m := range o.macros {
		o.byID[m.ID] = m
	}
	fails := o.ValidateMacros()
	if len(fails) != 1 || fails[0].Metric != "opt_002" {
		t.Errorf("fails = %+v, want the self-referencing opt_002", fails)
	}
}
