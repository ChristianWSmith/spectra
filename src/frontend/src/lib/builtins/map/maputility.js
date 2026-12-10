// maputility.js — the Maps view's map-wide throw log: which matches a map page lists (one page at
// a time, newest first), the batched reads of their throw logs, and the shaping of each match's
// block. Pure (no DOM, no app imports), so node --test imports it raw. The SQL is the match throw
// log's (builtins/util/Utility.svelte), batched: `match_id IN (...)` over one page of matches, the
// match id leading every row, so the shapers split a read per match and drop that leading column.

export const MAP_PAGE_SIZE = 10;

// An official map id: the defuse name rule (the Go twin is mappack.IsMapName). Anything else
// has no map page, so it never reaches SQL.
const DEFUSE_ID_RE = /^de_[a-z0-9_]+$/;
export function validMapId(name) {
  const s = String(name ?? '');
  return DEFUSE_ID_RE.test(s) ? s : null;
}

// The newest-first order of a map's matches (owner ruling, "patch > import time"): a patched match
// (patch_version set) before an unpatched one, then the higher patch, then the later extraction (or
// import, when never extracted), then the higher id. The key expressions are the ones the page's
// ORDER BY and its keyset both use, so the two cannot drift.
export const ORDER_KEYS = Object.freeze([
  { expr: '(m.patch_version = 0)', dir: 'ASC' },
  { expr: 'm.patch_version', dir: 'DESC' },
  { expr: "COALESCE(m.extracted_at, m.imported_at, '')", dir: 'DESC' },
  { expr: 'm.id', dir: 'DESC' },
]);

// strictlyAfter builds the keyset condition: the match row sorts strictly after the cursor row c
// (a subquery aliased c with columns k1..k4, the ORDER_KEYS expressions of the cursor match).
function strictlyAfter(i = 0) {
  const { expr, dir } = ORDER_KEYS[i];
  const ahead = dir === 'ASC' ? '>' : '<';
  const cur = `c.k${i + 1}`;
  if (i === ORDER_KEYS.length - 1) return `${expr} ${ahead} ${cur}`;
  return `(${expr} ${ahead} ${cur} OR (${expr} = ${cur} AND ${strictlyAfter(i + 1)}))`;
}

// matchPageSql is one page of a map's ready matches, newest first, after the cursor match (null for
// the first page). It reads one row more than a page, so the caller knows whether a next page exists.
// The map id is validated (validMapId) and the cursor id is an integer: both go in as literals, since
// a component query takes no named binds beyond the reserved ones.
export function matchPageSql(mapId, afterId = null) {
  const map = validMapId(mapId);
  if (!map) throw new Error('matchPageSql: not an official map id');
  let cursor = '';
  let where = '';
  if (afterId != null) {
    const id = Number(afterId);
    if (!Number.isSafeInteger(id) || id <= 0) throw new Error('matchPageSql: bad cursor');
    const k = ORDER_KEYS.map((o, i) => `${o.expr} AS k${i + 1}`).join(', ');
    cursor = `, (SELECT ${k} FROM matches m WHERE m.id = ${id}) c`;
    where = ` AND ${strictlyAfter()}`;
  }
  const order = ORDER_KEYS.map((o) => `${o.expr} ${o.dir}`).join(', ');
  return (
    'SELECT m.id, m.tick_rate, m.side_switches, m.score_ct, m.score_t, m.patch_version, ' +
    "COALESCE(m.extracted_at, m.imported_at, '') FROM matches m" +
    cursor +
    ` WHERE m.map = '${map}' AND m.status = 'ready'` +
    where +
    ` ORDER BY ${order} LIMIT ${MAP_PAGE_SIZE + 1}`
  );
}

// pageOf splits a page read: the matches of the page (at most size) and whether a next page exists.
export function pageOf(rows, size = MAP_PAGE_SIZE) {
  const list = rows || [];
  return { items: list.slice(0, size), more: list.length > size };
}

// matchOf is one page row as a match's head: its id, tick rate, side switches, final scores, patch
// and the date it entered the library (extraction, else import; '' when neither is known).
export function matchOf(r) {
  return {
    id: Number(r[0]) || 0,
    tickRate: Number(r[1]) || 0,
    sideSwitches: Number(r[2]) || 0,
    scoreCt: Number(r[3]) || 0,
    scoreT: Number(r[4]) || 0,
    patchVersion: Number(r[5]) || 0,
    when: r[6] || '',
  };
}

// idList is a page's match ids as an SQL list, "(1,2,3)". Each id is an integer, checked here.
export function idList(ids) {
  return '(' + ids.map((id) => {
    const n = Number(id);
    if (!Number.isSafeInteger(n) || n <= 0) throw new Error('idList: bad match id');
    return String(n);
  }).join(',') + ')';
}

// withIds fills a batch read's {IDS} with the page's match id list.
export function withIds(sql, ids) {
  return sql.replace('{IDS}', idList(ids));
}

// The grenade rows of a page: the match throw log's UTIL_SQL columns with the match id leading, and
// the correlated det_z lookup (the detonation's height) kept as it is in the match log.
export const SQL_UTIL_BATCH =
  'SELECT u.match_id, u.seq, u.tick, u.throw_tick, u.round, u.thrower, u.thrower_name, u.kind, u.throw_x, u.throw_y, ' +
  'u.det_x, u.det_y, u.damage, u.flash_ms, u.affected, u.site, u.trajectory_ref, ' +
  "(SELECT json_extract(e.detail_json, '$.z') FROM events e WHERE e.match_id = u.match_id " +
  "AND e.kind = 'grenade' AND e.tick = u.tick AND e.attacker = u.thrower " +
  'ORDER BY (e.pos_x IS u.det_x AND e.pos_y IS u.det_y) DESC LIMIT 1) AS det_z ' +
  'FROM utility_events u WHERE u.match_id IN {IDS} ORDER BY u.match_id, u.seq';
// The throw contract rows (one grenade_throw per throw; throwfacts.js throwsByKey).
export const SQL_THROWS_BATCH =
  "SELECT match_id, tick, attacker, weapon, detail_json FROM events WHERE match_id IN {IDS} AND kind = 'grenade_throw' ORDER BY match_id";
export const SQL_ROUNDS_BATCH =
  'SELECT match_id, number, winner, start_tick, end_tick FROM rounds WHERE match_id IN {IDS} ORDER BY match_id, number';
export const SQL_TEAMS_BATCH = 'SELECT match_id, side, name FROM teams WHERE match_id IN {IDS} ORDER BY match_id, side';
// The roster in name order (the match log's roster is ordered by kills; the page's list is by name).
export const SQL_ROSTER_BATCH =
  'SELECT ps.match_id, ps.steam_id, p.name, p.side FROM player_stats ps ' +
  'JOIN players p ON p.match_id = ps.match_id AND p.steam_id = ps.steam_id ' +
  'WHERE ps.match_id IN {IDS} AND p.is_bot = 0 ORDER BY ps.match_id, p.name ASC';

// splitByMatch groups a batch read's rows by their leading match id, dropping that column so each
// group has the same shape the single-match read had.
export function splitByMatch(rows) {
  const m = new Map();
  for (const r of rows || []) {
    const id = Number(r[0]);
    if (!m.has(id)) m.set(id, []);
    m.get(id).push(r.slice(1));
  }
  return m;
}

// playersOfPage is the thrower list across a page's matches: one entry per steam id, the first seen.
export function playersOfPage(blocks) {
  const seen = new Map();
  for (const b of blocks) for (const p of b.players) if (!seen.has(p.steamId)) seen.set(p.steamId, p);
  return [...seen.values()];
}

// openKeyOf is a match block's expanded-round key ("matchId:round"): rounds are numbered per match,
// so the open set is kept per match.
export const openKeyOf = (matchId, round) => `${matchId}:${round}`;
export function openRoundsOf(openKeys, matchId) {
  const prefix = `${matchId}:`;
  return openKeys.filter((k) => k.startsWith(prefix)).map((k) => Number(k.slice(prefix.length)));
}
