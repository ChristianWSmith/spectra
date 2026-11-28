// Profile scope controls (DESIGN.md 5.2) as URL state (IMPLEMENTATION C4).
//
// The controls live in the hash query of #/player/:steamid, so a Profile can
// be reloaded or shared inside the product. This module is the only place that
// knows the query keys, their defaults and what counts as valid. Defaults are
// never written to the URL: a clean profile URL has no query at all.
//
// Keys:
//   mode      game mode, default "5v5"
//   window    "30m" (last 30 matches), "90d" (last 90 days), "all" (all time),
//             or "custom:<from>,<to>" with ISO dates (YYYY-MM-DD)
//   map       "all" (default) or a map name such as "de_mirage"
//   side      "both" (default), "t" or "ct"
//   baseline  "own" (default), "own-map" (own history on the same map),
//             "none", or "previous" (the window before; not valid for "all")

export const PROFILE_SCOPE_DEFAULTS = Object.freeze({
  mode: '5v5',
  window: '30m',
  map: 'all',
  side: 'both',
  baseline: 'own',
});

const SIDES = ['both', 't', 'ct'];
const BASELINES = ['own', 'own-map', 'none', 'previous'];
const MODE_RE = /^[a-z0-9_-]{1,32}$/;
const MAP_RE = /^[a-z0-9_]{1,64}$/;
const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

function validWindow(w) {
  if (w === '30m' || w === '90d' || w === 'all') return true;
  const m = /^custom:(\d{4}-\d{2}-\d{2}),(\d{4}-\d{2}-\d{2})$/.exec(w);
  return !!m && DATE_RE.test(m[1]) && DATE_RE.test(m[2]) && m[1] <= m[2];
}

/**
 * parseProfileScope reads the scope from a route query. Any missing or
 * invalid value falls back to its default, so a hand-edited URL never
 * produces an unusable scope.
 */
export function parseProfileScope(query) {
  const q = query || {};
  const scope = { ...PROFILE_SCOPE_DEFAULTS };
  if (typeof q.mode === 'string' && MODE_RE.test(q.mode)) scope.mode = q.mode;
  if (typeof q.window === 'string' && validWindow(q.window)) scope.window = q.window;
  if (typeof q.map === 'string' && (q.map === 'all' || MAP_RE.test(q.map))) scope.map = q.map;
  if (SIDES.includes(q.side)) scope.side = q.side;
  if (BASELINES.includes(q.baseline)) scope.baseline = q.baseline;
  // "previous" has no meaning for all time; it falls back to the default.
  if (scope.window === 'all' && scope.baseline === 'previous') scope.baseline = PROFILE_SCOPE_DEFAULTS.baseline;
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
