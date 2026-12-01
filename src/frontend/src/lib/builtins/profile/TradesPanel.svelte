<script>
  import { S } from 'spectra/helpers';
  import { splitTable, MetricStatCard } from 'spectra/helpers';
  // Trades (builtin profile panel, the Combat tab's Trades sub-tab, CR-121): the career trade
  // metrics for the context's player, all time. The profile stores five trade rates: the career
  // trade rate (trade kills over trade opportunities), the trade-kill share (trade kills over
  // kills, shown beside the trade rate), the trade involvement per round, the trade attempt rate
  // and the traded-death rate. Trade opportunities, trade kills, traded deaths and untraded deaths
  // are counts and are not shown (the opportunities are not on the trade rate card). The view
  // orders, labels and formats the fetched values; it computes nothing.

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

</script>

<div>
  <h2>{S.combat.tradesHeading}</h2>
  <div class="stat-grid prof-trades">
    {#each ROWS as name (name)}
      <MetricStatCard name={name} {defs} pres={cellFor(name, '')} chip={sweep.chip(defs.get(name))} />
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
