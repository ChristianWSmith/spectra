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
