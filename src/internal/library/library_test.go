package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

func newTestImporter(t *testing.T, parse func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error)) (*Importer, *store.Store) {
	t.Helper()
	return newTestImporterEmit(t, parse, nil)
}

// newTestImporterEmit is newTestImporter with an Emit hook — the way a
// test observes the spectra:* event stream (progress points included).
func newTestImporterEmit(t *testing.T, parse func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error), emit func(event string, data any)) (*Importer, *store.Store) {
	t.Helper()
	return newTestImporterWith(t, Options{Parse: parse, Emit: emit})
}

// newTestImporterN is newTestImporter with the concurrency seam set: the
// importer reads Options.Concurrency once per claim (clamped to
// [1, workerCount]), so n is this test's effective slot count — the same
// lever production wires to the shared budget's live size (budget.Size,
// the "parallel work" setting).
func newTestImporterN(t *testing.T, parse func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error), n int) (*Importer, *store.Store) {
	t.Helper()
	return newTestImporterWith(t, Options{Parse: parse, Concurrency: func() int { return n }})
}

// newTestImporterWith builds an Importer over an in-memory store from the
// test's Options (Parse / Emit / CopyEnabled / Concurrency / ComputeLock
// pass through as given) plus the import-pipeline test defaults.
func newTestImporterWith(t *testing.T, o Options) (*Importer, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "importer.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	o.Store = st
	o.ParserVersion = "test"
	// The test map is seeded as extracted (mapgate_test.go): an import of a
	// map without its CS2 data is refused.
	seedExtractedMap(t, st, testMap)
	// Never the user's real data dir: test matches share the same
	// numeric ids as real ones (Options doc), and copy-on-import must
	// land in the test's own temp dir.
	o.SidecarDir = t.TempDir()
	o.CopyDir = t.TempDir()
	// The encounter build is an analysis FAILURE without render geometry
	// (production wires the window-occluder cache). Tests that do not
	// exercise sight lines get an occluder that blocks nothing.
	if o.EncounterGeometry == nil {
		o.EncounterGeometry = noWallsGeometry
	}
	if o.EncounterMapHash == nil {
		o.EncounterMapHash = noWallsMapHash
	}
	im := New(o)
	t.Cleanup(im.Shutdown) // registered after st.Close → runs first (LIFO)
	pointMatchesDirAt(t, im)
	return im, st
}

// pointMatchesDirAt points the producer's matches-directory seam (matchesDirFunc,
// which the replay analysis publish and the ready gate read) at this importer's
// sidecar root, so an import's analysis stream lands where the import wrote it.
// The ready flip waits on that publish, so every importer under test needs it.
func pointMatchesDirAt(t *testing.T, im *Importer) {
	t.Helper()
	prev := matchesDirFunc
	matchesDirFunc = func() string { return im.sidecarDir }
	t.Cleanup(func() { matchesDirFunc = prev })
}

// noWallsGeometry is the test render geometry: a map with no occluding
// surface, so every sight line is clear and the lease has nothing to release.
func noWallsGeometry(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
	return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
}

// noWallsMapHash is the fixture geometry's content hash (a constant: the
// fixture map has no files).
func noWallsMapHash(string) (string, error) { return "no-walls", nil }

// fakeParse reads the stream (proving it is a valid reader), feeds the
// progress + position sinks the pipeline wired up, and returns a minimal
// ExtractedMatch — WITH the one player and one round that make it a
// VALID extraction (Importer.process rejects a content-less parse: see
// the no-players/no-rounds guard in library.go).
func fakeParse(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
	if _, err := io.ReadAll(r); err != nil {
		return nil, err
	}
	if opts.Progress != nil {
		opts.Progress(1, 1)
	}
	if opts.Positions != nil {
		for i := 0; i < 3; i++ {
			players := []extract.PositionPlayer{{SteamID: 100, X: float32(i), Y: 1, Z: 2}}
			if i%2 == 0 {
				players = append(players, extract.PositionPlayer{SteamID: 200, X: 3, Y: 4, Z: 5})
			}
			if err := opts.Positions.AddFrame(int32(i*64), players); err != nil {
				return nil, err
			}
		}
	}
	return &models.ExtractedMatch{
		Match:   models.Match{Map: testMap, TickRate: 64},
		Voice:   models.VoiceProvenance{Status: models.VoiceAbsent},
		Players: []models.Player{{SteamID: "100", Name: "tester", Side: "ct"}},
		Rounds:  []models.Round{{Number: 1, StartTick: 1, EndTick: 64}},
	}, nil
}

func writeDemo(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write demo: %v", err)
	}
	return path
}

func waitStatus(t *testing.T, st *store.Store, jobID int64, want string) models.Job {
	t.Helper()
	// A watchdog, not a speed limit: an import commits many times, and each
	// commit waits for the disk. The budget is sized for IO SATURATION, not
	// for an idle box: this test runs ~8.8 s isolated, but under a full
	// parallel suite (`make test-full`, every package at once — the run
	// that failed took 70.35 s wall and never reached "done" inside the old
	// 60 s) the disk is saturated by sibling packages (internal/mappack
	// alone ran 926 s in that battery) and a single import's commits queue
	// behind it. 5 minutes clears the measured 60 s+ stall with headroom;
	// a genuine pipeline hang still fails, just later.
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		jobs, err := st.ListJobs()
		if err != nil {
			t.Fatalf("list jobs: %v", err)
		}
		for _, j := range jobs {
			if j.ID == jobID && j.Status == want {
				return j
			}
			// A failed job stays failed, so waiting longer cannot reach want.
			if j.ID == jobID && j.Status == models.JobFailed {
				t.Fatalf("job %d failed while waiting for status %q: %s", jobID, want, j.Error)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %d never reached status %q", jobID, want)
	return models.Job{}
}

// waitJobMatch polls until the job row carries its match link and returns
// it. An import job flips to running at CLAIM time (the worker's
// UpdateJob), but the pipeline creates the match row and writes
// jobs.match_id only after the hash+copy stages — so a JobRunning (or a
// cancel-announced JobCancelled, which Cancel writes synchronously)
// snapshot can read match_id = 0. Snapshotting MatchID off such a row and
// feeding it to GetMatch yields a spurious "not found" — ErrNotFound's
// message (reworded 2026-11-15, store-A). Only for
// jobs whose pipeline reaches CreateMatchRow (a claimed import or
// reprocess): a dequeued queued import never links a row by design.
func waitJobMatch(t *testing.T, st *store.Store, jobID int64) int64 {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		jobs, err := st.ListJobs()
		if err != nil {
			t.Fatalf("list jobs: %v", err)
		}
		for _, j := range jobs {
			if j.ID == jobID && j.MatchID != 0 {
				return j.MatchID
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %d never linked a match row", jobID)
	return 0
}

func TestImportSuccess(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)
	path := writeDemo(t, "ok.dem", "not-really-a-demo")

	ids := im.Enqueue([]string{path})
	if len(ids) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1", len(ids))
	}
	job := waitStatus(t, st, ids[0], models.JobDone)
	if job.MatchID == 0 {
		t.Fatal("job has no match link")
	}
	m, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("get match: %v", err)
	}
	if m.Status != models.StatusReady {
		t.Fatalf("match status = %q, want ready", m.Status)
	}
	if m.ParserVersion != "test" {
		t.Fatalf("parser version = %q, want test", m.ParserVersion)
	}
}

// TestImportAnalyzeEmitsAnalysisDoneAfterPublish pins the import path's
// completion signal (owner ruling 2026-12-14): a reprocess of the match open
// in a kept-alive Replay must reach that view, and the ONLY event that drops
// its whole-session event-document memo is spectra:analysis-done — the job-done
// and library-changed events every job emits reach only the analysis stream.
// The pipeline therefore announces completion itself, and it must do so AFTER
// PublishAnalysis has rewritten the replay documents: the emit-time read of
// meta.json is that ordering pin (before the publish the match reads pending),
// and the exact event count pins one announcement per analysis pass. The JSON
// assertion pins the payload shape the single frontend listener reads — the
// same one main's AnalysisDoneEvent (analyticservice.go) carries for a
// background recompute.
func TestImportAnalyzeEmitsAnalysisDoneAfterPublish(t *testing.T) {
	type emission struct {
		ev     AnalysisDoneEvent
		stream string // meta.json's analysis state, read AT emit time
	}
	var mu sync.Mutex
	var seen []emission
	// Declared before the hook (which is only ever called once a job runs), so
	// the emit-time read can resolve this importer's sidecar directory.
	var im *Importer
	var st *store.Store
	im, st = newTestImporterEmit(t, fakeParse, func(name string, data any) {
		if name != EventAnalysisDone {
			return
		}
		got := emission{stream: "absent"}
		if ev, ok := data.(AnalysisDoneEvent); ok {
			got.ev = ev
			meta, err := sidecar.ReadMeta(analysisStreamDir(ev.MatchID))
			if err == nil && meta.Analysis != nil {
				got.stream = meta.Analysis.State
			}
		} else {
			got.stream = "wrong-payload-type"
		}
		mu.Lock()
		seen = append(seen, got)
		mu.Unlock()
	})
	// The producer resolves a match's sidecar through its own matches-directory
	// seam (replayanalysis.go matchesDirFunc), which otherwise points at the real
	// data dir; point it at THIS importer's sidecar root so the publish lands on
	// the documents the job just wrote (and the emit-time read above sees them).
	prevMatches := matchesDirFunc
	matchesDirFunc = func() string { return im.sidecarDir }
	t.Cleanup(func() { matchesDirFunc = prevMatches })

	jobID := im.Enqueue([]string{writeDemo(t, "analysisdone.dem", strings.Repeat("demo-bytes ", 64))})[0]
	waitStatus(t, st, jobID, models.JobDone)
	matchID := jobByID(t, st, jobID).MatchID
	if matchID == 0 {
		t.Fatal("import job has no match link")
	}

	reID, err := im.Reprocess(matchID)
	if err != nil {
		t.Fatalf("Reprocess: %v", err)
	}
	waitStatus(t, st, reID, models.JobDone)

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("analysis-done events = %d (import + reprocess), want exactly 2", len(seen))
	}
	for i, got := range seen {
		if got.ev.MatchID != matchID {
			t.Errorf("event %d matchId = %d, want the analyzed match %d", i, got.ev.MatchID, matchID)
		}
		if got.ev.Error != "" {
			t.Errorf("event %d error = %q, want \"\" (both passes succeed)", i, got.ev.Error)
		}
		if got.stream != sidecar.AnalysisCurrent {
			t.Errorf("event %d emitted while the replay stream read %q, want it published first (%q)",
				i, got.stream, sidecar.AnalysisCurrent)
		}
		payload, err := json.Marshal(got.ev)
		if err != nil {
			t.Fatalf("marshal event %d: %v", i, err)
		}
		want := fmt.Sprintf(`{"matchId":%d,"error":""}`, matchID)
		if string(payload) != want {
			t.Errorf("event %d payload = %s, want %s", i, payload, want)
		}
	}
}

func TestImportDuplicateRejected(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)
	path := writeDemo(t, "dup.dem", "same bytes")

	first := im.Enqueue([]string{path})[0]
	waitStatus(t, st, first, models.JobDone)

	second := im.Enqueue([]string{path})[0]
	job := waitStatus(t, st, second, models.JobFailed)
	if !strings.Contains(job.Error, "already imported (match") {
		t.Fatalf("error = %q, want already-imported message", job.Error)
	}
}

func TestImportInvalidPathFailsImmediately(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)

	ids := im.Enqueue([]string{"/no/such/file.txt"})
	if len(ids) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1 (invalid paths still get a job)", len(ids))
	}
	job := waitStatus(t, st, ids[0], models.JobFailed)
	if !strings.Contains(job.Error, "unsupported file type") {
		t.Fatalf("error = %q, want unsupported-file-type message", job.Error)
	}
}

func TestCancelQueuedJob(t *testing.T) {
	block := make(chan struct{})
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		<-block // hold the worker on the first job
		return &models.ExtractedMatch{}, nil
	}
	im, st := newTestImporter(t, parse)
	defer close(block)

	running := im.Enqueue([]string{writeDemo(t, "a.dem", "a")})[0]
	queued := im.Enqueue([]string{writeDemo(t, "b.dem", "b")})[0]

	// Wait until the first job is claimed, so the second is truly queued.
	waitStatus(t, st, running, models.JobRunning)
	if err := im.Cancel(queued); err != nil {
		t.Fatalf("cancel queued: %v", err)
	}
	if err := im.Cancel(running); err != nil {
		t.Fatalf("cancel running: %v", err)
	}
	waitStatus(t, st, queued, models.JobCancelled)
	waitStatus(t, st, running, models.JobCancelled)
}

func TestReprocessRequiresMatch(t *testing.T) {
	im, _ := newTestImporter(t, fakeParse)
	if _, err := im.Reprocess(999); err == nil {
		t.Fatal("Reprocess of missing match: want error, got nil")
	}
}

// TestImportWritesSidecar proves the pipeline wires the position sink: a
// successful import leaves a readable sidecar (frames fed by fakeParse)
// and mirrors its meta onto the match row.
func TestImportWritesSidecar(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)
	path := writeDemo(t, "sidecar.dem", "fake demo bytes")

	ids := im.Enqueue([]string{path})
	job := waitStatus(t, st, ids[0], models.JobDone)

	dir := filepath.Join(im.sidecarDir, strconv.FormatInt(job.MatchID, 10))
	r, err := sidecar.Open(dir)
	if err != nil {
		t.Fatalf("sidecar.Open after import: %v", err)
	}
	meta := r.Meta()
	if meta.Frames != 3 || meta.TickRate != 64 || meta.SampleRate != sidecar.SampleRate {
		t.Errorf("sidecar meta = %+v, want frames=3 tickRate=64 sample=64", meta)
	}
	if len(meta.Players) != 2 {
		t.Errorf("slot table = %v, want 2 players", meta.Players)
	}
	raw, err := r.ReadRange(0, 0)
	if err != nil {
		t.Fatalf("ReadRange: %v", err)
	}
	if len(raw) == 0 {
		t.Error("sidecar stream is empty")
	}

	m, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.SampleRate != sidecar.SampleRate || m.PositionFrames != 3 {
		t.Errorf("match position columns = %d/%d, want %d/3",
			m.SampleRate, m.PositionFrames, sidecar.SampleRate)
	}
}

// TestImportParseFailureRemovesSidecar asserts a failed parse never leaves
// a half-written sidecar behind.
func TestImportParseFailureRemovesSidecar(t *testing.T) {
	failing := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		if _, err := io.ReadAll(r); err != nil {
			return nil, err
		}
		if opts.Positions != nil {
			if err := opts.Positions.AddFrame(1, []extract.PositionPlayer{{SteamID: 1}}); err != nil {
				return nil, err
			}
		}
		return nil, errors.New("boom")
	}
	im, st := newTestImporter(t, failing)

	ids := im.Enqueue([]string{writeDemo(t, "boom.dem", "x")})
	job := waitStatus(t, st, ids[0], models.JobFailed)
	if !strings.Contains(job.Error, "boom") {
		t.Errorf("job error = %q, want it to contain boom", job.Error)
	}
	dir := filepath.Join(im.sidecarDir, strconv.FormatInt(job.MatchID, 10))
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sidecar dir after failure: stat err = %v, want not-exist", err)
	}
}

// TestImportRunsAnalyzeStage proves the M3 wiring: a successful import
// runs the analytics pass (stage "analyze") and leaves classified rows,
// player rounds and a career rollup behind.
func TestImportRunsAnalyzeStage(t *testing.T) {
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		if _, err := io.ReadAll(r); err != nil {
			return nil, err
		}
		return &models.ExtractedMatch{
			Match: models.Match{Map: testMap, TickRate: 64},
			Voice: models.VoiceProvenance{Status: models.VoiceAbsent},
			Players: []models.Player{
				{SteamID: "1", Name: "one", Side: "ct"},
				{SteamID: "2", Name: "two", Side: "t"},
			},
			PlayerStats: []models.PlayerStats{
				{SteamID: "1", Name: "one", Side: "ct"},
				{SteamID: "2", Name: "two", Side: "t"},
			},
			Rounds: []models.Round{
				{Number: 1, Winner: "ct", EquipCT: 5000, EquipT: 4200, StartTick: 100, EndTick: 7600},
			},
			RoundEconomy: []models.RoundEconomy{
				{Round: 1, Side: "ct", EquipValue: 5000},
				{Round: 1, Side: "t", EquipValue: 4200},
			},
			Events: []models.Event{
				{Tick: 500, Round: 1, Kind: models.EventKill, Attacker: "1", Victim: "2", Distance: 12},
			},
		}, nil
	}
	im, st := newTestImporter(t, parse)
	// The classify rule stores NO round classes without extracted prices
	// (Buy.Ready — never a guessed threshold; production gets them from
	// extraction's own price write). Seed coverage for every item the
	// default loadouts reference, so the analyze stage has real thresholds
	// to classify under; any positive price satisfies coverage — the label
	// this test asserts is positional (round index 0 = pistol), not
	// threshold-derived.
	loadouts := models.DefaultBuyLoadouts()
	prices := map[string]int{}
	for _, pair := range []models.SideLoadouts{loadouts.Force, loadouts.Full} {
		for _, side := range [][]models.LoadoutItem{pair.T, pair.CT} {
			for _, it := range side {
				prices[it.ID] = 1000
			}
		}
	}
	if err := storetest.SetEquipmentPrices(t, st, prices); err != nil {
		t.Fatalf("seeding equipment prices: %v", err)
	}
	ids := im.Enqueue([]string{writeDemo(t, "analyze.dem", "x")})
	job := waitStatus(t, st, ids[0], models.JobDone)
	if job.MatchID == 0 {
		t.Fatal("job has no match link")
	}
	classes, _, err := st.GetRoundClasses(job.MatchID)
	if err != nil || len(classes) != 1 || classes[0].Label != "pistol" {
		t.Fatalf("round classes = %+v, %v, want 1 pistol row", classes, err)
	}
	prs := storetest.PlayerRounds(t, st, job.MatchID, "")
	if len(prs) != 2 {
		t.Fatalf("player rounds = %+v, want 2 rows", prs)
	}
	// A round kill makes the killer's KAST (kill component); the per-round kill
	// count itself is an event-derived metric now, pinned by the metrics tests.
	if !prs[0].KAST && !prs[1].KAST {
		t.Errorf("no kill credited (KAST) in any round: %+v", prs)
	}
	career, err := st.GetCareer("1")
	if err != nil || career.Matches != 1 {
		t.Fatalf("career = %+v, %v, want 1 match after analyze", career, err)
	}
	// Economy rows join classifications (label carried through GetEconomy).
	econ, _, err := st.GetEconomy(job.MatchID)
	if err != nil || len(econ) != 1 || econ[0].Label != "pistol" {
		t.Fatalf("economy = %+v, %v", econ, err)
	}
}

// TestImportUnpublishedAnalysisNeverReady: when the replay analysis stream does not
// publish as current (here the matches directory holds no sidecar, so the publish
// writes nothing), analyze returns nil but the import must not flip the match to
// ready. It fails at the analyze stage with the unpublished-analysis message and the
// match row reads failed, so a reprocess can retry it.
func TestImportUnpublishedAnalysisNeverReady(t *testing.T) {
	im, st := newTestImporter(t, fakeParse)
	prevMatches := matchesDirFunc
	matchesDirFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { matchesDirFunc = prevMatches })

	jobID := im.Enqueue([]string{writeDemo(t, "unpublished.dem", strings.Repeat("demo-bytes ", 64))})[0]
	job := waitStatus(t, st, jobID, models.JobFailed)
	if job.Stage != models.StageAnalyze {
		t.Errorf("job stage = %q, want %q", job.Stage, models.StageAnalyze)
	}
	if !strings.Contains(job.Error, errAnalysisNotPublished.Error()) {
		t.Errorf("job error = %q, want it to name %q", job.Error, errAnalysisNotPublished)
	}
	waitMatchStatus(t, st, job.MatchID, models.StatusFailed)
}

// TestHoldKeepsQueuedJobsWaiting pins the claim hold: while the hold is up no
// queued job is claimed (its parse never starts), and lifting the hold with a
// Wake lets the queue run.
func TestHoldKeepsQueuedJobsWaiting(t *testing.T) {
	var parsed atomic.Int32
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		parsed.Add(1)
		return fakeParse(ctx, r, opts)
	}
	im, st := newTestImporter(t, parse)
	var held atomic.Bool
	held.Store(true)
	im.SetHold(held.Load)

	id := im.Enqueue([]string{writeDemo(t, "held.dem", "held bytes")})[0]
	time.Sleep(150 * time.Millisecond)
	if n := parsed.Load(); n != 0 {
		t.Fatalf("a job was claimed under the hold (%d parses)", n)
	}

	held.Store(false)
	im.SetHold(nil)
	im.Wake()
	waitStatus(t, st, id, models.JobDone)
	if n := parsed.Load(); n != 1 {
		t.Fatalf("parses after the hold lifted = %d, want 1", n)
	}
}
