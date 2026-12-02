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

// A batched fetch (player or state) that records each call's first argument
// (the steam ids or the units) and its metric ids, and returns a deferred.
function recordingBatch() {
  const calls = [];
  const fetch = (arg, metricIDs) => {
    let resolve, reject;
    const p = new Promise((res, rej) => {
      resolve = res;
      reject = rej;
    });
    calls.push({ arg, metricIDs, resolve, reject });
    return p;
  };
  return { fetch, calls };
}

// One player batch entry per (steam id, metric id).
const pairOk = (steamId, metricId) => ({
  steamId,
  metricId,
  values: [{ metricId, subjectKey: steamId, value: metricId }],
  error: '',
});
const pairFailed = (steamId, metricId, error) => ({ steamId, metricId, values: [], error });
// Every pair of a recorded player call, all ok.
const pairsOf = (call) => call.arg.flatMap((s) => call.metricIDs.map((id) => pairOk(s, id)));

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

// Both kinds at once: match has its own recording fetcher, player a batch one.
// The kinds this file does not drive refuse any call.
function twoKinds() {
  const match = recordingFetch();
  const player = recordingBatch();
  const drainer = createMetricValueDrainer({
    match: match.fetchBatch,
    player: player.fetch,
    round: unusedPlayer,
    series: unusedPlayer,
    state: unusedPlayer,
  });
  return { match: match.calls, player: player.calls, drainer };
}

test('player reads queued in one tick make ONE batch call for every steam id', async () => {
  const { player, drainer } = twoKinds();
  const reads = [drainer.readPlayer('A', [1]), drainer.readPlayer('A', [2, 1]), drainer.readPlayer('B', [1])];
  await tick();
  assert.equal(player.length, 1, 'one batch call for the pass');
  assert.deepEqual([...player[0].arg].sort(), ['A', 'B'], 'the steam ids of the pass');
  assert.deepEqual([...player[0].metricIDs].sort(), [1, 2], 'the union of the metric ids, each once');
  player[0].resolve(pairsOf(player[0]));
  const results = await Promise.all(reads);
  assert.deepEqual(results[1].map((r) => r.metricId), [2, 1], 'each caller gets its own ids in its order');
  assert.deepEqual(results[2].map((r) => r.metricId), [1]);
  drainer.stop();
});

test('player reads over more metric ids than BATCH_CHUNK are chunked; each chunk is one batch call', async () => {
  const { player, drainer } = twoKinds();
  const ids = Array.from({ length: BATCH_CHUNK + 2 }, (_, i) => i + 1);
  const reads = [drainer.readPlayer('A', ids), drainer.readPlayer('B', [1])];
  await tick();
  assert.equal(player.length, 1, 'chunk 1 of the pass');
  assert.equal(player[0].metricIDs.length, BATCH_CHUNK);
  player[0].resolve(pairsOf(player[0]));
  await tick();
  assert.equal(player.length, 2, 'chunk 2 of the pass');
  assert.deepEqual([...player[1].arg].sort(), ['A'], 'chunk 2 names only steam id A, the one still waiting');
  player[1].resolve(pairsOf(player[1]));
  const [a] = await Promise.all(reads);
  assert.deepEqual(a.map((r) => r.metricId), ids);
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
  player[0].resolve([pairOk('X', 5)]);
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
  player[0].resolve(pairsOf(player[0]));
  await tick();
  assert.equal(match.length, 1, 'the match read is issued next');
  assert.equal(match[0].matchID, 7);
  assert.equal(player.length, 1, 'player chunk 2 is held back');
  match[0].resolve([ok(1)]);
  assert.deepEqual((await m).map((r) => r.metricId), [1]);
  await tick();
  assert.equal(player.length, 2, 'player chunk 2 resumes after the match read');
  player[1].resolve(pairsOf(player[1]));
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
  for (const call of match) call.resolve(call.metricIDs.map((id) => ok(id)));
  for (const call of player) call.resolve(pairsOf(call));
  await Promise.all([a, b, c]);
  await tick();
  assert.deepEqual([...counts.values()], [1, 1, 1], 'each caller settled exactly once');
  await assert.rejects(drainer.readPlayer('X', [1]), { message: STOPPED_MESSAGE });
});

test('a failing player batch rejects every player read of that pass; a match read in the same pass completes, and the next pass works', async () => {
  // The player batch is one call for the pass, so a whole-call failure hits every steam id in it.
  let fail = true;
  const drainer = createMetricValueDrainer({
    match: (matchID, ids) => Promise.resolve(ids.map((id) => ok(id))),
    player: (steamIDs, ids) =>
      fail ? Promise.reject(new Error('player ipc down')) : Promise.resolve(steamIDs.flatMap((s) => ids.map((id) => pairOk(s, id)))),
    round: unusedPlayer,
    series: unusedPlayer,
    state: unusedPlayer,
  });
  const bad = drainer.readPlayer('bad', [1]);
  const good = drainer.readPlayer('good', [2]);
  const m = drainer.read(3, [3]);
  await assert.rejects(bad, /player ipc down/);
  await assert.rejects(good, /player ipc down/);
  assert.deepEqual((await m).map((r) => r.metricId), [3]);
  fail = false;
  assert.deepEqual((await drainer.readPlayer('good', [2])).map((r) => r.metricId), [2]);
  drainer.stop();
});

test('a per-pair error from a player batch rejects only the callers that asked for that metric', async () => {
  const drainer = createMetricValueDrainer({
    match: unusedPlayer,
    player: (steamIDs, ids) =>
      Promise.resolve(steamIDs.flatMap((s) => ids.map((id) => (id === 2 ? pairFailed(s, 2, 'career compute failed') : pairOk(s, id))))),
    round: unusedPlayer,
    series: unusedPlayer,
    state: unusedPlayer,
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


// State reads: one batch call per pass, whatever the number of units.
const stateOnly = (state) =>
  createMetricValueDrainer({
    match: unusedPlayer,
    player: unusedPlayer,
    round: unusedPlayer,
    series: unusedPlayer,
    state,
  });

test('state requests in one pass make ONE state batch call', async () => {
  const state = recordingBatch();
  const drainer = stateOnly(state.fetch);
  const reads = [drainer.readState('match', 3), drainer.readState('match', 3), drainer.readState('player', '76561198000000001')];
  await tick();
  assert.equal(state.calls.length, 1, 'one state call for the pass');
  assert.deepEqual(
    state.calls[0].arg,
    [
      { scope: 'match', id: '3' },
      { scope: 'player', id: '76561198000000001' },
    ],
    'each unit once, in request order',
  );
  state.calls[0].resolve([
    { scope: 'match', id: '3', states: [{ metricId: 1, state: 'fresh' }] },
    { scope: 'player', id: '76561198000000001', states: [{ metricId: 2, state: 'behind' }] },
  ]);
  const [a, b, c] = await Promise.all(reads);
  assert.deepEqual(a, [{ metricId: 1, state: 'fresh' }]);
  assert.deepEqual(b, a, 'two reads of one unit get its states');
  assert.deepEqual(c, [{ metricId: 2, state: 'behind' }]);
  drainer.stop();
});

test('a malformed state unit is refused before it is queued; only its own caller fails', async () => {
  const state = recordingBatch();
  const drainer = stateOnly(state.fetch);
  const bad = drainer.readState('round', 3);
  const empty = drainer.readState('match', '');
  const good = drainer.readState('match', 4);
  await assert.rejects(bad, /no metric state for unit round/);
  await assert.rejects(empty, /no metric state for unit match/);
  await tick();
  assert.equal(state.calls.length, 1, 'the valid unit still gets its batch');
  assert.deepEqual(state.calls[0].arg.map((u) => `${u.scope}:${u.id}`), ['match:4'], 'no malformed unit reaches the batch');
  state.calls[0].resolve([{ scope: 'match', id: '4', states: [] }]);
  assert.deepEqual(await good, []);
  drainer.stop();
});

test('a state batch the backend fails rejects every state caller of that pass; the next pass works', async () => {
  const state = recordingBatch();
  const drainer = stateOnly(state.fetch);
  const a = drainer.readState('match', 3);
  const b = drainer.readState('match', 99); // an unknown unit: the backend fails the whole batch
  await tick();
  state.calls[0].reject(new Error('unknown match 99'));
  await assert.rejects(a, /unknown match 99/);
  await assert.rejects(b, /unknown match 99/);
  const again = drainer.readState('match', 3);
  await tick();
  state.calls[1].resolve([{ scope: 'match', id: '3', states: [{ metricId: 1, state: 'fresh' }] }]);
  assert.deepEqual(await again, [{ metricId: 1, state: 'fresh' }]);
  drainer.stop();
});

test('a newer state read preempts an older match read (newest-wins across kinds)', async () => {
  const match = recordingFetch();
  const state = recordingBatch();
  const drainer = createMetricValueDrainer({
    match: match.fetchBatch,
    player: unusedPlayer,
    round: unusedPlayer,
    series: unusedPlayer,
    state: state.fetch,
  });
  const ids = Array.from({ length: BATCH_CHUNK + 2 }, (_, i) => i + 1); // 2 chunks
  const m = drainer.read(3, ids);
  await tick();
  assert.equal(match.calls.length, 1, 'match chunk 1 in flight');
  const s = drainer.readState('player', 'X'); // the newest request
  match.calls[0].resolve(match.calls[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(state.calls.length, 1, 'the state read is issued next');
  assert.equal(match.calls.length, 1, 'match chunk 2 is held back');
  state.calls[0].resolve([{ scope: 'player', id: 'X', states: [] }]);
  assert.deepEqual(await s, []);
  await tick();
  assert.equal(match.calls.length, 2, 'match chunk 2 resumes after the state read');
  match.calls[1].resolve(match.calls[1].metricIDs.map((id) => ok(id)));
  assert.deepEqual((await m).map((r) => r.metricId), ids);
  drainer.stop();
});

test('a queued state read whose only owner ends is dropped: no state call, OwnerGoneError', async () => {
  const state = recordingBatch();
  const drainer = stateOnly(state.fetch);
  const owner = createOwner();
  const p = drainer.readState('match', 3, owner);
  owner.end();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  await tick();
  assert.equal(state.calls.length, 0, 'no backend call for the dropped read');
  drainer.stop();
});

// Round reads: one per-round call per pass, owner-dropped like the others.
const roundOnly = (round) =>
  createMetricValueDrainer({
    match: unusedPlayer,
    player: unusedPlayer,
    round,
    series: unusedPlayer,
    state: unusedPlayer,
  });

test('round reads: one call per round per pass, each for its own round', async () => {
  const round = recordingFetch();
  const drainer = roundOnly(round.fetchBatch);
  const reads = [drainer.readRound(3, 1, [7]), drainer.readRound(3, 1, [8]), drainer.readRound(3, 2, [7])];
  await tick();
  // Round 2 is the newest read, so it is issued first; round 1 waits for it (newest-wins).
  assert.equal(round.calls.length, 1, 'the newest round first');
  assert.equal(round.calls[0].matchID.round, 2);
  round.calls[0].resolve(round.calls[0].metricIDs.map((id) => ok(id)));
  await tick();
  assert.equal(round.calls.length, 2, 'one call per round');
  assert.equal(round.calls[1].matchID.round, 1);
  assert.deepEqual([...round.calls[1].metricIDs].sort(), [7, 8], 'round 1: the union of its ids');
  round.calls[1].resolve(round.calls[1].metricIDs.map((id) => ok(id)));
  const [a, b, c] = await Promise.all(reads);
  assert.deepEqual(a.map((r) => r.metricId), [7]);
  assert.deepEqual(b.map((r) => r.metricId), [8]);
  assert.deepEqual(c.map((r) => r.metricId), [7]);
  drainer.stop();
});

test('a round read is owner-dropped when its owner dies, queued or in flight', async () => {
  const round = recordingFetch();
  const drainer = roundOnly(round.fetchBatch);
  const queued = createOwner();
  const q = drainer.readRound(3, 1, [7], queued);
  queued.end();
  await assert.rejects(q, (e) => e instanceof OwnerGoneError);
  await tick();
  assert.equal(round.calls.length, 0, 'a queued round read of a dead owner makes no call');

  const inflight = createOwner();
  const p = drainer.readRound(3, 2, [7], inflight);
  await waitFor(() => round.calls.length === 1);
  inflight.end();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  round.calls[0].resolve([ok(7)]); // the chunk is not aborted: its result is simply not delivered
  // The drainer keeps serving live round reads.
  const live = drainer.readRound(3, 3, [9]);
  await waitFor(() => round.calls.length === 2);
  round.calls[1].resolve([ok(9)]);
  assert.deepEqual((await live).map((r) => r.metricId), [9]);
  drainer.stop();
});

// Series reads: one call per steam id per pass, with the union of its ids.
test('series reads for one steam id in one pass make ONE call with the union of their ids', async () => {
  const series = recordingFetch();
  const drainer = createMetricValueDrainer({
    match: unusedPlayer,
    player: unusedPlayer,
    round: unusedPlayer,
    series: series.fetchBatch,
    state: unusedPlayer,
  });
  const reads = [drainer.readSeries('A', [1]), drainer.readSeries('A', [2, 1])];
  await tick();
  assert.equal(series.calls.length, 1, 'one call for steam id A');
  assert.equal(series.calls[0].matchID, 'A');
  assert.deepEqual([...series.calls[0].metricIDs].sort(), [1, 2]);
  series.calls[0].resolve(series.calls[0].metricIDs.map((id) => ok(id, [{ metricId: id, matchId: 9, value: id }])));
  const [, b] = await Promise.all(reads);
  assert.deepEqual(b.map((p) => p.metricId), [2, 1], 'each caller gets its own points, in its id order');
  drainer.stop();
});

// A record fetch that counts its calls and returns a deferred the test settles.
function deferredRecord() {
  const calls = [];
  const fetch = () => {
    let resolve, reject;
    const p = new Promise((res, rej) => {
      resolve = res;
      reject = rej;
    });
    calls.push({ resolve, reject });
    return p;
  };
  return { fetch, calls };
}

test('a record read settles with its fetch result', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  let n = 0;
  const v = await drainer.readRecord(7, 'GetMatch', {}, () => {
    n++;
    return Promise.resolve({ id: 7 });
  });
  assert.deepEqual(v, { id: 7 });
  assert.equal(n, 1);
  drainer.stop();
});

test('a record read with no metric ids settles: the record kind never waits on chunks', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const v = await drainer.readRecord(7, 'GetRounds', {}, () => Promise.resolve([]));
  assert.deepEqual(v, []);
  drainer.stop();
});

test('record reads for different matches do not share a scope: each makes its own call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const a = deferredRecord();
  const b = deferredRecord();
  const pa = drainer.readRecord(1, 'GetRounds', {}, a.fetch);
  const pb = drainer.readRecord(2, 'GetRounds', {}, b.fetch);
  await tick();
  assert.equal(b.calls.length, 1, 'the newest scope is issued');
  assert.equal(a.calls.length, 0, 'the older scope is held back, not shared');
  b.calls[0].resolve('two');
  assert.equal(await pb, 'two');
  await tick();
  assert.equal(a.calls.length, 1, 'the older scope makes its own call');
  a.calls[0].resolve('one');
  assert.equal(await pa, 'one');
  drainer.stop();
});

test('record reads of the same match and args share one call (dedupe)', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const p1 = drainer.readRecord(1, 'GetScoreboard', { sortKey: 'kills', desc: true }, d.fetch);
  const p2 = drainer.readRecord(1, 'GetScoreboard', { sortKey: 'kills', desc: true }, d.fetch);
  await tick();
  assert.equal(d.calls.length, 1, 'one call for both reads');
  d.calls[0].resolve(['rows']);
  assert.deepEqual(await p1, ['rows']);
  assert.deepEqual(await p2, ['rows']);
  drainer.stop();
});

test('record reads of the same match with different args do not share a call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const a = deferredRecord();
  const b = deferredRecord();
  const pa = drainer.readRecord(1, 'GetScoreboard', { sortKey: 'kills', desc: true }, a.fetch);
  const pb = drainer.readRecord(1, 'GetScoreboard', { sortKey: 'deaths', desc: true }, b.fetch);
  await tick();
  assert.equal(b.calls.length, 1, 'the newest args are issued');
  assert.equal(a.calls.length, 0, 'the older args are held back, not shared');
  b.calls[0].resolve('b');
  assert.equal(await pb, 'b');
  await tick();
  assert.equal(a.calls.length, 1, 'the older args make their own call');
  a.calls[0].resolve('a');
  assert.equal(await pa, 'a');
  drainer.stop();
});

test('a newer record read preempts an older queued one: the older is requeued, not rejected', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const older = deferredRecord();
  const newer = deferredRecord();
  const pOld = drainer.readRecord(1, 'GetMatch', {}, older.fetch);
  const pNew = drainer.readRecord(2, 'GetMatch', {}, newer.fetch);
  await tick();
  assert.equal(newer.calls.length, 1, 'the newest is issued first');
  assert.equal(older.calls.length, 0, 'the older is held back');
  newer.calls[0].resolve('new');
  assert.equal(await pNew, 'new');
  await tick();
  assert.equal(older.calls.length, 1, 'the older is requeued and issued in a later pass');
  older.calls[0].resolve('old');
  assert.equal(await pOld, 'old');
  drainer.stop();
});

test('a queued record read whose only owner ends is dropped: no call, OwnerGoneError', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const owner = createOwner();
  const p = drainer.readRecord(1, 'GetClutches', {}, d.fetch, owner);
  owner.end();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  await tick();
  assert.equal(d.calls.length, 0, 'no call for the dropped read');
  drainer.stop();
});

test('stop() rejects every queued and in-flight record read', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const p1 = drainer.readRecord(1, 'GetRounds', {}, d.fetch);
  const p2 = drainer.readRecord(2, 'GetRounds', {}, deferredRecord().fetch);
  await tick();
  drainer.stop();
  await assert.rejects(p1, (e) => e.message === STOPPED_MESSAGE);
  await assert.rejects(p2, (e) => e.message === STOPPED_MESSAGE);
});

test('a metric read in the same pass as a record read is unaffected', async () => {
  const match = recordingFetch();
  const drainer = createDrainer(match.fetchBatch);
  const d = deferredRecord();
  const pRec = drainer.readRecord(1, 'GetMatch', {}, d.fetch);
  const pMetric = drainer.read(1, [5]); // the newest read: issued first
  await tick();
  assert.equal(match.calls.length, 1, 'one metric call');
  assert.deepEqual(match.calls[0].metricIDs, [5]);
  assert.equal(d.calls.length, 0, 'the record read waits for the newer metric read');
  match.calls[0].resolve([ok(5)]);
  assert.deepEqual((await pMetric).map((r) => r.metricId), [5]);
  await tick();
  assert.equal(d.calls.length, 1, 'one record call after the metric read');
  d.calls[0].resolve('record');
  assert.equal(await pRec, 'record');
  drainer.stop();
});

test('an sql read settles with its fetch result', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  let n = 0;
  const v = await drainer.readSQL('SELECT 1', () => {
    n++;
    return Promise.resolve({ columns: ['x'], rows: [[1]] });
  });
  assert.deepEqual(v, { columns: ['x'], rows: [[1]] });
  assert.equal(n, 1);
  drainer.stop();
});

test('two sql reads of the same bound text share one fetch call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const p1 = drainer.readSQL('SELECT * FROM t WHERE m = 7', d.fetch);
  const p2 = drainer.readSQL('SELECT * FROM t WHERE m = 7', deferredRecord().fetch);
  await tick();
  assert.equal(d.calls.length, 1, 'one call for both reads');
  d.calls[0].resolve('rows');
  assert.equal(await p1, 'rows');
  assert.equal(await p2, 'rows');
  drainer.stop();
});

test('sql reads of different bound text do not share a call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const a = deferredRecord();
  const b = deferredRecord();
  const pa = drainer.readSQL('SELECT * FROM t WHERE m = 1', a.fetch);
  const pb = drainer.readSQL('SELECT * FROM t WHERE m = 2', b.fetch);
  await tick();
  assert.equal(b.calls.length, 1, 'the newest text is issued');
  assert.equal(a.calls.length, 0, 'the older text is held back, not shared');
  b.calls[0].resolve('two');
  assert.equal(await pb, 'two');
  await tick();
  assert.equal(a.calls.length, 1, 'the older text makes its own call');
  a.calls[0].resolve('one');
  assert.equal(await pa, 'one');
  drainer.stop();
});

test('a newer sql read preempts an older queued one: the older is requeued, not rejected', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const older = deferredRecord();
  const newer = deferredRecord();
  const po = drainer.readSQL('SELECT 1', older.fetch);
  const pn = drainer.readSQL('SELECT 2', newer.fetch);
  await tick();
  assert.equal(older.calls.length, 0, 'the older scope is held back');
  assert.equal(newer.calls.length, 1, 'the newest scope is issued');
  newer.calls[0].resolve('new');
  assert.equal(await pn, 'new');
  await tick();
  assert.equal(older.calls.length, 1, 'the requeued older read runs in a later pass');
  older.calls[0].resolve('old');
  assert.equal(await po, 'old', 'the older read settles with its result, not a rejection');
  drainer.stop();
});

test('owner drop rejects a queued sql read with OwnerGoneError and makes no fetch call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const busy = deferredRecord();
  const queuedFetch = deferredRecord();
  const first = drainer.readSQL('SELECT busy', busy.fetch);
  await tick(); // the first read is in flight
  const owner = createOwner();
  const queued = drainer.readSQL('SELECT queued', queuedFetch.fetch, owner);
  owner.end();
  await assert.rejects(queued, (e) => e instanceof OwnerGoneError);
  busy.calls[0].resolve('busy');
  assert.equal(await first, 'busy');
  await tick();
  assert.equal(queuedFetch.calls.length, 0, 'no backend call for the dropped sql read');
  drainer.stop();
});

test('stop() rejects every queued and in-flight sql read', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const p1 = drainer.readSQL('SELECT 1', d.fetch);
  const p2 = drainer.readSQL('SELECT 2', deferredRecord().fetch);
  await tick();
  drainer.stop();
  await assert.rejects(p1, { message: STOPPED_MESSAGE });
  await assert.rejects(p2, { message: STOPPED_MESSAGE });
  const late = deferredRecord();
  await assert.rejects(drainer.readSQL('SELECT 3', late.fetch), { message: STOPPED_MESSAGE });
  await tick();
  assert.equal(late.calls.length, 0, 'no call after stop()');
});

test('profile and library record scopes do not share with a match scope of the same read', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const calls = [];
  const fetchAs = (tag) => () => {
    calls.push(tag);
    return Promise.resolve(tag);
  };
  const values = await Promise.all([
    drainer.readRecordIn('player:76561', 'GetProfile', {}, fetchAs('profile')),
    drainer.readRecordIn('match:7', 'GetProfile', {}, fetchAs('match')),
    drainer.readRecordIn('library', 'ListMapNames', {}, fetchAs('library')),
    drainer.readRecordIn('library', 'ListMetrics', {}, fetchAs('metrics')),
  ]);
  assert.deepEqual(values, ['profile', 'match', 'library', 'metrics']);
  assert.deepEqual(calls.slice().sort(), ['library', 'match', 'metrics', 'profile'], 'one call per scope');
  drainer.stop();
});

test('two heatmap reads for the same match and args share one call in one pass', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const args = { kind: 'kill', filter: { side: 'ct' } };
  const p1 = drainer.readRecordIn('match:7', 'GetHeatmap', args, d.fetch);
  const p2 = drainer.readRecordIn('match:7', 'GetHeatmap', { kind: 'kill', filter: { side: 'ct' } }, deferredRecord().fetch);
  await tick();
  assert.equal(d.calls.length, 1, 'one backend call for the pass');
  d.calls[0].resolve('raster');
  assert.equal(await p1, 'raster');
  assert.equal(await p2, 'raster', 'the second caller gets the shared result');
  drainer.stop();
});

test('a heatmap read is not cached across passes: a second pass calls the backend again', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  let n = 0;
  const fetch = () => {
    n++;
    return Promise.resolve(`pass ${n}`);
  };
  const first = await drainer.readRecordIn('match:7', 'GetHeatmapKD', { filter: {} }, fetch);
  const second = await drainer.readRecordIn('match:7', 'GetHeatmapKD', { filter: {} }, fetch);
  assert.equal(first, 'pass 1');
  assert.equal(second, 'pass 2', 'the drainer keeps no result between passes');
  assert.equal(n, 2);
  drainer.stop();
});

test('a library list scope does not share with a match scope of the same read name', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const lib = deferredRecord();
  const match = deferredRecord();
  const pl = drainer.readRecordIn('library', 'ListMatches', { query: '' }, lib.fetch);
  const pm = drainer.readRecordIn('match:7', 'ListMatches', { query: '' }, match.fetch);
  await tick();
  assert.equal(match.calls.length, 1, 'the newest scope is issued');
  assert.equal(lib.calls.length, 0, 'the library scope is held back, not shared with the match');
  match.calls[0].resolve('match');
  assert.equal(await pm, 'match');
  await tick();
  assert.equal(lib.calls.length, 1, 'the library list makes its own call');
  lib.calls[0].resolve('library');
  assert.equal(await pl, 'library');
  drainer.stop();
});

test('two pages of one library list do not share a call: the afterID is part of the scope', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const page0 = deferredRecord();
  const page50 = deferredRecord();
  const p0 = drainer.readRecordIn('library', 'ListMatchesPage', { query: '', afterID: 0, limit: 50 }, page0.fetch);
  const p50 = drainer.readRecordIn('library', 'ListMatchesPage', { query: '', afterID: 50, limit: 50 }, page50.fetch);
  await tick();
  assert.equal(page50.calls.length, 1, 'the newest page is issued');
  page50.calls[0].resolve('page 2');
  assert.equal(await p50, 'page 2');
  await tick();
  assert.equal(page0.calls.length, 1, 'the first page is a separate call, not deduped into the second');
  page0.calls[0].resolve('page 1');
  assert.equal(await p0, 'page 1');
  drainer.stop();
});

test('the same library page twice in one pass shares one call', async () => {
  const drainer = createDrainer(() => Promise.reject(new Error('unexpected match read')));
  const d = deferredRecord();
  const args = { query: '', afterID: 0, limit: 50 };
  const p1 = drainer.readRecordIn('library', 'ListMatchesPage', args, d.fetch);
  const p2 = drainer.readRecordIn('library', 'ListMatchesPage', { query: '', afterID: 0, limit: 50 }, deferredRecord().fetch);
  await tick();
  assert.equal(d.calls.length, 1, 'one backend call for the pass');
  d.calls[0].resolve('window');
  assert.equal(await p1, 'window');
  assert.equal(await p2, 'window', 'the second caller gets the shared window');
  drainer.stop();
});
