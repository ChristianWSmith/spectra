<script>
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Utility (builtin profile panel, DESIGN 5.11 P7). The career utility metrics (profile
  // scope) for the context's player, in the DESIGN's groups: effect, cost to team, waste,
  // and the thrown counts. Each value is the stored metric, formatted with its own format;
  // an absent row is the dash. The view orders, groups, labels and formats the fetched
  // values; it computes nothing (no ratio, no sum). The baseline column is not shown yet
  // (a utility baseline needs live statements, a separate metric task). The team flash
  // count and team flash time are not shown (no profile-scope metric for them on main).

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
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thUtilityMetric}</th>
        <th scope="col" class="num">{S.profilePanels.thUtilityValue}</th>
      </tr>
    </thead>
    <tbody>
      {#each GROUPS as group (group.key)}
        <tr class="prof-utility-group {group.cls}">
          <th scope="colgroup" colspan="2">{group.label}</th>
        </tr>
        {#each group.names as name (name)}
          <tr>
            <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
            <MetricTd pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
          </tr>
        {/each}
      {/each}
    </tbody>
  </table>
</div>
