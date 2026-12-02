<script>
  import { LoadMore, createPager, S, fmtDate, splitTable, MetricCell, PendingDot, Slot, StatCard, EmptyNote, openMatch, openRow, progressive, whileCurrent, cellFormat, MetricStatCard, RateRing, CardPile, OutcomeChip, ClutchToggles } from 'spectra/helpers';
  // A row whose match is known but has no stored row is no data: the yellow dot.
  const NO_DATA = { state: 'nodata', value: null, error: '' };

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
  // Clutches (builtin profile panel, DESIGN 5.9 P5). One card per size, 1v1 to 1v5: the
  // win rate as a percent ring, with the situation count (its denominator) underneath. All are
  // stored profile-scope reads partitioned by size, for the context's player. Above them, the career
  // clutch averages (size, HP, equip; profile scope, pooled over every clutch). Under them, the
  // situation list: one row per clutch across the player's matches (GetProfileClutches, in
  // match order). Each row names its match by the match's map and imported date, read through
  // getMatch (one read per distinct match). The view orders, labels and formats the fetched
  // values; it computes nothing. The team clutch rate is not shown (see the report).

  const SITUATIONS = 'career_clutch_situations_by_size';
  const WIN_RATE = 'career_clutch_win_rate_by_size';
  const SIZES = [1, 2, 3, 4, 5];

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
      reads.add('list', () => settled(spectra.stateful.getProfileClutches(sid)), {
        apply: (rows, slot) => {
          const list = rows || [];
          clutchList = list;
          listSlot = slot;
          // A match that fails to load shows the dash; it does not hide the list.
          const ids = [...new Set(list.map((c) => c.matchId))];
          reads.each(ids, (id) => id, (id) => settled(spectra.stateful.getMatch(id)), {
            apply: (row, slot) => (matches = new Map(matches).set(slot.name, row ?? null)),
            fail: (_, slot) => (matches = new Map(matches).set(slot.name, null)),
          });
        },
        fail: (e, slot) => {
          listSlot = slot;
          spectra.report(slot.cause);
        },
      });
    }),
  );

  // The career clutch averages (profile scope, no partition): the size, HP and equipment of a clutch,
  // pooled over every clutch of the player's career (the career_* metrics read the summed inputs).
  const AVERAGES = ['career_clutch_avg_size', 'career_clutch_avg_hp', 'career_clutch_avg_equip'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [SITUATIONS, WIN_RATE, ...AVERAGES] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor, rawValue } = table;


  // The size's dim is the stored partition value ('1' to '5').
  const sizes = $derived(
    SIZES.map((size) => {
      const dim = String(size);
      return { dim, size, situations: rawValue(SITUATIONS, dim) };
    }),
  );

  // The match a clutch names: its map (the title) and its import time. A match still in flight is not yet in matches.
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

<div class="prof-clutches">
  <CardPile cls="prof-clutch-avg" label={S.profilePanels.clutchesHeading}>
    {#each AVERAGES as name (name)}
      <MetricStatCard name={name} {defs} pres={cellFor(name, '')} />
    {/each}
  </CardPile>
  <CardPile cls="prof-cards" label={S.profilePanels.clutchSizeHeading}>
    {#each sizes as row (row.dim)}
      {@const win = cellFor(WIN_RATE, row.dim)}
      <StatCard label={S.fill(S.profilePanels.clutchSizeLabel, { n: row.size })}>
        {#snippet valueSlot()}
          {#if row.situations === 0}
            <span class="muted">{S.profilePanels.noClutchSituations}</span>
          {:else}
            <RateRing pres={win} />
          {/if}
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thSituations} <MetricCell pres={cellFor(SITUATIONS, row.dim)} format={cellFormat(defs, SITUATIONS)} /></span>
          </span>
        {/snippet}
      </StatCard>
    {/each}
  </CardPile>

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
            <th scope="col">{S.profilePanels.thClutchMatch}</th>
            <th scope="col">{S.profilePanels.thClutchDate}</th>
            <th scope="col" class="num">{S.profilePanels.thClutchRound}</th>
            <th scope="col">{S.profilePanels.thClutchSize}</th>
            <th scope="col">{S.profilePanels.thClutchOutcome}</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as c (c.matchId + ':' + c.round + ':' + c.startTick)}
            {@const m = matchOf(c)}
            <tr class="clickable" tabindex="0" {...openRow(() => openMatch(spectra, c.matchId))}>
              <td>
                {#if matches.has(c.matchId)}
                  <button
                    type="button"
                    class="btn small"
                    title={S.fill(S.profilePanels.openClutchMatch, { id: c.matchId })}
                    onclick={(e) => {
                      e.stopPropagation();
                      openMatch(spectra, c.matchId);
                    }}>{#if m?.map}{m.map}{:else}<Slot read={NO_DATA} />{/if}</button
                  >
                {:else}
                  <PendingDot />
                {/if}
              </td>
              <td>
                {#if matches.has(c.matchId)}
                  {#if m}{fmtDate(m.extractedAt)}{:else}<Slot read={NO_DATA} />{/if}
                {:else}
                  <PendingDot />
                {/if}
              </td>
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

<style>
  .prof-clutch-totals {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
  }
</style>
