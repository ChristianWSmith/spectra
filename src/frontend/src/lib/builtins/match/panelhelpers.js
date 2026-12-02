// The helpers the Match view's panels carry. The panels are Svelte builtins
// that import these names (spectra/helpers); componentruntime/compile.js's BUILTIN_HELPERS
// registry lists which names a panel may take. Formatting follows lib/fmt.js,
// lib/teams.js and lib/rounds.js (the rules the panels always showed); a
// missing or NULL stored value is a dash, never a zero (ruling 23).
  import { DASH, SQL_ROSTER, SQL_TEAMS, asTick, rowOf, S, fmtMetric, fmtBytes, fmtDate, fmtDuration, metricPresentation, compareAsc } from '../../helperdefs.js';
export { fmtBytes, fmtDate, fmtDuration };
// The team colour class of a team by its final side (lib/teams.js teamClass).
export { teamClass } from '../../helperdefs.js';
// teamNameOf is a side's team name: teams.ct for ct, teams.t for t, else the fallback (a panel's
// own no-side label, such as the roster's "other" or a dash).
export function teamNameOf(teams, side, fallback) {
  return side === 'ct' ? teams.ct : side === 't' ? teams.t : fallback;
}

// The read-only SQL the panels run is defined once, in helperdefs.js.
export { SQL_ROSTER, SQL_TEAMS } from '../../helperdefs.js';
// One round's detail: the round-scoped reads of the Rounds tab's expansion (the
// :round bind is set with :match_id on every call — an explicit bind set replaces
// the context's, so both are passed).
export const SQL_MATCH_TICK_RATE = 'SELECT tick_rate FROM matches WHERE id = :match_id';
export const SQL_ROUND_MVP_REASON = 'SELECT mvp_reason FROM rounds WHERE match_id = :match_id AND number = :round';
export const SQL_ROUND_KILLS =
  "SELECT e.id, e.tick, e.attacker, COALESCE(ap.name, ''), e.victim, COALESCE(vp.name, ''), e.weapon, " +
  'e.headshot, e.wallbang, e.noscope, e.through_smoke, e.attacker_blind, e.assisted_flash ' +
  'FROM events e ' +
  'LEFT JOIN players ap ON ap.match_id = e.match_id AND ap.steam_id = e.attacker ' +
  'LEFT JOIN players vp ON vp.match_id = e.match_id AND vp.steam_id = e.victim ' +
  "WHERE e.match_id = :match_id AND e.round = :round AND e.kind = 'kill' ORDER BY e.seq";
export const SQL_ROUND_BOMBS =
  "SELECT e.id, e.tick, e.kind, e.attacker, COALESCE(ap.name, ''), e.site FROM events e " +
  'LEFT JOIN players ap ON ap.match_id = e.match_id AND ap.steam_id = e.attacker ' +
  'WHERE e.match_id = :match_id AND e.round = :round ' +
  "AND e.kind IN ('bomb_plant', 'bomb_defuse', 'bomb_explode', 'bomb_drop', 'bomb_pickup') ORDER BY e.seq";
export const SQL_ROUND_ECONOMY =
  'SELECT side, equip_value FROM round_economy ' +
  'WHERE match_id = :match_id AND round = :round ORDER BY side';
export const SQL_ROUND_SIDE_CLASSES =
  'SELECT side, class, why FROM round_side_classes WHERE match_id = :match_id AND round = :round';
export const SQL_ROUND_CHAT =
  'SELECT id, tick, round, steam_id, name, text, channel FROM chat ' +
  'WHERE match_id = :match_id AND round = :round ORDER BY tick, id';
export const SQL_SWITCHES = 'SELECT side_switches FROM matches WHERE id = :match_id';
// The stored team scores of a match: score_ct and score_t, one row.
export const SQL_MATCH_SCORES = 'SELECT score_ct, score_t FROM matches WHERE id = :match_id';
export const SQL_ROUNDS =
  "SELECT r.number, r.winner, r.reason, (CAST(r.end_tick - r.start_tick AS REAL) / (SELECT m.tick_rate FROM matches m WHERE m.id = r.match_id)), r.bomb_site, r.mvp, COALESCE(mp.name, ''), " +
  "r.first_kill_steam, COALESCE(fp.name, ''), r.first_death_steam, COALESCE(dp.name, ''), " +
  "(SELECT COUNT(*) FROM events e WHERE e.match_id = r.match_id AND e.round = r.number AND e.kind = 'kill'), " +
  'r.start_tick, r.end_tick FROM rounds r ' +
  "LEFT JOIN players mp ON mp.match_id = r.match_id AND r.mvp <> '' AND mp.steam_id = r.mvp " +
  "LEFT JOIN players fp ON fp.match_id = r.match_id AND r.first_kill_steam <> '' AND fp.steam_id = r.first_kill_steam " +
  "LEFT JOIN players dp ON dp.match_id = r.match_id AND r.first_death_steam <> '' AND dp.steam_id = r.first_death_steam " +
  'WHERE r.match_id = :match_id ORDER BY r.number ASC';
export const SQL_FACTS =
  'SELECT server_name, tick_rate, frames, size, extracted_at, parser_version, path, warnings_count ' +
  'FROM matches WHERE id = :match_id';


// One stored value as its text (lib/fmt.js fmtMetric's rules).
export const STATE_WORD = {
  processing: S.builtins.stateCalculating,
  failed: S.builtins.stateFailed,
  behind: S.builtins.stateOutOfDate,
};

// A metric read for this match: its state and each player's value.
// A partitioned read (readDimUnit) keys its values by keyOf(row) instead of the subject.
export async function readUnit(spectra, name, keyOf = (r) => r.subject) {
  return unitOf((await spectra.readMetrics([name])).get(name), keyOf);
}

// unitOf is one MetricRead as a unit (the map keyed by keyOf(row)).
function unitOf(m, keyOf) {
  const map = new Map();
  for (const r of m.rows) map.set(keyOf(r), r.value);
  return { state: m.state, error: m.error || '', doc: m.doc || '', rows: m.rows, map };
}

// unitAsReady is readUnit for a progressive slot: the same unit, read untracked (readMetricsAsReady), so
// the read does not hold the frame. It always resolves: a failed read is a unit in state 'failed'.
export function unitAsReady(spectra, name, keyOf = (r) => r.subject) {
  return new Promise((resolve) => spectra.readMetricsAsReady([name], (_, m) => resolve(unitOf(m, keyOf))));
}

// matchPres is one subject's cell presentation (metricstate.js metricPresentation):
// the value, the dash, or the state. The read carries rows only when fresh.
// PENDING_UNIT is the unit of a read still in flight: no rows, every cell pending. A panel seeds its unit maps with it,
// so each slot's unit replaces it when the read settles.
export const PENDING_UNIT = Object.freeze({ state: 'pending', error: '', doc: '', rows: [], map: new Map(), pending: true });
const PENDING_PRES = Object.freeze({ kind: 'pending', title: '', label: S.profiles.p1PendingLabel });

// A unit not read yet (undefined, or PENDING_UNIT) is the pending marker.
export function matchPres(u, key) {
  if (!u || u.pending) return PENDING_PRES;
  return metricPresentation(u.state, u.map.has(key) ? { value: u.map.get(key) } : null, false);
}

// kdaText is a player's K/D/A line: the three counts, each as its cell text.
export function kdaText(kills, deaths, assists, key) {
  return [cellText(kills, key, 'int'), cellText(deaths, key, 'int'), cellText(assists, key, 'int')].join('/');
}

// cellText is the same presentation as text, for the joined cells (kda, the
// overview's K/D/A line).
export function cellText(u, key, format) {
  const p = matchPres(u, key);
  if (p.kind === 'value') return fmtMetric(p.value, format);
  if (p.kind === 'nodata') return DASH;
  if (p.kind === 'pending') return '';
  return STATE_WORD[p.state] || p.state;
}

export function cellValue(u, key) {
  return u && u.state === 'fresh' && u.map.has(key) ? u.map.get(key) : null;
}

// readDimUnit is one metric read for this match, partitioned by a dim (the weapon, the
// opponent): the read's rows keyed by subject and dim. A partitioned read is one
// metric(), so its rows come back whole; the view orders and labels them.
export function readDimUnit(spectra, name) {
  return readUnit(spectra, name, (r) => dimKey(r.subject, r.dim));
}

// readDimUnitAsReady is readDimUnit for a progressive slot (unitAsReady, partitioned by subject and dim).
export function readDimUnitAsReady(spectra, name) {
  return unitAsReady(spectra, name, (r) => dimKey(r.subject, r.dim));
}

// zoneForMap narrows a career zone read to one map. The career zone rows are partitioned by
// 'map|zone' (the map and the zone label joined), so this keeps the rows of that map, re-keyed by
// the bare zone label the zone table looks up. Rows of other maps are dropped.
export function zoneForMap(u, map) {
  const rows = [];
  const out = new Map();
  for (const r of u.rows) {
    const cut = r.dim.indexOf('|');
    if (cut < 0 || r.dim.slice(0, cut) !== map) continue;
    const zone = r.dim.slice(cut + 1);
    rows.push({ ...r, dim: zone });
    out.set(dimKey(r.subject, zone), r.value);
  }
  return { ...u, rows, map: out };
}

// dimKey is the map key of one (subject, dim) pair.
export function dimKey(subject, dim) {
  return subject + '\u0001' + dim;
}

// dimPres is one (subject, dim) cell's presentation: the value, the dash, or the state.
export function dimPres(u, subject, dim) {
  if (!u || u.pending) return PENDING_PRES;
  const key = dimKey(subject, dim);
  return metricPresentation(u.state, u.map.has(key) ? { value: u.map.get(key) } : null, false);
}

// readFrameBase is the base reads of a match panel, in order: the roster, the team
// rows and the side switches. A panel spreads it into its Promise.all.
export function readFrameBase(spectra) {
  return [spectra.query(SQL_ROSTER), spectra.query(SQL_TEAMS), spectra.query(SQL_SWITCHES)];
}

// The team blocks of a player list: CT, then T, then anyone with no side (side ''), each block
// keeping the list's order, and a block with no row is dropped. A panel passes its rows already
// sorted, so each block keeps the table's sort.
const TEAM_SIDES = ['ct', 't'];
export function teamBlocks(rows) {
  return [...TEAM_SIDES, ''].map((side) => ({
    side,
    rows: rows.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
  })).filter((b) => b.rows.length > 0);
}

// bestMarks is the best stored value of each metric over a player list: the lowest where the
// metric is lower-is-better (a Set of metric names), else the highest. unitOf(metric) is the
// metric's read. A metric with no finite value has no best.
export function bestMarks(metrics, players, unitOf, lowerIsBetter) {
  const out = new Map();
  for (const metric of metrics) {
    const u = unitOf(metric);
    const vals = players.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
    if (vals.length) out.set(metric, lowerIsBetter.has(metric) ? Math.min(...vals) : Math.max(...vals));
  }
  return out;
}

// isBestMark: a player's cell is the best when its stored value is its metric's best (a tie marks every tied cell).
export function isBestMark(bests, metric, u, steam) {
  const best = bests.get(metric);
  return best !== undefined && cellValue(u, steam) === best;
}

// The chained sort: each stack entry is applied
// to the sequence the earlier entries produced, so the newest key is the
// primary and the earlier keys break its ties. Every step breaks ties on
// the incoming index, so a key whose values are all tied moves nothing. A
// missing value sorts last in both directions; strings compare by locale,
// numbers by value.
export function sortRows(rows, stack, valueOf) {
  let out = rows;
  for (const entry of stack) {
    const keyed = out.map((p, i) => ({ p, i, v: valueOf(entry.key, p) }));
    keyed.sort((a, b) => {
      if (a.v == null || b.v == null) {
        if (a.v == null && b.v == null) return a.i - b.i;
        return a.v == null ? 1 : -1;
      }
      let c =
        typeof a.v === 'string' || typeof b.v === 'string'
          ? String(a.v).localeCompare(String(b.v))
          : compareAsc(a.v, b.v);
      if (entry.desc) c = -c;
      return c !== 0 ? c : a.i - b.i;
    });
    out = keyed.map((x) => x.p);
  }
  return out;
}

// The one header-sort rule for the sortable tables (the profile tables and the
// Scoreboard): a header on the primary key flips its direction; any other header
// becomes the new primary key, sorted descending first. Earlier entries of the
// stack keep ordering the ties (see sortRows).
export function toggleSortStack(stack, key) {
  const last = stack[stack.length - 1];
  if (last.key === key) return [...stack.slice(0, -1), { key, desc: !last.desc }];
  return [...stack, { key, desc: true }];
}

// {placeholder} fill for catalog copy: the strings catalog's fill.
export const fill = S.fill;

export function roundLabel(n) {
  if (n >= 1) return String(n);
  return n === -2 ? S.builtins.roundLabelKnife : S.builtins.roundLabelWarmup;
}

// The round row of a rounds read, shaped for the panel.
const ROUND_SPEC = {
  number: [0, 'raw'],
  winner: [1, 'str'],
  reason: [2, 'str'],
  durationS: [3, 'num'],
  bombSite: [4, 'str'],
  mvp: [5, 'str'],
  mvpName: [6, 'str'],
  firstKillSteam: [7, 'str'],
  firstKillName: [8, 'str'],
  firstDeathSteam: [9, 'str'],
  firstDeathName: [10, 'str'],
  kills: [11, 'count'],
  startTick: [12, 'num'],
  endTick: [13, 'num'],
};
export function roundOf(r) {
  return rowOf(r, ROUND_SPEC);
}

// DETAIL_HELPERS
export const numOf = asTick;

export function parseStamp(s) {
  const t = String(s || '').trim();
  if (!t) return null;
  const m = /^(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2}:\d{2})(\.\d+)?(?: ([+-]\d{2})(\d{2})(?: UTC)?)?$/.exec(t);
  if (!m) {
    const d = new Date(t);
    return Number.isNaN(d.getTime()) ? null : d;
  }
  const ms = m[3] ? '.' + m[3].slice(1, 4).padEnd(3, '0') : '';
  const off = m[4] ? m[4] + ':' + m[5] : 'Z';
  const d = new Date(m[1] + 'T' + m[2] + ms + off);
  return Number.isNaN(d.getTime()) ? null : d;
}

// The display label of a weapon type (weapontypes.js groups a player's weapons by type, CR-081).
const WEAPON_TYPE_LABEL = Object.freeze({
  pistol: S.match.weaponTypePistol,
  smg: S.match.weaponTypeSmg,
  heavy: S.match.weaponTypeHeavy,
  rifle: S.match.weaponTypeRifle,
  sniper: S.match.weaponTypeSniper,
  other: S.match.weaponTypeOther,
});
export const weaponTypeLabel = (type) => WEAPON_TYPE_LABEL[type] ?? WEAPON_TYPE_LABEL.other;
