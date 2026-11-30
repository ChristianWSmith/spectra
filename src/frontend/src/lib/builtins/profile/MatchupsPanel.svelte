<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fill, fmtMetric, fmtPercent, listPlayers, listedPlayers, loadThen, whileCurrent, splitTable, dimsOf, EmptyTableRow, MetricTd, sortRows, toggleSortStack, SortTh } from 'spectra/helpers';
  // Matchups (builtin profile panel, DESIGN 5.15 P11, split from the Teammates panel
  // by PF-11): matches faced, kills, deaths and K/D by opponent. Every number is a stored
  // metric read for the context's player. Names come from the player list (listPlayers),
  // the same name source the profile header and the Builder use. Sits in the Combat tab.
  // The table pages PAGE opponents at a time, most matches faced first (the Weapons
  // pattern picks the rows, then the header sort orders the rows shown). The load
  // button adds the next page.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const MATCHES = 'matchup_matches';
  const KILLS = 'matchup_kills';
  const DEATHS = 'matchup_deaths';
  const KD = 'matchup_kd';
  const SEEDS = [MATCHES, KILLS, DEATHS, KD];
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

  // The rule that picks the top opponents: matches faced desc, then name asc. The
  // stack's last entry is the primary key (see sortRows).
  const PICK_RULE = [
    { key: 'opponent', desc: false },
    { key: MATCHES, desc: true },
  ];
  // The header sort the reader picked; it orders the rows shown. Default: matches faced, most first.
  let sortStack = $state(PICK_RULE);
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);
  const ariaSort = (key) => (sortKey !== key ? 'none' : sortDesc ? 'descending' : 'ascending');

  // The sort value of one opponent for a key: the name, or a stored metric.
  // A missing value sorts last (sortRows).
  function valueOf(key, sid) {
    if (key === 'opponent') return nameOf(sid) || sid;
    return rawValue(key, sid);
  }

  // Every opponent met, ranked by the pick rule; the table shows the first `shown` of them.
  const ranked = $derived(sortRows(dimsOf(reads, SEEDS), PICK_RULE, valueOf));
  let shown = $state(PAGE);
  const opponents = $derived(sortRows(ranked.slice(0, shown), sortStack, valueOf));

  function onSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }

  // Percent cells show the fetched 0..100 value; other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.profilePanels.matchupsHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <SortTh label={S.profilePanels.thOpponent} ariaSort={ariaSort('opponent')} active={sortKey === 'opponent'} desc={sortDesc} onclick={() => onSort('opponent')} />
          <SortTh label={S.profilePanels.thMatchesFaced} cls="num" title={defs.get(MATCHES)?.doc} ariaSort={ariaSort(MATCHES)} active={sortKey === MATCHES} desc={sortDesc} onclick={() => onSort(MATCHES)} />
          <SortTh label={S.profilePanels.thKillsOf} cls="num" title={defs.get(KILLS)?.doc} ariaSort={ariaSort(KILLS)} active={sortKey === KILLS} desc={sortDesc} onclick={() => onSort(KILLS)} />
          <SortTh label={S.profilePanels.thDeathsTo} cls="num" title={defs.get(DEATHS)?.doc} ariaSort={ariaSort(DEATHS)} active={sortKey === DEATHS} desc={sortDesc} onclick={() => onSort(DEATHS)} />
          <SortTh label={S.profilePanels.thMatchupKd} cls="num" title={defs.get(KD)?.doc} ariaSort={ariaSort(KD)} active={sortKey === KD} desc={sortDesc} onclick={() => onSort(KD)} />
        </tr>
      </thead>
      <tbody>
        {#each opponents as sid (sid)}
          <tr>
            <td title={sid}>{nameOf(sid) || DASH}</td>
            {#each SEEDS as name (name)}
              <MetricTd pres={cellFor(name, sid)} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={SEEDS.length + 1} {empty} text={S.profilePanels.noMatchups} chip={sweep.chip(empty?.def)} />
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
