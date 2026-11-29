<script>
  import { S, fmtMetric, fmtPercent } from 'spectra/helpers';
  import { splitTable } from 'spectra/helpers';
  // Aim and engagements (builtin profile panel, DESIGN 5.12 P8): the aim_* values for
  // the context's player, all time. The view orders, labels and formats the fetched
  // values; it computes nothing. The partial-coverage badge shows when the stored
  // encounter-window coverage (aim_window_coverage) is below COVERAGE_MIN.
  import { MetricTd } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The shown rows, in DESIGN order.
  const ROWS = [
    'aim_engagements',
    'aim_ttd_ms',
    'aim_ttk_ms',
    'aim_ttfs_ms',
    'aim_crosshair_median_deg',
    'aim_accuracy',
    'aim_head_accuracy',
    'aim_spray_accuracy',
  ];
  const COVERAGE = 'aim_window_coverage';
  // Below this share (a fraction, as stored) of engagements with a sampled encounter window, the badge shows.
  const COVERAGE_MIN = 0.9;

  const table = splitTable(() => ({ spectra, steamId, seeds: [...ROWS, COVERAGE] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);
  const { cellFor } = table;

  // The stored fraction (not the table's percent-scaled value): the badge compares it with COVERAGE_MIN.
  const coverage = $derived(reads.get(COVERAGE)?.rows?.find((r) => r.dim === '')?.value ?? null);

  // A table cell formats the percent-scaled value (fmtPercent); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };
</script>

<div>
  <h2>{S.profiles.aimHeading}</h2>
  {#if coverage != null && coverage < COVERAGE_MIN}
    <p
      class="badge partial-coverage"
      title={defs.get(COVERAGE)?.doc}
      data-coverage={coverage}
    >{S.fill(S.profiles.aimPartialCoverage, { pct: fmtMetric(coverage, 'percent') })}</p>
  {/if}
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profiles.thAimMetric}</th>
        <th scope="col" class="num">{S.profiles.thAimValue}</th>
      </tr>
    </thead>
    <tbody>
      {#each ROWS as name (name)}
        <tr>
          <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
          <MetricTd
            pres={cellFor(name, '')}
            format={cellFormat(name)}
            chip={sweep.chip(defs.get(name))}
          />
        </tr>
      {/each}
    </tbody>
  </table>
</div>
