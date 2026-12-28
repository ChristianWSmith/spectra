// renderqueue.js — the high-res render queue of the CS2 data dialog. The user
// presses Render on one or more maps; they run one after the other, one
// RenderMaps call per map. A failed map does not stop the others, and a
// waiting map can be taken out of the queue again.
//
// The queue is plain JS with its dependencies injected, so node --test drives
// it without the Wails bindings. assets.js wires the real calls
// (createMapRenderQueue). The run state of each call comes from the call's own
// final answer (settle) and, while it goes, from the run events and poll when
// they arrive. Events can be missing (Linux), so nothing here depends on them
// alone: a map ends when its call returns, whatever the events did.
//
// deps:
//   render(name, dir) -> Promise<{error, run}>   one RenderMaps call for one map
//   holdRun() -> release()                       the run-state poll, held while a call runs
//   onRun(cb) -> off                             run-state snapshots (may never come)
//   settle(final)                                the call's final snapshot (never throws)
//   errText(e) -> string
//   afterMap(name)                               after each map ends (success or failure)

export function createRenderQueue(deps) {
  let waiting = []; // names queued, in order
  let current = null; // the map the running call renders
  let run = null; // the run snapshot of the running call (may stay null)
  let busy = false; // the loop runs: a map is rendering or more are queued
  let dir = ''; // the CS2 folder the loop renders from
  let failed = new Map(); // name -> the reason its last render failed
  const listeners = new Set();
  let loop = null; // the promise of the running loop

  const snapshot = () => ({
    busy,
    current,
    waiting: [...waiting],
    failed: Object.fromEntries(failed),
    run,
  });
  const emit = () => {
    const s = snapshot();
    for (const cb of [...listeners]) cb(s);
  };

  async function pump() {
    busy = true;
    emit();
    while (waiting.length) {
      current = waiting.shift();
      run = null;
      emit();
      const name = current;
      let error = '';
      let final = null;
      const release = deps.holdRun();
      const off = deps.onRun((snap) => {
        if (current !== name) return;
        run = snap || null;
        emit();
      });
      try {
        const out = await deps.render(name, dir);
        error = (out && out.error) || '';
        final = (out && out.run) || null;
      } catch (e) {
        error = deps.errText(e) || 'render failed';
      } finally {
        // The call has returned, so the map's run has ended: its answer carries the
        // final rows. Then the subscriptions go, and nothing stays locked.
        await deps.settle(final);
        off();
        release();
      }
      if (error) failed.set(name, error);
      else failed.delete(name);
      current = null;
      run = null;
      emit();
      deps.afterMap(name);
    }
    busy = false;
    emit();
  }

  return {
    // state() → {busy, current, waiting, failed, run}; the same shape subscribe() delivers.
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
    // queue(names, cs2Dir) adds the maps behind the ones already waiting (a map already
    // queued or rendering is not added twice; a failed map is queued again). It starts
    // the loop when it is idle. Resolves when the loop is idle again.
    queue(names, cs2Dir = '') {
      let added = false;
      for (const n of names || []) {
        if (!n || n === current || waiting.includes(n)) continue;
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
    // remove(name) takes a waiting map out of the queue. The running map cannot be taken out.
    remove(name) {
      const i = waiting.indexOf(name);
      if (i < 0) return false;
      waiting.splice(i, 1);
      emit();
      return true;
    },
    // idle() resolves when the loop is not running.
    idle() {
      return loop || Promise.resolve();
    },
  };
}
