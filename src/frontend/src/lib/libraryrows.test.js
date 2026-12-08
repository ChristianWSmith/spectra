// Row derivation for the Library table (libraryrows.js): one row per import from enqueue to
// ready, whichever of the two reads (jobs, match page) is the newer one.
// Run: node --test src/lib/libraryrows.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { deriveLibraryRows, nextHeld, inFlightIds, rowKey } from './libraryrows.js';

const job = (over) => ({
  id: 1,
  kind: 'import',
  path: '/demos/a.dem',
  status: 'queued',
  progress: 0,
  stage: 'queued',
  matchId: 0,
  error: '',
  ...over,
});
const match = (over) => ({ id: 10, path: '/demos/a.dem', status: 'parsing', map: 'de_x', ...over });
const keys = (r) => r.rows.map((x) => x.key);

test('a queued import with no match yet is one job-only row keyed by its job', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1 })], matches: [] });
  assert.deepEqual(keys(r), ['j:1']);
  assert.equal(r.rows[0].match, null);
  assert.equal(r.rows[0].job.id, 1);
});

test('jobs newer than the page: the job names its match, the page does not have it yet, the row holds from the job', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10, stage: 'parse', progress: 0.4 })], matches: [] });
  assert.deepEqual(keys(r), ['j:1']);
  assert.equal(r.rows[0].match, null);
  assert.equal(r.rows[0].matchId, 10);
});

test('matches newer than the jobs: the pending import links to its match by path and keeps its key', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 0 })], matches: [match({ id: 10 })] });
  assert.deepEqual(keys(r), ['j:1']);
  assert.equal(r.rows.length, 1, 'no duplicate: the pending row and the match row are one');
  assert.equal(r.rows[0].match.id, 10);
  assert.equal(r.links.get(10), 1);
});

test('the handoff keeps the same key in both read orders', () => {
  const pendingFirst = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running' })], matches: [] });
  const matchReadFirst = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10 })], matches: [match({ id: 10 })] });
  const jobsReadFirst = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10 })], matches: [] });
  const after = deriveLibraryRows(pendingFirst, { jobs: [job({ id: 1, status: 'running', matchId: 10 })], matches: [match({ id: 10 })] });
  assert.deepEqual(keys(pendingFirst), ['j:1']);
  assert.deepEqual(keys(matchReadFirst), ['j:1']);
  assert.deepEqual(keys(jobsReadFirst), ['j:1']);
  assert.deepEqual(keys(after), ['j:1']);
});

test('a link from the previous call survives a jobs read that has dropped the job', () => {
  const first = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running' })], matches: [match({ id: 10 })] });
  const second = deriveLibraryRows(first, { jobs: [], matches: [match({ id: 10, status: 'parsing' })] });
  assert.deepEqual(keys(second), ['j:1']);
});

test('an in-flight import is pinned on top and stays on top after it finishes', () => {
  const other = match({ id: 5, path: '/demos/other.dem', status: 'ready' });
  const a = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running' })], matches: [other, match({ id: 10 })] });
  assert.deepEqual(keys(a), ['j:1', 'm:5'], 'pinned row first, page order after it');
  const b = deriveLibraryRows(a, { jobs: [job({ id: 1, status: 'done', matchId: 10 })], matches: [other, match({ id: 10, status: 'ready' })] });
  assert.deepEqual(keys(b), ['j:1', 'm:5'], 'finished row keeps its pinned place');
});

test('a reset (sort, filter, page, re-entry) drops the pins and the finished row returns to page order', () => {
  const a = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running' })], matches: [match({ id: 5, status: 'ready', path: '/x' })] });
  const reset = { links: a.links, pins: [] };
  const b = deriveLibraryRows(reset, { jobs: [job({ id: 1, status: 'done', matchId: 10 })], matches: [match({ id: 5, status: 'ready', path: '/x' }), match({ id: 10, status: 'ready' })] });
  assert.deepEqual(keys(b), ['m:5', 'j:1']);
});

test('a finished job whose match is absent from the page is not held unless it was in flight before', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'done', matchId: 10 })], matches: [] });
  assert.deepEqual(keys(r), [], 'a finished job alone is history, not a row');
});

test('a held job renders from its last live snapshot until the page carries the match', () => {
  const prevJobs = [job({ id: 1, status: 'running', matchId: 10, progress: 0.9, stage: 'store' })];
  const held = nextHeld(new Map(), inFlightIds(prevJobs), [job({ id: 1, status: 'done', matchId: 10 })], new Set(), 1);
  assert.equal(held.has(1), true);
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'done', matchId: 10 })], matches: [], held });
  assert.deepEqual(keys(r), ['j:1']);
  assert.equal(r.rows[0].job.status, 'done');
  const notInFlightBefore = nextHeld(new Map(), new Set(), [job({ id: 1, status: 'done', matchId: 10 })], new Set(), 2);
  assert.equal(notInFlightBefore.size, 0, 'a job never seen in flight is not held');
  const later = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'done', matchId: 10 })], matches: [match({ id: 10, status: 'ready' })], held });
  assert.deepEqual(keys(later), ['j:1']);
  assert.equal(later.rows[0].match.status, 'ready');
});

test('a filter that excludes the match hides the in-flight job-backed row (today\'s rule)', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10 })], matches: [], filtered: true });
  assert.deepEqual(keys(r), []);
  const pending = deriveLibraryRows({}, { jobs: [job({ id: 2, status: 'queued' })], matches: [], filtered: true });
  assert.deepEqual(keys(pending), ['j:2'], 'a pending import with no match is never a facet casualty');
});

test('a reprocess keeps the match key and is not pinned', () => {
  const rp = job({ id: 7, kind: 'reprocess', status: 'running', matchId: 10 });
  const r = deriveLibraryRows({}, { jobs: [rp], matches: [match({ id: 10, status: 'parsing' })] });
  assert.deepEqual(keys(r), ['m:10']);
  assert.equal(r.rows[0].job.id, 7, 'the cancel control sees the active reprocess');
  assert.deepEqual(r.pins, []);
});

test('a failed or cancelled import without a match yields no row (the problem panel owns it)', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 3, status: 'failed', error: 'x' })], matches: [] });
  assert.deepEqual(keys(r), []);
});

test('a match row never appears twice', () => {
  const r = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10 }), job({ id: 2, status: 'queued' })], matches: [match({ id: 10 })] });
  const all = keys(r);
  assert.equal(new Set(all).size, all.length);
  assert.deepEqual(all.sort(), ['j:1', 'j:2']);
});

test('pinned order is the enqueue order: newest pending import on top', () => {
  const first = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running' })], matches: [] });
  const second = deriveLibraryRows(first, { jobs: [job({ id: 1, status: 'running' }), job({ id: 2, path: '/demos/b.dem' })], matches: [] });
  assert.deepEqual(keys(second), ['j:2', 'j:1']);
});

test('a match without an import job is keyed by its match id', () => {
  const r = deriveLibraryRows({}, { jobs: [], matches: [match({ id: 9, status: 'ready' })] });
  assert.equal(keys(r)[0], rowKey.match(9));
});

test('two pending imports with the same path are never joined to one match (ambiguous: both stay rows)', () => {
  const r = deriveLibraryRows({}, {
    jobs: [job({ id: 1, status: 'queued' }), job({ id: 2, status: 'queued' })],
    matches: [match({ id: 10, status: 'parsing' })],
  });
  assert.deepEqual(keys(r).sort(), ['j:1', 'j:2', 'm:10']);
  assert.equal(r.links.has(10), false, 'no link is made on an ambiguous path');
});

test('a reprocess of an existing match is not joined to a new pending import with the same path', () => {
  const r = deriveLibraryRows({}, {
    jobs: [job({ id: 7, kind: 'reprocess', status: 'running', matchId: 10 }), job({ id: 1, status: 'queued' })],
    matches: [match({ id: 10, status: 'parsing' })],
  });
  assert.deepEqual(keys(r).sort(), ['j:1', 'm:10'], 'the reprocess keeps the match; the import keeps its own row');
  assert.equal(r.links.has(10), false);
});

test('a match deleted and re-imported from the same path joins only the new job, never the old link', () => {
  const first = deriveLibraryRows({}, { jobs: [job({ id: 1, status: 'running', matchId: 10 })], matches: [match({ id: 10 })] });
  const after = deriveLibraryRows(first, {
    jobs: [job({ id: 1, status: 'done', matchId: 10 }), job({ id: 2, status: 'queued' })],
    matches: [match({ id: 11, status: 'parsing' })],
  });
  assert.equal(after.links.get(11), 2, 'the new match joins the new job');
  assert.deepEqual(keys(after).sort(), ['j:2'], 'the deleted match and its finished job leave no row behind');
});
