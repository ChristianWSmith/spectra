<script>
  import { S, cellFormat, MetricStatCard, StatCard, MetricCell, CardPile, splitTable } from 'spectra/helpers';
  // Aim and engagements (builtin profile panel, DESIGN 5.12 P8): the aim_* values for
  // the context's player, all time. The view orders, labels and formats the fetched
  // values; it computes nothing. Each value is a card (the stat-grid pattern), with its unit.
  // The Aim tab mounts this panel once per sub-tab, with `stats` picking the card set:
  // SPEED (time-to-event and timing) above the by-weapon times, ACCURACY (precision
  // and placement) above the weapons table. A mount with no pick (a preview) shows
  // every card. The cards are the sub-tab's own — bare, the sub-tab is the heading.

  let { spectra, context, stats = 'all' } = $props();
  const steamId = $derived(context.steamId);

  // The crosshair placement card: the median and the spread, two values on one card (the
  // Career ADR card's pattern: the values in a row, a sigma between them).
  const CROSSHAIR = ['career_aim_crosshair_median_deg', 'career_aim_crosshair_spread_deg'];
  // Every card, in DESIGN order. A string is one metric's card; an array is a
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
  // The SPEED cards: the time-to-event stats and the counter-strafe timing. Every
  // other card on the panel is precision or placement, so the accuracy set is its
  // complement (the key of a multi-value card is its first metric).
  const SPEED = new Set([
    'career_aim_ttd_ms',
    'career_aim_ttk_ms',
    'career_aim_ttfs_ms',
    'career_counter_strafe_rate',
  ]);
  const keyOf = (row) => (Array.isArray(row) ? row[0] : row);
  const shown = $derived(
    stats === 'speed'
      ? ROWS.filter((row) => SPEED.has(keyOf(row)))
      : stats === 'accuracy'
        ? ROWS.filter((row) => !SPEED.has(keyOf(row)))
        : ROWS,
  );

  // Only the shown cards' metrics are read (the seeds follow `stats`).
  const table = splitTable(() => ({ spectra, steamId, seeds: [...shown.flat()] }));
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
  <CardPile cls="prof-aim">
    {#each shown as row (keyOf(row))}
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
