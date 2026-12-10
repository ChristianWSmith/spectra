package macroopt

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// End-to-end optimizer tests over synthetic corpora shaped like Spectra's
// real SQL (events, player_stats, players, rounds, round_economy,
// player_round_stats, matches). Every test that extracts anything also
// proves the spec §7 guarantee: the proposed expression reconstructs the
// original expansion exactly, through the production expander.

// testConfig relaxes the scoring floors so small fixtures can pay for a
// macro; the structural bounds (keyword rule, fixed structure, parameter
// count) stay at their shipped values.
func testConfig() Config {
	cfg := DefaultConfig()
	cfg.MacroPenalty = 5
	cfg.MinNetSavings = 5
	cfg.WindowSpan = 4
	return cfg
}

// paramConfig additionally suppresses literal extraction (the literal
// minimum length is set out of reach) so a parameterized-discovery test
// observes parameterized candidates on the untouched corpus instead of
// watching a literal absorb the shared context first. The parameterized
// search still seeds from the literal search's frequent sequences.
func paramConfig() Config {
	cfg := testConfig()
	cfg.MinFragmentChars = 1 << 20
	cfg.MinNetSavings = 1
	return cfg
}

func testDocs(sqls ...string) []MetricDoc {
	docs := make([]MetricDoc, len(sqls))
	for i, s := range sqls {
		docs[i] = MetricDoc{
			Name:     fmt.Sprintf("metric_%02d", i+1),
			SeedExpr: s,
			Expanded: s,
		}
	}
	return docs
}

// runOpt optimizes a synthetic corpus and fails the test if any metric
// does not reconstruct exactly (the universal correctness claim).
func runOpt(t *testing.T, sqls []string, cfg Config) *Optimizer {
	t.Helper()
	o := New(testDocs(sqls...), cfg)
	o.Optimize()
	assertReconstructs(t, o)
	return o
}

func assertReconstructs(t *testing.T, o *Optimizer) {
	t.Helper()
	fails := o.Validate()
	fails = append(fails, o.ValidateMacros()...)
	if len(fails) > 0 {
		t.Fatalf("reconstruction failed: %+v", fails)
	}
}

func macroByDef(o *Optimizer, substr string) *proposedMacro {
	for _, m := range o.macros {
		if strings.Contains(m.Definition, substr) {
			return m
		}
	}
	return nil
}

// allSites walks a text for invocations of known macros at every nesting
// depth: top-level sites plus the sites carried inside their arguments
// (a later macro may have absorbed an earlier one's invocation).
func allSites(text string, macros map[string]*proposedMacro) []invocationSite {
	var out []invocationSite
	for _, site := range scanInvocations(text, macros) {
		out = append(out, site)
		for _, a := range site.args {
			out = append(out, allSites(a, macros)...)
		}
	}
	return out
}

// invocationArgs returns the raw arguments of the first invocation of id in
// a doc's optimized text, at any nesting depth.
func invocationArgs(d *doc, macros map[string]*proposedMacro, id string) []string {
	for _, site := range allSites(d.text, macros) {
		if site.id == id {
			return site.args
		}
	}
	return nil
}

// defs lists extracted definitions for failure messages.
func defs(o *Optimizer) []string {
	out := make([]string, len(o.macros))
	for i, m := range o.macros {
		out[i] = m.ID + "=" + m.Definition
	}
	return out
}

func TestLiteralRepeatedFragmentExtraction(t *testing.T) {
	const frag = "WHERE m.match_id = :match_id AND m.steam_id = :steam_id AND m.won = 1"
	sqls := []string{
		"SELECT a FROM player_stats m " + frag + " ORDER BY a",
		"SELECT b FROM rounds m " + frag + " ORDER BY b",
		"SELECT c FROM matches m " + frag + " ORDER BY c",
	}
	o := runOpt(t, sqls, testConfig())
	m := macroByDef(o, frag)
	if m == nil {
		t.Fatalf("literal macro %q not extracted; macros: %d", frag, len(o.macros))
	}
	if m.Params != 0 {
		t.Errorf("literal macro has %d params", m.Params)
	}
	for i := range o.docs {
		if !strings.Contains(o.docs[i].text, "{{opt_") {
			t.Errorf("metric %d not rewritten: %q", i, o.docs[i].text)
		}
	}
	if o.docs[0].text == sqls[0] {
		t.Error("no compression happened")
	}
}

func TestParameterizedExtractionDifferingIdentifiers(t *testing.T) {
	// The events-column family of spec §2B: the same statement shape with
	// a different kind literal and column in each metric.
	sqls := []string{
		"SELECT COUNT(*) FROM events e JOIN player_stats ps ON ps.match_id = e.match_id WHERE e.kind = 'kill' AND e.attacker <> '' GROUP BY e.round",
		"SELECT COUNT(*) FROM events e JOIN player_stats ps ON ps.match_id = e.match_id WHERE e.kind = 'damage' AND e.victim <> '' GROUP BY e.round",
		"SELECT COUNT(*) FROM events e JOIN player_stats ps ON ps.match_id = e.match_id WHERE e.kind = 'flash' AND e.assister <> '' GROUP BY e.round",
		"SELECT COUNT(*) FROM events e JOIN player_stats ps ON ps.match_id = e.match_id WHERE e.kind = 'smoke' AND e.thrower <> '' GROUP BY e.round",
	}
	o := runOpt(t, sqls, paramConfig())
	var param *proposedMacro
	for _, m := range o.macros {
		if m.Params > 0 {
			param = m
			break
		}
	}
	if param == nil {
		t.Fatalf("no parameterized macro extracted; macros: %+v", defs(o))
	}
	// The parameterized macro must actually carry varying arguments.
	found := false
	for _, d := range o.docs {
		for _, a := range invocationArgs(d, o.byID, param.ID) {
			if a != "" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("parameterized macro %s never invoked with arguments (def %q)", param.ID, param.Definition)
	}
}

func TestParameterizedMultiTokenArgument(t *testing.T) {
	// The varying region spans three tokens (`kills * 2` vs `deaths * 3`…):
	// one slot must absorb the whole run, not just its first token.
	sqls := []string{
		"SELECT 1 AS pad, SUM(kills * 2) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
		"SELECT 1 AS pad, SUM(deaths / 3) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
		"SELECT 1 AS pad, SUM(assists % 4) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
		"SELECT 1 AS pad, SUM(trades - 5) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
	}
	o := runOpt(t, sqls, paramConfig())
	multi := false
	for _, d := range o.docs {
		for _, site := range scanInvocations(d.text, o.byID) {
			for _, a := range site.args {
				if len(strings.Fields(a)) >= 3 {
					multi = true
				}
			}
		}
	}
	if !multi {
		t.Fatalf("no invocation carried a multi-token argument; macros: %+v", defs(o))
	}
}

func TestParameterizedNonIdentifierArgument(t *testing.T) {
	// Numeric literals are valid parameter content (spec §2B).
	sqls := []string{
		"SELECT round FROM player_stats WHERE match_id = :match_id ORDER BY round DESC LIMIT 5",
		"SELECT round FROM player_stats WHERE match_id = :match_id ORDER BY round DESC LIMIT 10",
		"SELECT round FROM player_stats WHERE match_id = :match_id ORDER BY round DESC LIMIT 20",
		"SELECT round FROM player_stats WHERE match_id = :match_id ORDER BY round DESC LIMIT 50",
	}
	o := runOpt(t, sqls, paramConfig())
	numeric := false
	for _, d := range o.docs {
		for _, site := range scanInvocations(d.text, o.byID) {
			for _, a := range site.args {
				switch strings.TrimSpace(a) {
				case "5", "10", "20", "50":
					numeric = true
				}
			}
		}
	}
	if !numeric {
		t.Fatalf("no invocation carried a numeric literal argument; macros: %+v", defs(o))
	}
}

func TestParameterizedMultipleIndependentSlots(t *testing.T) {
	// Two varying regions inside one window must become two independent
	// parameters, each bound at every invocation. The capability is pinned
	// where it lives: discovery and scoring (the greedy loop may still
	// pick a higher-net single-slot neighbor first on this fixture).
	sqls := []string{
		"SELECT 1 AS pad, SUM(kills + assists) AS v FROM player_stats WHERE match_id = :match_id AND round > 0",
		"SELECT 1 AS pad, SUM(deaths + trades) AS v FROM player_stats WHERE match_id = :match_id AND round > 0",
		"SELECT 1 AS pad, SUM(openers + plants) AS v FROM player_stats WHERE match_id = :match_id AND round > 0",
		"SELECT 1 AS pad, SUM(clutches + defusals) AS v FROM player_stats WHERE match_id = :match_id AND round > 0",
	}
	o := New(testDocs(sqls...), paramConfig())
	cands := o.discover()
	ready, _ := o.finalizeAll(cands)
	sortReady(ready)
	var two *readyCand
	for _, rc := range ready {
		if rc.reject == "" && rc.params >= 2 {
			two = rc
			break
		}
	}
	if two == nil {
		t.Fatalf("no viable two-parameter candidate discovered; macros would be: %d ready", len(ready))
	}
	// The two arguments must vary independently between occurrences.
	argsA := argsAt(o.docs[two.occs[0].doc], two.occs[0].start, two.cells, two.params)
	argsB := argsAt(o.docs[two.occs[1].doc], two.occs[1].start, two.cells, two.params)
	if len(argsA) < 2 || len(argsB) < 2 {
		t.Fatalf("arguments missing: %v / %v", argsA, argsB)
	}
	if argsA[0] == argsB[0] && argsA[1] == argsB[1] {
		t.Errorf("slots did not vary independently: %v vs %v", argsA, argsB)
	}
	// The whole run still reconstructs exactly.
	o2 := runOpt(t, sqls, paramConfig())
	if len(o2.macros) == 0 {
		t.Error("nothing extracted at all")
	}
}

func TestRepeatedParameterIdentityMerged(t *testing.T) {
	// Rows whose two differing positions always carry the SAME text
	// (`q1.match_id = q1.match_id`) collapse into one parameter referenced
	// twice — the repeated-parameter-identity optimization (spec §3).
	sqls := []string{
		"SELECT 1 FROM t WHERE q1.match_id = q1.match_id AND kind = 'x'",
		"SELECT 2 FROM t WHERE q2.match_id = q2.match_id AND kind = 'y'",
		"SELECT 3 FROM t WHERE q3.match_id = q3.match_id AND kind = 'z'",
		"SELECT 4 FROM t WHERE q4.match_id = q4.match_id AND kind = 'w'",
	}
	o := runOpt(t, sqls, paramConfig())
	merged := false
	for _, m := range o.macros {
		if m.Params == 1 && strings.Count(m.Definition, "{{1}}") == 2 {
			merged = true
		}
	}
	if !merged {
		t.Fatalf("repeated identity not merged into one parameter; macros: %+v", defs(o))
	}
}

func TestIndependentParametersStayIndependent(t *testing.T) {
	// …while rows whose two positions vary independently
	// (`q1.match_id = q2.match_id`) keep two parameters.
	sqls := []string{
		"SELECT 1 FROM t WHERE q1.match_id = q3.match_id AND kind = 'x'",
		"SELECT 2 FROM t WHERE q2.match_id = q4.match_id AND kind = 'y'",
		"SELECT 3 FROM t WHERE q5.match_id = q6.match_id AND kind = 'z'",
		"SELECT 4 FROM t WHERE q7.match_id = q8.match_id AND kind = 'w'",
	}
	o := runOpt(t, sqls, paramConfig())
	two := false
	for _, m := range o.macros {
		if m.Params == 2 {
			two = true
		}
	}
	if !two {
		t.Fatalf("independent arguments collapsed; macros: %+v", defs(o))
	}
}

func TestKeywordContainingMacroAccepted(t *testing.T) {
	// Keywords are legitimate macro content: this fragment is mostly SQL
	// syntax but carries identifiers, so it must be extractable.
	const frag = "WHERE match_id = :match_id AND NOT is_bot_key(steam_id)"
	sqls := []string{
		"SELECT a FROM players p " + frag + " ORDER BY a",
		"SELECT b FROM player_stats p " + frag + " ORDER BY b",
		"SELECT c FROM player_career p " + frag + " ORDER BY c",
	}
	o := runOpt(t, sqls, testConfig())
	if macroByDef(o, frag) == nil {
		t.Fatalf("keyword-bearing fragment not extracted; macros: %+v", defs(o))
	}
}

func TestKeywordOnlyFragmentRejected(t *testing.T) {
	// The only repeated structure is nothing but SQL keywords (spec §2B:
	// SELECT DISTINCT FROM WHERE must never become a macro).
	pad := func(n int, tail string) string {
		return strings.Repeat("z", n) + " SELECT DISTINCT FROM WHERE " + tail
	}
	sqls := []string{pad(1, "1"), pad(2, "22"), pad(3, "333"), pad(4, "4444")}
	o := runOpt(t, sqls, testConfig())
	for _, m := range o.macros {
		if strings.Contains(m.Definition, "SELECT DISTINCT FROM WHERE") {
			t.Fatalf("keyword-only fragment was extracted as %q", m.Definition)
		}
	}
	if len(o.macros) != 0 {
		t.Fatalf("expected no macros at all, got %+v", defs(o))
	}
	// And the miss is reported with its reason (spec §5).
	found := false
	for _, r := range o.rejects {
		if r.Reason == "keyword-only" && strings.Contains(r.Text, "SELECT DISTINCT FROM WHERE") {
			found = true
		}
	}
	if !found {
		t.Errorf("residual report lacks the keyword-only rejection: %+v", o.rejects)
	}
}

func TestOverGenericPatternRejected(t *testing.T) {
	// The direct contract: a parameterized candidate whose fixed structure
	// falls below the configured floor is refused with the structural
	// reason, not merely scored low.
	cfg := testConfig()
	docs := testDocs(
		"SELECT1 FROM t WHERE a.k = 1 AND p = 1",
		"SELECT2 FROM t WHERE b.k = 1 AND q = 2",
		"SELECT3 FROM t WHERE c.k = 1 AND r = 3",
	)
	o := New(docs, cfg)
	c := &candidate{
		key: "test",
		cells: []patCell{
			{s: 0, e: 1, fixed: true, col: -1},
			{s: 1, e: 2, fixed: false, col: 0},
			{s: 2, e: 3, fixed: true, col: -1},
		},
		L:    3,
		occs: []candOcc{{doc: 0, start: 5}, {doc: 1, start: 5}, {doc: 2, start: 5}},
	}
	rc := o.finalize(c)
	if rc.reject != "insufficient-fixed-structure" {
		t.Errorf("thin pattern reject = %q, want insufficient-fixed-structure (def %q)", rc.reject, rc.def)
	}

	// And end to end: with the over-generic pattern being the only repeat,
	// nothing is extracted. The differing alias is the sole variable, the
	// fixed remainder `.k = 1` stays under the floor.
	var sqls []string
	for i, alias := range []string{"q1", "q2", "q3", "q4"} {
		sqls = append(sqls, fmt.Sprintf("SELECT %d FROM t WHERE x%d.%s = 1 AND y%d = %d", i, i, alias, i, i))
	}
	o2 := New(testDocs(sqls...), cfg)
	o2.Optimize()
	assertReconstructs(t, o2)
	for _, m := range o2.macros {
		// The thin `.k = 1` shape must never be extracted as a macro.
		if m.Params > 0 && (strings.Contains(m.Definition, ".{{1}} = 1") || strings.Contains(m.Definition, "{{1}} = 1")) {
			t.Errorf("over-generic macro extracted: %q", m.Definition)
		}
	}
}

func TestOverlappingCandidatesExtractedWithoutDoubleCounting(t *testing.T) {
	// A fragment that overlaps itself (`= 1 AND q =` inside a chain of
	// equalities): only non-overlapping occurrences may be replaced, and
	// the result must still reconstruct exactly.
	sqls := []string{
		"SELECT q = 1 AND q = 1 AND q = 1 AND q = 1 AND y FROM t",
		"SELECT q = 1 AND q = 1 AND q = 1 AND q = 1 AND z FROM t",
	}
	o := runOpt(t, sqls, testConfig())
	if len(o.macros) == 0 {
		t.Fatalf("repeated chain not extracted; macros: %+v", defs(o))
	}
	// No byte may be claimed by two occurrences: the replaced original
	// ranges of every macro in every metric must be pairwise disjoint.
	man := o.BuildManifest(nil)
	for _, mt := range man.Metrics {
		occs := append([]OccurrenceEntry{}, mt.Occurrences...)
		sort.Slice(occs, func(i, j int) bool { return occs[i].OriginalStart < occs[j].OriginalStart })
		for i := 1; i < len(occs); i++ {
			if occs[i].OriginalStart < occs[i-1].OriginalEnd {
				t.Errorf("%s: occurrences overlap: [%d,%d) then [%d,%d)",
					mt.Name, occs[i-1].OriginalStart, occs[i-1].OriginalEnd,
					occs[i].OriginalStart, occs[i].OriginalEnd)
			}
		}
	}
}

func TestExistingMacroTokensAreOpaque(t *testing.T) {
	// Corpus text carrying {{…}} invocations (what an existing macro leaves
	// behind) must be treated as opaque atoms by the tokenizer and never
	// split by discovery. Such text is not a real ground truth — the real
	// corpus is proven macro-free by LoadBuiltinCorpus — so this test pins
	// tokenization and survival, not the production round trip.
	sqls := []string{
		"WITH k AS (SELECT 1) SELECT {{KILLS_CTE}}, a FROM t WHERE {{HUMAN:ps.steam_id}} AND v = 1",
		"WITH k AS (SELECT 2) SELECT {{KILLS_CTE}}, b FROM t WHERE {{HUMAN:e.attacker}} AND v = 2",
	}
	o := New(testDocs(sqls...), testConfig())
	o.Optimize()
	// The tokens must survive whole somewhere: in a metric's text (raw or
	// escaped inside an argument) or in a proposed definition — never
	// split across a boundary.
	haystacks := []string{}
	for _, d := range o.docs {
		haystacks = append(haystacks, d.text)
	}
	for _, m := range o.macros {
		haystacks = append(haystacks, m.Definition)
	}
	for _, token := range []string{"{{KILLS_CTE}}", "{{HUMAN:ps.steam_id}}", "{{HUMAN:e.attacker}}"} {
		whole := false
		for _, h := range haystacks {
			if strings.Contains(h, token) || strings.Contains(h, escapeArg(token)) {
				whole = true
			}
		}
		if !whole {
			t.Errorf("macro token %q lost or split; texts: %v", token, haystacks)
		}
	}
	// Every {{…}} in the output must still parse as one invocation or be
	// an escaped argument — never a half token.
	for _, d := range o.docs {
		for i := 0; i+1 < len(d.text); i++ {
			if d.text[i] == '{' && d.text[i+1] == '{' {
				if _, _, _, ok := parseInvocation(d.text, i); !ok {
					t.Errorf("dangling macro openers in %s at %d: %q", d.name, i, d.text[i:])
				}
			}
		}
	}
}

func TestNestedProposedMacroReconstruction(t *testing.T) {
	// A macro whose definition references an older macro, invoked with an
	// argument that itself carries a nested invocation: expansion runs to a
	// fixpoint and the production expander still sees exact original SQL.
	o := New(nil, testConfig())
	orig := "A AND qq AND q"
	text := "{{opt_002:A}}{{opt_002:\\{\\{opt_001\\}\\}}}"
	o.docs = []*doc{{
		name:     "nested",
		orig:     orig,
		seedExpr: orig,
		text:     text,
	}}
	o.docs[0].toks = Tokenize(text)
	o.docs[0].origLo = make([]int32, len(text))
	o.docs[0].origHi = make([]int32, len(text))
	for i := range o.docs[0].origLo {
		o.docs[0].origLo[i] = int32(i)
		o.docs[0].origHi[i] = int32(i + 1)
	}
	m1 := &proposedMacro{ID: "opt_001", Definition: "q"}
	m2 := &proposedMacro{ID: "opt_002", Definition: "{{1}} AND {{opt_001}}", Params: 1}
	o.macros = []*proposedMacro{m1, m2}
	o.byID = map[string]*proposedMacro{"opt_001": m1, "opt_002": m2}
	assertReconstructs(t, o)
}

func TestDeterministicOutput(t *testing.T) {
	sqls := []string{
		"SELECT COUNT(*) FROM events e WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.attacker <> '' GROUP BY e.round",
		"SELECT COUNT(*) FROM events e WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.victim <> '' GROUP BY e.round",
		"SELECT COUNT(*) FROM events e WHERE e.match_id = :match_id AND e.kind = 'flash' AND e.assister <> '' GROUP BY e.round",
		"SELECT SUM(player_stats.kills) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
		"SELECT SUM(player_stats.deaths) AS v FROM player_stats WHERE match_id = :match_id AND round > 0 GROUP BY steam_id",
	}
	run := func() []byte {
		o := runOpt(t, sqls, testConfig())
		m := o.BuildManifest(nil)
		b, err := m.Marshal()
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return b
	}
	first := run()
	second := run()
	if string(first) != string(second) {
		t.Error("two runs over identical input produced different manifests")
	}
	if !strings.Contains(string(first), `"macros"`) {
		t.Error("manifest lacks macros")
	}
}

func TestEmptyCorpus(t *testing.T) {
	o := New(nil, testConfig())
	o.Optimize()
	assertReconstructs(t, o)
	m := o.BuildManifest(nil)
	if !m.Validation.OK || m.Validation.Checked != 0 {
		t.Errorf("validation = %+v", m.Validation)
	}
	if m.Stats.MacrosDiscovered != 0 || m.Stats.OriginalBytes != 0 {
		t.Errorf("stats = %+v", m.Stats)
	}
	if _, err := m.Marshal(); err != nil {
		t.Errorf("marshal: %v", err)
	}
}

func TestSingleMetricCorpora(t *testing.T) {
	// One metric with an internal repeat still gets a macro…
	withRepeat := []string{"SELECT a FROM t WHERE " + strings.Repeat("x = 1 OR ", 8) + "y = 2"}
	o := runOpt(t, withRepeat, testConfig())
	if len(o.macros) == 0 {
		t.Fatal("internal repetition in a single metric not extracted")
	}
	// …and a metric with no repetition passes through untouched.
	plain := []string{"SELECT kills FROM player_stats WHERE match_id = :match_id"}
	o2 := runOpt(t, plain, testConfig())
	if len(o2.macros) != 0 {
		t.Fatalf("unexpected macros for a unique statement: %+v", defs(o2))
	}
	if o2.docs[0].text != plain[0] {
		t.Errorf("unique statement was modified: %q", o2.docs[0].text)
	}
}
