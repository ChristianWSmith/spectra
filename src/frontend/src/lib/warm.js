import { flushSync, getContext, setContext } from 'svelte';

// Pre-warming: every warmable view stays mounted (hidden) so its reads have run
// before the user navigates there. App.svelte owns the reactive state (how many
// panes have mounted, the placement counter); this module holds the plain parts
// so node and the jsdom drivers can import it raw.
//
// Excluded on purpose: Replay (the heaviest view; it plays audio and would make
// the app chug). Library is warmed as well, scan included (owner ruling).
//
// "Use as my view" changes a surface's placement. The builder calls
// notifyPlacementsChanged, and App remounts the match and profile panes: their
// SurfaceView re-reads the placement, so the new component is warm before the
// user gets there.
// The warm walk is paced by what the machine and the views cost, not by a fixed
// millisecond step (users write arbitrary components, so no view's mount cost is
// known in advance). The gap after a mount is nextWarmDelay(): a floor of
// WARM_FLOOR_FRAMES display frames, or the share-based multiple of the mount that
// just ran, whichever is longer. Pure functions below; createWarmPacer holds the
// two live inputs (the sampled frame, the last mount cost).
//
// WARM_FLOOR_FRAMES = 2: one frame is the shortest gap a mount can be scheduled
// against (the rAF tick after it), so a gap of one frame would still start the
// next mount before the browser has painted the last. Two frames is the least
// that lets a frame paint between two mounts. The number is a count of frames,
// so the floor scales with the display: twice as long at 120 Hz, the same
// fraction of the walk. It is not tuned to one machine.
export const WARM_FLOOR_FRAMES = 2;
// WARM_SHARE = 0.5: the walk may hold half the main thread. The gap after a mount
// is rho * mountMs with rho = (1 - share) / share, so 0.5 gives rho = 1 (the gap
// equals the mount). Lower shares walk slower and leave more time for input.
export const WARM_SHARE = 0.5;
// The frame sample: the median rAF gap over this many frames, taken before the
// walk starts (the median rejects the first frame's setup and a stray hitch).
export const WARM_FRAME_SAMPLES = 5;

export function warmRho(share = WARM_SHARE) {
  if (!(share > 0 && share <= 1)) throw new RangeError(`warm share must be in (0, 1], got ${share}`);
  return (1 - share) / share;
}

const finiteOr = (v, fallback) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : fallback);

// nextWarmDelay — delay(k+1) = max(F_min, rho * m_k). frameMs null (no frame
// source yet, or no rAF at all) leaves the floor at zero: the walk then paces by
// the mount alone. mountMs 0 gives exactly the floor.
export function nextWarmDelay({
  frameMs = null,
  mountMs = 0,
  floorFrames = WARM_FLOOR_FRAMES,
  share = WARM_SHARE,
} = {}) {
  const floor = frameMs === null ? 0 : finiteOr(frameMs, 0) * floorFrames;
  return Math.max(floor, warmRho(share) * finiteOr(mountMs, 0));
}

// createWarmPacer — the walk's state: the sampled frame and the last mount's
// measured cost. The walk records each mount (recordMount) and asks for the gap
// before the next one (nextDelay).
export function createWarmPacer({ floorFrames = WARM_FLOOR_FRAMES, share = WARM_SHARE } = {}) {
  let frameMs = null;
  let mountMs = 0;
  return {
    get frameMs() {
      return frameMs;
    },
    get mountMs() {
      return mountMs;
    },
    setFrameMs(ms) {
      frameMs = typeof ms === 'number' && Number.isFinite(ms) && ms > 0 ? ms : null;
    },
    recordMount(ms) {
      mountMs = finiteOr(ms, 0);
    },
    nextDelay() {
      return nextWarmDelay({ frameMs, mountMs, floorFrames, share });
    },
  };
}

// medianFrameMs — the median of the sampled rAF gaps (null with none).
export function medianFrameMs(gaps) {
  const g = gaps.filter((x) => typeof x === 'number' && Number.isFinite(x) && x > 0).sort((a, b) => a - b);
  if (g.length === 0) return null;
  const mid = g.length >> 1;
  return g.length % 2 ? g[mid] : (g[mid - 1] + g[mid]) / 2;
}

// The frame every walk paces against: sampled once, shared, and null until the
// sample lands (and forever where there is no rAF). A walk that starts before the
// sample paces by its mount alone, and the next gap uses the frame.
let sharedFrameMs = null;
let sharedFrame = null;
export function ensureWarmFrame() {
  if (!sharedFrame) {
    sharedFrame = sampleFrameMs().then((ms) => {
      sharedFrameMs = ms;
      return ms;
    });
  }
  return sharedFrame;
}
export function warmFrameMs() {
  return sharedFrameMs;
}
// warmGap(mountMs) — the adaptive gap for a walk that paces itself (the row walks):
// the shared frame and the mount it just measured.
export function warmGap(mountMs) {
  return nextWarmDelay({ frameMs: sharedFrameMs, mountMs });
}

// sampleFrameMs — the walk's frame, measured before it starts: the median gap
// between WARM_FRAME_SAMPLES rAF ticks. Resolves null where there is no rAF
// (node, a headless harness): the pacer then has no floor. A hidden window pauses
// rAF, so the sample waits there; the walk starts once the window paints again.
export function sampleFrameMs({
  samples = WARM_FRAME_SAMPLES,
  raf = (fn) => (typeof requestAnimationFrame === 'function' ? requestAnimationFrame(fn) : null),
  now = () => performance.now(),
} = {}) {
  return new Promise((resolve) => {
    const gaps = [];
    let last = null;
    const tick = () => {
      const t = now();
      if (last !== null) gaps.push(t - last);
      last = t;
      if (gaps.length >= samples) resolve(medianFrameMs(gaps));
      else raf(tick);
    };
    // raf returns null where there is no frame source: nothing to sample.
    if (raf(tick) === null) resolve(null);
  });
}

// runWhenInputIdle — run fn now, or once the pending input is handled: the walk
// defers its next mount while a click or key waits, so the input gets the thread.
// idle() schedules a retry (requestIdleCallback where the webview has it, else a
// macrotask); pending() says whether input is waiting.
export function runWhenInputIdle(fn, { pending = inputPending, idle = scheduleIdle } = {}) {
  if (!pending()) return fn();
  return idle(() => runWhenInputIdle(fn, { pending, idle }));
}

export function scheduleIdle(fn) {
  const ric = globalThis.requestIdleCallback;
  if (typeof ric === 'function') ric(fn, { timeout: 50 });
  else setTimeout(fn, 0);
}

// inputPending — a click or key waiting to be handled. Chrome's Scheduler API
// answers it exactly; elsewhere (WebKitGTK) a flag from the window's pointer and
// key listeners stands in: set when input arrives, cleared on the macrotask after
// it, by which time the browser has dispatched the event.
let listenedInput = false;
let inputFlag = false;
export function trackInput(target = globalThis) {
  if (listenedInput || !target || typeof target.addEventListener !== 'function') return;
  listenedInput = true;
  const mark = () => {
    inputFlag = true;
    setTimeout(() => (inputFlag = false), 0);
  };
  target.addEventListener('pointerdown', mark, true);
  target.addEventListener('keydown', mark, true);
}
export function inputPending() {
  const sched = globalThis.navigator?.scheduling;
  if (sched && typeof sched.isInputPending === 'function') return sched.isInputPending();
  return inputFlag;
}

// staggerWarm: THE staggered warm walk (the tab, sub-tab and row pre-mounts all
// run on it). items is the queue: an array, or a pushable queue (createWarmQueue)
// with next(). apply runs one item per step on a setTimeout chain; the gap before
// each next item is the adaptive gap (nextWarmDelay over this walk's last measured
// cost and the shared frame), so a heavy tab or row lengthens its own gap and a
// light one does not wait for a fixed step. An item ends the queue only when it is
// undefined (a falsy item is a real item). apply may return a promise: the next gap
// then starts once it settles (one read at a time), and the cost measured is the
// flush after that. flush (flushSync by default) runs inside the timed section, so
// the cost measured is the apply's render, not only its state write. The walk pauses
// while input is pending (runWhenInputIdle). isCurrent is the caller's currency
// guard: false stops the walk where it stands. onEnd runs when the queue is empty at
// a step (not on cancel). The return value is cancel(), which the effect's cleanup
// calls: it clears the pending timer and stops the walk for good.
export function staggerWarm(items, { apply, isCurrent = () => true, flush = flushSync, onEnd = () => {} } = {}) {
  ensureWarmFrame();
  const source = Array.isArray(items) ? arrayCursor(items) : items;
  let mountMs = 0;
  let timer = 0;
  let stopped = false;
  const gap = () => nextWarmDelay({ frameMs: warmFrameMs(), mountMs });
  const schedule = () => {
    if (!stopped) timer = setTimeout(() => runWhenInputIdle(step), gap());
  };
  const finish = (t0) => {
    flush();
    mountMs = performance.now() - t0;
    schedule();
  };
  const step = () => {
    timer = 0;
    if (stopped) return;
    if (!isCurrent()) {
      stopped = true;
      return;
    }
    const item = source.next();
    if (item === undefined) {
      stopped = true;
      onEnd();
      return;
    }
    const t0 = performance.now();
    const ran = apply(item);
    if (ran && typeof ran.then === 'function') {
      const settled = () => {
        if (!stopped) finish(performance.now());
      };
      ran.then(settled, settled);
    } else {
      finish(t0);
    }
  };
  schedule();
  return () => {
    stopped = true;
    clearTimeout(timer);
  };
}

function arrayCursor(items) {
  let i = 0;
  return { next: () => items[i++] };
}

// createWarmQueue — the pushable queue one walk drains. The tab groups' walk and the
// expandable-row tables push into the same queue (a row table reaches the queue of
// its enclosing TabGroup through enclosingWarmQueue), so the rows wait behind the
// tabs and nothing warms twice. push(step) appends a step (a function run one per
// paced gap; it may return a promise, see staggerWarm) and starts the walk when none
// is running; the walk ends when the queue empties, and a later push starts it again.
// drop() empties the queue and stops the walk in flight (a walkKey change, an unmount).
export function createWarmQueue({ flush = flushSync } = {}) {
  let steps = [];
  let head = 0;
  let stop = null;
  const cursor = {
    next() {
      if (head >= steps.length) return undefined;
      return steps[head++];
    },
  };
  const kick = () => {
    if (stop) return;
    stop = staggerWarm(cursor, {
      apply: (step) => step(),
      flush,
      onEnd: () => {
        stop = null;
        steps = [];
        head = 0;
      },
    });
  };
  return {
    get pending() {
      return steps.length - head;
    },
    push(step) {
      steps.push(step);
      kick();
    },
    drop() {
      steps = [];
      head = 0;
      const cancel = stop;
      stop = null;
      if (cancel) cancel();
    },
  };
}

// The context key a TabGroup sets: the queue its walk drains.
const WARM_QUEUE = Symbol('spectra.warmQueue');
export function provideWarmQueue(queue) {
  setContext(WARM_QUEUE, queue);
}
// enclosingWarmQueue — the nearest enclosing TabGroup's queue, or undefined (a placed
// component with no TabGroup above it). Call it during component init.
export function enclosingWarmQueue() {
  return getContext(WARM_QUEUE);
}

// flushRender(fn?) — the render a built-in times as its mount cost. With fn, runs
// fn and flushes the updates it wrote; with no fn, flushes whatever is pending.
// Built-ins reach it through spectra/helpers (they may not import 'svelte').
export function flushRender(fn) {
  return fn === undefined ? flushSync() : flushSync(fn);
}

// The order panes are mounted in (after the current route's pane).
export const WARM_VIEWS = [
  'library',
  'profiles',
  'maps',
  'utilitylibrary',
  'settings',
  'sql',
  'builder',
  'reportbuilder',
  'componentbuilder',
  'zones',
];

// warmWalkPlan — the structure a complete walk over WARM_VIEWS must show: one
// step per view, in this order. The warm-walk probe checks its record against it
// (summary.warmWalk.structural); the walk itself does not read it.
export function warmWalkPlan(views = WARM_VIEWS) {
  return { count: views.length, order: views.slice() };
}

// Placement listeners: App subscribes, the builder notifies after a change.
const placementListeners = new Set();
export function onPlacementsChanged(fn) {
  placementListeners.add(fn);
  return () => placementListeners.delete(fn);
}
export function notifyPlacementsChanged() {
  for (const fn of placementListeners) fn();
}
