<script>
  import { LoadMore, createPager, ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fmt1, fmtMetric, fmtPercent, listPlayers, listedPlayers, loadThen, whileCurrent, splitTable, dimsOf, EmptyTableRow, MetricTd, sortRows, toggleSortStack, SortTh } from 'spectra/helpers';
  // Opponents (builtin profile panel, the Playstyle tab, analogous to the Teammates panel): the
  // players faced, with the matchup K/D and the round win rate with and without each opponent.
  // Every number is a stored metric read for the context's player (the opponent-scope metrics
  // career_matchup_kd and career_matchup_matches, and career_opponent_win_with and
  // career_opponent_win_without). The difference is one subtraction of two fetched values, as in
  // the Teammates panel, labelled in the title. The matches faced order the list but are not shown
  // (a count). Names come from the player list (listPlayers), the same name source the profile
  // header and the Builder use.
  // The table pages PAGE opponents at a time, most matches faced first (the Weapons
  // pattern picks the rows, then the header sort orders the rows shown). The load
  // button adds the next page.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const MATCHES = 'career_matchup_matches';
  const KD = 'career_matchup_kd';
  const WITH = 'career_opponent_win_with';
  const WITHOUT = 'career_opponent_win_without';
  const SEEDS = [MATCHES, KD, WITH, WITHOUT];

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

  // The difference: with minus without, in percentage points. Both operands are the
  // fetched (already percent-scaled) values; a missing side is no difference.
  function diffOf(sid) {
    const w = rawValue(WITH, sid);
    const wo = rawValue(WITHOUT, sid);
    return w == null || wo == null ? null : w - wo;
  }

  // The sort value of one opponent for a key: the name, the diff, or a stored metric.
  // A missing value sorts last (sortRows).
  function valueOf(key, sid) {
    if (key === 'opponent') return nameOf(sid) || sid;
    if (key === 'diff') return diffOf(sid);
    return rawValue(key, sid);
  }

  // Every opponent met, ranked by the pick rule; the table shows the rows the pager lets through.
  const ranked = $derived(sortRows(dimsOf(reads, SEEDS), PICK_RULE, valueOf));
  const pager = createPager();
  const opponents = $derived(sortRows(pager.take(ranked), sortStack, valueOf));

  function onSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }

  // Percent cells show the fetched 0..100 value; other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
  const signed = (v) => (v > 0 ? '+' : v < 0 ? '−' : '') + fmt1(Math.abs(v));
  const toneOf = (d) => (d == null || d === 0 ? '' : d > 0 ? 'cmp-good' : 'cmp-bad');
</script>

<div>
  <h2>{S.profilePanels.opponentsHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <SortTh label={S.profilePanels.thOpponent} ariaSort={ariaSort('opponent')} active={sortKey === 'opponent'} desc={sortDesc} onclick={() => onSort('opponent')} />
          <SortTh label={S.profilePanels.thMatchupKd} cls="num" title={defs.get(KD)?.doc} ariaSort={ariaSort(KD)} active={sortKey === KD} desc={sortDesc} onclick={() => onSort(KD)} />
          <SortTh label={S.profilePanels.thOpponentWinWith} cls="num" title={defs.get(WITH)?.doc} ariaSort={ariaSort(WITH)} active={sortKey === WITH} desc={sortDesc} onclick={() => onSort(WITH)} />
          <SortTh label={S.profilePanels.thWinWithout} cls="num" title={defs.get(WITHOUT)?.doc} ariaSort={ariaSort(WITHOUT)} active={sortKey === WITHOUT} desc={sortDesc} onclick={() => onSort(WITHOUT)} />
          <SortTh label={S.profilePanels.thWinDiff} cls="num" title={S.profilePanels.diffTitle} ariaSort={ariaSort('diff')} active={sortKey === 'diff'} desc={sortDesc} onclick={() => onSort('diff')} />
        </tr>
      </thead>
      <tbody>
        {#each opponents as sid (sid)}
          {@const d = diffOf(sid)}
          <tr>
            <td title={sid}>{nameOf(sid) || DASH}</td>
            <MetricTd pres={cellFor(KD, sid)} format={cellFormat(KD)} chip={sweep.chip(defs.get(KD))} />
            <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(WITH)} chip={sweep.chip(defs.get(WITH))} />
            <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(WITHOUT)} chip={sweep.chip(defs.get(WITHOUT))} />
            <td class="num" title={S.profilePanels.diffTitle}>
              {#if d == null}{DASH}{:else}<span class={toneOf(d)}>{signed(d)} {S.profilePanels.diffUnit}</span>{/if}
            </td>
          </tr>
        {:else}
          <EmptyTableRow colspan={5} {empty} text={S.profilePanels.noOpponents} chip={sweep.chip(empty?.def)} />
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={ranked.length} />
</div>
