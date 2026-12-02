// The match-view metric value read queue. Callers enqueue (match, metric ids)
// and get a promise for their own rows; a single drainer sends everything
// queued at the start of a pass as ONE batch call per distinct match, then
// resolves each caller as its match's batch returns.
//
// Lifecycle (one drainer, three states):
//   idle      no drainer; the next enqueue starts one.
//   running   a pass is queued or in flight; enqueues join the next pass.
//   lingering the queue emptied; the drainer waits LINGER_MS before going
//             idle, so reads arriving just after a burst join without a new
//             drainer. While lingering it holds no token and does no work.
// The state changes happen only in synchronous code (enqueue, the pass loop's
// empty check, the linger timer), which is the single lock: JavaScript runs
// them to completion, so an enqueue lands either in the queue a running pass
// will take, or on a lingering drainer that is revived, or on a new drainer.
//
// The first pass is a microtask, not a synchronous call, so reads enqueued in
// the same tick join it. No timed batching window.
//
// Run: node --test src/lib/metricvaluedrainer.test.js (from frontend/)

export const LINGER_MS = 1000;

/**
 * @param {(matchID: number, metricIDs: number[]) => Promise<Array<{metricId: number, values: any[], error: string}>>} fetchBatch
 *   one backend call for one match; returns one entry per requested metric id.
 * @param {{lingerMs?: number}} [opts]
 * @returns {{read: (matchID: number, metricIDs: number[]) => Promise<any[]>, state: () => string}}
 */
export function createMetricValueDrainer(fetchBatch, { lingerMs = LINGER_MS } = {}) {
  let queue = [];
  let state = 'idle';
  let timer = null;

  function enqueue(req) {
    queue.push(req);
    if (state === 'idle') {
      state = 'running';
      queueMicrotask(loop);
    } else if (state === 'lingering') {
      clearTimeout(timer);
      timer = null;
      state = 'running';
      queueMicrotask(loop);
    }
    // running: the loop picks this up after the current pass.
  }

  async function loop() {
    for (;;) {
      if (queue.length === 0) {
        // The exit decision: synchronous with the enqueue check above.
        state = 'lingering';
        timer = setTimeout(() => {
          if (state !== 'lingering') return;
          timer = null;
          state = 'idle';
        }, lingerMs);
        return;
      }
      const pass = queue;
      queue = [];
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
    // Each match's batch resolves its own callers as it returns.
    await Promise.all(
      [...byMatch].map(async ([matchID, reqs]) => {
        const ids = [...new Set(reqs.flatMap((r) => r.metricIDs))];
        let entries;
        try {
          entries = await fetchBatch(matchID, ids);
        } catch (e) {
          for (const r of reqs) r.reject(e);
          return;
        }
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
      if (!en) {
        req.reject(new Error(`no value result for metric ${id}`));
        return;
      }
      if (en.error) {
        req.reject(new Error(en.error));
        return;
      }
      rows.push(...(en.values || []));
    }
    req.resolve(rows);
  }

  return {
    read(matchID, metricIDs) {
      const ids = [...new Set(metricIDs)];
      return new Promise((resolve, reject) => {
        enqueue({ matchID, metricIDs: ids, resolve, reject });
      });
    },
    state: () => state,
  };
}
