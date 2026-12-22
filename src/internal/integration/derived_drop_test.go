package integration_test

// The differential fault-injection test (write-back plan 7, step 6.8):
// import and analyze the golden demo with SEEDED random Derived drops
// injected, then compare every unit the drop-run database claims fresh
// against a clean synchronous recompute of the same inputs. A mismatch
// fails naming the unit and the dropped ops — a mismatch is a chaining
// producer that kept building on a write it lost and stamped the result
// fresh, which is exactly what the §4.4 fences exist to stop.
//
// Shape:
//
//   - one CLEAN copy per test run: the same pipeline (parse with the
//     analysis sidecar, SaveExtracted, encounter build, fingerprint
//     publish, analysis, the ready flip) with no drops, then every unit
//     computed synchronously through the read gate — the production
//     compute path, so the comparison is against what the database
//     should claim;
//   - one DROP run per seed: the same pipeline with p=<derived-drop-p>
//     and seed=<n> active for the import/analyze phase only (the seam
//     never selects a Durable op — dropping one halts the writer), then
//     the same gate computes with drops off, so a metric store that
//     failed would only shrink coverage rather than hide a wrong value;
//   - units are enumerated from what the drop run stored: every
//     (metric, scope) run record judged by UnitFresh, and every stamped
//     derivation judged by its stamp — the claims of freshness. Each
//     fresh unit's rows are then read from BOTH stores and compared
//     (metric rows) or digested per derivation table.
//
// A unit the freshness predicate refuses (a dropped derivation leaves no
// stamp, AnalysisPending refuses a partial pool, the career-rollup fence
// refuses a lost rebuild) claims nothing and is skipped — that is the
// predicate doing its job, not coverage lost.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

var (
	// derivedSeeds are the drop runs' seeds. One seed by default (the
	// lead runs this heavy test); a failure logs its seed and is
	// replayable with -derived-seeds=<n> alone.
	derivedSeeds = flag.String("derived-seeds", "1", "comma-separated seeds for TestDerivedDropDifferential")
	// derivedDropP is the per-Derived-op drop probability during the
	// import/analyze phase. Small: the run must survive long enough to
	// stamp something, and one dropped upstream is enough to expose a
	// producer that keeps going.
	derivedDropP = flag.String("derived-drop-p", "0.06", "drop probability for each Derived op in TestDerivedDropDifferential")
)

// TestDerivedDropDifferential is plan 6.8's test: a mismatch means a
// chaining producer the plan's list (and this repo's fences) missed.
func TestDerivedDropDifferential(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the derived-drop differential in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	// The encounter build needs the render geometry — the same skip
	// loadDemoStore takes (the golden acceptance tests' contract).
	if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), "de_cache.render")); err != nil {
		t.Skipf("render cache absent (%v): the encounter build needs the geometry", err)
	}
	seeds := parseDerivedSeeds(t, *derivedSeeds)

	// The store logs every dropped op (store.go's OnDrop wrapper); the
	// test captures the standard logger so a failure can name them.
	var logBuf syncBuffer
	log.SetOutput(&logBuf)
	defer log.SetOutput(os.Stderr)

	// An ambient selector (SPECTRA_TEST_DROP_OPS set by the caller) is
	// carried into every run beside its random drops, so one chain can
	// be exercised deterministically — SPECTRA_TEST_DROP_OPS='rebuild
	// career' forces that tenant's drops regardless of the seed.
	ambient := os.Getenv("SPECTRA_TEST_DROP_OPS")

	// The clean copy: same schema, same inputs, no drops, every unit
	// computed synchronously through the read gate.
	storetest.DropOps(t)
	clean, cleanID := buildGoldenStore(t, "clean", ambient)
	computeAllUnits(t, clean, cleanID)

	mark := 0
	for _, seed := range seeds {
		t.Logf("derived-drop run: demo=%s p=%s seed=%d", filepath.Base(demoPath), *derivedDropP, seed)
		dropSpec := strings.Trim(strings.Join([]string{ambient, fmt.Sprintf("p=%s,seed=%d", *derivedDropP, seed)}, ","), ",")
		st, gid := buildGoldenStore(t, "drop-"+strconv.Itoa(seed), dropSpec)
		computeAllUnits(t, st, gid)
		// Drain after the compute phase: a pending op can still resolve
		// (and drop) while the units are being computed.
		drops := logBuf.since(mark)
		mark += len(drops)
		t.Logf("seed %d dropped ops:\n%s", seed, drops)
		compareFreshUnits(t, st, clean, gid, cleanID, seed, drops)
	}
}

// buildGoldenStore runs the golden pipeline into a fresh database and
// returns it with the match id. dropOps is active from CreateMatchRow —
// after Open, whose schema, repair and touched-backfill writes are
// infrastructure, not the subject — until the ready flip has run: the
// import, the encounter build, the fingerprint publish, the analysis and
// the career rebuilds are the producers under test. A producer that
// stops with ErrDropped (a chain fence saw its upstream write lost) is
// EXPECTED and logged; anything else fails the run.
func buildGoldenStore(t *testing.T, name, dropOps string) (*store.Store, int64) {
	t.Helper()
	storetest.DropOps(t) // no drops while Open runs
	st, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	metrics.InstallReadGate(st) // the production compute path for every unit read
	if dropOps != "" {
		t.Setenv("SPECTRA_TEST_DROP_OPS", dropOps)
	}
	gid, err := st.CreateMatchRow("golden-demo", "sha-derived-drop-"+name, 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	matchesDir := t.TempDir()
	aw := asidecar.NewWriter(filepath.Join(matchesDir, strconv.FormatInt(gid, 10)))
	m, err := extract.Parse(context.Background(), openDemoReader(t), extract.ParseOptions{
		Voice: &countingVoiceSink{}, Analysis: aw,
	})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}
	if _, err := aw.Close(); err != nil {
		t.Fatalf("analysis sidecar close: %v", err)
	}
	if err := st.SaveExtracted(gid, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	geoCache := encounter.NewGeometryCache(func() string { return data.RenderGeometryDir() })
	src := encbuild.EncounterSource{MatchesDir: matchesDir, Geometry: geoCache.WindowOccluder, MapHash: geoCache.ContentHash}
	expectDropStop(t, "EncounterBuildRun", encbuild.EncounterBuildRun(st, gid, src))
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     5.0,
		TradeOppDistance: store.DefaultConfig.TradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
	}, defaultBuy(), 0)
	expectDropStop(t, "PublishLiveFingerprints", analytics.PublishLiveFingerprints(st))
	expectDropStop(t, "ComputeContextDeferCareer", analytics.ComputeContextDeferCareer(context.Background(), st, gid, cfg, nil))
	// The ready flip: RawScopes enumerates READY matches, so no match,
	// round, career or map unit exists before it — and its career
	// rebuild is one of the Derived writes under test.
	expectDropStop(t, "SetMatchStatus", st.SetMatchStatus(gid, models.StatusReady, ""))
	// Drops off: the value computes below are not the subject — a
	// dropped metric store would only shrink the compared coverage.
	t.Setenv("SPECTRA_TEST_DROP_OPS", "")
	return st, gid
}

// openDemoReader is the golden demo opened and sniffed the way every
// golden test does it (zstd frame or raw), shared by the pipeline.
func openDemoReader(t *testing.T) io.Reader {
	t.Helper()
	f, err := os.Open(demoPath) //nolint:gosec // the fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	r := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(r)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		t.Cleanup(func() { zr.Close() })
		r = zr
	}
	return r
}

// expectDropStop tolerates exactly one kind of pipeline failure: a
// producer that stopped because a chain fence reported a dropped write
// (plan §4.4). Every other error fails the run — the injection only
// ever produces ErrDropped at a fence.
func expectDropStop(t *testing.T, who string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if errors.Is(err, writeback.ErrDropped) {
		t.Logf("%s stopped on an injected drop: %v", who, err)
		return
	}
	t.Fatalf("%s: %v", who, err)
}

// computeAllUnits computes every unit each grain reads, through the
// installed read gate (the production path: freshness, AnalysisPending,
// upstream metric() units and the chain fences all apply). Each read is
// tolerated on its own: a compute the gate refuses (the career fence
// after a lost rebuild, for one) leaves that unit behind — it claims
// nothing and is skipped by the comparison — without stopping the other
// grains.
func computeAllUnits(t *testing.T, st *store.Store, gid int64) {
	t.Helper()
	all, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	ids := make([]int64, 0, len(all))
	for _, m := range all {
		ids = append(ids, m.ID)
	}
	type read struct {
		name string
		run  func() error
	}
	reads := []read{
		{"match", func() error { _, err := st.GetMetricValuesForMatch(gid, nil); return err }},
	}
	rounds, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	for _, k := range rounds {
		if k.MatchID != gid {
			continue
		}
		round := k.Round
		reads = append(reads, read{fmt.Sprintf("round %d", round), func() error {
			_, err := st.GetMetricValuesForRound(gid, int64(round), nil)
			return err
		}})
	}
	steamIDs, err := st.ReadyHumanSteamIDs()
	if err != nil {
		t.Fatalf("ReadyHumanSteamIDs: %v", err)
	}
	if len(steamIDs) > 0 {
		// The batch API names its metrics explicitly.
		reads = append(reads, read{"career", func() error {
			_, err := st.GetMetricValuesForPlayerBatch(steamIDs, ids)
			return err
		}})
	}
	maps, err := st.ReadyMapNames()
	if err != nil {
		t.Fatalf("ReadyMapNames: %v", err)
	}
	for _, name := range maps {
		name := name
		reads = append(reads, read{"map " + name, func() error {
			_, err := st.GetMetricValuesForMap(name, nil)
			return err
		}})
	}
	for _, r := range reads {
		if err := r.run(); err != nil {
			t.Logf("%s metric read: %v", r.name, err)
		}
	}
}

// compareFreshUnits asserts the differential: every unit the drop run
// claims fresh must equal the clean recompute, row for row.
func compareFreshUnits(t *testing.T, drop, clean *store.Store, gid, cleanID int64, seed int, drops string) {
	t.Helper()
	if gid != cleanID {
		t.Fatalf("match ids differ between the runs (%d vs %d): the comparison needs aligned units", gid, cleanID)
	}
	mismatch := func(unit string) {
		t.Errorf("differential mismatch: unit %s is fresh in the drop run but differs from the clean recompute\nseed %d dropped ops:\n%s", unit, seed, drops)
	}

	// Derivations: a stamp that claims current must hold the same rows
	// the clean run wrote (MatchTableDigest over the derivation's own
	// tables, the pin test's digest shape).
	for _, d := range analytics.Derivations {
		if d.Rollup || len(d.Tables) == 0 {
			continue
		}
		fresh, err := drop.DerivationsCurrent(gid, []string{d.Name})
		if err != nil {
			t.Fatalf("DerivationsCurrent(%s): %v", d.Name, err)
		}
		if !fresh {
			continue
		}
		for _, table := range d.Tables {
			a, an, err := drop.MatchTableDigest(table, gid)
			if err != nil {
				t.Fatalf("digest %s (drop): %v", table, err)
			}
			b, bn, err := clean.MatchTableDigest(table, cleanID)
			if err != nil {
				t.Fatalf("digest %s (clean): %v", table, err)
			}
			if a != b || an != bn {
				mismatch(fmt.Sprintf("derivation %s (table %s: %d rows in the drop run vs %d in the clean run)", d.Name, table, an, bn))
			}
		}
	}

	// Metric units: every run record the drop run holds, judged by
	// UnitFresh; a fresh unit's rows must equal the clean run's.
	all, err := drop.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	byID := make(map[int64]models.MetricRow, len(all))
	for _, m := range all {
		byID[m.ID] = m
	}
	units := runUnits(t, drop)
	compared := 0
	for _, u := range units {
		m, ok := byID[u.metricID]
		if !ok {
			continue
		}
		fresh, err := drop.UnitFresh(m.ID, m.Version, m.Touched, u.scope)
		if err != nil {
			t.Fatalf("UnitFresh(%s): %v", m.Name, err)
		}
		if !fresh {
			continue
		}
		a := unitRows(t, drop, u)
		b := unitRows(t, clean, u)
		compared++
		if len(a) == 0 && len(b) == 0 {
			continue
		}
		if strings.Join(a, "\n") != strings.Join(b, "\n") {
			mismatch(fmt.Sprintf("metric %s (%s): %d rows vs %d in the clean run\n drop:  %s\n clean: %s",
				m.Name, u, len(a), len(b), head(a, 3), head(b, 3)))
		}
	}
	t.Logf("seed %d: compared %d fresh metric units and the stamped derivations", seed, compared)
}

// metricUnit is one (metric, scope) run record — the unit identity of
// metric_values and metric_runs alike.
type metricUnit struct {
	metricID int64
	scope    store.RawScope
}

func (u metricUnit) String() string {
	return fmt.Sprintf("metric %d (match=%d steam=%q round=%d window=%q map=%q side=%q baseline=%q)",
		u.metricID, u.scope.MatchID, u.scope.SteamID, u.scope.Round, u.scope.Window, u.scope.Map, u.scope.Side, u.scope.Baseline)
}

// runUnits lists every unit the store holds a run record for: the
// universe of claims freshness can make.
func runUnits(t *testing.T, st *store.Store) []metricUnit {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT DISTINCT metric_id, match_id,
		COALESCE(scope_steam_id, ''), scope_round, COALESCE(scope_window, ''),
		COALESCE(scope_map, ''), COALESCE(scope_side, ''), COALESCE(scope_baseline, '')
		FROM metric_runs`, nil, 100000, 60000)
	if err != nil {
		t.Fatalf("list metric units: %v", err)
	}
	out := make([]metricUnit, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 8 {
			t.Fatalf("metric_runs row has %d columns, want 8", len(row))
		}
		out = append(out, metricUnit{
			metricID: asInt64(row[0]),
			scope: store.RawScope{
				MatchID:  asInt64(row[1]),
				SteamID:  asString(row[2]),
				Round:    int(asInt64(row[3])),
				Window:   asString(row[4]),
				Map:      asString(row[5]),
				Side:     asString(row[6]),
				Baseline: asString(row[7]),
			},
		})
	}
	return out
}

// unitRows reads one unit's stored rows from both stores' metric_values
// as comparable strings: identity and value columns only (never a
// timestamp — the two runs must differ only in content).
func unitRows(t *testing.T, st *store.Store, u metricUnit) []string {
	t.Helper()
	q := `SELECT subject_key, dim, value, value_key, row_json FROM metric_values
		WHERE metric_id = ? AND COALESCE(match_id, 0) = ?
		  AND COALESCE(scope_steam_id, '') = ? AND COALESCE(scope_round, 0) = ?
		  AND COALESCE(scope_window, '') = ? AND COALESCE(scope_map, '') = ?
		  AND COALESCE(scope_side, '') = ? AND COALESCE(scope_baseline, '') = ?
		ORDER BY subject_key, dim, value_key, row_json`
	args := []any{u.metricID, u.scope.MatchID, u.scope.SteamID, u.scope.Round,
		u.scope.Window, u.scope.Map, u.scope.Side, u.scope.Baseline}
	res, err := st.RunReadOnly(q, args, 100000, 60000)
	if err != nil {
		t.Fatalf("read unit %s: %v", u, err)
	}
	out := make([]string, 0, len(res.Rows))
	for _, row := range res.Rows {
		cells := make([]string, len(row))
		for i, v := range row {
			cells[i] = formatCell(v)
		}
		out = append(out, strings.Join(cells, "\x1f"))
	}
	return out
}

func formatCell(v any) string {
	switch t := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return string(t)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func asInt64(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	default:
		return 0
	}
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func head(rows []string, n int) string {
	if len(rows) <= n {
		return strings.Join(rows, " | ")
	}
	return strings.Join(rows[:n], " | ") + fmt.Sprintf(" … (%d more)", len(rows)-n)
}

func parseDerivedSeeds(t *testing.T, spec string) []int {
	t.Helper()
	var out []int
	for _, p := range strings.Split(spec, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			t.Fatalf("bad seed %q: %v", p, err)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		t.Fatal("no seeds given")
	}
	return out
}

// syncBuffer is the logger capture: written by the writer goroutine's
// drop log and read by the test, both under the same mutex.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

// since returns everything written from mark (a byte offset from Len)
// on — the drops of one phase.
func (s *syncBuffer) since(mark int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.b.String()
	if mark > len(all) {
		return all
	}
	return all[mark:]
}
