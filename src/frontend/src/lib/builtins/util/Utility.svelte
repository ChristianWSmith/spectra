<script>
  import { SQL_ROSTER, SQL_TEAMS, SQL_ROUND_SPANS, readDimUnitAsReady, roundsOf, rosterOf, namesOf, whileCurrent, progressive, toggleExpanded, seedExpanded, S, throwsByKey, reportSlot, toList, tickRateOf, logRowOf, zoneEpoch } from 'spectra/helpers';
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
  // The filters are seeded from the Match view's remembered copy once, at mount;
  // after that the panel owns them (setFilt writes back through onfilters).
  // The seed is read once, at init: seedFilters is called from the initial value and never again.
  function seedFilters() {
    return {
      kindOff: toList(filters && filters.kindOff),
      throwerF: (filters && filters.throwerF) || '',
      roundSel: (filters && filters.roundSel) || '',
    };
  }
  let filt = $state(seedFilters());

  function setFilt(next) {
    filt = next;
    if (onfilters) onfilters(next);
  }

  // One grenade-log row: the UTIL_SQL columns, the paired throw and the row's stored zones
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
      reads.add('util', () => spectra.queryAsReady(UTIL_SQL), {
        apply: (r) => (util = r.rows),
        fail: (msg, slot) => {
          utilFailed = true;
          failed(msg, slot);
        },
      });
      reads.add('rounds', () => spectra.queryAsReady(ROUNDS_SQL), { apply: (r) => (rounds = r.rows), fail: failed });
      // The stored running round score (match_round_score): the round labels of the log, one match-scope read.
      reads.add('scores', () => readDimUnitAsReady(spectra, 'match_round_score'), { apply: (u) => (scoreRows = u.rows || []), fail: failed });
      reads.add('match', () => spectra.queryAsReady(MATCH_SQL), {
        apply: (r) => {
          head = r.rows[0] || [0, 0];
        },
        fail: failed,
      });
      reads.add('teams', () => spectra.queryAsReady(TEAMS_SQL), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('roster', () => spectra.queryAsReady(ROSTER_SQL), { apply: (r) => (roster = r.rows), fail: failed });
      reads.add('throws', () => spectra.queryAsReady(SQL_THROWS), {
        apply: (r) => (throwMap = throwsByKey(r.rows)),
        fail: failed,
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
        roundScores: view.roundScores,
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
