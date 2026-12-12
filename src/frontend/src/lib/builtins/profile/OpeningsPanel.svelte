<script>
  import { S, MetricStatCard, CardPile, splitTable } from 'spectra/helpers';
  // Openings (builtin profile panel, DESIGN 5.8 P4). The headline cards read the
  // career opening rates (profile scope) for the context's player. The view orders,
  // labels and formats the fetched values; it computes nothing. Counts (opener wins,
  // attempts and deaths by side) are not shown: rates only. The per-match rates are the
  // panel beneath this one (profile-openings-bymatch), with the M-level side toggle and
  // the trade rates of DESIGN 5.8's Trades panel not shown yet.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The headline rows, in DESIGN order (profile scope, one value each).
  const HEADLINE = [
    'career_opening_attempt_pct',
    'career_opening_death_rate',
    'career_traded_opening_death_rate',
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: HEADLINE }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;
</script>

<div class="prof-openings">
  <CardPile cls="prof-cards" label={S.profilePanels.openingsHeading}>
    {#each HEADLINE as name (name)}
      <MetricStatCard name={name} {defs} pres={cellFor(name, '')} />
    {/each}
  </CardPile>
</div>
