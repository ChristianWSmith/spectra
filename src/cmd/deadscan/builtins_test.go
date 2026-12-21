package main

import (
	"reflect"
	"strings"
	"testing"
)

// metricEdgeRefs is the whole edge vocabulary: every metric('…') a run
// statement reads, without duplicates and without the statement's own name
// (a self reference is metadata, never an edge).
func TestMetricEdgeRefs(t *testing.T) {
	got := metricEdgeRefs(`SELECT * FROM metric('a') JOIN metric('b') ON1=1`, "self")
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("edge refs = %v, want [a b]", got)
	}
	if got := metricEdgeRefs(`SELECT * FROM metric('a') JOIN metric('a') ON 1=1`, "a"); len(got) != 0 {
		t.Errorf("a self reference produced %v, want none", got)
	}
	if got := metricEdgeRefs(`SELECT * FROM metric('b')`, "b"); len(got) != 0 {
		t.Errorf("the self edge of b produced %v, want none", got)
	}
}

// normalizeRunExpr keys a duplicate group: comments and whitespace are not
// part of the statement, but every other character is — two statements that
// differ only in meaning are never the same statement.
func TestNormalizeRunExprIgnoresFormattingOnly(t *testing.T) {
	base := "SELECT a,\n\tb\nFROM t -- trailing note\n/* block */ WHERE a = 1"
	same := "SELECT a, b FROM t WHERE a = 1"
	if normalizeRunExpr(base) != normalizeRunExpr(same) {
		t.Errorf("formatting-only difference not normalized:\n%q\n%q", normalizeRunExpr(base), normalizeRunExpr(same))
	}
	if normalizeRunExpr(base) == normalizeRunExpr("SELECT a, b FROM t WHERE a = 2") {
		t.Error("a different predicate normalized to the same statement")
	}
	if normalizeRunExpr("") != "" {
		t.Error("an empty statement must normalize to the empty key")
	}
}

// reachableMetrics is the fixpoint: a root is live, and an edge out of a
// live row makes its target live — an edge out of a dead row makes nothing
// live. A dynamic family is live from the start, so its own edges count.
func TestReachableMetricsFollowsEdgesOutOfLiveRowsOnly(t *testing.T) {
	rows := []metricRow{
		{name: "rooted", runExpr: "SELECT metric('one')"},
		{name: "one", runExpr: "SELECT metric('two')"},
		{name: "two", runExpr: "SELECT metric('three')"},
		{name: "orphan", runExpr: "SELECT metric('four')"},
		{name: "family", runExpr: "SELECT metric('five')"},
	}
	roots := map[string]bool{"rooted": true}
	live := reachableMetrics(rows, roots, map[string]string{"family": "fam_"})
	for _, n := range []string{"rooted", "one", "two", "family", "five"} {
		if !live[n] {
			t.Errorf("%s should be live", n)
		}
	}
	for _, n := range []string{"orphan", "four"} {
		if live[n] {
			t.Errorf("%s should be dead (its only referrer is not live)", n)
		}
	}
}

// A template literal protects its prefix family ONLY when the string it
// builds is a metric NAME — an argument of a metric read, a batch read or
// the metric catalog's computed-key lookup. The zone panels construct
// their metric names that way (MatchZones and ProfileZones bind a variable
// the lookup reads lines later; MapZones builds the name inside the
// lookup), so the zone families stay unchecked.
func TestMetricNameTemplatesProtectTheirFamily(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "match zones: a bound variable the catalog lookup reads",
			src: "const metricName = $derived(player ? `match_zone_${kind}` : `match_zone_all_${kind}`);\n" +
				"const format = $derived((catalog.get(metricName) || {}).format || 'int');\n",
			want: []string{"match_zone_", "match_zone_all_"},
		},
		{
			name: "career zones: the same binding, one line of construction",
			src: "const metricName = $derived(`career_zone_${kind}`);\n" +
				"const format = $derived((catalog.get(metricName) || {}).format || 'int');\n",
			want: []string{"career_zone_"},
		},
		{
			name: "map zones: the name built inside the lookup",
			src:  "const format = $derived((catalog.get(`map_zone_all_${kind}`) || {}).format || 'int');\n",
			want: []string{"map_zone_all_"},
		},
		{
			name: "a metric read takes the constructed name directly",
			src:  "return spectra.metric(`zone_${kind}`);\n",
			want: []string{"zone_"},
		},
		{
			name: "a batch read takes the constructed name in its array",
			src:  "const reads = await readMetrics(spectra, [`zone_${kind}`], errText);\n",
			want: []string{"zone_"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := metricNameHeads(tc.src)
			for _, w := range tc.want {
				if !containsStr(got, w) {
					t.Errorf("metric-name heads = %v, want %q among them", got, w)
				}
			}
		})
	}
}

// A template that only builds display text protects nothing: the team
// label construction (`team_${p.name}` in teams.js, a return value a view
// renders) must leave every team_ seed checked, so an unread one is a
// finding. A head seen in BOTH positions stays protected — a display use
// never revokes a name use.
func TestDisplayTemplatesProtectNoFamily(t *testing.T) {
	seeds := []string{"team_kills", "team_deaths"}
	display := "export function synthTeamName(players, side) {\n" +
		"  const p = pickPlayer(players, side);\n" +
		"  return p ? `team_${p.name}` : '';\n" +
		"}\n"
	if heads := metricNameHeads(display); len(heads) != 0 {
		t.Fatalf("a display construction reported metric-name heads %v", heads)
	}
	if fam := dynamicFamilies(metricNameHeads(display), seeds); len(fam) != 0 {
		t.Errorf("display heads produced families %v, want none", fam)
	}
	both := display + "const n = `team_${kind}`;\nspectra.metric(n);\n"
	fam := dynamicFamilies(metricNameHeads(both), seeds)
	for _, n := range seeds {
		if fam[n] != "team_" {
			t.Errorf("%s = %q, want the team_ family (a name use protects the whole head)", n, fam[n])
		}
	}
}

// Chrome copy under the strings catalog is docs-class: the copy a surface
// MAY render documents user-facing text, so a metric name living in it is
// evidence (the docs-only bin), never a root. A mention in any other
// shipped source stays a root.
func TestChromeCopyMentionsAreDocsNotRoots(t *testing.T) {
	set := map[string]bool{"team_pistol_won": true, "match_kills": true}
	roots, docs := rootMentions(corpusFile{
		path: "frontend/src/lib/strings/economy.js",
		text: "cardPairDoc: `... pistol rounds won (team_pistol_won) ...`",
	}, set)
	if len(roots) != 0 {
		t.Errorf("chrome copy produced roots %v, want none", roots)
	}
	if len(docs) != 1 || docs[0] != "team_pistol_won" {
		t.Errorf("chrome copy docs = %v, want [team_pistol_won]", docs)
	}
	roots, docs = rootMentions(corpusFile{
		path: "frontend/src/lib/builtins/match/MatchOverview.svelte",
		text: "const k = 'match_kills';",
	}, set)
	if len(roots) != 1 || roots[0] != "match_kills" {
		t.Errorf("a shipped surface's mention = roots %v, want [match_kills]", roots)
	}
	if len(docs) != 0 {
		t.Errorf("a shipped surface's mention produced docs %v, want none", docs)
	}
}

func containsStr(in []string, want string) bool {
	for _, s := range in {
		if s == want {
			return true
		}
	}
	return false
}

// Every evidence bin is reported, and a name the fixpoint reaches is not.
func TestDeadMetricsBinsEveryEvidenceShape(t *testing.T) {
	rows := []metricRow{
		{name: "used", runExpr: "SELECT 1"},
		{name: "lonely", runExpr: "SELECT 1"},
		{name: "chained", runExpr: "SELECT 1"},
		{name: "chain_head", runExpr: "SELECT metric('chained')"},
		{name: "tested", runExpr: "SELECT 1"},
		{name: "documented", runExpr: "SELECT 1"},
	}
	live := map[string]bool{"used": true}
	refsIn := map[string][]string{"chained": {"chain_head"}, "chain_head": {"chain_head"}}
	testHits := map[string]int{"tested": 3}
	docFiles := map[string][]string{"documented": {"AGENTS.md"}}
	got := map[string]deadMetric{}
	for _, d := range deadMetrics(rows, live, refsIn, testHits, docFiles) {
		got[d.name] = d
	}
	if _, ok := got["used"]; ok {
		t.Error("a live metric was reported")
	}
	wantBins := map[string]string{
		"lonely":     "no reference at all",
		"chained":    "referenced only by dead metrics",
		"chain_head": "referenced only by dead metrics",
		"tested":     "test-only",
		"documented": "docs-only",
	}
	for name, bin := range wantBins {
		d, ok := got[name]
		if !ok {
			t.Errorf("%s was not reported", name)
			continue
		}
		if d.bin != bin {
			t.Errorf("%s binned %q, want %q", name, d.bin, bin)
		}
	}
	if len(got) != len(wantBins) {
		t.Errorf("reported %d metrics, want %d", len(got), len(wantBins))
	}
	if !strings.Contains(got["chained"].detail, "chain_head") {
		t.Errorf("the dead-reference bin did not print the chain: %q", got["chained"].detail)
	}
	if got["tested"].detail != "3 mention(s) in test code only" {
		t.Errorf("the test-only bin did not count the sites: %q", got["tested"].detail)
	}
	if !strings.Contains(got["documented"].detail, "AGENTS.md") {
		t.Errorf("the docs-only bin did not name the document: %q", got["documented"].detail)
	}
}

// A template head that prefixes at least two seeds unchecks that whole
// family; a head that prefixes one seed (or none) changes nothing. The rule
// is derived from the heads and the seed list alone.
func TestDynamicFamiliesNeedTwoSeedsUnderOneHead(t *testing.T) {
	seeds := []string{"zone_kills", "zone_deaths", "zone_kd", "solo_metric", "other_zone_kills"}
	got := dynamicFamilies([]string{"zone_", "solo_", "absent_"}, seeds)
	for _, n := range []string{"zone_kills", "zone_deaths", "zone_kd"} {
		if got[n] != "zone_" {
			t.Errorf("%s = %q, want the zone_ family", n, got[n])
		}
	}
	if _, ok := got["solo_metric"]; ok {
		t.Error("a head over one seed must not uncheck it")
	}
	if _, ok := got["other_zone_kills"]; ok {
		t.Error("a seed another seed's head does not prefix must stay checked")
	}
	if len(got) != 3 {
		t.Errorf("family has %d members, want 3", len(got))
	}
}

// A head-less construction read as a metric name (`${name}_match`) protects the
// companion of every seed stem it is built from, and nothing else.
func TestSuffixTemplatesProtectTheCompanionOfEachStem(t *testing.T) {
	src := "const names = ['career_record_most_kills'];\n" +
		"const x = $derived(reads.get(`${name}_match`));\n"
	sufs := metricNameSuffixes(src)
	if len(sufs) != 1 || sufs[0] != "_match" {
		t.Fatalf("metricNameSuffixes = %q, want [_match]", sufs)
	}
	seeds := []string{"career_record_most_kills", "career_record_most_kills_match", "orphan_match"}
	fam := suffixFamilies(sufs, seeds)
	if fam["career_record_most_kills_match"] != "${name}_match" {
		t.Fatalf("companion not protected: %v", fam)
	}
	if _, ok := fam["orphan_match"]; ok {
		t.Fatalf("a suffix without a seed stem must protect nothing: %v", fam)
	}
	if _, ok := fam["career_record_most_kills"]; ok {
		t.Fatalf("the stem itself is not a suffix family member: %v", fam)
	}
	// A display construction (a label, not a metric name) protects nothing.
	if s := metricNameSuffixes("const label = `${name}_match`;\n"); len(s) != 0 {
		t.Fatalf("display template protected a suffix: %q", s)
	}
}
