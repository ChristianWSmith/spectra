// probereport — the probe's FILE sink. The on-screen HUD is for a human;
// this module ships the same measurements as one JSON report to the backend
// (POST /api/probe/report, handled by probesink.go), which writes
// <data>/probe/latest.json and a timestamped copy, so a scripted run can be
// read from disk (`make probe-run`, see AGENTS.md "Commands").
//
// WHEN a report is sent, for an ARMED probe (frameProbe.armed, set by
// App.svelte when ?probe=1 latches anywhere in the session's start hash) and
// once PER REPLAY OPEN (one startProbeReport per engine; each open starts
// from a clean probe, so its numbers are its own):
//   '10s' / '30s' — 10 s and 30 s after play start;
//   'exit'        — at SPECTRA_PROBE_EXIT_AFTER seconds after play start,
//                   when the backend asked for it (GET /api/probe/config);
//                   the backend quits on this one;
//   'close'       — replay teardown / unmount (a re-open tears the previous
//                   engine down first, so its final report is written too);
//   'unload'      — pagehide / beforeunload, once per reporter: a COMPACT
//                   report (summary + environment; no timeline or mark
//                   events) so it fits the keepalive limit below.
// Disabled or not armed: every function here is a no-op (no fetch, no
// timer, no listener).
//
// REPORT SHAPE (top-level keys):
//   schema (1), reason, matchId (string), sinceMs (ms since play start at
//   send, null before play), playStarted (bool), environment
//   { userAgent, dpr, canvas {w,h}, soundBankWarmAtOpen, soundBankAtOpen,
//     soundBank (progress() at send) },
//   summary   — frameProbe.summarize(): draws, frames, gaps, longtasks,
//               raster, phases (per-bucket), marks (suspect marks),
//   timeline  — { cap, dropped, markOverflow, frames: [{t, ms, draw, marks,
//               skip?}] }  (frameprobe.js TIMELINE),
//   markEvents — { cap, dropped, events: [{t, name, ms}] }.
//   switches  — ONLY in a top-level switch session (switchprobe.js, make
//               probe-run SWITCH=1): { steps: [{ name, startMs, endMs,
//               durationMs, frames: { n, medianMs, p95Ms, maxMs, jank } }],
//               marks: [{ name, t }] } (ms since the driver armed). Absent
//               from every other report.

import { frameProbe } from './frameprobe.js';
import { warmWalkProbe } from '../warmwalkprobe.js';
import { closeReopenProbe } from './closereopenprobe.js';

export const PROBE_REPORT_PATH = '/api/probe/report';
export const PROBE_CONFIG_PATH = '/api/probe/config';
// Scheduled report times after play start, in seconds.
export const PROBE_REPORT_TIMES_S = [10, 30];
// A play that has not started this long after the engine is ready (autoplay
// held, sound gate, window inactive) starts the clock anyway: the report is
// still written, with playStarted false.
export const PROBE_CLOCK_FALLBACK_MS = 5000;
// fetch(keepalive) refuses bodies over 64 KiB (the engine rejects the promise,
// silently, so the report never arrives). Larger reports go without keepalive.
export const PROBE_KEEPALIVE_MAX_BYTES = 60000;

const NOOP = Object.freeze({ stop() {} });

// r2 — round a number to 0.01 (keeps the JSON small); null/undefined stay null.
const r2 = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 100) / 100 : null);

// buildProbeReport — the pure report object (no clock reads except through
// the injected probe). Exported for tests.
// compact — the unload report: summary + environment only. The timeline and
// the mark events are what make a report large (a full session is ~1 MB), and
// an unload send can only ride keepalive under PROBE_KEEPALIVE_MAX_BYTES.
// `compact: true` on the report says the arrays were left out on purpose.
export function buildProbeReport({
  reason,
  matchId,
  sinceMs,
  playStarted,
  environment,
  probe = frameProbe,
  walk = warmWalkProbe,
  compact = false,
  switches = null,
}) {
  const snap = probe.timelineSnapshot();
  const summary = probe.summarize();
  // The staggered warm walk (warmwalkprobe.js) is page-scoped: it ran at boot,
  // before any replay open, so it is carried in every report's summary.
  summary.warmWalk = walk.summary();
  const report = {
    schema: 1,
    reason: String(reason),
    matchId: matchId == null ? '' : String(matchId),
    sinceMs: r2(sinceMs),
    playStarted: playStarted === true,
    environment: environment ?? {},
    summary,
  };
  if (switches) report.switches = switches;
  if (compact) {
    report.compact = true;
    report.timeline = { cap: snap.cap, dropped: snap.dropped, markOverflow: snap.markOverflow, frames: [] };
    report.markEvents = { cap: snap.markEvents.cap, dropped: snap.markEvents.dropped, events: [] };
    return report;
  }
  report.timeline = {
    cap: snap.cap,
    dropped: snap.dropped,
    markOverflow: snap.markOverflow,
    frames: snap.frames.map((e) => {
      const out = { t: r2(e.t), ms: r2(e.ms), draw: r2(e.draw), marks: e.marks.map((m) => ({ name: m.name, ms: r2(m.ms) })) };
      if (e.skip) out.skip = e.skip;
      return out;
    }),
  };
  report.markEvents = {
    cap: snap.markEvents.cap,
    dropped: snap.markEvents.dropped,
    events: snap.markEvents.events.map((ev) => ({ t: r2(ev.t), name: ev.name, ms: r2(ev.ms) })),
  };
  return report;
}

// sendProbeReport — POST the report. keepalive lets a beforeunload send
// outlive the page where the engine allows it. Never throws: a failed
// send (no fetch, no backend route, the harness) is silently dropped.
export function sendProbeReport(report, fetchImpl = globalThis.fetch) {
  if (typeof fetchImpl !== 'function') return Promise.resolve(null);
  let body;
  try {
    body = JSON.stringify(report);
  } catch {
    return Promise.resolve(null);
  }
  try {
    return Promise.resolve(
      fetchImpl(PROBE_REPORT_PATH, {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body,
        keepalive: body.length <= PROBE_KEEPALIVE_MAX_BYTES,
      }),
    ).catch(() => null);
  } catch {
    return Promise.resolve(null);
  }
}

// startProbeReport — arm the reporter for one replay engine. Returns
// { stop(reason = 'close') }: stop sends the final report and removes the
// timers and the beforeunload listener. Returns the no-op object when the
// probe is off or not armed.
export function startProbeReport({
  engine,
  matchId,
  environment = () => ({}),
  probe = frameProbe,
  fetchImpl = globalThis.fetch,
  win = globalThis,
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (h) => clearTimeout(h),
  now = () => performance.now(),
} = {}) {
  if (!probe || !probe.armed || !probe.enabled || !engine) return NOOP;
  // A new open starts from a clean probe: the samples, the phase buckets and
  // the timeline of the previous replay are gone (the previous reporter's
  // 'close' report went out at its teardown, before this call).
  if (typeof probe.reset === 'function') probe.reset();
  // Dev-only close-and-reopen driver (closereopenprobe.js): a no-op unless
  // the session armed it; flushes the marks queued across the close.
  closeReopenProbe.onReplayOpen();

  let playAt = null; // clock origin: the first play, or the fallback (engine ready)
  let playStarted = false; // true once the engine was seen playing
  let exitSec = 0; // from the backend's config; 0 = no exit requested
  let stopped = false;
  const timers = [];
  let offChange = null;

  const emit = (reason, compact = false) => {
    const report = buildProbeReport({
      reason,
      matchId,
      sinceMs: playAt == null ? null : now() - playAt,
      playStarted,
      environment: environment(),
      probe,
      compact,
    });
    sendProbeReport(report, fetchImpl);
  };

  const schedule = (sec, reason) => {
    timers.push(setTimer(() => emit(reason), sec * 1000));
  };
  const scheduleExit = () => {
    if (playAt != null && exitSec > 0) schedule(exitSec, 'exit');
  };
  let fallbackTimer = null;
  const startClock = () => {
    if (playAt != null) return;
    playAt = now();
    if (fallbackTimer) clearTimer(fallbackTimer);
    closeReopenProbe.onPlayStart();
    for (const s of PROBE_REPORT_TIMES_S) schedule(s, `${s}s`);
    scheduleExit();
  };

  // pagehide and beforeunload both mean the page is going away; one compact
  // unload report per reporter (the second event would only repeat it).
  let unloadSent = false;
  const onUnload = () => {
    if (unloadSent || stopped) return;
    unloadSent = true;
    emit('unload', true);
  };

  // Config first (the backend arms its exit backstop on this GET, and
  // accepts reports only after it). Failure = no exit, reports still go.
  if (typeof fetchImpl === 'function') {
    Promise.resolve(fetchImpl(PROBE_CONFIG_PATH))
      .then((r) => (r && r.ok ? r.json() : null))
      .then((c) => {
        if (stopped || !c) return;
        const n = Number(c.exitAfterSec);
        if (Number.isFinite(n) && n > 0) {
          exitSec = n;
          scheduleExit();
        }
      })
      .catch(() => {});
  }

  offChange = engine.onChange((st) => {
    if (stopped || !st || !st.playing || playStarted) return;
    playStarted = true;
    startClock();
  });
  // Fallback: play never observed → the clock starts from engine-ready.
  fallbackTimer = setTimer(() => {
    if (!stopped) startClock();
  }, PROBE_CLOCK_FALLBACK_MS);
  timers.push(fallbackTimer);
  if (win && typeof win.addEventListener === 'function') {
    win.addEventListener('beforeunload', onUnload);
    win.addEventListener('pagehide', onUnload);
  }

  return {
    stop(reason = 'close') {
      if (stopped) return;
      stopped = true;
      for (const h of timers) clearTimer(h);
      timers.length = 0;
      if (offChange) offChange();
      if (win && typeof win.removeEventListener === 'function') {
        win.removeEventListener('beforeunload', onUnload);
        win.removeEventListener('pagehide', onUnload);
      }
      emit(reason);
    },
  };
}
