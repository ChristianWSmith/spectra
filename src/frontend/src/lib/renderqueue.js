// renderqueue.js — the high-res render queue of the CS2 data dialog. The user presses Render on one or
// more maps. The queue hands every map waiting at that moment to the backend in ONE RenderMaps call, and
// the backend's memory budget decides how many of them draw at once. Each map is its own row: its state
// comes from the run's rows (the events, and the poll), and its end (afterMap, its failure) comes as soon
// as its own row ends, not when the batch does. A failed map does not stop the others, and a map can be
// taken out of the queue again, also while its batch is on the way (the backend cancels it if it has not
// started drawing).
//
// Maps requested while a batch runs form the NEXT batch: the backend's call takes its maps when it starts,
// so a map cannot join a call already under way. A single map requested during a batch waits for it.
//
// The queue is plain JS with its dependencies injected, so node --test drives it without the Wails
// bindings. assets.js wires the real calls (createMapRenderQueue). Nothing here depends on the run events
// alone: a batch ends when its call returns, and a map that has no row in the final answer ends with it.
//
// deps:
//   renderBatch(names, dir) -> Promise<{error, run}>  one RenderMaps call for the whole batch
//   cancelMap(name) -> Promise<boolean>               take a map out of the running batch (false: it started)
//   holdRun() -> release()                            the run-state poll, held while a batch runs
//   onRun(cb) -> off                                  run-state snapshots (may never come)
//   settle(final)                                     the call's final snapshot (never throws)
//   errText(e) -> string
//   afterMap(name)                                    after each map ends (success or failure)

export function createRenderQueue(deps) {
  let waiting = []; // names queued for the next batch, in order
  let batch = null; // the names the running call renders (null when no call runs)
  let run = null; // the latest run snapshot of the running call (may stay null)
  let ended = new Set(); // names of the batch that have ended
  let removed = new Set(); // names of the batch the user took out (their cancel is on its way)
  let busy = false; // the loop runs: a batch is rendering or more are queued
  let dir = ''; // the CS2 folder the loop renders from
  let failed = new Map(); // name -> the reason its last render failed
  const listeners = new Set();
  let loop = null; // the promise of the running loop

  // rowOf(name) is the run row of a map, or null. Before any snapshot every batch map counts as queued.
  const rowOf = (name) => (run?.items || []).find((it) => it.kind === 'map' && it.name === name) || null;
  const live = (n) => batch !== null && batch.includes(n) && !ended.has(n) && !removed.has(n);
  const notStarted = (name) => {
    const row = rowOf(name);
    return !row || row.state === 'queued';
  };

  const snapshot = () => {
    const running = [];
    const queued = [];
    for (const n of batch || []) {
      if (!live(n)) continue;
      const row = rowOf(n);
      if (row && row.state === 'running') running.push(n);
      else if (notStarted(n)) queued.push(n);
    }
    return {
      busy,
      running,
      waiting: [...queued, ...waiting],
      failed: Object.fromEntries(failed),
      run,
    };
  };
  const emit = () => {
    const s = snapshot();
    for (const cb of [...listeners]) cb(s);
  };

  // finish ends one map of the batch once: its failure (if any) is kept on its row, and afterMap runs.
  function finish(name, errorText) {
    if (ended.has(name)) return;
    ended.add(name);
    if (errorText && !removed.has(name)) failed.set(name, errorText);
    else failed.delete(name);
    deps.afterMap(name);
  }

  // onSnapshot ends the batch's maps whose rows have ended, as they end.
  function onSnapshot(snap) {
    if (batch === null) return;
    run = snap || null;
    for (const n of batch) {
      if (ended.has(n)) continue;
      const row = rowOf(n);
      if (row && row.state === 'done') finish(n, '');
      else if (row && row.state === 'failed') finish(n, row.error || 'render failed');
    }
    emit();
  }

  async function pump() {
    busy = true;
    emit();
    while (waiting.length) {
      const names = waiting;
      waiting = [];
      batch = names;
      run = null;
      ended = new Set();
      removed = new Set();
      emit();
      const release = deps.holdRun();
      const off = deps.onRun(onSnapshot);
      let error = '';
      let final = null;
      try {
        const out = await deps.renderBatch(names, dir);
        error = (out && out.error) || '';
        final = (out && out.run) || null;
      } catch (e) {
        error = deps.errText(e) || 'render failed';
      } finally {
        // The call has returned, so every map's run has ended: its answer carries the final rows.
        await deps.settle(final);
        off();
        release();
      }
      // The maps the rows did not end (no row, or the call refused): they end with the call.
      const rows = (final && final.items) || [];
      for (const n of names) {
        if (ended.has(n)) continue;
        const row = rows.find((it) => it.kind === 'map' && it.name === n);
        if (row && row.state === 'failed') finish(n, row.error || 'render failed');
        else if (row && row.state === 'done') finish(n, '');
        else finish(n, error);
      }
      batch = null;
      run = null;
      emit();
    }
    busy = false;
    emit();
  }

  return {
    // state() → {busy, running, waiting, failed, run}; the same shape subscribe() delivers.
    state: snapshot,
    get busy() {
      return busy;
    },
    // subscribe(cb) → off. cb gets the state at once and after every change.
    subscribe(cb) {
      listeners.add(cb);
      cb(snapshot());
      return () => listeners.delete(cb);
    },
    // queue(names, cs2Dir) adds the maps behind the ones already waiting (a map already waiting or rendering
    // is not added twice; a failed map is queued again). It starts the loop when it is idle. Resolves when
    // the loop is idle again.
    queue(names, cs2Dir = '') {
      let added = false;
      for (const n of names || []) {
        if (!n || live(n) || waiting.includes(n)) continue;
        failed.delete(n);
        waiting.push(n);
        added = true;
      }
      if (added) emit();
      if (!busy) {
        dir = cs2Dir;
        loop = pump();
      }
      return loop || Promise.resolve();
    },
    // remove(name) takes a map out of the queue: a waiting map at once; a map of the running batch that has
    // not started drawing is cancelled in the backend. A map that has started cannot be taken out (false).
    remove(name) {
      const i = waiting.indexOf(name);
      if (i >= 0) {
        waiting.splice(i, 1);
        emit();
        return true;
      }
      if (!live(name) || !notStarted(name)) return false;
      removed.add(name);
      emit();
      Promise.resolve()
        .then(() => deps.cancelMap(name))
        .then((taken) => {
          if (taken) return;
          // The backend had started it: it draws, so it is no longer removed.
          removed.delete(name);
          emit();
        })
        .catch(() => {
          removed.delete(name);
          emit();
        });
      return true;
    },
    // idle() resolves when the loop is not running.
    idle() {
      return loop || Promise.resolve();
    },
  };
}
