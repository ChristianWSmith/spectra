// Package library is the presentation-free import pipeline: a bounded
// pool of worker goroutines that hash, dedupe (sha256), optionally copy
// the raw demo into the app's managed demo dir (copy-on-import, the
// default — the source file may later move or vanish; the copy_on_import
// pref skips it, see Options.CopyEnabled), decompress (.dem.zst,
// streamed — never to a temp file) and parse demos via internal/extract,
// persisting through internal/store. Jobs are claimed strictly FIFO and
// run concurrently up to the shared work-token budget's size
// (Options.Concurrency reads budget.Size live in production — the
// machine-level "parallel work" setting, so a resize applies to jobs
// already queued; nil ⇒ 1 sequential for a construction site with no
// budget wired) — and every claimed job additionally takes ONE
// machine-wide work token from internal/budget for its whole body (see
// worker), so imports share the machine with asset extraction and
// background recomputes instead of stacking on top of them. Progress and
// terminal transitions are announced as Wails events (spectra:job-progress /
// spectra:job-done / spectra:library-changed) through an injected Emit
// hook; originals are never written. The same package owns import-dir
// discovery (Scan, DefaultDemoDirs, RemoveDemoFile) for the Library's
// not-yet-imported list.
package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/commseg"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Job kinds (jobs.kind).
const (
	jobKindImport    = "import"
	jobKindReprocess = "reprocess"
)

// Event names emitted to the frontend.
const (
	EventJobProgress    = "spectra:job-progress"
	EventJobDone        = "spectra:job-done"
	EventLibraryChanged = "spectra:library-changed"
	// EventAnalysisDone is ONE match's analysis completion ({matchId, error}) —
	// the same signal the background recompute runner emits (analyticservice.go
	// eventAnalysisDone / AnalysisDoneEvent; the two payloads must keep the
	// same shape, one listener reads both). The import's analyze pass emits it
	// after PublishAnalysis rewrites the replay documents: the frontend's
	// analysis-done listener is what drops Replay's whole-session event-document
	// memo, and spectra:library-changed (which every job also emits) reaches
	// only the analysis stream — without this, a reprocess of the OPEN match
	// would leave its Replay on pre-reparse rows/events/chat/sounds until the
	// component is destroyed. The matchId is the listener's guard: an import of
	// another match refreshes nothing.
	EventAnalysisDone = "spectra:analysis-done"
	// EventScanProgress is one import-dir scan's progress (scan.go). It is
	// deliberately NOT spectra:job-progress: that payload keys a jobId into
	// the frontend's job store (services.js jobProgress map) and a scan is
	// not a job — it has no jobId and never writes a jobs row (the same
	// rule as mappackservice.go's spectra:asset-progress).
	EventScanProgress = "spectra:scan-progress"
)

// progressMinInterval throttles byte-progress updates to at most one per
// 100 ms (per stage — the first tick of a stage always goes through, so
// even a fast stage reports a determinate point). Stage transitions are
// emitted separately and never throttled.
const progressMinInterval = 100 * time.Millisecond

// Job-wide progress: a stage's point is its own 0..1 fraction (bytes read,
// analytics steps), and the progressReporter maps it into the stage's range on
// the one job bar (models.StageRanges). The bar never moves backward and never
// reaches 1 before the job is done. Stages with no point of their own (build,
// analyze_wait) hold their range's start until the next stage begins.

// errShuttingDown is the refusal Reprocess surfaces once Shutdown has
// begun: no worker will ever claim anything new, so a job created now
// would sit queued forever without it. It reaches errText verbatim, so it
// speaks the user's domain (reworded 2026-11-15, store-A).
var errShuttingDown = errors.New("the importer is shutting down — try again once it finishes")

// shuttingDownErr is the jobs.error text for such a job (user-facing —
// it lands in the Library's "recent import problems" list).
const shuttingDownErr = "importer is shutting down"

// byteFrac maps consumed bytes of total into 0..1 (clamped). ok is false
// when there is no determinate denominator — an empty or unknown size
// yields no progress point rather than a fabricated one.
func byteFrac(consumed, total int64) (float64, bool) {
	if total <= 0 {
		return 0, false
	}
	f := float64(consumed) / float64(total)
	if f < 0 {
		return 0, true
	}
	if f > 1 {
		return 1, true
	}
	return f, true
}

// countingReader reports the running byte total to onRead after every
// Read — the ONE byte-progress source for hash, copy and parse. It wraps
// the FILE reader (before zstd), so for a compressed demo the count is
// the compressed bytes pulled so far ÷ the file size: demoinfocs pulls
// from its reader as it parses, which makes bytes-consumed a monotone,
// honest proxy for parse progress (frame totals are unknowable mid-parse
// for CS2 — see extract.ParseOptions.Progress).
type countingReader struct {
	r      io.Reader
	read   int64 // running total
	onRead func(consumed int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.read += int64(n)
		if c.onRead != nil {
			c.onRead(c.read)
		}
	}
	return n, err
}

// progressReporter serializes one job's progress points onto the job-wide
// bar. Each point is a stage's own 0..1 fraction, mapped through plan (the
// stage ranges of this job, models.StageRanges). The mapped value is clamped
// monotone for the whole job, so the bar never walks back, and it stays below
// models.JobCeiling until the job's done event writes 1. Points are written to
// the jobs row (store.UpdateJobProgress only touches a running job, so a point
// racing a Cancel cannot resurrect it) and announced as spectra:job-progress.
//
// Every write runs under mu, so the writes of one job leave in the order they
// were decided, including a trailing write fired by the throttle's timer.
type progressReporter struct {
	mu        sync.Mutex
	im        *Importer
	jobID     int64
	matchID   int64 // 0 until the import's match row exists (setMatch)
	plan      map[string]models.StageRange
	lastNano  int64
	lastPct   float64 // the job-wide point: monotone for the whole job
	tickStage string  // stage a byte tick was last emitted for
	// interval overrides progressMinInterval (a test seam); zero means the default.
	interval time.Duration
	// trailing is the latest byte point the throttle dropped. It is written
	// once the interval has passed (trailTimer), or ahead of the next stage
	// write, so the bar always lands on the true latest point of a stage.
	trailing   bool
	trailStage string
	trailFrac  float64
	trailTimer *time.Timer
	closed     bool
}

// setPlan installs the stage layout for this job: copies says whether the
// job copies its demo. A reprocess decides that after hashing, so its plan is
// re-normalized then; the job-wide point stays monotone across the change.
func (r *progressReporter) setPlan(copies bool) {
	r.mu.Lock()
	r.plan = models.StageRanges(copies)
	r.mu.Unlock()
}

// setMatch records the match id once the import's match row exists, so every
// later write carries it. The job id stays the row key.
func (r *progressReporter) setMatch(matchID int64) {
	r.mu.Lock()
	r.matchID = matchID
	r.mu.Unlock()
}

// mapPoint maps a stage's own point onto the job-wide bar and returns the
// monotone job-wide point. A stage missing from the plan (it does not run in
// this job) contributes no movement. Callers hold r.mu.
func (r *progressReporter) mapPoint(stage string, frac float64) float64 {
	if rng, ok := r.plan[stage]; ok {
		if frac < 0 {
			frac = 0
		} else if frac > 1 {
			frac = 1
		}
		if pct := rng.Lo + frac*(rng.Hi-rng.Lo); pct > r.lastPct {
			r.lastPct = pct
		}
	}
	return r.lastPct
}

// throttle is the byte-tick interval in force for this reporter.
func (r *progressReporter) throttle() time.Duration {
	if r.interval > 0 {
		return r.interval
	}
	return progressMinInterval
}

// write maps and writes one point. Callers hold r.mu.
func (r *progressReporter) write(stage string, frac float64) {
	pct := r.mapPoint(stage, frac)
	r.im.writeProgress(r.jobID, r.matchID, stage, pct, clampUnit(frac))
}

// flushTrailingLocked writes the dropped byte point, if one is waiting, ahead
// of a newer write, so a stage never ends short of its last sampled point.
// Callers hold r.mu.
func (r *progressReporter) flushTrailingLocked() {
	if !r.trailing {
		return
	}
	r.trailing = false
	r.write(r.trailStage, r.trailFrac)
}

// emit records a stage transition (or a forced point) at the stage's own frac.
func (r *progressReporter) emit(stage string, frac float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushTrailingLocked()
	r.lastNano = time.Now().UnixNano()
	r.write(stage, frac)
}

// progress is the analyze pass's fraction callback. Intermediate fractions take
// the byte ticks' time throttle (tick); the stage's start (0) and final (1)
// points always go through, so the bar starts and lands exactly.
func (r *progressReporter) progress(stage string, frac float64) {
	if frac <= 0 || frac >= 1 {
		r.emit(stage, frac)
		return
	}
	r.tick(stage, frac)
}

// tick records a byte-derived point, throttled per stage (the first tick
// of a stage is not). A dropped tick is kept as the trailing point and armed
// for a write once the interval has passed.
func (r *progressReporter) tick(stage string, frac float64) {
	now := time.Now().UnixNano()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tickStage == stage && now-r.lastNano < int64(r.throttle()) {
		if !r.closed {
			r.trailing, r.trailStage, r.trailFrac = true, stage, frac
			r.armTrailLocked(now)
		}
		return
	}
	r.trailing = false
	r.tickStage = stage
	r.lastNano = now
	r.write(stage, frac)
}

// armTrailLocked starts the trailing write's timer when none is pending: it
// fires when the interval since the last write has passed. Callers hold r.mu.
func (r *progressReporter) armTrailLocked(now int64) {
	if r.trailTimer != nil {
		return
	}
	wait := time.Duration(r.lastNano + int64(r.throttle()) - now)
	if wait < 0 {
		wait = 0
	}
	r.trailTimer = time.AfterFunc(wait, r.fireTrailing)
}

// fireTrailing is the trailing timer's body: it writes the waiting point, if a
// later write has not already taken it.
func (r *progressReporter) fireTrailing() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trailTimer = nil
	if !r.trailing || r.closed {
		return
	}
	r.trailing = false
	r.lastNano = time.Now().UnixNano()
	r.write(r.trailStage, r.trailFrac)
}

// close ends the reporter with its job: a waiting trailing point is dropped
// and no timer fires after it, so no progress event follows the job's end.
func (r *progressReporter) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.trailing = false
	if r.trailTimer != nil {
		r.trailTimer.Stop()
		r.trailTimer = nil
	}
}

// clampUnit clamps a stage-local point to 0..1.
func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// writeProgress stamps the jobs row and announces the point: pct is the
// monotone job-wide point, stagePoint the stage's own 0..1 point (the bar the
// pill draws for that phase).
func (im *Importer) writeProgress(jobID, matchID int64, stage string, pct, stagePoint float64) {
	_ = im.st.UpdateJobProgress(jobID, stage, pct)
	im.emitEvent(EventJobProgress, JobProgressEvent{JobID: jobID, Stage: stage, Progress: pct, StagePoint: stagePoint, MatchID: matchID})
}

// zstdMagic is the 4-byte zstd frame magic number (RFC 8878): 28 b5 2f fd.
var zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}

// JobProgressEvent is the payload of spectra:job-progress. Progress is
// the job-wide 0..1 point (models.Job — NOT per-stage): 0 means
// "indeterminate" and the UI draws a moving bar for it, never 0%.
// Stage names the pipeline step (models stage constants) and is what the
// chip labels the bar with. StagePoint is the stage's own 0..1 point: it
// restarts at 0 at each phase start, so a per-phase bar fills once per phase.
// Stages with no point of their own send 0.
type JobProgressEvent struct {
	JobID      int64   `json:"jobId"`
	Stage      string  `json:"stage"`
	Progress   float64 `json:"progress"`
	StagePoint float64 `json:"stagePoint"`
	MatchID    int64   `json:"matchId"`
}

// JobDoneEvent is the payload of spectra:job-done. Status is done, failed
// or cancelled; Error is "" unless non-empty.
type JobDoneEvent struct {
	JobID   int64  `json:"jobId"`
	MatchID int64  `json:"matchId"`
	Status  string `json:"status"`
	Error   string `json:"error"`
}

// LibraryChangedEvent is the (empty) payload of spectra:library-changed:
// any view backed by the matches/jobs tables should refetch.
type LibraryChangedEvent struct{}

// AnalysisDoneEvent is the payload of spectra:analysis-done — one analysis
// pass's outcome for ONE match (Error "" on success). It mirrors main's
// AnalysisDoneEvent (analyticservice.go), whose runner emits the same event
// for a background recompute; the JSON shape is the contract with the single
// frontend listener (services.js cache flush, Replay.svelte's matchId-scoped
// refresh), so the two structs must stay identical.
type AnalysisDoneEvent struct {
	MatchID int64  `json:"matchId"`
	Error   string `json:"error"`
}

// Options configures an Importer. Parse is the extraction entry point
// (normally extract.Parse); Emit receives event name + payload and may be
// nil; ParserVersion is stamped onto extracted matches; SidecarDir is the
// root that holds one position-sidecar directory per match (<root>/<id>),
// defaulting to data.MatchesDir() when empty; CopyDir is where raw demos
// are copied when copy-on-import runs (<copyDir>/<sha256>.dem[.zst]),
// defaulting to data.DemosDir() when empty (tests point both at temp dirs
// so they never touch the user's real data). CopyEnabled is the
// copy-on-import setting read ONCE PER JOB at process time (so a Settings
// toggle applies to jobs already queued); nil ⇒ copy — the default every
// construction site without a pref gets. Concurrency is the admission
// bound read ONCE PER CLAIM (never at Enqueue/Reprocess — a Settings
// change applies to jobs already queued), clamped to [1, workerCount];
// production wires budget.Size — the LIVE size of the shared work-token
// budget (the "parallel work" setting), so a resize applies to queued
// jobs too and admission can never disagree with the token pool; nil ⇒ 1
// (strictly sequential — the fallback for a construction site with no
// budget wired). ComputeLock
// serializes this importer's analytics pass against
// every other analytics.ComputeContextDeferCareer in the process — main wires ONE lock
// into the importer and AnalyticsService's background recompute (rationale
// in im.analyze); nil ⇒ a private lock (Computes still serialize within
// this importer; only the cross-service sharing needs wiring). Budget
// is the machine-wide work-token pool every claimed job draws ONE
// token from for its whole body (internal/budget — taken BEFORE the
// compute lock, never after); nil ⇒ unbudgeted (the no-op every test
// constructs; production wires ONE shared budget from main).
type Options struct {
	Store         *store.Store
	Parse         func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error)
	Emit          func(event string, data any)
	ParserVersion string
	SidecarDir    string
	CopyDir       string
	CopyEnabled   func() bool
	Concurrency   func() int
	ComputeLock   *sync.Mutex
	Budget        *budget.Budget
	// EncounterGeometry supplies the sight-line geometry the EncounterBuild
	// derivation leases during analysis (encbuild.EncounterSource). The import
	// itself builds no windows: it stores the analysis sidecar, and analysis
	// builds from it. A missing map geometry fails that match's analysis.
	EncounterGeometry encbuild.EncounterGeometry
	// EncounterMapHash is the content hash of a map's geometry the EncounterBuild
	// stamp folds in (encbuild.EncounterSource.MapHash). Nil fails the build.
	EncounterMapHash func(mapName string) (string, error)
	// AfterImport, when set, is called with the match id after the job's
	// analyze pass and the ready status, before the job is marked done. It
	// must not block: the profile-picture fetch (internal/avatars) only
	// queues the match. A nil hook is a no-op.
	AfterImport func(matchID int64)
}

// queueItem is one unit of work for the worker.
type queueItem struct {
	jobID   int64
	kind    string
	path    string
	matchID int64 // reprocess only; 0 for import
	// prior is the match row's state before Reprocess queued it (reprocess only): a
	// refused reprocess puts the row back to it, since the claim has dropped pending.
	prior matchLifecycle
}

// matchLifecycle is a match row's lifecycle state as it stood BEFORE
// Reprocess flipped it to "queued" (the visible wait). A dequeue, or a
// queued job the worker never claims, puts the row back exactly as it
// was — the artificial flip must never outlive the job that caused it.
type matchLifecycle struct {
	status string
	errMsg string
}

// workerCount is the worker-pool size: the machine's work-token count
// (budget.MachineTokens — THE thread ladder, documented there: rung 1
// is Go's execution parallelism GOMAXPROCS(0), container-quota aware;
// rung 3, the single-threaded floor, is that helper's n < 1 guard).
// Evaluated once at package init so the pool size is stable for the
// process's life. The admission bound is clamped to [1, workerCount]
// (concurrencyLimit), so the goroutine count and the admission bound
// can never disagree: the pool is sized for the MOST the bound may
// ask, and a bound of 1 simply parks all but one worker. The pool is
// the CEILING — the machine's parallelism — while how many jobs actually
// run is the shared token budget's size (budget.Size in production, the
// "parallel work" setting), so the goroutines and the tokens can never
// disagree either.
var workerCount = budget.MachineTokens()

// Importer owns the pool of background worker goroutines plus the
// per-job cancellation contexts. Create with New; call Shutdown before
// closing the store.
type Importer struct {
	st                *store.Store
	parse             func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error)
	emit              func(event string, data any)
	parserVersion     string
	sidecarDir        string
	copyDir           string
	copyEnabled       func() bool                // nil ⇒ copy (the default)
	concurrency       func() int                 // nil ⇒ 1 (sequential; see Options.Concurrency)
	computeLock       *sync.Mutex                // nil ⇒ a private lock (see im.analyze)
	budget            *budget.Budget             // nil ⇒ unbudgeted (see Options.Budget)
	afterImport       func(matchID int64)        // nil ⇒ no background step (see Options.AfterImport)
	encounterGeometry encbuild.EncounterGeometry // nil ⇒ an encounter build fails for the match
	encounterMapHash  func(string) (string, error)

	mu        sync.Mutex
	cond      *sync.Cond  // workers wait for work AND a free slot
	hold      func() bool // SetHold: true = claim nothing (a CS2 data read runs); nil = never
	queue     []queueItem
	queued    map[int64]queueItem // jobs sitting in queue (for Cancel): kind+matchID
	cancels   map[int64]context.CancelFunc
	cancelled map[int64]bool           // Cancel() seen but not yet consumed by the worker
	pending   map[int64]matchLifecycle // match rows Reprocess queued: prior state (key = matchID)
	ownRows   map[int64]bool           // import jobs that created their match row and have not ended (key = jobID, value = the job also made the managed copy)
	stopping  bool                     // Shutdown started: claims are refused
	running   int                      // jobs holding a concurrency slot (claimed → body done)
	sha       *shaGate                 // per-hash admission (shagate.go): an import holds its raw and content sha
	// claims: content sha -> match id of an import that passed the duplicate
	// check and has not ended. Its identity row is written only at the end of
	// the parse, so the claim is what refuses a second copy of the same demo
	// meanwhile. Set and cleared under the content sha's gate (see process).
	claims map[string]int64
	once   sync.Once
	wg     sync.WaitGroup
}

// New creates an Importer and starts its worker pool (workerCount
// goroutines; how many may hold a job at once is the admission bound —
// see Options.Concurrency, the budget's live size in production).
func New(o Options) *Importer {
	sidecarDir := o.SidecarDir
	if sidecarDir == "" {
		sidecarDir = data.MatchesDir()
	}
	copyDir := o.CopyDir
	if copyDir == "" {
		copyDir = data.DemosDir()
	}
	im := &Importer{
		st:                o.Store,
		parse:             o.Parse,
		emit:              o.Emit,
		parserVersion:     o.ParserVersion,
		sidecarDir:        sidecarDir,
		copyDir:           copyDir,
		copyEnabled:       o.CopyEnabled,
		concurrency:       o.Concurrency,
		computeLock:       o.ComputeLock,
		budget:            o.Budget,
		afterImport:       o.AfterImport,
		encounterGeometry: o.EncounterGeometry,
		encounterMapHash:  o.EncounterMapHash,
		queued:            map[int64]queueItem{},
		cancels:           map[int64]context.CancelFunc{},
		cancelled:         map[int64]bool{},
		pending:           map[int64]matchLifecycle{},
		ownRows:           map[int64]bool{},
		sha:               newSHAGate(),
		claims:            map[string]int64{},
	}
	if im.computeLock == nil {
		im.computeLock = &sync.Mutex{}
	}
	im.cond = sync.NewCond(&im.mu)
	im.wg.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go im.worker()
	}
	return im
}

// concurrencyLimit is the admission bound for the NEXT claim: the
// bound read once per claim (never at Enqueue/Reprocess — a Settings
// change applies to jobs already queued, exactly like copy-on-import),
// clamped to [1, workerCount]. Production wires budget.Size — the
// shared work-token budget's LIVE size — so the admission bound and the
// token pool read the same number. Called with im.mu held.
func (im *Importer) concurrencyLimit() int {
	n := 1
	if im.concurrency != nil {
		n = im.concurrency()
	}
	if n < 1 {
		n = 1 // single-threaded floor (a degenerate pref never stalls the pool)
	}
	if n > workerCount {
		n = workerCount // never more than the pool has goroutines
	}
	return n
}

// copyOn is the copy-on-import decision for ONE job, read when the job
// runs (never at Enqueue/Reprocess time), so flipping the setting in
// Settings applies to jobs already queued. A nil CopyEnabled (no pref
// wired — tests, and every construction site that does not set it)
// means "copy", the default.
func (im *Importer) copyOn() bool {
	if im.copyEnabled == nil {
		return true
	}
	return im.copyEnabled()
}

// Enqueue creates one import job per path and returns the job IDs in
// argument order. Paths with an unsupported extension or that cannot be
// stat'ed get a job that is failed immediately (with the reason in
// jobs.error) so the UI can surface it; no hashing happens here — the
// response stays fast regardless of file size.
//
// Dedupe: a path that already has a non-terminal (queued/running) job is
// MERGED into it — the existing job's id comes back and no second job is
// created. Two jobs for the same bytes would otherwise guarantee an
// "already imported" failure for the loser once the winner lands. Paths
// are matched exactly as given (the same string the import-dir rows and
// the dialog hand us — see store.FindPendingJobByPath).
//
// Once Shutdown has begun every new job fails immediately (never a job
// stuck in queued with no worker to claim it).
func (im *Importer) Enqueue(paths []string) []int64 {
	ids := make([]int64, 0, len(paths))
	for _, p := range paths {
		if job, found, err := im.st.FindPendingJobByPath(p); err != nil {
			slog.Error("library: pending-job lookup", "path", p, "error", err)
		} else if found {
			ids = append(ids, job.ID) // merged into the job already in flight
			continue
		}
		id, err := im.st.CreateJob(jobKindImport, p)
		if err != nil {
			slog.Error("library: create import job", "path", p, "error", err)
			continue
		}
		ids = append(ids, id)
		if msg := validateImportPath(p); msg != "" {
			im.failNewJob(id, 0, msg)
			continue
		}
		// Early map gate: a header that names a map without extracted data is
		// refused before any hashing, copy or parse (the late gate in process
		// stays as the backstop for unreadable headers and maps removed later).
		if msg := im.earlyMapRefusal(p); msg != "" {
			im.failNewJob(id, 0, msg)
			continue
		}
		if !im.push(queueItem{jobID: id, kind: jobKindImport, path: p}) {
			im.failNewJob(id, 0, shuttingDownErr)
		}
	}
	return ids
}

// failNewJob records a job that never entered the queue (invalid path,
// importer stopping) as failed immediately, announcing the same event
// pair a worker-side failure does so every view refreshes.
func (im *Importer) failNewJob(jobID, matchID int64, msg string) {
	if err := im.st.UpdateJob(jobID, models.JobFailed, models.StageQueued, 0, msg); err != nil {
		terminalWrite("job failed", jobID, matchID, models.StageQueued, err)
	}
	im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: matchID, Status: models.JobFailed, Error: msg})
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
}

// Reprocess queues a re-parse of a match's demo file: spectra's own copy
// when one exists (copy-on-import), else the stored path — rows imported
// without a copy point at the user's original file. The match must exist
// (store.ErrNotFound passes through); a reprocess job is linked to its
// match immediately and skips sha256 dedupe.
//
// Fail fast when NEITHER file exists (copy evicted AND the source gone —
// state "missing"): no job is queued and the row never flips to queued,
// but the reason still lands in "recent import problems" via failNewJob,
// so the Library shows why Re-parse refused.
//
// Coalesce: when a non-terminal job already references the match, that
// job's id comes back untouched — one reparse in flight per match (no
// second job, and no status flip: a running job already moved the row to
// parsing).
//
// The match row flips to "queued" for the wait (visible queued state);
// the row's prior lifecycle state is remembered so a dequeue puts it
// back — see Cancel and the worker's pre-claim skip paths.
func (im *Importer) Reprocess(matchID int64) (int64, error) {
	m, err := im.st.GetMatch(matchID)
	if err != nil {
		return 0, err
	}
	if job, found, err := im.st.FindPendingJobByMatch(matchID); err != nil {
		return 0, err
	} else if found {
		return job.ID, nil
	}
	path := im.resolveDemoFile(m.SHA256, m.Path)
	if _, serr := os.Stat(path); serr != nil {
		// The demo file itself is gone: parse would fail at the job claim's
		// os.Open anyway — this says WHY, in player language, before any
		// queueing or status flip happens. A job row is still created and
		// failed immediately so the Library's problem list carries it.
		msg := fmt.Sprintf("Demo file not found: %s — Spectra's copy was freed. Restore the file, or delete the match.", path)
		jid, jerr := im.st.CreateJob(jobKindReprocess, path)
		if jerr != nil {
			slog.Error("library: create missing-file reprocess job", "path", path, "error", jerr)
			return 0, errors.New(msg)
		}
		_ = im.st.SetJobMatch(jid, matchID) // best-effort: the row still carries the match link
		im.failNewJob(jid, matchID, msg)
		return 0, errors.New(msg)
	}
	id, err := im.st.CreateJob(jobKindReprocess, path)
	if err != nil {
		return 0, err
	}
	if err := im.st.SetJobMatch(id, matchID); err != nil {
		im.failNewJob(id, matchID, playerJobError(models.StageQueued, err.Error()))
		return 0, err
	}
	im.mu.Lock()
	im.pending[matchID] = matchLifecycle{status: m.Status, errMsg: m.Error}
	im.mu.Unlock()
	if err := im.st.SetMatchStatus(matchID, models.StatusQueued, ""); err != nil {
		im.restoreMatch(matchID)
		im.failNewJob(id, matchID, playerJobError(models.StageQueued, err.Error()))
		return 0, err
	}
	if !im.push(queueItem{jobID: id, kind: jobKindReprocess, path: path, matchID: matchID,
		prior: matchLifecycle{status: m.Status, errMsg: m.Error}}) {
		im.restoreMatch(matchID)
		im.failNewJob(id, matchID, shuttingDownErr)
		return 0, errShuttingDown
	}
	return id, nil
}

// restoreMatch hands a match row back to the lifecycle state recorded
// before Reprocess queued it. Nothing recorded (an import job's row, or a
// match Reprocess never touched) leaves the row alone. Called on the
// dequeue paths: Cancel of a queued job and the worker's pre-claim skips
// (cancelled / stopping), where the job never got to touch the row
// itself.
func (im *Importer) restoreMatch(matchID int64) {
	if matchID == 0 {
		return
	}
	im.mu.Lock()
	prev, ok := im.pending[matchID]
	delete(im.pending, matchID)
	im.mu.Unlock()
	if ok {
		_ = im.st.SetMatchStatus(matchID, prev.status, prev.errMsg)
	}
}

// Cancel cancels a queued or running job. Running jobs have their context
// cancelled (the parse aborts); queued jobs are skipped when the worker
// reaches them. store.CancelJob decides the terminal transition — unknown
// ids surface store.ErrNotFound, already-terminal jobs are left untouched
// (and get no event). Jobs the worker has already claimed by the time we
// look are treated as running.
//
// Outcomes (the Library's cancel/dequeue state machine):
//   - queued IMPORT: the synthetic row disappears (job → cancelled, shown
//     in "recent import problems"); no match row ever existed, so nothing
//     can be stranded.
//   - running IMPORT/REPROCESS: the parse aborts and the worker's
//     failJob marks the match row failed ("cancelled") — openable, with
//     Reprocess/Delete enabled.
//   - queued REPROCESS: the worker skips it silently, so Cancel announces
//     the terminal state itself AND hands the match row back to the
//     lifecycle state Reprocess queued it from (the job never touched
//     the row).
func (im *Importer) Cancel(jobID int64) error {
	im.mu.Lock()
	running := im.cancels[jobID]
	item, wasQueued := im.queued[jobID]
	if running == nil && wasQueued {
		im.cancelled[jobID] = true
	}
	im.mu.Unlock()
	if running != nil {
		running()
	}
	if err := im.st.CancelJob(jobID); err != nil {
		return err
	}
	if running == nil && wasQueued {
		// Queued: the worker will skip it silently, so announce the
		// terminal state here.
		im.restoreMatch(item.matchID)
		im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, Status: models.JobCancelled})
		im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
	}
	return nil
}

// Busy reports whether any import is queued or running. Background work
// (the floor scan) yields while it is true.
func (im *Importer) Busy() bool {
	im.mu.Lock()
	defer im.mu.Unlock()
	return len(im.queue) > 0 || im.running > 0
}

// Shutdown stops the pool: queued jobs are abandoned (store.Open marks
// them interrupted on next launch), every running parse is cancelled
// (the cancel-all loop iterates im.cancels — whatever N jobs hold one),
// and the call blocks until every worker has exited. Safe to call more
// than once.
func (im *Importer) Shutdown() {
	im.once.Do(func() {
		im.mu.Lock()
		im.stopping = true
		for _, cancel := range im.cancels {
			cancel()
		}
		im.cond.Broadcast() // every parked worker re-checks stopping and exits
		im.mu.Unlock()
	})
	im.wg.Wait()
}

// SetHold installs the claim hold: while hold() reports true, workers claim
// no queued job (imports, reprocesses and re-runs wait in the queue; a
// running job is not affected). The owner calls Wake when the hold lifts.
// nil removes the hold. Caller must not hold mu.
func (im *Importer) SetHold(hold func() bool) {
	im.mu.Lock()
	im.hold = hold
	im.cond.Broadcast()
	im.mu.Unlock()
}

// held reports the claim hold. Caller holds mu.
func (im *Importer) held() bool {
	return im.hold != nil && im.hold()
}

// WaitIdle blocks until no job is running. It is meant to follow SetHold:
// with the hold up no job can be claimed, so the running count only falls
// and WaitIdle returns. It returns at once on Shutdown.
func (im *Importer) WaitIdle() {
	im.mu.Lock()
	defer im.mu.Unlock()
	for im.running > 0 && !im.stopping {
		im.cond.Wait()
	}
}

// Wake re-checks the claim predicate for every parked worker — the
// claim cond's broadcast for a BOUND change (no new work arrived and no
// slot freed). concurrencyLimit reads the admission bound live
// (budget.Size in production), but a worker parked in cond.Wait is only
// woken by a push, a slot release or Shutdown — so a GROW of the shared
// budget with work already queued must poke the pool itself, or the
// resize would not apply to queued jobs until the next unrelated wake.
// (A shrink needs no wake: parked workers are already over the lower
// bound. A wake with nothing changed costs one redundant re-check.)
// LibraryService.SetParallelWork calls this right after budget.SetSize;
// safe to call at any time.
func (im *Importer) Wake() {
	im.mu.Lock()
	im.cond.Broadcast()
	im.mu.Unlock()
}

// worker is ONE background goroutine of the pool. It parks on im.cond
// until BOTH hold — the queue has a head AND a claim slot is free
// (im.running < the limit read for THIS claim) — then pops the head and
// claims it in the SAME critical section. Consequences, all deliberate:
//
//   - Claims stay strictly FIFO no matter how many workers race for a
//     wake (queue[0] pops in enqueue order, the claim lands inside the
//     same mutex hold), while job BODIES run concurrently up to the
//     admission bound (the budget's live size in production) — the old
//     "job2 queued while job1 runs" behavior is now exactly "job2
//     queued while every slot is full".
//   - Cancel can only ever observe "queued" (pre-claim) or "running"
//     (post-claim) — never the gap, because there is no gap.
//   - The wait loop re-checks stopping under the mutex Shutdown flips it
//     under, so no worker can park after shutdown began; Shutdown's
//     Broadcast is what frees the parked ones. This replaces the old
//     buffered(1) wake channel: one poke could only ever wake one of N
//     workers, and a slot release must wake the pool to re-check.
//
// A pre-claim skip (cancelled while queued) hands a reprocess's match row
// back (restoreMatch) and moves on without taking a slot; after a job
// body returns, its slot is released and every waiter re-checks.
func (im *Importer) worker() {
	defer im.wg.Done()
	for {
		im.mu.Lock()
		for !im.stopping && (len(im.queue) == 0 || im.running >= im.concurrencyLimit() || im.held()) {
			im.cond.Wait()
		}
		if im.stopping {
			im.mu.Unlock()
			return
		}
		item := im.queue[0]
		im.queue = im.queue[1:]

		// Claim the job (atomic with the pop — see the doc above). The
		// cancelled map serializes against Cancel(): a job cancelled
		// while queued (or before this claim landed) is skipped without
		// touching its terminal store state; UpdateJob completes under
		// this same lock hold. Every pre-claim exit hands a reprocess's
		// match row back (restoreMatch): the job never touched it, so
		// the artificial queued flip must not outlive the job.
		if im.cancelled[item.jobID] {
			delete(im.cancelled, item.jobID)
			delete(im.queued, item.jobID)
			im.mu.Unlock()
			im.restoreMatch(item.matchID)
			continue
		}
		// The job owns the row from here: its own transitions (parsing →
		// ready/failed) replace the queued flip, so drop the remembered state.
		delete(im.pending, item.matchID)
		ctx, cancel := context.WithCancel(context.Background())
		im.cancels[item.jobID] = cancel
		delete(im.queued, item.jobID)
		im.running++
		others := im.running > 1
		im.mu.Unlock()

		// Token BEFORE the compute lock (see the worker doc above): the
		// job body runs only while it holds one machine work token; a
		// nil Budget (tests) reports true and holds nothing. The row stays
		// queued until the budget admits the job: a job parked on memory
		// says so (StageMemory), and is marked running only when it starts,
		// so started_at means the work began.
		if others && im.budget.MemoryShort(budget.KindDemoImport) {
			im.emitEvent(EventJobProgress, JobProgressEvent{JobID: item.jobID, Stage: models.StageMemory, MatchID: item.matchID})
			if err := im.st.UpdateJob(item.jobID, models.JobQueued, models.StageMemory, 0, ""); err != nil {
				slog.Warn("library: waiting-for-memory stage", "job", item.jobID, "error", err)
			}
		}
		if job, ok := im.budget.Acquire(ctx.Done(), budget.KindDemoImport, ""); ok && ctx.Err() == nil {
			if err := im.st.UpdateJob(item.jobID, models.JobRunning, models.StageQueued, 0, ""); err != nil {
				im.failJob(item.jobID, item.matchID, models.StageQueued, err.Error(), false)
			} else {
				im.process(item, ctx, cancel)
			}
			job.Release()
		} else {
			job.Release() // a granted token whose context ended in the same instant (nil-safe)
			// done fired while parked for a token: terminate through the
			// existing running-cancel path (failJob "cancelled" — for a
			// user Cancel the row is already cancelled, and these are the
			// same writes/events that path's parse abort makes) plus the
			// claim-time cleanup process would have run.
			im.failJob(item.jobID, item.matchID, models.StageQueued, "cancelled", true)
			cancel()
			im.mu.Lock()
			delete(im.cancels, item.jobID)
			im.mu.Unlock()
		}

		im.mu.Lock()
		im.running--
		im.cond.Broadcast() // a slot freed: wake the pool to re-check
		im.mu.Unlock()
	}
}

// push appends to the (unbounded) queue and wakes the pool. It reports
// false when the importer is stopping (Shutdown began): nothing will
// ever claim the item, so the caller fails the job immediately instead of
// leaving it queued forever.
func (im *Importer) push(item queueItem) bool {
	im.mu.Lock()
	if im.stopping {
		im.mu.Unlock()
		return false
	}
	im.queue = append(im.queue, item)
	im.queued[item.jobID] = item
	// Broadcast, not a one-shot poke: every parked worker re-checks — one
	// claims this item, the others re-park (or claim too when the
	// admission bound leaves slots free).
	im.cond.Broadcast()
	im.mu.Unlock()
	return true
}

// process runs ONE claimed job end to end — the worker holds a
// concurrency slot for the whole call. Stage machine: queued (emitted at
// entry) → hash → (import only) copy → decompress sniff → parse → store
// → analyze → done, with any error or cancellation collapsing to
// failed/cancelled. Progress is ONE job-wide bar (see progressReporter): each
// stage reports its own 0..1 point and the reporter maps it into the stage's
// range (models.StageRanges), so the bar never restarts.
//
// ctx/cancel come from the worker's claim (im.cancels holds cancel until
// this returns); the deferred cleanup below releases both on every exit.
func (im *Importer) process(item queueItem, ctx context.Context, cancel context.CancelFunc) {
	jobID, kind := item.jobID, item.kind
	matchID := item.matchID // 0 for import until the match row exists

	defer func() {
		cancel()
		im.mu.Lock()
		delete(im.cancels, jobID)
		delete(im.ownRows, jobID)
		im.mu.Unlock()
	}()
	im.emitEvent(EventJobProgress, JobProgressEvent{JobID: jobID, Stage: models.StageQueued, MatchID: matchID})

	// Every progress point below funnels through one reporter: stage
	// transitions straight through, byte ticks throttled (first tick of a
	// stage forced), all clamped monotone — see progressReporter.
	// The copy-on-import decision for THIS job: read when the job runs,
	// never at Enqueue/Reprocess time, so a Settings toggle applies to
	// jobs already queued (see Options.CopyEnabled).
	copyOn := im.copyOn()
	rep := &progressReporter{im: im, jobID: jobID, matchID: matchID}
	rep.setPlan(copyOn)
	defer rep.close()

	// Hash the file as it sits on disk: one read gives its raw sha and its
	// content sha (the decompressed stream: a .dem's own bytes, a .zst decoded
	// in the same pass). It is the first stage with determinate progress (bytes
	// read ÷ file size). Every refusal below happens before the copy, the
	// sidecar or the parse touch anything.
	f, err := os.Open(item.path)
	if err != nil {
		im.failJob(jobID, matchID, models.StageQueued, err.Error(), false)
		return
	}
	defer f.Close()
	var total int64 // file size: the denominator of every byte fraction
	if fi, serr := f.Stat(); serr == nil {
		total = fi.Size()
	}
	rep.emit(models.StageHash, 0)
	hashes, err := hashDemoFile(ctx, f, func(consumed int64) {
		if frac, ok := byteFrac(consumed, total); ok {
			rep.tick(models.StageHash, frac)
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			im.failJob(jobID, matchID, models.StageHash, "cancelled", true)
			return
		}
		im.failJob(jobID, matchID, models.StageHash, "the demo could not be read to its end: "+err.Error(), false)
		return
	}
	rep.emit(models.StageHash, 1)
	sha, contentSHA, size := hashes.raw, hashes.content, hashes.size
	// A reprocess of a demo whose content changed is refused here: the match keeps its data.
	if kind == jobKindReprocess {
		msg, err := im.reprocessContentRefusal(matchID, contentSHA)
		if err != nil {
			im.refuseReprocess(jobID, matchID, item.prior, "couldn't check the demo file against the match: "+err.Error())
			return
		}
		if msg != "" {
			im.refuseReprocess(jobID, matchID, item.prior, msg)
			return
		}
	}
	// A reprocess whose managed copy already exists skips the copy stage: its
	// bar re-normalizes over the stages that run (the job-wide point stays put).
	if kind != jobKindImport && copyOn && im.ManagedDemoPath(sha) != "" {
		rep.setPlan(false)
	}

	// Per-sha admission (shagate.go): with concurrent workers two jobs
	// can hash identical bytes from different paths (or an import can
	// race a reprocess's re-copy of the same content). The whole
	// sha-critical section below — dedupe check → copy-on-import →
	// CreateMatchRow, or the reprocess re-copy — runs one job at a time
	// per hash, so the loser waits and then takes the clean "already
	// imported (match N)" path instead of racing the UNIQUE
	// matches.sha256 insert (a raw constraint error in the jobs list) or
	// the managed-copy rename. Released before the long parse (release()
	// after the branches): only the row-creating section is sha-scoped.
	// An import's content claim (see Importer.claims) ends with the job, on every
	// exit. releaseClaim takes the content sha's gate, so this defer must run
	// after the gate's release below: it is registered before the gate.
	claimed := false
	defer func() {
		if claimed {
			im.releaseClaim(contentSHA, matchID)
		}
	}()
	keys := []string{sha}
	if kind == jobKindImport {
		keys = append(keys, contentSHA)
	}
	unlockSHA := im.sha.lockAll(keys...)
	shaHeld := true
	// release ends the sha-critical section; calling it twice is a no-op,
	// so the deferred call below stays correct on every early exit.
	release := func() {
		if shaHeld {
			shaHeld = false
			unlockSHA()
		}
	}
	defer release()

	// Delete-on-fail: a copy THIS job created (createdCopy) survives only
	// once its match row reached SaveExtracted (matchSaved). Any earlier
	// terminal exit — row-create, store, parse or cancel — drops the copy
	// again, so failed imports stop hoarding copies. The sha-unique dedupe
	// above means an import job is the copy's only owner: a copy that
	// already existed (an orphan left by an interrupted import, or a reprocess reading
	// a pre-existing backup) makes createdCopy false, and is NEVER this
	// job's to delete — a failed reprocess can therefore never delete a
	// backup it did not make. Analytics failure is past SaveExtracted:
	// the match stays ready and the copy is kept.
	//
	// File side-effect audit (write-back plan §4.7, case 2 import, the
	// inverse direction): the removal runs only on paths where
	// SaveExtracted was NOT acknowledged (matchSaved is false), so there
	// is no DB commit it could be waiting for and no fence is taken. A
	// crash can only orphan a copy (accepted: the copy is best-effort),
	// and a save that halted but stays in the journal may still land on
	// restart — the match then falls back to its stored source path, an
	// honest missing-copy state, never a lost row.
	createdCopy := false
	matchSaved := false
	defer func() {
		if createdCopy && !matchSaved {
			_, _ = im.RemoveManagedDemo(sha)
		}
	}()

	if kind == jobKindImport {
		existing, found, err := im.st.GetMatchBySHA(sha)
		if err != nil {
			// StageStore: playerJobError picks the frame from the stage, and
			// the `store: ` message prefix that used to classify these
			// ingest-phase store failures is gone (reworded 2026-11-15,
			// store-B) — they must still read "Couldn't save the import".
			im.failJob(jobID, 0, models.StageStore, err.Error(), false)
			return
		}
		if found {
			im.refuseDuplicate(jobID, existing)
			return
		}
		// The same demo in another file (a .dem and its .dem.zst, or the same
		// stream compressed differently): its content is already in the library,
		// or an import of it is in flight and has not written its identity yet.
		// Both checks run under the content sha's gate, so a second copy cannot
		// slip between them and the first import's claim.
		ids, err := im.st.MatchIDsOfHash(contentSHA)
		if err != nil {
			im.failJob(jobID, 0, models.StageStore, err.Error(), false)
			return
		}
		if len(ids) > 0 {
			im.refuseDuplicate(jobID, ids[0])
			return
		}
		im.mu.Lock()
		claimID, inFlight := im.claims[contentSHA]
		im.mu.Unlock()
		if inFlight {
			im.refuseDuplicate(jobID, claimID)
			return
		}
		// Copy-on-import (the default; skipped when the copy_on_import
		// pref is off): the raw demo lands in the managed dir before any
		// row exists, so a failed copy never leaves a match that cannot
		// be reprocessed later. matches.path keeps the SOURCE path (the
		// file the user handed us — searchable, and what DeleteMatch
		// refuses to touch); the managed copy is found by content hash
		// instead. Bytes written ÷ file size drives the copy stage (a
		// reused copy returns without reading, so the stage just passes
		// through). With the pref off no copy is made and StageCopy is
		// never emitted — hash hands over to decompress with no copy
		// stage in between, and the plan for this job has no copy range.
		if copyOn {
			hadCopy := im.ManagedDemoPath(sha) != ""
			rep.emit(models.StageCopy, 0)
			if _, cerr := im.copyDemo(item.path, sha, func(consumed int64) {
				if frac, ok := byteFrac(consumed, total); ok {
					rep.tick(models.StageCopy, frac)
				}
			}); cerr != nil {
				im.failJob(jobID, 0, models.StageQueued, cerr.Error(), false)
				return
			}
			createdCopy = !hadCopy
			rep.emit(models.StageCopy, 1)
		}
		// With copy_on_import off: no copyDemo call ran above, no .info
		// companion is copied either — chat was already decrypted at
		// import (the key read off the SOURCE's
		// companion in netKeyFromInfoFile), and any later reprocess reads
		// the companion beside the stored path (infoCompanionCandidates).
		// Row content is identical either way: path = source, sha, size.
		matchID, err = im.st.CreateMatchRow(item.path, sha, size)
		if err != nil {
			im.failJob(jobID, 0, models.StageStore, err.Error(), false) // frame: see the StageStore note above
			return
		}
		if err := im.st.SetJobMatch(jobID, matchID); err != nil {
			im.failJob(jobID, matchID, models.StageStore, err.Error(), false) // frame: see the StageStore note above
			return
		}
		im.mu.Lock()
		im.ownRows[jobID] = createdCopy
		im.claims[contentSHA] = matchID
		im.mu.Unlock()
		claimed = true
		rep.setMatch(matchID) // every point from here on carries the match id
		// The import's row exists now and its job points at it: announce it, so
		// the list hands the import from its pending row to its match row in
		// one refresh instead of showing it twice or not at all until parse.
		im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
	} else if copyOn && im.ManagedDemoPath(sha) == "" {
		// Reprocess RE-COPY: the match has no managed copy (a skip-copied
		// import whose source now points elsewhere, or an evicted one the
		// user restored) and the pref is back on — make the backup this
		// parse needs. The branch condition (no copy exists) is what makes
		// createdCopy honest: a reprocess reading a pre-existing backup
		// never enters here, so its failure can't delete the copy that
		// kept the match alive.
		rep.emit(models.StageCopy, 0)
		if _, cerr := im.copyDemo(item.path, sha, func(consumed int64) {
			if frac, ok := byteFrac(consumed, total); ok {
				rep.tick(models.StageCopy, frac)
			}
		}); cerr != nil {
			im.failJob(jobID, matchID, models.StageQueued, cerr.Error(), false)
			return
		}
		createdCopy = true
		rep.emit(models.StageCopy, 1)
	}

	// Row create / re-copy done: this job either owns its match row or
	// bailed out above — the sha-critical section ends here, before the
	// long parse (the deferred release above becomes a no-op).
	release()

	if err := im.st.SetMatchStatus(matchID, models.StatusParsing, ""); err != nil {
		im.failJob(jobID, matchID, models.StageStore, err.Error(), false) // frame: see the StageStore note above
		return
	}
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})

	// Sniff the zstd magic and wrap the stream; extract.Parse always sees
	// a raw .dem reader. The hash pass left f at EOF — rewind BEFORE the
	// sniff, and rewind again after it so the raw path also starts at 0.
	// The stage entry holds the parse range's START on the job bar (the
	// decompress range is zero-width): the byte counter below runs over the
	// FILE stream (compressed bytes for a .zst), so decompress and parse are
	// one continuum across the parse range.
	rep.emit(models.StageDecompress, 0)
	isZstd, err := sniffZstd(f)
	if err != nil {
		im.failJob(jobID, matchID, models.StageDecompress, err.Error(), ctx.Err() != nil)
		return
	}
	// Wrap BEFORE the decoder: zstd pulls compressed bytes through this
	// reader as it decompresses, the raw path pulls them directly — either
	// way consumed ÷ total tracks how far the parse has read.
	var reader io.Reader = &countingReader{r: f, onRead: func(consumed int64) {
		if frac, ok := byteFrac(consumed, total); ok {
			rep.tick(models.StageParse, frac)
		}
	}}
	if isZstd {
		dec, err := zstd.NewReader(reader)
		if err != nil {
			im.failJob(jobID, matchID, models.StageDecompress, err.Error(), false)
			return
		}
		defer dec.Close()
		reader = dec
	}
	rep.emit(models.StageParse, 0)

	// Position sidecar: sampled frames stream into a per-match
	// directory while the parse runs. Tick rate is unknown until the parse
	// returns, so Close receives it afterwards; any failure from here on
	// removes the half-written sidecar (a failed match never serves stale
	// or partial frames). The sparse player-state stream (state.bin/idx)
	// is written by the same Writer — created lazily on the first state
	// sample, removed with the directory on failure: a match whose parse
	// produced no state sample lacks the files (readers fail soft).
	//
	// Voice sidecar mirrors the positions lifecycle exactly: wiped +
	// created before the parse, payloads stream into per-player .opus
	// files via the extract.VoiceSink, and the per-player .idx chunk
	// index is written when the writer closes (right below, BEFORE the
	// match row is saved — sidecar-first ordering, see the Close call).
	sidecarPath := filepath.Join(im.sidecarDir, strconv.FormatInt(matchID, 10))
	sw, werr := sidecar.NewWriter(sidecarPath, 0)
	if werr != nil {
		im.failJob(jobID, matchID, models.StageParse, werr.Error(), false)
		return
	}
	// vw is the voice writer, created further down; cleanupPartial closes
	// its files too (nil until then).
	var vw *sidecar.VoiceWriter
	// cleanupPartial removes the half-written sidecar on every failure path
	// below, so a failed match never serves a partial parse. The writers'
	// open files are released first: Windows will not remove an open file.
	//
	// File side-effect audit (write-back plan §4.7, case 2 import): every
	// path here either precedes SaveExtracted or runs after it returned an
	// error, so this process never has an acknowledged save to wait for —
	// no fence. The removal is deliberately the safe direction: a partial
	// sidecar must never serve, and if the writer halted with the save
	// still journaled, the restart replay lands it against a missing
	// sidecar (honest "unavailable"), never against a partial one.
	cleanupPartial := func() {
		sw.Abort()
		if vw != nil {
			vw.Abort()
		}
		_ = os.RemoveAll(sidecarPath)
	}
	// A panic anywhere below (the parser runs in this goroutine) must not leave
	// the half-written sidecar in place: clean up, then re-raise so the crash is
	// still a crash. The normal paths never reach it.
	defer func() {
		if r := recover(); r != nil {
			cleanupPartial()
			panic(r)
		}
	}()
	// File side-effect audit (write-back plan §4.7, case 2 import): the
	// wipe of the previous voice stream is file state landing BEFORE the
	// save that replaces it — the same sidecar-first ordering as the
	// writer's creation above. It follows the acknowledged
	// SetMatchStatus(parsing) write and needs no fence: in-process readers
	// of `matches` fence on the table themselves, and a crash between the
	// wipe and the save is settled by that status write being Durable
	// (the journal, §4.5) — the repair pass then reports the match
	// interrupted instead of ready-with-no-voice.
	if err := os.RemoveAll(filepath.Join(sidecarPath, sidecar.VoiceDirName)); err != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageParse, err.Error(), false)
		return
	}
	var verr error
	vw, verr = sidecar.NewVoiceWriter(sidecarPath)
	if verr != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageParse, verr.Error(), false)
		return
	}
	// Release the per-player file handles on any early-exit path; the
	// success path Close below wins (a second Close is a harmless error).
	defer func() { _, _, _ = vw.Close() }()

	// Analysis sidecar (internal/asidecar): the full-precision capture the
	// encounter build and the analysis readers consume. It lives in its own
	// subdirectory of the match directory and shares the lifecycle above:
	// cleanupPartial removes it on any failure, DeleteMatch removes it with
	// the directory, and Reprocess re-imports it. Written atomically at Close.
	aw := asidecar.NewWriter(sidecarPath)

	// Chat decryption key: a <demo>.info companion next to the
	// demo supplies the GC key for svc_EncryptedData. Discovery/extraction
	// failures never fail the import — the demo simply imports without
	// decryption.
	netKey := netKeyFromInfoFile(item.path)

	em, err := im.parse(ctx, reader, extract.ParseOptions{
		// Frames carry no determinate point mid-parse: a Source 2 demo
		// only reveals its frame total at the very end (see
		// extract.ParseOptions.Progress), so bytes read drive the bar.
		// The callback's calls with a known total (the final call) pin the
		// top of the parse range — that is all frames are used for.
		Progress: func(framesDone, framesTotal int) {
			if framesTotal > 0 {
				rep.emit(models.StageParse, 1)
			}
		},
		// The parse is done and the tail work (the match build) starts: the
		// bar that read 100% now names what is still happening.
		OnBuild:   func() { rep.emit(models.StageBuild, 0) },
		Positions: sw,
		// State stream rides the same Writer: it reuses the position
		// stream's slot table and shares its lifecycle (cleanupPartial
		// removes state.bin/idx with the rest on any failure below).
		State: sw,
		Voice: vw,
		// The analysis capture (asidecar) rides the same gates, alongside
		// the replay sinks; it never changes what they receive.
		Analysis: aw,
		// Per-tick grenade flight tracks ride the same Writer (tracks.go)
		// — buffered during the parse, serialized to tracks.json at Close.
		GrenadePaths: sw,
		// The door pose timeline (doors.go) is delivered once at parse
		// end — buffered, serialized to doors.json at Close.
		Doors: sw,
		// The inferno cell streams (fires.go) ride it too — buffered per
		// frame, serialized to fires.json at Close.
		FireCells: sw,
		NetKey:    netKey,
	})
	if err != nil {
		cleanupPartial()
		cancelled := ctx.Err() != nil
		msg := err.Error()
		if cancelled {
			msg = "cancelled"
		}
		im.failJob(jobID, matchID, models.StageParse, msg, cancelled)
		return
	}
	// A parser that ignores cancellation must not overwrite the terminal
	// state a concurrent Cancel() already wrote.
	if err := ctx.Err(); err != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageParse, "cancelled", true)
		return
	}
	em.ContentSHA256 = contentSHA

	// An extraction with no players or no rounds must NOT be stored as a
	// "ready" match (2026-11-17, owner bug: a demo whose entity stream
	// the parser cannot digest still "succeeds" — the parser recovers
	// per packet, game events parse, but no player/round state ever
	// materializes, so the extractor accumulates nothing). A content-less
	// ready row is a zombie on every surface: blank library/scoreboard,
	// and — worse — UN-HEALABLE metrics: store.MetricCoverage treats every
	// ready match as a unit owing a fresh row per match-scope metric, so
	// every read of those metrics would recompute and write nothing, and
	// they would stay behind permanently. Failing here
	// keeps the established honest failure shape: failJob marks the match
	// failed with a player-language message, the deferred delete-on-fail
	// drops the copy this job made, and the sidecar is removed with the
	// rest of the half-written state. Either side empty is enough: no
	// rounds (warmup/knife-only recordings, all rounds discarded at
	// ingest) or no players leaves the same blank, un-freshenable match.
	if len(em.Players) == 0 || len(em.Rounds) == 0 {
		cleanupPartial()
		msg := "no rounds were found in this demo"
		if len(em.Rounds) > 0 {
			msg = "no players were found in this demo"
		}
		im.failJob(jobID, matchID, models.StageParse, msg, false)
		return
	}
	// The map's CS2 data must be extracted before the match is stored: the
	// viewer, the analysis and the encounter geometry all read it. Checked per
	// map (the global asset gate only asks that some map is complete). The
	// message names the map; stale packs pass (the gate is presence only).
	if name := store.ExtractedMapName(em); name != "" && !MapComplete(im.st, name) {
		cleanupPartial()
		im.failJobWith(jobID, matchID, models.StageParse, mapNotExtractedMessage(name), false)
		return
	}
	// The parse has ended: the save starts now (the sidecar closes and the
	// one-transaction SaveExtracted below are the "saving" work).
	rep.emit(models.StageSidecar, 0)

	// Voice index closes BEFORE the match row is saved — sidecar-first
	// ordering: ready implies voice/*.idx exists (strictly better than the
	// old insert-after-save, which could leave ready with zero voice). The
	// rows are serialized to the per-player .idx files right here. It closes
	// before the sidecar's meta.json so the voice counts can be written
	// into that header.
	voiceMeta, _, cerr := vw.Close()
	if cerr != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageStore, cerr.Error(), false)
		return
	}
	// The analysis file closes with the sidecar, before the match is saved.
	if _, aerr := aw.Close(); aerr != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageStore, aerr.Error(), false)
		return
	}
	// Match facts the voice and replay readers take from the sidecar alone:
	// the timeline length, the map, side switches, the roster, the team names,
	// the map-content notice and the voice counts. Each equals what SaveExtracted
	// stores for the same field (store.Extracted*), so the sidecar and the
	// database agree at ready. KeyFound and ChatLocked below are the status
	// badges the extended Fact metadata clause writes with the row: metadata
	// over stored facts (PRODUCT.md "Metadata is not a computation"), never
	// gameplay statistics.
	facts := ReplayFacts(em)
	facts.Voice = &sidecar.VoiceHeader{
		Chunks:   voiceMeta.Chunks,
		Players:  voiceMeta.Players,
		Casters:  voiceMeta.Casters,
		KeyFound: netKey != nil,
		// Locked: encrypted chat was seen and no key came with the demo (the chat-lock badge's one state).
		ChatLocked: netKey == nil && em.Match.EncryptedMessages > 0,
	}
	sw.SetMatchFacts(facts)
	sw.SetReplayEvents(ReplayEvents(em))
	meta, err := sw.Close(em.Match.TickRate)
	if err != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageStore, err.Error(), false)
		return
	}

	em.Match.ParserVersion = im.parserVersion
	// Mirror the sidecar meta onto the match row, then save. SaveExtracted
	// forces match status ready itself — don't double-set.
	if err := im.st.SetPositionMeta(matchID, meta.SampleRate, meta.Frames, meta.Encoding); err != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageStore, err.Error(), false)
		return
	}
	rep.emit(models.StageSidecar, 1)

	rep.emit(models.StageStore, 0)
	// File side-effect audit (write-back plan §4.7, case 2, import): the
	// sidecar (positions, voice, analysis, meta) was written first and the
	// save follows — file state ahead of the acknowledged write is this
	// pipeline's own ordering, and SaveExtracted is Durable (§4.5), so a
	// crash between them is settled by the journal: the facts are replayed,
	// never the sidecar. No fence.
	if err := im.st.SaveExtracted(matchID, em); err != nil {
		cleanupPartial()
		im.failJob(jobID, matchID, models.StageStore, err.Error(), false)
		return
	}
	rep.emit(models.StageStore, 1)

	rep.emit(models.StageDetails, 0)
	// rows.json: the draw-kind event rows, read from the store now that the
	// match's events are saved and before analysis writes kill credit. A
	// failed read leaves no document, which Replay reports as unavailable.
	//
	// File side-effect audit (write-back plan §4.7): this write sits on the
	// OTHER side of the save from the sidecar above — the save is
	// acknowledged first, then the document is written from it. The
	// dependency on the commit is taken by the read itself: ReplayRows and
	// ReplayDetails read through the store's fenced helpers (fenced.go), so
	// they wait for the pending SaveExtracted op exactly as they wait for
	// its commit today. No explicit fence.
	if rows, err := ReplayRows(im.st, matchID); err != nil {
		slog.Error("library: replay rows", "match", matchID, "error", err)
	} else if err := sidecar.WriteRows(sidecarPath, rows); err != nil {
		slog.Error("library: replay rows", "match", matchID, "error", err)
	}
	// details.json: the event detail payloads, read from the store with the rows.
	if details, err := ReplayDetails(im.st, matchID); err != nil {
		slog.Error("library: replay details", "match", matchID, "error", err)
	} else if err := sidecar.WriteDetails(sidecarPath, details); err != nil {
		slog.Error("library: replay details", "match", matchID, "error", err)
	}
	rep.emit(models.StageDetails, 1)
	// Weapon facts and equipment prices do NOT belong to the import: extraction
	// delivers them straight into the weapons and equipment_prices tables
	// (store.ApplyExtraction, run by extractdb.go after promote), so
	// this pipeline never touches them.
	// The match row has landed: from here on the copy belongs to the
	// saved match, not to this job (the deferred delete-on-fail above
	// stops applying — including to the store/analyze failures below).
	matchSaved = true

	// M3 analytics pass: classification/KAST/clutch/kill tag/
	// utility rows + career rebuild over the stored events. Failure
	// here must NOT lose the extracted data: the match stays ready and only
	// the job is marked failed (with the analytics error prefixed).
	// analyze announces its own first stage (the compute-lock wait, then analyze),
	// so no analyze point is emitted before the wait.
	aerr := im.analyze(ctx, matchID, rep)
	if aerr == nil {
		// analyze logs a failed replay-analysis publish and returns nil (the DB
		// pass committed), so the publish outcome is judged here: a match whose
		// stream is not current must not flip to ready.
		current, cerr := AnalysisCurrent(matchID)
		switch {
		case cerr != nil:
			aerr = cerr
		case !current:
			aerr = errAnalysisNotPublished
		}
	}
	if aerr != nil {
		if ctx.Err() != nil {
			// Cancelled (or shut down) during analysis: the pass stopped at a step boundary and
			// never stamped the rule version, so the match stays behind and a reprocess redoes it.
			im.failJob(jobID, matchID, models.StageAnalyze, "cancelled", true)
			return
		}
		msg := playerJobError(models.StageAnalyze, aerr.Error())
		if err := im.st.UpdateJob(jobID, models.JobFailed, models.StageAnalyze, 0, msg); err != nil {
			terminalWrite("job failed", jobID, matchID, models.StageAnalyze, err)
		}
		if err := im.st.SetMatchStatus(matchID, models.StatusFailed, msg); err != nil {
			terminalWrite("match failed", jobID, matchID, models.StageAnalyze, err)
		}
		im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: matchID, Status: models.JobFailed, Error: msg})
		im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
		return
	}

	// The analyze stage above already ran analytics.ComputeContextDeferCareer, so every
	// derivation row and stamp for this match is stored by this point. Metric
	// SQL is not run here: a stored value is computed when a read asks for it
	// (LAZY-METRICS-PLAN.md). Marking the match ready is the publish point.
	// Ready only now: the row reads parsing through the analyze stage, so a match whose
	// analysis is still running (or failed) never shows as ready.
	if ctx.Err() != nil {
		// Cancelled after the pass landed but before the match is marked ready: honour the cancel.
		im.failJob(jobID, matchID, models.StageAnalyze, "cancelled", true)
		return
	}
	if err := im.st.SetMatchStatusAnalyzed(matchID, models.StatusReady, ""); err != nil {
		im.failJob(jobID, matchID, models.StageAnalyze, err.Error(), false)
		return
	}
	if im.afterImport != nil {
		im.afterImport(matchID)
	}

	// The analyze pass's own final point (rep.progress, from the compute
	// callback's 1) is the job's one 100% analyze write; the dwell after it
	// until job done is the post-analysis work, shown as "finishing".
	if err := im.st.UpdateJob(jobID, models.JobDone, models.StageDone, 1, ""); err != nil {
		terminalWrite("job done", jobID, matchID, models.StageDone, err)
	}
	im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: matchID, Status: models.JobDone})
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
}

// errAnalysisNotPublished is the analyze-stage failure for an import whose replay
// analysis stream did not publish as current (see AnalysisCurrent).
var errAnalysisNotPublished = errors.New("analysis not published")

// analyze runs analytics.ComputeContextDeferCareer for one match under the stored config,
// holding the compute lock for the WHOLE pass: the career rebuild that follows
// the pass (queued by this importer behind its ready flip, see
// ComputeContextDeferCareer) is store.RebuildCareer, a read-modify-write over every match's
// player_stats, so two overlapping Computes — this importer's N
// concurrent jobs, or an import racing AnalyticsService's background
// recompute — could commit a career rollup built from a pre-recompute
// snapshot. Main wires ONE lock into both sides (library.Options and
// AnalyticsService.computeLock); without that wiring the nil-option
// private lock still serializes this importer's own Computes.
//
// The wait for the lock is its own stage (StageAnalyzeWait) so a busy machine
// shows the job waiting rather than a silent analyze bar. Once the lock is held
// the stage returns to analyze, and the pass's fractions (analytics
// ComputeContextDeferCareer, 0..1, monotone via rep.emit's clamp) are the analyze
// bar's progress.
func (im *Importer) analyze(ctx context.Context, matchID int64, rep *progressReporter) error {
	cfg, buy, err := im.analysisInput()
	if err != nil {
		return err
	}
	rep.emit(models.StageAnalyzeWait, 0)
	if err := im.analyzePass(ctx, matchID, cfg, buy, rep); err != nil {
		return err
	}
	// The pass's derivations must have landed before the match flips ready
	// and its career rollup is queued behind that flip (SetMatchStatusAnalyzed).
	// The wait is OUTSIDE computeLock: the lock serializes the pass's own
	// stamps, and a fence on the writer would hold every other import behind
	// whatever the writer is still applying.
	if err := analytics.FenceMatchDerivations(ctx, im.st, []int64{matchID}); err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	// Analysis done for THIS match, announced after the publish rewrote the
	// replay documents (rows/events/sounds/generic and the analysis stream) —
	// the same completion signal the background recompute emits when its run
	// lands (analyticservice.go run → eventAnalysisDone). Replay listens for it
	// to drop its whole-session event-document memo and re-read: spectra:job-done
	// and spectra:library-changed, the events every job also emits, reach only
	// the analysis stream, so without this a reprocess of the match open in a
	// kept-alive Replay would serve pre-reparse documents indefinitely. The
	// payload's matchId is the listener's guard (an import of another match
	// refreshes nothing), and the read-cache flush services.js pairs with this
	// event is harmless after an import, which already fires library-changed.
	im.emitEvent(EventAnalysisDone, AnalysisDoneEvent{MatchID: matchID})
	return nil
}

// analyzePass is the locked part of analyze: one analytics pass for the match
// under the shared compute lock (see Options.ComputeLock). The career rollup
// is NOT part of the pass (analytics.ComputeContextDeferCareer): the import
// queues it behind the ready flip, outside this lock.
func (im *Importer) analyzePass(ctx context.Context, matchID int64, cfg models.AnalysisConfig, buy models.BuyRules, rep *progressReporter) error {
	// The map's geometry hash is read before the lock (see warmMapHash): the
	// driver's own call under computeLock then hits the memo.
	im.warmMapHash(matchID)
	im.computeLock.Lock()
	defer im.computeLock.Unlock()
	rep.emit(models.StageAnalyze, 0)
	// An import is a publish point for a tick rate the library has not
	// published yet (analytics.EnsureMatchRatePublished): the match is stamped
	// under that rate's fingerprints, which must be on the row before the
	// pass runs or the match reads behind.
	if err := analytics.EnsureMatchRatePublished(im.st, matchID); err != nil {
		return err
	}
	// The encounter build runs next, under the import's own budget token (the
	// import took it before the slot), when the match's EncounterBuild stamp is
	// stale: a fresh import always is. Its rows and stamp commit together, and
	// ComputeContextDeferCareer's AimFacts reads them.
	if _, err := encbuild.EncounterBuildStep(im.st, matchID, im.encounterSource()); err != nil {
		return err
	}
	// The talk segments follow the same way: a stale CommSegments stamp rebuilds them from
	// the analysis sidecar's voice section before the compute pass.
	if _, err := commseg.Step(im.st, matchID, commseg.Source{MatchesDir: im.sidecarDir}); err != nil {
		return err
	}
	if err := MarkAnalysisPending(matchID); err != nil {
		return err
	}
	if err := analytics.ComputeContextDeferCareer(ctx, im.st, matchID, analytics.ConfigFrom(cfg, buy, 0), func(f float64) {
		rep.progress(models.StageAnalyze, f)
	}); err != nil {
		return err
	}
	// The replay analysis stream (SIDECAR-PLAN S5) follows the DB commit. A failed
	// publish leaves the match pending (honest, and the next publish recovers it);
	// it never fails the analysis the DB already committed — and with the documents
	// unwritten there is nothing new for a reader to re-read, so only a SUCCESSFUL
	// publish announces completion.
	if err := PublishAnalysis(im.st, matchID); err != nil {
		slog.Error("library: analysis stream", "match", matchID, "error", err)
		return nil
	}
	return nil
}

// warmMapHash computes the match's map geometry hash through the memoized
// EncounterMapHash source, outside computeLock. The first use per map reads
// the map's whole render and door files (GeometryCache.ContentHash); the
// driver's locked call then returns the memo, so only the I/O moves out of the
// lock. A failure is dropped here: the locked path reports it.
func (im *Importer) warmMapHash(matchID int64) {
	if im.encounterMapHash == nil {
		return
	}
	m, err := im.st.GetMatch(matchID)
	if err != nil {
		return
	}
	_, _ = im.encounterMapHash(m.Map)
}

// analysisInput reads the rules the pass classifies under — the ONE store
// read (GetAnalysisInput) every analysis path shares, so the import
// pipeline and RecomputeAll can never disagree on the
// thresholds: trade-rule row + loadout definitions + the team thresholds
// derived from the current extracted prices.
func (im *Importer) analysisInput() (models.AnalysisConfig, models.BuyRules, error) {
	in, err := im.st.GetAnalysisInput()
	if err != nil {
		return models.AnalysisConfig{}, models.BuyRules{}, err
	}
	return in.Config, in.Buy, nil
}

// jobErrPrefixes are the package/context prefixes pipeline errors wrap
// themselves in ("extract: parse failed: demoinfocs: …", "copy demo: …").
// They are developer vocabulary — dropped at the failJob boundary so
// "Recent import problems" and the chip titles read as player language.
// Known context segments (parse failed, the sink names, copy demo) go
// too; the loop peels nested prefixes. The store/analytics/sidecar/library
// tokens are deliberately kept as no-ops: those families were reworded to
// player language at the source (2026-11-15, store-B), so nothing carries
// them any more — this list stays the boundary's own vocabulary, and the
// same applies to the matching frame arms in playerJobError.
var jobErrPrefixes = []string{
	"store: ", "extract: ", "analytics: ", "sidecar: ", "library: ",
	"demoinfocs: ", "zstd: ", "copy demo: ",
	"parse failed: ", "parse cancelled: ",
	"voice sink: ", "position sink: ", "state sink: ",
}

// playerJobError frames a raw pipeline error for jobs.error and the
// match's error text: the message is wrapped in what failed for the
// player — reading the file, saving the import, or the analysis pass —
// with the package prefixes stripped. Already-friendly strings
// ("cancelled", "already imported (match N)", "unsupported file type
// …", "importer is shutting down") never reach here or pass through
// unchanged; a cancellation must stay cancellable-looking.
func playerJobError(stage, msg string) string {
	if msg == "" || msg == "cancelled" {
		return msg
	}
	var frame string
	switch {
	case stage == models.StageAnalyze || strings.HasPrefix(msg, "analytics: "):
		frame = "Analysis failed: "
	case stage == models.StageStore ||
		strings.HasPrefix(msg, "store: ") ||
		strings.HasPrefix(msg, "copy demo: ") ||
		strings.HasPrefix(msg, "sidecar: "):
		frame = "Couldn't save the import: "
	default:
		frame = "Couldn't read this file: "
	}
	for {
		changed := false
		for _, p := range jobErrPrefixes {
			if strings.HasPrefix(msg, p) {
				msg = strings.TrimPrefix(msg, p)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return frame + msg
}

// failJob records a terminal failure for jobID. When the job had a match
// row (matchID != 0) the match is marked failed with the same message —
// including reprocess failures: any pre-existing extracted rows may remain,
// but the status/error tell the truth. A context cancellation is reported
// as job status cancelled and match error "cancelled". The message is
// framed as player language here — the ONE boundary for job errors.
func (im *Importer) failJob(jobID, matchID int64, stage, errMsg string, cancelled bool) {
	im.failJobWith(jobID, matchID, stage, playerJobError(stage, errMsg), cancelled)
}

// failJobWith is failJob for a message that is already player language (the
// map gate's "hasn't been extracted" text): it is recorded as given, with no
// stage frame added.
func (im *Importer) failJobWith(jobID, matchID int64, stage, errMsg string, cancelled bool) {
	status := models.JobFailed
	if cancelled {
		status = models.JobCancelled
	}
	// A cancelled import that created its match row takes the row away
	// again: a cancel leaves no failed row, the demo is offered as not
	// imported, and the partial data goes with it (see discardImportRow).
	discard, ownCopy := false, false
	if cancelled && matchID != 0 {
		discard, ownCopy = im.discardsOwnRow(jobID)
	}
	if discard {
		if err := im.discardImportRow(matchID, ownCopy); err != nil {
			terminalWrite("discard import", jobID, matchID, stage, err)
			discard = false
		}
	}
	// The match row's failed state FIRST, the job row's second: a reader
	// that sees the job failed (the poll behind every job-done wait) must
	// find the match row already carrying the same failure, and the two
	// writes are separate statements on separate connections from any
	// reader. The events below still fire after both.
	if matchID != 0 && !discard {
		if err := im.st.SetMatchStatus(matchID, models.StatusFailed, errMsg); err != nil {
			terminalWrite("match failed", jobID, matchID, stage, err)
		}
	}
	if discard {
		// The row is gone, so the job names no match: the problem list then
		// knows the import by its file, and a later import of it resolves it.
		if err := im.st.SetJobMatch(jobID, 0); err != nil {
			terminalWrite("unlink match", jobID, matchID, stage, err)
		}
		matchID = 0
	}
	if err := im.st.UpdateJob(jobID, status, stage, 0, errMsg); err != nil {
		terminalWrite(status, jobID, matchID, stage, err)
	}
	im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: matchID, Status: status, Error: errMsg})
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
}

// discardsOwnRow reports whether a cancelled job's own match row is removed
// rather than marked failed. Only an import the user cancelled qualifies: it
// created the row (ownRows), and a shutdown does not (it keeps the failed row
// with its reason, as before). ownCopy reports whether the job also made the
// demo's managed copy.
func (im *Importer) discardsOwnRow(jobID int64) (discard, ownCopy bool) {
	im.mu.Lock()
	defer im.mu.Unlock()
	ownCopy, created := im.ownRows[jobID]
	return created && !im.stopping, ownCopy
}

// discardImportRow removes a cancelled import's match row with everything
// the import wrote: the child rows (DeleteMatchData), the sidecar directory
// and, only when this import made it (ownCopy), the managed copy. A copy that
// was there before the import stays: it can be the only file of that demo. The
// job row keeps its cancelled status.
func (im *Importer) discardImportRow(matchID int64, ownCopy bool) error {
	m, err := im.st.GetMatch(matchID)
	if err != nil {
		return err
	}
	if err := im.st.DeleteMatchData(matchID); err != nil {
		return err
	}
	_ = os.RemoveAll(filepath.Join(im.sidecarDir, strconv.FormatInt(matchID, 10)))
	if ownCopy {
		_, _ = im.RemoveManagedDemo(m.SHA256)
	}
	return nil
}

// terminalWrite records a terminal job/match status write the store
// refused. Only a halted writer (fail-stop) can refuse one, so the row
// keeps its previous state: the discarded error is logged with the job,
// match and stage that never landed instead of dropped silently, so a
// row stuck mid-lifecycle can be traced to the failure that halted the
// store. The event pair still fires — a second write path around the
// writer would break the one-writer rule, so logging is the whole
// treatment here.
func terminalWrite(write string, jobID, matchID int64, stage string, err error) {
	slog.Error("library: terminal write refused", "write", write, "job", jobID, "match", matchID, "stage", stage, "error", err)
}

// emitEvent forwards to the injected Emit hook (nil-safe).
func (im *Importer) emitEvent(name string, data any) {
	if im.emit != nil {
		im.emit(name, data)
	}
}

// isDemoFilename reports whether a file NAME is an importable demo:
// .dem or .dem.zst, case-insensitive. The one extension rule — both
// validateImportPath (dialog/drop/typed paths) and the import-dir
// scanner apply it.
func isDemoFilename(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".dem") || strings.HasSuffix(lower, ".dem.zst")
}

// validateImportPath returns a user-facing reason the path cannot be
// imported, or "" when it looks importable. Existence only — no hashing.
func validateImportPath(path string) string {
	if !isDemoFilename(filepath.Base(path)) {
		return "unsupported file type (expected .dem or .dem.zst)"
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Sprintf("cannot access file: %v", err)
	}
	if info.IsDir() {
		return "not a file"
	}
	return ""
}

// infoCompanionCandidates returns the <demo>.info candidate paths in
// discovery order: the classic Valve match730 naming sits
// next to the demo with the .dem suffix replaced by .info; the other two
// candidates cover companions named after the full demo filename.
func infoCompanionCandidates(path string) []string {
	return []string{
		strings.TrimSuffix(path, ".dem.zst") + ".info",
		strings.TrimSuffix(path, ".dem") + ".info",
		path + ".info",
	}
}

// findInfoFile returns the first existing non-directory companion
// <demo>.info candidate, or "" when none exists.
func findInfoFile(path string) string {
	for _, c := range infoCompanionCandidates(path) {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// netKeyFromInfoFile discovers and extracts the chat decryption key from a
// <demo>.info companion. Missing/unreadable/unparseable
// companions never fail the import — they log and return nil (the demo
// imports without decryption).
func netKeyFromInfoFile(path string) []byte {
	infoPath := findInfoFile(path)
	if infoPath == "" {
		return nil
	}
	raw, err := os.ReadFile(infoPath) //nolint:gosec // path is the user-selected demo's sibling companion
	if err != nil {
		slog.Warn("library: read .info companion", "path", infoPath, "error", err)
		return nil
	}
	key, err := demoinfocs.MatchInfoDecryptionKey(raw)
	if err != nil {
		slog.Warn("library: extract chat decryption key", "path", infoPath, "error", err)
		return nil
	}
	return key
}

// encounterSource is where this importer's encounter build reads its inputs:
// the matches directory (each match's analysis sidecar) and the geometry.
func (im *Importer) encounterSource() encbuild.EncounterSource {
	return encbuild.EncounterSource{MatchesDir: im.sidecarDir, Geometry: im.encounterGeometry, MapHash: im.encounterMapHash}
}

// ReplayFacts is the match-level facts meta.json carries for the replay (the
// map, side switches, team names, roster, rounds and the timeline length), built
// from one extract. Each value equals what SaveExtracted stores for the same
// field (the store.Extracted* helpers), so the sidecar and the database agree at
// ready. Availability of static map assets is not a match fact: the replay asks
// for it at presentation time.
func ReplayFacts(em *models.ExtractedMatch) sidecar.MatchFacts {
	ct, t := store.ExtractedTeamNames(em)
	return sidecar.MatchFacts{
		DurationTicks: em.Match.DurationTicks,
		Map:           store.ExtractedMapName(em),
		SideSwitches:  em.Match.SideSwitches,
		MpMaxRounds:   em.Match.MpMaxRounds,
		TeamNames:     sidecar.TeamNames{CT: ct, T: t},
		Roster:        rosterEntries(store.ExtractedRoster(em)),
		Rounds:        roundFacts(store.ExtractedRounds(em)),
		RoundSides:    roundSideFacts(em.RoundSides),
	}
}

// roundSideFacts maps the extract's per-round side samples onto the sidecar's
// RoundSide entries, as SaveExtracted writes round_player_sides: the same rows,
// NUL bytes scrubbed, in (round, steamID) order (the store's read order).
func roundSideFacts(in []models.RoundPlayerSide) []sidecar.RoundSide {
	out := make([]sidecar.RoundSide, 0, len(in))
	for _, rs := range in {
		out = append(out, sidecar.RoundSide{
			Round:   rs.Round,
			SteamID: strings.ReplaceAll(rs.SteamID, "\x00", ""),
			Side:    strings.ReplaceAll(rs.Side, "\x00", ""),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		return out[i].SteamID < out[j].SteamID
	})
	return out
}

// ReplayEvents is the replay's import-time event payload (events.json, sounds.json,
// generic.json): the chat lines and blind durations, the sound rows, and the
// generic rows Replay reads, each built from the store helpers that mirror
// SaveExtracted's inserts. The golden test compares these against the store reads.
func ReplayEvents(em *models.ExtractedMatch) sidecar.ReplayEvents {
	var ev sidecar.ReplayEvents
	for _, c := range store.ExtractedChatRows(em) {
		ev.Chat = append(ev.Chat, sidecar.ChatFact{ID: c.ID, Tick: c.Tick, Round: c.Round, SteamID: c.SteamID, Name: c.Name, Text: c.Text, Kind: c.Kind, Channel: c.Channel, Decrypted: c.Decrypted})
	}
	for _, s := range store.ExtractedSoundRows(em) {
		ev.Sounds = append(ev.Sounds, sidecar.SoundFact{Tick: s.Tick, Round: s.Round, SteamID: s.SteamID, Kind: s.Kind, Material: s.Material, TeamPrefix: s.TeamPrefix})
	}
	for _, b := range store.ExtractedBlindFlashes(em) {
		ev.Blinds = append(ev.Blinds, sidecar.BlindFact{Seq: b.Seq, Ms: b.Ms})
	}
	replayNames := make(map[string]bool, len(sidecar.ReplayGenericNames))
	for _, n := range sidecar.ReplayGenericNames {
		replayNames[n] = true
	}
	for _, g := range store.ExtractedGenericEvents(em) {
		if !replayNames[g.Name] {
			continue
		}
		f := sidecar.GenericFact{Name: g.Name, Tick: g.Tick, Round: g.Round, RowID: g.RowID}
		f.EntityID, f.X, f.Y = replayGenericPayload(g.PayloadJSON)
		if sidecar.StoresGenericPayload(g.Name) {
			f.Payload = g.PayloadJSON
		}
		ev.Generic = append(ev.Generic, f)
	}
	return ev
}

// replayGenericPayload extracts the payload fields Replay reads from one generic
// row, with the frontend's rules (world.js genericEntityId and genericPosition).
// This coercion stays at the producer as a documented rule: entity id and
// position are match facts the sidecar stores as typed columns (EntityID, X, Y),
// not display text. The display label and who are NOT computed here; Replay
// derives them from the stored payload (lib/replay/eventlabels.js):
// entityid is a positive number once coerced like JavaScript's Number(); the
// position needs both x and y to be numbers. Anything else is nil.
func replayGenericPayload(payload string) (entity, x, y *float64) {
	var p map[string]any
	if err := json.Unmarshal([]byte(payload), &p); err != nil || p == nil {
		return nil, nil, nil
	}
	if id, ok := jsNumber(p["entityid"]); ok && id > 0 && !math.IsInf(id, 0) {
		entity = &id
	}
	px, okX := p["x"].(float64)
	py, okY := p["y"].(float64)
	if okX && okY {
		x, y = &px, &py
	}
	return entity, x, y
}

// jsNumber coerces a decoded JSON value the way JavaScript's Number() does for the
// values a payload carries: numbers as is, booleans to 1 or 0, strings parsed (an
// unparsable string is NaN, so not ok), and null or other types not ok.
func jsNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// roundFacts converts the stored round rows into the sidecar's round facts.
func roundFacts(rows []models.Round) []sidecar.RoundFact {
	out := make([]sidecar.RoundFact, 0, len(rows))
	for _, r := range rows {
		out = append(out, sidecar.RoundFact{
			Number: r.Number, Winner: r.Winner, Reason: r.Reason,
			BombSite: r.BombSite, StartTick: r.StartTick, EndTick: r.EndTick, FreezeEndTick: r.FreezeEndTick,
		})
	}
	return out
}

// rosterEntries converts the stored roster rows into the sidecar's entries.
func rosterEntries(rows []models.PlayerRef) []sidecar.RosterEntry {
	out := make([]sidecar.RosterEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, sidecar.RosterEntry{SteamID: r.SteamID, Name: r.Name, Side: r.Side, IsBot: r.IsBot})
	}
	return out
}
