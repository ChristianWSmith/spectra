<script>
  import { S, fmtMetric, fmtPercent } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // Aim and engagements (builtin profile panel, DESIGN 5.12 P8): the aim_* values for
  // the context's player, all time. The view orders, labels and formats the fetched
  // values; it computes nothing. Each value is a card (the stat-grid pattern), with its unit.
  import { StatCard, MetricCell } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The shown rows, in DESIGN order.
  const ROWS = [
    'aim_engagements',
    'aim_ttd_ms',
    'aim_ttk_ms',
    'aim_ttfs_ms',
    'aim_crosshair_median_deg',
    'aim_accuracy',
    'aim_head_accuracy',
    'aim_spray_accuracy',
    'aim_spotted_accuracy',
    'aim_spotted_head_accuracy',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // The unit each row shows after its value (the catalog titles carry none).
  const UNITS = {
    aim_ttd_ms: ' ms',
    aim_ttk_ms: ' ms',
    aim_ttfs_ms: ' ms',
    aim_crosshair_median_deg: '°',
  };

  // A card formats the percent-scaled value (fmtPercent); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    const unit = UNITS[name] ?? '';
    return f === 'percent' ? (v) => fmtPercent(v) : (v) => fmtMetric(v, f) + (Number.isFinite(v) ? unit : '');
  };
</script>

<div>
  <h2>{S.profiles.aimHeading}</h2>
  <div class="stat-grid prof-aim">
    {#each ROWS as name (name)}
      <StatCard
        label={defs.get(name)?.title || name}
        labelTitle={defs.get(name)?.doc}
        title={defs.get(name)?.doc}
      >
        {#snippet valueSlot()}
          <MetricCell pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
        {/snippet}
      </StatCard>
    {/each}
  </div>
</div>

<style>
  /* Cards compact to their content and centred (the card policy). */
  .prof-aim {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
  }
  .prof-aim :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 10rem;
    text-align: center;
    align-items: center;
  }
</style>
