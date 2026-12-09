// The helpers the Match view's panels carry. The panels are Svelte builtins
// that import these names (spectra/helpers); componentruntime/compile.js's BUILTIN_HELPERS
// registry lists which names a panel may take. Formatting follows lib/fmt.js,
// lib/teams.js and lib/rounds.js (the rules the panels always showed); a
// missing or NULL stored value is a dash, never a zero (ruling 23).
  import { DASH, SQL_ROSTER, SQL_TEAMS, asTick, rowOf, S, fmtMetric, fmtBytes, fmtDate, fmtDuration, metricPresentation, compareAsc, readAsReady, dimKey } from '../../helperdefs.js';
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

// unitAsReady is readAsReady (helperdefs.js), keyed by subject by default.
export function unitAsReady(spectra, name, keyOf = (r) => r.subject) {
  return readAsReady(spectra, name, keyOf);
}

// metricCatalog is the metric catalog (spectra.stateful.listMetrics) as a Map by name, for a panel whose headers read
// a metric's own label (metricHeader). A failed read is an empty Map, so each header falls back to its metric name.
export function metricCatalog(spectra) {
  return spectra.stateful.listMetrics().done.then((s) => {
    const defs = s.state === 'failed' || !s.value ? [] : s.value;
    return new Map(defs.filter((d) => d).map((d) => [d.name, d]));
  });
}

// metricHeader is a metric's width-constrained column header: its short name, else its title, else its name
// (the display criterion short_name || title || name). The header of an unknown metric is its name.
export function metricHeader(def, name) {
  return def ? def.shortName || def.title || def.name || name : name;
}

// matchPres is one subject's cell presentation (metricstate.js metricPresentation):
// the value, the dash, or the state. The read carries rows only when fresh.
// PENDING_UNIT is the unit of a read still in flight: no rows, every cell pending. A panel seeds its unit maps with it,
// so each slot's unit replaces it when the read settles.
export const PENDING_UNIT = Object.freeze({ state: 'pending', error: '', doc: '', rows: [], map: new Map(), pending: true });
export const PENDING_PRES = Object.freeze({ kind: 'pending', title: '', label: S.profiles.p1PendingLabel });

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

// readDimUnitAsReady is unitAsReady partitioned by subject and dim: one metric read for this match, rows keyed by subject and dim.
export function readDimUnitAsReady(spectra, name) {
  return readAsReady(spectra, name, (r) => dimKey(r.subject, r.dim));
}

// dimPres is one (subject, dim) cell's presentation: the value, the dash, or the state.
export function dimPres(u, subject, dim) {
  if (!u || u.pending) return PENDING_PRES;
  const key = dimKey(subject, dim);
  return metricPresentation(u.state, u.map.has(key) ? { value: u.map.get(key) } : null, false);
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

// NODATA_READ and PENDING_READ are the reads of a cell with no stored value and of a cell still in flight.
export const NODATA_READ = Object.freeze({ state: 'nodata', value: null, error: '' });
export const PENDING_READ = Object.freeze({ state: 'pending', value: null, error: '' });

// valueRead is a cell's read of one stored value: no data when it is missing.
export function valueRead(v) {
  return v == null ? NODATA_READ : { state: 'value', value: v, error: '' };
}

// unitRead is one cell of a unit as its read: pending while the unit is in flight, failed with its error,
// else the subject's stored value or no data.
export function unitRead(u, key) {
  if (!u || u.pending || u.state === 'processing') return PENDING_READ;
  if (u.state === 'failed') return { state: 'failed', value: null, error: u.error };
  return u.map.has(key) ? { state: 'value', value: u.map.get(key), error: '' } : NODATA_READ;
}

// metricTitle is a cell's or header's tooltip: its formula (the catalog doc, else the metric name) plus the
// engine's error, after an optional label.
export function metricTitle(u, metric, label = '') {
  const head = label ? label + ': ' : '';
  if (!u) return head + metric;
  return head + (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
}

// markBestFn is the best-mark test of a player list: isBest(metric, steam) for a cell of bestMarks.
export function markBestFn(metrics, players, unitOf, lowerIsBetter) {
  const bests = bestMarks(metrics, players, unitOf, lowerIsBetter);
  return (metric, steam) => isBestMark(bests, metric, unitOf(metric), steam);
}

// bestDimMarks is the best stored value of each (metric, dim) over the rows of the fresh units: the lowest
// where the metric is lower-is-better (a Set of metric names), else the highest. A metric with no unit or
// no finite value has no best.
export function bestDimMarks(metrics, unitOf, lowerIsBetter) {
  const out = new Map();
  for (const metric of metrics) {
    const u = unitOf(metric);
    if (!u || u.state !== 'fresh') continue;
    for (const r of u.rows) {
      if (!r.dim || !Number.isFinite(r.value)) continue;
      const k = metric + '\u0002' + r.dim;
      const cur = out.get(k);
      if (cur === undefined || (lowerIsBetter.has(metric) ? r.value < cur : r.value > cur)) out.set(k, r.value);
    }
  }
  return out;
}

// isBestDim: a (metric, dim) cell's value is the best mark of that pair (a tie marks every tied cell).
export function isBestDim(bests, metric, dim, value) {
  const best = bests.get(metric + '\u0002' + dim);
  return best !== undefined && value === best;
}

// dimNumber is one (subject, dim) cell's stored number, or null when absent or not a number.
export function dimNumber(u, subject, dim) {
  if (!u) return null;
  const v = u.map.get(dimKey(subject, dim));
  return Number.isFinite(v) ? v : null;
}

// scalarOf is a one-row metric read's value as a number: null unless the read is fresh and holds a value.
export function scalarOf(read) {
  const row = read && read.state === 'fresh' ? read.rows[0] : null;
  return row && row.value != null ? Number(row.value) : null;
}

// unitMax is the largest finite stored value of a unit; null when the unit is not fresh or holds no number.
export function unitMax(u) {
  if (u.state !== 'fresh') return null;
  let max = null;
  for (const v of u.map.values()) {
    const n = Number(v);
    if (Number.isFinite(n) && (max == null || n > max)) max = n;
  }
  return max;
}

// sumDims is the sum of the values that are present (not null), or null when none is.
export function sumDims(values) {
  let sum = null;
  for (const v of values) if (v !== null) sum = (sum ?? 0) + v;
  return sum;
}

// weightedRate is the ratio of the totals over the pairs { den, num } with a positive den (a null num counts
// as 0); null when no pair has a positive den.
export function weightedRate(pairs) {
  let num = 0;
  let den = 0;
  for (const p of pairs) {
    if (p.den === null || p.den <= 0) continue;
    den += p.den;
    num += p.num ?? 0;
  }
  return den > 0 ? num / den : null;
}

// valueOrNull is a presentation's value when it is a value, else null.
export function valueOrNull(pres) {
  return pres.kind === 'value' ? pres.value : null;
}
