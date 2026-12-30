<script>
  import { S, splitTable, MetricCell, StatCard, RateRing, cellFormat, CardPile } from 'spectra/helpers';

  // Clutches by size (builtin profile panel, DESIGN 5.9 P5). One card per size, 1v1 to 1v5: the
  // win rate as a percent ring, with the situation count (its denominator) underneath. All are
  // stored profile-scope reads partitioned by size, for the context's player. The view orders,
  // labels and formats the fetched values; it computes nothing. The team clutch rate is not shown
  // (see the report). The situation list is the panel beneath this one
  // (profile-clutches-situations).

  const SITUATIONS = 'career_clutch_situations_by_size';
  const WIN_RATE = 'career_clutch_win_rate_by_size';
  const SIZES = [1, 2, 3, 4, 5];

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const table = splitTable(() => ({ spectra, steamId, seeds: [SITUATIONS, WIN_RATE] }));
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
</script>

<div class="prof-clutches">
  <CardPile cls="prof-cards" label={S.profilePanels.clutchSizeHeading}>
    {#each sizes as row (row.dim)}
      {const win = $derived(cellFor(WIN_RATE, row.dim))}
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
</div>

<style>
  .prof-clutch-totals {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
  }
</style>
