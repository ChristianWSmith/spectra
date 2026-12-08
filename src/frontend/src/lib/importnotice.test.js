import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createImportNotice } from './importnotice.js';

// A manual timer: flush runs when the test says so, never on wall time.
function manualTimers() {
  let pending = null;
  return {
    setTimer: (fn) => {
      pending = fn;
      return 1;
    },
    clearTimer: () => {
      pending = null;
    },
    fire: async () => {
      const fn = pending;
      pending = null;
      if (fn) await fn();
    },
  };
}

const flagged = new Set([7, 9]);
const fetchOf = (log) => async (id) => {
  log.push(id);
  return flagged.has(id) ? [{ kind: 'map', name: 'de_new' }] : [];
};

test('a bulk import reports once, with the count of flagged matches, one fetch each', async () => {
  const log = [];
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf(log), report: (c) => reports.push(c), ...t });
  for (const [jobId, matchId] of [[1, 7], [2, 8], [3, 9], [4, 10]]) n.jobDone({ jobId, matchId, status: 'done' });
  await t.fire();
  assert.deepEqual([...log].sort((a, b) => a - b), [7, 8, 9, 10]);
  assert.deepEqual(reports, [2]);
});

test('a repeated job-done event is counted once and never refetches', async () => {
  const log = [];
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf(log), report: (c) => reports.push(c), ...t });
  n.jobDone({ jobId: 5, matchId: 7, status: 'done' });
  n.jobDone({ jobId: 5, matchId: 7, status: 'done' });
  await t.fire();
  assert.deepEqual(log, [7]);
  assert.deepEqual(reports, [1]);
});

test('a reprocess of the same match in one window reads it once', async () => {
  const log = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf(log), report: () => {}, ...t });
  n.jobDone({ jobId: 11, matchId: 7, status: 'done' });
  n.jobDone({ jobId: 12, matchId: 7, status: 'done' });
  await t.fire();
  assert.deepEqual(log, [7]);
});

test('a clean import reports nothing', async () => {
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: async () => [], report: (c) => reports.push(c), ...t });
  n.jobDone({ jobId: 1, matchId: 3, status: 'done' });
  await t.fire();
  assert.deepEqual(reports, []);
});

test('a failed read is silent and does not stop the other matches', async () => {
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({
    fetchNotices: async (id) => {
      if (id === 7) throw new Error('boom');
      return [{ kind: 'gun', name: 'X' }];
    },
    report: (c) => reports.push(c),
    ...t,
  });
  n.jobDone({ jobId: 1, matchId: 7, status: 'done' });
  n.jobDone({ jobId: 2, matchId: 8, status: 'done' });
  await t.fire();
  assert.deepEqual(reports, [1]);
});

test('failed and cancelled jobs and jobs with no match are ignored', async () => {
  const log = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf(log), report: () => {}, ...t });
  n.jobDone({ jobId: 1, matchId: 7, status: 'failed' });
  n.jobDone({ jobId: 2, matchId: 7, status: 'cancelled' });
  n.jobDone({ jobId: 3, matchId: 0, status: 'done' });
  n.jobDone(null);
  await t.fire();
  assert.deepEqual(log, []);
});

test('a later job restarts the quiet window', async () => {
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf([]), report: (c) => reports.push(c), ...t });
  n.jobDone({ jobId: 1, matchId: 7, status: 'done' });
  n.jobDone({ jobId: 2, matchId: 9, status: 'done' });
  await t.fire();
  assert.deepEqual(reports, [2]);
});

test('matches that finish in separate windows add up until dismissed', async () => {
  const reports = [];
  const t = manualTimers();
  const n = createImportNotice({ fetchNotices: fetchOf([]), report: (c) => reports.push(c), ...t });
  for (const [jobId, matchId] of [[1, 7], [2, 8], [3, 9]]) {
    n.jobDone({ jobId, matchId, status: 'done' });
    await t.fire();
  }
  assert.deepEqual(reports, [1, 2], 'the clean match between them changes nothing');
  n.dismiss();
  n.jobDone({ jobId: 4, matchId: 9, status: 'done' });
  await t.fire();
  assert.deepEqual(reports, [1, 2, 0, 1], 'the count starts over after a dismiss');
});

test('a counted match that comes back clean is taken off the count', async () => {
  const reports = [];
  const t = manualTimers();
  let notices = [{ kind: 'map', name: 'de_new', missing: true }];
  const n = createImportNotice({ fetchNotices: async () => notices, report: (c) => reports.push(c), ...t });
  n.jobDone({ jobId: 1, matchId: 7, status: 'done' });
  await t.fire();
  notices = [];
  n.jobDone({ jobId: 2, matchId: 7, status: 'done' });
  await t.fire();
  assert.deepEqual(reports, [1, 0]);
});
