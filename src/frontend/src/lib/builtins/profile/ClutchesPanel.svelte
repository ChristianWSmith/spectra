<script>
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Clutches (builtin profile panel, DESIGN 5.9 P5). The career clutch count and win
  // rate (profile scope), then one row per size, 1v1 to 1v5: the situation count, the
  // losses and the win rate of the context's player, all stored profile-scope reads
  // partitioned by size. The view orders, labels and formats the fetched values; it
  // computes nothing. The team clutch rate is not shown (see the report).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const HEADLINE = ['career_clutches', 'career_clutch_win_rate'];
  const SITUATIONS = 'clutch_situations_by_size';
  const WIN_RATE = 'clutch_win_rate_by_size';
  const LOSSES = 'clutch_losses_by_size';
  const SIZES = [1, 2, 3, 4, 5];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...HEADLINE, SITUATIONS, LOSSES, WIN_RATE] }));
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
</script>

<div class="prof-clutches">
  <h2>{S.profilePanels.clutchesHeading}</h2>
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thClutchMetric}</th>
        <th scope="col" class="num">{S.profilePanels.thClutchValue}</th>
      </tr>
    </thead>
    <tbody>
      {#each HEADLINE as name (name)}
        <tr>
          <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
          <MetricTd pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
        </tr>
      {/each}
    </tbody>
  </table>

  <h2>{S.profilePanels.clutchSizeHeading}</h2>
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
