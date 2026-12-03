<script>
  import { SQL_ROSTER, SQL_TEAMS, SQL_ROUND_SPANS, roundsOf, rosterOf, namesOf, whileCurrent, progressive, S } from 'spectra/helpers';
  const SQL_UTIL =
    'SELECT seq, tick, throw_tick, round, thrower, thrower_name, kind, throw_x, throw_y, det_x, det_y, ' +
    'damage, flash_ms, affected, site, trajectory_ref FROM utility_events WHERE match_id = :match_id ORDER BY seq ASC';
  const SQL_MATCH = 'SELECT tick_rate, side_switches FROM matches WHERE id = :match_id';

  // Utility view: the grenades, rounds, roster and match facts, loaded once. The
  // log and the two bar charts mount with this frame's context and the same data;
  // the charts get the rows the filters leave.
  // `sub` (owner ruling R-SUB, the Match Utility tab's sub-tab): the one panel to show, 'log',
  // 'charts' (the damage and blind-time charts together) or 'summary'. Null shows all of them.
  let { spectra, context, back = '', loopSecs = 5, filters = null, onfilters = null, sub = null } = $props();
  const UTIL_SQL = SQL_UTIL;
  const ROUNDS_SQL = SQL_ROUND_SPANS;
  const MATCH_SQL = SQL_MATCH;
  const TEAMS_SQL = SQL_TEAMS;
  const ROSTER_SQL = SQL_ROSTER;

  // The kinds the kind multi-select leaves out: a list; [] (the default) leaves none out, so every kind
  // is checked and shown. A single kind held as a string reads as a one-kind list.
  function kindList(v) {
    return Array.isArray(v) ? v : v ? [v] : [];
  }

  // The reads, each its own slot (queryAsReady: untracked, so the frame never waits on them). Each one fills in
  // its part of the view as it lands; until then its part is empty and the panels draw their reserved space.
  let util = $state(null); // the grenade rows, raw; null until they arrive
  let utilFailed = $state(false);
  let rounds = $state(null); // the round spans, raw
  let head = $state(null); // the match's [tick_rate, side_switches] row
  let teams = $state(null);
  let roster = $state(null);
  const players = $derived(roster ? rosterOf(roster) : []);
  // Empty until the data lands: the panels mount with it and reserve their space while it loads.
  const view = $derived({
    rows: util ? util.map(utilRow) : [],
    rounds: rounds ? roundsOf(rounds) : [],
    players,
    names: teams && roster ? namesOf(teams, players) : { ct: S.match.summaryTeam1, t: S.match.summaryTeam2 },
    tickRate: head && Number(head[0]) > 0 ? Number(head[0]) : 64,
    sideSwitches: head ? Number(head[1]) || 0 : 0,
  });
  // The grenade log is pending until its read settles: its empty state would otherwise read as "no grenades".
  const utilPending = $derived(util === null && !utilFailed);
  // The filters are seeded from the Match view's remembered copy once, at mount;
  // after that the panel owns them (setFilt writes back through onfilters).
  // The seed is read once, at init: seedFilters is called from the initial value and never again.
  function seedFilters() {
    return {
      kindOff: kindList(filters && filters.kindOff),
      throwerF: (filters && filters.throwerF) || '',
      roundSel: (filters && filters.roundSel) || '',
    };
  }
  let filt = $state(seedFilters());

  function setFilt(next) {
    filt = next;
    if (onfilters) onfilters(next);
  }

  // One grenade-log row, from the UTIL_SQL columns.
  function utilRow(r) {
    return {
      seq: r[0],
      tick: Number(r[1]) || 0,
      throwTick: Number(r[2]) || 0,
      round: Number(r[3]) || 0,
      thrower: r[4] || '',
      throwerName: r[5] || '',
      kind: r[6] || '',
      throwX: r[7] == null ? null : Number(r[7]),
      throwY: r[8] == null ? null : Number(r[8]),
      damage: Number(r[11]) || 0,
      flashMsTotal: Number(r[12]) || 0,
      affected: r[13] || '',
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      util = null;
      utilFailed = false;
      rounds = null;
      head = null;
      teams = null;
      roster = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('util', () => spectra.queryAsReady(UTIL_SQL), {
        apply: (r) => (util = r.rows),
        fail: (_, slot) => {
          utilFailed = true;
          spectra.report(slot.cause);
        },
      });
      reads.add('rounds', () => spectra.queryAsReady(ROUNDS_SQL), { apply: (r) => (rounds = r.rows), fail: failed });
      reads.add('match', () => spectra.queryAsReady(MATCH_SQL), { apply: (r) => (head = r.rows[0] || [0, 0]), fail: failed });
      reads.add('teams', () => spectra.queryAsReady(TEAMS_SQL), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('roster', () => spectra.queryAsReady(ROSTER_SQL), { apply: (r) => (roster = r.rows), fail: failed });
    }),
  );

  // The throws the kind and thrower filters leave: what the two charts draw.
  const filtered = $derived(
    view.rows.filter((r) => !filt.kindOff.includes(r.kind) && (filt.throwerF === '' || r.thrower === filt.throwerF)),
  );
</script>

<div class="view util-view tab-root">
  {#if sub === null || sub === 'summary'}
    <spectra.Child name="match-utility-summary" props={{ back }} />
  {/if}
  {#if sub === null || sub === 'charts'}
    <div class="util-summary">
      <spectra.Child
        name="match-utility-damage"
        props={{
          measure: 'damage',
          rows: filtered,
          rounds: view.rounds,
          players: view.players,
          names: view.names,
          sideSwitches: view.sideSwitches,
          pending: utilPending,
        }}
      />
      <spectra.Child
        name="match-utility-blind"
        props={{
          measure: 'blind',
          rows: filtered,
          rounds: view.rounds,
          players: view.players,
          names: view.names,
          sideSwitches: view.sideSwitches,
          pending: utilPending,
        }}
      />
    </div>
  {/if}
  {#if sub === null || sub === 'log'}
    <spectra.Child
      name="match-utility-log"
      props={{
        rows: view.rows,
        rounds: view.rounds,
        players: view.players,
        names: view.names,
        sideSwitches: view.sideSwitches,
        tickRate: view.tickRate,
        loopSecs,
        back,
        filt,
        setFilt,
        pending: utilPending,
      }}
    />
  {/if}
</div>
