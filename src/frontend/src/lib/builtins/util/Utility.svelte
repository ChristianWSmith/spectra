<script>
  import { SQL_ROSTER, SQL_TEAMS, SQL_ROUND_SPANS, roundsOf, rosterOf, namesOf, whileCurrent, progressive, toggleExpanded, seedExpanded, S, loadMapPack, zoneAt, parseThrow, throwKey, utilKindOfWeapon } from 'spectra/helpers';
  const SQL_UTIL =
    'SELECT seq, tick, throw_tick, round, thrower, thrower_name, kind, throw_x, throw_y, det_x, det_y, ' +
    'damage, flash_ms, affected, site, trajectory_ref, ' +
    "(SELECT json_extract(e.detail_json, '$.z') FROM events e WHERE e.match_id = utility_events.match_id " +
    "AND e.kind = 'grenade' AND e.tick = utility_events.tick AND e.attacker = utility_events.thrower " +
    'ORDER BY (e.pos_x IS utility_events.det_x AND e.pos_y IS utility_events.det_y) DESC LIMIT 1) AS det_z ' +
    'FROM utility_events WHERE match_id = :match_id ORDER BY seq ASC';
  const SQL_MATCH = 'SELECT tick_rate, side_switches, map FROM matches WHERE id = :match_id';
  // The throw contract: one grenade_throw row per throw (throwfacts.js). Joined onto the log rows by
  // the throw tick, the thrower and the kind. A failed read leaves every chip and position off.
  const SQL_THROWS =
    "SELECT tick, attacker, weapon, detail_json FROM events WHERE match_id = :match_id AND kind = 'grenade_throw'";

  // Utility view: the grenades, rounds, roster and match facts, loaded once. The
  // log mounts with this frame's context and the same data; the three bar charts read their stored
  // match metrics, so the filters leave them alone.
  // `sub` (owner ruling R-SUB, the Match Utility tab's sub-tab): the one panel to show, 'log',
  // 'charts' (the three bar charts together) or 'summary'. Null shows all of them.
  // expandRound / kinds: the route's request from a chart's bar (?round=N&kinds=a,b, openUtilityLog): the
  // round the log expands and scrolls to, and the grenade types it shows. Both belong to the log sub-tab.
  let { spectra, context, back = '', filters = null, onfilters = null, sub = null, expandRound = null, kinds = null } = $props();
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
  let throwMap = $state(null); // throwKey → the parsed throw contract; null until the read settles
  let mapName = $state(''); // the match's map; its pack's zones name the positions
  let pack = $state(null); // the map pack (loadMapPack), null until it loads
  const players = $derived(roster ? rosterOf(roster) : []);
  // Empty until the data lands: the panels mount with it and reserve their space while it loads.
  const view = $derived({
    rows: util ? util.map(rowOf) : [],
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

  // One grenade-log row: the UTIL_SQL columns, the paired throw's contract and the zone names of
  // the throw and the detonation (null until the map pack is in, or where the position is unknown).
  function rowOf(r) {
    const row = utilRow(r);
    const t = throwMap && row.throwTick > 0 ? throwMap.get(throwKey(row.throwTick, row.thrower, row.kind)) || null : null;
    const meta = pack && pack.meta;
    const tp = t && t.pos;
    return {
      ...row,
      throw: t,
      throwZone: meta ? (tp ? zoneAt(meta, tp[0], tp[1], tp[2]) : zoneAt(meta, row.throwX, row.throwY, null)) : null,
      detZone: meta ? zoneAt(meta, row.detX, row.detY, row.detZ) : null,
    };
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
      detX: r[9] == null ? null : Number(r[9]),
      detY: r[10] == null ? null : Number(r[10]),
      detZ: r[16] == null ? null : Number(r[16]),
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
      throwMap = null;
      mapName = '';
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
      reads.add('match', () => spectra.queryAsReady(MATCH_SQL), {
        apply: (r) => {
          head = r.rows[0] || [0, 0, ''];
          mapName = head[2] || '';
        },
        fail: failed,
      });
      reads.add('teams', () => spectra.queryAsReady(TEAMS_SQL), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('roster', () => spectra.queryAsReady(ROSTER_SQL), { apply: (r) => (roster = r.rows), fail: failed });
      reads.add('throws', () => spectra.queryAsReady(SQL_THROWS), {
        apply: (r) => {
          const m = new Map();
          for (const row of r.rows || []) {
            const key = throwKey(row[0], row[1], utilKindOfWeapon(row[2]));
            if (!m.has(key)) m.set(key, parseThrow(row[3]));
          }
          throwMap = m;
        },
        fail: failed,
      });
    }),
  );

  // The map pack is loaded for the match's map (as HeatmapCard does); it names the zones.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const m = mapName;
      pack = null;
      if (!m) return;
      loadMapPack(m).then((p) => {
        if (isCurrent()) pack = p;
      });
    }),
  );

  // The log's expanded rounds (rowexpand.js; several may be open). Kept here, not in the
  // log, so an open round survives the log being hidden and shown again.
  let open = $state([]);
  const toggleRound = (round) => {
    open = toggleExpanded(open, round, { multiple: true });
  };
  // The focus request: the round a route asked for, scrolled into view once per request.
  let focus = $state(null);

  // The route's request (openUtilityLog): the kinds it names are the kinds the log shows, the thrower
  // filter is cleared so the round's throws really show, and the round it names is expanded and
  // scrolled to. Applied ONCE per request, on the log sub-tab, once the rows are in. The request is this
  // instance's own filter (no onfilters write): the shared record keeps the user's filter, so the charts
  // are not filtered by a link's preset. A user's own filter or collapse stands after. kinds is a comma
  // list in the URL. With no request, the applied key is forgotten, so the same link applies again.
  const requestKinds = $derived(
    typeof kinds === 'string' ? kinds.split(',').filter(Boolean) : Array.isArray(kinds) ? kinds : [],
  );
  const requestRound = $derived(expandRound == null || expandRound === '' ? null : Number(expandRound));
  let appliedRequest = null;
  $effect(() => {
    if (requestKinds.length === 0 && requestRound == null) {
      appliedRequest = null;
      return;
    }
    if (!(sub === null || sub === 'log') || view.rows.length === 0) return;
    const key = [context.matchId, requestKinds.join(','), requestRound ?? ''].join('|');
    if (key === appliedRequest) return;
    appliedRequest = key;
    const all = [...new Set(view.rows.map((r) => r.kind).filter(Boolean))];
    filt = {
      ...filt,
      kindOff: requestKinds.length > 0 ? all.filter((k) => !requestKinds.includes(k)) : filt.kindOff,
      throwerF: '',
    };
    if (requestRound != null) {
      open = seedExpanded(requestRound, (n) => view.rows.some((r) => r.round === n));
      if (open.length) focus = { round: requestRound };
    }
  });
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
          rounds: view.rounds,
          names: view.names,
          sideSwitches: view.sideSwitches,
        }}
      />
      <spectra.Child
        name="match-utility-blind"
        props={{
          measure: 'blind',
          rounds: view.rounds,
          names: view.names,
          sideSwitches: view.sideSwitches,
        }}
      />
      <spectra.Child
        name="match-utility-smokes"
        props={{
          measure: 'smokes',
          rounds: view.rounds,
          names: view.names,
          sideSwitches: view.sideSwitches,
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
        back,
        filt,
        setFilt,
        open,
        ontoggle: toggleRound,
        focus,
        pending: utilPending,
      }}
    />
  {/if}
</div>
