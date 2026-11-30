<script>
  // EChart — the one chart surface for every chart in Profile and Match (DESIGN 7.7,
  // IMPLEMENTATION Q10). It owns the ECharts instance, the house style and the two
  // accessibility rules every chart must meet: a one-sentence text summary for
  // screen readers, and a "View as table" control that shows the underlying values.
  //
  // Props:
  //   option   the ECharts option (house style is merged in by withHouseStyle)
  //   summary  one sentence stating the range and direction (screen readers)
  //   columns  [{ key, label }] for the table view
  //   rows     the underlying values, one object per row, keyed by column key
  //   height   pixel height of the plot (default 280, the 7.7 standard)
  //   captionHidden  true keeps the summary for screen readers only (no visible caption)
  import { onMount, onDestroy } from 'svelte';
  import * as echarts from 'echarts/core';
  import { LineChart, BarChart, ScatterChart, HeatmapChart, CustomChart } from 'echarts/charts';
  import {
    GridComponent,
    LegendComponent,
    TooltipComponent,
    MarkLineComponent,
    MarkPointComponent,
    DatasetComponent,
  } from 'echarts/components';
  import { SVGRenderer } from 'echarts/renderers';
  import * as S from '../strings/index.js';
  import { withHouseStyle, prefersReducedMotion } from '../echartstyle.js';

  echarts.use([
    LineChart,
    BarChart,
    ScatterChart,
    HeatmapChart,
    CustomChart,
    GridComponent,
    LegendComponent,
    TooltipComponent,
    MarkLineComponent,
    MarkPointComponent,
    DatasetComponent,
    SVGRenderer,
  ]);

  let { option = {}, summary = '', columns = [], rows = [], height = 280, captionHidden = false } = $props();

  let showTable = $state(false);
  let host = $state(null);
  let chart = null;
  let observer = null;

  onMount(() => {
    chart = echarts.init(host, null, { renderer: 'svg' });
    chart.setOption(withHouseStyle(option, { reducedMotion: prefersReducedMotion() }), true);
    observer = new ResizeObserver(() => chart && chart.resize());
    observer.observe(host);
  });

  // Each new option replaces the chart's option; the update animation is off (7.7).
  $effect(() => {
    const next = withHouseStyle(option, { reducedMotion: prefersReducedMotion() });
    if (chart) chart.setOption(next, true);
  });

  onDestroy(() => {
    if (observer) observer.disconnect();
    if (chart) chart.dispose();
    chart = null;
  });
</script>

<figure class="echart">
  <div class="plot" style:height="{height}px" role="img" aria-label={summary} bind:this={host}></div>
  {#if summary}
    <figcaption class="summary" class:sr-only={captionHidden}>{summary}</figcaption>
  {/if}
  <button type="button" class="table-toggle" aria-expanded={showTable} onclick={() => (showTable = !showTable)}>
    {showTable ? S.common.chartHideTable : S.common.chartViewAsTable}
  </button>
  {#if showTable}
    <table class="values">
      <thead>
        <tr>
          {#each columns as col (col.key)}
            <th scope="col">{col.label}</th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each rows as row, i (i)}
          <tr>
            {#each columns as col (col.key)}
              <td>{row[col.key] ?? S.common.chartEmptyCell}</td>
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</figure>

<style>
  .echart {
    margin: 0;
  }
  .plot {
    width: 100%;
  }
  .summary {
    font-size: 12px;
    color: var(--fg-muted, inherit);
  }
  .table-toggle {
    font-size: 12px;
  }
  .values {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }
  .values th,
  .values td {
    text-align: left;
    padding: 2px 6px;
    border-bottom: 1px solid var(--border, currentColor);
  }
</style>
