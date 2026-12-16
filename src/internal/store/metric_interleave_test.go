package store

// The metric interleaving test (write-back plan 5.9, §5.1 item 2): for
// each KIND of mark and each POINT of a unit's life, inject the mark at
// that point and assert that Manual mode — ops pending until a read
// fences on them — serves exactly what a twin store serves, where the
// twin runs the SAME sequence with every op forced to apply immediately
// (fenced right after it is enqueued). The served rows, the coverage
// state and the number of computes must match at every read.
//
// The unit's life mirrors the read gate's computeUnit: the overlay hit,
// the analysis refusal, the persisted freshness probe, the stamp
// (StampUnit), the compute, the overlay put (StoreRawMetricValuesBack —
// enqueue and put under one mutex) and the op's apply. The gate
// installed here is the test's own (SetValueReadGate takes any
// ValueReadRequest -> error), so the compute is a fixture counter and
// every injection point is an exact program point instead of a race:
//
//	before-stamp  the mark is issued before the read (before StampUnit)
//	compute-put   the mark is issued after the compute built its rows,
//	              before StoreRawMetricValuesBack enqueues and puts
//	put-read      the mark is issued after the put, before the read
//	              serves its rows
//	read-apply    the mark is issued after the read returned, before the
//	              store op applies
//	in-batch      the mark is issued while a Durable batch holds the
//	              store's write connection (a slow apply inside its tx)
//
// The marks: markMatchWritesBehind (a status written back), a SetConfig
// bump (a real rule-value change, so the fingerprints move), a metric
// version bump (the semantic save), a derivation stamp move, and a
// match becoming ready (the ready pool grows — the career unit below).

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

type interleaveMode int

const (
	// interleaveManual runs with SPECTRA_TEST_WRITEBACK=manual: pending
	// ops apply only when a read (or a ticket wait) drives them.
	interleaveManual interleaveMode = iota
	// interleaveTwin runs the same sequence with every op forced to
	// apply immediately (a fence right after each enqueue), which is the
	// "forced-persisted twin" the plan compares against.
	interleaveTwin
)

func (m interleaveMode) String() string {
	if m == interleaveManual {
		return "manual"
	}
	return "twin"
}

type interleavePoint string

const (
	pointBeforeStamp interleavePoint = "before-stamp"
	pointComputePut  interleavePoint = "compute-put"
	pointPutRead     interleavePoint = "put-read"
	pointReadApply   interleavePoint = "read-apply"
	pointInBatch     interleavePoint = "in-batch"
)

type interleaveMark string

const (
	markBehind  interleaveMark = "mark-behind"
	markConfig  interleaveMark = "setconfig-bump"
	markVersion interleaveMark = "version-bump"
	markStamp   interleaveMark = "derivation-stamp"
	markPool    interleaveMark = "match-ready"
)

var (
	interleaveMarks = []interleaveMark{markBehind, markConfig, markVersion, markStamp, markPool}
	// The five points of a unit's life the plan names, in life order.
	interleavePoints = []interleavePoint{pointBeforeStamp, pointComputePut, pointPutRead, pointReadApply, pointInBatch}
)

// interleaveTouched is the fixture metric's touched set: kill_tags is a
// match-data table (so markMatchWritesBehind reaches the metric), a
// table the KillTags derivation produces (so a SetConfig change that
// moves KillTags' fingerprint bumps the metric AND moves its stamp
// axis), and a stamped derivation's table (so a stamp move gates its
// freshness). One set serves every mark kind.
var interleaveTouched = []string{"kill_tags"}

// interleaveSubject keys every stored row of the fixture metric.
const interleaveSubject = "76561198000000042"

// holderApplyDelay is the slow Durable apply that keeps a batch's
// transaction open — the "batch holding the store" the in-batch point
// injects into. Long enough that the mark is issued comfortably inside
// it on a loaded machine.
const holderApplyDelay = 750 * time.Millisecond

// interleaveSample is one read's transcript: the rows the read served,
// the coverage state at that moment, and how many computes the gate had
// run by then.
type interleaveSample struct {
	Label    string
	Rows     []models.MetricValue
	Cov      MetricCoverage
	Computes int
}

// interleaveFixture is one store under test plus everything the
// sequence, its gate and its injections need.
type interleaveFixture struct {
	t     *testing.T
	s     *Store
	mode  interleaveMode
	point interleavePoint

	m       models.MetricRow
	touched []string
	scope   RawScope
	matchID int64 // the match-grain unit's match (every mark but the pool one)

	computes  int
	injected  bool
	markFn    func()
	holderErr chan error
}

// runInterleave runs one (mark kind, injection point) sequence in one
// mode and returns the transcript of its two reads.
func runInterleave(t *testing.T, kind interleaveMark, point interleavePoint, mode interleaveMode) []interleaveSample {
	t.Helper()
	// The switch is read at Open, once: the manual store arms it
	// (ManualWriteback's key, spelled through the same helper), the
	// twin clears it so it opens in Deferred mode (production). The
	// twin opens FIRST below is not required — each Open reads the
	// value current when it runs — and t.Setenv restores whatever the
	// environment held (the CI second pass's value included) at the
	// end of the subtest.
	if mode == interleaveManual {
		ManualWriteback(t)
	} else {
		t.Setenv(testWritebackEnv, "")
	}
	if mode == interleaveManual && point == pointInBatch {
		// Folded into the writer at Open — set before it, cleared right
		// after, so no other store in this test pays the delay.
		writeback.SetSlowApply(holderApplyDelay)
		defer writeback.SetSlowApply(0)
	}
	s, _ := openFileStore(t)
	f := newInterleaveFixture(t, s, kind, mode, point)
	return f.run()
}

// newInterleaveFixture seeds the match (and, for the pool mark, the
// second match the mark flips to ready), the metric under test and its
// touched set, settles the fixture's own writes and installs the gate.
func newInterleaveFixture(t *testing.T, s *Store, kind interleaveMark, mode interleaveMode, point interleavePoint) *interleaveFixture {
	t.Helper()
	f := &interleaveFixture{
		t: t, s: s, mode: mode, point: point,
		touched: append([]string(nil), interleaveTouched...),
	}
	switch kind {
	case markPool:
		// The career unit: match 1 (ready, with the player) and match 2
		// (queued, same player) — the mark flips match 2 to ready, so
		// the player's ready pool grows.
		f.scope = RawScope{SteamID: interleaveSubject}
		id1 := seedReadyMatch(t, s, "il-pool-1")
		insertPlayer(t, s, id1, interleaveSubject)
		id2, err := s.CreateMatchRow("/d/il-pool-2.dem", "il-pool-2", 1)
		if err != nil {
			t.Fatalf("CreateMatchRow(match 2): %v", err)
		}
		// CreateMatchRow returns at its acknowledgement: in Manual mode
		// the row applies only at a fence, and the direct players insert
		// below (and its FK) needs it present — no read has fenced on
		// `matches` between the two calls.
		if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
			t.Fatalf("settle the match rows: %v", err)
		}
		insertPlayer(t, s, id2, interleaveSubject)
		// Analyzed before it flips, so the pool growth is the only thing
		// the mark changes (no analysis-pending refusal behind it).
		stampAnalyzedDerivations(t, s, id2)
		f.m = seedInterleaveMetric(t, s, "il_career", careerCountSQL)
		f.markFn = func() { f.setStatus(t, id2, models.StatusReady) }
	default:
		f.matchID = seedReadyMatch(t, s, fmt.Sprintf("il-%s", kind))
		f.scope = RawScope{MatchID: f.matchID}
		f.m = seedInterleaveMetric(t, s, "il_"+string(kind), rawCountSQL("events", "match"))
		switch kind {
		case markBehind:
			// The status written back beside no change: the apply runs
			// markMatchWritesBehind over the match's data tables, which
			// is the mark an import's analyze leaves behind.
			f.markFn = func() { f.setStatus(t, f.matchID, models.StatusReady) }
		case markConfig:
			cfg, err := s.GetConfig()
			if err != nil {
				t.Fatalf("GetConfig: %v", err)
			}
			loadouts, err := s.GetLoadouts()
			if err != nil {
				t.Fatalf("GetLoadouts: %v", err)
			}
			// A REAL rule-value change: TradeWindowS moves KillTags'
			// fingerprint, so the publish bumps this metric (its touched
			// set holds kill_tags) and the match's stamp goes non-current.
			cfg.TradeWindowS++
			f.markFn = func() {
				if _, _, err := s.setConfigT(cfg, loadouts); err != nil {
					t.Fatalf("SetConfig: %v", err)
				}
			}
		case markVersion:
			f.markFn = func() {
				m := f.m
				m.Touched = append([]string(nil), f.touched...)
				if _, err := s.SaveMetricWithDeps(m, nil, true); err != nil {
					t.Fatalf("SaveMetricWithDeps: %v", err)
				}
			}
		case markStamp:
			f.markFn = func() {
				// The stamp only (no rows): the match's KillTags stamp
				// moves off the published fingerprint, so every unit the
				// metric touches reads the analysis axis as behind.
				if err := s.WriteDerivation(f.matchID, "KillTags", "il-moved-stamp",
					struct{}{}, Stamped[struct{}](nil)); err != nil {
					t.Fatalf("WriteDerivation: %v", err)
				}
			}
		default:
			t.Fatalf("unknown mark kind %q", kind)
		}
	}
	if err := s.SetMetricTouched(f.m.ID, f.touched); err != nil {
		t.Fatalf("SetMetricTouched: %v", err)
	}
	// Settle the fixture's own writes so the sequence starts from a
	// quiescent queue — which is also what makes the in-batch point's
	// connection probe exact (the only writer activity left is the
	// holder's batch).
	f.settle()
	f.installGate()
	return f
}

// careerCountSQL is the career metric's expression: a :steam_id bind
// (career scope, steam shape — the mark's player fan-out reaches it).
const careerCountSQL = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM kill_tags WHERE steam_id = :steam_id"

// seedInterleaveMetric inserts the fixture metric definition (no save
// gate at the store level — seedValueMetric seeds the same way) and
// returns it with its touched set unset (SetMetricTouched sets it).
func seedInterleaveMetric(t *testing.T, s *Store, name, expr string) models.MetricRow {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Expr: expr, Origin: "user",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m
}

// insertPlayer adds the player row a career unit's pool and the mark's
// fan-out read. Fixture write, before the sequence: the writer is idle.
func insertPlayer(t *testing.T, s *Store, matchID int64, steamID string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name) VALUES (?, ?, 'p')`, matchID, steamID); err != nil {
		t.Fatalf("insert player: %v", err)
	}
}

// setStatus writes a match's status back (the markMatchWritesBehind
// mark) or flips it (the pool mark).
func (f *interleaveFixture) setStatus(t *testing.T, matchID int64, status string) {
	t.Helper()
	if err := f.s.SetMatchStatus(matchID, status, ""); err != nil {
		t.Fatalf("SetMatchStatus(%d, %s): %v", matchID, status, err)
	}
}

// settle forces every pending op to apply — the twin's "immediate"
// after each enqueue, and the sequence's quiescence points.
func (f *interleaveFixture) settle() {
	f.t.Helper()
	if err := f.s.Fence(context.Background(), writeback.AllTables); err != nil {
		f.t.Fatalf("settle fence: %v", err)
	}
}

// injectMark issues the mark at the current injection point. In the
// twin every mark is followed by a fence, so it is committed before the
// sequence continues; in Manual mode it stays pending for the reads'
// fences to drive.
func (f *interleaveFixture) injectMark() {
	f.t.Helper()
	if f.injected {
		f.t.Fatalf("the %s mark was injected twice", f.point)
	}
	f.markFn()
	f.injected = true
	if f.mode == interleaveTwin {
		f.settle()
	}
}

// at fires the mark when the sequence is running the given point —
// once. The gate runs again for the second read (and, after a mark
// that made the unit behind, computes again); the injection belongs to
// the FIRST unit life, so later passes over the same point are inert.
func (f *interleaveFixture) at(p interleavePoint) {
	if f.point == p && !f.injected {
		f.injectMark()
	}
}

// installGate installs the fixture's read gate: the real gate's
// decision order (overlay hit, analysis refusal, persisted freshness)
// over a fixture compute, with the compute-put and put-read injection
// points as exact program points inside it.
func (f *interleaveFixture) installGate() {
	f.s.SetValueReadGate(func(req ValueReadRequest) error {
		var scope RawScope
		switch req.Grain {
		case GrainMatch:
			scope = RawScope{MatchID: req.MatchID}
		case GrainPlayer:
			scope = RawScope{SteamID: req.SteamID}
		default:
			return fmt.Errorf("interleave gate: unexpected grain %d", req.Grain)
		}
		if len(req.MetricIDs) != 1 || req.MetricIDs[0] != f.m.ID {
			return nil // not the fixture's metric: nothing to decide
		}
		// 1. The overlay hit (the real gate's memory hit): a fresh
		// entry answers the read without a compute.
		if e, ok := f.s.OverlayGet(f.m.ID, scope); ok {
			fresh, err := f.s.OverlayFresh(e, f.touched)
			if err != nil {
				return err
			}
			if fresh {
				return nil
			}
			// Stale: OverlayFresh dropped it (compare-and-delete), so
			// the unit falls through to the persisted probes below.
		}
		// 2. Refuse while the pool's analysis is behind: computing
		// would store numbers from the old rules and stamp them fresh.
		pending, err := f.s.AnalysisPending(f.touched, scope)
		if err != nil {
			return err
		}
		if pending {
			return nil
		}
		// 3. The persisted unit (the version read is fenced, so a
		// pending version bump has committed by the time it is seen).
		ver, err := f.liveVersion()
		if err != nil {
			return err
		}
		fresh, err := f.s.UnitFresh(f.m.ID, ver, f.touched, scope)
		if err != nil {
			return err
		}
		if fresh {
			return nil
		}
		// 4. Stamp, compute, put — the unit's life.
		stamp, err := f.s.StampUnit(f.m.ID, scope)
		if err != nil {
			return err
		}
		f.computes++
		rows := []RawMetricRow{{SubjectKey: f.subject(), Value: pf(float64(f.computes))}}
		f.at(pointComputePut)
		if err := f.s.StoreRawMetricValuesBack(f.m.ID, ver, scope, rows, stamp); err != nil {
			return err
		}
		if f.mode == interleaveTwin {
			f.settle() // forced immediate: the put commits now
		}
		f.at(pointPutRead)
		return nil
	})
}

// liveVersion re-reads the metric's version behind the fence (a pending
// version-bump mark commits before the probe decides).
func (f *interleaveFixture) liveVersion() (int, error) {
	var v int
	if err := f.s.queryRow(metricVersionSQL, f.m.ID).Scan(&v); err != nil {
		return 0, fmt.Errorf("metric version: %w", err)
	}
	return v, nil
}

// subject keys the fixture's computed rows: the career player for the
// career unit, a fixed key for the match unit.
func (f *interleaveFixture) subject() string {
	if f.scope.SteamID != "" {
		return f.scope.SteamID
	}
	return interleaveSubject
}

// read runs the grain's canonical value read (through the gate).
func (f *interleaveFixture) read() []models.MetricValue {
	f.t.Helper()
	var (
		rows []models.MetricValue
		err  error
	)
	if f.scope.MatchID != 0 {
		rows, err = f.s.GetMetricValuesForMatch(f.scope.MatchID, []int64{f.m.ID})
	} else {
		rows, err = f.s.GetMetricValuesForPlayer(f.scope.SteamID, []int64{f.m.ID})
	}
	if err != nil {
		f.t.Fatalf("value read: %v", err)
	}
	return rows
}

// coverage is the state read: the behind predicate's answer for the
// fixture metric.
func (f *interleaveFixture) coverage() MetricCoverage {
	f.t.Helper()
	return coverageOf(f.t, f.s, f.m.ID)
}

// startHolder starts the Durable batch that holds the store for the
// in-batch point: SaveQuery enqueues, then blocks in its own read-back
// fence, which drives the batch — its slow Durable apply sleeps inside
// the open transaction while the main goroutine injects the mark.
func (f *interleaveFixture) startHolder() {
	f.t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := f.s.SaveQuery("il-holder", "SELECT 1", "interleave holder")
		done <- err
	}()
	if f.mode == interleaveTwin {
		// Forced immediate: the holder applies on its own fence before
		// the sequence continues (no slow apply is folded into the
		// twin's writer, so this returns at once).
		if err := <-done; err != nil {
			f.t.Fatalf("holder: %v", err)
		}
		return
	}
	// Manual: wait until the holder's batch owns the write connection
	// (its transaction is open — the slow apply sleeps inside it). After
	// the fixture's settle the queue was empty, so the only writer
	// activity left is this batch.
	deadline := time.Now().Add(10 * time.Second)
	for f.s.db.Stats().InUse < 1 {
		if time.Now().After(deadline) {
			f.t.Fatal("the holder's batch never took the write connection")
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.holderErr = done
}

// requireHolderInFlight asserts the batch still holds the store — the
// in-batch point actually being hit. check is the state to demand when
// the call returns; after the mark it is informational, because a mark
// whose admission waits for its own commit (SetMatchStatus, SetConfig,
// the metric save) returns only once the holder's batch has committed
// — its ENQUEUE still landed inside the batch, which is what the
// before-the-mark check pins: admit's fence and validation take no
// write connection (WAL), so the enqueue runs while the batch holds it.
func (f *interleaveFixture) requireHolderInFlight(afterMark bool) {
	f.t.Helper()
	inUse := f.s.db.Stats().InUse >= 1
	switch {
	case !afterMark && !inUse:
		f.t.Fatal("the mark was issued after the holder's batch released the store")
	case afterMark && !inUse:
		f.t.Logf("note: the mark's acknowledgement waited for the holder's batch (its enqueue landed inside it; admit takes no write connection)")
	}
}

// waitHolder waits for the holder goroutine to finish (its read-back
// fence returns once the batch commits).
func (f *interleaveFixture) waitHolder() {
	f.t.Helper()
	if f.holderErr == nil {
		return
	}
	if err := <-f.holderErr; err != nil {
		f.t.Fatalf("holder: %v", err)
	}
	f.holderErr = nil
}

// run executes the sequence and returns both reads' transcripts.
func (f *interleaveFixture) run() []interleaveSample {
	f.t.Helper()
	switch f.point {
	case pointBeforeStamp:
		f.injectMark()
	case pointInBatch:
		f.startHolder()
		// The connection probe is the MANUAL run's: the twin's holder
		// applies on its own fence before this point (nothing holds the
		// store when the mark is issued there).
		if f.mode == interleaveManual {
			f.requireHolderInFlight(false)
		}
		f.injectMark()
		if f.mode == interleaveManual {
			f.requireHolderInFlight(true)
		}
	}
	rows1 := f.read()
	computes1 := f.computes
	if f.point == pointReadApply {
		f.injectMark()
	}
	cov1 := f.coverage()
	f.waitHolder()
	// Everything the first read left pending applies now; both modes are
	// quiescent from here, so the second read compares the converged
	// state.
	f.settle()
	rows2 := f.read()
	cov2 := f.coverage()
	if !f.injected {
		f.t.Fatalf("the %s mark was never injected: the sequence never reached its point", f.point)
	}
	return []interleaveSample{
		{Label: "read1", Rows: rows1, Cov: cov1, Computes: computes1},
		{Label: "read2", Rows: rows2, Cov: cov2, Computes: f.computes},
	}
}

// TestMetricMarksInterleaveWithUnitLife is the plan's deterministic
// interleaving test: every mark kind injected at every point of a unit's
// life, Manual mode against the forced-persisted twin.
func TestMetricMarksInterleaveWithUnitLife(t *testing.T) {
	for _, kind := range interleaveMarks {
		for _, point := range interleavePoints {
			t.Run(string(kind)+"/"+string(point), func(t *testing.T) {
				manual := runInterleave(t, kind, point, interleaveManual)
				twin := runInterleave(t, kind, point, interleaveTwin)
				if !reflect.DeepEqual(manual, twin) {
					for i := range manual {
						if i >= len(twin) || !reflect.DeepEqual(manual[i], twin[i]) {
							t.Errorf("%s at %s: %s differs\n  manual: %+v\n  twin:   %+v",
								kind, point, labelOf(manual, i, twin), sampleAt(manual, i), sampleAt(twin, i))
						}
					}
					if len(manual) != len(twin) {
						t.Errorf("%s at %s: %d reads in manual mode, %d in the twin",
							kind, point, len(manual), len(twin))
					}
				}
			})
		}
	}
}

// labelOf names the sample index for the mismatch report.
func labelOf(samples []interleaveSample, i int, other []interleaveSample) string {
	if i < len(samples) {
		return samples[i].Label
	}
	if i < len(other) {
		return other[i].Label
	}
	return fmt.Sprintf("sample %d", i)
}

// sampleAt returns sample i or a zero sample, so a length mismatch still
// prints both sides.
func sampleAt(samples []interleaveSample, i int) interleaveSample {
	if i < len(samples) {
		return samples[i]
	}
	return interleaveSample{}
}

// waitForWriterConn waits until some transaction owns the store's one
// write connection — the probe that names "a batch holds the store"
// for the in-batch point and for the replacement scenario's slow
// batch. After a settle the queue is empty, so the only writer
// activity left is the batch under test. The sample must be SUSTAINED:
// a transient checkout (a fenced read on the write handle) ends in
// milliseconds, while the holder's batch holds the connection for the
// whole slow apply — catching the former would let the store ops queue
// in front of the batch's admission, and an op that joins the batch's
// admission has STARTED, which stops any later supersede.
func waitForWriterConn(t *testing.T, s *Store) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if s.db.Stats().InUse >= 1 {
			time.Sleep(100 * time.Millisecond)
			if s.db.Stats().InUse >= 1 {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no batch took the write connection within 10s")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestStoreOpReplacedWhilePending is plan 5.9 scenario 2: compute,
// mark, recompute. The first store op is still pending when the second
// one replaces it, with a fence already waiting on it — only the newer
// op applies, the overlay holds the newer entry until it does, and the
// fence started before the replacement waits for the replacement (the
// supersede chain), not for the op it collected.
func TestStoreOpReplacedWhilePending(t *testing.T) {
	ManualWriteback(t)
	// The slow Durable apply keeps a batch's transaction open, which is
	// what stops the writer from STARTING the first store op before the
	// second one supersedes it: an op that has started is never
	// superseded, so without the window this scenario would race.
	writeback.SetSlowApply(holderApplyDelay)
	defer writeback.SetSlowApply(0)
	s, _ := openFileStore(t)

	matchID := seedReadyMatch(t, s, "replaced-while-pending")
	m := seedInterleaveMetric(t, s, "replaced_while_pending", rawCountSQL("events", "match"))
	if err := s.SetMetricTouched(m.ID, interleaveTouched); err != nil {
		t.Fatalf("SetMetricTouched: %v", err)
	}
	// Settle the fixture: the queue starts empty, so the holder's batch
	// below is the only thing holding the store.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle: %v", err)
	}

	scope := RawScope{MatchID: matchID}
	stamp, err := s.StampUnit(m.ID, scope)
	if err != nil {
		t.Fatalf("StampUnit: %v", err)
	}
	first := []RawMetricRow{{SubjectKey: interleaveSubject, Value: pf(1)}}
	second := []RawMetricRow{{SubjectKey: interleaveSubject, Value: pf(2)}}

	// The holder batch FIRST: its read-back fence is what drives the
	// writer, and it must admit the holder ALONE — an op enqueued
	// before that admission joins the holder's batch, and a started op
	// is never superseded. The store ops below therefore queue behind
	// an in-flight batch (the sustained connection probe pins that).
	holderDone := make(chan error, 1)
	go func() {
		_, err := s.SaveQuery("replaced-holder", "SELECT 1", "replacement holder")
		holderDone <- err
	}()
	waitForWriterConn(t, s)

	// 1. Compute: the first store op enqueued and pending (Manual
	// mode — nothing drives it; the writer is inside the holder's
	// batch).
	if err := s.StoreRawMetricValuesBack(m.ID, m.Version, scope, first, stamp); err != nil {
		t.Fatalf("first store: %v", err)
	}
	// 2. The mark: a derivation stamp move (enqueue-only, so it joins
	// the queue without driving it) that leaves the unit reading behind
	// — the fixture's touched set holds kill_tags.
	if err := s.WriteDerivation(matchID, "KillTags", "replaced-mark", struct{}{}, Stamped[struct{}](nil)); err != nil {
		t.Fatalf("mark: %v", err)
	}

	// 3. A fence started BEFORE the replacement: it collects the first
	// store op (and the holder and the mark) and waits on them — which
	// from the replacement on means waiting on the op that superseded
	// the one it collected.
	fenceDone := make(chan error, 1)
	go func() { fenceDone <- s.Fence(context.Background(), writeback.AllTables) }()
	time.Sleep(50 * time.Millisecond) // the fence is inside await first

	// 4. Recompute: the second store replaces the first (same tenant,
	// same unit key). The writer is inside the holder's batch, so the
	// first op has not started and can be superseded.
	if err := s.StoreRawMetricValuesBack(m.ID, m.Version, scope, second, stamp); err != nil {
		t.Fatalf("replacement store: %v", err)
	}

	// The overlay holds the NEWER entry from the put on.
	e, ok := s.OverlayGet(m.ID, scope)
	if !ok {
		t.Fatal("no overlay entry after the replacement")
	}
	if len(e.rows) != 1 || e.rows[0].Value == nil || *e.rows[0].Value != 2 {
		t.Errorf("the overlay holds %+v, want the newer store's value 2", e.rows)
	}

	// The fence started before the replacement does not return while
	// the replacement is still pending (the holder's batch alone keeps
	// it waiting, and the supersede chain keeps it waiting for the
	// replacement after that).
	select {
	case err := <-fenceDone:
		t.Fatalf("the fence returned (%v) while the replacement was pending: it must follow the supersede chain to the op that replaced the one it collected", err)
	case <-time.After(100 * time.Millisecond):
	}

	// It returns once the replacement resolves.
	select {
	case err := <-fenceDone:
		if err != nil {
			t.Fatalf("fence: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the fence never returned after the replacement resolved")
	}
	if err := <-holderDone; err != nil {
		t.Fatalf("holder: %v", err)
	}

	// Only the newer op's rows are in the database: the superseded
	// first store never applied, and the overlay entry cleared when the
	// replacement did.
	if _, ok := s.OverlayGet(m.ID, scope); ok {
		t.Error("the overlay entry survived its op's apply")
	}
	if n := storedCount(t, s, m.ID); n != 1 {
		t.Fatalf("stored rows = %d, want exactly the replacement's 1 (the superseded store never applied)", n)
	}
	if v := storedKillValue(t, s, m.ID); v != 2 {
		t.Errorf("the stored row reads %v, want the replacement's 2 — only the newer op applied", v)
	}

	// And the mark stands: the replacement's rows are present but read
	// behind (the moved KillTags stamp gates the match-bound row), so
	// no store overwrote the mark it was queued behind.
	if cov := coverageOf(t, s, m.ID); !cov.Behind {
		t.Errorf("the unit reads %+v after the mark, want behind", cov)
	}
	if rows, err := s.GetMetricValuesForMatch(matchID, []int64{m.ID}); err != nil {
		t.Fatalf("value read: %v", err)
	} else if len(rows) != 0 {
		t.Errorf("the canonical read served %+v, want no fresh rows: the mark's stamp still gates them", rows)
	}
}

// storedKillValue reads the single stored row's value of a one-row unit.
func storedKillValue(t *testing.T, s *Store, metricID int64) float64 {
	t.Helper()
	res, err := s.RunReadOnly(`SELECT value FROM metric_values WHERE metric_id = ?`, []any{metricID}, 1, 0)
	if err != nil {
		t.Fatalf("read the stored value: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("stored rows = %d, want 1", len(res.Rows))
	}
	v, _ := res.Rows[0][0].(float64)
	return v
}
