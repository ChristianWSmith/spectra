// THE read API a mounted component receives
// — the whole surface between a component and the app, typed here in one
// module. ComponentFrame.svelte builds one per mounted component and
// passes it as the reserved `spectra` prop beside the component's own
// props; builtin and user components receive the same object.
// DATA-BOUNDARY-EXCEPTION-7 — A component may read RECORDS live through query(); a view never runs SQL for a STATISTIC; declared in PRODUCT.md carve-out 2 (component record reads).
//
//   metric(name, binds)  stored values with their state word
//   query(sql, binds)    a live read-only SQL read (no freshness)
//   getMatch, getRounds, ...  the owned stored-data reads (match, profile,
//                        catalogue, report): one owner check each, the same
//                        names built-ins and user components use (see below)
//   stateful.getMatch(...)  the same whole-record reads, plus metric and query, as a StateSlot
//                        (pending|value|nodata|failed|notapplicable, readstate.js); the raw reads above are unchanged
//   state(name, initial)  the component-scoped persistence cell ({ get, set }),
//                        namespaced by the frame's component + context
//   navigate(route)      the route hash every view navigates with
//   guard(fn)            the event and async wrapper (see below)
//   isHuman / listedPlayers   the frontend bot filter (lib/players.js)
//
// The mounting surface's read-only context (04 §3, ruling 34) is NOT a
// member of this API: ComponentFrame passes it to the component as the
// separate frozen `context` prop beside `spectra`, and the binds default
// from it.
//
// Error routing (04 §4's known gap): <svelte:boundary> does not see errors
// thrown from event handlers or from async work the component started.
// Every failure of metric()/query() is reported into the component's
// frame AND rejects (so code after a failed read does not run on bad
// data); guard(fn) reports whatever fn throws or rejects with and
// swallows it. A failure is reported at most once even when it passes
// through several of these layers.

import { buildHash } from '../router.js';
import { isHuman, listedPlayers } from '../players.js';
import { metricStateWord } from '../metricstate.js';
import * as S from '../strings/index.js';
import { LIVE_OWNER, OwnerGoneError, isOwnerGone } from './owner.js';
import { stateOf, wordOfMetricRead, noRows, notApplicableFor, hasNoRecord } from './readstate.js';
import { sameKind } from '../viewstate.svelte.js';

/**
 * @typedef {'processing'|'failed'|'fresh'|'no-data'|'behind'|'not-applicable'} MetricState
 *
 * The reserved binds of 03-QUERIES §5: `match_id` (match grain),
 * `steam_id` (one player; career grain without `match_id`), `round` with
 * `match_id` (round grain).
 * @typedef {{match_id?: number, steam_id?: string, round?: number}} MetricBinds
 *
 * @typedef {{subject: string, dim: string, value: number, n: number, valueKey: string}} MetricRow
 *
 * One metric read. `state` is the slot's word (lib/metricstate.js
 * precedence). With `steam_id` bound, `value`/`n`/`valueKey` are that
 * player's (null when the state is not 'fresh'); otherwise `rows` carries
 * every fresh row of the bound unit. `rows` is empty unless 'fresh'.
 * @typedef {{name: string, doc: string, state: MetricState, error: string,
 *   value: number|null, n: number|null, valueKey: string, rows: MetricRow[]}} MetricRead
 *
 * @typedef {{columns: string[], rows: any[][]}} QueryRead
 *
 * The state-carrying read (spectra.stateful.getMatch, metric, query, ...): the slot of one read, the
 * shape of readstate.js (the progressive vocabulary plus notapplicable). The EDGE ADAPTER choice: the
 * same drainer-backed reads are answered here, in this namespace, rather than under a second namespace;
 * the raw reads keep their return values.
 *   state  'pending' | 'value' | 'nodata' (null, undefined, an empty list; a query with no rows) |
 *          'failed' (error is the message, cause the rejection) | 'not-applicable' (readstate.js notApplicableFor)
 *   metric  a MetricRead mapped by wordOfMetricRead: fresh -> value; no-data -> nodata;
 *          processing -> pending (done does not settle); behind -> pending (the grey dot, no chip); failed -> failed
 *   value  the resolved value (null while pending or failed; for nodata, the resolved null or empty list as it came)
 *   error  the failure message ('' unless 'failed')
 *   name   the read's name ('metric' and 'query' for those two)
 *   done   a promise of this same slot, resolved once it settles to a state other than pending. It never
 *          settles when the owner has gone: an owner-gone refusal leaves the slot pending (quiet).
 * The slot is updated in place. The raw read it wraps is unchanged: its return value is the service's.
 * @typedef {{name: string, state: 'pending'|'value'|'nodata'|'failed'|'not-applicable', value: any, error: string, cause: any, done: Promise<StateSlot>}} StateSlot
 * @typedef {{[name: string]: (...args: any[]) => StateSlot}} StatefulReads
 *
 * The services a read API draws on (componentruntime/reads.js wires the
 * real ones; tests pass their own).
 * @typedef {{
 *   listMetrics: () => Promise<any[]>,
 *   listPlayers: (query: string) => Promise<any[]>,
 *   listMapNames: () => Promise<any[]>,
 *   listReportTemplates: () => Promise<any[]>,
 *   getMatch: (matchId: number) => Promise<any>,
 *   getMatches: (matchIds: number[]) => Promise<any[]>,
 *   getScoreboard: (matchId: number, sortKey: string, desc: boolean) => Promise<any[]>,
 *   getRounds: (matchId: number) => Promise<any[]>,
 *   getClutches: (matchId: number) => Promise<any[]>,
 *   getKillTags: (matchId: number, kind: string) => Promise<[any[], boolean]>,
 *   getHeatmap: (matchId: number, kind: string, filter: object) => Promise<any>,
 *   getHeatmapKD: (matchId: number, filter: object) => Promise<any>,
 *   getUserHeatmap: (scope: object, def: object, filter: object) => Promise<any>,
 *   getUserZoneValues: (scope: object, def: object, filter?: object) => Promise<any>,
 *   getPlayerRefs: (matchId: number) => Promise<any[]>,
 *   getProfile: (steamId: string) => Promise<any>,
 *   getProfileClutches: (steamId: string) => Promise<any[]>,
 *   getCareerTrend: (steamId: string, metric: string, scope?: object) => Promise<any[]>,
 *   getCareerHeatmap: (steamId: string, window: string, map: string, side: string, kind: string, filter: object) => Promise<any>,
 *   getMapHeatmap: (mapName: string, side: string, kind: string, filter: object) => Promise<any>,
 *   getZoneValues: (matchId: number, kind: string, filter: object) => Promise<any>,
 *   getCareerZoneValues: (steamId: string, map: string, kind: string, filter: object) => Promise<any>,
 *   getMapZoneValues: (mapName: string, kind: string, filter: object) => Promise<any>,
 *   renderReport: (templateId: string, matchId: number, steamId: string, mapName: string) => Promise<any>,
 *   getMetricValuesForMatch: (matchId: number, ids: number[], owner?: object) => Promise<any[]>,
 *   getMetricValuesForPlayer: (steamId: string, ids: number[], owner?: object) => Promise<any[]>,
 *   getMetricValuesForMap: (mapName: string, ids: number[], owner?: object) => Promise<any[]>,
 *   getMetricStates: (scope: 'match'|'player', id: number|string, owner?: object) => Promise<any[]>,
 *   getMetricValuesForRound: (matchId: number, round: number, ids: number[], owner?: object) => Promise<any[]>,
 *   getMetricSeries: (steamId: string, ids: number[]) => Promise<any[]>,
 *   componentQuery: (sql: string, owner?: object) => Promise<{columns?: string[], rows?: any[][], err?: string}>,
 *   onMetricDone: (callback: () => void) => () => void,
 * }} ReadServices
 *
 * @typedef {{
 *   metric: (name: string, binds?: MetricBinds) => Promise<MetricRead>,
 *   metricsByMatch: (steamId: string, names: string[], matchIds: number[]) => Promise<object>,
 *   query: (sql: string, binds?: MetricBinds) => Promise<QueryRead>,
 *   state: (name: string, initial?: any) => {get: () => any, set: (value: any) => void},
 *   navigate: (route: string | {path: string, query?: object}) => void,
 *   onMetricDone: (callback: () => void) => () => void,
 *   guard: <F extends (...args: any[]) => any>(fn: F) => F,
 *   isHuman: typeof isHuman,
 *   listedPlayers: typeof listedPlayers,
 *   freeDemoCopy: (matchId: number) => Promise<any>,
 *   cancelUserKindRuns: () => Promise<number>,
 *   saveText: (filename: string, mime: string, text: string) => Promise<string>,
 *   saveCanvasPNG: (canvas: HTMLCanvasElement, filename: string) => Promise<string>,
 *   getMatch: (matchId: number) => Promise<any>,
 *   getMatches: (matchIds: number[]) => Promise<any[]>,
 *   getScoreboard: (matchId: number, sortKey: string, desc: boolean) => Promise<any[]>,
 *   getRounds: (matchId: number) => Promise<any[]>,
 *   getClutches: (matchId: number) => Promise<any[]>,
 *   getKillTags: (matchId: number, kind: string) => Promise<[any[], boolean]>,
 *   getHeatmap: (matchId: number, kind: string, filter: object) => Promise<any>,
 *   getHeatmapKD: (matchId: number, filter: object) => Promise<any>,
 *   getUserHeatmap: (scope: object, def: object, filter: object) => Promise<any>,
 *   getUserZoneValues: (scope: object, def: object, filter?: object) => Promise<any>,
 *   getPlayerRefs: (matchId: number) => Promise<any[]>,
 *   getMetricValuesForMatch: (matchId: number, ids: number[]) => Promise<any[]>,
 *   getMetricComputeState: (scope: 'match'|'player', id: number|string) => Promise<any[]>,
 *   getProfile: (steamId: string) => Promise<any>,
 *   getProfileClutches: (steamId: string) => Promise<any[]>,
 *   getCareerTrend: (steamId: string, metric: string, scope?: object) => Promise<any[]>,
 *   getCareerHeatmap: (steamId: string, window: string, map: string, side: string, kind: string, filter: object) => Promise<any>,
 *   getMapHeatmap: (mapName: string, side: string, kind: string, filter: object) => Promise<any>,
 *   getZoneValues: (matchId: number, kind: string, filter: object) => Promise<any>,
 *   getCareerZoneValues: (steamId: string, map: string, kind: string, filter: object) => Promise<any>,
 *   getMapZoneValues: (mapName: string, kind: string, filter: object) => Promise<any>,
 *   listMetrics: () => Promise<any[]>,
 *   listPlayers: (query: string) => Promise<any[]>,
 *   listMapNames: () => Promise<any[]>,
 *   listReportTemplates: () => Promise<any[]>,
 *   renderReport: (templateId: string, matchId: number, steamId: string, mapName: string) => Promise<any>,
 *   stateful: StatefulReads,
 * }} ReadApi
 */

// The context names (04 §3) and the reserved bind names they stand for
// (03-QUERIES §5). A bind object may use either spelling of one bind.
const CONTEXT_TO_BIND = { matchId: 'match_id', steamId: 'steam_id', round: 'round', mapName: 'map_name' };

// contextBinds is the bind set a context implies: each set field becomes
// its reserved bind, and unset fields are left out.
function contextBinds(ctx) {
  const out = {};
  if (!ctx) return out;
  // A match id of 0 (or less) is unset, as the Go store guards it: it never reaches a read.
  if (ctx.matchId != null && Number(ctx.matchId) > 0) out.match_id = Number(ctx.matchId);
  if (ctx.steamId != null && ctx.steamId !== '') out.steam_id = String(ctx.steamId);
  if (ctx.round != null) out.round = Number(ctx.round);
  // A map name is the map-scope unit (:map_name): an official map's rows, never a match's.
  if (ctx.mapName != null && ctx.mapName !== '') out.map_name = String(ctx.mapName);
  return out;
}

// COMPONENT_API_VERSION is the version of this read API (the `spectra` prop's
// functions). It is 1 at the baseline. Raise it only AFTER the first release,
// together with the Go side's plugin.ComponentAPIVersion (internal/plugin/
// manifest.go); a plugin component's manifest "apiVersion" must equal it, and
// apiversion.test.js pins that the two agree.
export const COMPONENT_API_VERSION = 1;

// resolveBinds picks the binds of one read. An explicit bind object
// REPLACES the context's set as a whole (so a career read given a steamId
// does not pick up the context's match); no object, or an empty one, uses
// the context. Keys come back in the reserved spelling; giving one bind
// twice (matchId and match_id) is refused.
export function resolveBinds(binds, ctx) {
  if (binds == null || Object.keys(binds).length === 0) return contextBinds(ctx);
  const out = {};
  for (const [key, value] of Object.entries(binds)) {
    const reserved = CONTEXT_TO_BIND[key] || key;
    if (value == null) continue;
    if (reserved in out) throw new Error(S.fill(S.components.bindConflict, { name: reserved }));
    out[reserved] = value;
  }
  return out;
}

const QUERY_BIND = /:(match_id|steam_id|round)\b/g;

// bindQuery replaces the reserved binds a query names with SQL literals.
// The backend refuses bound parameters in a component query (session.go
// ComponentRead), so the values go in as literals, checked first: an
// integer for match_id and round, digits only (quoted) for steam_id.
// A bind that is named but unset, or not of its shape, is refused.
export function bindQuery(sql, binds) {
  return String(sql).replace(QUERY_BIND, (_, name) => {
    const v = binds[name];
    if (v == null || v === '') throw new Error(S.fill(S.components.bindUnset, { name }));
    if (name === 'steam_id') {
      if (!/^\d+$/.test(String(v))) throw new Error(S.fill(S.components.bindInvalid, { name }));
      return `'${v}'`;
    }
    const n = Number(v);
    if (!Number.isSafeInteger(n)) throw new Error(S.fill(S.components.bindInvalid, { name }));
    return String(n);
  });
}

function toError(e) {
  if (e instanceof Error) return e;
  return new Error(typeof e === 'string' ? e : (e && e.message) || String(e));
}

// inflightOf holds, per reads object, the reads now in flight keyed by method
// and arguments. Concurrent identical reads share ONE promise. An entry leaves
// the map when its read settles, success or failure, so nothing is remembered
// past the moment it is in flight: there is no TTL, and a rejected read is
// retried by the next caller instead of being replayed.
const inflightOf = new WeakMap();

function sharedRead(reads, method, args, fn) {
  let pending = inflightOf.get(reads);
  if (!pending) {
    pending = new Map();
    inflightOf.set(reads, pending);
  }
  const key = method + ':' + JSON.stringify(args);
  const hit = pending.get(key);
  if (hit) return hit;
  let p;
  try {
    p = Promise.resolve(fn());
  } catch (e) {
    p = Promise.reject(e);
  }
  pending.set(key, p);
  const settle = () => {
    if (pending.get(key) === p) pending.delete(key);
  };
  p.then(settle, settle);
  return p;
}

// stateUnit is the unit a state read names: a match (a positive id) or a player (a steam id). Anything
// else (no scope, an unknown scope, a missing id) is null and the read is refused.
function stateUnit(scope, id) {
  if (scope === 'match') {
    const n = Number(id);
    return Number.isInteger(n) && n > 0 ? { scope, id: n } : null;
  }
  if (scope === 'player') {
    return id != null && String(id) !== '' ? { scope, id: String(id) } : null;
  }
  return null;
}

// unitStateRead is one unit's compute states (every metric), coalesced per
// (scope, id) while in flight. sharedRead keeps the in-flight read for the whole
// unit, while the drainer coalesces the reads of one pass into one batch call;
// the two are not the same, so sharedRead stays on top. The shared read is made
// by the first caller's owner: if that owner ends, the drainer drops it and it
// rejects OwnerGoneError for every sharer, so a sharer that is still alive reads
// again under its own owner.
function unitStateRead(reads, scope, id, owner = LIVE_OWNER) {
  const read = () => reads.getMetricStates(scope, id, owner);
  return sharedRead(reads, 'getMetricStates', [scope, String(id)], read).catch((e) => {
    if (isOwnerGone(e) && owner.alive()) return read();
    throw e;
  });
}

// storedRead is the ONE mapping from reserved binds to today's stored-value
// reads: match_id → the match read; match_id with round → the round read (the
// stored rows of that round only); steam_id alone → that player's career
// rows (the read is scoped to the bound steam id server-side, so the gate
// computes only that player's unit; the row lookup below still picks it out).
// A round without its match, and an unbound (library-wide) read, have no
// stored read and are refused — never served another scope's values (builtin
// convention 3: no fabricated values). owner is the read's owner lifetime: the
// drainer drops a queued drainer read when it ends.
// rowExtra parses a stored row's extra columns (row_json); a malformed one reads as none.
function rowExtra(json) {
  try {
    const parsed = JSON.parse(json);
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch {
    return null;
  }
}

function storedRead(reads, def, binds, owner) {
  if (binds.map_name != null && binds.map_name !== '') {
    return reads.getMetricValuesForMap(String(binds.map_name), [def.id], owner);
  }
  if (binds.round != null) {
    if (binds.match_id == null) throw new Error(S.fill(S.components.bindUnset, { name: 'match_id' }));
    return reads.getMetricValuesForRound(Number(binds.match_id), Number(binds.round), [def.id], owner);
  }
  if (binds.match_id != null) return reads.getMetricValuesForMatch(Number(binds.match_id), [def.id], owner);
  if (binds.steam_id != null && binds.steam_id !== '') {
    return reads.getMetricValuesForPlayer(String(binds.steam_id), [def.id], owner);
  }
  throw new Error(S.components.metricLibraryUnavailable);
}

/**
 * One player's stored values across many matches (the History panel's
 * read): ONE series read for the whole set of metrics, plus one compute
 * state read per match (the states are scoped per match and carry every
 * metric, so a match costs one read, not one per metric). Each cell gets
 * the same five-state word metric() gives for that match and player.
 *
 * Difference from metric(): a match's "has rows" is taken as this player's
 * row or the match-grain state being fresh, since the series carries only
 * this player's rows. An absent row under a fresh state reads no-data;
 * under behind, it reads pending (the grey dot; metrics use no chip).
 *
 * @param {ReadServices} reads
 * @returns {Promise<Map<number, Map<string, MetricRead>>>}
 */
export async function metricsByMatch(reads, steamId, names, matchIds) {
  const sid = String(steamId == null ? '' : steamId);
  const matches = [...new Set((matchIds || []).map(Number))];
  const wanted = [...new Set(names || [])];
  // An empty metric set must never reach the series read: the backend
  // reads EVERY metric for an empty id list.
  if (sid === '' || wanted.length === 0 || matches.length === 0) {
    return new Map(matches.map((m) => [m, new Map()]));
  }
  const defs = (await reads.listMetrics()) || [];
  const defOf = wanted.map((name) => {
    const def = defs.find((d) => d && d.name === name);
    if (!def) throw new Error(S.fill(S.components.metricUnknown, { name }));
    return def;
  });
  const ids = defOf.map((d) => d.id);
  const [points, states] = await Promise.all([
    sharedRead(reads, 'getMetricSeries', [sid, ids], () => reads.getMetricSeries(sid, ids)),
    Promise.all(matches.map((m) => unitStateRead(reads, 'match', m))),
  ]);
  const pointAt = new Map((points || []).map((p) => [p.matchId + ':' + p.metricId, p]));
  return new Map(
    matches.map((matchId, i) => {
      const entryOf = new Map((states[i] || []).map((s) => [s.metricId, s]));
      const byName = new Map(
        defOf.map((def) => {
          const p = pointAt.get(matchId + ':' + def.id);
          const entry = entryOf.get(def.id) || null;
          const computeState = (entry && entry.state) || '';
          const row = p ? { value: p.value, valueKey: '' } : null;
          const state = metricStateWord(computeState, row, row != null || computeState === 'fresh');
          const fresh = state === 'fresh';
          return [
            def.name,
            {
              name: def.name,
              doc: def.doc || '',
              state,
              error: state === 'failed' ? (entry && entry.error) || '' : '',
              value: fresh ? row.value : null,
              valueKey: '',
              rows: fresh ? [{ subject: sid, dim: '', value: row.value, valueKey: '' }] : [],
            },
          ];
        }),
      );
      return [matchId, byName];
    }),
  );
}

/**
 * `context` is a getter for the mounting surface's context, read at each
 * call (the Builder preview's context changes while the frame lives).
 *
 * `owner` is the component's owner lifetime (componentruntime/owner.js). A read
 * made after the owner has ended rejects with OwnerGoneError before it starts.
 *
 * `confirm` is the frame's confirmation prompt (ConfirmDialog.ask): freeDemoCopy
 * awaits it before the write. It is optional — a surface that wires the write but
 * no prompt has freeDemoCopy refused loudly rather than freeing silently.
 *
 * `cell` is the frame's component-scoped persistence cell builder (ComponentFrame
 * builds it with the component's name, its live context and its reactive channel;
 * this module is plain JS and knows no runes). It is optional — a surface that
 * passes no cell has state() refused loudly rather than remembering silently.
 *
 * @param {{reads: ReadServices, report: (err: Error) => void, nav?: (hash: string) => void,
 *   context?: () => {matchId?: number|null, steamId?: string|null, round?: number|null},
 *   owner?: {alive: () => boolean},
 *   confirm?: (ask: {title: string, message: string, confirmLabel: string}) => Promise<boolean>,
 *   cell?: ((name: string, initial?: any) => {get: () => any, set: (value: any) => void}) | null}} deps
 * @returns {ReadApi}
 */
export function createReadApi({ reads, writes = null, report, nav, context = () => ({}), owner = LIVE_OWNER, confirm = null, cell = null }) {
  const reported = new WeakSet();
  const fail = (e) => {
    const err = toError(e);
    // The owner-gone refusal is a quiet cancel: no banner, the rejection alone.
    if (isOwnerGone(err)) return err;
    if (!reported.has(err)) {
      reported.add(err);
      report(err);
    }
    return err;
  };
  const go = nav || ((hash) => (location.hash = hash));


  /** @type {ReadApi['metric']} */
  async function metric(name, binds) {
    try {
      // The owner check comes first: a dead owner starts nothing (no backend call, no listMetrics).
      if (!owner.alive()) throw new OwnerGoneError();
      const resolved = resolveBinds(binds, context());
      const steamBind = resolved.steam_id != null && resolved.steam_id !== '' ? String(resolved.steam_id) : null;
      const defs = (await reads.listMetrics()) || [];
      const def = defs.find((d) => d && d.name === name);
      if (!def) throw new Error(S.fill(S.components.metricUnknown, { name }));
      // Refused before the state read below starts: a round without its match, and an unbound
      // (library-wide) read, never reach the state read or any stored read.
      if (resolved.round != null && resolved.match_id == null) {
        throw new Error(S.fill(S.components.bindUnset, { name: 'match_id' }));
      }
      const mapBind = resolved.map_name != null && resolved.map_name !== '' ? String(resolved.map_name) : null;
      if (resolved.match_id == null && steamBind == null && mapBind == null) {
        throw new Error(S.components.metricLibraryUnavailable);
      }
      // A cross-scope read is not applicable (the owner ruling): a match_id bind is a match read, else a
      // steam_id bind is a player read. The catalog's 'profile' scope is the player-keyed scope. Decided
      // before any stored or state read starts; a same-scope read goes on unchanged.
      const readScope = mapBind != null ? 'map' : resolved.match_id != null ? 'match' : 'player';
      const metricScope = def.scope === 'profile' ? 'player' : def.scope || 'match';
      if (notApplicableFor(readScope, metricScope, name)) {
        return { name, doc: def.doc || '', state: 'not-applicable', error: '', value: null, valueKey: '', rows: [] };
      }
      // A bound unit takes its state from the scoped read: a match-grain read
      // from its match, a player read from its player, so another unit being
      // behind never marks this one.
      // A map unit has no compute-state read: the map read runs the gate for the
      // unit first and serves only its fresh rows, so its state is the rows' own.
      const stateRead = mapBind != null
        ? Promise.resolve([])
        : resolved.match_id != null
          ? unitStateRead(reads, 'match', Number(resolved.match_id), owner)
          : unitStateRead(reads, 'player', steamBind, owner);
      const [values, states] = await Promise.all([storedRead(reads, def, resolved, owner), stateRead]);
      // The owner may have ended while the read was in flight (a shared drainer read is still
      // delivered to its other waiters): a dead owner gets the quiet refusal, not the data.
      if (!owner.alive()) throw new OwnerGoneError();
      const unit = (values || []).filter((v) => v.metricId === def.id);
      const entry = (states || []).find((s) => s.metricId === def.id) || null;
      const computeState = (entry && entry.state) || '';
      const steam = resolved.steam_id != null && resolved.steam_id !== '' ? String(resolved.steam_id) : null;
      const row = steam ? unit.find((v) => v.subjectKey === steam) || null : unit[0] || null;
      // Sibling coverage (metricstate.js): a player-bound career read's unit is
      // that player, so another player's row is no coverage of it. A match or
      // round unit keeps the unit's own rows as its coverage.
      const playerUnit = resolved.match_id == null && steam != null;
      const unitHasRows = playerUnit ? row != null : unit.length > 0;
      const state = metricStateWord(computeState, row, unitHasRows);
      const fresh = state === 'fresh';
      const rows = fresh
        ? (steam ? unit.filter((v) => v.subjectKey === steam) : unit).map((v) => ({
            subject: v.subjectKey,
            dim: v.dim || '',
            value: v.value,
            valueKey: v.valueKey || '',
            // A map statistic's extra columns (its denominators), when the row carries them.
            ...(v.rowJson ? { extra: rowExtra(v.rowJson) } : {}),
          }))
        : [];
      return {
        name,
        doc: def.doc || '',
        state,
        error: state === 'failed' ? (entry && entry.error) || '' : '',
        // A map unit's value is its one subject-total row (the same as a player's own row).
        value: fresh && (steam || mapBind) ? row.value : null,
        valueKey: (fresh && (steam || mapBind) && row.valueKey) || '',
        rows,
      };
    } catch (e) {
      throw fail(e);
    }
  }

  /** @type {ReadApi['query']} */
  async function query(sql, binds) {
    try {
      if (!owner.alive()) throw new OwnerGoneError();
      const text = bindQuery(sql, resolveBinds(binds, context()));
      const res = await reads.componentQuery(text, owner);
      // The owner may have ended while the query was in flight (a shared drainer read is still
      // delivered to its other waiters): a dead owner gets the quiet refusal, not the rows.
      if (!owner.alive()) throw new OwnerGoneError();
      if (res && res.err) throw new Error(res.err);
      // A null or malformed reply is a FAILED read, never an empty result (which would read as nodata).
      // A Go nil slice arrives as null, so a missing columns or rows list is an empty result, not a failure.
      if (!res || typeof res !== 'object' || (res.columns != null && !Array.isArray(res.columns)) || (res.rows != null && !Array.isArray(res.rows))) {
        throw new Error('the query returned a malformed reply');
      }
      return { columns: res.columns || [], rows: res.rows || [] };
    } catch (e) {
      throw fail(e);
    }
  }

  /** @type {ReadApi['navigate']} */
  function navigate(route) {
    // An ended owner does not navigate. The refusal is quiet: navigate has no promise to reject,
    // and a throw from a click handler would reach the frame's banner. So the call is a no-op.
    if (!owner.alive()) return;
    go(typeof route === 'string' ? route : buildHash(route.path, route.query));
  }

  // onMetricDone(callback): the service listener for a finished metric, owned by this frame. The
  // listener is removed when the owner ends. A call after that keeps no listener and returns a no-op.
  // The returned function removes the listener at once, as the service's own unsubscribe does.
  function onMetricDone(callback) {
    if (!owner.alive()) return () => {};
    const off = reads.onMetricDone(callback);
    let removed = false;
    const remove = () => {
      if (removed) return;
      removed = true;
      off();
    };
    const unsubscribeEnd = owner.onEnd(remove);
    return () => {
      unsubscribeEnd();
      remove();
    };
  }

  /** @type {ReadApi['guard']} */
  function guard(fn) {
    return /** @type {any} */ (
      function guarded(...args) {
        let out;
        try {
          out = fn.apply(this, args);
        } catch (e) {
          fail(e);
          return undefined;
        }
        if (out && typeof out.then === 'function') {
          return out.then(undefined, (e) => {
            fail(e);
          });
        }
        return out;
      }
    );
  }

  // state(name, initial): the component-scoped persistence cell (the owner's
  // answer for user-authored components' same-session persistence — a
  // namespaced cell over the process-scoped registry, never web storage). The
  // cell itself comes in as a dependency (the frame builds it with the
  // component's identity, its live context and its reactive channel; this
  // module is plain JS and knows no runes), so the guards live here, beside
  // every other API refusal: a surface that wired no cell refuses loudly (the
  // freeDemoCopy/confirm pattern — capability first), the name must be a
  // non-empty string, and a set that does not keep the initial value's kind is
  // refused: the registry's own seed rule, so a value seed() would silently
  // drop on the next read is never stored.
  /** @type {ReadApi['state']} */
  function state(name, initial) {
    try {
      if (!cell) throw new Error(S.components.stateUnavailable);
      if (typeof name !== 'string' || name === '') throw new Error(S.components.stateNameRequired);
      const c = cell(name, initial);
      const guarded = {
        get: () => c.get(),
        set: (value) => {
          if (!sameKind(value, initial)) throw new Error(S.components.stateKindRequired);
          c.set(value);
        },
      };
      return Object.freeze(guarded);
    } catch (e) {
      throw fail(e);
    }
  }

  /** @type {ReadApi['saveText']} */
  async function saveText(filename, mime, text) {
    try {
      if (!writes || !writes.saveText) throw new Error(S.components.writeUnavailable);
      return await writes.saveText(String(filename), String(mime), String(text));
    } catch (e) {
      throw fail(e);
    }
  }

  /** @type {ReadApi['saveCanvasPNG']} */
  async function saveCanvasPNG(canvas, filename) {
    try {
      if (!writes || !writes.saveCanvasPNG) throw new Error(S.components.writeUnavailable);
      return await writes.saveCanvasPNG(canvas, String(filename));
    } catch (e) {
      throw fail(e);
    }
  }

  /** Cancels the component's own heatmap and zones kinds still reading (no confirm: it changes no data). */
  async function cancelUserKindRuns() {
    try {
      if (!writes || !writes.cancelUserKindRuns) throw new Error(S.components.writeUnavailable);
      return await writes.cancelUserKindRuns();
    } catch (e) {
      throw fail(e);
    }
  }

  /** @type {ReadApi['freeDemoCopy']} */
  async function freeDemoCopy(matchId) {
    try {
      // The one named write a component may make (a component never imports a write).
      if (!writes || !writes.freeDemoCopy) throw new Error(S.components.writeUnavailable);
      // Freeing a copy deletes bytes for good, so it asks first. No prompt wired →
      // refused loudly (never a silent free); Cancel resolves false and touches nothing,
      // so the caller's own handling of a cancel is not an error.
      if (!confirm) throw new Error(S.components.freeCopyConfirmMissing);
      const ok = await confirm({
        title: S.library.freeCopyConfirmTitle,
        message: S.library.freeCopyConfirmMsg,
        confirmLabel: S.library.freeCopy,
      });
      if (!ok) return false;
      return await writes.freeDemoCopy(Number(matchId));
    } catch (e) {
      throw fail(e);
    }
  }

  // One player's values and states across many matches in one batched read
  // (the History read). Same rule as metric(): see metricsByMatch above.
  const byMatch = (steamId, names, matchIds) =>
    owner.alive() ? metricsByMatch(reads, steamId, names, matchIds) : Promise.reject(new OwnerGoneError());

  // The owned stored-data reads. Each is the service read of the same name, with the owner's
  // lifetime around it: a dead owner refuses before the service is called (no backend call), and
  // a read that settles after the owner ended gets the quiet refusal instead of the value. The
  // service is looked up on `reads` when called, so the read object stays the one source.
  // Errors are not reported into the frame: the caller's own slot shows them, as it always did.
  //
  // Known limit: a read the service caches (cachedRead, services.js) is one shared promise. The
  // owner ending does not cancel the backend call, and the other callers of that promise still
  // get the value; only this owner's copy is refused. The drainer-routed reads (metric values,
  // states) do drop a request once no live owner waits on it.
  const ownedRead = (name) => async (...args) => {
    if (!owner.alive()) throw new OwnerGoneError();
    const value = await reads[name](...args);
    if (!owner.alive()) throw new OwnerGoneError();
    return value;
  };
  const getMatch = ownedRead('getMatch');
  const getMatches = ownedRead('getMatches');
  const getScoreboard = ownedRead('getScoreboard');
  const getRounds = ownedRead('getRounds');
  const getClutches = ownedRead('getClutches');
  const getKillTags = ownedRead('getKillTags');
  const getHeatmap = ownedRead('getHeatmap');
  const getHeatmapKD = ownedRead('getHeatmapKD');
  const getUserHeatmap = ownedRead('getUserHeatmap');
  const getUserZoneValues = ownedRead('getUserZoneValues');
  const getPlayerRefs = ownedRead('getPlayerRefs');
  // The owned compute-state read: ONE unit's states (match or player), the drainer's state kind. An
  // unscoped call is refused before any backend call (the owner ruling: every state read names a match
  // or a player), as an unbound metric() read is. The library-wide word is not on the surface.
  const getMetricComputeState = async (scope, id) => {
    if (!owner.alive()) throw new OwnerGoneError();
    const unit = stateUnit(scope, id);
    if (unit == null) throw new Error(S.components.stateScopeRequired);
    const states = await reads.getMetricStates(unit.scope, unit.id, owner);
    if (!owner.alive()) throw new OwnerGoneError();
    return states;
  };
  const getProfile = ownedRead('getProfile');
  const getProfileClutches = ownedRead('getProfileClutches');
  const getCareerTrend = ownedRead('getCareerTrend');
  const getCareerHeatmap = ownedRead('getCareerHeatmap');
  const getMapHeatmap = ownedRead('getMapHeatmap');
  const getZoneValues = ownedRead('getZoneValues');
  const getCareerZoneValues = ownedRead('getCareerZoneValues');
  const getMapZoneValues = ownedRead('getMapZoneValues');
  const listMetrics = ownedRead('listMetrics');
  const listPlayers = ownedRead('listPlayers');
  const listMapNames = ownedRead('listMapNames');
  const listReportTemplates = ownedRead('listReportTemplates');
  const renderReport = ownedRead('renderReport');

  // The stateful parallel set (StateSlot, readstate.js): each read as a state-carrying slot. The wrapped
  // read is the same owned read (owner check and service call are not duplicated), so the owner refusal,
  // the quiet owner-gone path and the raw return value all come from it unchanged. metric() and query()
  // are the drainer-backed reads of the rest of the surface: metric() maps its MetricRead words
  // (wordOfMetricRead), query() is nodata when it has no rows.
  // A read that answers the (rows, behind) tuple is no-data when its ROWS are empty: the
  // behind flag rides beside them and never turns an empty list into a value.
  const tupleNodata = (v) => hasNoRecord(Array.isArray(v) ? v[0] : v);
  const slotOf = (name, read, opts) => (...args) => stateOf(read(...args), { name, ...opts });
  const stateful = Object.freeze({
    getMatch: slotOf('getMatch', getMatch),
    getMatches: slotOf('getMatches', getMatches),
    getScoreboard: slotOf('getScoreboard', getScoreboard),
    getRounds: slotOf('getRounds', getRounds),
    getClutches: slotOf('getClutches', getClutches),
    getKillTags: slotOf('getKillTags', getKillTags, { nodata: tupleNodata }),
    getHeatmap: slotOf('getHeatmap', getHeatmap),
    getHeatmapKD: slotOf('getHeatmapKD', getHeatmapKD),
    getUserHeatmap: slotOf('getUserHeatmap', getUserHeatmap),
    getUserZoneValues: slotOf('getUserZoneValues', getUserZoneValues),
    getPlayerRefs: slotOf('getPlayerRefs', getPlayerRefs),
    getProfile: slotOf('getProfile', getProfile),
    getProfileClutches: slotOf('getProfileClutches', getProfileClutches),
    getCareerTrend: slotOf('getCareerTrend', getCareerTrend),
    getCareerHeatmap: slotOf('getCareerHeatmap', getCareerHeatmap),
    getMapHeatmap: slotOf('getMapHeatmap', getMapHeatmap),
    getZoneValues: slotOf('getZoneValues', getZoneValues),
    getCareerZoneValues: slotOf('getCareerZoneValues', getCareerZoneValues),
    getMapZoneValues: slotOf('getMapZoneValues', getMapZoneValues),
    listMetrics: slotOf('listMetrics', listMetrics),
    listPlayers: slotOf('listPlayers', listPlayers),
    listMapNames: slotOf('listMapNames', listMapNames),
    metric: (name, binds) => stateOf(metric(name, binds), { name: 'metric', word: wordOfMetricRead }),
    query: (sql, binds) => stateOf(query(sql, binds), { name: 'query', nodata: noRows }),
  });

  // The stored values of a match's named metrics: the drainer path, with the owner joined to the
  // request (the drainer drops it when no live owner still waits). An empty id list is the
  // service's own direct call, as in metric().
  const matchValues = ownedRead('getMetricValuesForMatch');
  const getMetricValuesForMatch = (matchId, ids) => matchValues(Number(matchId), ids || [], owner);

  return Object.freeze({
    metric,
    metricsByMatch: byMatch,
    query,
    navigate,
    onMetricDone,
    guard,
    isHuman,
    listedPlayers,
    freeDemoCopy,
    cancelUserKindRuns,
    saveText,
    saveCanvasPNG,
    getMatch,
    getScoreboard,
    getRounds,
    getClutches,
    getKillTags,
    getHeatmap,
    getHeatmapKD,
    getUserHeatmap,
    getUserZoneValues,
    getPlayerRefs,
    getMetricValuesForMatch,
    getMetricComputeState,
    getProfile,
    getProfileClutches,
    getCareerTrend,
    getCareerHeatmap,
    getMapHeatmap,
    getZoneValues,
    getCareerZoneValues,
    getMapZoneValues,
    listMetrics,
    listPlayers,
    listMapNames,
    listReportTemplates,
    renderReport,
    state,
    stateful,
  });
}
