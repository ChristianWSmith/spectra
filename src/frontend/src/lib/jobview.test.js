// Library job-row view (jobview.js): the live point overlays the jobs list,
// a point kept past job-done holds until the post-done list settles the job
// (no stale list fallback in the window), a live unfinished job reads
// running rather than queued, and analyze at 100% reads "finishing".
// Run: node --test src/lib/jobview.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { liveJobView, retainFinished, settleFinished, chipStage, isTerminalJob } from './jobview.js';

const listed = (over) => ({
  id: 7,
  kind: 'import',
  path: '/d/a.dem',
  status: 'running',
  progress: 0.2,
  stage: 'parse',
  matchId: 3,
  ...over,
});

test('liveJobView: no live point returns the list row untouched', () => {
  const j = listed({ status: 'queued' });
  assert.equal(liveJobView(j, undefined), j);
});

test('liveJobView: a live point overlays stage, progress and stage point', () => {
  const v = liveJobView(listed(), { stage: 'store', progress: 0.6, stagePoint: 0.4 });
  assert.equal(v.stage, 'store');
  assert.equal(v.progress, 0.6);
  assert.equal(v.stagePoint, 0.4);
  assert.equal(v.status, 'running');
});

test('liveJobView: a live unfinished job the list still shows queued reads running once past queued', () => {
  const j = listed({ status: 'queued', stage: 'queued' });
  assert.equal(liveJobView(j, { stage: 'hash', progress: 0.05, stagePoint: 0.1 }).status, 'running');
  assert.equal(liveJobView(j, { stage: 'copy', progress: 0.1, stagePoint: 0 }).status, 'running');
});

test('liveJobView: a live job still at the queued stage keeps the list status (queued)', () => {
  const j = listed({ status: 'queued', stage: 'queued' });
  assert.equal(liveJobView(j, { stage: 'queued', progress: 0, stagePoint: 0 }).status, 'queued');
});

test('liveJobView: a finished point overlays stage and progress but never the list status', () => {
  const j = listed({ status: 'running', stage: 'analyze' });
  const v = liveJobView(j, { stage: 'analyze', progress: 0.99, stagePoint: 1 }, true);
  assert.equal(v.status, 'running');
  assert.equal(v.stagePoint, 1);
});

test('no stale fallback after job-done: the last live point is kept until the list is applied', () => {
  // The live snapshot had the job at the analyze pass's final point.
  const before = new Map([[7, { jobId: 7, stage: 'analyze', progress: 0.99, stagePoint: 1, matchId: 3 }]]);
  // job-done drops it from the live snapshot.
  let finished = retainFinished(new Map(), before, new Map());
  assert.equal(finished.has(7), true, 'the last point is retained, not dropped with job-done');

  // The list read that lands after job-done still shows the job running (the stored snapshot).
  const staleList = [listed({ status: 'running', stage: 'parse', progress: 0.3 })];
  finished = settleFinished(finished, staleList);
  assert.equal(finished.has(7), true, 'a non-terminal list keeps the retained point');
  const row = liveJobView(staleList[0], finished.get(7), true);
  assert.equal(row.stage, 'analyze', 'the row shows the job\'s true stage, not the stale parse snapshot');
  assert.equal(row.stagePoint, 1);

  // The post-done list says done: the retained point is dropped and the list row stands.
  finished = settleFinished(finished, [listed({ status: 'done', stage: 'done', progress: 1 })]);
  assert.equal(finished.has(7), false, 'the terminal list settles the retained point');
});

test('settleFinished drops a retained point whose job the list no longer shows', () => {
  const finished = new Map([[9, { stage: 'store', progress: 0.5, stagePoint: 0.5 }]]);
  assert.equal(settleFinished(finished, []).size, 0);
});

test('retainFinished: a job that is live again is no longer finished', () => {
  const finished = new Map([[7, { stage: 'analyze', progress: 0.99, stagePoint: 1 }]]);
  const next = retainFinished(finished, new Map(), new Map([[7, { stage: 'parse', progress: 0.1, stagePoint: 0.1 }]]));
  assert.equal(next.has(7), false);
});

test('chipStage: analyze at 100% is the finishing dwell; below 100% and other stages are unchanged', () => {
  assert.equal(chipStage('analyze', 1), 'finishing');
  assert.equal(chipStage('analyze', 0.99), 'analyze');
  assert.equal(chipStage('analyze', 0), 'analyze');
  assert.equal(chipStage('analyze', undefined), 'analyze', 'an old payload without a stage point keeps the stage');
  assert.equal(chipStage('parse', 1), 'parse');
  assert.equal(chipStage('', 1), '');
});

test('isTerminalJob: done, failed and cancelled are terminal; queued and running are not', () => {
  for (const s of ['done', 'failed', 'cancelled']) assert.equal(isTerminalJob(s), true, s);
  for (const s of ['queued', 'running']) assert.equal(isTerminalJob(s), false, s);
});
