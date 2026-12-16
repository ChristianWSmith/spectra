package store

// The metric values overlay (write-back plan 5.1, 5.3, 5.4, 5.5 and
// 5.10): the metric-values tenant keeps its just-computed rows in memory
// while the store op that persists them waits in the writer's queue, so a
// read that computed a value is served from memory instead of waiting for
// the commit (§5.1 item 5: the flight ends when the entry exists, so
// spectra:metric-done fires before the commit).
//
// Ownership is the §4.8 rule: an entry carries the seq of the op that
// will persist it, and every removal — the op's apply, the op's drop, and
// a stale OverlayFresh hit — is a COMPARE-AND-DELETE under the overlay
// mutex, so an older op that finishes, fails or is superseded never
// removes a newer entry. Enqueue happens before the put, both under the
// overlay mutex, so no reader ever sees an entry without an op behind it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// metricValuesTenant is the writeback tenant every metric-values op is
// enqueued under (its Key is the unit key, unitKeyString).
const metricValuesTenant = "metric-values"

// overlayEntry is one unit's computed rows for the flush window: the seq
// of the op that will persist them, the rows themselves, the metric
// version and UnitStamp they were computed under, and the unit's identity
// (metric id + full scope) so a reader can match them without a lookup.
type overlayEntry struct {
	seq      uint64
	metricID int64
	scope    RawScope
	version  int
	stamp    UnitStamp
	rows     []RawMetricRow
}

// storeFailure records a dropped metric-values op: the apply error, and
// the mark seq the failed compute observed (plan 4.4/5.10). The next read
// of that unit settles FAILED with this error instead of silently
// recomputing and failing again; the record clears when a store of the
// unit succeeds or when the unit's mark seq moves (a real change deserves
// a fresh attempt).
type storeFailure struct {
	err     error
	markSeq int
}

// metricOverlay is the metric-values tenant's in-memory state: the
// pending entries by unit key and the dropped-store failures by unit key.
// Every method is safe for concurrent use; the writer's callbacks
// (onApplied/onDrop) run off the writer's lock.
type metricOverlay struct {
	mu       sync.RWMutex
	entries  map[string]overlayEntry
	failures map[string]storeFailure
}

func newMetricOverlay() *metricOverlay {
	return &metricOverlay{
		entries:  map[string]overlayEntry{},
		failures: map[string]storeFailure{},
	}
}

// putLocked installs an entry for its key (overwriting a superseded older
// one — the newer op's seq is what compare-and-delete checks from now on)
// under the caller's overlay lock. StoreRawMetricValuesBack holds the
// mutex across its enqueue AND the put (plan 5.3), so the pair is atomic
// for every reader and an op that applies in that window finds the entry;
// the mutex is not reentrant, hence the locked half. Tests that seed an
// entry directly take the lock the same way.
func (o *metricOverlay) putLocked(key string, e overlayEntry) {
	o.entries[key] = e
}

// get returns the entry for a unit key.
func (o *metricOverlay) get(key string) (overlayEntry, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	e, ok := o.entries[key]
	return e, ok
}

// matching returns a copy of the entries a predicate selects, taken under
// the read lock; the caller validates each one outside it (plan 5.7).
func (o *metricOverlay) matching(pred func(overlayEntry) bool) []overlayEntry {
	o.mu.RLock()
	defer o.mu.RUnlock()
	var out []overlayEntry
	for _, e := range o.entries {
		if pred(e) {
			out = append(out, e)
		}
	}
	return out
}

// drop removes the entry for key ONLY when its seq still equals seq
// (§4.8 compare-and-delete): an older op resolving never removes a newer
// entry. It reports whether it removed one.
func (o *metricOverlay) drop(key string, seq uint64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	e, ok := o.entries[key]
	if !ok || e.seq != seq {
		return false
	}
	delete(o.entries, key)
	return true
}

// applied is OnApplied's half: the op's rows are committed, so the entry
// goes away (the DB serves those rows now) and any recorded failure for
// the unit clears — a successful store is the failure's end.
func (o *metricOverlay) applied(key string, seq uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.entries[key]; ok && e.seq == seq {
		delete(o.entries, key)
	}
	delete(o.failures, key)
}

// dropped is OnDrop's half: the entry goes away only if it is still this
// op's (a newer op's entry stays), and a real apply error is recorded so
// the unit's next read surfaces it (plan 5.10). A nil error is a discard
// at Close, not a store failure, so it records nothing.
func (o *metricOverlay) dropped(key string, seq uint64, err error, markSeq int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.entries[key]; ok && e.seq == seq {
		delete(o.entries, key)
	}
	if err != nil {
		o.failures[key] = storeFailure{err: err, markSeq: markSeq}
	}
}

// failure returns the recorded store failure for a unit key.
func (o *metricOverlay) failure(key string) (storeFailure, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	f, ok := o.failures[key]
	return f, ok
}

// clearFailure removes the failure only if it is still the one markSeq
// recorded it (a newer failure for the unit wins).
func (o *metricOverlay) clearFailure(key string, markSeq int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if f, ok := o.failures[key]; ok && f.markSeq == markSeq {
		delete(o.failures, key)
	}
}

// onApplied is the writer's Options.OnApplied hook for this tenant: the
// op's key is derived from its payload, and the entry removal is the
// compare-and-delete above.
func (o *metricOverlay) onApplied(op writeback.Op, seq uint64, _ error) {
	p, ok := op.Payload.(*replaceRawValuesPayload)
	if op.Tenant != metricValuesTenant || !ok {
		return
	}
	o.applied(unitKeyString(p.MetricID, p.Scope), seq)
}

// onDrop is the writer's Options.OnDrop hook for this tenant.
func (o *metricOverlay) onDrop(op writeback.Op, seq uint64, err error) {
	p, ok := op.Payload.(*replaceRawValuesPayload)
	if op.Tenant != metricValuesTenant || !ok {
		return
	}
	// The failed compute's observed mark seq: -1 when the op carried no
	// stamp, which never matches a real mark seq and so clears at once.
	markSeq := -1
	if p.Stamp != nil {
		markSeq = p.Stamp.MarkSeq
	}
	o.dropped(unitKeyString(p.MetricID, p.Scope), seq, err, markSeq)
}

// ---- the reads (plan 5.3, 5.6) -------------------------------------------

// OverlayGet returns the pending overlay entry for one unit, if any. It
// is the gate's memory hit (read_gate computeUnit): the entry exists only
// while an op behind it is unresolved, so a hit means the rows were
// computed and not yet served from the DB.
func (s *Store) OverlayGet(metricID int64, scope RawScope) (overlayEntry, bool) {
	if s.overlay == nil {
		return overlayEntry{}, false
	}
	return s.overlay.get(unitKeyString(metricID, scope))
}

// OverlayFresh reports whether one overlay entry still answers its unit:
// the SAME three axes UnitFresh asks about a stored row (plan 5.4), all
// decided inside ONE read transaction opened after the metric read fence,
// so the answer is against a single committed snapshot (§5.1 item 2):
//
//   - the unit's stamp has not moved since the compute (unitMoved: run
//     record, mark seq, ready-match pool),
//   - the entry's metric version is still the metric's live version, and
//   - for a match-bound unit, the match's derivation stamps are current
//     for the derivations the metric touches (stampsCurrentSQL — the
//     clause UnitFresh uses).
//
// A stale hit drops the entry with the compare-and-delete rule (its own
// seq), so the unit reads as behind and its next read recomputes; a newer
// entry put meanwhile survives.
func (s *Store) OverlayFresh(e overlayEntry, touched []string) (bool, error) {
	ctx := context.Background()
	// The fence first (plan 5.4): every mark acknowledged before it is
	// committed before the snapshot decides, and it waits for the reads'
	// own tables — the statement set is built from the very queries below
	// through sqlTables, so it cannot drift from them.
	tables := make([]string, 0, 16)
	for _, qs := range []string{
		unitRunRecordSQL, markSeqSQL, metricVersionSQL,
		readyMatchForPlayerSQL, readyMatchForMapSQL,
		// The stamp clause's tables, for both stamp shapes: the plain
		// derivations and EncounterBuild's geometry join. sqlTables takes
		// a STATEMENT, not a bare boolean expression, so each clause is
		// wrapped in one — unwrapped it fails closed to every table (safe,
		// but coarser than the clause's own four) and records itself in
		// unresolvedQueries, which the store's query-resolve sweep then
		// reports as an unresolvable statement.
		"SELECT 1 WHERE " + stampsCurrentSQL("0", []string{"TeamSides"}),
		"SELECT 1 WHERE " + stampsCurrentSQL("0", []string{EncounterBuildDerivation}),
	} {
		tables = append(tables, sqlTables(qs)...)
	}
	if err := s.fenceMetricRead(ctx, []int64{e.metricID}, tables); err != nil {
		return false, err
	}
	tx, err := s.beginReadOnly(ctx)
	if err != nil {
		return false, fmt.Errorf("couldn't read the metric's unit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	fresh, err := overlayFreshQ(tx, e, touched)
	if err != nil {
		return false, err
	}
	if !fresh {
		// Stale hit: this entry no longer answers its unit (plan 5.3).
		s.overlay.drop(unitKeyString(e.metricID, e.scope), e.seq)
	}
	return fresh, nil
}

// overlayFreshQ is OverlayFresh's predicate on an open read transaction —
// the single-snapshot half. It mirrors unitFreshQ's three axes against
// the entry instead of a stored row.
func overlayFreshQ(tx *sql.Tx, e overlayEntry, touched []string) (bool, error) {
	moved, err := unitMoved(tx, e.metricID, e.scope, e.stamp)
	if err != nil || moved {
		return false, err
	}
	var live int
	if err := tx.QueryRow(metricVersionSQL, e.metricID).Scan(&live); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil // the metric is gone
		}
		return false, fmt.Errorf("couldn't read the metric's version: %w", err)
	}
	if e.version < live {
		return false, nil
	}
	if e.scope.MatchID > 0 {
		derivs := derivationsTouching(touchedColumn(touched))
		if len(derivs) > 0 {
			var ok bool
			q := `SELECT ` + stampsCurrentSQL(strconv.FormatInt(e.scope.MatchID, 10), derivs)
			if err := tx.QueryRow(q).Scan(&ok); err != nil {
				return false, fmt.Errorf("couldn't read the analysis stamps: %w", err)
			}
			if !ok {
				return false, nil
			}
		}
	}
	return true, nil
}

// unitFreshQ is THE per-unit freshness predicate on an open read
// transaction (UnitFresh's body): the run record carries the metric's
// current version and — for a match-bound unit — current derivation
// stamps. UnitFresh runs it inside one read transaction behind the
// metric read fence, so both predicates of plan 5.4 decide against one
// snapshot; overlayFreshQ mirrors its axes for an overlay entry.
func unitFreshQ(q rowQuerier, metricID int64, version int, touched []string, scope RawScope) (bool, error) {
	derivs := derivationsTouching(touchedColumn(touched))
	qs, args := unitFreshQuery(metricID, version, derivs, scope)
	var n int
	if err := q.QueryRow(qs, args...).Scan(&n); err != nil {
		return false, fmt.Errorf("couldn't read the metric's unit: %w", err)
	}
	return n > 0, nil
}

// ---- the metric read fence (plan 5.5) ------------------------------------

// fenceMetricRead is THE metric read fence (plan 5.5, §5.1 item 4): wait
// for every pending op whose Writes touch tables, EXCEPT a
// metric-values op whose metric is outside the read's upstream closure —
// such an op cannot mark any unit this read decides on, and skipping it
// is what lets a just-computed unit be served from the overlay instead of
// waiting for its own commit. Every other op touching those tables (an
// import's marks, a rules save, a plugin op, a metric save) is waited
// for. metricIDs are the metrics the read decides freshness for; an empty
// list means every metric, so nothing is skipped (the plain fence).
//
// tables is the read's own table set from sqlTables of the very
// statements it runs, so the list cannot drift from the queries.
func (s *Store) fenceMetricRead(ctx context.Context, metricIDs []int64, tables []string) error {
	skip, err := s.metricValueSkip(ctx, metricIDs)
	if err != nil {
		return err
	}
	return s.fence(ctx, skip, tables...)
}

// metricValueSkip builds the fence's exclusion predicate: a
// metric-values op is skipped exactly when its metric is outside the
// upstream closure of metricIDs (transitive metric() dependencies,
// ListMetricEdges' graph — an op of x marks x's dependents behind, so a
// read deciding for y must wait for every x upstream of y). An empty
// metricIDs list decides for every metric and skips nothing.
func (s *Store) metricValueSkip(ctx context.Context, metricIDs []int64) (func(writeback.Op) bool, error) {
	if len(metricIDs) == 0 {
		return nil, nil
	}
	closure, err := s.upstreamClosure(ctx, metricIDs)
	if err != nil {
		return nil, err
	}
	return func(op writeback.Op) bool {
		if op.Tenant != metricValuesTenant {
			return false // never skip another tenant's mark
		}
		p, ok := op.Payload.(*replaceRawValuesPayload)
		if !ok {
			return false // an unrecognizable metric-values op is waited for
		}
		return !closure[p.MetricID]
	}, nil
}

// upstreamClosure is the transitive metric() dependency closure of the
// given metrics: every metric reachable from them by following at least
// one metric_deps edge (the reads' own metrics are included only when
// another read metric references them, so a unit at the top of a chain
// still gets the overlay's early return — plan §5.1 item 8). The edges
// read fences only on its own tables and skips every metric-values op:
// a metric-values op never changes metric_deps or a metric's id/name,
// and waiting for the ops the outer fence is about to skip would defeat
// the exclusion.
func (s *Store) upstreamClosure(ctx context.Context, metricIDs []int64) (map[int64]bool, error) {
	rows, err := s.querySkip(ctx, skipMetricValuesOps,
		`SELECT d.metric_id, m.id FROM metric_deps d JOIN metrics m ON m.name = d.dep_name`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
	}
	defer rows.Close()
	deps := map[int64][]int64{}
	for rows.Next() {
		var from, to int64
		if err := rows.Scan(&from, &to); err != nil {
			return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
		}
		deps[from] = append(deps[from], to)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
	}
	closure := map[int64]bool{}
	queue := slices.Clone(metricIDs)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, dep := range deps[id] {
			if !closure[dep] {
				closure[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return closure, nil
}

// skipMetricValuesOps excludes every metric-values op from a fence —
// only for reads that cannot be affected by one (the dependency-edge
// read above).
func skipMetricValuesOps(op writeback.Op) bool { return op.Tenant == metricValuesTenant }

// FenceMetricUnits waits for the pending metric-values ops of ONE
// metric's given units (plan 5.6): the exact upstream unit ops a
// dependent's metric('…') SQL reads through MetricRefSQL, so its
// statement never runs against rows whose store is still queued. It
// returns ErrDropped when one of those ops was dropped — the §4.4
// chaining rule, which turns into "the dependent fails with the
// upstream named" in the read gate, exactly like an upstream compute
// failure.
func (s *Store) FenceMetricUnits(ctx context.Context, metricID int64, scopes []RawScope) error {
	if s.w == nil {
		return nil
	}
	keys := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		keys = append(keys, unitKeyString(metricID, sc))
	}
	if len(keys) == 0 {
		return nil
	}
	return s.w.FenceOps(ctx, metricValuesTenant, keys)
}

// ---- store-failure surfacing (plan 5.10) ---------------------------------

// MetricStoreFailure returns the recorded store failure for one unit —
// the error the read gate settles the unit FAILED with — when it still
// stands: its mark seq equals the metric's current mark seq, so no mark
// has moved since the failed compute (a mark move means a real change
// deserves a fresh attempt, and clears the record). A failure whose mark
// seq moved clears here and reports nothing; a store that succeeded
// cleared it at apply time (metricOverlay.applied).
func (s *Store) MetricStoreFailure(metricID int64, scope RawScope) error {
	if s.overlay == nil {
		return nil
	}
	key := unitKeyString(metricID, scope)
	f, ok := s.overlay.failure(key)
	if !ok {
		return nil
	}
	seq, err := s.markSeqFor(context.Background(), metricID)
	if err != nil {
		return err
	}
	if seq != f.markSeq {
		s.overlay.clearFailure(key, f.markSeq)
		return nil
	}
	return f.err
}

// markSeqFor reads a metric's mark axis behind the metric read fence.
func (s *Store) markSeqFor(ctx context.Context, metricID int64) (int, error) {
	var seq int
	if err := s.queryRowMetric(ctx, []int64{metricID}, markSeqSQL, metricID).Scan(&seq); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("couldn't read the metric's mark axis: %w", err)
	}
	return seq, nil
}
