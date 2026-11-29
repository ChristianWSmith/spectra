<script>
  import { S, fmtMetric, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Style (builtin profile panel, DESIGN 5.7 P3). The career style metrics (profile scope)
  // for the context's player, in the DESIGN's two groups: frequencies per round, and shares
  // of a stated total. Each value is the stored metric, formatted with its own format; an
  // absent row is the dash. The view orders, groups, labels and formats the fetched values;
  // it computes nothing (no ratio, no sum, no difference). The basis column names each
  // share's denominator from the catalog.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The groups, in DESIGN order. Each row is one profile-scope career metric.
  const GROUPS = [
    {
      key: 'frequency',
      label: S.profilePanels.styleFrequencyGroup,
      rows: [
        { name: 'career_opening_attempt_rate', basis: S.profilePanels.styleBasisPerRound },
        { name: 'career_trade_involvement_per_round', basis: S.profilePanels.styleBasisPerRound },
      ],
    },
    {
      key: 'share',
      label: S.profilePanels.styleShareGroup,
      rows: [
        { name: 'career_kill_after_death_share', basis: S.profilePanels.styleBasisOwnKills },
        { name: 'career_utility_enabled_kill_share', basis: S.profilePanels.styleBasisTeamKills },
        { name: 'career_damage_share', basis: S.profilePanels.styleBasisTeamDamage },
        { name: 'career_assist_share', basis: S.profilePanels.styleBasisTeamAssists },
      ],
    },
  ];
  const SEEDS = GROUPS.flatMap((g) => g.rows.map((r) => r.name));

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
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thStyleMetric}</th>
        <th scope="col" class="num">{S.profilePanels.thStyleValue}</th>
        <th scope="col">{S.profilePanels.thStyleBasis}</th>
      </tr>
    </thead>
    <tbody>
      {#each GROUPS as group (group.key)}
        <tr class="prof-style-group">
          <th scope="colgroup" colspan="3">{group.label}</th>
        </tr>
        {#each group.rows as row (row.name)}
          <tr>
            <td title={defs.get(row.name)?.doc}>{defs.get(row.name)?.title || row.name}</td>
            <MetricTd pres={cellFor(row.name, '')} format={cellFormat(row.name)} />
            <td>{row.basis}</td>
          </tr>
        {/each}
      {/each}
    </tbody>
  </table>
</div>
