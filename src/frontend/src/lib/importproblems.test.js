// Recent import problems (importproblems.js): what the panel lists, its names, and dismissal.
// Run: node --test src/lib/importproblems.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  problemEntries,
  isProblem,
  parseDismissed,
  isDismissed,
  unseenProblems,
  dismissMark,
  PROBLEM_MAX,
} from './importproblems.js';

const at = (sec) => new Date(Date.UTC(2026, 11, 1, 0, 0, sec)).toISOString();
const job = (over) => ({
  id: 1,
  kind: 'import',
  path: '/demos/a.dem.zst',
  status: 'done',
  matchId: 0,
  createdAt: at(1),
  startedAt: at(1),
  finishedAt: at(2),
  ...over,
});

// The owner's table: job 1 import failed (match 1), job 2 reprocess done, job 3 reprocess
// cancelled while it had started, job 4 reprocess done. Newest first, as ListJobs returns them.
const managed = '/data/demos/f84cf83b0000.dem.zst';
const ownerJobs = [
  job({ id: 4, kind: 'reprocess', path: managed, matchId: 1, createdAt: at(40) }),
  job({ id: 3, kind: 'reprocess', path: managed, matchId: 1, status: 'cancelled', createdAt: at(30) }),
  job({ id: 2, kind: 'reprocess', path: managed, matchId: 1, createdAt: at(20) }),
  job({ id: 1, kind: 'import', path: '/golden/de_ancient.dem.zst', matchId: 1, status: 'failed', error: 'interrupted by restart', createdAt: at(10) }),
];
const matches = [{ id: 1, path: '/golden/de_ancient.dem.zst' }];

test('a job that never started and was cancelled is a dequeue, not a problem', () => {
  assert.equal(isProblem(job({ status: 'cancelled', startedAt: null })), false);
  assert.equal(isProblem(job({ status: 'cancelled' })), true);
  assert.equal(isProblem(job({ status: 'failed' })), true);
  assert.equal(isProblem(job({ status: 'done' })), false);
});

test('the owner table: a later successful job for the same match resolves every older problem', () => {
  assert.deepEqual(problemEntries(ownerJobs, matches), []);
});

test('a later success on a different match does not resolve a problem', () => {
  const jobs = [job({ id: 2, matchId: 9 }), job({ id: 1, status: 'failed', matchId: 1 })];
  assert.deepEqual(problemEntries(jobs, matches).map((e) => e.id), [1]);
});

test('an import with no match is resolved by a later success of the same file only', () => {
  const failed = job({ id: 5, status: 'failed', path: '/imports/x.dem', matchId: 0 });
  assert.deepEqual(problemEntries([job({ id: 6, path: '/imports/y.dem' }), failed], []).map((e) => e.id), [5]);
  assert.deepEqual(problemEntries([job({ id: 6, path: '/imports/x.dem', matchId: 4 }), failed], []), []);
});

test('a problem is not resolved by a success older than it', () => {
  const jobs = [job({ id: 1, matchId: 1 }), job({ id: 2, status: 'failed', matchId: 1 })];
  assert.deepEqual(problemEntries(jobs, matches).map((e) => e.id), [2]);
});

test('a failing reprocess of a match is named by the match file, marked as a re-parse', () => {
  const jobs = [job({ id: 7, kind: 'reprocess', path: managed, matchId: 1, status: 'failed', error: 'x', createdAt: at(70) })];
  const [e] = problemEntries(jobs, matches);
  assert.equal(e.name, 'de_ancient.dem.zst');
  assert.equal(e.file, '/golden/de_ancient.dem.zst');
  assert.equal(e.reparse, true);
});

test('without the match row, the name falls back to the match import job, never the managed copy', () => {
  const jobs = [
    job({ id: 7, kind: 'reprocess', path: managed, matchId: 3, status: 'failed', createdAt: at(70) }),
    job({ id: 2, kind: 'import', path: '/golden/other.dem.zst', matchId: 3 }),
  ];
  const [e] = problemEntries(jobs, []);
  assert.equal(e.name, 'other.dem.zst');
  assert.equal(e.reparse, true);
});

test('an import problem is named by its own file and is not a re-parse', () => {
  const [e] = problemEntries([job({ id: 3, status: 'failed', path: 'C:\\Demos\\bad.dem', matchId: 0 })], []);
  assert.equal(e.name, 'bad.dem');
  assert.equal(e.reparse, false);
});

test('the window is the newest PROBLEM_MAX live problems', () => {
  const jobs = [];
  for (let i = 30; i >= 1; i--) jobs.push(job({ id: i, status: 'failed', path: `/d/${i}.dem` }));
  const out = problemEntries(jobs, []);
  assert.equal(out.length, PROBLEM_MAX);
  assert.equal(out[0].id, 30);
});

test('parseDismissed accepts only a well-formed mark', () => {
  assert.deepEqual(parseDismissed({ id: 4, at: 5 }), { id: 4, at: 5 });
  assert.equal(parseDismissed(null), null);
  assert.equal(parseDismissed('4'), null);
  assert.equal(parseDismissed({ id: 0, at: 5 }), null);
  assert.equal(parseDismissed({ id: 4.5, at: 5 }), null);
  assert.equal(parseDismissed({ id: 4, at: 'x' }), null);
});

test('dismissal hides the problems it was set on, and a NEW problem shows again', () => {
  const entries = problemEntries(
    [job({ id: 3, status: 'failed', path: '/d/a.dem', createdAt: at(3) }), job({ id: 2, status: 'failed', path: '/d/b.dem', createdAt: at(2) })],
    [],
  );
  const mark = dismissMark(null, entries);
  assert.deepEqual(unseenProblems(entries, mark), []);
  const later = problemEntries(
    [job({ id: 4, status: 'failed', path: '/d/c.dem', createdAt: at(4) }), ...entries.map((e) => e.job)],
    [],
  );
  assert.deepEqual(unseenProblems(later, mark).map((e) => e.name), ['c.dem']);
});

test('a dismissal survives a reload: the stored mark round-trips through JSON', () => {
  const entries = problemEntries([job({ id: 8, status: 'failed', path: '/d/a.dem', createdAt: at(8) })], []);
  const stored = JSON.parse(JSON.stringify(dismissMark(null, entries)));
  assert.deepEqual(unseenProblems(entries, parseDismissed(stored)), []);
});

test('a reset database (ids start again) never reads as dismissed', () => {
  const mark = { id: 50, at: Date.parse(at(50)) };
  const fresh = problemEntries([job({ id: 1, status: 'failed', path: '/d/new.dem', createdAt: at(100) })], []);
  assert.equal(isDismissed(fresh[0], mark), false);
});

test('dismissMark only grows: an earlier dismissal is kept', () => {
  const old = { id: 9, at: Date.parse(at(9)) };
  const entries = problemEntries([job({ id: 3, status: 'failed', path: '/d/a.dem', createdAt: at(3) })], []);
  assert.deepEqual(dismissMark(old, entries), old);
});
