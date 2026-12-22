// workstate.svelte.js — THE background-work aggregate behind the floating
// corner indicator (App's .wk-pill): which sources are running, the
// single display snapshot the pill renders, dismissal, the settle delay,
// the metric spool, and the held failure line.
//
// Deliberately PLAIN JS despite the .svelte.js name (the viewstate.svelte.js
// precedent): the module holds NO runes — `node --test` and the jsdom
// drivers import it raw, and a rune in here would break every plain-node
// import (App copies the snapshot into its own $state through
// subscribeWork).
//
// The eight sources (owner ruling 2026-11-17 — all of them; hold added
// 2026-12-07 with the free-memory gate; visibility added with the encounter
// build moving to analysis). Ordinary analysis is NOT one of them: a
// background recompute is light work (no budget token, no heavy-work
// indicator), so its spectra:analysis-* events never drive the pill:
//   jobs      — spectra:job-progress / job-done through services.js's
//               canonical jobProgress store (map empty = done).
//   metrics   — spectra:metric-progress / metric-done through the
//               canonical metricProgress store (the named metrics' entries
//               clear on metric-done, so the map empties when every read
//               that reported has closed); a read that computes a unit
//               starts it, and the read's close ends it. GATED (owner,
//               2026-12-13): this indicator exists for heavy work behind
//               the budget token system, and a read-gate compute is light
//               read-path work (no token), so metric activity lights the
//               pill only after METRIC_SPOOL_MS of CONTINUOUS activity —
//               a first-open burst ends first and never surfaces, a
//               genuinely heavy user-authored metric does — and while
//               metrics are the only active source the chip is always
//               indeterminate with the existing "compute" stage label (a
//               metric's k/N belongs to that metric's own cell chip).
//   hold      — spectra:work-hold through services.js's work-hold store:
//               how many jobs the free-memory gate is holding back. A
//               VISIBILITY source only — a held job is not running, so it
//               carries no progress point (never in determinate()'s
//               activeSources); it exists so the pill stays up and can
//               show its "system memory low" line while work waits.
//   visibility — spectra:encounter-build (services.js's encounter-build
//               store): a recompute batch that rebuilds stale encounter
//               windows. ONE steady state per batch (true at its start,
//               false at its last member), never per match. Like hold it is
//               a visibility source only: no progress point.
//   assets    — runWork-wrapped: services.js's three extractors (the
//               canonical wrapper layer — covers extractAllAssets callers
//               AND Replay's direct auto-extract of icons).
//   scan      — runWork-wrapped inside services.listDemoFiles.
//   heatmap   — runWork-wrapped at Heatmaps' generate call site (it has
//               TWO binding paths — GetHeatmap and GetHeatmapKD — so the
//               one call site wraps both).
//   compile   — every user-component compile (the save-time check, the
//               live check, a preview's load), wrapped through the compile
//               client's tracker (ruling 47): the same indicator, no
//               determinate figure, no time limit. Cancel ends it.
// spectra:asset-progress / scan-progress / heatmap-progress are
// progress-ONLY channels (no begin signal) — they are NOT begin sources
// here; the wrapped call's start is the begin.
//
// ONE canonical helper: runWork(source, promise) below. assets.js adds
// reportWorkError for its AGGREGATED outcome (extractAllAssets resolves
// {error} instead of rejecting).
//
// The ESM cycle services.js ⇄ workstate.svelte.js is deliberate and
// benign: services wraps its long calls through runWork, this module
// reads the two progress stores through subscribeJobProgress /
// subscribeMetricProgress. Neither side calls the other at module-eval
// time (services' wraps run only when a wrapped call is made; wire() runs
// on first subscribeWork), so evaluation order never matters.
//
// Visibility rules (owner answers Q1–Q4, 2026-11-17):
//   * visible ⇔ some source active ∧ not dismissed, OR a held error
//     (a failure is never hidden — Q2);
//   * per-source idle→busy clears `dismissed` (a NEW source re-shows the
//     pill); a same-source update (a second job while jobs already run)
//     never re-shows it (Q3);
//   * when the LAST source goes idle the pill hides after a ~400 ms
//     settle window (queued-behind-parallelism gaps and chained runs —
//     Q4) and `dismissed` resets to false, so the next start shows fresh;
//     an idle pill holding an error does NOT hide until dismissed (Q2);
//   * dismissWork (the pill's ✕) hides now and clears the held error;
//     a later failure re-shows it (reportWorkError resets dismissal);
//   * metrics are the one gated source (owner, 2026-12-13): their
//     idle→busy edge does NOT lift dismissal and does NOT show the pill
//     on its own — unspooled metric activity falls through to the idle
//     branch (a pill left up by a just-finished job still settles away
//     instead of being pinned by a light burst) and never cancels a
//     pending hide. The metrics Q3 edge ("a NEW source re-shows a
//     dismissed pill") moved to the SPOOL EXPIRY: the timer clears
//     `dismissed` and evaluates.
//
// Aggregation for the chip (Q1): determinate progress only when exactly
// ONE source is active and it is jobs with a single entry in its store —
// its job-wide 0..1 point (or done/total) and its stage ride StatusChip
// (progress 0 = the indeterminate bar per StatusChip's contract). Metrics
// leave the active-source count AND the figure arm (owner, 2026-12-13):
// metric work beside a job never blanks the job's point, and metrics as
// the sole active source render the steady indeterminate "compute" chip.
// Two determinate stores, or any other active source, shows indeterminate
// — no invented cross-source math.
import {
  subscribeJobProgress,
  subscribeMetricProgress,
  subscribeWorkHold,
  subscribeEncounterBuild,
  errText,
} from './services.js';
import { setCompileTracker } from './componentruntime/compileclient.js';

// The settle window: hide only after the aggregate stays empty this long.
// Test seam: the unit test and the app-dock driver wait it out with a
// real sleep (the preload.test.js precedent — no fake-timer infra exists
// in this suite), asserting the pill is still up BEFORE the window and
// gone after it.
const SETTLE_MS = 400;

// The metric spool (owner, 2026-12-13): metric work lights the pill only
// after this long of CONTINUOUS activity. A first-open match's read-gate
// burst (light, no budget token, sub-second churn) ends before the window
// and never surfaces; a genuinely heavy user-authored metric keeps the
// window running and does. Armed on the store's empty→non-empty edge,
// cleared on non-empty→empty (so a gap restarts the window).
const METRIC_SPOOL_MS = 2000;

// Wrapped sources: refcounted live runs (concurrent same-source runs
// never double the display — busy ⇔ count > 0).
const counts = new Map(); // source -> live run count
let wrappedLive = 0; // how many wrapped sources currently have count > 0

// Event-driven sources.
let jobsActive = false;
let metricsActive = false;
// metricsSince — epoch ms when the CURRENT continuous metric burst began
// (0 = none), the spool's clock. spoolTimer — its one-shot expiry: at
// METRIC_SPOOL_MS it lifts dismissal (the metrics Q3 edge) and evaluates,
// which shows the pill through metricsSpooled(). spooled — that expiry
// has run for the CURRENT burst (set by the timer itself, never
// re-derived from the wall clock there: a timer edge can land a hair
// before Date.now() has advanced a full window).
let metricsSince = 0;
let spoolTimer = null;
let spooled = false;
// holdCount — how many jobs the free-memory gate is holding back right
// now (spectra:work-hold, services.js's work-hold store). It is a
// VISIBILITY source, not a progress source: a held job is not running,
// so it never contributes a determinate point (it is deliberately not
// in determinate()'s activeSources) — it only keeps the pill up so its
// "system memory low" line can be seen, and it lifts dismissal on its
// 0→N transition like every other source.
let holdCount = 0;
// encounterBuildActive — a stale encounter build batch is rebuilding windows
// (spectra:encounter-build). A visibility source: steady, no progress point.
let encounterBuildActive = false;
let jobsSnap = new Map(); // jobId -> payload (determinate read)

let dismissed = false;
let error = '';
let visible = false;
let hideTimer = null;

const subs = new Set();
let wired = false;

// Raw activity: SOME source is running (whatever it is worth showing).
// Any running source blocks the last-idle dismissal reset.
function anyActive() {
  return jobsActive || metricsActive || wrappedLive > 0 || holdCount > 0 || encounterBuildActive;
}

// metricsSpooled — the current metric burst has run continuously for at
// least METRIC_SPOOL_MS (the spool's whole point: light metric work is
// invisible until it proves heavy). The window's end is authoritative
// from its timer (`spooled`); the elapsed clause only covers an
// event-driven evaluate landing on the far side of the window.
function metricsSpooled() {
  return metricsActive && (spooled || (metricsSince > 0 && Date.now() - metricsSince >= METRIC_SPOOL_MS));
}

// showable — the show branch's predicate: any NON-metric source active OR
// metrics spooled. Unspooled metric activity is light work: it neither
// shows the pill nor cancels a pending hide, so a pill left up by a
// just-finished job still settles away (the idle branch below) instead of
// being pinned by a first-open burst.
function showable() {
  return jobsActive || wrappedLive > 0 || holdCount > 0 || encounterBuildActive || metricsSpooled();
}

// The pill's display snapshot. status 'failed' + the held message when an
// error is in hand; 'running' + the aggregate point otherwise. `hold` is
// the free-memory gate's held-job count (0 = nothing held) — the
// addendum line's condition.
function snapshot() {
  const det = determinate();
  return {
    visible,
    error,
    status: error ? 'failed' : 'running',
    progress: error ? null : det.progress,
    stage: error ? '' : det.stage,
    hold: holdCount,
  };
}

// Determinate read: exactly one active source AND it is jobs with a
// single entry → that entry's job-wide point + stage; anything else is
// 0 (StatusChip's indeterminate bar — never a fabricated aggregate).
// Metrics never carry a figure here (owner, 2026-12-13): they leave the
// active-source count and the figure arm, so metric work beside a job
// leaves the job's point intact, and metrics as the ONLY active source
// return the steady indeterminate bar with the existing "compute" stage
// label (their k/N belongs to the metric's own cell chip).
// The zero-width stages the pill does not give a bar of their own: decompress
// is the head of parse and analyze_wait the head of analyze (the job-row
// stage names stay as the backend sends them).
const PILL_PHASE = { decompress: 'parse', analyze_wait: 'analyze' };

function determinate() {
  const activeSources =
    (jobsActive ? 1 : 0) + (wrappedLive > 0 ? 1 : 0) + (encounterBuildActive ? 1 : 0);
  if (metricsActive && activeSources === 0) return { progress: 0, stage: 'compute' };
  if (activeSources !== 1) return { progress: 0, stage: '' };
  if (jobsActive && jobsSnap.size === 1) {
    const p = jobsSnap.values().next().value;
    // stagePoint is the stage's own 0..1 point (restarts at each phase, so the
    // pill's bar fills once per phase); old payloads without it fall back to
    // the job-wide point.
    const point = p && typeof p.stagePoint === 'number' ? p.stagePoint : p && p.progress;
    const stage = (p && p.stage) || '';
    return { progress: typeof point === 'number' ? point : 0, stage: PILL_PHASE[stage] || stage };
  }
  return { progress: 0, stage: '' };
}

function emit() {
  const snap = snapshot();
  for (const fn of subs) fn(snap);
}

function clearHide() {
  if (hideTimer != null) {
    clearTimeout(hideTimer);
    hideTimer = null;
  }
}

function scheduleHide() {
  if (hideTimer != null) return;
  hideTimer = setTimeout(() => {
    hideTimer = null;
    // The window is a pure "stayed empty" check: any SHOWABLE activity
    // (a non-metric source, or metric activity that has spooled — an
    // unspooled light burst deliberately does NOT cancel the hide) or a
    // held error that arrived meanwhile keeps the timer from
    // rescheduling here (evaluate() cleared it on the way in).
    if (showable() || error) return;
    visible = false;
    dismissed = false; // last-idle reset — the next start shows fresh (Q3)
    emit();
  }, SETTLE_MS);
}

// The one transition routine — every state mutation ends here.
function evaluate() {
  if (showable()) {
    clearHide();
    visible = !dismissed;
  } else if (error) {
    // Never hide a failure: the pill holds the error line until the ✕ (or
    // a later failure supersedes it), regardless of the settle window.
    clearHide();
    visible = true;
  } else if (visible) {
    scheduleHide(); // idle now, but inside the settle window (Q4)
  } else if (!anyActive()) {
    // Already hidden AND truly idle: reset for the next run (Q3). Light
    // (unspooled) metric activity does NOT reach this branch — a
    // dismissal stays lifted until the metrics end or spool out.
    dismissed = false;
  }
  emit();
}

// Per-source idle→busy transition: a NEW source re-shows a dismissed pill
// (Q3). Called only on a real false→true flip (and by reportWorkError —
// a failure lifts dismissal the same way, Q2).
function clearDismissed() {
  dismissed = false;
}

function setJobsActive(next) {
  if (next === jobsActive) return;
  jobsActive = next;
  if (next) clearDismissed();
}

function setMetricsActive(next) {
  if (next === metricsActive) return;
  metricsActive = next;
  // NO clearDismissed() here (owner, 2026-12-13): the metrics Q3 edge is
  // the spool's EXPIRY — armSpool's timer below — so a light burst never
  // re-shows a dismissed pill on its own.
}

// armSpool / clearSpool — the metric spool's edges, driven only by
// wire()'s metric callback (empty→non-empty arms, non-empty→empty
// clears, so a gap in activity restarts the window).
function armSpool() {
  metricsSince = Date.now();
  spooled = false;
  clearSpoolTimer();
  const since = metricsSince;
  spoolTimer = setTimeout(() => {
    spoolTimer = null;
    // Only the SAME continuous burst may expire into visibility (a burst
    // that ended and restarted re-armed with a fresh clock).
    if (!metricsActive || metricsSince !== since) return;
    spooled = true; // the window has run — no wall-clock re-derivation
    clearDismissed(); // the metrics Q3 edge: a heavy metric re-shows it
    evaluate();
  }, METRIC_SPOOL_MS);
}

function clearSpool() {
  metricsSince = 0;
  spooled = false;
  clearSpoolTimer();
}

function clearSpoolTimer() {
  if (spoolTimer != null) {
    clearTimeout(spoolTimer);
    spoolTimer = null;
  }
}

// setHold — the free-memory gate's count. A 0→N transition is a NEW
// source, so it re-shows a dismissed pill (Q3) and keeps it up until the
// hold clears; a count change (1→2) never re-shows anything (a same-
// source update, Q3) — it only refreshes the number the addendum shows.
function setHold(next) {
  if (next === holdCount) return;
  const rising = next > 0 && holdCount === 0;
  holdCount = next;
  if (rising) clearDismissed();
}

// runWork — THE one source wrapper (cited by the wrapping sites):
// marks `source` busy for the promise's whole life, reports a rejection
// as the held error line (Q2) and rethrows it untouched for the caller's
// own error slot.
export function runWork(source, promise) {
  const prev = counts.get(source) || 0;
  counts.set(source, prev + 1);
  if (prev === 0) {
    clearDismissed(); // THIS source's idle→busy transition (Q3)
    wrappedLive++;
  }
  evaluate();
  return Promise.resolve(promise).then(
    (v) => {
      endWork(source);
      return v;
    },
    (e) => {
      reportWorkError(errText(e));
      endWork(source);
      throw e;
    },
  );
}

function endWork(source) {
  const prev = counts.get(source) || 0;
  if (prev <= 0) return;
  counts.set(source, prev - 1);
  if (prev - 1 === 0) wrappedLive--;
  evaluate();
}

// Component compiles (ruling 47) run through the compile client, which knows
// nothing of this module (it must load in plain node). This registers the
// tracker once: each compile is runWork('compile', …) for its whole life.
setCompileTracker((promise) => runWork('compile', promise));

// reportWorkError — the held failure line (Q2): replaces any previous
// message and re-shows a dismissed pill (a failure is never hidden).
export function reportWorkError(msg) {
  const text = String(msg == null ? '' : msg).trim();
  if (!text) return;
  error = text;
  clearDismissed(); // reset dismissal: the failure must be seen
  evaluate();
}

// dismissWork — the pill's ✕: hide now, drop the held error, keep the
// running work untouched (Q1/Q2 — dismissal hides the INDICATOR, never
// the work).
export function dismissWork() {
  dismissed = true;
  error = '';
  visible = false;
  clearHide();
  emit();
}

// subscribeWork hands cb the current snapshot immediately and on every
// change (the services.js store pattern); returns the unsubscribe fn
// ($effect cleanup). The FIRST subscription wires the event sources.
export function subscribeWork(cb) {
  wire();
  subs.add(cb);
  cb(snapshot());
  return () => subs.delete(cb);
}

function wire() {
  if (wired) return;
  wired = true;
  // jobs: the canonical store's snapshot IS the busy signal (map empty =
  // done); every tick also refreshes the determinate read.
  subscribeJobProgress((snap) => {
    jobsSnap = snap;
    setJobsActive(snap.size > 0);
    evaluate();
  });
  subscribeMetricProgress((snap) => {
    // The spool's edges (owner, 2026-12-13): empty→non-empty arms the
    // window, non-empty→empty clears it. Only a REAL flip re-arms — a
    // second metric joining a burst is a same-source update.
    const on = snap.size > 0;
    if (on !== metricsActive) {
      if (on) armSpool();
      else clearSpool();
    }
    setMetricsActive(on);
    evaluate();
  });
  // hold: the free-memory gate's held-job count (services.js's work-hold
  // store — the canonical event path, same shape as the job store). The
  // count arriving here is ALWAYS the truth: Go publishes on changes
  // only, and the store hands the current value on subscribe.
  subscribeWorkHold((n) => {
    setHold(n);
    evaluate();
  });
  // visibility: the encounter-build batch's steady state (services.js's
  // encounter-build store). Its idle→busy edge re-shows a dismissed pill, like
  // every other source.
  subscribeEncounterBuild((on) => {
    if (on && !encounterBuildActive) clearDismissed();
    encounterBuildActive = on;
    evaluate();
  });
}

// resetWorkState — the cross-test isolation hook (the resetViewState()
// discipline): wipes every source, the dismissal, the metric spool and
// any pending hide timer, and emits so a mounted App's pill re-renders.
// The wire stays (event listeners are idempotent for the process).
export function resetWorkState() {
  clearHide();
  clearSpool(); // the spool timer + its clock (the cross-test seam)
  counts.clear();
  wrappedLive = 0;
  jobsActive = false;
  metricsActive = false;
  holdCount = 0;
  encounterBuildActive = false;
  jobsSnap = new Map();
  dismissed = false;
  error = '';
  visible = false;
  emit();
}
