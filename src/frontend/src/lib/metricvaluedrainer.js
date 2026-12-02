// The match-view metric value read queue. One drainer per process, alive for
// the life of the page: it blocks while nothing is queued and wakes on the
// next enqueue, so a read after any idle gap resolves with no re-spawn. Each
// pass takes everything queued at its start and sends ONE batch call per
// distinct match; each match's callers resolve as that match's batch returns.
//
// The first pass is a microtask (the wake), not a synchronous call, so reads
// enqueued in the same tick join it. No timers anywhere in this module.
//
// stop() is the teardown: it rejects every queued and in-flight caller with
// one clear error, drops the queue, and makes later reads fail fast. Every
// caller settles exactly once (a per-request flag guards resolve and reject),
// so a batch that returns after stop() is ignored.
//
// Run: node --test src/lib/metricvaluedrainer.test.js (from frontend/)

export const STOPPED_MESSAGE = 'the metric value reader was stopped';

/**
 * @param {(matchID: number, metricIDs: number[]) => Promise<Array<{metricId: number, values: any[], error: string}>>} fetchBatch
 *   one backend call for one match; returns one entry per requested metric id.
 * @param {{signal?: AbortSignal}} [opts] aborting the signal is the same as stop().
 * @returns {{read: (matchID: number, metricIDs: number[]) => Promise<any[]>, stop: () => void, stopped: () => boolean}}
 */
export function createMetricValueDrainer(fetchBatch, { signal } = {}) {
  let queue = [];
  const inflight = new Set(); // requests in a pass, not yet settled
  let started = false;
  let stopped = false;
  let wake = null; // resolves the blocked loop when a read is enqueued

  function finish(req, ok, value) {
    if (req.done) return;
    req.done = true;
    inflight.delete(req);
    if (ok) req.resolve(value);
    else req.reject(value);
  }

  function enqueue(req) {
    queue.push(req);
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

  async function runPass(pass) {
    const byMatch = new Map(); // matchID -> reqs
    for (const req of pass) {
      let reqs = byMatch.get(req.matchID);
      if (!reqs) byMatch.set(req.matchID, (reqs = []));
      reqs.push(req);
    }
    // Each match's batch settles its own callers as it returns.
    await Promise.all(
      [...byMatch].map(async ([matchID, reqs]) => {
        const ids = [...new Set(reqs.flatMap((r) => r.metricIDs))];
        let entries;
        try {
          entries = await fetchBatch(matchID, ids);
        } catch (e) {
          for (const r of reqs) finish(r, false, e);
          return;
        }
        if (stopped) return; // stop() already settled these callers
        const byId = new Map((entries || []).map((en) => [en.metricId, en]));
        for (const r of reqs) settle(r, byId);
      }),
    );
  }

  // A caller gets the rows of its own ids, in its request order. One failing
  // id rejects this caller only.
  function settle(req, byId) {
    const rows = [];
    for (const id of req.metricIDs) {
      const en = byId.get(id);
      if (!en) return finish(req, false, new Error(`no value result for metric ${id}`));
      if (en.error) return finish(req, false, new Error(en.error));
      rows.push(...(en.values || []));
    }
    finish(req, true, rows);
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

  return {
    read(matchID, metricIDs) {
      const ids = [...new Set(metricIDs)];
      return new Promise((resolve, reject) => {
        const req = { matchID, metricIDs: ids, resolve, reject, done: false };
        if (stopped) return finish(req, false, new Error(STOPPED_MESSAGE));
        enqueue(req);
      });
    },
    stop,
    stopped: () => stopped,
  };
}
