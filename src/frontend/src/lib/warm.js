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
export const WARM_STEP_MS = 150;

// Pre-mount steps (the match and profile tab sets, their sub-tab panels, and an
// expandable-row table's detail rows). One constant per level, so each surface
// reads the same values: the step between two pre-mounted tabs keeps today's
// timing; a sub-tab panel is heavier and more numerous, so its step is longer,
// and its panel does not compete with its tab's own loads; a row's detail is one
// table's own read, so it takes the tab step.
// Builtins take these through the curated surface (builtinhelpers.js).
export const PREMOUNT_TAB_STEP_MS = 150;
export const PREMOUNT_SUBTAB_STEP_MS = 250;
export const PREMOUNT_ROW_STEP_MS = 150;

// staggerWarm: THE staggered warm walk (the tab, sub-tab and row pre-mounts all
// run on it). items is the queue, built ONCE by the call site (untracked there, so
// a write the walk makes never rebuilds it); apply runs one item per step on a
// setTimeout chain, each item after ITS OWN delay counted from the previous item's
// application (the first from the walk's start). delayOf picks that delay per item
// (stepMs when every item takes the same one). isCurrent is the caller's currency
// guard: false stops the walk where it stands. The return value is cancel(), which
// the effect's cleanup calls: it clears the pending timer and stops the walk for
// good.
export function staggerWarm(items, { stepMs = 0, delayOf = null, apply, isCurrent = () => true } = {}) {
  const delay = delayOf || (() => stepMs);
  let i = 0;
  let timer = 0;
  let stopped = false;
  const step = () => {
    if (stopped || !isCurrent()) return;
    const item = items[i++];
    if (item === undefined) return;
    apply(item);
    if (items[i]) timer = setTimeout(step, delay(items[i]));
  };
  if (items[0]) timer = setTimeout(step, delay(items[0]));
  return () => {
    stopped = true;
    clearTimeout(timer);
  };
}

// The order panes are mounted in (after the current route's pane).
export const WARM_VIEWS = [
  'library',
  'profiles',
  'maps',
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
