<script>
  import { LoadMore, createPager, ProfileBasis } from 'spectra/helpers';
  import { NODATA_READ } from 'spectra/helpers';
  import { S, cellFormat, playerNames, splitTable, Slot, dimsOf, sortRows, sortHeaders, SortTh, EmptyTableRow, MetricTd, signedFmt1, diffTone, pairDiff } from 'spectra/helpers';
  // Teammates (builtin profile panel, DESIGN 5.15 P11; the matchups table moved to
  // MatchupsPanel, PF-11). Every number is a stored metric read for the context's
  // player: the match win rate with and without each teammate (keyed by partner).
  // The shared match count orders the default list but is not shown (a count).
  // The difference is the one view step PRODUCT.md allows: one subtraction of two
  // fetched values, for a combinatorial pair (teammate by teammate), labelled in the
  // title. Names come from the player list (listPlayers), the same name source the
  // profile header and the Builder use. The table pages PAGE teammates at a time, the
  // most-played partners first; the header sort orders the rows shown.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const WITH = 'career_teammate_match_win_with';
  const WITHOUT = 'career_teammate_match_win_without';
  const TOGETHER = 'career_teammate_matches';
  const SEEDS = [WITH, WITHOUT, TOGETHER];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;
  const empty = $derived(table.empty);

  // Names come from the player list; a name shows as its pending marker until the list lands.
  const players = playerNames(() => spectra);
  const nameOf = players.nameOf;

  // The difference: with minus without, in percentage points. Both operands are the
  // fetched (already percent-scaled) values; a missing side is no difference.
  function diffOf(sid) {
    return pairDiff(rawValue(WITH, sid), rawValue(WITHOUT, sid));
  }
  // The difference's tone reads the catalog direction of the "with" metric
  // (metrics.direction): a lower-is-better metric flips the sign first, and a metric
  // with no direction carries no colour — the scoreboard's signed-cell rule.
  function diffToneOf(d) {
    const dir = defs.get(WITH)?.direction;
    if (dir !== 'higher' && dir !== 'lower') return '';
    return diffTone(dir === 'lower' ? -d : d);
  }

  // The default order: matches together desc (most-played partner first), names
  // asc breaking ties. The header sort (sortHeaders) replaces the primary key, in the
  // column's default direction (names ascending, the rest descending).
  const DEFAULT_SORT = [
    { key: 'name', desc: false },
    { key: TOGETHER, desc: true },
  ];
  const head = sortHeaders(DEFAULT_SORT, { name: false });
  // One partner's sort value for a key: the name, the diff, or a stored metric.
  function valueOf(key, sid) {
    if (key === 'name') return nameOf(sid) || sid;
    if (key === 'diff') return diffOf(sid);
    return rawValue(key, sid);
  }

  // Every teammate with a shared match, ranked by the default rule; the page shows the
  // rows the pager lets through, and the header sort orders the rows shown.
  const ranked = $derived(sortRows(dimsOf(reads, SEEDS), DEFAULT_SORT, valueOf));
  const pager = createPager();
  const teammates = $derived(sortRows(pager.take(ranked), head.stack, valueOf));

</script>

<div>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <SortTh label={S.profilePanels.thTeammate} ariaSort={head.ariaSort('name')} active={head.key === 'name'} desc={head.desc} onclick={() => head.onSort('name')} />
          <SortTh label={S.profilePanels.thWinWith} cls="num" title={defs.get(WITH)?.doc} ariaSort={head.ariaSort(WITH)} active={head.key === WITH} desc={head.desc} onclick={() => head.onSort(WITH)} />
          <SortTh label={S.profilePanels.thWinWithout} cls="num" title={defs.get(WITHOUT)?.doc} ariaSort={head.ariaSort(WITHOUT)} active={head.key === WITHOUT} desc={head.desc} onclick={() => head.onSort(WITHOUT)} />
          <SortTh label={S.profilePanels.thWinDiff} cls="num" title={S.profilePanels.diffTitle} ariaSort={head.ariaSort('diff')} active={head.key === 'diff'} desc={head.desc} onclick={() => head.onSort('diff')} />
        </tr>
      </thead>
      <tbody>
        {#each teammates as sid (sid)}
          {@const d = diffOf(sid)}
          <tr>
            <td title={sid}>{#if nameOf(sid)}{nameOf(sid)}{:else}<Slot read={players.nameRead} />{/if}</td>
            <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(defs, WITH)} />
            <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(defs, WITHOUT)} />
            <td class="num" title={S.profilePanels.diffTitle}>
              {#if d == null}<Slot read={NODATA_READ} />{:else}<span class={diffToneOf(d)}>{signedFmt1(d)} {S.profilePanels.diffUnit}</span>{/if}
            </td>
          </tr>
        {:else}
          {#if !table.pendingOf(SEEDS)}<EmptyTableRow colspan={4} {empty} text={S.profilePanels.noTeammates} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={ranked.length} />
</div>
