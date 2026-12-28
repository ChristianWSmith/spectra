package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/adrg/xdg"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The writer-contention probe's constants: the demo it imports, the load it
// applies, and the bounds that keep it a measurement, not a soak test. The
// budget is checked BETWEEN rounds, so a slow round is measured to its end
// and never started again — the test finishes in minutes on a loaded machine
// (several agents share the box).
const (
	probeDemo       = "../../../golden/de_cache.dem.zst"
	probeReaders    = 8
	probeMaxRounds  = 4
	probeLoadBudget = 90 * time.Second
	// probeMaxSamples caps the recorded read latencies: eight readers can
	// take hundreds of thousands of samples in the budget, and sorting
	// more than this buys no better percentile.
	probeMaxSamples = 500_000
)

// probeLatency is the read-latency distribution of the load phase, in
// milliseconds, over every batched value read the readers issued.
type probeLatency struct {
	Samples int     `json:"samples"`
	P50     float64 `json:"p50"`
	P95     float64 `json:"p95"`
	P99     float64 `json:"p99"`
	Max     float64 `json:"max"`
}

// probePool is the write handle's pool statistics at one sample point.
type probePool struct {
	OpenConnections int     `json:"openConnections"`
	InUse           int     `json:"inUse"`
	Idle            int     `json:"idle"`
	WaitCount       int64   `json:"waitCount"`
	WaitDurationMs  float64 `json:"waitDurationMs"`
}

// probePoolDelta is what the load phase itself cost the pool: the wait
// count and wait duration accumulated between the sample before the readers
// started and the sample after they stopped.
type probePoolDelta struct {
	WaitCount      int64   `json:"waitCount"`
	WaitDurationMs float64 `json:"waitDurationMs"`
}

// probeReport is the JSON the probe records — the baseline every later
// write-back phase compares against.
type probeReport struct {
	Probe             string         `json:"probe"`
	Demo              string         `json:"demo"`
	Matches           int            `json:"matches"`
	Metrics           int            `json:"metrics"`
	Readers           int            `json:"readers"`
	Rounds            int            `json:"rounds"`
	Reads             int64          `json:"reads"`
	ReadUnit          string         `json:"readUnit"`
	MetricErrors      int64          `json:"metricErrors"`
	ReadLatencyMs     probeLatency   `json:"readLatencyMs"`
	WriterPool        probePool      `json:"writerPool"`
	WriterPoolDelta   probePoolDelta `json:"writerPoolDelta"`
	ComputeLoopWallMs float64        `json:"computeLoopWallMs"`
	ComputePassMs     []float64      `json:"computePassMs"`
	ImportSeconds     float64        `json:"importSeconds"`
	LoadSeconds       float64        `json:"loadSeconds"`
}

// TestContentionProbe measures the contention on the store's single write
// handle: one goroutine re-runs the import's analyze pass
// (analytics.ComputeContextDeferCareer) for every match in turn while
// probeReaders reader goroutines loop GetMetricValuesForMatchBatch over
// every enabled match-grain builtin metric for every match — one metric id
// per call, so the loop yields a latency distribution instead of a single
// multi-minute batch sample. Between rounds a no-op-shaped rules save
// (SetConfig writing the current config back) runs, and the match's own
// status written back beside it (SetMatchStatus) marks the stored values
// behind, so every round computes again.
//
// It is a measurement harness, not a correctness check: skipped under
// -short, bounded in wall time, and its numbers are reported as JSON —
// to the file $SPECTRA_PROBE_OUT names, or to the test log when the
// variable is unset.
//
// The probe lives in this package's external test because the pool
// statistics come from WriterPoolStats (export_test.go), which only this
// package's test binary compiles: a helper reachable solely from tests may
// not sit in a production file (the dead-code scan fails on test-only
// declarations), and no other package can see an export_test.go at all.
func TestContentionProbe(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the writer-contention probe in -short mode")
	}
	if skip, reason := probeDemoSkip(probeDemo); skip {
		t.Skip(reason)
	}
	demo, err := filepath.Abs(probeDemo)
	if err != nil {
		t.Fatalf("abs golden demo: %v", err)
	}

	// Sidecars land in the data dir (data.MatchesDir reads XDG_DATA_HOME
	// once at process start): point it at a temp dir for this test only.
	// Cleanups run LIFO, so the env is restored before xdg re-reads it.
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	xdg.Reload()

	st, err := store.Open(filepath.Join(t.TempDir(), "contention.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedProbeMap(t, st, "de_cache") // the import refuses a map without extracted data

	// The golden demo through the real importer, with the sight-line
	// geometry stubbed to empty walls (the same seam the sidecar route
	// test uses): the import's analyze pass then builds its encounter
	// windows and publishes the analysis stream without touching the
	// installed map assets.
	im := library.New(library.Options{
		Store:         st,
		Parse:         extract.Parse,
		ParserVersion: "probe",
		CopyDir:       t.TempDir(),
		EncounterGeometry: func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
			return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
		},
		EncounterMapHash: func(string) (string, error) { return "no-walls", nil },
	})
	t.Cleanup(im.Shutdown)

	importStart := time.Now()
	jobIDs := im.Enqueue([]string{demo})
	if len(jobIDs) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1", len(jobIDs))
	}
	job := waitProbeImport(t, st, jobIDs[0])
	if job.MatchID == 0 {
		t.Fatalf("import job %d linked no match", jobIDs[0])
	}
	importSeconds := time.Since(importStart).Seconds()
	matchID := job.MatchID
	t.Logf("imported %s in %.1fs (match %d)", filepath.Base(demo), importSeconds, matchID)

	// The load's read path: the read gate computes a missing or behind unit
	// when a read asks for it, so a read under load is both a read on the
	// write handle and (while values are behind) a store through it.
	metrics.InstallReadGate(st)
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}

	// Every enabled builtin metric the match-grain batch serves.
	rows, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	var metricIDs []int64
	for _, m := range rows {
		if m.Origin == "builtin" && m.Enabled && m.Scope == "match" {
			metricIDs = append(metricIDs, m.ID)
		}
	}
	if len(metricIDs) == 0 {
		t.Fatal("no enabled match-grain builtin metric to read")
	}

	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	cfg := analytics.ConfigFrom(in.Config, in.Buy, 0)
	fps, err := analytics.LiveFingerprintsByRate(st, in)
	if err != nil {
		t.Fatalf("LiveFingerprintsByRate: %v", err)
	}
	match, err := st.GetMatch(matchID)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	matchIDs := []int64{matchID}

	// ---- the load phase ----
	poolBefore := probePoolOf(st.WriterPoolStats())
	var (
		stop  = make(chan struct{})
		wg    sync.WaitGroup
		lats  = make([][]time.Duration, probeReaders)
		reads = make([]int64, probeReaders)
		mErrs = make([]int64, probeReaders)
	)
	for i := 0; i < probeReaders; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// One batched read per (match, metric) pair: a batch carrying
			// every metric at once is a single multi-minute sample, so the
			// loop walks every enabled builtin metric for every match
			// instead — still GetMetricValuesForMatchBatch, but with a
			// latency distribution a percentile can be taken over. Each
			// reader starts at a different point in the list, so the
			// readers do not all pile onto the same unit's single-flight.
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, mid := range matchIDs {
					for j := range metricIDs {
						id := metricIDs[(i+j)%len(metricIDs)]
						start := time.Now()
						res, err := st.GetMetricValuesForMatchBatch(mid, []int64{id})
						if err != nil {
							continue // the batch itself failed; per-metric failures below
						}
						elapsed := time.Since(start)
						if len(lats[i]) < probeMaxSamples {
							lats[i] = append(lats[i], elapsed)
						}
						reads[i]++
						for _, r := range res {
							if r.Error != "" {
								mErrs[i]++
							}
						}
					}
				}
			}
		}(i)
	}

	loadStart := time.Now()
	rounds := 0
	var passMs []float64
	for rounds < probeMaxRounds && time.Since(loadStart) < probeLoadBudget {
		rounds++
		// The no-op-shaped rules save: the current rules written back.
		// NOTE: with identical rules this publishes identical
		// fingerprints, so publishFingerprintsTx bumps nothing — on its
		// own it does NOT push stored values behind (the service layer
		// even short-circuits an identical save). The mark that does is
		// the match's own status written back beside it.
		if _, _, err := st.SetConfig(in.Config, in.Loadouts, fps); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("round %d SetConfig: %v", rounds, err)
		}
		// The mark: SetMatchStatus runs markMatchWritesBehind over the
		// match's data tables (and markMatchMapBehind), so every metric
		// touching them goes behind for this match and its players —
		// which is what makes each round's reads compute again. The
		// status written is the one the row already holds.
		if err := st.SetMatchStatus(matchID, match.Status, match.Error); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("round %d SetMatchStatus: %v", rounds, err)
		}
		passStart := time.Now()
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, matchID, cfg, nil); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("round %d ComputeContextDeferCareer: %v", rounds, err)
		}
		passMs = append(passMs, float64(time.Since(passStart).Microseconds())/1000)
	}
	loadWall := time.Since(loadStart)
	close(stop)
	wg.Wait()

	poolAfter := probePoolOf(st.WriterPoolStats())

	// ---- report ----
	var all []time.Duration
	var totalReads, totalMErrs int64
	for i := range lats {
		all = append(all, lats[i]...)
		totalReads += reads[i]
		totalMErrs += mErrs[i]
	}
	sort.Slice(all, func(a, b int) bool { return all[a] < all[b] })
	rep := probeReport{
		Probe:         "contention",
		Demo:          filepath.Base(demo),
		Matches:       len(matchIDs),
		Metrics:       len(metricIDs),
		Readers:       probeReaders,
		Rounds:        rounds,
		Reads:         totalReads,
		ReadUnit:      "one metric id per GetMetricValuesForMatchBatch call",
		MetricErrors:  totalMErrs,
		ReadLatencyMs: probeLatencyOf(all),
		WriterPool:    poolAfter,
		WriterPoolDelta: probePoolDelta{
			WaitCount:      poolAfter.WaitCount - poolBefore.WaitCount,
			WaitDurationMs: poolAfter.WaitDurationMs - poolBefore.WaitDurationMs,
		},
		ComputeLoopWallMs: float64(loadWall.Microseconds()) / 1000,
		ComputePassMs:     passMs,
		ImportSeconds:     importSeconds,
		LoadSeconds:       float64(loadWall.Microseconds()) / 1000,
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		t.Fatalf("marshal probe report: %v", err)
	}
	if out := os.Getenv("SPECTRA_PROBE_OUT"); out != "" {
		if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil { //nolint:gosec // the caller names the probe output file
			t.Fatalf("write %s: %v", out, err)
		}
		t.Logf("probe report written to %s", out)
	} else {
		t.Logf("%s", data)
	}
	t.Logf("probe: %d reads over %d rounds in %.1fs, p50/p95/p99 = %.1f/%.1f/%.1f ms, pool waits +%d / +%.1f ms",
		totalReads, rounds, loadWall.Seconds(),
		rep.ReadLatencyMs.P50, rep.ReadLatencyMs.P95, rep.ReadLatencyMs.P99,
		rep.WriterPoolDelta.WaitCount, rep.WriterPoolDelta.WaitDurationMs)
}

// probeDemoSkip reports whether the golden demo at path is unusable (absent
// or an un-smudged Git LFS pointer — a pointer is a few hundred bytes of
// ASCII where the demo is hundreds of megabytes), with the reason to skip on.
func probeDemoSkip(path string) (bool, string) {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return true, "golden demo missing (shallow clone or LFS not pulled)"
		}
		return true, "stat golden demo: " + err.Error()
	}
	if fi.Size() < 4096 {
		return true, "golden demo is missing or a Git LFS pointer (run git lfs pull)"
	}
	return false, ""
}

// waitProbeImport polls the import job until it is done or failed, and fails
// the test on a failed import.
func waitProbeImport(t *testing.T, st *store.Store, jobID int64) models.Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		jobs, err := st.ListJobs()
		if err != nil {
			t.Fatalf("list jobs: %v", err)
		}
		for _, j := range jobs {
			if j.ID != jobID {
				continue
			}
			switch j.Status {
			case models.JobDone:
				return j
			case models.JobFailed:
				t.Fatalf("golden import failed: %s", j.Error)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("import job %d did not finish", jobID)
	return models.Job{}
}

// probePoolOf projects sql.DBStats onto the recorded pool shape.
func probePoolOf(s sql.DBStats) probePool {
	return probePool{
		OpenConnections: s.OpenConnections,
		InUse:           s.InUse,
		Idle:            s.Idle,
		WaitCount:       s.WaitCount,
		WaitDurationMs:  float64(s.WaitDuration.Microseconds()) / 1000,
	}
}

// probeLatencyOf turns sorted latencies into the reported percentiles.
func probeLatencyOf(sorted []time.Duration) probeLatency {
	lat := probeLatency{Samples: len(sorted)}
	if len(sorted) == 0 {
		return lat
	}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	lat.P50 = ms(probePercentile(sorted, 50))
	lat.P95 = ms(probePercentile(sorted, 95))
	lat.P99 = ms(probePercentile(sorted, 99))
	lat.Max = ms(sorted[len(sorted)-1])
	return lat
}

// probePercentile is the nearest-rank percentile of a sorted sample.
func probePercentile(sorted []time.Duration, p float64) time.Duration {
	i := int(math.Ceil(p / 100 * float64(len(sorted))))
	if i < 1 {
		i = 1
	}
	if i > len(sorted) {
		i = len(sorted)
	}
	return sorted[i-1]
}

// seedProbeMap makes a map count as extracted for the import gate (library.MapComplete): its
// pack row, its tile index and its render geometry, in the test's own data folder.
func seedProbeMap(t *testing.T, st *store.Store, name string) {
	t.Helper()
	pack := models.MapPack{Map: name, Radar: `{"width":1024,"height":1024}`, Sites: "{}", Spawns: "{}", Source: "{}"}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{Packs: []store.MapPackWrite{{Pack: pack}}}); err != nil {
		t.Fatalf("seed map pack: %v", err)
	}
	for _, f := range []string{
		filepath.Join(data.MapsDir(), name, "tiles", "default", "index.json"),
		filepath.Join(data.RenderGeometryDir(), name+".render"),
	} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatalf("seed map data: %v", err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatalf("seed map data: %v", err)
		}
	}
}
