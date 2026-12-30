<script>
  // The map XvY panel (builtin map-xvy): one matrix of CT win % per alive state. Rows are the
  // T alive players (descending, 5 at the top, down to 0), columns the CT alive players
  // (descending, 5 at the left, no 0 column: the last CT death always ends the round as a T
  // win). A round reaches a state at freeze end and after each kill; a state no round reached
  // is a dash. Each cell is a two-phase mix from the T colour (0%) to the CT colour (100%), laid
  // over the page at a fixed 40% so its text keeps the page's contrast on every fill.
  import { S, DASH, fmtMetric, liveMetrics, whileCurrent } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');
  const NAME = 'map_xvy_win_pct';

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      spectra.readMetricsAsReady([NAME], (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  // The CT subject's fresh rows; each carries its state as dim "ct v t" (CT alive v T alive).
  const rows = $derived.by(() => {
    const r = reads.get(NAME);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows.filter((x) => x.subject === 'ct') : [];
  });
  // The largest alive count in the data, at least one, so the grid covers every state drawn.
  const top = $derived(
    Math.max(
      1,
      ...rows.flatMap((r) => String(r.dim).split('v').map((x) => Number(x)).filter((x) => Number.isFinite(x))),
    ),
  );
  const tRows = $derived(Array.from({ length: top + 1 }, (_, i) => top - i));
  const ctCols = $derived(Array.from({ length: top }, (_, i) => top - i));
  const byState = $derived(new Map(rows.map((r) => [r.dim, r])));
  // The CT share of the mix: 0 is the T colour, 100 the CT colour, and every cell sits at the same
  // alpha, so the text never sits on a saturated fill.
  function mixOf(value) {
    return Math.round(Math.min(1, Math.max(0, value)) * 100);
  }
</script>

{#if mapName}
  <div class="map-xvy">
    {#if rows.length === 0}
      <p class="muted">{S.maps.xvyEmpty}</p>
    {:else}
      <div class="xvy-grid" style="grid-template-columns: max-content repeat({ctCols.length}, minmax(0, 1fr));">
        <div class="xvy-corner"></div>
        <div class="xvy-axis" style="grid-column: span {ctCols.length};">{S.maps.xvyColHead}</div>
        <div class="xvy-corner xvy-rowhead">{S.maps.xvyRowHead}</div>
        {#each ctCols as ct (ct)}
          <div class="xvy-head num">{ct}</div>
        {/each}
        {#each tRows as t (t)}
          <div class="xvy-head xvy-rowhead num">{t}</div>
          {#each ctCols as ct (ct)}
            {const c = $derived(byState.get(`${ct}v${t}`))}
            {#if c && Number.isFinite(c.value)}
              <div class="xvy-cell" style="--xvy-ct: {mixOf(c.value)}%;">
                <span class="xvy-pct">{fmtMetric(c.value, 'percent')}</span>
                <small class="xvy-n muted">
                  {#if Number(c.extra?.rounds) === 1}
                    {S.fill(S.maps.sampleRound, { n: fmtMetric(c.extra?.rounds, 'int') })}
                  {:else}
                    {S.fill(S.maps.sampleRounds, { n: fmtMetric(c.extra?.rounds, 'int') })}
                  {/if}
                </small>
              </div>
            {:else}
              <div class="xvy-cell xvy-empty">{DASH}</div>
            {/if}
          {/each}
        {/each}
      </div>
    {/if}
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}

<style>
  .xvy-grid {
    display: grid;
    gap: 2px;
    align-items: start;
    overflow-x: auto;
  }
  .xvy-corner,
  .xvy-axis,
  .xvy-head {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem 0.5rem;
    font-weight: 600;
  }
  .xvy-rowhead {
    justify-content: flex-end;
  }
  /* A compact fixed-height row cell: the mix of the two side colours (T to CT by --xvy-ct), laid
     over the page at 40% so the figure and the count read in both themes. */
  .xvy-cell {
    height: 3rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    border-radius: 4px;
    min-width: 0;
    background: color-mix(in srgb, color-mix(in srgb, var(--ct) var(--xvy-ct), var(--t)) 40%, transparent);
  }
  .xvy-pct {
    font-size: 1rem;
    font-weight: 700;
    line-height: 1.1;
  }
  .xvy-n {
    font-size: 0.7rem;
  }
</style>
