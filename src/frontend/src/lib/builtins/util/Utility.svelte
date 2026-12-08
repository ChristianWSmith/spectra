<script>
  import { SQL_ROSTER, SQL_TEAMS, SQL_ROUND_SPANS, roundsOf, rosterOf, namesOf, whileCurrent, progressive, toggleExpanded, seedExpanded, S } from 'spectra/helpers';
  const SQL_UTIL =
    'SELECT seq, tick, throw_tick, round, thrower, thrower_name, kind, throw_x, throw_y, det_x, det_y, ' +
    'damage, flash_ms, affected, site, trajectory_ref FROM utility_events WHERE match_id = :match_id ORDER BY seq ASC';
  const SQL_MATCH = 'SELECT tick_rate, side_switches FROM matches WHERE id = :match_id';
  // The inferred throw form (extract throwform.go): one (throw tick, form)
  // pair per grenade_throw row whose detail_json carries the derived
  // label. Joined onto the log rows by the PAIRED THROW's tick — a row
  // with no throw (throw_tick 0) has no label, and a failed read leaves
  // every chip off (unknown is never a guessed form).
  const SQL_THROW_FORMS =
    "SELECT tick, detail_json FROM events WHERE match_id = :match_id AND kind = 'grenade_throw'";

  // Utility view: the grenades, rounds, roster and match facts, loaded once. The
  // log and the two bar charts mount with this frame's context and the same data;
  // the charts get the rows the filters leave.
  // `sub` (owner ruling R-SUB, the Match Utility tab's sub-tab): the one panel to show, 'log',
  // 'charts' (the damage and blind-time charts together) or 'summary'. Null shows all of them.
  // expandRound / kinds: the route's request from a chart's bar (?round=N&kinds=a,b, openUtilityLog): the
  // round the log expands and scrolls to, and the grenade types it shows. Both belong to the log sub-tab.
  let { spectra, context, back = '', loopSecs = 5, filters = null, onfilters = null, sub = null, expandRound = null, kinds = null } = $props();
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
  let throwForms = $state(null); // throw tick → inferred form; null until the read settles
  const players = $derived(roster ? rosterOf(roster) : []);
  // Empty until the data lands: the panels mount with it and reserve their space while it loads.
  const view = $derived({
    rows: util ? util.map((r) => ({ ...utilRow(r), form: formFor(r[2]) })) : [],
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

  // detail_json → its `form` label (extract throwform.go): "" when the
  // row carries none (or the payload does not parse) — a missing label
  // shows NO chip, never a guessed one.
  function formOfDetail(json) {
    if (!json) return '';
    try {
      const f = JSON.parse(json).form;
      return typeof f === 'string' && f ? f : '';
    } catch {
      return '';
    }
  }

  // The inferred form for one log row: joined by the PAIRED THROW's tick
  // (r[2] = utility_events.throw_tick). No paired throw → no label.
  function formFor(throwTick) {
    const t = Number(throwTick);
    if (!throwForms || !Number.isFinite(t) || t <= 0) return '';
    return throwForms.get(t) || '';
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
      throwForms = null;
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
      reads.add('forms', () => spectra.queryAsReady(SQL_THROW_FORMS), {
        apply: (r) => {
          const m = new Map();
          for (const row of r.rows || []) {
            const tick = Number(row[0]);
            const form = formOfDetail(row[1]);
            if (form && Number.isFinite(tick) && tick > 0) m.set(tick, form);
          }
          throwForms = m;
        },
        fail: failed,
      });
    }),
  );

  // The throws the kind and thrower filters leave: what the two charts draw.
  const filtered = $derived(
    view.rows.filter((r) => !filt.kindOff.includes(r.kind) && (filt.throwerF === '' || r.thrower === filt.throwerF)),
  );

  // The log's expanded rounds (rowexpand.js: one at a time, the shared default). Kept here, not in the
  // log, so an open round survives the log being hidden and shown again.
  let open = $state([]);
  const toggleRound = (round) => {
    open = toggleExpanded(open, round);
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
      <spectra.Child
        name="match-utility-smokes"
        props={{
          measure: 'smokes',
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
        open,
        ontoggle: toggleRound,
        focus,
        pending: utilPending,
      }}
    />
  {/if}
</div>
