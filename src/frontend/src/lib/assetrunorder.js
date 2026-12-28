// assetrunorder — the order the CS2 read's run state is shown in (services.js
// onAssetRun). Go numbers every snapshot with its run (run id, rising with each
// run) and its change (seq, rising with each change). Wails starts a goroutine
// per event, so a snapshot can arrive after a newer one: this keeps only the
// newest by (run, seq). Plain JS with no imports, so node --test drives it.

// isOlder(a, b): snapshot a is strictly older than b.
export function isOlder(a, b) {
  if (a.run !== b.run) return a.run < b.run;
  return a.seq < b.seq;
}

// createRunOrder() returns the gate for one page's run state:
//   accept(snap) — the snapshot to show, or null when it is older than the
//     newest one seen, or an active snapshot of a run already closed.
//   closeNewest() — the run is known to have ended (the call that ran it
//     returned, and the getter reads no run): the newest active snapshot
//     becomes a closed one, its queued rows skipped. Returns that snapshot, or
//     null when no active run was seen.
//   newest() — the newest snapshot accepted, or null.
export function createRunOrder() {
  let last = null;
  return {
    accept(snap) {
      if (!snap) return null;
      if (last) {
        if (isOlder(snap, last)) return null;
        // A closed run (closeNewest) takes no more active snapshot of its own.
        if (snap.run === last.run && !last.active && snap.active) return null;
      }
      last = snap;
      return snap;
    },
    closeNewest() {
      if (!last || !last.active) return null;
      const items = (last.items || []).map((it) => (it.state === 'queued' ? { ...it, state: 'skipped' } : it));
      last = { ...last, active: false, items };
      return last;
    },
    newest() {
      return last;
    },
  };
}

// createRunPoller({ read, onAnswer, schedule, cancel, interval }) — the page asks Go for the run state
// itself while a run is active. Wails queues events at idle priority on Linux, and a busy window starves
// them, so the events alone can miss a whole run; the poll is the backup, the events stay the fast path.
// One request is in flight at a time: the next one is scheduled after the answer. A failed read is
// skipped and retried on the next tick. start() and stop() are idempotent; stop() cancels the pending tick.
export function createRunPoller({
  read,
  onAnswer,
  schedule = (fn, ms) => setTimeout(fn, ms),
  cancel = (id) => clearTimeout(id),
  interval = 500,
}) {
  let active = false;
  let inFlight = false;
  let timer = null;
  const tick = async () => {
    timer = null;
    if (!active) return;
    inFlight = true;
    let value;
    let ok = true;
    try {
      value = await read();
    } catch {
      ok = false;
    }
    inFlight = false;
    if (ok && active) onAnswer(value);
    if (active) timer = schedule(tick, interval);
  };
  return {
    start() {
      if (active) return;
      active = true;
      if (!inFlight && timer === null) tick();
    },
    stop() {
      active = false;
      if (timer !== null) {
        cancel(timer);
        timer = null;
      }
    },
    isActive() {
      return active;
    },
  };
}

// runOpensCS2Screen says whether a run's snapshot opens the CS2 data screen (MapPackPrompt): a read or a
// render does, whichever surface started it. An export or an import (kind from Go, assetRunSnapshot.kind)
// does not: the Settings card keeps it, and the screen only shows it locked when it is already open.
export function runOpensCS2Screen(snap) {
  return snap?.kind === 'read' || snap?.kind === 'render';
}
