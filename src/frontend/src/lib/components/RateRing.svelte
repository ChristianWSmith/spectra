<script>
  import Donut from './Donut.svelte';
  import MetricCell from './MetricCell.svelte';
  import { fmtPercent } from '../fmt.js';
  // RateRing: a percent rate as a ring (Donut) with its figure in the centre. A value
  // presentation (`pres.kind === 'value'`) draws the ring; any other state (the dash, a state chip)
  // draws the MetricCell of that presentation. `prefix`, when given, leads the ring's accessible
  // name ("prefix: 55%"); the figure is always the formatted percent.
  let { pres, chip = null, prefix = '' } = $props();
</script>

{#if pres.kind === 'value'}
  {@const text = fmtPercent(pres.value)}
  <Donut value={pres.value} label={prefix ? `${prefix}: ${text}` : text} {text} />
{:else}
  <MetricCell {pres} format={fmtPercent} {chip} />
{/if}
