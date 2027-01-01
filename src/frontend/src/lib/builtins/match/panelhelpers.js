// The helpers the Match view's panels carry. The panels are Svelte builtins
// that import these names (spectra/helpers); componentruntime/compile.js's BUILTIN_HELPERS
// registry lists which names a panel may take. Formatting follows lib/fmt.js,
// lib/teams.js and lib/rounds.js (the rules the panels always showed); a
// missing or NULL stored value is a dash, never a zero (ruling 23).
  import { DASH, SQL_ROSTER, SQL_TEAMS, asTick, rowOf, S, fmtMetric, fmtBytes, fmtDate, fmtDuration, metricPresentation, compareAsc, readAsReady, dimKey, PENDING_PRES, NODATA_READ } from '../../helperdefs.js';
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
// The round's kill rows, with each killer's and victim's zone: the stored
// zone-event linkages (event_zones), one LEFT JOIN per role over the row's own
// event seq — the same shape as the throw log's throw/det zones (Utility.svelte).
// A kill with no linkage (no active zone set, no stored position) reads NULL and
// the cell draws the dash; the statement never resolves a zone itself.
export const SQL_ROUND_KILLS =
  "SELECT e.id, e.tick, e.attacker, COALESCE(ap.name, ''), e.victim, COALESCE(vp.name, ''), e.weapon, " +
  'e.headshot, e.wallbang, e.noscope, e.through_smoke, e.attacker_blind, e.assisted_flash, ' +
  'az.zone, vz.zone ' +
  'FROM events e ' +
  'LEFT JOIN players ap ON ap.match_id = e.match_id AND ap.steam_id = e.attacker ' +
  'LEFT JOIN players vp ON vp.match_id = e.match_id AND vp.steam_id = e.victim ' +
  "LEFT JOIN event_zones az ON az.match_id = e.match_id AND az.src = 'event' AND az.seq = e.seq AND az.role = 'attacker' " +
  "LEFT JOIN event_zones vz ON vz.match_id = e.match_id AND vz.src = 'event' AND vz.seq = e.seq AND vz.role = 'victim' " +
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
// The match's regulation length (mp_maxrounds): null when the demo did not carry it. The round
// separators need it; nothing is assumed (rounds.js separatorFlags draws none for null).
export const SQL_MATCH_MAX_ROUNDS = 'SELECT mp_maxrounds FROM matches WHERE id = :match_id';
export function maxRoundsOf(res) {
  const v = Number((res.rows[0] || [])[0]);
  return Number.isInteger(v) && v > 0 ? v : null;
}
// The stored team scores of a match: score_ct and score_t, one row.
export const SQL_MATCH_SCORES = 'SELECT score_ct, score_t FROM matches WHERE id = :match_id';
// SQL_ROUNDS is the Rounds tab's row read. It carries NO duration: the round
// span is the store's one rule (internal/store/queries.go roundRowSelect —
// the freeze end to the tick before the next round's start, freeze excluded,
// never from win_tick, which is the tick the round was WON), served by
// getRounds, and the tab joins it onto
// these rows by round number. It carries NO kill count either: the Kills column
// is the round-grain metric round_counted_kills (the CREDITED count of
// kill_credit), read by the panel through the metric read — a count is a
// statistic, so it is a metric and never a subquery of a view's SQL.
// Every other column here is display data the canonical read does not shape
// for the panel.
export const SQL_ROUNDS =
  "SELECT r.number, r.winner, r.reason, r.bomb_site, r.mvp, COALESCE(mp.name, ''), " +
  "COALESCE(re.first_kill_steam, ''), COALESCE(fp.name, ''), COALESCE(re.first_death_steam, ''), COALESCE(dp.name, ''), " +
  'r.start_tick, r.win_tick, r.winner_team FROM rounds r ' +
  "LEFT JOIN round_entries re ON re.match_id = r.match_id AND re.round = r.number " +
  "LEFT JOIN players mp ON mp.match_id = r.match_id AND r.mvp <> '' AND mp.steam_id = r.mvp " +
  "LEFT JOIN players fp ON fp.match_id = r.match_id AND re.first_kill_steam <> '' AND fp.steam_id = re.first_kill_steam " +
  "LEFT JOIN players dp ON dp.match_id = r.match_id AND re.first_death_steam <> '' AND dp.steam_id = re.first_death_steam " +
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

// columnHeader is a table column's header: its literal label when the column has one, else its metric's
// header (metricHeader) once the catalog has landed, else empty.
export function columnHeader(catalog, c) {
  return c.label != null ? c.label : catalog ? metricHeader(catalog.get(c.metric), c.metric) : '';
}

// matchPres is one subject's cell presentation (metricstate.js metricPresentation):
// the value, the dash, or the state. The read carries rows only when fresh.
// PENDING_UNIT is the unit of a read still in flight: no rows, every cell pending. A panel seeds its unit maps with it,
// so each slot's unit replaces it when the read settles.
export const PENDING_UNIT = Object.freeze({ state: 'pending', error: '', doc: '', rows: [], map: new Map(), pending: true });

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


// readDimUnitAsReady is unitAsReady partitioned by subject and dim: one metric read for this match, rows keyed by subject and dim.
export function readDimUnitAsReady(spectra, name) {
  return readAsReady(spectra, name, (r) => dimKey(r.subject, r.dim));
}

// zoneUnit is readDimUnitAsReady's unit shape built from a zone-value read's
// rows (zonevalues.go ZoneValue: {subject, dim, value}) instead of a stored
// metric read — the SAME unit vocabulary (state, rows, and the (subject, dim)
// map), so dimPres and ZonesRadar's labels read either source unchanged. The
// server admitted the rows, so a settled zone read is always 'fresh'; a NULL
// fold rides as null and formats to the dash (fmtMetric's non-finite rule),
// and a dim no row names is the nodata dash — never a fabricated zero.
export function zoneUnit(rows) {
  const list = Array.isArray(rows) ? rows : [];
  const map = new Map();
  for (const r of list) map.set(dimKey(r.subject, r.dim), r.value);
  return { state: 'fresh', error: '', doc: '', value: null, rows: list, map };
}

// zoneRasterName is the default filename the zone radar's save dialog opens on: "zones-" + the map (or
// "map" when the map is unknown) + today's date, as a PNG.
export function zoneRasterName(mapName) {
  const d = new Date();
  const stamp = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  return `zones-${mapName || 'map'}-${stamp}.png`;
}

// dimPres is one (subject, dim) cell's presentation: matchPres over the (subject, dim) key.
export function dimPres(u, subject, dim) {
  return matchPres(u, dimKey(subject, dim));
}





// {placeholder} fill for catalog copy: the strings catalog's fill.
export const fill = S.fill;

// The round row of a rounds read, shaped for the panel (SQL_ROUNDS' columns;
// durationS is joined on from getRounds by the panel, see SQL_ROUNDS).
const ROUND_SPEC = {
  number: [0, 'raw'],
  winner: [1, 'str'],
  reason: [2, 'str'],
  bombSite: [3, 'str'],
  mvp: [4, 'str'],
  mvpName: [5, 'str'],
  firstKillSteam: [6, 'str'],
  firstKillName: [7, 'str'],
  firstDeathSteam: [8, 'str'],
  firstDeathName: [9, 'str'],
  startTick: [10, 'num'],
  winTick: [11, 'num'],
  winnerTeam: [12, 'str'],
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

// PENDING_READ is the read of a cell still in flight.
export const PENDING_READ = Object.freeze({ state: 'pending', value: null, error: '' });

// valueRead is a cell's read of one stored value: no data when it is missing.
export function valueRead(v) {
  return v == null ? NODATA_READ : { state: 'value', value: v, error: '' };
}

// unitRead is one cell of a unit as its read, through THE presentation
// (metricstate.js metricPresentation — the one state ladder): pending while the
// unit is in flight or owed (processing, or behind with no stored row — the
// grey dot, never the yellow no-data dot), failed with its error, else the
// subject's stored value or the no-data read. The read keeps the error text the
// presentation never carries.
export function unitRead(u, key) {
  if (!u || u.pending) return PENDING_READ;
  const row = u.map && u.map.has(key) ? { value: u.map.get(key) } : null;
  const p = metricPresentation(u.state, row, false);
  if (p.kind === 'value') return { state: 'value', value: p.value, error: '' };
  if (p.kind === 'nodata') return NODATA_READ;
  if (p.kind === 'pending') return PENDING_READ;
  return { state: p.state, value: null, error: u.error };
}

// metricTitle is a cell's or header's tooltip: its formula (the catalog doc, else the metric name) plus the
// engine's error, after an optional label.
export function metricTitle(u, metric, label = '') {
  const head = label ? label + ': ' : '';
  if (!u) return head + metric;
  return head + (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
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



// valueOrNull is a presentation's value when it is a value, else null.
export function valueOrNull(pres) {
  return pres.kind === 'value' ? pres.value : null;
}
