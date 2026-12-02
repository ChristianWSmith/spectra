<script>
  import { LoadMore, createPager, ProfileBasis } from 'spectra/helpers';
  import { S, fmt1, cellFormat, listedPlayers, progressive, whileCurrent, splitTable, Slot, dimsOf, EmptyTableRow, MetricTd, sortRows, sortHeaders, SortTh } from 'spectra/helpers';
  // A player's name as the read its Slot draws: the failed names read as it is, no data once the names have settled
  // without this player, else pending (undefined). A difference with no value is no data (the yellow dot).
  const NO_DATA = { state: 'nodata', value: null, error: '' };
  const nameRead = (s) => (s?.state === 'failed' ? s : s && s.state !== 'pending' ? NO_DATA : undefined);

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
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

  // The rule that picks the top opponents: matches faced desc, then name asc. The
  // stack's last entry is the primary key (see sortRows).
  const PICK_RULE = [
    { key: 'opponent', desc: false },
    { key: MATCHES, desc: true },
  ];
  // The header sort the reader picked; it orders the rows shown. Default: matches faced, most first.
  const head = sortHeaders(PICK_RULE, { opponent: false });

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
  const opponents = $derived(sortRows(pager.take(ranked), head.stack, valueOf));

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
          <SortTh label={S.profilePanels.thOpponent} ariaSort={head.ariaSort('opponent')} active={head.key === 'opponent'} desc={head.desc} onclick={() => head.onSort('opponent')} />
          <SortTh label={S.profilePanels.thMatchupKd} cls="num" title={defs.get(KD)?.doc} ariaSort={head.ariaSort(KD)} active={head.key === KD} desc={head.desc} onclick={() => head.onSort(KD)} />
          <SortTh label={S.profilePanels.thOpponentWinWith} cls="num" title={defs.get(WITH)?.doc} ariaSort={head.ariaSort(WITH)} active={head.key === WITH} desc={head.desc} onclick={() => head.onSort(WITH)} />
          <SortTh label={S.profilePanels.thWinWithout} cls="num" title={defs.get(WITHOUT)?.doc} ariaSort={head.ariaSort(WITHOUT)} active={head.key === WITHOUT} desc={head.desc} onclick={() => head.onSort(WITHOUT)} />
          <SortTh label={S.profilePanels.thWinDiff} cls="num" title={S.profilePanels.diffTitle} ariaSort={head.ariaSort('diff')} active={head.key === 'diff'} desc={head.desc} onclick={() => head.onSort('diff')} />
        </tr>
      </thead>
      <tbody>
        {#each opponents as sid (sid)}
          {@const d = diffOf(sid)}
          <tr>
            <td title={sid}>{#if nameOf(sid)}{nameOf(sid)}{:else}<Slot read={nameRead(namesSlot)} />{/if}</td>
            <MetricTd pres={cellFor(KD, sid)} format={cellFormat(defs, KD)} />
            <MetricTd pres={cellFor(WITH, sid)} format={cellFormat(defs, WITH)} />
            <MetricTd pres={cellFor(WITHOUT, sid)} format={cellFormat(defs, WITHOUT)} />
            <td class="num" title={S.profilePanels.diffTitle}>
              {#if d == null}<Slot read={NO_DATA} />{:else}<span class={toneOf(d)}>{signed(d)} {S.profilePanels.diffUnit}</span>{/if}
            </td>
          </tr>
        {:else}
          {#if !table.pendingOf(SEEDS)}<EmptyTableRow colspan={5} {empty} text={S.profilePanels.noOpponents} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={ranked.length} />
</div>
