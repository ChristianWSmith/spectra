package macroopt

import (
	"testing"
)

// The tokenizer is the foundation every discovery claim rests on: it must
// respect lexical boundaries (quoted identifiers, strings, comments, macro
// invocations), classify keywords, and tile the input with byte offsets so
// every proposed fragment is an exact slice of the source.

func TestTokenizeClassifiesAndTiles(t *testing.T) {
	sql := `SELECT ps.kills, 'it''s fine' AS s FROM player_stats ps
 WHERE ps.match_id = :match_id AND ps.steam_id = :steam_id -- trailing comment
   AND x IN (?, ?2) AND y >= 0.5e3 AND z = "quoted" AND w = ` + "`" + `bt` + "`" + `
   AND m = metric('match_adr') /* block */ AND {{KILLS_CTE}} IS NOT NULL`
	toks := Tokenize(sql)
	if len(toks) == 0 {
		t.Fatal("no tokens")
	}
	// Offsets tile the input: first token starts at 0, each token starts
	// where the previous ended (whitespace is not a token), last ends at len.
	if toks[0].Start != 0 {
		t.Errorf("first token starts at %d, want 0", toks[0].Start)
	}
	for i := 1; i < len(toks); i++ {
		if toks[i].Start < toks[i-1].End {
			t.Errorf("token %d starts at %d, before previous end %d", i, toks[i].Start, toks[i-1].End)
		}
	}
	if toks[len(toks)-1].End != len(sql) {
		t.Errorf("last token ends at %d, want %d", toks[len(toks)-1].End, len(sql))
	}
	kinds := map[string]TokKind{}
	for _, tk := range toks {
		kinds[tk.text(sql)] = tk.Kind
	}
	want := map[string]TokKind{
		"SELECT":              TokKeyword,
		"ps":                  TokIdent,
		"kills":               TokIdent,
		"'it''s fine'":        TokString,
		"FROM":                TokKeyword,
		":match_id":           TokBind,
		"?":                   TokBind,
		"?2":                  TokBind,
		">=":                  TokOperator,
		"0.5e3":               TokNumber,
		`"quoted"`:            TokIdent,
		"`bt`":                TokIdent,
		"-- trailing comment": TokComment,
		"/* block */":         TokComment,
		"{{KILLS_CTE}}":       TokMacro,
		"(":                   TokPunct,
	}
	for text, kind := range want {
		got, ok := kinds[text]
		if !ok {
			t.Errorf("missing token %q", text)
			continue
		}
		if got != kind {
			t.Errorf("token %q kind = %v, want %v", text, got, kind)
		}
	}
}

func TestTokenizeMacroTokenHonorsEscapes(t *testing.T) {
	// A macro invocation whose escaped argument ends in `\}` must not be
	// cut short at the first adjacent `}}` — the tokenizer and
	// parseInvocation must agree on where the invocation ends (the bug
	// that once let a later extraction eat into an earlier invocation).
	sql := `{{opt_042:\{\{opt_013\}\}}} next`
	toks := Tokenize(sql)
	if len(toks) != 2 || toks[0].Kind != TokMacro {
		t.Fatalf("tokens = %+v, want one macro token then one other", toks)
	}
	if got := toks[0].text(sql); got != `{{opt_042:\{\{opt_013\}\}}}` {
		t.Errorf("macro token = %q", got)
	}
	if _, _, _, ok := parseInvocation(sql, 0); !ok {
		t.Error("parseInvocation does not accept the same span the tokenizer took")
	}
}

func TestTokenizeStrayBraceDoesNotSwallowInput(t *testing.T) {
	toks := Tokenize(`{{no close here AND x = 1`)
	if len(toks) < 3 {
		t.Fatalf("tokens = %+v", toks)
	}
	if toks[0].Kind != TokPunct || toks[0].text(`{{no close here AND x = 1`) != "{" {
		t.Errorf("first token = %+v, want a single { punct", toks[0])
	}
}

func TestKeywordOnlyRule(t *testing.T) {
	cases := []struct {
		sql     string
		keyword bool
	}{
		{"SELECT DISTINCT FROM WHERE", true},
		{"WHERE match_id = ?", false},
		{"COUNT(*) FILTER (WHERE is_kill = 1)", false},
		{"SELECT player_id FROM events WHERE match_id = ?", false},
		{"GROUP BY", true},
		{"AND OR NOT", true},
		{"NOT (x = 1)", false},
		{"CASE WHEN END", true},
		{"{{1}} SELECT FROM", true}, // a parameter slot is not content either
	}
	for _, c := range cases {
		if got := keywordOnly(Tokenize(c.sql)); got != c.keyword {
			t.Errorf("keywordOnly(%q) = %v, want %v", c.sql, got, c.keyword)
		}
	}
}

func TestSQLiteKeywordListIsComplete(t *testing.T) {
	// The rule needs accurate keyword recognition: pin the count to
	// SQLite's published 147-element list and a few members both ways.
	if len(sqlKeywords) != 147 {
		t.Errorf("sqlKeywords has %d entries, want 147", len(sqlKeywords))
	}
	for _, k := range []string{"SELECT", "WHERE", "FILTER", "WINDOW", "RECURSIVE", "SAVEPOINT", "ABORT"} {
		if !isSQLKeyword(k) {
			t.Errorf("%q not recognized as a keyword", k)
		}
	}
	for _, k := range []string{"player_stats", "match_id", "steam_id", "kills", "capped_dmg", "value"} {
		if isSQLKeyword(k) {
			t.Errorf("%q wrongly recognized as a keyword", k)
		}
	}
}
