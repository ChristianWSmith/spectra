<script>
  import { utilitySource, toList, toggleExpanded, seedExpanded } from 'spectra/helpers';
  // The Utility tab's Log subtab: the grenade log, with its filters, its expanded rounds and the focus a route
  // asks for. A content group: it reads the match through utilitySource and holds the log's own view state
  // (the filters are the Match view's record through `filters` and `onfilters`). The Summary subtab is the
  // match-utility-summary panel and the Charts subtab is UtilCharts.
  // expandRound / kinds: the route's request from a chart's bar (?round=N&kinds=a,b, openUtilityLog): the
  // round the log expands and scrolls to, and the grenade types it shows.
  let { spectra, context, back = '', filters = null, onfilters = null, expandRound = null, kinds = null } = $props();
  const src = utilitySource(() => ({ spectra, context }));
  const view = $derived({
    rows: src.rows,
    rounds: src.rounds,
    players: src.players,
    names: src.names,
    tickRate: src.tickRate,
    sideSwitches: src.sideSwitches,
    roundScores: src.roundScores,
  });
  const utilPending = $derived(src.pending);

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
    if (view.rows.length === 0) return;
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
</div>
