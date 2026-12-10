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

// Pre-mount steps (the match and profile tab sets, and their sub-tab panels). One
// constant per level, so each surface reads the same values: the step between two
// pre-mounted tabs keeps today's timing; a sub-tab panel is heavier and more numerous,
// so its step is longer, and its panel does not compete with its tab's own loads.
// Builtins take these through the curated surface (builtinhelpers.js).
export const PREMOUNT_TAB_STEP_MS = 150;
export const PREMOUNT_SUBTAB_STEP_MS = 250;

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
  'reports',
];

// Placement listeners: App subscribes, the builder notifies after a change.
const placementListeners = new Set();
export function onPlacementsChanged(fn) {
  placementListeners.add(fn);
  return () => placementListeners.delete(fn);
}
export function notifyPlacementsChanged() {
  for (const fn of placementListeners) fn();
}
