<script>
  // EChart — the one chart surface for every chart in Profile and Match (DESIGN 7.7,
  // IMPLEMENTATION Q10). It owns the ECharts instance, the house style and the two
  // accessibility rules every chart must meet: a one-sentence text summary for
  // screen readers. (The "View as table" control was removed; see sprint T20, T24, T46.)
  //
  // Props:
  //   option   the ECharts option (house style is merged in by withHouseStyle)
  //   summary  one sentence stating the range and direction (screen readers)
  //   height   pixel height of the plot (default 280, the 7.7 standard)
  //   captionHidden  true keeps the summary for screen readers only (no visible caption)
  //   onselect  OPTIONAL: a clicked element's params (bar, point, …) handed over —
  //     e.g. a chart bar opening the round behind it. Absent, no relay is fired and
  //     the chart behaves exactly as before (strictly additive).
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
  import { withHouseStyle, prefersReducedMotion } from '../echartstyle.js';
  import { bumpResizeProbe } from '../resizeprobe.js';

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

  let { option = {}, summary = '', height = 280, captionHidden = false, onselect = null } = $props();

  let host = $state(null);
  let chart = null;
  let observer = null;

  // The one click relay: reads the CURRENT onselect prop, so a handler that
  // changes between renders is the one fired. No handler → no-op.
  function onChartClick(params) {
    if (onselect) onselect(params);
  }

  onMount(() => {
    chart = echarts.init(host, null, { renderer: 'svg' });
    chart.setOption(withHouseStyle(option, { reducedMotion: prefersReducedMotion() }), true);
    chart.on('click', onChartClick);
    observer = new ResizeObserver(scheduleResize);
    observer.observe(host);
  });

  // A burst of observer callbacks (one layout change reports every observed box, and a
  // window drag reports each step) does ONE resize: the first callback schedules a frame,
  // the rest of the burst joins it, and the frame reads the host's size as it is then, so
  // the size drawn is the final one.
  let resizeFrame = 0;
  function scheduleResize() {
    bumpResizeProbe('echart.observer');
    if (resizeFrame) return;
    resizeFrame = requestAnimationFrame(() => {
      resizeFrame = 0;
      if (!chart) return;
      bumpResizeProbe('echart.resize');
      chart.resize();
    });
  }

  // Each new option replaces the chart's option; the update animation is off (7.7).
  $effect(() => {
    const next = withHouseStyle(option, { reducedMotion: prefersReducedMotion() });
    if (chart) chart.setOption(next, true);
  });

  onDestroy(() => {
    if (observer) observer.disconnect();
    if (resizeFrame) cancelAnimationFrame(resizeFrame);
    resizeFrame = 0;
    if (chart) {
      chart.off('click', onChartClick);
      chart.dispose();
    }
    chart = null;
  });
</script>

<figure class="echart">
  <div class="plot" style:height="{height}px" role="img" aria-label={summary} bind:this={host}></div>
  {#if summary}
    <figcaption class={["summary", { "sr-only": captionHidden }]}>{summary}</figcaption>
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
</style>
