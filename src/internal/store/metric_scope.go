package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Scope-aware freshness. A metric's
// touched set decides WHICH data it reads; its binds decide WHICH units of
// that data a change reaches. This file holds the analysis classification the
// rule axis gates on, the rule-value edit's affected tables, and the scoped
// cascade a dependency's change walks through metric_deps.

// analysisTables are the analysis-owned tables: the rows analytics writes from
// the rule values (round classes, kill tags, trade opportunities, utility,
// the trade-kill column of player_stats) and the zone-event linkages
// (event_zones — resolved against the map's zone set at the same analyze
// time). player_stats counts as
// analysis even though extract writes its base columns (03 §4, conservative).
var analysisTables = []string{
	"kill_tags", "match_trade_opps", "player_round_stats",
	"player_stats", "round_classifications", "round_side_classes", "utility_events",
	"event_zones",
}

// zoneSetTouchedTables are the tables a zone-set write reaches (store's
// zoneSetChanged — save, select, restore, copy, delete, re-extraction, a
// plugin's bundle): the linkages a zone resolves into, and the zone sets
// themselves, which metrics may read (the owner's ruling: a user aggregates
// over their own zones, in metrics they author too). A metric whose touched
// set holds one of them is bumped behind when a map's effective zone set
// changes — zone writes are not match writes, so markMatchWritesBehind never
// fires for them.
var zoneSetTouchedTables = []string{
	"event_zones", "zone_sets", "zone_set_zones", "zone_set_overrides",
	"zone_set_override_zones", "map_zone_selection",
}

// zoneSetDefinitionTables are the five DEFINITION tables of
// zoneSetTouchedTables — everything but the linkages: the rows a write
// touches when it changes a map's zone definitions while leaving every
// reader's EFFECTIVE set unchanged (an unselected set saved or deleted, a
// selection cleared to the same fallback, a re-extraction while another set
// is selected). zoneSetChanged bumps with these on a definition-only change
// and with zoneSetTouchedTables when the effective set moved (an effective
// change always implies a definition change, so the full set covers both).
// A metric reading event_zones alone is untouched by a definition-only
// write: its linkages still resolve against the same effective set — that
// split is what keeps a definition write from re-linking anything.
var zoneSetDefinitionTables = []string{
	"zone_sets", "zone_set_zones", "zone_set_overrides",
	"zone_set_override_zones", "map_zone_selection",
}

// analysisTouchedExpr is the SQL test "m.touched holds an analysis table",
// spelled over the metrics alias m. instr over the delimited list is exact
// (no LIKE wildcard in a table name).
var analysisTouchedExpr = func() string {
	parts := make([]string, 0, len(analysisTables))
	for _, t := range analysisTables {
		parts = append(parts, "instr(',' || m.touched || ',', ',"+t+",') > 0")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}()

// touchesAnalysis is the Go spelling of analysisTouchedExpr for one encoded
// touched set. An unknown set (”) is not analysis here; the caller reads it
// behind by the unknown-set rule before this matters.
func touchesAnalysis(touched string) bool {
	for _, t := range parseTouched(touched) {
		for _, a := range analysisTables {
			if t == a {
				return true
			}
		}
	}
	return false
}

// affectedRuleTables names the analysis tables an analysis-rule edit reaches
// (ruling 26: the rule's analysis table, nothing else). Each rule's stored
// outputs are listed on AnalysisConfig: the trade window reaches the trade
// kills in player_stats, the per-round window-derived columns of
// player_round_stats (traded and kast — both folded from the window in
// analytics.rounds.go), the kill tags AND match_trade_opps (a forced
// opportunity is a window success — owner, 2026-12-06 — so the opps count
// moves with the window), the trade-opportunity distance reaches
// match_trade_opps AND the same radius-fed outputs the window reaches — the
// trade kills in player_stats and the trade kill tags (the radius is the
// other input of tradeOppCounts: both gate on cfg.TradeWindowS and
// cfg.TradeOppDistance, per the Trade counts note in analytics compute.go,
// so a radius change rewrites those rows on the next recompute), and the buy
// loadouts — the definitions the four team thresholds derive from (the old
// global eco_full_buy/eco_force pair) — reach the round classes.
//
// Completeness is pinned by TestAffectedRuleTablesCoversEveryRuleField: a
// rule value this map does not reach still degrades conservatively (a value
// edit bumps rule_version, and SetConfig refuses a value change that did
// not move the version, so the whole library goes behind — over-invalidation,
// never pre-edit rows served at the live version), but the direct map is the
// rule and the pin wants it complete.
func affectedRuleTables(oldCfg, curCfg models.AnalysisConfig, oldLoadouts, curLoadouts models.BuyLoadouts) []string {
	var out []string
	if oldCfg.TradeWindowS != curCfg.TradeWindowS {
		out = append(out, "kill_tags", "player_stats", "match_trade_opps", "player_round_stats")
	}
	if oldCfg.TradeOppDistance != curCfg.TradeOppDistance {
		out = append(out, "kill_tags", "player_stats", "match_trade_opps")
	}
	if !SameLoadouts(oldLoadouts, curLoadouts) {
		out = append(out, "round_classifications", "round_side_classes")
	}
	return out
}

// changeScope is the unit a dependency's data changed for. Whole means every
// unit (a library-wide change); otherwise MatchID, SteamID and/or MapName name
// the changed match, player and map (zero / empty means that key did not
// change), and Round, set with MatchID, narrows the change to that one round
// (a round-unit run). A map-bound dependent is marked by MapName, or, when
// the change carries only a match, by that match's map (looked up in the
// transaction).
type changeScope struct {
	Whole   bool
	MatchID int64
	Round   int
	SteamID string
	MapName string
}

// invalidateDependents walks the metric_deps edges forward from rootID (by
// name, transitively) and marks behind the dependents a change to rootID's
// data reaches. The rules, per dependent D (03-QUERIES §5):
//
//   - The pairing rule first (refPairReads): a D whose metric() reference
//     cannot read the changed unit is not marked at all, whatever its binds
//     say — the change cannot have moved its value — and the walk does not
//     continue through it.
//   - D with no binds is downstream of the whole change: its version bumps,
//     so every one of its rows reads behind.
//   - D bound to :map_name is marked for the one map the change names (its
//     MapName, or the map of the change's match). A change with no map
//     information is whole-bumped, as an unbound D is.
//   - D bound to a match or a player is marked only for the units the change
//     carries: a match-bound D for a match change, a player-bound D for a
//     player change, a dual-bound D for whichever of its keys the change
//     carries. Its rows and run records for those units are stamped behind
//     (metric_version 0 reads behind, the unstamped-row precedent), and every
//     other unit stays fresh. A change that names one round marks only that
//     round's units of D.
//   - A D the change does not reach is skipped, and so is everything only
//     reachable through it.
//
// Runs inside the caller's transaction.
func invalidateDependents(tx *sql.Tx, rootID int64, sc changeScope) error {
	var rootName string
	if err := tx.QueryRow(`SELECT name FROM metrics WHERE id = ?`, rootID).Scan(&rootName); err != nil {
		return fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	type node struct {
		id   int64
		name string
	}
	seen := map[int64]bool{rootID: true}
	frontier := []node{{rootID, rootName}}
	for len(frontier) > 0 {
		var next []node
		for _, f := range frontier {
			deps, err := dependentsOfName(tx, f.name)
			if err != nil {
				return err
			}
			for _, d := range deps {
				if seen[d.ID] {
					continue
				}
				seen[d.ID] = true
				reached, err := invalidateDependent(tx, d, sc)
				if err != nil {
					return err
				}
				if reached {
					next = append(next, node{d.ID, d.Name})
				}
			}
		}
		frontier = next
	}
	return nil
}

// dependentRow is one metric that references a name in metric_deps. RunExpr is its expanded
// statement: the form the binds and references are read from.
type dependentRow struct {
	ID      int64
	Name    string
	RunExpr string
}

// dependentsOfName reads the metrics that reference name. It closes the cursor
// before returning, so the caller may write in the same transaction.
func dependentsOfName(tx *sql.Tx, name string) ([]dependentRow, error) {
	rows, err := tx.Query(
		`SELECT DISTINCT m.id, m.name, m.run_expr FROM metric_deps d
		 JOIN metrics m ON m.id = d.metric_id WHERE d.dep_name = ?`, name)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	defer rows.Close()
	var out []dependentRow
	for rows.Next() {
		var d dependentRow
		if err := rows.Scan(&d.ID, &d.Name, &d.RunExpr); err != nil {
			return nil, fmt.Errorf("couldn't update the dependent metrics: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	return out, nil
}

// invalidateDependent applies the scoped rule to one dependent and reports
// whether the change reached it (so its own dependents are walked).
func invalidateDependent(tx *sql.Tx, d dependentRow, sc changeScope) (bool, error) {
	shape := refShapeOfExpr(d.RunExpr)
	// The pairing rule first (refPairReads): a reference that cannot read the
	// changed unit cannot have moved this dependent's value, so nothing is
	// marked and the walk stops here. An unclassifiable statement (the gate
	// refused it, shapeUnknown) always reads — the conservative whole change.
	if !changeReaches(shape, sc) {
		return false, nil
	}
	bindsMatch := shape == RefShapeMatch || shape == RefShapeRound
	bindsSteam := shape == RefShapeSteam
	bindsMap := shape == RefShapeMap
	if !sc.Whole && bindsMap && !bindsMatch && !bindsSteam {
		mapName := sc.MapName
		if mapName == "" && sc.MatchID > 0 {
			var err error
			if mapName, err = matchMapName(tx, sc.MatchID); err != nil {
				return false, err
			}
		}
		if mapName != "" {
			if err := markMapUnitBehind(tx, d.ID, mapName); err != nil {
				return false, err
			}
			return true, nil
		}
		// The change names no map and its match carries none (an unknown-map
		// status change): falling through to the whole bump below is
		// deliberate maximum-work-for-safety — the map unit cannot be named,
		// so every unit of this dependent goes behind rather than risk the
		// one that read the change staying fresh.
	}
	if sc.Whole || (!bindsMatch && !bindsSteam) {
		if _, err := tx.Exec(`UPDATE metrics SET version = version + 1 WHERE id = ?`, d.ID); err != nil {
			return false, fmt.Errorf("couldn't update the dependent metrics: %w", err)
		}
		return true, nil
	}
	matchKey := bindsMatch && sc.MatchID > 0
	steamKey := bindsSteam && sc.SteamID != ""
	if !matchKey && !steamKey {
		return false, nil
	}
	valueConds, valueArgs := []string{"metric_id = ?"}, []any{d.ID}
	runConds, runArgs := []string{"metric_id = ?"}, []any{d.ID}
	if matchKey {
		valueConds, valueArgs = append(valueConds, "match_id = ?"), append(valueArgs, sc.MatchID)
		runConds, runArgs = append(runConds, "match_id = ?"), append(runArgs, sc.MatchID)
	}
	if sc.Round > 0 {
		// A round-unit change touched only that round's rows: this
		// dependent's rows and runs for THAT round go behind, never its
		// other rounds of the match (a broader change carries no round and
		// keeps the match-wide marking above).
		valueConds, valueArgs = append(valueConds, "scope_round = ?"), append(valueArgs, sc.Round)
		runConds, runArgs = append(runConds, "scope_round = ?"), append(runArgs, sc.Round)
	}
	if steamKey {
		valueConds = append(valueConds, "(subject_key = ? OR scope_steam_id = ?)")
		valueArgs = append(valueArgs, scrub(sc.SteamID), scrub(sc.SteamID))
		runConds, runArgs = append(runConds, "scope_steam_id = ?"), append(runArgs, scrub(sc.SteamID))
	}
	if _, err := tx.Exec(`UPDATE metric_values SET metric_version = 0 WHERE `+strings.Join(valueConds, " AND "), valueArgs...); err != nil {
		return false, fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	if _, err := tx.Exec(`UPDATE metric_runs SET metric_version = 0 WHERE `+strings.Join(runConds, " AND "), runArgs...); err != nil {
		return false, fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	// The mark axis moves with the mark: the UPDATEs above match nothing on
	// a unit with no run record (or an already zeroed one), and a compute
	// of that unit must still see the write before it stores.
	if err := bumpMarkSeq(tx, d.ID); err != nil {
		return false, err
	}
	return true, nil
}

// bumpRuleAffectedMetrics bumps every metric whose touched set holds one of
// the given analysis tables, with its transitive dependents (the whole-metric
// cascade of bumpMetricAndDependents). It reads the ids before any write, so
// the cursor is closed first.
func bumpRuleAffectedMetrics(tx *sql.Tx, tables []string) error {
	rows, err := tx.Query(`SELECT id, touched FROM metrics`)
	if err != nil {
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	var roots []int64
	for rows.Next() {
		var id int64
		var touched string
		if err := rows.Scan(&id, &touched); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		for _, t := range parseTouched(touched) {
			hit := false
			for _, want := range tables {
				if t == want {
					hit = true
					break
				}
			}
			if hit {
				roots = append(roots, id)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	rows.Close()
	for _, id := range roots {
		if err := bumpMetricAndDependents(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// ScopeOfBinds is a metric's scope, derived from the reserved binds its
// statement uses (03-QUERIES.md §5, ruling 51): profile (career)
// when it reads :steam_id, map when it reads :map_name, match otherwise. It
// is the one definition. Nothing stores a scope.
func ScopeOfBinds(binds []string) string {
	for _, b := range binds {
		if b == ":steam_id" {
			return "profile"
		}
	}
	for _, b := range binds {
		if b == ":map_name" {
			return "map"
		}
	}
	return "match"
}

// ScopeOfExpr is ScopeOfBinds over a stored expr. It reads the binds
// lexically (StatementBinds), not through the full gate: a statement that
// reads other metrics through metric() is refused by the table gate when
// it is analyzed without the resolver's aliases, and its scope must still
// read profile when it binds :steam_id.
func ScopeOfExpr(expr string) string {
	return ScopeOfBinds(StatementBinds(expr))
}

// RefShape is the shape of a metric statement's reserved binds as its
// metric('…') reference reads them under — the precedence refScopeSQL
// applies (steam, then round, match, map, else library). RefShapeUnknown is
// a statement the gate refuses: it keeps no key, so it reads conservatively
// (the whole change; the pairing rule never skips it).
type RefShape int

const (
	RefShapeUnknown RefShape = iota
	RefShapeLibrary
	RefShapeMatch
	RefShapeRound
	RefShapeSteam
	RefShapeMap
)

// RefShapeOfBinds classifies bind markers (the gate's textual list) by the
// reference's reading precedence. The live-scope binds (:window, :map, :side,
// :baseline) never move the shape: a live statement reads under its steam
// bind, a map-scoped one under :map_name.
func RefShapeOfBinds(binds []string) RefShape {
	used := map[string]bool{}
	for _, b := range binds {
		used[b] = true
	}
	switch {
	case used[":steam_id"]:
		return RefShapeSteam
	case used[":round"]:
		return RefShapeRound
	case used[":match_id"]:
		return RefShapeMatch
	case used[":map_name"]:
		return RefShapeMap
	}
	return RefShapeLibrary
}

// refShapeOfExpr is RefShapeOfBinds over a stored statement (its binds read
// through the gate). A statement the gate refuses reports RefShapeUnknown —
// the conservative reading that keeps no key.
func refShapeOfExpr(expr string) RefShape {
	st, gerr := AnalyzeMetricSQL(expr, nil)
	if gerr != nil {
		return RefShapeUnknown
	}
	return RefShapeOfBinds(st.Binds)
}

// ScopeShape is the shape a run scope reads under: the same precedence
// refScopeSQL applies to a statement's binds, spelled over the scope's
// values. The read gate's upstreamUnits consults it beside RefPairReads, so
// a scope classifies the same way on both sides of the rule.
func ScopeShape(sc RawScope) RefShape {
	switch {
	case sc.SteamID != "":
		return RefShapeSteam
	case sc.Round > 0:
		return RefShapeRound
	case sc.MatchID > 0:
		return RefShapeMatch
	case sc.Map != "":
		return RefShapeMap
	}
	return RefShapeLibrary
}

// RefPairReads is THE pairing rule: whether a metric() reference reading
// under a downstream of shape down can read rows stored for an upstream unit
// of shape up. It is the invalidation-side spelling of refScopeSQL's read,
// and the read gate's upstreamUnits consults it too (one rule, two
// consumers), so the save-side cascade and the compute side can never
// disagree about which pairings read rows. A pairing no reference can read
// marks nothing behind. An unclassifiable side (RefShapeUnknown) always
// reads: a statement the gate refuses keeps the conservative whole change.
func RefPairReads(down, up RefShape) bool {
	if down == RefShapeUnknown || up == RefShapeUnknown {
		return true
	}
	switch up {
	case RefShapeLibrary:
		return down == RefShapeLibrary
	case RefShapeMap:
		return down == RefShapeMap
	case RefShapeSteam:
		return down == RefShapeSteam
	case RefShapeRound:
		return down == RefShapeRound
	case RefShapeMatch:
		// A match unit's rows are read by a match reference (that match's
		// unit), a round reference (its scope_round 0 rows), a map reference
		// (the match is in the map's pool) and a steam reference (the
		// player's per-match rows).
		return down == RefShapeMatch || down == RefShapeRound ||
			down == RefShapeMap || down == RefShapeSteam
	}
	return true
}

// changeUnitShapes names the upstream unit shapes one changeScope's change
// can carry: the unit whose rows the write replaced (a library-wide run is
// the library unit, a map run the map unit, a career run the steam unit, a
// round run that round, a match run the match unit) or, for a write-side
// hook, the conservative union of the keys it carries. An empty result means
// the change carries no unit information at all.
func changeUnitShapes(sc changeScope) []RefShape {
	if sc.Whole {
		return []RefShape{RefShapeLibrary}
	}
	var out []RefShape
	if sc.MatchID > 0 {
		if sc.Round > 0 {
			out = append(out, RefShapeRound)
		} else {
			out = append(out, RefShapeMatch)
		}
	}
	if sc.SteamID != "" {
		out = append(out, RefShapeSteam)
	}
	if sc.MapName != "" {
		out = append(out, RefShapeMap)
	}
	return out
}

// changeReaches reports whether a dependent of the given shape can read a
// change of this scope: true when any unit shape the change carries is
// readable under the pairing rule, and true when the change carries no unit
// information (conservative — the whole change stands).
func changeReaches(down RefShape, sc changeScope) bool {
	shapes := changeUnitShapes(sc)
	if len(shapes) == 0 {
		return true
	}
	for _, up := range shapes {
		if RefPairReads(down, up) {
			return true
		}
	}
	return false
}

// matchMapName is the official-or-not map name a match row carries, read
// inside the caller's transaction. A match that is gone (or has no map) yields
// ”, which the caller treats as no map information.
func matchMapName(tx *sql.Tx, matchID int64) (string, error) {
	var name sql.NullString
	err := tx.QueryRow(`SELECT map FROM matches WHERE id = ?`, matchID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	return name.String, nil
}

// bumpMarkSeq records, on the mark axis (metric_mark_seq), that a write
// reached metricID's units. It runs beside every unit-level mark, inside the
// same transaction: the mark's own UPDATE on metric_values/metric_runs can
// touch zero rows — a first-ever compute has no run record, an already-marked
// record does not move — while the counter always does, and a compute's
// stamp re-reads it before it stores (UnitStamp / unitMoved). A
// whole-metric version bump never calls it: metrics.version already carries
// that case. Never called for a metric that is not being marked, so an
// unrelated metric's in-flight store is never aborted by it.
func bumpMarkSeq(tx *sql.Tx, metricID int64) error {
	if _, err := tx.Exec(`INSERT INTO metric_mark_seq (metric_id, seq) VALUES (?, 1)
		 ON CONFLICT(metric_id) DO UPDATE SET seq = seq + 1`, metricID); err != nil {
		return fmt.Errorf("couldn't record the metric's mark: %w", err)
	}
	return nil
}

// markMapUnitBehind stamps behind the rows and run records of one map unit of
// metricID (the map-scoped unit: match 0, no steam id, the map's scope tag).
func markMapUnitBehind(tx *sql.Tx, metricID int64, mapName string) error {
	if _, err := tx.Exec(`UPDATE metric_values SET metric_version = 0 WHERE metric_id = ? AND scope_map = ?`, metricID, mapName); err != nil {
		return fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	if _, err := tx.Exec(`UPDATE metric_runs SET metric_version = 0 WHERE metric_id = ? AND scope_map = ?`, metricID, mapName); err != nil {
		return fmt.Errorf("couldn't update the dependent metrics: %w", err)
	}
	return bumpMarkSeq(tx, metricID)
}

// matchDataTables are the tables a match's own rows live in, the ones a write
// to that match changes: the matches header plus the child tables, minus the
// derived metric stores (metric_values and metric_runs are outputs a metric
// produces, not inputs it reads). The header belongs to the set: matches is
// metric-readable, and its columns are ordinary metric inputs — map_matches
// reads status and map, and patch_version, score_*, real_rounds,
// duration_ticks and extracted_at are read like any other column. A metric
// whose touched set holds matches therefore goes behind on every write to the
// header (a create, a status flip, an extract, a delete), by the same
// table-granular rule every other write uses.
func matchDataTables() []string {
	out := []string{"matches"}
	for _, t := range childTables {
		if t == "metric_values" || t == "metric_runs" {
			continue
		}
		out = append(out, t)
	}
	return out
}

// touchesAnyOf reports whether an encoded touched set holds one of tables.
func touchesAnyOf(touched string, tables []string) bool {
	for _, t := range parseTouched(touched) {
		for _, want := range tables {
			if t == want {
				return true
			}
		}
	}
	return false
}

// markMatchWritesBehind is the write-side freshness hook (03-QUERIES §4, B4):
// a write that changed tables of one match marks behind every metric whose
// touched set holds one of them. A library-wide metric goes behind as a whole;
// a metric bound to a match goes behind for that match only; a metric bound to
// a player goes behind for the match's players (players lists every player
// the write may have changed). Runs inside the caller's transaction, before
// its commit.
func markMatchWritesBehind(tx *sql.Tx, matchID int64, tables []string, players []string) error {
	touchesAny := func(touched string) bool { return touchesAnyOf(touched, tables) }
	type root struct {
		id         int64
		name, expr string
	}
	rows, err := tx.Query(`SELECT id, name, run_expr, touched FROM metrics`)
	if err != nil {
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	var roots []root
	for rows.Next() {
		var r root
		var touched string
		if err := rows.Scan(&r.id, &r.name, &r.expr, &touched); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		if touchesAny(touched) {
			roots = append(roots, r)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	rows.Close()
	for _, r := range roots {
		d := dependentRow{ID: r.id, Name: r.name, RunExpr: r.expr}
		scopes := []changeScope{{Whole: true}}
		switch refShapeOfExpr(r.expr) {
		case RefShapeMap:
			// A map-bound root's unit is the match's map: the match id names it
			// (invalidateDependent looks the map up), no player fan-out.
			scopes = []changeScope{{MatchID: matchID}}
		case RefShapeMatch, RefShapeRound, RefShapeSteam:
			// Every bound root fans out to the match's players, not only a
			// player-bound one: a match-bound root's dependents may bind
			// steam_id (a career metric built through metric()), and the
			// cascade reaches them only through a player scope.
			scopes = []changeScope{{MatchID: matchID}}
			for _, p := range players {
				scopes = append(scopes, changeScope{MatchID: matchID, SteamID: p})
			}
		}
		for _, sc := range scopes {
			if _, err := invalidateDependent(tx, d, sc); err != nil {
				return err
			}
			if err := invalidateDependents(tx, r.id, sc); err != nil {
				return err
			}
		}
	}
	return nil
}

// markMatchMapBehind is the map-unit hook for a match whose status or
// presence changes (ready flips, failures, delete): a map-bound metric counts
// the ready matches of a map, so the match's map unit goes behind for every
// map-bound metric, and the dependents that unit reaches go with it. The
// match row must still hold its map when this runs (call it before a delete).
// Runs inside the caller's transaction.
func markMatchMapBehind(tx *sql.Tx, matchID int64) error {
	type root struct {
		id         int64
		name, expr string
	}
	rows, err := tx.Query(`SELECT id, name, run_expr FROM metrics`)
	if err != nil {
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	var roots []root
	for rows.Next() {
		var r root
		if err := rows.Scan(&r.id, &r.name, &r.expr); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		roots = append(roots, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't update the metric versions: %w", err)
	}
	rows.Close()
	sc := changeScope{MatchID: matchID}
	for _, r := range roots {
		if refShapeOfExpr(r.expr) != RefShapeMap {
			continue
		}
		d := dependentRow{ID: r.id, Name: r.name, RunExpr: r.expr}
		if _, err := invalidateDependent(tx, d, sc); err != nil {
			return err
		}
		if err := invalidateDependents(tx, r.id, sc); err != nil {
			return err
		}
	}
	return nil
}

// rowQuerier is the read surface shared by *sql.DB and *sql.Tx: both the
// write handle and an open transaction answer single-row and multi-row
// reads, so a freshness check can run on either.
type rowQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// playerIDsOf lists the distinct players of the given matches.
func playerIDsOf(q rowQuerier, matchIDs []int64) ([]string, error) {
	if len(matchIDs) == 0 {
		return nil, nil
	}
	ph := make([]string, len(matchIDs))
	args := make([]any, len(matchIDs))
	for i, id := range matchIDs {
		ph[i] = "?"
		args[i] = id
	}
	rows, err := q.Query(`SELECT DISTINCT steam_id FROM players WHERE match_id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RebuildCareerForMatches rebuilds the career rollup after a change to the
// given matches' analysis: only their players' career values are invalidated.
func (s *Store) RebuildCareerForMatches(matchIDs []int64) error {
	steamIDs, err := playerIDsOf(s.db, matchIDs)
	if err != nil {
		return err
	}
	return s.RebuildCareerFor(steamIDs)
}

// valueScope names the scope a fresh-value read runs under. Each scope
// spells only its own binds; the freshness test is always metricValueFreshCond
// (through freshValueSQL), so no read can spell it differently.
type valueScope int

const (
	// scopeMatch is the match grain: match_id = :match_id, round-grain rows
	// excluded (GetMetricValuesForMatch).
	scopeMatch valueScope = iota
	// scopeRound is one round's player-free rows (GetMetricValuesForRound).
	scopeRound
	// scopePlayer is the career grain, match_id = 0, optionally one subject
	// (GetMetricValuesForPlayer).
	scopePlayer
	// scopeSeries is one subject's per-match rows, carrying the match's patch
	// and import time (GetPlayerMetricSeries).
	scopeSeries
	// scopeMap is the map grain: match_id 0 and no steam id, one official
	// map's rows (the map bind carries the name; GetMetricValuesForMap).
	scopeMap
	// scopeRef is a metric('name') reference: the scope is chosen from the
	// statement's own binds, and a stale row stays with a NULL value so the
	// statement sees it as behind (MetricRefSQL).
	scopeRef
)

// sqlVal is one bind as the builder spells it: a positional `?` that carries
// its argument, or a named placeholder (a reference's bind, which the
// statement's executor binds later) that carries none.
type sqlVal struct {
	expr   string
	arg    any
	hasArg bool
}

// argVal is a positional bind: `?` plus its argument.
func argVal(v any) sqlVal { return sqlVal{expr: "?", arg: v, hasArg: true} }

// namedVal is a named bind, written as :name for the statement's executor.
func namedVal(name string) sqlVal { return sqlVal{expr: ":" + name} }

// literalVal is a SQL text written as is (no argument).
func literalVal(s string) sqlVal { return sqlVal{expr: s} }

// freshRead describes one fresh-value read for freshValueSQL.
type freshRead struct {
	scope valueScope
	// metricName names the metric for scopeRef; it is written as a SQL literal.
	metricName string
	// metricIDs narrows every other scope; empty means every metric.
	metricIDs []int64
	// binds holds the scope's binds by name: "match_id", "round", "steam_id".
	// scopePlayer's steam_id is optional (absent = the whole career bucket).
	// scopeRef reads the binds the statement itself names.
	binds map[string]sqlVal
	// rule is the run's analysis rule version, the freshness stamp's bound.
	rule sqlVal
}

// freshValueSQL is THE fresh-value SELECT builder. Every fresh-value read of
// the store is built here: the UI reads (scopeMatch, scopeRound, scopePlayer,
// scopeSeries) and a metric('name') reference (scopeRef). The freshness
// predicate (metricValueFreshCond) is spelled in this one place, so a
// reference and a UI read can never disagree about what "fresh" means.
// It returns the statement and its positional arguments in textual order.
func freshValueSQL(r freshRead) (string, []any) {
	var args []any
	spell := func(v sqlVal) string {
		if v.hasArg {
			args = append(args, v.arg)
		}
		return v.expr
	}
	bind := func(name string) string { return spell(r.binds[name]) }

	fresh := strings.Replace(metricValueFreshCond, "?", spell(r.rule), 1)

	var scope string
	switch r.scope {
	case scopeMatch:
		scope = "v.match_id = " + bind("match_id") + " AND v.scope_round = 0"
	case scopeRound:
		scope = "v.match_id = " + bind("match_id") + " AND v.scope_round = " + bind("round") +
			" AND v.scope_steam_id = ''"
	case scopePlayer:
		scope = "v.match_id = 0"
		if _, ok := r.binds["steam_id"]; ok {
			scope += " AND v.subject_key = " + bind("steam_id")
		}
	case scopeMap:
		scope = "v.match_id = 0 AND v.scope_steam_id = '' AND v.scope_round = 0"
	case scopeSeries:
		// A series point is one match of the trend, and the ruling is about
		// which MATCHES count, not only about aggregation: a point for a match
		// that left the ready pool disagrees with map_matches on the same
		// surface. Only ready matches count here too (readyMatchCond, the one
		// spelling), so the series draws exactly the pool map_matches counts.
		scope = "v.value IS NOT NULL AND v.subject_key = " + bind("steam_id") +
			" AND v.match_id > 0 AND mt.extracted_at IS NOT NULL AND " + readyMatchCond +
			" AND " + HumanOnlyBySteamID("v.subject_key")
	case scopeRef:
		scope = refScopeSQL(r.binds)
	}
	// The live-scope tags (phase 4): a read names the window, map, side and
	// baseline it wants, and every other read names '' for each, so a live
	// row never reads as a unit of a non-live scope or of another window.
	// A map-scoped statement's reference names its map as :map_name, which
	// the reference's scope tags by (the map column), so a library-wide or
	// other-map value never reads as this map's.
	mapBind := "map"
	mapUnitRef := false
	if r.scope == scopeRef {
		if _, ok := r.binds["map_name"]; ok {
			mapBind = "map_name"
			mapUnitRef = true
		}
	}
	for _, t := range []struct{ col, bind string }{
		{"window", "window"}, {"map", mapBind}, {"side", "side"}, {"baseline", "baseline"},
	} {
		if v, ok := r.binds[t.bind]; ok {
			if t.col == "map" && mapUnitRef {
				// A map-bound reference reads BOTH the upstream's own map unit
				// (scope_map = the map) and the per-match rows it pools, which
				// carry no map tag — a match row's unit is its match.
				scope += " AND ((v.scope_map = '' AND v.match_id > 0) OR v.scope_map = " + spell(v) + ")"
				continue
			}
			scope += " AND v.scope_" + t.col + " = " + spell(v)
		} else {
			scope += " AND v.scope_" + t.col + " = ''"
		}
	}

	if r.scope == scopeRef {
		// The reference's column shape: a per-match value's order columns
		// ride along (NULL on a subject total), and the value is NULL for a
		// stale row. Its binds are named, so it carries no arguments.
		lit := "'" + strings.ReplaceAll(r.metricName, "'", "''") + "'"
		// matches is joined by primary key, one row per value (a subject-total row
		// has match_id 0 and no match, so its order columns are NULL).
		return "(SELECT v.subject_key AS subject_key, v.dim AS dim, CASE WHEN " + fresh + " THEN v.value END AS value," +
			" CASE WHEN v.match_id > 0 THEN v.match_id END AS match_id," +
			" CASE WHEN v.match_id > 0 THEN mt.patch_version END AS patch_version," +
			" CASE WHEN v.match_id > 0 THEN mt.extracted_at END AS extracted_at" +
			" FROM metric_values v JOIN metrics m ON m.id = v.metric_id" +
			" LEFT JOIN matches mt ON mt.id = v.match_id" +
			" WHERE m.name = " + lit + " AND " + scope + ")", args
	}

	var sel, order string
	if r.scope == scopeSeries {
		sel = "SELECT v.metric_id, v.match_id, v.value, mt.patch_version, mt.extracted_at" +
			" FROM metric_values v JOIN metrics m ON m.id = v.metric_id JOIN matches mt ON mt.id = v.match_id"
		// The trend's x axis: known patches ascending, unknowns trailing, then
		// the within-patch tiebreakers (GetPlayerMetricSeries's doc).
		order = " ORDER BY (mt.patch_version = 0) ASC, mt.patch_version ASC," +
			" mt.extracted_at ASC, mt.id ASC, v.metric_id ASC"
	} else {
		sel = "SELECT v.metric_id, v.subject_key, v.dim, v.value, v.value_key" +
			" FROM metric_values v JOIN metrics m ON m.id = v.metric_id"
		if r.scope == scopeMap {
			// A map statistic's extra columns (row_json: the denominator a panel shows as n) ride along.
			sel = "SELECT v.metric_id, v.subject_key, v.dim, v.value, v.value_key, v.row_json" +
				" FROM metric_values v JOIN metrics m ON m.id = v.metric_id"
		}
		order = " ORDER BY " + metricOrder + ", v.subject_key"
		if r.scope == scopeRound {
			order += ", v.dim"
		}
	}
	q := sel + " WHERE " + fresh + " AND " + scope
	if len(r.metricIDs) > 0 {
		ph := make([]string, len(r.metricIDs))
		for i, id := range r.metricIDs {
			ph[i] = "?"
			args = append(args, id)
		}
		q += " AND v.metric_id IN (" + strings.Join(ph, ",") + ")"
	}
	return q + order, args
}

// refScopeSQL is the scope a metric('name') reference reads under, chosen
// from the statement's own binds (the rule MetricRefSQL has always applied):
// a player bind reads that player's profile rows and per-match rows, a round
// bind the match's round 0 and that match, a match bind the match-grain rows,
// a map bind the map's own unit AND the per-match rows of that map's matches
// (a map-scoped statement pools a match-scoped upstream — the zone seeds do),
// and no bind the library-wide career rows. The binds are named placeholders,
// so they are spelled as they are.
//
// Every arm that POOLS over matches pools ready matches only (readyMatchCond):
// the player's per-match arm and the map's match pool read exactly the rows
// the read gate enumerated as upstream units (ReadyMatchIDsForPlayer,
// ReadyMatchIDsForMap), so a match that left the ready pool can neither be
// served while fresh-stamped nor silently vanish after a bump. The career,
// map and library arms are one stored pooled row each (match 0): there is no
// per-row match to filter, and the statement that computes that row carries
// the predicate itself (see the schema.sql sweep note in seed_macros.go).
func refScopeSQL(b map[string]sqlVal) string {
	has := func(k string) bool { _, ok := b[k]; return ok }
	switch {
	case has("steam_id"):
		s := b["steam_id"].expr
		return "(v.scope_steam_id = " + s + " OR (v.match_id IN (SELECT id FROM matches WHERE " +
			readyMatchCond + ") AND v.scope_round = 0 AND v.subject_key = " + s + "))"
	case has("round"):
		return "v.match_id = " + b["match_id"].expr + " AND v.scope_round IN (0, " + b["round"].expr + ")"
	case has("match_id"):
		return "v.match_id = " + b["match_id"].expr + " AND v.scope_round = 0"
	case has("map_name"):
		// The map's own unit (match 0, no subject) plus the rows of every
		// READY match played on that map. The scope_map tag freshValueSQL
		// spells for this case keeps a library-wide row and a career row out.
		return "((v.match_id = 0 AND v.scope_steam_id = '') OR" +
			" v.match_id IN (SELECT id FROM matches WHERE " + readyMatchCond + " AND map = " + b["map_name"].expr + ")) AND v.scope_round = 0"
	default:
		return "v.match_id = 0 AND v.scope_steam_id = '' AND v.scope_round = 0"
	}
}

// MetricRefSQL is the subquery a metric('name') reference is rewritten to
// when the statement runs. It is freshValueSQL's scopeRef read: the stored
// value of the named metric for the statement's own bound scope, carrying
// subject_key and dim through, and yielding NULL for a stored value that is
// behind. A missing value yields no row. binds is the statement's own bind
// list: the reference reads the scope the statement runs under, and an
// unbound statement reads the library-wide values. The name is written as a
// SQL literal, so it cannot break the text.
//
// Besides subject_key, dim and value, the reference carries the order columns
// of a per-match value's match: match_id, patch_version and extracted_at.
// They are NULL on a subject-total row (match_id 0), so a statement that
// selects only subject_key, dim and value is unaffected. A statement ranks a
// player's per-match values with them, the way GetPlayerMetricSeries orders
// the series.
func MetricRefSQL(name string, binds []string, ruleVersion int) string {
	bs := make(map[string]sqlVal, len(binds))
	for _, b := range binds {
		n := strings.TrimPrefix(b, ":")
		bs[n] = namedVal(n)
	}
	q, _ := freshValueSQL(freshRead{
		scope:      scopeRef,
		metricName: name,
		binds:      bs,
		rule:       literalVal(fmt.Sprint(ruleVersion)),
	})
	return q
}

// deriveBuiltinDeps writes metric_deps for every builtin metric from its
// metric('name') references. schema.sql seeds a
// builtin with no edges, and only a user save re-derives them, so without
// this the dependency cascade (invalidateDependents) never reaches a builtin
// that reads another metric. It runs on every Open inside the schema
// transaction; each builtin's edge set is replaced wholesale, so it is
// idempotent.
func deriveBuiltinDeps(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id, run_expr FROM metrics WHERE origin = 'builtin'`)
	if err != nil {
		return fmt.Errorf("couldn't derive the builtin dependencies: %w", err)
	}
	type builtin struct {
		id   int64
		expr string
	}
	var all []builtin
	for rows.Next() {
		var b builtin
		if err := rows.Scan(&b.id, &b.expr); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't derive the builtin dependencies: %w", err)
		}
		all = append(all, b)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't derive the builtin dependencies: %w", err)
	}
	rows.Close()
	for _, b := range all {
		st, gerr := AnalyzeMetricSQL(b.expr, nil)
		if gerr != nil {
			continue
		}
		seen := map[string]bool{}
		var deps []string
		for _, r := range st.Refs {
			if !seen[r.Name] {
				seen[r.Name] = true
				deps = append(deps, r.Name)
			}
		}
		if err := replaceMetricDeps(tx, b.id, deps); err != nil {
			return err
		}
	}
	return nil
}
