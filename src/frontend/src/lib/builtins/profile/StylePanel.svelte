<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Style (builtin profile panel, DESIGN 5.7 P3). The career style metrics for the
  // context's player, all time, in the DESIGN's two groups: frequencies per round, and
  // shares of a stated total. Each value is the stored metric, formatted with its own
  // format; an absent row is the dash. The view orders, groups, labels and formats the
  // fetched values; it computes nothing (no ratio, no sum, no difference).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each row is one career style metric.
  const GROUPS = [
    {
      key: 'frequency',
      label: S.profilePanels.styleFrequencyGroup,
      names: ['career_opening_attempt_rate', 'career_trade_involvement_per_round'],
    },
    {
      key: 'share',
      label: S.profilePanels.styleShareGroup,
      names: ['career_kill_after_death_share', 'career_utility_enabled_kill_share', 'career_damage_share', 'career_assist_share'],
    },
  ];
  const SEEDS = GROUPS.flatMap((g) => g.names);

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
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
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thStyleMetric}</th>
          <th scope="col" class="num">{S.profilePanels.thStyleValue}</th>
        </tr>
      </thead>
      <tbody>
        {#each GROUPS as group (group.key)}
          <tr class="prof-style-group">
            <th scope="colgroup" colspan="2">{group.label}</th>
          </tr>
          {#each group.names as name (name)}
            <tr>
              <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
              <MetricTd pres={cellFor(name, '')} format={cellFormat(name)} />
            </tr>
          {/each}
        {/each}
      </tbody>
    </table>
  </div>
</div>
