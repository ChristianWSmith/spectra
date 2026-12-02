<script>
  import { LoadMore, createPager, ProfileBasis } from 'spectra/helpers';
  import { S, fmt1, cellFormat, listedPlayers, progressive, whileCurrent, splitTable, Slot, dimsOf, sortRows, sortHeaders, SortTh, EmptyTableRow, MetricTd } from 'spectra/helpers';
  // A player's name as the read its Slot draws: the failed names read as it is, no data once the names have settled
  // without this player, else pending (undefined). A difference with no value is no data (the yellow dot).
  const NO_DATA = { state: 'nodata', value: null, error: '' };
  const nameRead = (s) => (s?.state === 'failed' ? s : s && s.state !== 'pending' ? NO_DATA : undefined);

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
  // Teammates (builtin profile panel, DESIGN 5.15 P11; the matchups table moved to
  // MatchupsPanel, PF-11). Every number is a stored metric read for the context's
  // player: the round win rate with and without each teammate (keyed by partner).
  // The shared match count orders the default list but is not shown (a count).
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

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor, rawValue } = table;
  const empty = $derived(table.empty);

  // steamId → name, from the library's player list (bots are never listed). The list is one slot: the
  // table draws at once, and a name shows as its pending marker until the list lands.
  let names = $state(new Map());
  let namesSlot = $state(undefined); // the list read's slot (undefined while in flight)
  $effect(() =>
    whileCurrent((isCurrent) => {
      progressive({ isCurrent }).add('players', () => settled(spectra.stateful.listPlayers('')), {
        apply: (rows, slot) => {
          names = new Map(listedPlayers(rows || []).map((r) => [r.steamId, r.name || '']));
          namesSlot = slot;
        },
        fail: (e, slot) => {
          namesSlot = slot;
          spectra.report(slot.cause);
        },
      });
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
  const signed = (v) => (v > 0 ? '+' : v < 0 ? '−' : '') + fmt1(Math.abs(v));
  const toneOf = (d) => (d == null || d === 0 ? '' : d > 0 ? 'cmp-good' : 'cmp-bad');

</script>

<div>
  <h2>{S.profilePanels.teammatesHeading}</h2>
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
            <td title={sid}>{#if nameOf(sid)}{nameOf(sid)}{:else}<Slot read={nameRead(namesSlot)} />{/if}</td>
            <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(defs, WITH)} />
            <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(defs, WITHOUT)} />
            <td class="num" title={S.profilePanels.diffTitle}>
              {#if d == null}<Slot read={NO_DATA} />{:else}<span class={toneOf(d)}>{signed(d)} {S.profilePanels.diffUnit}</span>{/if}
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
