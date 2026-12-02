// Unit tests for the match value read drainer (metricvaluedrainer.js).
// Run: node --test src/lib/metricvaluedrainer.test.js   (from frontend/)
import test, { mock } from 'node:test';
import assert from 'node:assert/strict';

import { BATCH_CHUNK, createMetricValueDrainer, STOPPED_MESSAGE } from './metricvaluedrainer.js';
import { createOwner, OwnerGoneError } from './componentruntime/owner.js';

const ok = (metricId, values = [{ metricId, subjectKey: '', value: metricId }]) => ({ metricId, values, error: '' });
const failed = (metricId, error) => ({ metricId, values: [], error });

// A fetch that records every call and returns a deferred the test settles.
function recordingFetch() {
  const calls = [];
  const fetchBatch = (matchID, metricIDs) => {
    let resolve, reject;
    const p = new Promise((res, rej) => {
      resolve = res;
      reject = rej;
    });
    calls.push({ matchID, metricIDs, resolve, reject });
    return p;
  };
  return { fetchBatch, calls };
}

const tick = () => new Promise((r) => setImmediate(r));

// A drainer whose match fetcher is the given function. The player fetcher
// fails any call: the match-only tests must never reach it.
const unusedPlayer = () => Promise.reject(new Error('unexpected player read'));
const createDrainer = (match, opts) => createMetricValueDrainer({ match, player: unusedPlayer }, opts);

// A player fetcher: one entry per requested id, like the match fetcher.
const playerOk = (steamID, ids) => Promise.resolve(ids.map((id) => ok(id, [{ metricId: id, subjectKey: steamID, value: id }])));

test('N reads queued in one tick make ONE backend call per match', async () => {
  const calls = [];
  const drainer = createDrainer((matchID, ids) => {
    calls.push({ matchID, ids });
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const reads = [drainer.read(3, [1]), drainer.read(3, [2]), drainer.read(3, [1, 4]), drainer.read(3, [5])];
  const results = await Promise.all(reads);
  assert.equal(calls.length, 1, 'one batch for the same-tick reads');
  assert.equal(calls[0].matchID, 3);
  assert.deepEqual([...calls[0].ids].sort(), [1, 2, 4, 5], 'the union of the ids, each once');
  assert.deepEqual(results[2].map((r) => r.metricId), [1, 4], 'each caller gets its own ids in its order');
  drainer.stop();
});

test('reads for different matches make one call each, in the same pass', async () => {
  const calls = [];
  const drainer = createDrainer((matchID, ids) => {
    calls.push(matchID);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  await Promise.all([drainer.read(1, [7]), drainer.read(2, [7]), drainer.read(1, [8])]);
  assert.deepEqual(calls.sort(), [1, 2]);
  drainer.stop();
});

test('streaming: a caller resolves when its match batch returns, before a slower match', async () => {
  const drainer = createDrainer(async (matchID, ids) => {
    if (matchID === 1) await new Promise((r) => setTimeout(r, 30));
    return ids.map((id) => ok(id));
  });
  let slowDone = false;
  const slowP = drainer.read(1, [1]).then((r) => {
    slowDone = true;
    return r;
  });
  const fast = await drainer.read(2, [1]);
  assert.deepEqual(fast.map((r) => r.metricId), [1]);
  assert.equal(slowDone, false, 'the newer (fast) match was served first; the older match resolved after it');
  await slowP;
  assert.equal(slowDone, true);
  drainer.stop();
});

test('per-id error isolation: one failing metric rejects only its own caller', async () => {
  const drainer = createDrainer((matchID, ids) =>
    Promise.resolve(ids.map((id) => (id === 2 ? failed(2, 'compute failed for metric 2') : ok(id)))),
  );
  const good = drainer.read(3, [1]);
  const bad = drainer.read(3, [2]);
  const mixed = drainer.read(3, [1, 2]);
  assert.deepEqual((await good).map((r) => r.metricId), [1]);
  await assert.rejects(bad, /compute failed for metric 2/);
  await assert.rejects(mixed, /compute failed for metric 2/);
  drainer.stop();
});

test('a whole-call failure rejects every caller of that pass, and the drainer keeps working', async () => {
  let fail = true;
  const drainer = createDrainer((matchID, ids) =>
    fail ? Promise.reject(new Error('ipc down')) : Promise.resolve(ids.map((id) => ok(id))),
  );
  const a = drainer.read(3, [1]);
  const b = drainer.read(3, [2]);
  await assert.rejects(a, /ipc down/);
  await assert.rejects(b, /ipc down/);
  fail = false;
  const c = await drainer.read(3, [9]);
  assert.deepEqual(c.map((r) => r.metricId), [9]);
  drainer.stop();
});

test('exit race: a read enqueued while a pass is in flight joins the NEXT pass, nothing lost or stuck', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const first = drainer.read(3, [1]);
  await tick(); // the first pass is now in flight
  assert.equal(calls.length, 1);
  const second = drainer.read(3, [2]); // enqueued mid-pass
  calls[0].resolve([ok(1)]);
  assert.deepEqual((await first).map((r) => r.metricId), [1]);
  await tick();
  assert.equal(calls.length, 2, 'the mid-pass read got its own pass');
  assert.deepEqual(calls[1].metricIDs, [2]);
  calls[1].resolve([ok(2)]);
  assert.deepEqual((await second).map((r) => r.metricId), [2]);
  drainer.stop();
});

test('always alive: a read after a long idle gap still resolves, with no re-spawn', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls = [];
  const drainer = createDrainer((matchID, ids) => {
    calls.push(ids);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  await drainer.read(3, [1]);
  await tick();
  t.mock.timers.tick(60_000); // a long idle gap
  const later = await drainer.read(3, [4]);
  assert.deepEqual(later.map((r) => r.metricId), [4]);
  assert.deepEqual(calls, [[1], [4]]);
  assert.equal(drainer.stopped(), false);
  drainer.stop();
  t.mock.timers.reset();
});

test('the drainer schedules no timers: idle, busy and stopped, setTimeout is never called', async (t) => {
  const setT = t.mock.method(globalThis, 'setTimeout');
  const drainer = createDrainer((matchID, ids) => Promise.resolve(ids.map((id) => ok(id))));
  await drainer.read(3, [1]);
  await tick();
  drainer.stop();
  await tick();
  assert.equal(setT.mock.callCount(), 0, 'no timer is created, so none can be left pending');
});

test('stop() rejects queued callers, and later enqueues fail fast', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const inFlight = drainer.read(3, [1]);
  await tick(); // pass 1 in flight
  const queued = drainer.read(3, [2]); // waits behind it
  drainer.stop();
  await assert.rejects(inFlight, { message: STOPPED_MESSAGE });
  await assert.rejects(queued, { message: STOPPED_MESSAGE });
  assert.equal(drainer.stopped(), true);
  const late = drainer.read(3, [5]);
  await assert.rejects(late, { message: STOPPED_MESSAGE });
  assert.equal(calls.length, 1, 'no pass starts after stop()');
});

test('a pass in flight at stop() settles all its callers exactly once, and a late batch is ignored', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const a = drainer.read(3, [1]);
  const b = drainer.read(3, [2]);
  const c = drainer.read(4, [1]); // a second match, the newest: served first
  await tick();
  assert.equal(calls.length, 1, 'only the newest match is issued; match 3 is held back');
  assert.equal(calls[0].matchID, 4);
  drainer.stop();
  // The batch returns after stop: it must not resolve or re-settle anyone.
  calls[0].resolve([ok(1)]);
  await Promise.all([a, b, c].map((p) => p.catch(() => {})));
  await assert.rejects(a, { message: STOPPED_MESSAGE });
  await assert.rejects(b, { message: STOPPED_MESSAGE });
  await assert.rejects(c, { message: STOPPED_MESSAGE });
  // A failing late batch is also ignored (no second rejection path).
  calls[0].reject(new Error('late ipc failure'));
  await tick();
  await assert.rejects(a, { message: STOPPED_MESSAGE });
  assert.equal(calls.length, 1, 'the held-back match 3 is never issued after stop()');
});

test('a match with more than BATCH_CHUNK ids is issued in chunks, in order, when nothing newer arrives', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const ids = Array.from({ length: BATCH_CHUNK * 2 + 3 }, (_, i) => i + 1); // 19 ids: 8, 8, 3
  const p = drainer.read(3, ids);
  await tick();
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0].metricIDs, ids.slice(0, BATCH_CHUNK));
  calls[0].resolve(calls[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[1].metricIDs, ids.slice(BATCH_CHUNK, BATCH_CHUNK * 2));
  calls[1].resolve(calls[1].metricIDs.map((id) => ok(id)));
  await tick();
  assert.deepEqual(calls[2].metricIDs, ids.slice(BATCH_CHUNK * 2));
  calls[2].resolve(calls[2].metricIDs.map((id) => ok(id)));
  const rows = await p;
  assert.deepEqual(rows.map((r) => r.metricId), ids, 'every id, once, in request order');
  assert.equal(calls.length, 3);
  drainer.stop();
});

test('a read for match B enqueued while match A is mid-batch: B is issued before A remaining chunks', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const ids = Array.from({ length: BATCH_CHUNK * 2 + 2 }, (_, i) => i + 1); // A: 3 chunks
  const a = drainer.read(1, ids);
  await tick(); // A chunk 1 in flight
  assert.equal(calls[0].matchID, 1);
  const b = drainer.read(2, [100]); // the newest request
  calls[0].resolve(calls[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(calls.length, 2, 'A chunk 2 is held back; B is next');
  assert.equal(calls[1].matchID, 2);
  assert.deepEqual(calls[1].metricIDs, [100]);
  calls[1].resolve([ok(100)]);
  assert.deepEqual((await b).map((r) => r.metricId), [100]);
  await tick();
  assert.equal(calls[2].matchID, 1, 'A resumes after B is served');
  assert.deepEqual(calls[2].metricIDs, ids.slice(BATCH_CHUNK, BATCH_CHUNK * 2));
  calls[2].resolve(calls[2].metricIDs.map((id) => ok(id)));
  await tick();
  calls[3].resolve(calls[3].metricIDs.map((id) => ok(id)));
  assert.deepEqual((await a).map((r) => r.metricId), ids);
  drainer.stop();
});

test('a newer match preempts a large batch: held-back callers are re-queued, not rejected, and settle once', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const ids = Array.from({ length: BATCH_CHUNK * 2 + 4 }, (_, i) => i + 1); // 20 ids: 3 chunks
  const a1 = drainer.read(1, ids);
  const a2 = drainer.read(1, [3, ids.length]); // a second caller on match A
  const counts = { a1: 0, a2: 0 };
  a1.then(() => counts.a1++);
  a2.then(() => counts.a2++);
  await tick();
  const b = drainer.read(2, [100]); // arrives mid-pass
  calls[0].resolve(calls[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.deepEqual(calls.map((c) => c.matchID), [1, 2], 'B issued; A chunks 2 and 3 not issued');
  calls[1].resolve([ok(100)]);
  await b;
  await tick();
  assert.equal(calls.length, 3, 'A chunk 2 resumes after B');
  calls[2].resolve(calls[2].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(calls.length, 4, 'A chunk 3 follows chunk 2');
  calls[3].resolve(calls[3].metricIDs.map((id) => ok(id)));
  const rows1 = await a1;
  const rows2 = await a2;
  await tick();
  assert.deepEqual(rows1.map((r) => r.metricId), ids, 'the large caller gets every id in order');
  assert.deepEqual(rows2.map((r) => r.metricId), [3, ids.length]);
  assert.deepEqual([counts.a1, counts.a2], [1, 1], 'each older caller settled exactly once');
  drainer.stop();
});

test('a failing newer batch rejects only its own callers; the preempted older callers still complete', async () => {
  const calls = [];
  const drainer = createDrainer((matchID, ids) => {
    calls.push(matchID);
    if (matchID === 2) return Promise.reject(new Error('ipc down for B'));
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const ids = Array.from({ length: BATCH_CHUNK + 2 }, (_, i) => i + 1); // A: 2 chunks
  const a = drainer.read(1, ids);
  const b = drainer.read(2, [9]); // newest: fails
  await assert.rejects(b, /ipc down for B/);
  const rows = await a;
  assert.deepEqual(rows.map((r) => r.metricId), ids);
  assert.deepEqual(calls, [2, 1, 1], 'B first (and failed), then both A chunks');
  drainer.stop();
});

test('reads for the same match in one tick with fewer than BATCH_CHUNK ids stay in one chunk', async () => {
  const calls = [];
  const drainer = createDrainer((matchID, ids) => {
    calls.push(ids);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const reads = [1, 2, 3, 4].map((id) => drainer.read(5, [id, id + 1]));
  await Promise.all(reads);
  assert.equal(calls.length, 1, 'one call for the tick');
  assert.ok(calls[0].length < BATCH_CHUNK);
  drainer.stop();
});

test('an AbortSignal stops the drainer the same way', async () => {
  const { fetchBatch } = recordingFetch();
  const ac = new AbortController();
  const drainer = createDrainer(fetchBatch, { signal: ac.signal });
  const p = drainer.read(3, [1]);
  await tick();
  ac.abort();
  await assert.rejects(p, { message: STOPPED_MESSAGE });
  assert.equal(drainer.stopped(), true);
});

// Both kinds at once: each kind has its own recording fetcher.
function twoKinds() {
  const match = recordingFetch();
  const player = recordingFetch();
  const drainer = createMetricValueDrainer({ match: match.fetchBatch, player: player.fetchBatch });
  return { match: match.calls, player: player.calls, drainer };
}

test('player reads queued in one tick make ONE backend call per steam id', async () => {
  const { player, drainer } = twoKinds();
  const reads = [drainer.readPlayer('A', [1]), drainer.readPlayer('A', [2, 1]), drainer.readPlayer('B', [1])];
  await tick();
  // B is the newest scope, so it is issued first; A's chunk is held back until B's reads are served.
  assert.deepEqual(player.map((c) => [c.matchID, c.metricIDs]), [['B', [1]]], 'newest scope first');
  player[0].resolve([ok(1, [{ metricId: 1, subjectKey: 'B', value: 1 }])]);
  await tick();
  assert.deepEqual(
    player.slice(1).map((c) => [c.matchID, c.metricIDs]),
    [['A', [1, 2]]],
    'one call for steam id A, with the union of its ids',
  );
  player[1].resolve(player[1].metricIDs.map((id) => ok(id)));
  const results = await Promise.all(reads);
  assert.deepEqual(results[1].map((r) => r.metricId), [2, 1], 'each caller gets its own ids in its order');
  drainer.stop();
});

test('a player read preempts an older match read (newest-wins across kinds)', async () => {
  const { match, player, drainer } = twoKinds();
  const ids = Array.from({ length: BATCH_CHUNK * 2 + 2 }, (_, i) => i + 1); // 3 chunks
  const m = drainer.read(3, ids);
  await tick();
  assert.equal(match.length, 1, 'match chunk 1 in flight');
  const p = drainer.readPlayer('X', [5]); // the newest request
  match[0].resolve(match[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(player.length, 1, 'the player read is issued next');
  assert.deepEqual(player[0].metricIDs, [5]);
  assert.equal(match.length, 1, 'match chunk 2 is held back');
  player[0].resolve([ok(5)]);
  assert.deepEqual((await p).map((r) => r.metricId), [5]);
  await tick();
  assert.equal(match.length, 2, 'match chunk 2 resumes after the player read');
  match[1].resolve(match[1].metricIDs.map((id) => ok(id)));
  await tick();
  match[2].resolve(match[2].metricIDs.map((id) => ok(id)));
  assert.deepEqual((await m).map((r) => r.metricId), ids);
  drainer.stop();
});

test('a match read preempts an older player read (newest-wins across kinds)', async () => {
  const { match, player, drainer } = twoKinds();
  const ids = Array.from({ length: BATCH_CHUNK + 2 }, (_, i) => i + 1); // 2 chunks
  const p = drainer.readPlayer('X', ids);
  await tick();
  assert.equal(player.length, 1, 'player chunk 1 in flight');
  const m = drainer.read(7, [1]); // the newest request
  player[0].resolve(player[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(match.length, 1, 'the match read is issued next');
  assert.equal(match[0].matchID, 7);
  assert.equal(player.length, 1, 'player chunk 2 is held back');
  match[0].resolve([ok(1)]);
  assert.deepEqual((await m).map((r) => r.metricId), [1]);
  await tick();
  assert.equal(player.length, 2, 'player chunk 2 resumes after the match read');
  player[1].resolve(player[1].metricIDs.map((id) => ok(id)));
  assert.deepEqual((await p).map((r) => r.metricId), ids);
  drainer.stop();
});

test('settle-once holds for mixed kinds: a stop() with both kinds in flight rejects each caller exactly once', async () => {
  const { match, player, drainer } = twoKinds();
  const counts = new Map();
  const track = (name, p) => {
    counts.set(name, 0);
    return p.then(
      () => counts.set(name, counts.get(name) + 1),
      () => counts.set(name, counts.get(name) + 1),
    );
  };
  const a = track('match', drainer.read(3, [1]));
  const b = track('player', drainer.readPlayer('X', [1]));
  const c = track('player-queued', drainer.readPlayer('Y', [2]));
  await tick();
  assert.equal(player.length + match.length, 1, 'one scope is in flight; the others wait');
  drainer.stop();
  // Both in-flight batches return after stop(): neither may settle a caller again.
  for (const call of [...match, ...player]) call.resolve(call.metricIDs.map((id) => ok(id)));
  await Promise.all([a, b, c]);
  await tick();
  assert.deepEqual([...counts.values()], [1, 1, 1], 'each caller settled exactly once');
  await assert.rejects(drainer.readPlayer('X', [1]), { message: STOPPED_MESSAGE });
});

test('a player batch that fails rejects only its own steam id; a match read in the same pass completes', async () => {
  const drainer = createMetricValueDrainer({
    match: (matchID, ids) => Promise.resolve(ids.map((id) => ok(id))),
    player: (steamID, ids) => (steamID === 'bad' ? Promise.reject(new Error('player ipc down')) : playerOk(steamID, ids)),
  });
  const bad = drainer.readPlayer('bad', [1]);
  const good = drainer.readPlayer('good', [2]);
  const m = drainer.read(3, [3]);
  await assert.rejects(bad, /player ipc down/);
  assert.deepEqual((await good).map((r) => r.metricId), [2]);
  assert.deepEqual((await m).map((r) => r.metricId), [3]);
  drainer.stop();
});

test('a per-id error from a player batch rejects only the callers that asked for that id', async () => {
  const drainer = createMetricValueDrainer({
    match: unusedPlayer,
    player: (steamID, ids) => Promise.resolve(ids.map((id) => (id === 2 ? failed(2, 'career compute failed') : ok(id)))),
  });
  const good = drainer.readPlayer('A', [1]);
  const bad = drainer.readPlayer('A', [2]);
  assert.deepEqual((await good).map((r) => r.metricId), [1]);
  await assert.rejects(bad, /career compute failed/);
  drainer.stop();
});

// Owner lifetimes: a read whose owners all end is dropped; a shared read with a
// live waiter still runs.

const waitFor = async (cond) => {
  for (let i = 0; i < 100 && !cond(); i++) await tick();
  assert.ok(cond(), 'condition reached');
};

test('a queued read whose only owner ends is removed, rejects with OwnerGoneError, and makes no backend call', async () => {
  const seen = [];
  const drainer = createDrainer((matchID, ids) => {
    seen.push(matchID);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const owner = createOwner();
  const p = drainer.read(3, [1], owner);
  owner.end();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  await tick();
  assert.deepEqual(seen, [], 'no backend call for the dropped read');
  // The drainer keeps serving live reads.
  assert.deepEqual((await drainer.read(4, [2])).map((r) => r.metricId), [2]);
  assert.deepEqual(seen, [4]);
  drainer.stop();
});

test('a queued request shared by a live owner and a dead one still runs; the dead owner ending drops nothing', async () => {
  const seen = [];
  const drainer = createDrainer((matchID, ids) => {
    seen.push(matchID);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const live = createOwner();
  const dead = createOwner();
  const p = drainer.read(3, [1], dead);
  drainer.share(p, live);
  dead.end();
  assert.deepEqual((await p).map((r) => r.metricId), [1]);
  assert.deepEqual(seen, [3], 'one backend call, not dropped for the live waiter');
  assert.equal(drainer.dropped(p), false);
  drainer.stop();
});

test('an in-flight chunk whose owner ends completes; the dead owner gets OwnerGoneError and the drainer carries on', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const owner = createOwner();
  const p = drainer.read(3, [1], owner);
  await waitFor(() => calls.length === 1);
  owner.end();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  calls[0].resolve([ok(1)]); // the chunk is not aborted: it settles, its result is ignored
  const q = drainer.read(4, [2]);
  await waitFor(() => calls.length === 2);
  calls[1].resolve([ok(2)]);
  assert.deepEqual((await q).map((r) => r.metricId), [2]);
  drainer.stop();
});

test('a preempted request whose owner ends is dropped from the queue and never re-issued', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createDrainer(fetchBatch);
  const older = createOwner();
  const p3 = drainer.read(3, [1, 2, 3, 4, 5, 6, 7, 8, 9], older); // two chunks
  await waitFor(() => calls.length === 1); // chunk 1 of match 3 in flight
  const p4 = drainer.read(4, [1]); // a newer match preempts the rest of match 3
  calls[0].resolve([1, 2, 3, 4, 5, 6, 7, 8].map((id) => ok(id)));
  await waitFor(() => calls.length === 2); // match 4 issued; match 3 re-queued
  older.end();
  await assert.rejects(p3, (e) => e instanceof OwnerGoneError);
  calls[1].resolve([ok(1)]);
  await p4;
  await tick();
  assert.deepEqual(calls.map((c) => c.matchID), [3, 4], 'match 3 is not issued again');
  drainer.stop();
});

