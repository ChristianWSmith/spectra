package store

import (
	"regexp"
	"strings"
	"testing"
)

// metricRefCall matches a metric('…') reference: its argument is a stored
// metric's name, never a table the statement reads.
var metricRefCall = regexp.MustCompile(`metric\('[^']*'\)`)

// matchKeyedPoolTables are the tables a statement reads its facts from when
// it POOLS over matches: every row of one of these belongs to exactly one
// match, so a career, map or library statement that folds one of them counts
// matches — and only ready matches count (the owner ruling). A statement that
// reaches these tables only through metric('…') is not listed here: its fold
// is filtered by refScopeSQL, which is the other half of the same rule.
var matchKeyedPoolTables = []string{
	"round_player_sides",
	"round_side_classes",
	"player_round_stats",
	"player_stats",
	"players",
	"kill_tags",
	"events",
	"encounters",
	"encounter_window",
	"round_economy",
	"rounds",
	"utility_events",
	"death_inventory",
	"match_trade_opps",
	"clutches",
	"analyzed",
}

// TestPooledCareerSeedsCarryTheReadyPredicate is the mechanical sweep that
// keeps the migration honest: every builtin statement that pools over
// match-keyed raw tables (no metric('…') fold, not bound to one match) has to
// carry the ready predicate in its expanded run form — the one spelling,
// readyMatchCond. A seed that joins none of those tables, folds metric('…')
// (refScopeSQL filters that fold) or reads exactly one match (:match_id) is
// out of scope by construction, and says so here rather than by being missed.
func TestPooledCareerSeedsCarryTheReadyPredicate(t *testing.T) {
	s := openMem(t)
	metrics, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	checked, folded, oneMatch, noPool := 0, 0, 0, 0
	for _, m := range metrics {
		if m.Origin != "builtin" {
			continue
		}
		if strings.Contains(m.Expr, "metric('") {
			// The fold reads per-match rows through metric('…'), and
			// refScopeSQL's pooled arms are ready-only — the other half of
			// this rule, pinned where that predicate lives.
			folded++
			continue
		}
		if strings.Contains(m.RunExpr, ":match_id") {
			// One match's rows: a match-scoped read, not a pool. The check
			// reads the RUN form, since a macro's body may carry the bind
			// the seed text never spells.
			oneMatch++
			continue
		}
		// A metric('…') call names a stored metric, not the table its name
		// happens to spell; the fold itself is filtered by refScopeSQL.
		poolSQL := metricRefCall.ReplaceAllString(m.RunExpr, "")
		if !touchesAnyOfTables(poolSQL, matchKeyedPoolTables) {
			noPool++
			continue
		}
		checked++
		if !strings.Contains(m.RunExpr, readyMatchCond) {
			t.Errorf("%s pools over match-keyed tables (%s) without the ready predicate:\n%s",
				m.Name, matchedTables(poolSQL, matchKeyedPoolTables), m.RunExpr)
		}
	}
	if checked == 0 {
		t.Fatal("the sweep matched no pooled statement; the table list or the filters are wrong")
	}
	t.Logf("pooled statements checked: %d (folding metric('…'): %d, one-match: %d, no match-keyed table: %d)",
		checked, folded, oneMatch, noPool)
}

// touchesAnyOfTables reports whether sql reads any of the named tables.
func touchesAnyOfTables(sql string, tables []string) bool {
	return matchedTables(sql, tables) != ""
}

// matchedTables names the first of the tables sql reads, for the failure text.
func matchedTables(sql string, tables []string) string {
	var hit []string
	for _, tb := range tables {
		if strings.Contains(sql, tb) {
			hit = append(hit, tb)
		}
	}
	return strings.Join(hit, ", ")
}
