<script>
  import { NODATA_READ, PENDING_READ, settledValue } from 'spectra/helpers';
  import { LoadMore, createPager, S, Slot, EmptyNote, openMatch, openRow, progressive, whileCurrent, OutcomeChip, ClutchToggles, MatchCells } from 'spectra/helpers';
  // A row whose match is known but has no stored row is no data: the yellow dot.

  // Clutch situations (builtin profile panel, DESIGN 5.9 P5): the situation list — one
  // row per clutch across the player's matches (GetProfileClutches, in match order) —
  // the panel under the by-size cards (profile-clutches). The three leading cells are
  // the match standard (MatchCells): the score line, the map link and the import date,
  // read through getMatches (one batched read for the distinct matches). The won / lost toggles select
  // which outcomes are listed; they belong with the table they filter. The view orders,
  // labels and formats the fetched values; it computes nothing.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The situation list: one fetched row per clutch, in the order Go returns, and the
  // match row of each distinct match it names. A failed list read shows its own note,
  // never the empty note.
  let clutchList = $state([]);
  // listSlot: the list read's slot (undefined while the list is in flight: the pending dot).
  let listSlot = $state(undefined);
  // matchId → the match row (null when that match failed to load), one slot per distinct match.
  let matches = $state(new Map());
  // The list and each match draw on their own: the list's rows show at once, each match fills in its row.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      clutchList = [];
      matches = new Map();
      listSlot = undefined;
      if (!sid) return;
      const reads = progressive({ isCurrent });
      reads.add('list', () => settledValue(spectra.stateful.getProfileClutches(sid)), {
        apply: (rows, slot) => {
          const list = rows || [];
          clutchList = list;
          listSlot = slot;
          // A match that fails to load shows the dash; it does not hide the list.
          // One batched header read for every distinct match: a match the read names no row for is null.
          const ids = [...new Set(list.map((c) => c.matchId))];
          reads.add('matches', () => settledValue(spectra.stateful.getMatches(ids)), {
            apply: (rows) => {
              const byId = new Map((rows || []).map((r) => [r.id, r]));
              matches = new Map(ids.map((id) => [id, byId.get(id) ?? null]));
            },
            fail: () => (matches = new Map(ids.map((id) => [id, null]))),
          });
        },
        fail: (e, slot) => {
          listSlot = slot;
          spectra.report(slot.cause);
        },
      });
    }),
  );

  // The match a clutch names: its score line, map and import time. A match still in flight is not yet in matches.
  const matchOf = (c) => matches.get(c.matchId) || null;

  // The won / lost toggles select which outcomes are listed (the Match view's clutch filter):
  // won ON and lost OFF by default. Independent booleans, so both OFF is the empty state.
  let clutchWon = $state(true);
  let clutchLost = $state(false);
  const shownList = $derived(clutchList.filter((c) => (c.won ? clutchWon : clutchLost)));
  const clutchEmptyText = $derived(
    !clutchWon && !clutchLost
      ? S.profilePanels.clutchNoneSelected
      : clutchWon
        ? S.profilePanels.clutchNoneWon
        : S.profilePanels.clutchNoneLost,
  );

  // The situation list pages PAGE rows at a time; the load button adds the next PAGE.
  const pager = createPager();
  const rows = $derived(pager.take(shownList));
</script>

<div class="prof-clutch-situations">
  <h2>{S.profilePanels.clutchListHeading}</h2>
  {#if listSlot?.state === 'failed'}
    <span title={S.profilePanels.clutchListFailed}><Slot read={listSlot} /></span>
  {:else if !listSlot || listSlot.state === 'pending'}
    <Slot read={listSlot} />
  {:else if clutchList.length === 0}
    <EmptyNote>{S.profilePanels.noClutchList}</EmptyNote>
  {:else}
    <ClutchToggles
      bind:won={clutchWon}
      bind:lost={clutchLost}
      label={S.combat.filterClutchesLabel}
      wonText={S.combat.wonToggle}
      lostText={S.combat.lostToggle}
    />
    {#if shownList.length === 0}
      <EmptyNote>{clutchEmptyText}</EmptyNote>
    {:else}
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">{S.heatmaps.listColMatch}</th>
            <th scope="col">{S.profiles.thMap}</th>
            <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
            <th scope="col" class="num">{S.profilePanels.thClutchRound}</th>
            <th scope="col">{S.profilePanels.thClutchSize}</th>
            <th scope="col">{S.profilePanels.thClutchOutcome}</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as c (c.matchId + ':' + c.round + ':' + c.startTick)}
            {const m = $derived(matchOf(c))}
            <tr class="clickable" tabindex="0" {...openRow(() => openMatch(spectra, c.matchId))}>
              {#if !matches.has(c.matchId)}
                <MatchCells slot={PENDING_READ} />
              {:else if m}
                <MatchCells
                  ctName={m.ctName}
                  tName={m.tName}
                  scoreCt={m.scoreCT}
                  scoreT={m.scoreT}
                  map={m.map}
                  extractedAt={m.extractedAt}
                  navigate={spectra.navigate}
                />
              {:else}
                <MatchCells slot={NODATA_READ} />
              {/if}
              <td class="num">{c.round}</td>
              <td>{S.fill(S.profilePanels.clutchSizeLabel, { n: c.size })}</td>
              <td>
                <OutcomeChip won={c.won} text={c.won ? S.combat.clutchWon : S.combat.clutchLost} />
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <LoadMore {pager} total={shownList.length} />
    {/if}
  {/if}
</div>
