package store

// Upstream overlay rows bound into a dependent's statement (write-back
// plan 9.1): a metric('…') reference normally reads its upstream's
// stored rows from metric_values, so before the dependent's SQL could
// run, ensureInputs waited for the upstream's pending store op
// (FenceMetricUnits) and then read the persisted rows. The BOUND form
// reads the units of the reference that are pending in the overlay from
// a JSON parameter through json_each, and every other unit from
// metric_values, so the statement runs against the rows the pending op
// WOULD persist instead of waiting for them to commit.
//
// Equivalence (plan 9.2, TestRefBindingMatchesPersisted): the bound arm
// carries an execution-time GUARD (refBindGuardSQL) — the run record,
// the mark axis, the ready-match pool and the metric's live version,
// the axes OverlayFresh and unitMoved ask minus the derivation stamps
// (which settleRefBinds' RefBindFresh covers; see there for why) —
// evaluated inside the dependent's OWN statement against the same
// snapshot its metric_values arm reads. The bound arm serves its rows
// only while the guard holds; the metric_values arm excludes a bound
// unit exactly while that same guard holds (NOT (unit AND guard)), so
// at the statement's snapshot exactly one arm serves each unit and it
// serves what the persisted read would: guard held → the bound rows
// (the pending op's own rows, fresh for the version axis and settled
// fresh on the stamps axis); guard broken (a mark landed while the op
// was queued) → the stored rows through the unbound read, which is what
// the fence path returned after the op resolved without writing.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RefBind is one upstream unit's rows pending in the overlay, as a
// dependent's metric('…') reference binds them: the unit's identity
// (metric id + full scope — the tags a stored row of the unit carries),
// the metric version the rows were computed at, the UnitStamp the
// store's apply re-checks (the guard's axes), and the rows themselves.
// The rows are the overlay entry's — exactly what
// replaceRawMetricValuesTx would insert, scrubbed the same way at
// encoding time. seq and touched back settleRefBinds' freshness re-check
// (RefBindFresh); they are internal to the store.
type RefBind struct {
	MetricID int64
	Scope    RawScope
	Version  int
	Stamp    UnitStamp
	seq      uint64
	touched  []string
	rows     []RawMetricRow
}

// RefBindFor returns the overlay entry for one upstream unit as a
// RefBind, ready to bind. It reports false when no entry answers the
// unit — the store op has applied (the rows are in metric_values), was
// superseded by a newer compute (the replacement's entry is under the
// same key and this read re-fetches it), or was dropped. touched is the
// metric's stored touched set, the stamps axis RefBindFresh needs.
func (s *Store) RefBindFor(metricID int64, scope RawScope, touched []string) (RefBind, bool) {
	e, ok := s.OverlayGet(metricID, scope)
	if !ok {
		return RefBind{}, false
	}
	return RefBind{
		MetricID: metricID,
		Scope:    scope,
		Version:  e.version,
		Stamp:    e.stamp,
		seq:      e.seq,
		touched:  touched,
		rows:     e.rows,
	}, true
}

// RefBindRefresh re-reads the overlay entry a collected bind named,
// keeping the bind's touched set: settleRefBinds' supersede tracking,
// so a replacement's newer rows (and stamp) are what binds.
func (s *Store) RefBindRefresh(b RefBind) (RefBind, bool) {
	cur, ok := s.OverlayGet(b.MetricID, b.Scope)
	if !ok {
		return RefBind{}, false
	}
	return RefBind{
		MetricID: b.MetricID,
		Scope:    b.Scope,
		Version:  cur.version,
		Stamp:    cur.stamp,
		seq:      cur.seq,
		touched:  b.touched,
		rows:     cur.rows,
	}, true
}

// RefBindFresh is OverlayFresh for a collected bind: the SAME
// single-snapshot predicate (unit moved, metric version, derivation
// stamps) the canonical overlay hit takes. The dependent's statement
// re-checks the cheap axes itself at execution (refBindGuardSQL — the
// run record, the mark axis, the pool and the version, all cheap scalar
// reads); the derivation-stamp axis lives ONLY here, because spelling
// rowStampsCurrentSQL per bound unit multiplies the statement's
// subquery count past SQLite's nesting limit. settleRefBinds runs this
// once, after the unit's stamp has taken its place in the writer's
// queue, so a stamp move during the enqueue window drops the bind and
// the unit reads from metric_values instead — and a publish moves the
// metric's version too, which the execution-time guard catches for the
// remaining window.
func (s *Store) RefBindFresh(b RefBind) (bool, error) {
	return s.OverlayFresh(overlayEntry{
		seq: b.seq, metricID: b.MetricID, scope: b.Scope,
		version: b.Version, stamp: b.Stamp, rows: b.rows,
	}, b.touched)
}

// refBindJSON encodes the rows as the array the bound arm reads through
// json_each: one object per row, keyed s/d/v. The strings take the same
// scrub the apply applies, and the value is REAL (the column's
// affinity), so a bound row is byte-for-byte the row the store would
// persist; a NULL value stays JSON null and reads back as SQL NULL.
func (b RefBind) refBindJSON() (string, error) {
	type row struct {
		S string   `json:"s"`
		D string   `json:"d"`
		V *float64 `json:"v"`
	}
	out := make([]row, 0, len(b.rows))
	for _, r := range b.rows {
		v := r.Value
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			// SQLite stores NaN/±Inf as NULL (the persisted path's
			// read-back), so the bound row must read back the same way.
			v = nil
		}
		out = append(out, row{S: scrub(r.SubjectKey), D: scrub(r.Dim), V: v})
	}
	enc, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("couldn't encode the bound metric rows: %w", err)
	}
	return string(enc), nil
}

// MetricRefSQLBound is MetricRefSQL's BOUND form (plan 9.1): pending
// units read from a JSON parameter through json_each, every other unit
// from metric_values. It returns the reference subquery and the named
// parameters to bind beside the statement's own — one per (occurrence,
// unit), so each parameter appears exactly once in the text (a
// statement may reference the same metric more than once; occ is the
// reference's index in the gate's ref list). The reference reads the
// same scope the unbound form reads (refScopeSQL + the live-tag clause,
// both reused verbatim), so binding changes WHERE a pending unit's rows
// come from, never which rows the reference selects.
func MetricRefSQLBound(name string, binds []string, pending []RefBind, occ int) (string, []any, error) {
	bs := make(map[string]sqlVal, len(binds))
	for _, b := range binds {
		n := strings.TrimPrefix(b, ":")
		bs[n] = namedVal(n)
	}
	spell := func(v sqlVal) string { return v.expr } // the statement's executor binds these
	lit := "'" + strings.ReplaceAll(name, "'", "''") + "'"
	scope := refScopeSQL(bs) + liveTagClause(scopeRef, bs, spell)

	// The persisted arm: the unbound reference read, minus each bound
	// unit exactly while its guard holds — those rows come from the
	// bound arm instead, so no unit is ever served twice.
	persisted := "SELECT v.subject_key AS subject_key, v.dim AS dim, CASE WHEN " + metricValueFreshCond +
		" THEN v.value END AS value," +
		" CASE WHEN v.match_id > 0 THEN v.match_id END AS match_id," +
		" CASE WHEN v.match_id > 0 THEN mt.patch_version END AS patch_version," +
		" CASE WHEN v.match_id > 0 THEN mt.extracted_at END AS extracted_at" +
		" FROM metric_values v JOIN metrics m ON m.id = v.metric_id" +
		" LEFT JOIN matches mt ON mt.id = v.match_id" +
		" WHERE m.name = " + lit + " AND " + scope
	for _, b := range pending {
		persisted += " AND NOT (" + refUnitIdentitySQL(b) + " AND " + refBindGuardSQL(b) + ")"
	}

	arms := make([]string, 0, len(pending)+1)
	args := make([]any, 0, len(pending))
	for i, b := range pending {
		j, err := b.refBindJSON()
		if err != nil {
			return "", nil, err
		}
		param := fmt.Sprintf("refbind_%d_%d", occ, i)
		args = append(args, sql.Named(param, j))
		arms = append(arms, refBindArmSQL(b, lit, scope, ":"+param))
	}
	arms = append(arms, persisted)
	return "(" + strings.Join(arms, " UNION ALL ") + ")", args, nil
}

// refBindArmSQL is ONE pending unit's arm: the rows through json_each,
// wrapped so the reference's own scope predicate (refScopeSQL and the
// live tags, spelled over the alias v) runs over them exactly as it runs
// over stored rows — a steam downstream's reference filters the bound
// per-match rows by subject_key the same way. The guard closes the arm;
// the order columns ride through the same LEFT JOIN matches the
// persisted arm uses.
func refBindArmSQL(b RefBind, lit, scope, param string) string {
	inner := "SELECT json_extract(j.value, '$.s') AS subject_key, json_extract(j.value, '$.d') AS dim," +
		" CAST(json_extract(j.value, '$.v') AS REAL) AS value," +
		" " + refMatchIDExpr(b.Scope.MatchID) + " AS match_id," +
		" " + refTagLit(b.Scope.SteamID) + " AS scope_steam_id," +
		" " + strconv.Itoa(b.Scope.Round) + " AS scope_round," +
		" " + refTagLit(b.Scope.Window) + " AS scope_window," +
		" " + refTagLit(b.Scope.Map) + " AS scope_map," +
		" " + refTagLit(b.Scope.Side) + " AS scope_side," +
		" " + refTagLit(b.Scope.Baseline) + " AS scope_baseline" +
		" FROM json_each(" + param + ") j"
	return "SELECT v.subject_key AS subject_key, v.dim AS dim, v.value AS value," +
		" v.match_id AS match_id," +
		" CASE WHEN v.match_id > 0 THEN mt.patch_version END AS patch_version," +
		" CASE WHEN v.match_id > 0 THEN mt.extracted_at END AS extracted_at" +
		" FROM (" + inner + ") v" +
		" JOIN metrics m ON m.id = " + strconv.FormatInt(b.MetricID, 10) +
		" LEFT JOIN matches mt ON mt.id = v.match_id" +
		" WHERE m.name = " + lit + " AND " + scope +
		" AND " + refBindGuardSQL(b)
}

// refBindGuardSQL is the bound arm's execution-time guard: true exactly
// while the bound unit has not moved since the entry's stamp and the
// rows carry the metric's live version — the axes OverlayFresh and
// unitMoved ask, minus the derivation stamps (RefBindFresh's doc says
// why they live only on the Go side: rowStampsCurrentSQL per bound unit
// multiplies the statement past SQLite's subquery-nesting limit).
// The bound arm serves its rows only while the guard holds; when it
// fails, the unit falls back to the persisted arm — which is precisely
// the fence path's answer after the op resolved without writing (the
// moved check that stopped the apply left the same axes broken here).
// It is the same predicate in both arms, so exactly one arm serves the
// unit at the statement's snapshot.
//
//   - the run record the stamp saw (null-safe IS: no record matches the
//     stamp's -1, and any other record version means a write landed);
//   - the mark axis (COALESCE'd to the 0 an absent row reads as);
//   - the ready-match pool, when the stamp took one (the axis the run
//     record cannot show);
//   - metricValueFreshCond's version conjunct (m.version is in scope in
//     either arm; a publish bumps it, so the version axis also covers a
//     derivation-stamp move for the whole execution window).
func refBindGuardSQL(b RefBind) string {
	parts := []string{
		// COALESCE to the -1 stampUnitTx reads for a unit with no run
		// record: NULL IS -1 is false, and the stamp's -1 must match the
		// absent record exactly as unitMoved matches it.
		"COALESCE((" + refRunRecordSQL(b) + "), -1) IS " + strconv.Itoa(b.Stamp.RunVersion),
		"COALESCE((SELECT seq FROM metric_mark_seq WHERE metric_id = " + strconv.FormatInt(b.MetricID, 10) + "), 0) IS " +
			strconv.Itoa(b.Stamp.MarkSeq),
		strconv.Itoa(b.Version) + " >= m.version",
	}
	if b.Stamp.Pooled {
		parts = append(parts, refPoolGuardSQL(b))
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// refRunRecordSQL is unitRunRecordSQL's statement with the unit's scope
// spelled as literals — the guard has no positional arguments to spend,
// and the scope tags are scrubbed exactly as the stored columns are.
func refRunRecordSQL(b RefBind) string {
	return `SELECT r.metric_version FROM metric_runs r WHERE r.metric_id = ` + strconv.FormatInt(b.MetricID, 10) +
		` AND r.match_id = ` + strconv.FormatInt(b.Scope.MatchID, 10) +
		` AND r.scope_steam_id = ` + refTagLit(b.Scope.SteamID) +
		` AND r.scope_round = ` + strconv.Itoa(b.Scope.Round) +
		` AND r.scope_window = ` + refTagLit(b.Scope.Window) +
		` AND r.scope_map = ` + refTagLit(b.Scope.Map) +
		` AND r.scope_side = ` + refTagLit(b.Scope.Side) +
		` AND r.scope_baseline = ` + refTagLit(b.Scope.Baseline)
}

// refPoolGuardSQL is the stamp's pool axis (unitPool's membership read,
// spelled with literals): the ready matches the unit pools over must
// still be exactly the set the stamp observed. A pool change with no
// other mark is the case the axis exists for — it leaves the run record
// and the mark counter untouched.
func refPoolGuardSQL(b RefBind) string {
	var member string
	switch {
	case b.Scope.SteamID != "":
		member = `SELECT DISTINCT p.match_id FROM players p JOIN matches m ON m.id = p.match_id` +
			` WHERE p.steam_id = ` + refTagLit(b.Scope.SteamID) + ` AND p.is_bot = 0 AND m.status = 'ready'`
	case b.Scope.Map != "":
		member = `SELECT id FROM matches WHERE status = 'ready' AND map = ` + refTagLit(b.Scope.Map)
	default:
		return "1" // a stamp pools only a player's or a map's matches
	}
	want := make([]string, len(b.Stamp.Pool))
	for i, id := range b.Stamp.Pool {
		want[i] = strconv.FormatInt(id, 10)
	}
	if len(want) == 0 {
		return `(SELECT COUNT(*) FROM (` + member + `)) = 0`
	}
	return `(SELECT COUNT(*) FROM (` + member + `) WHERE match_id NOT IN (` + strings.Join(want, ",") + `)) = 0` +
		` AND (SELECT COUNT(*) FROM (` + member + `)) = ` + strconv.Itoa(len(want))
}

// refUnitIdentitySQL is a bound unit's full row identity — the same
// columns freshValueSQL's skip exclusion matches on — as literals, for
// the persisted arm's NOT (unit AND guard).
func refUnitIdentitySQL(b RefBind) string {
	return `v.metric_id = ` + strconv.FormatInt(b.MetricID, 10) +
		` AND v.match_id = ` + strconv.FormatInt(b.Scope.MatchID, 10) +
		` AND v.scope_steam_id = ` + refTagLit(b.Scope.SteamID) +
		` AND v.scope_round = ` + strconv.Itoa(b.Scope.Round) +
		` AND v.scope_window = ` + refTagLit(b.Scope.Window) +
		` AND v.scope_map = ` + refTagLit(b.Scope.Map) +
		` AND v.scope_side = ` + refTagLit(b.Scope.Side) +
		` AND v.scope_baseline = ` + refTagLit(b.Scope.Baseline)
}

// refMatchIDExpr is the reference's match_id column for a bound unit:
// the match id on a match-bound unit, NULL on a subject-total row —
// the persisted arm's CASE WHEN v.match_id > 0 shape.
func refMatchIDExpr(matchID int64) string {
	if matchID > 0 {
		return strconv.FormatInt(matchID, 10)
	}
	return "NULL"
}

// refTagLit is one scrubbed scope tag as a SQL string literal.
func refTagLit(s string) string {
	return "'" + strings.ReplaceAll(scrub(s), "'", "''") + "'"
}
