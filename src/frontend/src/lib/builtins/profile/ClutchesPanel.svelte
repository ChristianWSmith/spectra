<script>
  import { LoadMore, createPager, S, fmtDate, fmtMetric, fmtPercent, DASH, splitTable, MetricCell, StatCard, Donut, EmptyNote, getProfileClutches, getMatch, openMatch, openRow, loadThen, whileCurrent } from 'spectra/helpers';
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
  let matches = $state(new Map());
  let listFailed = $state(false);
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      clutchList = [];
      matches = new Map();
      listFailed = false;
      if (!sid) return;
      loadThen(
        isCurrent,
        getProfileClutches(sid),
        async (rows) => {
          const list = rows || [];
          const ids = [...new Set(list.map((c) => c.matchId))];
          // A match that fails to load shows the dash; it does not hide the list.
          const found = await Promise.allSettled(ids.map((id) => getMatch(id)));
          if (!isCurrent()) return;
          matches = new Map(ids.map((id, i) => [id, found[i].status === 'fulfilled' ? found[i].value : null]));
          clutchList = list;
        },
        (e) => {
          listFailed = true;
          spectra.report(e);
        },
      );
    }),
  );

  // The career clutch averages (profile scope, no partition): the size, HP and equipment of a clutch,
  // pooled over every clutch of the player's career (the career_* metrics read the summed inputs).
  const AVERAGES = ['career_clutch_avg_size', 'career_clutch_avg_hp', 'career_clutch_avg_equip'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [SITUATIONS, WIN_RATE, ...AVERAGES] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor, rawValue } = table;

  // A percent cell is already scaled (splitTable's dimValue); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };

  // The size's dim is the stored partition value ('1' to '5').
  const sizes = $derived(
    SIZES.map((size) => {
      const dim = String(size);
      return { dim, size, situations: rawValue(SITUATIONS, dim) };
    }),
  );

  // The match a clutch names: its map (the title) and its import time.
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
  <h2>{S.profilePanels.clutchesHeading}</h2>
  <div class="stat-grid prof-clutch-avg">
    {#each AVERAGES as name (name)}
      <StatCard label={defs.get(name)?.title || name} labelTitle={defs.get(name)?.doc} title={defs.get(name)?.doc}>
        {#snippet valueSlot()}
          <MetricCell pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
        {/snippet}
      </StatCard>
    {/each}
  </div>
  <h2>{S.profilePanels.clutchSizeHeading}</h2>
  <div class="prof-cards">
    {#each sizes as row (row.dim)}
      {@const win = cellFor(WIN_RATE, row.dim)}
      <StatCard label={S.fill(S.profilePanels.clutchSizeLabel, { n: row.size })}>
        {#snippet valueSlot()}
          {#if row.situations === 0}
            <span class="muted">{S.profilePanels.noClutchSituations}</span>
          {:else if win.kind === 'value'}
            <Donut value={win.value} label={fmtPercent(win.value)} text={fmtPercent(win.value)} />
          {:else}
            <MetricCell pres={win} format={cellFormat(WIN_RATE)} chip={sweep.chip(defs.get(WIN_RATE))} />
          {/if}
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thSituations} <MetricCell pres={cellFor(SITUATIONS, row.dim)} format={cellFormat(SITUATIONS)} chip={sweep.chip(defs.get(SITUATIONS))} /></span>
          </span>
        {/snippet}
      </StatCard>
    {/each}
  </div>

  <h2>{S.profilePanels.clutchListHeading}</h2>
  {#if listFailed}
    <EmptyNote>{S.profilePanels.clutchListFailed}</EmptyNote>
  {:else if clutchList.length === 0}
    <EmptyNote>{S.profilePanels.noClutchList}</EmptyNote>
  {:else}
    <div class="comb-kinds" role="group" aria-label={S.combat.filterClutchesLabel}>
      <button type="button" class="btn small comb-kind" class:active={clutchWon} aria-pressed={clutchWon} onclick={() => (clutchWon = !clutchWon)}>
        {S.combat.wonToggle}
      </button>
      <button type="button" class="btn small comb-kind" class:active={clutchLost} aria-pressed={clutchLost} onclick={() => (clutchLost = !clutchLost)}>
        {S.combat.lostToggle}
      </button>
    </div>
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
                <button
                  type="button"
                  class="btn small"
                  title={S.fill(S.profilePanels.openClutchMatch, { id: c.matchId })}
                  onclick={(e) => {
                    e.stopPropagation();
                    openMatch(spectra, c.matchId);
                  }}>{m?.map || DASH}</button
                >
              </td>
              <td>{m ? fmtDate(m.extractedAt) : DASH}</td>
              <td class="num">{c.round}</td>
              <td>{S.fill(S.profilePanels.clutchSizeLabel, { n: c.size })}</td>
              <td>
                <span class="chip status {c.won ? 'ok' : 'bad'}">
                  {c.won ? S.combat.clutchWon : S.combat.clutchLost}
                </span>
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
  .prof-clutch-avg {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
  }
  .prof-clutch-avg :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 10rem;
    text-align: center;
    align-items: center;
  }
  .prof-cards {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 10px;
  }
  .prof-cards :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 150px;
    align-items: center;
    text-align: center;
  }
  .prof-clutch-totals {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
  }
</style>
