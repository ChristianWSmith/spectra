<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fill, fmt1, fmtMetric, fmtPercent, listPlayers, listedPlayers, loadThen, whileCurrent, splitTable, dimsOf, sortRows, toggleSortStack, SortTh, EmptyTableRow, MetricTd } from 'spectra/helpers';
  // Teammates (builtin profile panel, DESIGN 5.15 P11; the matchups table moved to
  // MatchupsPanel, PF-11). Every number is a stored metric read for the context's
  // player: the round win rate with and without each teammate (keyed by partner).
  // The difference is the one view step PRODUCT.md allows: one subtraction of two
  // fetched values, for a combinatorial pair (teammate by teammate), labelled in the
  // title. Names come from the player list (listPlayers), the same name source the
  // profile header and the Builder use. The table pages PAGE teammates at a time, the
  // most-played partners first; the header sort orders the rows shown.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const WITH = 'career_teammate_win_with';
  const WITHOUT = 'career_teammate_win_without';
  const TOGETHER = 'career_teammate_matches';
  const SEEDS = [WITH, WITHOUT, TOGETHER];
  const PAGE = 10;

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;
  const empty = $derived(table.empty);

  // steamId → name, from the library's player list (bots are never listed).
  let names = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        spectra.track(listPlayers('')),
        (rows) => {
          names = new Map(listedPlayers(rows || []).map((r) => [r.steamId, r.name || '']));
        },
        (e) => spectra.report(e),
      );
    }),
  );

  const nameOf = (sid) => names.get(sid) || '';

  // The difference: with minus without, in percentage points. Both operands are the
  // fetched (already percent-scaled) values; a missing side is no difference.
  function diffOf(sid) {
    const w = rawValue(WITH, sid);
    const wo = rawValue(WITHOUT, sid);
    return w == null || wo == null ? null : w - wo;
  }

  // The default order: matches together desc (most-played partner first), names
  // asc breaking ties. The header sort (the shared rule, toggleSortStack) replaces
  // the primary key; the stack's last entry is the primary (see sortRows).
  const DEFAULT_SORT = [
    { key: 'name', desc: false },
    { key: TOGETHER, desc: true },
  ];
  let sortStack = $state(DEFAULT_SORT);
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);
  const ariaSort = (key) => (sortKey !== key ? 'none' : sortDesc ? 'descending' : 'ascending');
  function onSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }
  // One partner's sort value for a key: the name, the diff, or a stored metric.
  function valueOf(key, sid) {
    if (key === 'name') return nameOf(sid) || sid;
    if (key === 'diff') return diffOf(sid);
    return rawValue(key, sid);
  }

  // Every teammate with a shared match, ranked by the default rule; the page shows the
  // first `shown` of them, and the header sort orders the rows shown.
  const ranked = $derived(sortRows(dimsOf(reads, SEEDS), DEFAULT_SORT, valueOf));
  let shown = $state(PAGE);
  const teammates = $derived(sortRows(ranked.slice(0, shown), sortStack, valueOf));
  const signed = (v) => (v > 0 ? '+' : v < 0 ? '−' : '') + fmt1(Math.abs(v));
  const toneOf = (d) => (d == null || d === 0 ? '' : d > 0 ? 'cmp-good' : 'cmp-bad');

  // Percent cells show the fetched 0..100 value; other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.profilePanels.teammatesHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <SortTh label={S.profilePanels.thTeammate} ariaSort={ariaSort('name')} active={sortKey === 'name'} desc={sortDesc} onclick={() => onSort('name')} />
          <SortTh label={S.profilePanels.thMatchesTogether} cls="num" title={defs.get(TOGETHER)?.doc} ariaSort={ariaSort(TOGETHER)} active={sortKey === TOGETHER} desc={sortDesc} onclick={() => onSort(TOGETHER)} />
          <SortTh label={S.profilePanels.thWinWith} cls="num" title={defs.get(WITH)?.doc} ariaSort={ariaSort(WITH)} active={sortKey === WITH} desc={sortDesc} onclick={() => onSort(WITH)} />
          <SortTh label={S.profilePanels.thWinWithout} cls="num" title={defs.get(WITHOUT)?.doc} ariaSort={ariaSort(WITHOUT)} active={sortKey === WITHOUT} desc={sortDesc} onclick={() => onSort(WITHOUT)} />
          <SortTh label={S.profilePanels.thWinDiff} cls="num" title={S.profilePanels.diffTitle} ariaSort={ariaSort('diff')} active={sortKey === 'diff'} desc={sortDesc} onclick={() => onSort('diff')} />
        </tr>
      </thead>
      <tbody>
        {#each teammates as sid (sid)}
          {@const d = diffOf(sid)}
          <tr>
            <td title={sid}>{nameOf(sid) || DASH}</td>
            <MetricTd pres={cellFor(TOGETHER, sid)} format={cellFormat(TOGETHER)} chip={sweep.chip(defs.get(TOGETHER))} />
            <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(WITH)} chip={sweep.chip(defs.get(WITH))} />
            <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(WITHOUT)} chip={sweep.chip(defs.get(WITHOUT))} />
            <td class="num" title={S.profilePanels.diffTitle}>
              {#if d == null}{DASH}{:else}<span class={toneOf(d)}>{signed(d)} {S.profilePanels.diffUnit}</span>{/if}
            </td>
          </tr>
        {:else}
          <EmptyTableRow colspan={5} {empty} text={S.profilePanels.noTeammates} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
  {#if ranked.length > shown}
    <div class="prof-more">
      <button type="button" class="btn small" onclick={() => (shown += PAGE)}>{fill(S.profilePanels.loadMoreRows, { n: PAGE })}</button>
    </div>
  {/if}
</div>

<style>
  .prof-more {
    display: flex;
    justify-content: center;
    margin-top: 8px;
  }
</style>
