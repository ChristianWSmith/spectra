package store

// The metric overlay's pins (write-back plan 5.3, 5.4, 5.7 and 5.10):
// the compare-and-delete ownership rule, OverlayFresh agreeing with
// UnitFresh on every known freshness scenario, the Go canonical order
// matching the SQL's, and a dropped store's failure surfacing on the
// unit's next read.

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// putEntry seeds an overlay entry the way StoreRawMetricValuesBack
// publishes one: under the overlay mutex (the store holds it across its
// enqueue and put, so the pair is atomic for readers).
func putEntry(o *metricOverlay, key string, e overlayEntry) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.putLocked(key, e)
}

// liveVersion re-reads a fixture metric's version into m: a status flip
// (the Whole branch of invalidateDependent) and a fingerprint publish
// (bumpRuleAffectedMetrics) both move metrics.version, so a copy captured
// at save goes stale — and the freshness predicates read the LIVE version.
func liveVersion(t *testing.T, s *Store, m *models.MetricRow) {
	t.Helper()
	var v int
	if err := s.queryRow(metricVersionSQL, m.ID).Scan(&v); err != nil {
		t.Fatalf("metric version: %v", err)
	}
	m.Version = v
}

// TestOverlayOwnershipCompareAndDelete pins plan 5.3 / §4.8: an overlay
// entry carries the seq of the op that will persist it, and every removal
// — the op's apply, the op's drop, and a stale hit's delete — is a
// compare-and-delete, so an older op resolving never removes a newer
// entry.
func TestOverlayOwnershipCompareAndDelete(t *testing.T) {
	o := newMetricOverlay()
	key := unitKeyString(7, RawScope{MatchID: 3})
	older := overlayEntry{seq: 4, metricID: 7, scope: RawScope{MatchID: 3}}
	newer := overlayEntry{
		seq: 9, metricID: 7, scope: RawScope{MatchID: 3},
		rows: []RawMetricRow{{SubjectKey: "s"}},
	}
	stillNewer := func(stage string) {
		t.Helper()
		e, ok := o.get(key)
		if !ok {
			t.Fatalf("%s: the newer entry is gone", stage)
		}
		if e.seq != 9 {
			t.Fatalf("%s: entry seq = %d, want the newer op's 9", stage, e.seq)
		}
	}

	// A newer put supersedes the older entry (the newer op is the one
	// that will persist the unit).
	putEntry(o, key, older)
	putEntry(o, key, newer)

	// An older op FINISHING after the newer put leaves the newer entry.
	o.applied(key, 4)
	stillNewer("older apply")

	// An older op FAILING after the newer put leaves the newer entry
	// too — its own failure is still recorded, but it owns no entry.
	o.dropped(key, 4, errors.New("old store failure"), 0)
	stillNewer("older drop")
	if _, ok := o.failure(key); !ok {
		t.Fatal("the older op's failure was not recorded")
	}

	// A stale hit's delete with the OLD seq leaves the newer entry.
	o.drop(key, 4)
	stillNewer("stale drop, old seq")

	// The newer op's own resolution removes it — apply and drop alike.
	o.applied(key, 9)
	if _, ok := o.get(key); ok {
		t.Fatal("the entry survived its own op's apply")
	}
	putEntry(o, key, newer)
	o.dropped(key, 9, errors.New("newer failure"), 0)
	if _, ok := o.get(key); ok {
		t.Fatal("the entry survived its own op's drop")
	}
}

// TestSupersededStoreOpKeepsNewerEntry runs the ownership rule through
// the real writer (Manual mode): two stores of one unit, the first
// superseded before it starts, so only the second applies — and the
// overlay keeps the second's entry the whole time, then clears it when
// that op commits.
func TestSupersededStoreOpKeepsNewerEntry(t *testing.T) {
	ManualWriteback(t)
	s, _ := openFileStore(t)
	m := seedValueMetric(t, s, "ovl_supersede", "profile")
	scope := RawScope{}
	stamp := UnitStamp{RunVersion: -1}
	first := []RawMetricRow{{SubjectKey: "first", Value: pf(1)}}
	second := []RawMetricRow{{SubjectKey: "second", Value: pf(2)}}

	if err := s.StoreRawMetricValuesBack(m.ID, m.Version, scope, first, stamp); err != nil {
		t.Fatalf("first store: %v", err)
	}
	if err := s.StoreRawMetricValuesBack(m.ID, m.Version, scope, second, stamp); err != nil {
		t.Fatalf("second store: %v", err)
	}
	e, ok := s.OverlayGet(m.ID, scope)
	if !ok {
		t.Fatal("no overlay entry after the stores")
	}
	if len(e.rows) != 1 || e.rows[0].SubjectKey != "second" {
		t.Fatalf("the overlay holds the superseded store's rows, not the newer one's: %+v", e.rows)
	}
	// The fence applies the queue: the first op resolves superseded (it
	// never applies, never drops), the second applies and clears its own
	// entry.
	if err := s.Fence(context.Background(), "metric_values"); err != nil {
		t.Fatalf("fence: %v", err)
	}
	if _, ok := s.OverlayGet(m.ID, scope); ok {
		t.Fatal("the entry survived its op's apply")
	}
	if n := storedCount(t, s, m.ID); n != 1 {
		t.Fatalf("stored rows = %d, want the newer store's 1", n)
	}
}

// TestOverlayFreshMatchesUnitFresh pins plan 5.4: OverlayFresh and
// UnitFresh are one predicate in two places — the entry's rows and a
// stored row must answer every freshness scenario the same way. Each
// scenario moves one axis of the freshness test (a mark, the metric's
// version, a derivation stamp, the ready-match pool) and both
// predicates must move with it.
func TestOverlayFreshMatchesUnitFresh(t *testing.T) {
	s, _ := openFileStore(t)
	// A match-scoped metric over events: every mark path below reaches it
	// (markMatchWritesBehind's table set holds events), and its touched
	// set maps to stamped derivations, so the stamp axis is live too.
	m := seedValueMetric(t, s, "ovl_matrix", "")
	// An analysis-produced table in the touched set: it puts the
	// derivation-stamp axis of the freshness test in play (a fact-only
	// touched set has no stamp gate), and the table is one of the match's
	// data tables, so the status write below marks the metric too.
	if err := s.SetMetricTouched(m.ID, []string{"round_classifications"}); err != nil {
		t.Fatalf("SetMetricTouched: %v", err)
	}
	matchID := seedReadyMatch(t, s, "sha-ovl-matrix")
	scope := RawScope{MatchID: matchID}
	touched := []string{"round_classifications"}
	key := unitKeyString(m.ID, scope)
	rows := []RawMetricRow{{SubjectKey: "", Value: pf(7)}}
	var entry overlayEntry

	// restamp leaves the unit in the state a just-committed store is in:
	// the rows are stored first, then the stamp observes them — so the
	// entry's stamp describes what the DB holds, exactly as an entry
	// whose op has applied but not yet been removed would.
	restamp := func(stage string) {
		t.Helper()
		liveVersion(t, s, &m)
		if err := s.ReplaceRawMetricValues(m.ID, m.Version, scope, rows); err != nil {
			t.Fatalf("%s: store: %v", stage, err)
		}
		stamp, err := s.StampUnit(m.ID, scope)
		if err != nil {
			t.Fatalf("%s: StampUnit: %v", stage, err)
		}
		entry = overlayEntry{seq: 1, metricID: m.ID, scope: scope, version: m.Version, stamp: stamp, rows: rows}
		putEntry(s.overlay, key, entry)
	}
	assertBoth := func(stage string, want bool) {
		t.Helper()
		// The read sees the metric's LIVE version (ListMetrics), and a
		// mark or a publish may have moved it since the fixture captured it.
		liveVersion(t, s, &m)
		u, err := s.UnitFresh(m.ID, m.Version, touched, scope)
		if err != nil {
			t.Fatalf("%s: UnitFresh: %v", stage, err)
		}
		if u != want {
			t.Errorf("%s: UnitFresh = %v, want %v", stage, u, want)
		}
		f, err := s.OverlayFresh(entry, touched)
		if err != nil {
			t.Fatalf("%s: OverlayFresh: %v", stage, err)
		}
		if f != want {
			t.Errorf("%s: OverlayFresh = %v, want %v", stage, f, want)
		}
	}

	// The stored baseline: both fresh.
	restamp("baseline")
	assertBoth("stored fresh", true)

	// A mark: the match's status write marks the metric's units behind
	// (markMatchWritesBehind), moving the run record and the mark axis.
	if err := s.SetMatchStatus(matchID, models.StatusFailed, "reprocess failed"); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	assertBoth("after a mark", false)
	// The stale hit dropped the entry with its own seq (plan 5.3).
	if _, ok := s.OverlayGet(m.ID, scope); ok {
		t.Fatal("the stale OverlayFresh hit left the entry in place")
	}

	// A whole-metric version bump: the stored rows (and the entry) are at
	// the old version, the metric is at the new one.
	restamp("after the mark")
	m2, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: m.ID, Name: m.Name, Title: m.Name, Origin: "user",
		Expr: m.Expr + " /* v2 */", Touched: m.Touched,
	}, nil, true)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	m.Version = m2.Version
	assertBoth("after a version bump", false)

	// A derivation-stamp move: publishing new fingerprints leaves every
	// stamped match's stamps stale, which is the analysis axis both
	// predicates spell through stampsCurrentSQL.
	restamp("after the version bump")
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := s.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	moved := testFingerprints(cfg, loadouts)
	for name := range moved {
		moved[name] = "moved-" + name
	}
	if err := s.PublishFingerprints(moved); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	assertBoth("after a stamp move", false)
}

// TestOverlayFreshPoolChangeMatchesUnitFresh runs the pool axis: a map
// unit's ready-match pool moves when its match leaves the ready pool.
// The status flip both marks the unit (markMatchMapBehind) and changes
// the pool, and the two predicates must answer together.
func TestOverlayFreshPoolChangeMatchesUnitFresh(t *testing.T) {
	ManualWriteback(t)
	s, _ := openFileStore(t)
	// A map-scoped metric (:map_name): markMatchMapBehind reaches every
	// map-bound metric on a status flip, and its unit pools the map's
	// ready matches, so the flip moves both axes at once.
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "ovl_pool", Title: "ovl_pool", Origin: "user",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE map = :map_name",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	markTouched(t, s, m.ID)
	id, err := s.CreateMatchRow("/d/de_dust2.dem", "sha-ovl-pool", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The row's save ends at the acknowledgement; this direct UPDATE bypasses the
	// writer's queue (in Manual mode nothing applies without a fence), so
	// settle it first — otherwise the map never lands and the pool is empty.
	settlePendingOps(t, s)
	// The fixture match carries its map the way an import writes it.
	if _, err := s.db.Exec(`UPDATE matches SET map = 'de_dust2' WHERE id = ?`, id); err != nil {
		t.Fatalf("set map: %v", err)
	}
	stampAnalyzedDerivations(t, s, id)
	if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	scope := RawScope{Map: "de_dust2"}
	touched := m.Touched
	key := unitKeyString(m.ID, scope)
	rows := []RawMetricRow{{SubjectKey: "", Value: pf(3)}}

	// Store first, then observe: the entry's stamp describes the rows the
	// DB holds, exactly as a committed-but-not-yet-removed entry's would.
	// The status flip below moved metrics.version (a map metric takes the
	// Whole branch), so the fixture's captured copy refreshes first.
	liveVersion(t, s, &m)
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, scope, rows); err != nil {
		t.Fatalf("store: %v", err)
	}
	stamp, err := s.StampUnit(m.ID, scope)
	if err != nil {
		t.Fatalf("StampUnit: %v", err)
	}
	if !stamp.Pooled || len(stamp.Pool) != 1 || stamp.Pool[0] != id {
		t.Fatalf("stamp pool = %v, want [%d]", stamp.Pool, id)
	}
	entry := overlayEntry{seq: 1, metricID: m.ID, scope: scope, version: m.Version, stamp: stamp, rows: rows}
	putEntry(s.overlay, key, entry)

	if fresh, err := s.UnitFresh(m.ID, m.Version, touched, scope); err != nil || !fresh {
		t.Fatalf("baseline: UnitFresh = %v, %v; want true", fresh, err)
	}
	if fresh, err := s.OverlayFresh(entry, touched); err != nil || !fresh {
		t.Fatalf("baseline: OverlayFresh = %v, %v; want true", fresh, err)
	}

	// The match leaves the ready pool: the pool moves (the stamp's own
	// axis) and the map unit is marked behind in the same write — and the
	// flip moves metrics.version again, so the read's version refreshes.
	if err := s.SetMatchStatus(id, models.StatusFailed, "gone"); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	liveVersion(t, s, &m)
	u, err := s.UnitFresh(m.ID, m.Version, touched, scope)
	if err != nil {
		t.Fatalf("UnitFresh: %v", err)
	}
	f, err := s.OverlayFresh(entry, touched)
	if err != nil {
		t.Fatalf("OverlayFresh: %v", err)
	}
	if u != f {
		t.Fatalf("pool change: UnitFresh = %v, OverlayFresh = %v; they must agree", u, f)
	}
	if u {
		t.Fatal("pool change: both predicates still read fresh")
	}
}

// TestMetricOrderGoMatchesSQL pins plan 5.7's sort: metricOrderLess must
// order a merged read exactly as the fresh-value SELECT's ORDER BY does
// (origin rank, name, subject_key — and dim on the round grain). The Go
// sort runs over the same rows in reverse and must rebuild the SQL's
// sequence.
func TestMetricOrderGoMatchesSQL(t *testing.T) {
	s, _ := openFileStore(t)
	seed := func(name string) int64 {
		t.Helper()
		m, err := s.SaveMetricWithDeps(models.MetricRow{
			Name: name, Title: name, Origin: "user",
			Expr: rawCountSQL("events", "profile"),
		}, nil, false)
		if err != nil {
			t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
		}
		markTouched(t, s, m.ID)
		return m.ID
	}
	builtinID := seed("ovl_order_a_builtin")
	userID := seed("ovl_order_b_user")
	pluginID := seed("ovl_order_c_plugin")
	// The origin ranks come from the origin column itself, exactly as
	// metricOriginRank reads them.
	if _, err := s.db.Exec(`UPDATE metrics SET origin = 'builtin' WHERE id = ?`, builtinID); err != nil {
		t.Fatalf("set origin: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE metrics SET origin = 'plugin' WHERE id = ?`, pluginID); err != nil {
		t.Fatalf("set origin: %v", err)
	}
	// Both matches first: a status flip bumps every metric whose touched
	// set holds a match data table (the Whole branch of
	// invalidateDependent), so rows inserted before it would carry the
	// version the flip then moved past.
	matchID := seedReadyMatch(t, s, "sha-ovl-order")
	seedReadyMatch(t, s, "sha-ovl-order-2")
	// (both matches are seeded before any row: see above)

	// Rows: one dim per (metric, subject) on the player grain, two dims
	// per (metric, subject) on the round grain — every order key distinct
	// where the SQL spells none extra, so the comparison is exact.
	ids := []int64{builtinID, userID, pluginID}
	subjects := []string{"s1", "s2"}
	for _, id := range ids {
		for _, subj := range subjects {
			for _, dim := range []string{"d1"} {
				insertValueRow(t, s, id, 0, subj, dim, 1)
			}
		}
	}
	for _, id := range ids {
		for _, subj := range subjects {
			for _, dim := range []string{"d1", "d2"} {
				insertValueRow(t, s, id, matchID, subj, dim, 2)
			}
		}
	}

	ctx := context.Background()
	// The player grain: ORDER BY metricOrder, subject_key (no dim in the
	// key — the fixture keeps one row per (metric, subject) there).
	check := func(stage string, scope valueScope, binds map[string]sqlVal, withDim bool) {
		t.Helper()
		q, args := freshValueSQL(freshRead{scope: scope, binds: binds})
		rows, err := s.query(q, args...)
		if err != nil {
			t.Fatalf("%s: query: %v", stage, err)
		}
		sqlOrder, err := scanMetricValues(rows)
		rows.Close()
		if err != nil {
			t.Fatalf("%s: scan: %v", stage, err)
		}
		if len(sqlOrder) < 4 {
			t.Fatalf("%s: only %d rows from the SQL", stage, len(sqlOrder))
		}
		got := slices.Clone(sqlOrder)
		slices.Reverse(got)
		idx, err := s.metricOrderIndex(ctx, ids)
		if err != nil {
			t.Fatalf("%s: metricOrderIndex: %v", stage, err)
		}
		slices.SortStableFunc(got, metricOrderLess(idx, withDim))
		for i := range sqlOrder {
			a, b := sqlOrder[i], got[i]
			if a.MetricID != b.MetricID || a.SubjectKey != b.SubjectKey || a.Dim != b.Dim {
				t.Fatalf("%s: position %d: SQL has (metric %d, %q, %q), Go has (metric %d, %q, %q)",
					stage, i, a.MetricID, a.SubjectKey, a.Dim, b.MetricID, b.SubjectKey, b.Dim)
			}
		}
	}
	check("player bucket", scopePlayer, map[string]sqlVal{}, false)
	check("round grain", scopeRound, map[string]sqlVal{
		"match_id": argVal(matchID), "round": argVal(int64(1)),
	}, true)
}

// insertValueRow writes one fresh stored row for a fixture metric
// (match 0 rows need no derivation stamps; match rows ride a seeded,
// stamped match).
func insertValueRow(t *testing.T, s *Store, metricID, matchID int64, subject, dim string, value float64) {
	t.Helper()
	var version int
	if err := s.queryRow(`SELECT version FROM metrics WHERE id = ?`, metricID).Scan(&version); err != nil {
		t.Fatalf("metric version: %v", err)
	}
	if _, err := s.db.Exec(
		`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, value_key, metric_version, computed_at,
		 scope_steam_id, scope_round, scope_window, scope_map, scope_side, scope_baseline, row_json)
		 VALUES (?, ?, ?, ?, ?, '', ?, CURRENT_TIMESTAMP, '', ?, '', '', '', '', '')`,
		metricID, matchID, subject, dim, value, version, 1,
	); err != nil {
		t.Fatalf("insert value row: %v", err)
	}
}

// applyFailValues is a metric-values apply that always fails: the store
// failure's path through the real writer (the op drops, OnDrop records
// the error against the unit — plan 5.10).
func applyFailValues(tx *sql.Tx, p *replaceRawValuesPayload) error {
	return errors.New("injected store failure")
}

// TestStoreFailureSurfaces pins plan 5.10 (§4.4): a dropped
// metric-values op records its error against the unit; the unit's next
// read settles FAILED with it while the mark seq still matches; a
// successful store clears it; and a mark-seq move clears it too, so a
// real change deserves a fresh attempt.
func TestStoreFailureSurfaces(t *testing.T) {
	s, _ := openFileStore(t)
	// A MATCH-scoped metric: a match's status write marks it through the
	// unit-level branch of invalidateDependent, which moves the mark axis
	// (the Whole branch a library metric takes bumps only metrics.version,
	// and would leave the mark axis — the record's clearing key — still).
	m := seedValueMetric(t, s, "ovl_fail", "")
	matchID := seedReadyMatch(t, s, "sha-ovl-fail")
	scope := RawScope{MatchID: matchID}
	key := unitKeyString(m.ID, scope)

	// currentMarkSeq is the metric's mark axis right now — what the failed
	// compute observed, and what a later mark must move.
	currentMarkSeq := func() int {
		t.Helper()
		var n int
		if err := s.queryRow(markSeqSQL, m.ID).Scan(&n); err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("mark seq: %v", err)
		}
		return n
	}
	failOnce := func(stage string) {
		t.Helper()
		p := &replaceRawValuesPayload{
			MetricID: m.ID, MetricVersion: m.Version, Scope: scope,
			Stamp: &UnitStamp{RunVersion: -1, MarkSeq: currentMarkSeq()},
		}
		tk, err := s.enqueue(writeback.Derived(
			metricValuesTenant, key, metricValueOpWrites, p, applyFailValues,
		))
		if err != nil {
			t.Fatalf("%s: enqueue: %v", stage, err)
		}
		if err := s.SettleRawMetricValues(t.Context(), tk); !errors.Is(err, writeback.ErrDropped) {
			t.Fatalf("%s: settle = %v, want ErrDropped", stage, err)
		}
	}
	assertFailure := func(stage string) {
		t.Helper()
		err := s.MetricStoreFailure(m.ID, scope)
		if err == nil {
			t.Fatalf("%s: no failure surfaced for a dropped store", stage)
		}
		if !strings.Contains(err.Error(), "injected store failure") {
			t.Fatalf("%s: surfaced %q, want the injected store failure", stage, err)
		}
	}
	assertClear := func(stage string) {
		t.Helper()
		if err := s.MetricStoreFailure(m.ID, scope); err != nil {
			t.Fatalf("%s: failure still stands: %v", stage, err)
		}
	}

	// A dropped store records its error, and the unit's next read sees it.
	failOnce("first")
	assertFailure("after the drop")
	// Still standing on the next read: the mark seq has not moved.
	assertFailure("second read")

	// A successful store of the same unit clears the record. Its stamp
	// carries the current mark seq, so the store actually writes.
	if err := s.StoreRawMetricValuesBack(m.ID, m.Version, scope,
		[]RawMetricRow{{SubjectKey: "", Value: pf(1)}},
		UnitStamp{RunVersion: -1, MarkSeq: currentMarkSeq()}); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := s.Fence(context.Background(), "metric_values"); err != nil {
		t.Fatalf("fence: %v", err)
	}
	assertClear("after a successful store")

	// A mark-seq move clears it: the next attempt gets a fresh chance.
	failOnce("second")
	assertFailure("after the second drop")
	if err := s.SetMatchStatus(matchID, models.StatusFailed, "gone"); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	assertClear("after a mark-seq move")
}
