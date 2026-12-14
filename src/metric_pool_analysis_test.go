package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The POOL SEMANTICS of the analysis axis (store.AnalysisPending): a
// career, map or library unit of an analysis-touching metric must not
// compute while ANY ready match it pools over carries a stamp that is not
// current against the published fingerprints — the same ready ∧
// not-current behind set the recompute batch dispatches
// (MatchListFilter.Behind). Computing would store a pooled number derived
// from the old rules' analysis rows and stamp it fresh.
//
// The pool lever in these pins is the stamp itself: the predicate under
// test reads stamps, so stamps are what a fixture sets. bumpRules moves
// the published fingerprints with a real value change, leaving every match
// behind; stampPool then re-stamps every ready match except the named ids,
// modelling the recovery batch having run for all but those.

// alice is the seeded human of every corpus match (matches 1-3), so her
// career pool is exactly those three matches.
const poolAliceSID = "76561198000000001"

// bumpRules moves the published analysis fingerprints the way
// SetAnalysisConfig does (a real value change). Every match's stamp stays
// where it was, so the whole library reads behind.
func bumpRules(t *testing.T, f *depsFixture) {
	t.Helper()
	cur, err := f.st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := f.st.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	next := cur
	next.TradeWindowS = cur.TradeWindowS + 1
	if _, _, err := setConfigFP(f.st, next, loadouts); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
}

// stampPool re-stamps every ready match with the live fingerprints except
// the ids left behind — the recovery batch's re-stamp, with the named
// matches the ones it has not reached yet.
func stampPool(t *testing.T, f *depsFixture, behind ...int64) {
	t.Helper()
	ids, err := f.st.ReadyMatchIDs()
	if err != nil {
		t.Fatalf("ReadyMatchIDs: %v", err)
	}
	for _, id := range ids {
		skip := false
		for _, b := range behind {
			if b == id {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if err := stampMatchLive(f.st, id); err != nil {
			t.Fatalf("stampMatchLive(%d): %v", id, err)
		}
	}
}

// poolFixture is the seeded corpus with the read gate installed and the
// live rule still at its seeded version (every match current).
func poolFixture(t *testing.T) *depsFixture {
	t.Helper()
	f := newSeededFixture(t)
	metrics.InstallReadGate(f.st)
	return f
}

// served counts the rows the value read hands the caller for one metric —
// an empty answer means the unit was refused or is still behind.
func servedPlayer(t *testing.T, f *depsFixture, steamID string, m models.MetricRow) int {
	t.Helper()
	rows, err := f.st.GetMetricValuesForPlayer(steamID, []int64{m.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer(%s, %s): %v", steamID, m.Name, err)
	}
	return len(rows)
}

func servedMap(t *testing.T, f *depsFixture, mapName string, m models.MetricRow) int {
	t.Helper()
	rows, err := f.st.GetMetricValuesForMap(mapName, []int64{m.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMap(%s, %s): %v", mapName, m.Name, err)
	}
	return len(rows)
}

// TestCareerMetricReadsBehindWhileItsPoolHoldsABehindMatch pins the career
// (steam-scope) pool: with one ready match the player appears in stamped
// below the live rule, the career unit is REFUSED (no rows served, never a
// pooled number stamped fresh); once every match in her pool is current it
// computes.
func TestCareerMetricReadsBehindWhileItsPoolHoldsABehindMatch(t *testing.T) {
	f := poolFixture(t)
	career := f.save(t, models.MetricRow{Name: "pool_career_analysis",
		Expr: "SELECT p.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats p WHERE p.steam_id = :steam_id GROUP BY p.steam_id"})

	// Baseline: the pool is fully current, so the career unit computes.
	if n := servedPlayer(t, f, poolAliceSID, career); n != 1 {
		t.Fatalf("baseline served %d row(s), want 1 (a current pool computes)", n)
	}

	// One generation up: every match is behind, then the batch has
	// re-stamped all of them EXCEPT the one in Alice's pool (match 1,
	// de_mirage — her pool is matches 1-3).
	bumpRules(t, f)
	ids := readyMatchIDs(t, f.st)
	stampPool(t, f, ids[0])

	if n := servedPlayer(t, f, poolAliceSID, career); n != 0 {
		t.Errorf("career served %d row(s) while a pooled match is behind the live rule, want none (the pool mixes rules)", n)
	}

	// The last behind match reanalyzes: the pool is current and the same
	// unit computes again.
	stampPool(t, f)
	if n := servedPlayer(t, f, poolAliceSID, career); n != 1 {
		t.Errorf("career served %d row(s) after its pool caught up, want 1", n)
	}
}

// TestMapMetricReadsBehindWhileItsMapPoolHoldsABehindMatch pins the map
// pool with the same shape: de_mirage's only ready match behind refuses
// the map unit, another map whose matches are all current computes (no
// over-refusal across maps), and the behind match catching up clears the
// refusal.
func TestMapMetricReadsBehindWhileItsMapPoolHoldsABehindMatch(t *testing.T) {
	f := poolFixture(t)
	onMap := f.save(t, models.MetricRow{Name: "pool_map_analysis",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats p JOIN matches m ON m.id = p.match_id WHERE m.map = :map_name"})

	if n := servedMap(t, f, "de_mirage", onMap); n != 1 {
		t.Fatalf("baseline served %d row(s), want 1 (a current pool computes)", n)
	}

	// Match 1 is de_mirage's only ready match; matches 2 and 4 (de_dust2)
	// are re-stamped current, match 3 is de_inferno.
	bumpRules(t, f)
	ids := readyMatchIDs(t, f.st)
	stampPool(t, f, ids[0])

	if n := servedMap(t, f, "de_mirage", onMap); n != 0 {
		t.Errorf("de_mirage served %d row(s) while its pooled match is behind the live rule, want none", n)
	}
	if n := servedMap(t, f, "de_dust2", onMap); n != 1 {
		t.Errorf("de_dust2 served %d row(s) while every match on it is current, want 1 (a behind match on ANOTHER map must not refuse this pool)", n)
	}

	stampPool(t, f)
	if n := servedMap(t, f, "de_mirage", onMap); n != 1 {
		t.Errorf("de_mirage served %d row(s) after its pool caught up, want 1", n)
	}
}

// TestLibraryMetricReadsBehindWhileAnyReadyMatchIsBehind pins the library
// pool: ANY ready match stamped below the live rule — wherever it is on
// the map — refuses the library unit, and the batch reaching every match
// clears it.
func TestLibraryMetricReadsBehindWhileAnyReadyMatchIsBehind(t *testing.T) {
	f := poolFixture(t)
	library := f.save(t, models.MetricRow{Name: "pool_library_analysis",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats"})

	if n := servedPlayer(t, f, "", library); n != 1 {
		t.Fatalf("baseline served %d row(s), want 1 (a current pool computes)", n)
	}

	bumpRules(t, f)
	ids := readyMatchIDs(t, f.st)
	stampPool(t, f, ids[0])

	if n := servedPlayer(t, f, "", library); n != 0 {
		t.Errorf("library served %d row(s) while one ready match is behind the live rule, want none", n)
	}

	stampPool(t, f)
	if n := servedPlayer(t, f, "", library); n != 1 {
		t.Errorf("library served %d row(s) after every match caught up, want 1", n)
	}
}

// TestFactOnlyMetricsNeverRefuseAtPoolScopes is the over-refusal guard: a
// metric whose touched set reaches no analysis table (fact-only — nothing
// it reads was computed under the rules) must compute at every pool scope
// even while the pool holds behind matches. The three metrics are saved
// but never read before the rules bump, so their first read happens with
// the pool behind — the read reaches the refusal check itself.
//
// The probes read import facts that carry no analysis-owned column
// (tableClasses gives them no Producers): players, death_positions and
// round_player_money. events can no longer serve here as of 2026-12-14 —
// nor can generic_events, chat or sound_events: RoundAttribution rewrites
// the round the import seeds from observed_round, so a touched set over
// any of the four refuses while a pooled match is unattributed. This test
// read events and passed only because bumpRules moves the trade-window
// fingerprint, which RoundAttribution does not depend on; do not swap it
// back.
func TestFactOnlyMetricsNeverRefuseAtPoolScopes(t *testing.T) {
	f := poolFixture(t)
	careerFacts := f.save(t, models.MetricRow{Name: "pool_facts_career",
		Expr: "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players"})
	mapFacts := f.save(t, models.MetricRow{Name: "pool_facts_map",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM death_positions d JOIN matches m ON m.id = d.match_id WHERE m.map = :map_name"})
	libraryFacts := f.save(t, models.MetricRow{Name: "pool_facts_library",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_player_money"})

	bumpRules(t, f)
	ids := readyMatchIDs(t, f.st)
	stampPool(t, f, ids[0]) // the pool holds a behind match

	if n := servedPlayer(t, f, poolAliceSID, careerFacts); n != 1 {
		t.Errorf("the fact-only career metric served %d row(s) with a behind pool, want 1 (it never refuses)", n)
	}
	if n := servedMap(t, f, "de_mirage", mapFacts); n != 1 {
		t.Errorf("the fact-only map metric served %d row(s) with a behind pool, want 1 (it never refuses)", n)
	}
	if n := servedPlayer(t, f, "", libraryFacts); n != 1 {
		t.Errorf("the fact-only library metric served %d row(s) with a behind pool, want 1 (it never refuses)", n)
	}
}

// TestCareerMetricsRefuseTogetherThroughRefsAndDirectReads is the
// consistency pin: a career metric that reaches the analysis table
// THROUGH metric('…') from a match-scoped upstream and a career metric
// reading the SAME analysis table directly must refuse together (the
// upstream's match unit refuses and the refusal propagates; the direct
// read's pool probe refuses) and compute together once the pool is
// current. Before pool semantics the direct read computed while the ref
// read refused — same data, two answers.
func TestCareerMetricsRefuseTogetherThroughRefsAndDirectReads(t *testing.T) {
	f := poolFixture(t)
	f.save(t, models.MetricRow{Name: "pool_ref_upstream",
		Expr: "SELECT steam_id AS subject_key, '' AS dim, 1.0 AS value FROM player_round_stats WHERE match_id = :match_id GROUP BY steam_id"})
	viaRef := f.save(t, models.MetricRow{Name: "pool_ref_career",
		Expr: "SELECT :steam_id AS subject_key, '' AS dim, COUNT(value) AS value FROM metric('pool_ref_upstream')"})
	direct := f.save(t, models.MetricRow{Name: "pool_direct_career",
		Expr: "SELECT p.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats p WHERE p.steam_id = :steam_id GROUP BY p.steam_id"})

	// Baseline: both paths compute over a current pool.
	if n := servedPlayer(t, f, poolAliceSID, viaRef); n != 1 {
		t.Fatalf("the ref-composed career metric served %d row(s) at baseline, want 1", n)
	}
	if n := servedPlayer(t, f, poolAliceSID, direct); n != 1 {
		t.Fatalf("the direct career metric served %d row(s) at baseline, want 1", n)
	}

	// One behind match in Alice's pool: BOTH refuse.
	bumpRules(t, f)
	ids := readyMatchIDs(t, f.st)
	stampPool(t, f, ids[0])

	if n := servedPlayer(t, f, poolAliceSID, viaRef); n != 0 {
		t.Errorf("the ref-composed career metric served %d row(s) with a behind pooled match, want none", n)
	}
	if n := servedPlayer(t, f, poolAliceSID, direct); n != 0 {
		t.Errorf("the direct career metric served %d row(s) with a behind pooled match, want none — the ref path refuses through its match upstream, the direct path must refuse with it", n)
	}

	// Pool current again: BOTH compute.
	stampPool(t, f)
	if n := servedPlayer(t, f, poolAliceSID, viaRef); n != 1 {
		t.Errorf("the ref-composed career metric served %d row(s) after the pool caught up, want 1", n)
	}
	if n := servedPlayer(t, f, poolAliceSID, direct); n != 1 {
		t.Errorf("the direct career metric served %d row(s) after the pool caught up, want 1", n)
	}
}

// The store-side predicate itself, called directly (the gate's unit above
// exercises the same function through reads). A fact-only probe — an
// import-fact table with no analysis-owned column — must never refuse,
// whatever the pool holds, and the touched-set guard is the same one at
// every scope. The four round tables are the boundary: their round column
// is analysis-owned (RoundAttribution), so a touched set over them refuses
// while the pool holds an unattributed match.
func TestAnalysisPendingExemptionsAtPoolScopes(t *testing.T) {
	f := poolFixture(t)
	behind := readyMatchIDs(t, f.st)
	if err := stampMatchStale(f.st, behind[0]); err != nil { // a stale stamp = not analyzed
		t.Fatalf("stampMatchStale: %v", err)
	}
	scopes := []store.RawScope{{SteamID: poolAliceSID}, {Map: "de_mirage"}, {}}
	for _, sc := range scopes {
		// players and weapons are import facts with no analysis-owned
		// column (tableClasses gives them no Producers), so a touched set
		// over them never refuses, whatever the pool holds. player_stats is
		// not one: TeamSides writes its team and won columns, so a probe
		// that reads them is analysis-dependent.
		pending, err := f.st.AnalysisPending([]string{"players"}, sc)
		if err != nil {
			t.Fatalf("AnalysisPending(%+v, rule 0): %v", sc, err)
		}
		if pending {
			t.Errorf("AnalysisPending(%+v) with rule 0 = true, want false (a fact-only probe never refuses)", sc)
		}
		pending, err = f.st.AnalysisPending([]string{"weapons"}, sc)
		if err != nil {
			t.Fatalf("AnalysisPending(%+v, facts): %v", sc, err)
		}
		if pending {
			t.Errorf("AnalysisPending(%+v) for a fact-only touched set = true, want false", sc)
		}
		// The other side of the same rule: the four round tables are NOT
		// fact-only. The import seeds their round from observed_round, and
		// RoundAttribution rewrites it at analyze time (tableClasses gives
		// them that producer), so their stamp gates every reader of them —
		// events stands for events, generic_events, chat and sound_events.
		pending, err = f.st.AnalysisPending([]string{"events"}, sc)
		if err != nil {
			t.Fatalf("AnalysisPending(%+v, events): %v", sc, err)
		}
		if !pending {
			t.Errorf("AnalysisPending(%+v) over events = false, want true (RoundAttribution owns its round column)", sc)
		}
	}
}
