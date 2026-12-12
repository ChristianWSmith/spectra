// The definitions behind builtinhelpers.js (the one surface a component imports
// from, as 'spectra/helpers'). Builtin modules import from here, not from the barrel,
// so the barrel can re-export them without an import cycle. Nothing here imports a
// built-in or a component.

// The helper functions the Economy and Utility builtins import. They live in
// this one module: a compiled builtin imports the names it uses from here, and
// componentruntime/compile.js's BUILTIN_HELPERS registry lists which names a
// builtin may take (a user component takes none). Each name is the canonical
// function of its module (lib/fmt.js, rounds.js, sideparity.js, teams.js,
// econ.js, nav.js), imported and re-exported here; this module holds no second
// implementation. chatTag comes from fmt.js and is re-exported above. builtinhelpers.test.js pins
// the re-exports.
//
// Rules the builtins keep (AGENTS.md "Builtin conventions"): a missing value is
// a dash, never a zero (ruling 23); a stored value is never recomputed here
// except where the Go read it replaces does the same arithmetic on rows the
// view has already fetched (AGENTS.md "View computation"). The loss-bonus
// reconstruction and the side-flip detection are that second kind: they are
// the Go functions applyLossBonuses and sideFlips (internal/store/analytics.go)
// over the round rows the economy query returns, copied line for line.

// FMT: number and clock formatting. The one implementation is lib/fmt.js:
// the names below are imported from it (the locals the module uses) and
// re-exported (the names a builtin imports from here). DASH is the one dash a
// missing cell shows; fmt.js writes the same character.
import { chatTag, round1, fmtInt, fmt1, fmt2, fmtMoney, fmtMs, fmtClock, fmtZeroDash, tickSeconds, normTickRate, roundClock, chatClock } from './fmt.js';
import { isCounted } from './rounds.js';
import { roundsByNumber } from './replay/landmarks.js';
import { buildHash } from './router.js';
import { playerSideAt, playerTeamClass, sideClassOf, pickPlayer, resolveSide } from './teams.js';
import * as S from './strings/index.js';
import { progressive } from './progressive.js';
import { barRow, bySide, econColumns, econValue, gearLoadout, gearLoadoutLines, isKnife, lossPips, verdictRanks, BUY_CLASSES } from './econ.js';
import { asTick, entryLoopAround, entryLoopSpan, isSteam, openProfile, replayHash } from './nav.js';
import { moneyResetIndexes, pistolRounds, roundEndTick, roundIndexLabel, roundScoreLabel, roundStartTick, scoreThrough, separatorAfter, separatorFlags } from './rounds.js';
import { eraOf, flipIndexes, sideAtRound, sideInEra, startSideFor, teamKeyAt, winnerTeamKey } from './sideparity.js';
import { synthTeamName, teamNames, teamClass, roundCutClasses, scoreline } from './teams.js';
import { roundPlayRange } from './rounds.js';
export { econColumns, econValue, gearLoadout, gearLoadoutLines, verdictRanks, entryLoopAround, entryLoopSpan, eraOf, flipIndexes, isKnife, isSteam, lossPips, moneyResetIndexes, roundEndTick, roundIndexLabel, roundScoreLabel, roundStartTick, scoreThrough, separatorAfter, separatorFlags, sideAtRound, sideInEra, startSideFor, synthTeamName, teamKeyAt, teamNames, teamClass, roundCutClasses, winnerTeamKey, scoreline };
// mapPath is the route of one map's page (#/map/:name), null for a name with
// no valid map id — the map cell of a match row links through it.
export { mapPath } from './maps.js';
export { roundPlayRange };
export { BUY_CLASSES, barRow, bySide, pickPlayer, resolveSide, roundsByNumber, asTick, sideClassOf, playerSideAt, playerTeamClass, round1, fmtInt, fmt1, fmt2, fmtMoney, fmtMs, fmtClock, fmtZeroDash, tickSeconds, normTickRate, roundClock, chatClock, isCounted };
export { DASH, chatTag } from './fmt.js';
// Match routes: the match's route, its tab, and the rounds tab opened at a round.
// matchPath and matchTab are the BACK form: a route without its leading slash, as a
// back= query value carries it (the router reads a slashed hash). A navigation target
// adds the slash itself: spectra.navigate('/' + matchPath(id)).
export function matchPath(matchId) {
  return 'match/' + matchId;
}
export function matchTab(matchId, tab) {
  return matchPath(matchId) + '/' + tab;
}
// The route names the Match rounds sub-tab: without it the Rounds tab reopens the sub-tab last picked.
export function roundsTabHash(matchId, round) {
  return hashOf('/' + matchTab(matchId, 'rounds') + '/rounds', { round });
}
// openReplay navigates to a match's replay with the given route extras (tick, loop,
// follow, back); a missing or empty extra is left out of the route.
export function openReplay(spectra, matchId, { filter, ...extras } = {}) {
  const kept = Object.fromEntries(Object.entries(extras).filter(([, v]) => v != null && v !== ''));
  spectra.navigate(filter ? replayHash(matchId, filter, kept) : hashOf('/replay/' + matchId, kept));
}
// openRoundsTab navigates to a match's rounds tab at a round.
export function openRoundsTab(spectra, matchId, round) {
  spectra.navigate(roundsTabHash(matchId, round));
}
// openUtilityLog navigates to a match's Utility throw log (the log sub-tab) with the grenade
// types it shows (kinds: the checked kinds, e.g. ['he','molotov','incendiary']) and the round it
// asks expanded (round). Both are route query state (?kinds=a,b&round=N): a chart's bar opens the
// log filtered to its grenades, with its round expanded and scrolled into view.
export function openUtilityLog(spectra, matchId, { kinds = [], round = null } = {}) {
  const list = Array.isArray(kinds) ? kinds.filter(Boolean).join(',') : String(kinds || '');
  spectra.navigate(hashOf('/' + matchTab(matchId, 'utility') + '/log', { kinds: list || null, round }));
}
// openEconRoundsTab navigates to a match's economy rounds SUB-TAB at a round,
// with ?round=N — the route state the rounds panel seeds that round's gear
// expansion from (the Economy overview's round buttons deep-link here).
export function openEconRoundsTab(spectra, matchId, round) {
  spectra.navigate(hashOf('/' + matchTab(matchId, 'economy') + '/rounds', { round }));
}
// rowOf shapes one result row (an array of columns) into an object. Each spec entry is
// [column, kind]: 'str' is the text (or '' when absent), 'count' a number (0 when
// absent), 'num' a number (NaN when absent) and 'raw' the column as a Number.
const ROW_KINDS = {
  str: (v) => v || '',
  count: (v) => Number(v) || 0,
  num: (v) => (v == null ? NaN : Number(v)),
  raw: (v) => Number(v),
};
export function rowOf(r, spec) {
  const out = {};
  for (const [key, [col, kind]] of Object.entries(spec)) out[key] = ROW_KINDS[kind](r[col]);
  return out;
}
// groupBy collects a list into a Map from keyOf(item) to the items with that key, in
// list order. Keys keep their first-seen order.
export function groupBy(list, keyOf) {
  const m = new Map();
  for (const item of list) {
    const k = keyOf(item);
    if (!m.has(k)) m.set(k, []);
    m.get(k).push(item);
  }
  return m;
}
// indexBy keys a list of records by one of their fields. A later record with the
// same key replaces an earlier one, as Map does.
export function indexBy(list, key) {
  return new Map(list.map((d) => [d[key], d]));
}
// sideBySteam maps each roster steam id to its side ('' when unknown).
export function sideBySteam(players) {
  return new Map(players.map((p) => [p.steamId, p.side || '']));
}
// roundWinnerName is the team name of a round's winner side ('' when the round
// cannot place it): the match's team name for the side that won that round.
export function roundWinnerName(rounds, sideSwitches, roundNumber, winnerSide, names) {
  const key = winnerTeamKey(rounds, sideSwitches, roundNumber, winnerSide);
  return key ? names[key] : '';
}
// roundWinnerTeam is the winning team's final side (its team colour class key, 'ct' | 't'), '' when
// the round cannot place it.
export function roundWinnerTeam(rounds, sideSwitches, roundNumber, winnerSide) {
  return winnerTeamKey(rounds, sideSwitches, roundNumber, winnerSide) || '';
}
// sideFlips: per row index, whether the side-to-team mapping changed from the
// row before (a player observed on the other side proves the switch).
export function sideFlips(rows, exact) {
  const n = rows.length;
  const flips = new Array(n).fill(false);
  for (let i = 1; i < n; i++) {
    const prev = exact.get(rows[i - 1].round) || new Map();
    const cur = exact.get(rows[i].round) || new Map();
    if (prev.size === 0 || cur.size === 0) continue;
    for (const [sid, ps] of prev) {
      const cs = cur.get(sid);
      if (cs !== undefined && ps !== '' && cs !== '' && ps !== cs) {
        flips[i] = true;
        break;
      }
    }
  }
  return flips;
}
// applyLossBonuses: the bonus a side's team collects by losing each round.
// The per-team loss count steps up after a loss and down after a win, from
// a start of 1 at every half. Sides re-map to teams at each flip.
export function applyLossBonuses(rows, flips) {
  const bonus = (count) => 1400 + 500 * Math.min(count, 4);
  const stepDown = (c) => (c > 0 ? c - 1 : 0);
  const stepUp = (c) => (c < 4 ? c + 1 : 4);
  const counts = [1, 1];
  let flip = false;
  const teamOn = (side) => {
    const ctIsA = !flip;
    if (side === 'ct') return ctIsA ? 0 : 1;
    return ctIsA ? 1 : 0;
  };
  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    if (i < flips.length && flips[i]) {
      flip = !flip;
      counts[0] = 1;
      counts[1] = 1;
    }
    const ct = teamOn('ct');
    const t = teamOn('t');
    r.lossBonusCT = bonus(counts[ct]);
    r.lossBonusT = bonus(counts[t]);
    if (r.winner === 'ct') {
      counts[ct] = stepDown(counts[ct]);
      counts[t] = stepUp(counts[t]);
    } else if (r.winner === 't') {
      counts[t] = stepDown(counts[t]);
      counts[ct] = stepUp(counts[ct]);
    }
  }
  return rows;
}
// buildEconRows shapes the economy query's rows (see ECON_SQL in the
// economy panels) and the round-side samples into the view's economy rows.
export function buildEconRows(ecoRows, sideRows) {
  // The TRUE pistol rounds (rounds.pistolRounds — round 1 + the round the
  // first side flip lands on, derived from the stored side samples; round 1
  // only when the samples cannot say). Stamped per row as `pistolRound`, so
  // every reader (EconCurve's strip buttons, tooltip chip and cell title)
  // shares ONE derivation. The round's buy-class label (x[10]) still rides
  // along as `label`, but no longer decides the flag: an OT round whose
  // teams both bought pistols is not a pistol round.
  const pistol = pistolRounds(
    ecoRows.map((x) => Number(x[0])),
    sideRows,
  );
  // A missing economy number is null (rendered as a dash), never 0.
  const known = (v) => (v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v));
  const rows = ecoRows.map((x) => ({
    round: Number(x[0]),
    winner: x[1] || '',
    equipCT: known(x[2]),
    equipT: known(x[3]),
    moneyCT: known(x[4]),
    moneyT: known(x[5]),
    spentCT: known(x[6]),
    spentT: known(x[7]),
    freePistolCT: known(x[8]),
    freePistolT: known(x[9]),
    label: x[10] || '',
    explanation: x[11] || '',
    ruleVersion: known(x[12]),
    classCT: x[13] || '',
    classWhyCT: x[14] || '',
    classT: x[15] || '',
    classWhyT: x[16] || '',
    pistolRound: pistol.has(Number(x[0])),
    wonCT: x[1] === 'ct',
    wonT: x[1] === 't',
  }));
  const exact = new Map();
  for (const s of sideRows) {
    const round = Number(s[0]);
    if (!exact.has(round)) exact.set(round, new Map());
    exact.get(round).set(s[1], s[2]);
  }
  applyLossBonuses(rows, sideFlips(rows, exact));
  return rows;
}

// hashOf is buildHash over the query's set values: null and '' are left out.
export function hashOf(path, query) {
  return buildHash(path, Object.fromEntries(Object.entries(query).filter(([, v]) => v != null && v !== '')));
}


// Open a match's view.
export function openMatch(spectra, matchId) {
  spectra.navigate('/' + matchPath(matchId));
}

// Open a player's profile (the name link on every builtin that lists players).
export function openPlayer(spectra, steam) {
  openProfile((route) => spectra.navigate(route), steam);
}

// Open the replay following a player. `back` is the tab the panel sits on; the replay
// returns there (the match when it is empty).
export function followPlayer(spectra, matchId, back, steam) {
  openReplay(spectra, matchId, { back: back || matchPath(matchId), follow: steam });
}

// CHAT: a chat line's clock and speaker tag (lib/fmt.js chatClock / chatTag).
// The round prefix is RD (RD12 0:47), and team chat tags the speaker's side.


// The economy of one match, read the way the Economy view reads it: the rounds, the economy rows, the team names,
// the side switches and the winner. The Economy composer loads it for its panels; a panel mounted alone (a
// component preview) loads it itself. Null when there is no match to read.
const SQL_MATCH = 'SELECT score_ct, score_t, side_switches FROM matches WHERE id = :match_id';
export const SQL_ROUND_SPANS = 'SELECT number, winner, start_tick, end_tick FROM rounds WHERE match_id = :match_id ORDER BY number';
const SQL_ECON =
  'SELECT r.number, r.winner, r.equip_ct, r.equip_t, ' +
  'COALESCE(ct.money_sampled_sum, 0), COALESCE(t.money_sampled_sum, 0), ' +
  'COALESCE(ct.spent, 0), COALESCE(t.spent, 0), ' +
  'COALESCE(ct.free_pistol_value, 0), COALESCE(t.free_pistol_value, 0), ' +
  "COALESCE(rc.label, ''), COALESCE(rc.explanation, ''), COALESCE(rc.rule_version, 0), " +
  "COALESCE(rsct.class, ''), COALESCE(rsct.why, ''), COALESCE(rst.class, ''), COALESCE(rst.why, '') " +
  'FROM rounds r ' +
  "LEFT JOIN round_economy ct ON ct.match_id = r.match_id AND ct.round = r.number AND ct.side = 'ct' " +
  "LEFT JOIN round_economy t ON t.match_id = r.match_id AND t.round = r.number AND t.side = 't' " +
  'LEFT JOIN round_classifications rc ON rc.match_id = r.match_id AND rc.round = r.number ' +
  "LEFT JOIN round_side_classes rsct ON rsct.match_id = r.match_id AND rsct.round = r.number AND rsct.side = 'ct' " +
  "LEFT JOIN round_side_classes rst ON rst.match_id = r.match_id AND rst.round = r.number AND rst.side = 't' " +
  'WHERE r.match_id = :match_id ORDER BY r.number ASC';
const SQL_SIDES =
  'SELECT round, steam_id, side FROM round_player_sides WHERE match_id = :match_id ORDER BY round ASC, steam_id ASC';
export const SQL_TEAMS = 'SELECT side, name FROM teams WHERE match_id = :match_id';
export const SQL_ROSTER =
  'SELECT ps.steam_id, p.name, p.side, ps.score FROM player_stats ps ' +
  'JOIN players p ON p.match_id = ps.match_id AND p.steam_id = ps.steam_id ' +
  'WHERE ps.match_id = :match_id AND p.is_bot = 0 ' +
  'ORDER BY (SELECT COUNT(*) FROM events e WHERE e.match_id = ps.match_id AND e.kind = \'kill\' ' +
  'AND e.attacker = ps.steam_id AND e.attacker <> e.victim AND NOT EXISTS (SELECT 1 FROM round_player_sides a ' +
  'JOIN round_player_sides v ON v.match_id = a.match_id AND v.round = a.round AND v.steam_id = e.victim ' +
  'WHERE a.match_id = e.match_id AND a.round = e.round AND a.steam_id = e.attacker AND a.side = v.side)) DESC, p.name ASC';

// The shapers a match frame's reads share: the round objects of a rounds read,
// the roster of a roster read, the team names of a teams read over that roster,
// and one integer of a match read (side switches, by column).
export function roundsOf(rows) {
  return rows.map((r) => ({ number: Number(r[0]), winner: r[1] || '', startTick: Number(r[2]), endTick: Number(r[3]) }));
}
export function rosterOf(rows) {
  return rows.map((r) => ({ steamId: r[0], name: r[1], side: r[2] }));
}
export function namesOf(teamRows, players) {
  const clan = new Map(teamRows.map((t) => [t[0], t[1]]));
  return teamNames({ ctName: clan.get('ct') || '', tName: clan.get('t') || '', players });
}
export function sideSwitchesOf(res, col = 0) {
  return Number((res.rows[0] || [])[col]) || 0;
}

// economyReads is the economy of one match as progressive slots (lib/progressive.js). The six queries are
// read at once, untracked (queryAsReady: the panel draws at once and each piece fills in); rows wait on the
// round economy and the side list, and names on the roster and the teams. Each settled piece is handed to
// apply(field, value) as it arrives: rows, rounds, names, sideSwitches, matchWinner. A failed read is
// fail(message, slot), and the other pieces carry on.
export function economyReads(spectra, matchId, { isCurrent = () => true, errText: textOf, apply, fail }) {
  const reads = progressive({ isCurrent, errText: textOf });
  const Q = {
    match: spectra.queryAsReady(SQL_MATCH),
    roundRows: spectra.queryAsReady(SQL_ROUND_SPANS),
    ecoRows: spectra.queryAsReady(SQL_ECON),
    sideRows: spectra.queryAsReady(SQL_SIDES),
    teamRows: spectra.queryAsReady(SQL_TEAMS),
    roster: spectra.queryAsReady(SQL_ROSTER),
  };
  const on = (field) => (value) => apply(field, value);
  const failed = (msg, slot) => fail?.(msg, slot);
  reads.add('match', () => Q.match, {
    apply: (m) => {
      const head = m.rows[0] || [0, 0, 0];
      const scoreCT = Number(head[0]) || 0;
      const scoreT = Number(head[1]) || 0;
      apply('sideSwitches', Number(head[2]) || 0);
      apply('matchWinner', scoreCT === scoreT ? '' : scoreCT > scoreT ? 'ct' : 't');
    },
    fail: failed,
  });
  reads.add('rounds', () => Q.roundRows, { apply: (r) => apply('rounds', roundsOf(r.rows)), fail: failed });
  const eco = reads.add('econ', () => Q.ecoRows, { fail: failed });
  reads.add('rows', (ecoRes) => Q.sideRows.then((sides) => buildEconRows(ecoRes.rows, sides.rows)), {
    after: eco,
    apply: on('rows'),
    fail: failed,
  });
  const roster = reads.add('roster', () => Q.roster, { fail: failed });
  // The two lists the derived pieces read: their own slots carry a failure (a piece that is never chained
  // to still reports it).
  reads.add('sides', () => Q.sideRows, { fail: failed });
  reads.add('teams', () => Q.teamRows, { fail: failed });
  reads.add('names', (rosterRes) => Q.teamRows.then((teams) => namesOf(teams.rows, rosterOf(rosterRes.rows))), {
    after: roster,
    apply: on('names'),
    fail: failed,
  });
  return reads;
}

// Re-exports for the built-ins: a built-in takes every app helper it uses from this module.
export { compareAsc, sortRows, toggleSortStack } from './sortstate.js';
export { teamBlocks } from './teams.js';
export { bestMarks, isBestMark, markBestFn, bestDimMarks, isBestDim } from './bestmarks.js';
export { latestOnly, loadForMatch, loadThen, whileCurrent } from './current.js';
export { progressive } from './progressive.js';
export { errText } from './services.js';
export { listedPlayers } from './players.js';
export { matchKey, mapKey, matchRecord, playerKey, remember, seed } from './viewstate.svelte.js';
export { DEFAULT_CARDS, composedSequence, inSequence, isRawId, rawItems, sigmaOf } from './metricorder.js';
export { cellValue, liveMetricState, metricPresentation, metricStateTitle, metricStateWord } from './metricstate.js';
export { liveMetrics } from './metricslive.svelte.js';
export { economySource } from './economysource.svelte.js';
export { iconURL } from './replay/icons.js';
export { liveIconManifest } from './iconmanifest.svelte.js';
export { fmtBytes, fmtDate, fmtDuration, fmtMetric, fmtPatch, fmtPercent, plural } from './fmt.js';
export { CONTROL_SELECTOR, openRow } from './keys.js';
// Expandable-row tables: THE one-at-a-time rule over the host's own open-row
// array (rowexpand.js holds the documented pattern).
export { toggleExpanded, seedExpanded } from './rowexpand.js';
export { HEAT_CORE_KINDS, HEAT_GRENADE_DET_KINDS, HEAT_GRENADE_THROW_KINDS, heatKindLabel, heatRegionFilter, heatRegionTakesBBox, utilKindLabel } from './heatkinds.js';
export { DEATH_STOPS, HEAT_STOPS, rampCss, signedRampCss } from './heatramp.js';
export { loadMapPack } from './components/mapxform.js';
// zoneOf reads the zone stored on an event row's linkage (event_zones: resolved
// against the map's ACTIVE zone set when the match was analyzed, never at read
// time). It takes the row itself — the position it names is already the one the
// row draws — and returns the zone label, or null for the honest unknown (no
// active zone set, or no stored position for that party). `field` names which
// linkage on the row to read: the default "zone" is the row's own, and a
// kill-shaped row also carries "attackerZone" and "victimZone" (the killer and
// victim zone columns). It never resolves geometry; the caller draws the dash
// and never a guess.
export function zoneOf(event, field = 'zone') {
  const zone = event && typeof event[field] === 'string' ? event[field] : '';
  return zone ? zone : null;
}
export { zoneOutlines } from './components/zonefootprint.js';
export { loadActiveZoneMeta } from './activezones.svelte.js';
export { runWork } from './workstate.svelte.js';
export { LAST_TICK, entryLoopSpanAround } from './nav.js';
export { KILL_TAG_DIST_DEF, KILL_TAG_KIND_TITLES } from './definitions.js';
export { MATCH_TABS, matchTabSlug } from './router.js';
export { S };
// Spec formatters (DESIGN 7.9). The money, count, adr, ms and duration names are the fmt.js
// functions (lib/fmt.js owns those formats); the rest are specformat.js's. A missing value is the dash.
export { fmtMoney as money, fmtInt as count, fmtInt as adr, fmtMs as ms, fmtClock as duration } from './fmt.js';
export { rate, ratio, perRound, angle, delta, date } from './specformat.js';
// Value-cell states (displaystate.js, DESIGN 7.3). cellText is not re-exported here: panelhelpers.js already exports a cellText.
export { cellState } from './displaystate.js';

// ---- shared helpers (wave 1) ------------------------------------------------

// The default tick rate (CS2's fixed simulation rate), used where a match has no stored one.
export const DEFAULT_TICK_RATE = 64;

// tickRateOf is a match's stored tick rate, or the default when the stored one is not positive.
export function tickRateOf(v) {
  return v > 0 ? v : DEFAULT_TICK_RATE;
}

// dimKey is the map key of one (subject, dim) pair.
export function dimKey(subject, dim) {
  return subject + '\u0001' + dim;
}

// PENDING_PRES is the presentation of a cell still in flight (the pending marker).
export const PENDING_PRES = Object.freeze({ kind: 'pending', title: '', label: S.profiles.p1PendingLabel });

// NODATA_READ is the read of a cell with no stored value (the yellow no-data dot).
export const NODATA_READ = Object.freeze({ state: 'nodata', value: null, error: '' });

// readAsReady is one metric read as a unit for a progressive slot: its state, error, doc, value, rows and
// the map of each row's value by keyOf(row) (default: its subject). Read untracked, so the read does not
// hold the frame. It always resolves: a failed read is a unit in state 'failed'.
export function readAsReady(spectra, name, keyOf = (r) => r.subject) {
  return new Promise((resolve) =>
    spectra.readMetricsAsReady([name], (_, m) => {
      const map = new Map();
      for (const r of m.rows) map.set(keyOf(r), r.value);
      resolve({ state: m.state, error: m.error || '', doc: m.doc || '', value: m.value, rows: m.rows, map });
    }),
  );
}

// settledValue is a stateful read's settled value; a failed slot rejects with its cause.
export function settledValue(slot) {
  return slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
}

// reportSlot is a progressive slot's fail handler: the failure goes to the frame's banner.
export function reportSlot(spectra) {
  return (_, slot) => spectra.report(slot.cause);
}

// sortedRoster is a roster read as player rows ({ steam, name, side }): CT, then T, then anyone with no
// side; within a side, by name.
export function sortedRoster(rows) {
  const rank = (s) => (s === 'ct' ? 0 : s === 't' ? 1 : 2);
  const players = rosterOf(rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
  players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return players;
}

// toList is a value as a list: an array as it is, a single value as a one-item list, nothing as [].
export function toList(v) {
  return Array.isArray(v) ? v : v ? [v] : [];
}

// parseJsonArray is the JSON array a string holds; anything else (not a string, not JSON, not an array) is [].
export function parseJsonArray(raw) {
  if (typeof raw !== 'string' || raw === '') return [];
  try {
    const v = JSON.parse(raw);
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
}

// toggleIn adds an item to a list when it is absent and removes it when present; a new list either way.
export function toggleIn(list, item) {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

// filterSummary is the closed state's wording for a checkbox filter: allText when every option is checked,
// noneText (default allText) when none is, else the checked options' names in option order.
export function filterSummary(options, checked, allText, noneText = allText) {
  const on = options.filter((o) => checked.includes(o));
  if (on.length === options.length) return allText;
  if (on.length === 0) return noneText;
  return on.join(', ');
}

// replayAround opens a match's replay at a tick, looped around the entry at that tick, following a player
// and returning to back.
export function replayAround(spectra, matchId, tick, tickRate, { follow, back } = {}) {
  openReplay(spectra, matchId, { tick, loop: entryLoopAround(tick, tickRate), follow: follow || undefined, back });
}

// ---- wave 1 re-exports: the pure helpers of the lib modules ------------------
export { rollingMean, positiveMax, percentOfMax, zipLongest, runsBy, nullableRatio, nullableSum, sumDims, weightedRate } from './series.js';
export { linePath, xOf, yOf } from './chartgeom.js';
export { ringSlices } from './rings.js';
export { sqrtShade } from './heatramp.js';
export { verdictOutcome, rolesByTeam } from './econ.js';
export { matchWinnerKey } from './sideparity.js';
export { cutClassesOf } from './teams.js';
export { withSubHash } from './nav.js';
export { throwsByKey, kindMix } from './throwfacts.js';
export { onceReporter } from './progressive.js';
export { signedFmt1, diffTone, pairDiff, displayScale, escapeHtml, fmtDisplayValue, ringPres } from './fmt.js';
