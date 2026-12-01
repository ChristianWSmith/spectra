<script>
  import { S, fmtMetric, fmtPercent } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // Trades (builtin profile panel, the Combat tab's Trades sub-tab, CR-121): the career trade
  // metrics for the context's player, all time. The profile stores five trade rates: the career
  // trade rate (trade kills over trade opportunities), the trade-kill share (trade kills over
  // kills, shown beside the trade rate), the trade involvement per round, the trade attempt rate
  // and the traded-death rate. Trade opportunities, trade kills, traded deaths and untraded deaths
  // are counts and are not shown (the opportunities are not on the trade rate card). The view
  // orders, labels and formats the fetched values; it computes nothing.
  import { StatCard, MetricCell } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The shown rows, in DESIGN order.
  const ROWS = [
    'career_trade_rate',
    'career_kill_after_death_share',
    'career_trade_involvement_per_round',
    'career_trade_attempt_rate',
    'career_trade_rate_deaths',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // A card formats the percent-scaled value (fmtPercent); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.combat.tradesHeading}</h2>
  <div class="stat-grid prof-trades">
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
  .prof-trades {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
  }
  .prof-trades :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 10rem;
    text-align: center;
    align-items: center;
  }
</style>
