<script>
  import { S, fmtMetric, fmtPercent, splitTable, StatCard, MetricCell } from 'spectra/helpers';
  // Style (builtin profile panel, DESIGN 5.7 P3). The career style metrics for the
  // context's player, all time (the Profile's scope does not reach this panel), in the DESIGN's two groups: frequencies per round, and
  // shares of a stated total. Each value is a stored metric in its own card, formatted with its
  // own format; an absent row is the dash. The view orders, groups, labels and formats the
  // fetched values; it computes nothing (no ratio, no sum, no difference).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each card is one career style metric.
  const GROUPS = [
    {
      key: 'frequency',
      label: S.profilePanels.styleFrequencyGroup,
      names: ['career_opening_attempt_rate', 'career_trade_involvement_per_round'],
    },
    {
      key: 'share',
      label: S.profilePanels.styleShareGroup,
      names: ['career_utility_enabled_kill_share', 'career_damage_share', 'career_assist_share'],
    },
    {
      key: 'rounds',
      label: S.profilePanels.styleRoundsGroup,
      names: ['kill_conversion', 'dmg_no_kill', 'rounds_with_assist'],
    },
  ];
  const SEEDS = GROUPS.flatMap((g) => g.names);

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // A percent cell is already scaled (splitTable's dimValue); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div class="prof-style">
  <h2>{S.profilePanels.styleHeading}</h2>
  {#each GROUPS as group (group.key)}
    <section class="prof-style-group">
      <h3>{group.label}</h3>
      <div class="prof-cards">
        {#each group.names as name (name)}
          <StatCard label={defs.get(name)?.title || name} labelTitle={defs.get(name)?.doc} title={defs.get(name)?.doc}>
            {#snippet valueSlot()}
              <MetricCell pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
            {/snippet}
          </StatCard>
        {/each}
      </div>
    </section>
  {/each}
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
</style>
