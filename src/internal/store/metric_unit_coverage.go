package store

import (
	"fmt"
)

// The per-unit coverage read (the scoped state read): one unit's answer to the
// behind predicate, with no library-wide scan. It answers the same question as
// MetricCoverage's Behind for that unit, by the same classification
// (classifyBinds) and the same unit probes as staleMatchUnits and
// staleSteamUnits. Only the metric list, the classification and the
// library-wide answers of the shapes with no per-unit breakdown are shared;
// the match and steam probes run per unit.

// bindShape is a metric's bind shape: which units the sweep enumerates for it.
type bindShape int

const (
	// bindUnparsed: the statement does not analyze. Behind, never fresh.
	bindUnparsed bindShape = iota
	// bindConstBehind: a shape the sweep never proves fresh (steam with match or
	// round, or round without match). Behind, always.
	bindConstBehind
	// bindMatch: :match_id alone. One unit per ready match.
	bindMatch
	// bindSteam: :steam_id alone. One unit per human of a ready match.
	bindSteam
	// bindRound: :match_id with :round. The library-wide round EXISTS.
	bindRound
	// bindLibrary: no unit bind. The library-wide unit.
	bindLibrary
	// bindMap: :map_name. One unit per official map with a ready match.
	bindMap
)

// officialMapSQL is the SQL spelling of mappack.IsMapName (^de_[a-z0-9_]+$)
// over a matches alias mt: the store cannot import mappack, so the same rule
// is spelled as GLOB. A map that is not official is no map unit.
const officialMapSQL = `mt.map GLOB 'de_*' AND length(mt.map) > 3 AND mt.map NOT GLOB '*[^a-z0-9_]*'`

// bindInfo is a statement's bind classification: its shape (see bindShape)
// plus whether it binds :match_id — the flag that says the statement's units
// are keyed to a match, which is what makes a FAILED match's refusal its own
// (the failed-match state read asks it of every metric of the unit's match).
type bindInfo struct {
	shape      bindShape
	matchBound bool
}

// classifyBinds is the one spelling of a statement's bind shape, shared by the
// library coverage (rawBehind) and the per-unit read.
func classifyBinds(expr string) bindShape {
	return analyzeBinds(expr).shape
}

// analyzeBinds is classifyBinds with the :match_id flag: ONE parse answers
// both, so a coverage load classifies each statement once.
func analyzeBinds(expr string) bindInfo {
	st, gerr := AnalyzeMetricSQL(expr, nil)
	if gerr != nil {
		return bindInfo{shape: bindUnparsed}
	}
	used := map[string]bool{}
	for _, b := range st.Binds {
		used[b] = true
	}
	var shape bindShape
	switch {
	case used[":match_id"] && !used[":steam_id"] && !used[":round"]:
		shape = bindMatch
	case used[":steam_id"] && (used[":match_id"] || used[":round"]):
		shape = bindConstBehind
	case used[":round"] && !used[":match_id"]:
		shape = bindConstBehind
	case used[":steam_id"]:
		shape = bindSteam
	case used[":round"]:
		shape = bindRound
	case used[":map_name"]:
		shape = bindMap
	default:
		shape = bindLibrary
	}
	return bindInfo{shape: shape, matchBound: used[":match_id"]}
}

// libraryMissing is the library-wide Behind word of a shape: true when some
// unit the shape expects has no fresh run record (every ready match for a
// match shape, every ready human for a steam shape, every ready round for a
// round shape, the library-wide unit otherwise). rule is the already-adjusted
// rule version. The two match-bound shapes (round, match) also spell the
// analysis axis — their units ARE matches; the steam, map and library shapes
// carry no single match, exactly as metricValueFreshCond passes for
// match_id 0 rows.
func (s *Store) libraryMissing(shape bindShape, metricID int64, version int, derivs []string) (bool, error) {
	const fresh = `r.metric_version >= ?`
	var unitsMissing string
	switch shape {
	case bindSteam:
		// Career units carry no match: no stamp gates them.
		unitsMissing = `EXISTS (SELECT 1 FROM players p JOIN matches mt ON mt.id = p.match_id
			WHERE mt.status = 'ready' AND p.is_bot = 0
			AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
				AND r.scope_steam_id = p.steam_id AND r.scope_round = 0 AND ` + fresh + `))`
	case bindRound:
		// A round unit is fresh when its match is current and the run is fresh.
		unitsMissing = `EXISTS (SELECT 1 FROM rounds rd JOIN matches mt ON mt.id = rd.match_id
			WHERE mt.status = 'ready'
			AND NOT (` + stampsCurrentSQL("rd.match_id", derivs) + ` AND EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = rd.match_id
				AND r.scope_steam_id = '' AND r.scope_round = rd.number AND ` + fresh + `)))`
	case bindMap:
		unitsMissing = `EXISTS (SELECT 1 FROM matches mt WHERE mt.status = 'ready' AND ` + officialMapSQL + `
			AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
				AND r.scope_steam_id = '' AND r.scope_round = 0 AND r.scope_map = mt.map AND ` + fresh + `))`
	case bindMatch:
		unitsMissing = `EXISTS (SELECT 1 FROM matches mt WHERE mt.status = 'ready'
			AND NOT (` + stampsCurrentSQL("mt.id", derivs) + ` AND EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = mt.id
				AND r.scope_steam_id = '' AND r.scope_round = 0 AND ` + fresh + `)))`
	default:
		// The library-wide unit exists only once a ready match does: an
		// empty library owes nothing (the same guard the profile clause
		// uses), so a failed import never leaves a builtin behind.
		unitsMissing = `EXISTS (SELECT 1 FROM matches mt WHERE mt.status = 'ready')
			AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
			AND r.scope_steam_id = '' AND r.scope_round = 0 AND ` + fresh + `)`
	}
	var missing int
	if err := s.rdb().QueryRow(`SELECT CASE WHEN `+unitsMissing+` THEN 1 ELSE 0 END`,
		metricID, version).Scan(&missing); err != nil {
		return false, err
	}
	return missing != 0, nil
}

// UnitCoverage is ONE metric's coverage answer for ONE unit: Behind is the
// unit's own answer, Enabled is the metric's flag (a disabled metric is never
// behind), and AnalysisFailed is the ONE refusal that is terminal: the unit is
// keyed to a match whose analysis FAILED (matches.status 'failed'), so its
// analysis-dependent rows cannot arrive until someone reprocesses the match
// (store.AnalysisPending refuses the unit for exactly that reason; the state
// reads word it failed with the reprocess reason instead of pending —
// metriccompute.go's computeState).
type UnitCoverage struct {
	MetricID       int64
	Enabled        bool
	Behind         bool
	AnalysisFailed bool
}

// unitMetric is one metric's shared part of the per-unit read.
type unitMetric struct {
	id      int64
	version int
	shape   bindShape // set only for an enabled metric with a known touched set
	enabled bool
	// matchBound is true when the statement binds :match_id: its units are
	// keyed to a match, so a FAILED match's refusal is its own (ForMatch's
	// AnalysisFailed flag).
	matchBound bool
	// fixed is the answer for every unit when the metric has no per-unit
	// probe (disabled, touched unknown, unparsed, the constant shapes, and the
	// library-wide round and library shapes).
	fixed bool
	// derivs are the stamped derivations this metric's touched set reads: a
	// unit is fresh only while its match is current for each of them.
	derivs []string
	// word is the library-wide Behind word of a per-unit metric, read by the
	// unit of the OTHER scope (a player read of a :match_id metric, a match
	// read of a :steam_id metric). It is unit-independent: computed once per
	// view, when first needed.
	word      bool
	wordKnown bool
}

// UnitCoverageView is the shared state of a per-unit coverage read. Load it
// once per read (LoadUnitCoverage) and reuse it for every unit of a batch: the
// metric list, its classification, and the library-wide answers are computed
// here, once.
type UnitCoverageView struct {
	s       *Store
	metrics []unitMetric
}

// LoadUnitCoverage reads the metric list in the canonical order (the same
// order MetricCoverage uses) and classifies each metric. The library-wide
// answers for round and library shapes are computed here (one bounded EXISTS
// each); match and steam shapes are answered per unit by ForMatch and ForSteam.
func (s *Store) LoadUnitCoverage() (*UnitCoverageView, error) {
	rows, err := s.rdb().Query(
		// The run form, as MetricCoverage reads it (see there).
		`SELECT m.id, CASE WHEN m.run_expr <> '' THEN m.run_expr ELSE m.expr END, m.touched, m.version, m.enabled
		FROM metrics m
		ORDER BY ` + metricOrder,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
	}
	type raw struct {
		id      int64
		expr    string
		touched string
		version int
		enabled bool
	}
	var list []raw
	for rows.Next() {
		var r raw
		var enabled int
		if err := rows.Scan(&r.id, &r.expr, &r.touched, &r.version, &enabled); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
		}
		r.enabled = enabled != 0
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
	}
	_ = rows.Close()

	v := &UnitCoverageView{s: s, metrics: make([]unitMetric, 0, len(list))}
	for _, r := range list {
		m := unitMetric{id: r.id, version: r.version, enabled: r.enabled}
		switch {
		case !r.enabled:
			// A disabled metric is never behind: nothing is pending for it.
			m.fixed = false
		case r.touched == "":
			// An unknown touched set reads behind, never fresh.
			m.fixed = true
		default:
			m.derivs = derivationsTouching(r.touched)
			info := analyzeBinds(r.expr)
			m.shape, m.matchBound = info.shape, info.matchBound
			switch m.shape {
			case bindUnparsed, bindConstBehind:
				m.fixed = true
			case bindRound, bindLibrary, bindMap:
				behind, err := s.libraryMissing(m.shape, r.id, r.version, m.derivs)
				if err != nil {
					return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
				}
				m.fixed = behind
			}
		}
		v.metrics = append(v.metrics, m)
	}
	return v, nil
}

// libraryWord is metric i's library-wide Behind word, cached on the view.
func (v *UnitCoverageView) libraryWord(i int) (bool, error) {
	m := &v.metrics[i]
	if !m.wordKnown {
		behind, err := v.s.libraryMissing(m.shape, m.id, m.version, m.derivs)
		if err != nil {
			return false, err
		}
		m.word, m.wordKnown = behind, true
	}
	return m.word, nil
}

// ForMatch answers every metric for ONE match. A :match_id metric is behind
// for this match only when the match is ready and has no fresh run record for
// the metric (the per-unit spelling of staleMatchUnits). A :steam_id metric has
// no per-match list, so it keeps its library-wide word, as the scoped read
// always did. Every other metric keeps its shared answer.
//
// The match's own analysis verdict rides along (AnalysisFailed): a match whose
// analysis FAILED refuses every match-bound, analysis-dependent unit of it
// forever (the read gate's AnalysisPending refusal, which never clears without
// a reprocess), so those units report the terminal refusal instead of the
// pending word the other refusals keep. Every other unit — a ready match
// waiting on its analysis, a fact-only metric, a career or library unit — is
// answered exactly as before.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func (v *UnitCoverageView) ForMatch(matchID int64) ([]UnitCoverage, error) {
	failed, err := v.s.MatchAnalysisFailed(matchID)
	if err != nil {
		return nil, err
	}
	out := make([]UnitCoverage, 0, len(v.metrics))
	for i, m := range v.metrics {
		behind := m.fixed
		var err error
		switch m.shape {
		case bindMatch:
			behind, err = v.s.matchUnitBehind(m.id, matchID, m.version, m.derivs)
		case bindSteam:
			behind, err = v.libraryWord(i)
		}
		if err != nil {
			return nil, err
		}
		// The failed-match refusal, asked only when it can answer true: the
		// match failed, the unit is keyed to it, and its metric reads an
		// analysis table (the same three conditions store.AnalysisPending's
		// match branch refuses on).
		analysisFailed := false
		if failed && m.matchBound && len(m.derivs) > 0 {
			analysisFailed, err = v.s.matchUnitRefused(matchID, m.derivs)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, UnitCoverage{
			MetricID: m.id, Enabled: m.enabled, Behind: behind, AnalysisFailed: analysisFailed,
		})
	}
	return out, nil
}

// MatchAnalysisFailed reports whether the match exists and its analysis has
// FAILED — matches.status 'failed', the terminal state a failed import or a
// failed analysis pass leaves (models.StatusFailed). No analysis row can
// arrive for such a match until it is reprocessed. THE one spelling of that
// status question: the coverage view asks it for the failed word
// (UnitCoverage.AnalysisFailed, the in-app cell's "analysis failed —
// reprocess this match") and the report render funnel refuses on it
// (renderTemplateDoc in platformservice.go), so the cell and the report can
// never disagree about which matches failed.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func (s *Store) MatchAnalysisFailed(matchID int64) (bool, error) {
	var failed bool
	if err := s.rdb().QueryRow(
		`SELECT EXISTS (SELECT 1 FROM matches WHERE id = ? AND status = 'failed')`, matchID,
	).Scan(&failed); err != nil {
		return false, fmt.Errorf("couldn't read the match's analysis state: %w", err)
	}
	return failed, nil
}

// matchUnitRefused is store.AnalysisPending's MATCH branch for ONE metric's
// derivation set: the match exists and is not current for every derivation the
// metric touches, which is exactly why the read gate refuses this match-bound
// unit (scope.MatchID > 0). It is only asked of a match whose analysis failed
// (MatchAnalysisFailed) — the one refusal of that branch that never clears on
// its own.
func (s *Store) matchUnitRefused(matchID int64, derivs []string) (bool, error) {
	var refused bool
	if err := s.rdb().QueryRow(
		`SELECT EXISTS (SELECT 1 FROM matches m WHERE m.id = ? AND NOT `+stampsCurrentSQL("m.id", derivs)+`)`,
		matchID,
	).Scan(&refused); err != nil {
		return false, fmt.Errorf("couldn't read the match's analysis refusal: %w", err)
	}
	return refused, nil
}

// ForMap answers every metric for ONE official map (mapName): a :map_name
// metric is behind for this map only when the map has a ready match and no
// fresh map run record for the metric (the per-unit spelling of libraryMissing's
// map clause). A :match_id or :steam_id metric has no per-map list, so it keeps
// its library-wide word. Every other metric keeps its shared answer.
func (v *UnitCoverageView) ForMap(mapName string) ([]UnitCoverage, error) {
	out := make([]UnitCoverage, 0, len(v.metrics))
	for i, m := range v.metrics {
		behind := m.fixed
		var err error
		switch m.shape {
		case bindMap:
			behind, err = v.s.mapUnitBehind(m.id, mapName, m.version)
		case bindMatch, bindSteam:
			behind, err = v.libraryWord(i)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, UnitCoverage{MetricID: m.id, Enabled: m.enabled, Behind: behind})
	}
	return out, nil
}

// mapUnitBehind is ONE map unit's Behind word: true when the official map has a
// ready match and the metric has no fresh map run record for it.
func (s *Store) mapUnitBehind(metricID int64, mapName string, version int) (bool, error) {
	var missing int
	if err := s.rdb().QueryRow(
		`SELECT CASE WHEN EXISTS (SELECT 1 FROM matches mt WHERE mt.status = 'ready' AND mt.map = ? AND `+officialMapSQL+`
			AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
				AND r.scope_steam_id = '' AND r.scope_round = 0 AND r.scope_map = mt.map
				AND r.metric_version >= ?)) THEN 1 ELSE 0 END`,
		mapName, metricID, version,
	).Scan(&missing); err != nil {
		return false, fmt.Errorf("couldn't read the metric's map unit: %w", err)
	}
	return missing != 0, nil
}

// ForSteam answers every metric for ONE player (steam id). A :steam_id metric
// is behind for this player only when the player is a human of a ready match
// with no fresh career run record (the per-unit spelling of staleSteamUnits).
// A :match_id metric has no per-player list, so it keeps its library-wide
// word, as the scoped read always did. Every other metric keeps its shared
// answer.
func (v *UnitCoverageView) ForSteam(steamID string) ([]UnitCoverage, error) {
	out := make([]UnitCoverage, 0, len(v.metrics))
	for i, m := range v.metrics {
		behind := m.fixed
		var err error
		switch m.shape {
		case bindSteam:
			behind, err = v.s.steamUnitBehind(m.id, steamID, m.version)
		case bindMatch:
			behind, err = v.libraryWord(i)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, UnitCoverage{MetricID: m.id, Enabled: m.enabled, Behind: behind})
	}
	return out, nil
}

// matchUnitBehind is ONE match's unit of a :match_id metric: behind iff the
// match is ready and has no fresh run record — or the match's analysis is
// still behind the probe's rule version (analysisAxisClause, the axis
// metricValueFreshCond spells for the same unit).
func (s *Store) matchUnitBehind(metricID, matchID int64, version int, derivs []string) (bool, error) {
	var behind bool
	if err := s.rdb().QueryRow(`SELECT EXISTS (SELECT 1 FROM matches mt WHERE mt.id = ? AND mt.status = 'ready'
		AND NOT (`+stampsCurrentSQL("mt.id", derivs)+` AND EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = mt.id
			AND r.scope_steam_id = '' AND r.scope_round = 0
			AND r.metric_version >= ?)))`,
		matchID, metricID, version).Scan(&behind); err != nil {
		return false, fmt.Errorf("couldn't read the match's metric unit: %w", err)
	}
	return behind, nil
}

// steamUnitBehind is ONE player's unit of a :steam_id metric: behind iff the
// player is a human of a ready match and has no fresh career run record.
func (s *Store) steamUnitBehind(metricID int64, steamID string, version int) (bool, error) {
	var behind bool
	if err := s.rdb().QueryRow(`SELECT EXISTS (SELECT 1 FROM players p JOIN matches mt ON mt.id = p.match_id
		WHERE mt.status = 'ready' AND p.is_bot = 0 AND p.steam_id = ?
		AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
			AND r.scope_steam_id = p.steam_id AND r.scope_round = 0
			AND r.metric_version >= ?))`,
		steamID, metricID, version).Scan(&behind); err != nil {
		return false, fmt.Errorf("couldn't read the player's metric unit: %w", err)
	}
	return behind, nil
}

// MatchesPending reports, for each id in matchIDs, whether some match-scope
// metric is behind for that match: an enabled :match_id metric with a known
// touched set and no fresh run record for the match (matchUnitBehind). It is
// the per-row answer of the library list's pending column, computed for the
// page's rows only. The answer equals BehindMatches of MetricBehindCoverage
// for each row: the same enabled, known-touched, :match_id metrics, the same
// rule adjustment (rule 0 for a fact-only metric), and the same ready-match
// probe as staleMatchUnits. Only the rows' own units are read; the library-wide
// round and library words are never computed here.
func (s *Store) MatchesPending(matchIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(matchIDs) == 0 {
		return out, nil
	}
	rows, err := s.rdb().Query(
		// The run form, as MetricCoverage reads it (see there).
		`SELECT m.id, CASE WHEN m.run_expr <> '' THEN m.run_expr ELSE m.expr END, m.touched, m.version
		FROM metrics m
		WHERE m.enabled <> 0 AND m.touched <> ''
		ORDER BY ` + metricOrder,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match metric units: %w", err)
	}
	var metrics []unitMetric
	for rows.Next() {
		var m unitMetric
		var expr, touched string
		if err := rows.Scan(&m.id, &expr, &touched, &m.version); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("couldn't load the match metric units: %w", err)
		}
		if classifyBinds(expr) != bindMatch {
			continue
		}
		m.derivs = derivationsTouching(touched)
		metrics = append(metrics, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("couldn't load the match metric units: %w", err)
	}
	_ = rows.Close()
	for _, id := range matchIDs {
		for _, m := range metrics {
			behind, err := s.matchUnitBehind(m.id, id, m.version, m.derivs)
			if err != nil {
				return nil, err
			}
			if behind {
				out[id] = true
				break
			}
		}
	}
	return out, nil
}
