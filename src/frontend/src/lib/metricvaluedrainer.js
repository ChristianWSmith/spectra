// The metric value read queue, for the match view and the profile view. One
// drainer per process, alive for the life of the page: it blocks while nothing
// is queued and wakes on the next enqueue, so a read after any idle gap
// resolves with no re-spawn. Each pass takes everything queued at its start
// and sends backend calls grouped by scope; each caller resolves once all of
// its ids have arrived.
//
// A read has a kind and a subject, and its scope is the key "<kind>:<subject>":
// "match:<matchID>" for a match read, "player:<steamID>" for a profile read.
// Each kind has its own fetcher (fetchers.match, fetchers.player). Reads of the
// same scope in one pass share one backend call per chunk.
//
// The newest request wins, across both kinds. The scope of the most recent
// read (latestScope) is served first, and a chunk of any other scope is held
// back while a read for latestScope is waiting. A held-back caller is
// re-queued, never rejected, and completes in a later pass. A chunk already
// in flight is not aborted.
//
// A scope's ids go out in chunks of BATCH_CHUNK. The first pass is a
// microtask (the wake), not a synchronous call, so reads enqueued in the same
// tick join it. No timers anywhere in this module.
//
// stop() is the teardown: it rejects every queued and in-flight caller with
// one clear error, drops the queue, and makes later reads fail fast. Every
// caller settles exactly once (a per-request flag guards resolve and reject),
// so a batch that returns after stop() is ignored.
//
// Run: node --test src/lib/metricvaluedrainer.test.js (from frontend/)

export const STOPPED_MESSAGE = 'the metric value reader was stopped';

// Ids per backend call. A scope with more ids is read in chunks of this size.
export const BATCH_CHUNK = 8;

/**
 * @typedef {(subject: any, metricIDs: number[]) => Promise<Array<{metricId: number, values: any[], error: string}>>} FetchBatch
 *   one backend call for one subject (a match id or a steam id); returns one
 *   entry per requested metric id.
 */

/**
 * @param {{match: FetchBatch, player: FetchBatch}} fetchers one fetcher per kind.
 * @param {{signal?: AbortSignal}} [opts] aborting the signal is the same as stop().
 * @returns {{read: (matchID: number, metricIDs: number[]) => Promise<any[]>,
 *   readPlayer: (steamID: string, metricIDs: number[]) => Promise<any[]>,
 *   stop: () => void, stopped: () => boolean}}
 */
export function createMetricValueDrainer(fetchers, { signal } = {}) {
  let queue = [];
  const inflight = new Set(); // requests in a pass, not yet settled
  let started = false;
  let stopped = false;
  let wake = null; // resolves the blocked loop when a read is enqueued
  let latestScope = null; // scope of the most recent read request

  function finish(req, ok, value) {
    if (req.done) return;
    req.done = true;
    inflight.delete(req);
    if (ok) req.resolve(value);
    else req.reject(value);
  }

  function enqueue(req) {
    queue.push(req);
    latestScope = req.scope;
    if (!started) {
      // Start as a microtask so the reads of this tick queue before the first pass.
      started = true;
      queueMicrotask(loop);
    }
    if (wake) {
      const w = wake;
      wake = null;
      w();
    }
  }

  async function loop() {
    while (!stopped) {
      if (queue.length === 0) {
        await new Promise((resolve) => {
          wake = resolve;
        });
        continue;
      }
      const pass = queue;
      queue = [];
      for (const r of pass) inflight.add(r);
      await runPass(pass);
    }
  }

  // True while a read for scope is queued or in this pass.
  function hasPending(scope) {
    for (const r of queue) if (r.scope === scope) return true;
    for (const r of inflight) if (r.scope === scope) return true;
    return false;
  }

  // A chunk of scope is held back while a different scope is the newest
  // request and has reads waiting.
  function preempted(scope) {
    return latestScope !== scope && hasPending(latestScope);
  }

  async function runPass(pass) {
    const byScope = new Map(); // scope -> reqs
    for (const req of pass) {
      let reqs = byScope.get(req.scope);
      if (!reqs) byScope.set(req.scope, (reqs = []));
      reqs.push(req);
    }
    // The newest scope's group is first, so its first chunk is issued before
    // the other groups are considered.
    const groups = [...byScope].sort(([a], [b]) => (b === latestScope) - (a === latestScope));
    await Promise.all(groups.map(([scope, reqs]) => runGroup(scope, reqs)));
  }

  // One scope's reads of this pass, in chunks of BATCH_CHUNK ids. A held-back
  // chunk re-queues the callers still waiting; they keep the ids they got.
  async function runGroup(scope, reqs) {
    const { kind, subject } = reqs[0]; // every req in a scope shares one key
    const need = [...new Set(reqs.flatMap((r) => r.metricIDs.filter((id) => !r.got.has(id))))];
    for (let i = 0; i < need.length && !stopped; i += BATCH_CHUNK) {
      if (preempted(scope)) {
        requeue(reqs);
        return;
      }
      const ids = need.slice(i, i + BATCH_CHUNK);
      let entries;
      try {
        entries = await fetchers[kind](subject, ids);
      } catch (e) {
        for (const r of reqs) finish(r, false, e);
        return;
      }
      if (stopped) return; // stop() already settled these callers
      deliver(reqs, ids, entries || []);
    }
  }

  // Moves the callers still waiting back onto the queue for a later pass.
  function requeue(reqs) {
    for (const r of reqs) {
      if (r.done) continue;
      inflight.delete(r);
      queue.push(r);
    }
  }

  // Stores one chunk's entries on each caller that asked for those ids, and
  // settles a caller once all of its ids are in. One failing id rejects only
  // the callers that asked for it.
  function deliver(reqs, ids, entries) {
    const byId = new Map(entries.map((en) => [en.metricId, en]));
    for (const r of reqs) {
      if (r.done) continue;
      for (const id of r.metricIDs) {
        if (r.got.has(id) || !ids.includes(id)) continue;
        const en = byId.get(id);
        if (!en) {
          finish(r, false, new Error(`no value result for metric ${id}`));
          break;
        }
        if (en.error) {
          finish(r, false, new Error(en.error));
          break;
        }
        r.got.set(id, en);
      }
      if (!r.done && r.metricIDs.every((id) => r.got.has(id))) {
        finish(r, true, r.metricIDs.flatMap((id) => r.got.get(id).values || []));
      }
    }
  }

  function stop() {
    if (stopped) return;
    stopped = true;
    const err = new Error(STOPPED_MESSAGE);
    const pending = [...queue, ...inflight];
    queue = [];
    for (const r of pending) finish(r, false, err);
    if (wake) {
      const w = wake;
      wake = null;
      w(); // let the blocked loop observe stopped and return
    }
  }

  if (signal) {
    if (signal.aborted) stop();
    else signal.addEventListener('abort', stop, { once: true });
  }

  // One read of kind for subject. The scope is the key the newest-wins rule
  // compares; two reads share a scope only when kind and subject both match.
  function makeRead(kind, subject, metricIDs) {
    const ids = [...new Set(metricIDs)];
    return new Promise((resolve, reject) => {
      const req = {
        kind,
        subject,
        scope: `${kind}:${subject}`,
        metricIDs: ids,
        got: new Map(),
        resolve,
        reject,
        done: false,
      };
      if (stopped) return finish(req, false, new Error(STOPPED_MESSAGE));
      enqueue(req);
    });
  }

  return {
    read: (matchID, metricIDs) => makeRead('match', matchID, metricIDs),
    readPlayer: (steamID, metricIDs) => makeRead('player', steamID, metricIDs),
    stop,
    stopped: () => stopped,
  };
}
