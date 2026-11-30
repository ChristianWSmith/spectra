<script>
  import { S, fmtInt, fmtMetric, fmtPercent, splitTable, MetricCell, StatCard } from 'spectra/helpers';
  // Economy (builtin profile panel, DESIGN 5.10 P6). Per buy class for the context's player,
  // in the class order save, pistol, eco, force, full: one card each, with the round win rate
  // (buy_class_win_rate) as a percent ring and the round count (buy_class_rounds) underneath.
  // Both are profile-scope reads partitioned by class. A class with no row for this player is
  // the dash. The view orders, labels and formats the fetched values; it computes nothing (no
  // ratio, no sum). Semi-eco is not a buy class.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const CLASSES = [
    { key: 'save', label: S.economy.classSave },
    { key: 'pistol', label: S.economy.classPistol },
    { key: 'eco', label: S.economy.classEco },
    { key: 'force', label: S.economy.classForce },
    { key: 'full', label: S.economy.classFull },
  ];
  const WIN = 'career_buy_class_win_rate';
  const ROUNDS = 'career_buy_class_rounds';
  const EQUIP = 'career_buy_class_avg_equip';
  // The eco and force round win rate: one value over both classes, in a card after the classes.
  const ECO_FORCE = 'career_eco_force_win_rate';
  const SEEDS = [WIN, ROUNDS, EQUIP, ECO_FORCE];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;
</script>

<div class="prof-economy">
  <h2>{S.profilePanels.economyHeading}</h2>
  <div class="prof-cards">
    {#each CLASSES as cls (cls.key)}
      {@const win = cellFor(WIN, cls.key)}
      <StatCard label={cls.label} labelTitle={defs.get(WIN)?.doc} title={defs.get(WIN)?.doc}>
        {#snippet valueSlot()}
          {#if win.kind === 'value'}
            <span class="prof-ring" role="img" aria-label="{S.profilePanels.thEconWinRate}: {fmtPercent(win.value)}">
              <svg viewBox="0 0 36 36" aria-hidden="true">
                <circle class="prof-ring-track" cx="18" cy="18" r="15.915" />
                <circle class="prof-ring-slice" cx="18" cy="18" r="15.915" pathLength="100" stroke-dasharray="{win.value} 100" transform="rotate(-90 18 18)" />
              </svg>
              <span class="prof-ring-value">{fmtPercent(win.value)}</span>
            </span>
          {:else}
            <MetricCell pres={win} format={fmtPercent} chip={sweep.chip(defs.get(WIN))} />
          {/if}
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thEconRounds} <MetricCell pres={cellFor(ROUNDS, cls.key)} format={fmtInt} chip={sweep.chip(defs.get(ROUNDS))} /></span>
            <span>{S.profilePanels.thEconEquip} <MetricCell pres={cellFor(EQUIP, cls.key)} format={(v) => fmtMetric(v, 'currency')} chip={sweep.chip(defs.get(EQUIP))} /></span>
          </span>
        {/snippet}
      </StatCard>
    {/each}
    <StatCard label={defs.get(ECO_FORCE)?.title || ECO_FORCE} labelTitle={defs.get(ECO_FORCE)?.doc} title={defs.get(ECO_FORCE)?.doc}>
      {#snippet valueSlot()}
        <MetricCell pres={cellFor(ECO_FORCE, '')} format={fmtPercent} chip={sweep.chip(defs.get(ECO_FORCE))} />
      {/snippet}
    </StatCard>
  </div>
</div>

<style>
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
</style>
