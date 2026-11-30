<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd, EmptyNote, getProfileClutches, openMatch, openRow, loadThen, whileCurrent } from 'spectra/helpers';
  // Clutches (builtin profile panel, DESIGN 5.9 P5). One row per size, 1v1 to 1v5: the
  // situation count, the losses and the win rate of the context's player, all stored
  // profile-scope reads partitioned by size. Under them, the situation list: one row per clutch across the
  // player's matches (GetProfileClutches, in match order). The view orders, labels and
  // formats the fetched values; it computes nothing. The team clutch rate is not shown
  // (see the report).

  const SITUATIONS = 'clutch_situations_by_size';
  const WIN_RATE = 'clutch_win_rate_by_size';
  const LOSSES = 'clutch_losses_by_size';
  const SIZES = [1, 2, 3, 4, 5];

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The situation list: one fetched row per clutch, in the order Go returns. A failed
  // read shows its own note, never the empty note.
  let clutchList = $state([]);
  let listFailed = $state(false);
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      clutchList = [];
      listFailed = false;
      if (!sid) return;
      loadThen(
        isCurrent,
        getProfileClutches(sid),
        (rows) => {
          clutchList = rows || [];
        },
        (e) => {
          listFailed = true;
          spectra.report(e);
        },
      );
    }),
  );

  const table = splitTable(() => ({ spectra, steamId, seeds: [SITUATIONS, LOSSES, WIN_RATE] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor, rawValue } = table;

  // A percent cell is already scaled (splitTable's dimValue); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };

  // The size's dim is the stored partition value ('1' to '5').
  const rows = $derived(
    SIZES.map((size) => {
      const dim = String(size);
      return { dim, size, situations: rawValue(SITUATIONS, dim) };
    }),
  );

  // DESIGN 5.16: 25 rows per page, the same pager as History. The page slices the
  // rows already fetched (no read of its own); the current page is clamped when the
  // list shrinks.
  const PAGE_SIZE = 25;
  let page = $state(0);
  const pageCount = $derived(Math.max(1, Math.ceil(clutchList.length / PAGE_SIZE)));
  const current = $derived(Math.min(page, pageCount - 1));
  const shown = $derived(clutchList.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE));
</script>

<div class="prof-clutches">
  <h2>{S.profilePanels.clutchesHeading}</h2>
  <ProfileBasis />
  <h3>{S.profilePanels.clutchSizeHeading}</h3>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thClutchSize}</th>
          <th scope="col" class="num" title={defs.get(SITUATIONS)?.doc}>{S.profilePanels.thSituations}</th>
          <th scope="col" class="num" title={defs.get(LOSSES)?.doc}>{S.profilePanels.thClutchLosses}</th>
          <th scope="col" class="num" title={defs.get(WIN_RATE)?.doc}>{S.profilePanels.thClutchWinRate}</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as row (row.dim)}
          <tr>
            <td>{S.fill(S.profilePanels.clutchSizeLabel, { n: row.size })}</td>
            <MetricTd pres={cellFor(SITUATIONS, row.dim)} format={cellFormat(SITUATIONS)} chip={sweep.chip(defs.get(SITUATIONS))} />
            <MetricTd pres={cellFor(LOSSES, row.dim)} format={cellFormat(LOSSES)} chip={sweep.chip(defs.get(LOSSES))} />
            {#if row.situations === 0}
              <td class="num muted">{S.profilePanels.noClutchSituations}</td>
            {:else}
              <MetricTd pres={cellFor(WIN_RATE, row.dim)} format={cellFormat(WIN_RATE)} chip={sweep.chip(defs.get(WIN_RATE))} />
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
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
          {#each shown as c (c.matchId + ':' + c.round + ':' + c.startTick)}
            <tr class="clickable" tabindex="0" {...openRow(() => openMatch(spectra, c.matchId))}>
              <td>
                <button
                  type="button"
                  class="btn small"
                  title={S.fill(S.profilePanels.openClutchMatch, { id: c.matchId })}
                  onclick={(e) => {
                    e.stopPropagation();
                    openMatch(spectra, c.matchId);
                  }}>{c.matchId}</button
                >
              </td>
              <td>{c.date}</td>
              <td class="num">{c.round}</td>
              <td>{S.fill(S.profilePanels.clutchSizeLabel, { n: c.size })}</td>
              <td>{c.won ? S.profilePanels.clutchWonLabel : S.profilePanels.clutchLostLabel}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if pageCount > 1}
      <nav class="pager" aria-label={S.profiles.historyPagerAria}>
        <button type="button" disabled={current === 0} onclick={() => (page = current - 1)}>{S.profiles.historyPrev}</button>
        <span class="muted">{S.fill(S.profiles.historyPageOf, { n: current + 1, total: pageCount })}</span>
        <button type="button" disabled={current >= pageCount - 1} onclick={() => (page = current + 1)}>{S.profiles.historyNext}</button>
      </nav>
    {/if}
  {/if}
</div>
