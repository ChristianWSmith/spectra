package store

// The canonical reads' overlay merge (plan 5.7): a read collects the
// overlay entries its SELECT covers, excludes those units' stored rows
// from the database query (freshValueSQL's skip), appends the entries'
// rows through the SAME MetricValue mapping scanMetricValues uses, and
// sorts the result with metricOrderLess — the Go spelling of the
// canonical ORDER BY (metricOrder: origin rank, then name, then
// subject_key) pinned to the SQL by TestMetricOrderGoMatchesSQL.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// unitRowRef names one unit's rows by identity: the metric and its FULL
// scope tags — exactly the columns a stored row carries, which is what
// freshValueSQL's exclusion matches on.
type unitRowRef struct {
	metricID int64
	scope    RawScope
}

// overlayMatch is one canonical read's coverage rule: which overlay
// entries its SELECT covers (the mirror of freshValueSQL's WHERE for the
// grain) and which of an entry's rows it would have served (the SELECT's
// row predicate).
type overlayMatch struct {
	covers func(sc RawScope) bool
	rowOK  func(r RawMetricRow) bool
}

// overlayUnit is one validated overlay unit of a merge: its identity (for
// freshValueSQL's exclusion) and the rows the read serves from it.
type overlayUnit struct {
	ref  unitRowRef
	rows []models.MetricValue
}

// overlayRefs is the merge's exclusion list for freshValueSQL.
func overlayRefs(us []overlayUnit) []unitRowRef {
	refs := make([]unitRowRef, 0, len(us))
	for _, u := range us {
		refs = append(refs, u.ref)
	}
	return refs
}

// overlayRows is the merge's appended rows, in unit order.
func overlayRows(us []overlayUnit) []models.MetricValue {
	var out []models.MetricValue
	for _, u := range us {
		out = append(out, u.rows...)
	}
	return out
}

// liveTagsEmpty reports whether a unit carries none of the live-scope
// tags — every non-live read spells `scope_window/map/side/baseline = ”`
// for the binds it does not take, so a unit with a live tag is not one of
// its units.
func liveTagsEmpty(sc RawScope) bool {
	return sc.Window == "" && sc.Map == "" && sc.Side == "" && sc.Baseline == ""
}

// allRows is the row predicate of every read whose SELECT puts no
// condition on a row beyond freshness (the match, round, player-bucket
// and map grains).
func allRows(RawMetricRow) bool { return true }

// collectOverlay returns the overlay entries a canonical read covers and
// still trusts, as the exclusion refs for freshValueSQL and the rows to
// append (plan 5.7 steps 1, 3 and 4). Every candidate goes through
// OverlayFresh — the same single-snapshot predicate the gate's hit takes
// — so an entry a mark, a version bump or a stamp move has invalidated is
// dropped (compare-and-delete) instead of served, and its metric's stored
// rows (marked behind by that same change) read as the honest pending
// state. The touched set OverlayFresh needs comes from the metrics rows
// themselves, read behind the same metric read fence.
func (s *Store) collectOverlay(ctx context.Context, metricIDs []int64, m overlayMatch) ([]overlayUnit, error) {
	if s.overlay == nil {
		return nil, nil
	}
	candidates := s.overlay.matching(func(e overlayEntry) bool {
		if len(metricIDs) > 0 && !slices.Contains(metricIDs, e.metricID) {
			return false
		}
		return m.covers(e.scope)
	})
	if len(candidates) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(candidates))
	seen := map[int64]bool{}
	for _, e := range candidates {
		if !seen[e.metricID] {
			seen[e.metricID] = true
			ids = append(ids, e.metricID)
		}
	}
	touched, err := s.metricTouchedSets(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []overlayUnit
	for _, e := range candidates {
		fresh, err := s.OverlayFresh(e, touched[e.metricID])
		if err != nil {
			return nil, err
		}
		if !fresh {
			continue
		}
		u := overlayUnit{ref: unitRowRef{metricID: e.metricID, scope: e.scope}}
		for _, r := range e.rows {
			if !m.rowOK(r) {
				continue
			}
			u.rows = append(u.rows, models.MetricValue{
				MetricID:   e.metricID,
				SubjectKey: r.SubjectKey,
				Dim:        r.Dim,
				Value:      r.Value,
				ValueKey:   r.ValueKey,
				RowJSON:    r.RowJSON,
			})
		}
		out = append(out, u)
	}
	return out, nil
}

// metricTouchedSets reads the stored touched set of the named metrics —
// the input OverlayFresh's stamp axis needs — behind the metric read
// fence (the read's own metrics, so their pending touched-set writes are
// not skipped: a touched set decides which derivations gate freshness).
func (s *Store) metricTouchedSets(ctx context.Context, ids []int64) (map[int64][]string, error) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	q := `SELECT id, touched FROM metrics WHERE id IN (` + strings.Join(ph, ",") + `)`
	rows, err := s.queryMetric(ctx, ids, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var touched string
		if err := rows.Scan(&id, &touched); err != nil {
			return nil, fmt.Errorf("couldn't load the metrics: %w", err)
		}
		out[id] = parseTouched(touched)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	return out, nil
}

// metricOrderKey is a metric's position in the canonical list order: the
// origin rank (builtin → user → plugin, metricOriginRank) and the name.
type metricOrderKey struct {
	rank int
	name string
}

// metricOrderIndex loads the canonical order key of the named metrics —
// one small read, run only when an overlay merge actually added rows.
func (s *Store) metricOrderIndex(ctx context.Context, ids []int64) (map[int64]metricOrderKey, error) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	q := `SELECT id, origin, name FROM metrics WHERE id IN (` + strings.Join(ph, ",") + `)`
	rows, err := s.queryMetric(ctx, ids, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	defer rows.Close()
	out := map[int64]metricOrderKey{}
	for rows.Next() {
		var id int64
		var k metricOrderKey
		var origin string
		if err := rows.Scan(&id, &origin, &k.name); err != nil {
			return nil, fmt.Errorf("couldn't load the metrics: %w", err)
		}
		switch origin {
		case "builtin":
			k.rank = 0
		case "user":
			k.rank = 1
		default:
			k.rank = 2
		}
		out[id] = k
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	return out, nil
}

// metricOrderLess is the Go spelling of the canonical ORDER BY that the
// fresh-value SELECTs end with (metricOrder + subject_key, plus dim on
// the round grain): origin rank, then name, then subject_key, then — when
// withDim — dim. A metric missing from the index sorts last (it cannot
// happen: the rows come from the metrics table). It returns -1, 0 or 1,
// for slices.SortStableFunc — stable, so rows the SQL already ordered
// keep their relative order on a tie.
func metricOrderLess(idx map[int64]metricOrderKey, withDim bool) func(a, b models.MetricValue) int {
	key := func(v models.MetricValue) metricOrderKey {
		k, ok := idx[v.MetricID]
		if !ok {
			return metricOrderKey{rank: 3, name: ""}
		}
		return k
	}
	return func(a, b models.MetricValue) int {
		ka, kb := key(a), key(b)
		if ka.rank != kb.rank {
			return cmp.Compare(ka.rank, kb.rank)
		}
		if c := strings.Compare(ka.name, kb.name); c != 0 {
			return c
		}
		if c := strings.Compare(a.SubjectKey, b.SubjectKey); c != 0 {
			return c
		}
		if withDim {
			return strings.Compare(a.Dim, b.Dim)
		}
		return 0
	}
}

// sortMerged re-orders a read that gained overlay rows into canonical
// order: the index is loaded only when there is something to sort, and
// the sort is stable so the SQL's own order survives every tie.
func (s *Store) sortMerged(ctx context.Context, vals []models.MetricValue, withDim bool) error {
	ids := make([]int64, 0, len(vals))
	seen := map[int64]bool{}
	for _, v := range vals {
		if !seen[v.MetricID] {
			seen[v.MetricID] = true
			ids = append(ids, v.MetricID)
		}
	}
	idx, err := s.metricOrderIndex(ctx, ids)
	if err != nil {
		return err
	}
	slices.SortStableFunc(vals, metricOrderLess(idx, withDim))
	return nil
}
