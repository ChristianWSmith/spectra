// lib/replay/rowfilter.js — the typed-event filter language, run in the
// frontend over the replay sidecar's rows (rows.json, expanded by
// eventstream.js expandRows). It is the JS mirror of the Go matcher
// store.eventWhere (internal/store/queries.go) for every clause that a
// sidecar row can answer: round range, kinds, player (SteamID / SteamIDs),
// kill role, weapon, distance bounds, headshot and bbox.
//
// Equivalence is golden-tested: src/lib/replay/rowfilter.test.js replays a
// fixed filter matrix over the committed fixture
// frontend/test/fixtures/replay-feed-filter.json. The team cases are checked
// by the Go test internal/integration TestGoldenReplayFeedFilterTeamCases,
// an oracle built from the stored tables (round_player_sides.team against the
// round_economy team↔side map); the rest of the matrix is a frozen pin.
//
// Side reads the match facts meta.json carries (roundSides): the side AT the
// event's round (round_player_sides). Team reads the analysis stream's teams
// block (facts.teams, the TeamSides rows: the team on each side of each round):
// the player's team in the event's round is the team on the side they held
// that round. A side or team filter with no facts throws RowFilterUnsupported,
// and a team filter while the analysis is pending (facts.teams null) throws
// too: never a guess.
//
// Analysis-owned kinds (ANALYSIS_KINDS, the death drops) are not rows.json
// rows. The caller merges them into `rows` from the analysis seam
// (analysisoverlay.js) before filtering. The merged list must be in seq order.
// A kind in neither list throws RowFilterUnsupported.
//
// A weapon_pickup row's membership follows its stored cat (drops.js
// pickupInLayer): an "other" acquisition matches no filter, so the +N rows
// every item_pickup now stores never reach the feed.
//
// Ordering and paging: the rows stream is kept in the store's read order
// (seq, then sub), so the filtered list is already ordered; offset and
// limit slice it the way eventWhere's LIMIT/OFFSET do.

import { pickupInLayer } from './drops.js';
import { inLoops } from '../components/zonefootprint.js';


// ROW_KINDS mirrors sidecar.ReplayRowKinds (internal/sidecar/rows.go). The
// Go fixture test pins this list against the fixture, which carries the
// Go value.
export const ROW_KINDS = [
  'kill', 'damage',
  'grenade', 'grenade_throw', 'grenade_bounce', 'decoy_activated',
  'bomb_plant', 'bomb_defuse', 'bomb_explode', 'bomb_drop', 'bomb_pickup',
  'bomb_plant_begin', 'bomb_plant_abort', 'bomb_defuse_start', 'bomb_defuse_abort',
  'weapon_pickup', 'blind', 'item_land',
  'extinguish', 'start_failed', 'fade_out',
  'round_start', 'round_end',
  'player_connect', 'player_disconnect', 'bot_takeover',
];

// ANALYSIS_KINDS are the kinds the feed reads from the analysis side. Their
// rows come from the analysis seam, not rows.json: TODO(S5) the replay analysis
// stream fills them (keyed by seq, sub) once it carries the death drops.
export const ANALYSIS_KINDS = ['weapon_drop'];

// SCOPED_KINDS mirrors store.heatmapScopedKinds: the kinds the side and team
// keys constrain. Every other kind is unconstrained by them.
const SCOPED_GRENADES = ['grenade', 'grenade_throw', 'grenade_bounce', 'decoy_activated'];
const SCOPED_KINDS = new Set(['kill', 'damage', ...SCOPED_GRENADES]);

// DEFAULT_EVENT_LIMIT mirrors store.DefaultEventLimit: a read with limit <= 0.
export const DEFAULT_EVENT_LIMIT = 50000;

const ROW_KIND_SET = new Set([...ROW_KINDS, ...ANALYSIS_KINDS]);

export class RowFilterUnsupported extends Error {
  constructor(clause) {
    super(`replay row filter cannot answer the ${clause} clause`);
    this.name = 'RowFilterUnsupported';
    this.clause = clause;
  }
}

// scrub drops NUL bytes from a string, as store.scrub does.
function scrub(s) {
  return typeof s === 'string' ? s.replace(/\u0000/g, '') : '';
}

// num reads a bound the way the Go EventFilter does: absent, blank or
// non-numeric values are the unset sentinel 0.
function num(v) {
  const n = Number(v);
  return Number.isFinite(n) ? n : 0;
}

// playerScope mirrors store.playerScope: restricted = a player clause
// applies; ids = the ids it admits (empty + restricted = nobody).
function playerScope(f) {
  const single = scrub(f.steamId);
  let ids = [];
  let restricted = false;
  if (Array.isArray(f.steamIds)) {
    restricted = true;
    ids = f.steamIds.map(scrub).filter((id) => id !== '');
  }
  if (single === '') return { ids, restricted };
  if (!restricted) return { ids: [single], restricted: true };
  return { ids: ids.includes(single) ? [single] : [], restricted: true };
}

// inRect is the bbox predicate for one endpoint. A missing coordinate is SQL
// NULL, which never satisfies BETWEEN, so it reads false here.
// A box with loops (a zone's shape, landmarks.parseZoneLoops) narrows the rect to
// the shape: the point must also lie inside it (inLoops — the radar's even-odd rule).
function inRect(x, y, box) {
  if (x == null || y == null) return false;
  if (!(x >= box.minX && x <= box.maxX && y >= box.minY && y <= box.maxY)) return false;
  return box.loops ? inLoops([x, y], box.loops) : true;
}

// sideIndexOf reads the meta facts the side clause needs and the teams rows the
// team clause needs (facts.teams: [{round, teamOnCT, teamOnT}], null when pending).
export function sideIndexOf(facts) {
  const sideAt = new Map();
  for (const rs of facts.roundSides || []) sideAt.set(`${rs.round}\u0001${rs.steamId}`, rs.side);
  const teamsAt = facts.teams ? new Map() : null;
  for (const t of facts.teams || []) teamsAt.set(t.round, { ct: t.teamOnCT, t: t.teamOnT });
  return { sideAt, teamsAt };
}

// teamOfPlayerIn is the team a player belonged to in a round: the team on the side
// they held that round ('' when either is unknown: never a guess).
function teamOfPlayerIn(index, round, steam) {
  const side = index.sideAt.get(`${round}\u0001${steam}`);
  const sides = index.teamsAt.get(round);
  return side && sides ? sides[side] || '' : '';
}

// endpointScope mirrors store.endpointScopeClause for one endpoint predicate:
// a kill follows the KillRole endpoint (attacker, victim, or either), damage
// the victim, the grenade kinds the thrower, and any other kind passes.
function endpointScope(r, killRole, pred) {
  if (r.kind === 'kill') {
    if (killRole === 'victim') return pred(r.victim);
    if (killRole === 'attacker') return pred(r.attacker);
    return pred(r.attacker) || pred(r.victim);
  }
  if (r.kind === 'damage') return pred(r.victim);
  if (SCOPED_GRENADES.includes(r.kind)) return pred(r.attacker);
  return !SCOPED_KINDS.has(r.kind);
}

// matcherFor compiles a filter into a row predicate, or throws
// RowFilterUnsupported for a clause the rows cannot answer.
function matcherFor(filter, facts) {
  const f = filter || {};

  // side and team act only on the literal ct / t (any other value is no clause).
  const sideValue = scrub(f.side);
  const sideOn = sideValue === 'ct' || sideValue === 't';
  const teamValue = scrub(f.team);
  const teamOn = teamValue === 'ct' || teamValue === 't';
  let index = null;
  if (sideOn || teamOn) {
    if (!facts) throw new RowFilterUnsupported('facts');
    if (teamOn && !facts.teams) throw new RowFilterUnsupported('team');
    index = sideIndexOf(facts);
  }

  const kinds = Array.isArray(f.kinds) ? f.kinds : [];
  for (const k of kinds) {
    if (!ROW_KIND_SET.has(k)) throw new RowFilterUnsupported(`kind ${k}`);
  }
  const kindSet = new Set(kinds);

  const roundFrom = num(f.roundFrom);
  const roundTo = num(f.roundTo);

  const player = playerScope(f);
  const killRole = scrub(f.killRole);
  const weapon = scrub(f.weapon);
  const distMin = num(f.distanceMin);
  const distMax = num(f.distanceMax);
  const headshotOnly = !!f.headshotOnly;
  const box =
    f.bbox && typeof f.bbox === 'object'
      ? {
          minX: num(f.bbox.minX),
          minY: num(f.bbox.minY),
          maxX: num(f.bbox.maxX),
          maxY: num(f.bbox.maxY),
          loops: Array.isArray(f.bbox.loops) && f.bbox.loops.length ? f.bbox.loops : null,
        }
      : null;

  const ids = player.ids;
  const sidePred = (r) => (steam) => index.sideAt.get(`${r.round}\u0001${steam}`) === sideValue;
  const teamPred = (r) => (steam) => teamOfPlayerIn(index, r.round, steam) === teamValue;
  return (r) => {
    // A weapon_pickup row's FILTER membership follows its stored cat
    // (drops.js pickupInLayer): an "other" acquisition (knife, C4,
    // armour) matches no filter, so it never reaches the feed.
    if (!pickupInLayer(r)) return false;
    if (sideOn && !endpointScope(r, scrub(f.killRole), sidePred(r))) return false;
    if (teamOn && !endpointScope(r, scrub(f.killRole), teamPred(r))) return false;
    if (roundFrom !== 0 && !(r.round >= roundFrom)) return false;
    if (roundTo !== 0 && !(r.round <= roundTo)) return false;
    if (kindSet.size > 0 && !kindSet.has(r.kind)) return false;
    if (player.restricted) {
      if (ids.length === 0) return false;
      if (!(ids.includes(r.attacker) || ids.includes(r.victim))) return false;
    }
    // The kill role applies only with a player selected; a role with no
    // player is a no-op (store.eventWhere's sid guard).
    if (ids.length > 0) {
      if (killRole === 'attacker' && r.kind === 'kill' && !ids.includes(r.attacker)) return false;
      if (killRole === 'victim' && r.kind === 'kill' && !ids.includes(r.victim)) return false;
    }
    if (weapon !== '' && r.weapon !== weapon) return false;
    if (distMin > 0 && !(r.distance >= distMin)) return false;
    if (distMax > 0 && !(r.distance <= distMax)) return false;
    if (headshotOnly && !r.headshot) return false;
    if (box) {
      // EITHER endpoint inside the rect: the victim/hit position or the attacker's.
      const hit = inRect(r.posX, r.posY, box);
      const att = inRect(r.attackerPosX, r.attackerPosY, box);
      if (!hit && !att) return false;
    }
    return true;
  };
}

// filterEventRows(rows, filter, {offset, limit}) → the matching rows, in
// stored order, paged. rows is the expanded rows stream (loadRowsStream).
// Throws RowFilterUnsupported when the filter names a clause the rows cannot
// answer; the caller then reads that clause's source instead, never a guess.
export function filterEventRows(rows, filter, { offset = 0, limit = 0, facts = null } = {}) {
  const match = matcherFor(filter, facts);
  const out = [];
  for (const r of rows || []) if (match(r)) out.push(r);
  const from = offset > 0 ? offset : 0;
  const n = limit > 0 ? limit : DEFAULT_EVENT_LIMIT;
  return out.slice(from, from + n);
}
