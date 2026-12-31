// utilitysource.svelte.js — the Utility tab's reads for one match, as progressive slots (the economySource
// shape): the grenade rows, the round spans, the match head, the running round score, the teams, the roster
// and the throw contracts. A subtab composer calls it once at its top level: the Charts read the rounds, the
// names and the side switches, the Log reads all of it. A slot is its empty value until its read lands; the
// panels reserve their space while it loads. Each composer that calls it runs its own reads.
//
//   const src = utilitySource(() => ({ spectra, context }));
//
import { SQL_ROSTER, SQL_TEAMS, SQL_ROUND_SPANS, roundsOf, rosterOf, namesOf, whileCurrent, progressive, reportSlot, tickRateOf } from './helperdefs.js';
import * as S from './strings/index.js';
import { zoneEpoch } from './activezones.svelte.js';
import { throwsByKey, logRowOf } from './throwfacts.js';
import { readDimUnitAsReady } from './builtins/match/panelhelpers.js';

// `grenades` (default true): the grenade-level reads (the rows, the throw contracts, the running score). A composer
// that shows no grenade (the Charts) passes false and reads only the rounds, the names and the side switches.
export function utilitySource(getInputs, { grenades = true } = {}) {
  // The throw log's zones are the stored zone-event linkages (event_zones): one LEFT JOIN per
  // role (throw, det) over the row's own utility seq. A row with no linkage, or a NULL zone
  // (no active zone set, no stored position), reads null and the log draws the dash — the log
  // never resolves a zone itself. The linkage's LABEL and membership are resolved by the
  // statement's re-link against the CURRENT active set, so a zone-set write re-runs these reads
  // (zoneEpoch below): this panel stays mounted across navigation, and its effect does not
  // re-run on being shown again.
  const SQL_UTIL =
    'SELECT u.seq, u.tick, u.throw_tick, u.round, u.thrower, u.thrower_name, u.kind, u.throw_x, u.throw_y, u.det_x, u.det_y, ' +
    'u.damage, u.flash_ms, u.affected, u.site, u.trajectory_ref, ' +
    'tz.zone AS throw_zone, dz.zone AS det_zone ' +
    'FROM utility_events u ' +
    "LEFT JOIN event_zones tz ON tz.match_id = u.match_id AND tz.src = 'utility' AND tz.seq = u.seq AND tz.role = 'throw' " +
    "LEFT JOIN event_zones dz ON dz.match_id = u.match_id AND dz.src = 'utility' AND dz.seq = u.seq AND dz.role = 'det' " +
    'WHERE u.match_id = :match_id ORDER BY u.seq ASC';
  const SQL_MATCH = 'SELECT tick_rate, side_switches FROM matches WHERE id = :match_id';
  // The throw contract: one grenade_throw row per throw (throwfacts.js). Joined onto the log rows by
  // the throw tick, the thrower and the kind. A failed read leaves every chip and position off.
  const SQL_THROWS =
    "SELECT e.tick, e.attacker, e.weapon, CASE WHEN f.seq IS NULL OR NOT json_valid(e.detail_json) THEN e.detail_json ELSE json_patch(e.detail_json, json_object('strength', f.strength, 'dir', f.dir, 'speed', f.speed)) END FROM events e LEFT JOIN throw_facts f ON f.match_id = e.match_id AND f.seq = e.seq WHERE e.match_id = :match_id AND e.kind = 'grenade_throw'";

  // The reads, each its own slot (queryAsReady: untracked, so the frame never waits on them). Each one fills in
  // its part of the view as it lands; until then its part is empty and the panels draw their reserved space.
  let util = $state(null); // the grenade rows, raw; null until they arrive
  let utilFailed = $state(false);
  let rounds = $state(null); // the round spans, raw
  let head = $state(null); // the match's [tick_rate, side_switches] row
  let scoreRows = $state(null); // the stored running round score (match_round_score rows); null until it settles
  let teams = $state(null);
  let roster = $state(null);
  let throwMap = $state(null); // throwKey → the parsed throw contract; null until the read settles
  const players = $derived(roster ? rosterOf(roster) : []);
  // Empty until the data lands: the panels mount with it and reserve their space while it loads.
  const view = $derived({
    rows: util ? util.map(rowOf) : [],
    rounds: rounds ? roundsOf(rounds) : [],
    players,
    names: teams && roster ? namesOf(teams, players) : { ct: S.match.summaryTeam1, t: S.match.summaryTeam2 },
    tickRate: tickRateOf(Number(head?.[0])),
    sideSwitches: head ? Number(head[1]) || 0 : 0,
    roundScores: scoreRows || [],
  });
  // The grenade log is pending until its read settles: its empty state would otherwise read as "no grenades".
  const utilPending = $derived(util === null && !utilFailed);
  // One grenade-log row: the SQL_UTIL columns, the paired throw and the row's stored zones
  // (logRowOf — event_zones roles throw and det, read by the log's SQL).
  function rowOf(r) {
    return logRowOf(r, throwMap);
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneEpoch(); // zone-set change: the log's stored zones are linked against the ACTIVE set,
      // so a write re-runs every read here — the statement re-links on the way (the new set's
      // labels and membership), and the mounted log keeps serving the retired ones otherwise.
      // The EPOCH is the dependency: this panel is never re-shown with a fresh effect, so a
      // re-render alone (a filter, a round scope) re-runs nothing here.
      const { spectra, context } = getInputs();
      const matchId = context.matchId;
      util = null;
      utilFailed = false;
      rounds = null;
      head = null;
      scoreRows = null;
      teams = null;
      roster = null;
      throwMap = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = reportSlot(spectra);
      if (grenades) {
        reads.add('util', () => spectra.queryAsReady(SQL_UTIL), {
          apply: (r) => (util = r.rows),
          fail: (msg, slot) => {
            utilFailed = true;
            failed(msg, slot);
          },
        });
      }
      reads.add('rounds', () => spectra.queryAsReady(SQL_ROUND_SPANS), { apply: (r) => (rounds = r.rows), fail: failed });
      // The stored running round score (match_round_score): the round labels of the log, one match-scope read.
      if (grenades) reads.add('scores', () => readDimUnitAsReady(spectra, 'match_round_score'), { apply: (u) => (scoreRows = u.rows || []), fail: failed });
      reads.add('match', () => spectra.queryAsReady(SQL_MATCH), {
        apply: (r) => {
          head = r.rows[0] || [0, 0];
        },
        fail: failed,
      });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      if (grenades) reads.add('throws', () => spectra.queryAsReady(SQL_THROWS), {
        apply: (r) => (throwMap = throwsByKey(r.rows)),
        fail: failed,
      });
    }),
  );

  return {
    get rows() {
      return view.rows;
    },
    get rounds() {
      return view.rounds;
    },
    get players() {
      return view.players;
    },
    get names() {
      return view.names;
    },
    get tickRate() {
      return view.tickRate;
    },
    get sideSwitches() {
      return view.sideSwitches;
    },
    get roundScores() {
      return view.roundScores;
    },
    get pending() {
      return utilPending;
    },
  };
}
