<script>
  import Donut from './Donut.svelte';
  import MetricCell from './MetricCell.svelte';
  import { fmtPercent } from '../fmt.js';
  // RateRing: a percent rate as a ring (Donut) with its figure in the centre. A value
  // presentation (`pres.kind === 'value'`) draws the ring; any other state (the dot)
  // draws the MetricCell of that presentation. `prefix`, when given, leads the ring's accessible
  // name ("prefix: 55%"); the figure is always the formatted percent.
  // `side` ('ct' or 't') colours the ring in that side's colour (Donut).
  let { pres, prefix = '', side = '' } = $props();
</script>

{#if pres.kind === 'value'}
  {const text = $derived(fmtPercent(pres.value))}
  <Donut value={pres.value} label={prefix ? `${prefix}: ${text}` : text} {text} {side} />
{:else}
  <MetricCell {pres} format={fmtPercent} />
{/if}
