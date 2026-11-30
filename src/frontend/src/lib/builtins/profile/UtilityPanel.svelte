<script>
  import { S, fmtMetric, fmtPercent, splitTable, StatCard, MetricCell } from 'spectra/helpers';
  // Utility (builtin profile panel, DESIGN 5.11 P7). The career utility metrics for the
  // context's player, all time (the Profile's scope does not reach this panel), in two groups:
  // Effect, Thrown (the career grenade counts), and Mistakes (self-flashes, times flashed, team
  // flash rate and the unused utility per round and per death). Each value is the stored metric,
  // formatted with its own format, in a card; an absent row is the dash. The view orders,
  // groups, labels and formats the fetched values; it computes nothing (no ratio, no sum, no
  // difference). The Thrown group shows the career grenade counts as stored.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each row is one profile-scope career metric.
  const GROUPS = [
    {
      key: 'effect',
      label: S.profilePanels.utilityEffectGroup,
      cls: '',
      names: [
        'career_flashes_thrown',
        'career_flash_success_rate',
        'career_enemies_blinded_per_flash',
        'career_enemy_blind_time_per_flash',
        'career_flash_assists',
        'career_blind_kills',
        'career_utility_damage_per_round',
        'career_he_damage_per_he',
      ],
    },
    {
      key: 'thrown',
      label: S.profilePanels.utilityThrownGroup,
      cls: '',
      names: ['career_decoys_thrown', 'career_he_thrown', 'career_molotovs_thrown', 'career_smokes_thrown'],
    },
    {
      key: 'mistakes',
      label: S.profilePanels.utilityMistakesGroup,
      cls: '',
      names: [
        'career_self_flashes',
        'flashed_times',
        'career_team_flash_rate',
        'career_unused_utility_per_round',
        'career_unused_utility_value_per_death',
      ],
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

<div class="prof-utility">
  <h2>{S.profilePanels.utilityHeading}</h2>
  {#each GROUPS as group (group.key)}
    <section class="prof-utility-group {group.cls}">
      <h3>{group.label}</h3>
      <div class="stat-grid prof-utility-cards">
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
  /* Cards compact to their content and centred (the card policy). */
  .prof-utility-cards {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
  }
  .prof-utility-cards :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 10rem;
    text-align: center;
    align-items: center;
  }
</style>
