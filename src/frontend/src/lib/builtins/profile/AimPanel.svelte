<script>
  import { S, cellFormat, MetricStatCard, StatCard, MetricCell, CardPile, splitTable } from 'spectra/helpers';
  // Aim and engagements (builtin profile panel, DESIGN 5.12 P8): the aim_* values for
  // the context's player, all time. The view orders, labels and formats the fetched
  // values; it computes nothing. Each value is a card (the stat-grid pattern), with its unit.
  // The per-weapon times are the panel beneath this one (profile-aim-byweapon).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The crosshair placement card: the median and the spread, two values on one card (the
  // Career ADR card's pattern: the values in a row, a sigma between them).
  const CROSSHAIR = ['career_aim_crosshair_median_deg', 'career_aim_crosshair_spread_deg'];
  // The shown cards, in DESIGN order. A string is one metric's card; an array is a
  // multi-value card, one value per name.
  const ROWS = [
    'career_aim_ttd_ms',
    'career_aim_ttk_ms',
    'career_aim_ttfs_ms',
    CROSSHAIR,
    'career_aim_accuracy',
    'career_aim_head_accuracy',
    'career_aim_spray_accuracy',
    'career_aim_spotted_accuracy',
    'career_aim_spotted_head_accuracy',
    'career_counter_strafe_rate',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS.flat()] }));
  const sweep = table.sweep;

  const defs = $derived(table.defs);
  const { cellFor } = table;

  // The unit each row shows after its value (the catalog titles carry none).
  const UNITS = {
    career_aim_ttd_ms: ' ms',
    career_aim_ttk_ms: ' ms',
    career_aim_ttfs_ms: ' ms',
    career_aim_crosshair_median_deg: '°',
    career_aim_crosshair_spread_deg: '°',
  };

</script>

<div>
  <CardPile cls="prof-aim" label={S.profiles.aimHeading}>
    {#each ROWS as row (Array.isArray(row) ? row[0] : row)}
      {#if Array.isArray(row)}
        <StatCard label={S.profiles.aimCrosshairHeading} labelTitle={defs.get(row[0])?.doc} title={defs.get(row[0])?.doc}>
          {#snippet valueSlot()}
            {#each row as name, i (name)}
              {#if i > 0}<span class="prof-sigma-sep">{S.profiles.p1SigmaSymbol}</span>{/if}
              <MetricCell pres={cellFor(name, '')} format={cellFormat(defs, name, UNITS[name])} />
            {/each}
          {/snippet}
        </StatCard>
      {:else}
        <MetricStatCard name={row} {defs} pres={cellFor(row, '')} format={cellFormat(defs, row, UNITS[row])} />
      {/if}
    {/each}
  </CardPile>
</div>

<style>
  .prof-sigma-sep {
    margin: 0 4px;
  }
</style>
