<script>
  import { S, fill, fmtDate, fmtMetric, fmtPercent, DASH, splitTable, MetricCell, StatCard, EmptyNote, getProfileClutches, getMatch, openMatch, openRow, loadThen, whileCurrent } from 'spectra/helpers';
  // Clutches (builtin profile panel, DESIGN 5.9 P5). One card per size, 1v1 to 1v5: the
  // win rate as a percent ring, with the situation count and the losses underneath. All are
  // stored profile-scope reads partitioned by size, for the context's player. Under them, the
  // situation list: one row per clutch across the player's matches (GetProfileClutches, in
  // match order). Each row names its match by the match's map and imported date, read through
  // getMatch (one read per distinct match). The view orders, labels and formats the fetched
  // values; it computes nothing. The team clutch rate is not shown (see the report).

  const SITUATIONS = 'clutch_situations_by_size';
  const WIN_RATE = 'clutch_win_rate_by_size';
  const LOSSES = 'clutch_losses_by_size';
  const SIZES = [1, 2, 3, 4, 5];
  const PAGE = 10;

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

  // The clutch averages (profile scope, no partition): the size, HP and equipment of a clutch.
  const AVERAGES = ['clutch_avg_size', 'clutch_avg_hp', 'clutch_avg_equip'];

  const table = splitTable(() => ({ spectra, steamId, seeds: [SITUATIONS, LOSSES, WIN_RATE, ...AVERAGES] }));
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

  // The situation list pages PAGE rows at a time; the load button adds the next PAGE.
  let shown = $state(PAGE);
  const rows = $derived(clutchList.slice(0, shown));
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
  <h3>{S.profilePanels.clutchSizeHeading}</h3>
  <div class="prof-cards">
    {#each sizes as row (row.dim)}
      {@const win = cellFor(WIN_RATE, row.dim)}
      <StatCard label={S.fill(S.profilePanels.clutchSizeLabel, { n: row.size })}>
        {#snippet valueSlot()}
          {#if row.situations === 0}
            <span class="muted">{S.profilePanels.noClutchSituations}</span>
          {:else if win.kind === 'value'}
            <span class="prof-ring" role="img" aria-label="{fmtPercent(win.value)}">
              <svg viewBox="0 0 36 36" aria-hidden="true">
                <circle class="prof-ring-track" cx="18" cy="18" r="15.915" />
                <circle class="prof-ring-slice" cx="18" cy="18" r="15.915" pathLength="100" stroke-dasharray="{win.value} 100" transform="rotate(-90 18 18)" />
              </svg>
              <span class="prof-ring-value">{fmtPercent(win.value)}</span>
            </span>
          {:else}
            <MetricCell pres={win} format={cellFormat(WIN_RATE)} chip={sweep.chip(defs.get(WIN_RATE))} />
          {/if}
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thSituations} <MetricCell pres={cellFor(SITUATIONS, row.dim)} format={cellFormat(SITUATIONS)} chip={sweep.chip(defs.get(SITUATIONS))} /></span>
            <span>{S.profilePanels.thClutchLosses} <MetricCell pres={cellFor(LOSSES, row.dim)} format={cellFormat(LOSSES)} chip={sweep.chip(defs.get(LOSSES))} /></span>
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
              <td>{c.won ? S.profilePanels.clutchWonLabel : S.profilePanels.clutchLostLabel}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if clutchList.length > shown}
      <div class="prof-more">
        <button type="button" class="btn small" onclick={() => (shown += PAGE)}>{fill(S.profilePanels.loadMoreRows, { n: PAGE })}</button>
      </div>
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
  .prof-ring {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 64px;
    height: 64px;
  }
  .prof-ring svg {
    width: 100%;
    height: 100%;
  }
  .prof-ring-track,
  .prof-ring-slice {
    fill: none;
    stroke-width: 4;
  }
  .prof-ring-track {
    stroke: var(--border);
  }
  .prof-ring-slice {
    stroke: var(--accent);
  }
  .prof-ring-value {
    position: absolute;
    font-size: 0.85em;
  }
  .prof-clutch-totals {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
  }
  .prof-more {
    display: flex;
    justify-content: center;
    margin-top: 8px;
  }
</style>
