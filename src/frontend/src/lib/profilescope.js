// Profile scope controls (DESIGN.md 5.2) as URL state (IMPLEMENTATION C4).
//
// The controls live in the hash query of #/player/:steamid, so a Profile can
// be reloaded or shared inside the product. This module is the only place that
// knows the query keys, their defaults and what counts as valid. Defaults are
// never written to the URL: a clean profile URL has no query at all.
//
// The vocabulary is the one Go reads (internal/metrics/scope.go, owner ruling
// 2026-11-28): 'all' is always "no filter".
//   window    a positive integer N (the N most recent matches, default "30"),
//             or "all" (no window). Durations are not valid.
//   map       "all" (default) or a map name such as "de_mirage"
//   side      "all" (default), "t" or "ct"
//   baseline  the comparison set. Not a URL key: no control writes it (CR3-102
//             removed the Compare-with control), so it is always "all_other"
//             (every match outside the window). The other values stay in the
//             Go vocabulary for the panels that still read the scope.

export const PROFILE_SCOPE_DEFAULTS = Object.freeze({
  window: '30',
  map: 'all',
  side: 'all',
  baseline: 'all_other',
});

// WINDOW_MAX matches MaxWindow in internal/metrics/scope.go.
export const WINDOW_MAX = 2147483647;

const SIDES = ['all', 't', 'ct'];
// MAP_RE: a map id (the route segment and the scope's map): lowercase letters, digits, underscore.
export const MAP_RE = /^[a-z0-9_]{1,64}$/;
const WINDOW_RE = /^[1-9][0-9]*$/;

/**
 * parseWindow checks a window value against the grammar: "all", or a positive
 * integer with no sign and no leading zero, at most WINDOW_MAX. It returns the
 * value, or null when the value is not in the grammar.
 */
export function parseWindow(w) {
  if (w === 'all') return w;
  if (typeof w !== 'string' || !WINDOW_RE.test(w)) return null;
  const n = Number(w);
  return Number.isSafeInteger(n) && n >= 1 && n <= WINDOW_MAX ? w : null;
}

/**
 * parseProfileScope reads the scope from a route query. Any missing or
 * invalid value falls back to its default, so a hand-edited URL never
 * produces an unusable scope.
 */
export function parseProfileScope(query) {
  const q = query || {};
  const scope = { ...PROFILE_SCOPE_DEFAULTS };
  const w = parseWindow(q.window);
  if (w !== null) scope.window = w;
  if (typeof q.map === 'string' && (q.map === 'all' || MAP_RE.test(q.map))) scope.map = q.map;
  if (SIDES.includes(q.side)) scope.side = q.side;
  // baseline is not read from the query (CR3-102): it stays the default.
  return scope;
}

/**
 * profileScopeQuery writes a scope back to query form, omitting every value
 * that equals its default. An all-default scope yields an empty object.
 */
export function profileScopeQuery(scope) {
  const out = {};
  for (const key of Object.keys(PROFILE_SCOPE_DEFAULTS)) {
    const v = scope?.[key];
    if (v !== undefined && v !== PROFILE_SCOPE_DEFAULTS[key]) out[key] = v;
  }
  return out;
}

/** profileScopeChips lists the active (non-default) controls, for the removable chips in 5.2. */
export function profileScopeChips(scope) {
  return Object.keys(profileScopeQuery(scope)).map((key) => ({ key, value: scope[key] }));
}
