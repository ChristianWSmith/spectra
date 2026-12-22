// Tests for lib/workstate.svelte.js — the background-work aggregate
// behind the floating corner indicator: the visibility rule
// (visible ⇔ some source active ∧ not dismissed, plus the held-error
// override), the per-source refcount of runWork, dismissal, the new-
// source re-show, the last-idle hide + dismissal reset, the ~400 ms
// settle window, the metric spool (light metric work stays hidden for
// METRIC_SPOOL_MS of continuous activity, then shows a steady
// indeterminate "compute" chip), the held failure line (never hidden),
// and the determinate-vs-indeterminate aggregation for the chip.
// Run: node --test src/lib/workstate.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();

// Same redirection as jobprogress.test.js: the real bindings/event bus
// only exist inside a live Wails app; the stubs are per-process.
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const work = await import('./workstate.svelte.js');
const services = await import('./services.js');
const { fire } = await import('../../test/stubs/wails-runtime.mjs');
const bindings = await import('../../test/stubs/bindings.mjs');

const SETTLE = 400;
// workstate's METRIC_SPOOL_MS, mirrored like SETTLE (the constant is
// module-private; the spool tests wait it out with a real sleep).
const SPOOL = 2000;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// One subscriber for the whole file — the latest snapshot is the read.
let last = null;
work.subscribeWork((s) => (last = s));

// Every test starts from a clean slate (the wire stays — idempotent).
// The stores in services.js are PROCESS-scoped like the real event bus —
// a job/metric/analysis entry a previous test left behind would keep its
// source active, so each test first drives those stores to empty through
// the same events the backend would send.
test.beforeEach(() => {
  for (const jobId of [1, 2, 3]) fire('spectra:job-done', { jobId });
  fire('spectra:metric-done', { metricIds: ['m1', 'm2'] });
  fire('spectra:work-hold', 0); // the free-memory hold store is process-scoped too
  work.resetWorkState();
  bindings.resetCalls();
  // The bindings stub only implements the methods other suites use;
  // listDemoFiles scripts itself directly on the namespace object.
  bindings.LibraryService.ListDemoFiles = async () => [];
  bindings.handlers.ExtractIcons = async () => ({ count: 120, note: '' });
  bindings.handlers.ExtractSounds = async () => ({ count: 45, note: '' });
});

test('hidden at rest; a job-progress turns the pill on with its determinate point', () => {
  assert.equal(last.visible, false, 'fresh state is hidden');
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.42 });
  assert.equal(last.visible, true, 'active work shows the pill');
  assert.equal(last.status, 'running');
  assert.equal(last.progress, 0.42, 'the single live job drives the chip');
  assert.equal(last.stage, 'parse');
  assert.equal(last.error, '');
});

test('determinate aggregation: one entry only — a second job or another source falls back to indeterminate', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.42 });
  assert.equal(last.progress, 0.42);
  fire('spectra:job-progress', { jobId: 2, stage: 'store', progress: 0.9 });
  assert.equal(last.visible, true, 'two jobs still show the pill');
  assert.equal(last.progress, 0, 'two determinate entries → indeterminate, no invented aggregate');
  fire('spectra:job-done', { jobId: 2 });
  assert.equal(last.progress, 0.42, 'back to the single live job');
  // Metric work beside the job leaves the job's point intact: metrics
  // left the active-source count and the figure arm (owner, 2026-12-13).
  fire('spectra:metric-progress', { metricId: 'm1', stage: 'compute', done: 1, total: 4 });
  assert.equal(last.progress, 0.42, 'metrics beside a job leave the job’s point');
  assert.equal(last.stage, 'parse', 'the job’s stage rides on, too');
  fire('spectra:metric-done', { metricIds: ['m1'] });
  assert.equal(last.progress, 0.42, 'metrics finished → the job’s point again');
  fire('spectra:job-done', { jobId: 1 });
});

// The metric spool (owner, 2026-12-13): metric work is light read-path
// work (no budget token), so it lights the pill only after METRIC_SPOOL_MS
// of CONTINUOUS activity — and while metrics are the only active source
// the chip is always indeterminate with the existing "compute" stage
// label (a metric's k/N belongs to that metric's own cell chip).
test('metric activity spools: hidden inside the window, then a steady indeterminate compute chip', async () => {
  fire('spectra:metric-progress', { metricId: 'm1', stage: 'compute', done: 0, total: 2 });
  assert.equal(last.visible, false, 'inside the window a metric burst shows nothing');
  await sleep(SPOOL + 50);
  assert.equal(last.visible, true, 'continuous metric activity past the spool shows the pill');
  assert.equal(last.progress, 0, 'metrics as the sole source are always indeterminate');
  assert.equal(last.stage, 'compute', 'the existing computing label (no new copy)');
  // The entry set churns (reads report and close per chunk) — the chip
  // never turns that into a figure.
  fire('spectra:metric-progress', { metricId: 'm2', stage: 'compute', done: 1, total: 4 });
  fire('spectra:metric-done', { metricIds: ['m1'] });
  assert.equal(last.visible, true, 'm2 still computing — the pill stays up');
  assert.equal(last.progress, 0, 'entry-set churn keeps the bar indeterminate');
  assert.equal(last.stage, 'compute', 'and the stage label steady');
  fire('spectra:metric-done', { metricIds: ['m2'] });
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'every reported metric closed → settles away');
});

test('a metric burst shorter than the spool never shows the pill', async () => {
  fire('spectra:metric-progress', { metricId: 'm1', stage: 'compute', done: 0, total: 2 });
  fire('spectra:metric-done', { metricIds: ['m1'] });
  assert.equal(last.visible, false, 'the burst ended inside the window');
  await sleep(SPOOL + 100);
  assert.equal(last.visible, false, 'the cleared spool never fires — a light burst never surfaces');
});

test('a dismissed pill re-shows only at spool expiry (the metrics Q3 edge)', async () => {
  fire('spectra:metric-progress', { metricId: 'm1', stage: 'compute', done: 0, total: 4 });
  work.dismissWork();
  assert.equal(last.visible, false, 'the ✕ hides the pill');
  fire('spectra:metric-progress', { metricId: 'm2', stage: 'compute', done: 1, total: 4 });
  fire('spectra:metric-done', { metricIds: ['m1'] });
  assert.equal(last.visible, false, 'a metric update is a same-source update — no re-show inside the window (Q3)');
  await sleep(SPOOL + 50);
  assert.equal(last.visible, true, 'spool expiry lifts the dismissal (the metrics Q3 edge)');
  fire('spectra:metric-done', { metricIds: ['m2'] });
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'and it settles away once the metrics close');
});

test('runWork refcounts concurrent same-source runs (busy until the LAST one settles)', async () => {
  let releaseA, releaseB;
  const a = work.runWork('scan', new Promise((r) => (releaseA = r)));
  const b = work.runWork('scan', new Promise((r) => (releaseB = r)));
  assert.equal(last.visible, true);
  releaseA();
  await a;
  assert.equal(last.visible, true, 'one run still going — no flicker off');
  releaseB();
  await b;
  assert.equal(last.visible, true, 'still inside the settle window');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'all runs done → hides after the settle window');
});

test('dismiss hides while work continues; same-source updates never re-show it', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.1 });
  work.dismissWork();
  assert.equal(last.visible, false, 'the ✕ hides the pill');
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.5 });
  fire('spectra:job-progress', { jobId: 2, stage: 'store', progress: 0.2 });
  assert.equal(last.visible, false, 'jobs are the same source — no re-show while it never went idle');
});

test('a NEW source starting re-shows a dismissed pill', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.1 });
  work.dismissWork();
  assert.equal(last.visible, false);
  work.runWork('heatmap', new Promise(() => {})); // stays open for the rest of the test
  assert.equal(last.visible, true, 'heatmap’s idle→busy transition clears the dismissal (Q3)');
});

// The free-memory hold (the background-work gate's held-job count,
// spectra:work-hold through services.js's work-hold store): a VISIBILITY
// source with a number attached — it never carries a progress point, and
// it clears like any other source.
test('the free-memory hold: visible with its count, indeterminate, settles away when cleared', async () => {
  assert.equal(last.visible, false, 'fresh state is hidden');
  assert.equal(last.hold, 0, 'no hold at rest');
  fire('spectra:work-hold', 2);
  assert.equal(last.visible, true, 'a held job is a source — the pill shows');
  assert.equal(last.hold, 2, 'the held-job count rides the snapshot');
  assert.equal(last.progress, 0, 'a held job carries no progress point (indeterminate)');
  fire('spectra:work-hold', 3);
  assert.equal(last.hold, 3, 'a count change refreshes the number');
  fire('spectra:work-hold', 0);
  assert.equal(last.hold, 0, 'the count clears');
  assert.equal(last.visible, true, 'still up inside the settle window');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'nothing held and nothing running → the pill settles away');
});

test('a rising hold re-shows a dismissed pill (a NEW source, Q3); a count change does not', () => {
  fire('spectra:work-hold', 1);
  work.dismissWork();
  assert.equal(last.visible, false, 'the ✕ hides the pill');
  fire('spectra:work-hold', 2);
  assert.equal(last.visible, false, 'a count change is a same-source update — no re-show (Q3)');
  fire('spectra:work-hold', 0);
  fire('spectra:work-hold', 1);
  assert.equal(last.visible, true, 'the 0→N transition is a NEW source and clears dismissal (Q3)');
});

test('last-idle hides after the settle window AND resets dismissal so the next start shows fresh', async () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.1 });
  fire('spectra:job-done', { jobId: 1 });
  assert.equal(last.visible, true, 'hide is deferred by the settle window (Q4)');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'the aggregate stayed empty → hidden');
  // Dismissal was reset by the hide: the next source start shows again,
  // even though this test dismissed nothing — the reset is for a pill
  // that WAS dismissed mid-run; prove both halves.
  fire('spectra:job-progress', { jobId: 2, stage: 'parse', progress: 0.1 });
  assert.equal(last.visible, true, 'a fresh run shows');
  work.dismissWork();
  fire('spectra:job-done', { jobId: 2 }); // dismissed + last idle
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'hidden regardless of the dismissal');
  fire('spectra:job-progress', { jobId: 3, stage: 'parse', progress: 0.1 });
  assert.equal(last.visible, true, 'dismissed flag reset at hide — the next start shows fresh (Q3)');
  fire('spectra:job-done', { jobId: 3 });
});

test('activity during the settle window keeps the pill up (the window restarts on the new empty span)', async () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.1 });
  fire('spectra:job-done', { jobId: 1 });
  await sleep(200);
  fire('spectra:job-progress', { jobId: 2, stage: 'parse', progress: 0.2 });
  await sleep(SETTLE - 100); // 300 ms since the hide was scheduled — it must not have fired
  assert.equal(last.visible, true, 'the pending hide was cancelled by the new activity');
  fire('spectra:job-done', { jobId: 2 });
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'then hides for the new empty span');
});

test('a held error keeps the pill visible past the settle window; the ✕ dismisses it', async () => {
  work.reportWorkError('icons: VPK unreadable.');
  assert.equal(last.visible, true, 'a failure re-shows / shows the pill');
  assert.equal(last.status, 'failed');
  assert.equal(last.error, 'icons: VPK unreadable.');
  assert.equal(last.progress, null, 'the failed chip carries no bar');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, true, 'never hidden while the failure is undismissed (Q2)');
  work.dismissWork();
  assert.equal(last.visible, false, 'the ✕ is the dismissal');
  assert.equal(last.error, '', 'dismissing drops the held message');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false);
});

test('a later failure supersedes the held message', () => {
  work.reportWorkError('first failure');
  work.reportWorkError('second failure');
  assert.equal(last.error, 'second failure');
  assert.equal(last.visible, true);
});

test('runWork reports a rejection as the held error line and rethrows for the caller', async () => {
  const p = work.runWork('scan', Promise.reject(new Error('scan exploded')));
  await assert.rejects(() => p, /scan exploded/);
  assert.equal(last.status, 'failed');
  assert.equal(last.error, 'scan exploded', 'the rejection reaches the pill (Q2)');
  assert.equal(last.visible, true);
  await sleep(SETTLE + 50);
  assert.equal(last.visible, true, 'the error holds past the settle window');
});

test('the services wrappers are wired: listDemoFiles is a wrapped scan source', async () => {
  let release;
  // The read goes through the metric drainer, which issues the backend call in a later pass (a
  // microtask), so wait for the call to land before releasing it.
  const called = new Promise((resolve) => {
    bindings.LibraryService.ListDemoFiles = () =>
      new Promise((r) => {
        release = () => r([{ path: '/x.dem' }]);
        resolve();
      });
  });
  const p = services.listDemoFiles();
  assert.equal(last.visible, true, 'the call marks scan busy');
  await called;
  release();
  await p;
  assert.equal(last.visible, true, 'settling, not gone');
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'scan complete → settles out');
});

test('the asset funnel wires through: extractAllAssets holds its aggregated failure on the pill', async () => {
  // assets.js makes ONE call (MapPackService.ExtractAll, commit a88c5dd) and derives the
  // four kinds from its per-step report: the map packs step fails, the others succeed.
  bindings.handlers.ExtractAll = async () => ({
    steps: [
      { name: 'map packs', count: 0, errors: ['vpk open failed'] },
      { name: 'icons', count: 3, errors: [] },
      { name: 'sounds', count: 5, errors: [] },
      { name: 'weapons', count: 1, errors: [] },
    ],
  });
  const { extractAllAssets } = await import('./assets.js');
  const out = await extractAllAssets({ dir: '/games/cs2' });
  assert.equal(out.error, 'map data: vpk open failed.', 'assets.js still aggregates as before');
  assert.equal(last.error, 'map data: vpk open failed.', 'the aggregated failure rides the pill (Q2)');
  assert.equal(last.status, 'failed');
  assert.equal(last.visible, true);
  await sleep(SETTLE + 50);
  assert.equal(last.visible, true, 'a partial-extraction failure is never hidden');
});

test('analysis events never drive the pill: a recompute is light work, not heavy work', async () => {
  // Every analysis stage a run goes through, queued → analyze → career → done.
  fire('spectra:analysis-progress', { matchId: 5, stage: 'queued', done: 0, total: 0 });
  fire('spectra:analysis-progress', { matchId: 5, stage: 'analyze', done: 0, total: 0 });
  fire('spectra:analysis-progress', { matchId: 5, stage: 'career', done: 0, total: 0 });
  fire('spectra:analysis-done', { matchId: 5, error: '' });
  assert.equal(last.visible, false, 'an analysis run never shows the heavy-work pill');
  assert.equal(last.status, 'running');
  assert.equal(last.progress, 0);
  assert.equal(last.stage, '');
});

test('a bulk recompute does not flash the pill per match', async () => {
  // The single-match cycles that used to toggle the pill 0→1→0 each time.
  for (let id = 100; id < 150; id++) {
    fire('spectra:analysis-progress', { matchId: id, stage: 'queued', done: 0, total: 0 });
    fire('spectra:analysis-progress', { matchId: id, stage: 'analyze', done: 0, total: 0 });
    fire('spectra:analysis-done', { matchId: id, error: '' });
  }
  assert.equal(last.visible, false, 'no analysis activity is shown at any point');
});

test('a stale encounter build batch is ONE steady visibility state, not one per match', async () => {
  fire('spectra:encounter-build', { active: true, total: 3 });
  assert.equal(last.visible, true, 'the batch shows the pill');
  assert.equal(last.progress, 0, 'visibility carries no progress point (indeterminate)');
  for (let id = 1; id <= 3; id++) {
    fire('spectra:analysis-progress', { matchId: id, stage: 'analyze', done: 0, total: 0 });
    fire('spectra:analysis-done', { matchId: id, error: '' });
  }
  assert.equal(last.visible, true, 'still up while the batch runs, across its matches');
  fire('spectra:encounter-build', { active: false, total: 0 });
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false, 'the batch end lets the pill settle away');
});

test('a new encounter build batch re-shows a dismissed pill (a NEW source, Q3)', () => {
  fire('spectra:encounter-build', { active: true, total: 1 });
  work.dismissWork();
  assert.equal(last.visible, false, 'the ✕ hides the pill');
  fire('spectra:encounter-build', { active: false, total: 0 });
  fire('spectra:encounter-build', { active: true, total: 1 });
  assert.equal(last.visible, true, 'the idle→busy edge clears dismissal');
  fire('spectra:encounter-build', { active: false, total: 0 });
});

test('analysis never re-shows a dismissed pill (only a heavy source does)', async () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.3 });
  assert.equal(last.visible, true);
  work.dismissWork();
  assert.equal(last.visible, false);
  fire('spectra:analysis-progress', { matchId: 5, stage: 'analyze', done: 0, total: 0 });
  fire('spectra:analysis-done', { matchId: 5, error: '' });
  assert.equal(last.visible, false, 'analysis does not lift the user dismissal');
  fire('spectra:job-done', { jobId: 1 });
  await sleep(SETTLE + 50);
  assert.equal(last.visible, false);
  fire('spectra:job-progress', { jobId: 2, stage: 'parse', progress: 0.1 });
  assert.equal(last.visible, true, 'a NEW heavy source still re-shows a dismissed pill (Q3)');
  fire('spectra:job-done', { jobId: 2 });
  await sleep(SETTLE + 50);
});

test('resetWorkState wipes everything (the cross-test isolation hook)', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.3 });
  work.reportWorkError('stale');
  work.resetWorkState();
  assert.equal(last.visible, false);
  assert.equal(last.error, '');
  assert.equal(last.status, 'running');
});

test('per-phase point: the pill takes stagePoint, and a stage change resets it to the new phase', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.9, stagePoint: 0.9 });
  assert.equal(last.progress, 0.9, 'the phase point drives the bar, not the job-wide point');
  assert.equal(last.stage, 'parse');
  fire('spectra:job-progress', { jobId: 1, stage: 'store', progress: 0.9, stagePoint: 0 });
  assert.equal(last.progress, 0, 'a new phase starts its bar at 0');
  assert.equal(last.stage, 'store');
});

test('fallback: a payload without stagePoint (old payloads) drives the bar with its job-wide progress', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.42 });
  assert.equal(last.progress, 0.42, 'no stagePoint → the job-wide progress');
  fire('spectra:job-progress', { jobId: 1, stage: 'parse', progress: 0.5, stagePoint: 0.25 });
  assert.equal(last.progress, 0.25, 'stagePoint wins when present');
});

test('zero-width stages fold into their phase: decompress reads as parse, analyze_wait as analyze', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'decompress', progress: 0.1, stagePoint: 0 });
  assert.equal(last.stage, 'parse');
  fire('spectra:job-progress', { jobId: 1, stage: 'analyze_wait', progress: 0.9, stagePoint: 0 });
  assert.equal(last.stage, 'analyze');
  assert.equal(last.progress, 0);
});

test('a held job beside a running job leaves the running job’s point intact (a hold is not a determinate source)', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'store', progress: 0.6, stagePoint: 0.6 });
  assert.equal(last.progress, 0.6);
  fire('spectra:work-hold', 1);
  assert.equal(last.hold, 1, 'the held count rides the snapshot');
  assert.equal(last.progress, 0.6, 'the running job keeps its determinate point beside the hold');
  assert.equal(last.stage, 'store');
  fire('spectra:work-hold', 0);
  fire('spectra:job-done', { jobId: 1 });
});

test('analyze_wait folds into analyze with its own point, not only at zero', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'analyze_wait', progress: 0.5, stagePoint: 0.5 });
  assert.equal(last.stage, 'analyze');
  assert.equal(last.progress, 0.5, 'the fold keeps the stage point');
  fire('spectra:job-done', { jobId: 1 });
});

test('decompress folds into parse and, without a stage point, the job-wide progress drives the bar', () => {
  fire('spectra:job-progress', { jobId: 1, stage: 'decompress', progress: 0.3 });
  assert.equal(last.stage, 'parse');
  assert.equal(last.progress, 0.3, 'no stagePoint on an old payload → the job-wide point');
  fire('spectra:job-done', { jobId: 1 });
});
