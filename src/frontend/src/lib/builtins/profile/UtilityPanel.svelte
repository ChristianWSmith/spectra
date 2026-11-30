<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtMetric, fmtPercent, splitTable, StatCard, MetricCell } from 'spectra/helpers';
  // Utility (builtin profile panel, DESIGN 5.11 P7). The career utility metrics for the
  // context's player, all time, in the DESIGN's groups: effect, cost to team, waste, and
  // the thrown counts. Each value is the stored metric, formatted with its own format, in a
  // card; an absent row is the dash. The view orders, groups, labels and formats the fetched
  // values; it computes nothing (no ratio, no sum, no difference). The team flash count and
  // team flash time are not shown (no profile-scope metric for them on main).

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
      key: 'cost',
      label: S.profilePanels.utilityCostGroup,
      cls: 'muted',
      names: ['career_self_flashes'],
    },
    {
      key: 'waste',
      label: S.profilePanels.utilityWasteGroup,
      cls: '',
      names: ['career_unused_utility_per_round'],
    },
    {
      key: 'thrown',
      label: S.profilePanels.utilityThrownGroup,
      cls: '',
      names: ['career_smokes_thrown', 'career_he_thrown', 'career_molotovs_thrown', 'career_decoys_thrown'],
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
  <ProfileBasis />
  {#each GROUPS as group (group.key)}
    <section class="prof-utility-group {group.cls}">
      <h3>{group.label}</h3>
      <div class="stat-grid">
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
