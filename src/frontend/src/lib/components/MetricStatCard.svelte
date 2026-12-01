<script>
  import StatCard from './StatCard.svelte';
  import MetricCell from './MetricCell.svelte';
  import RateRing from './RateRing.svelte';
  import { cellFormat } from '../builtins/profile/shared.js';
  // MetricStatCard: one stored metric as a stat card. The label, its tooltip and the cell's
  // tooltip are the catalog definition's (title, doc); the value is the MetricCell of `pres`
  // (the caller's presentation of the read, sweep.chip as `chip`), formatted by the metric's own
  // catalog format (`format` overrides it). `defs` is the Map of catalog definitions by metric name.
  // A percent metric is a single percentage, so its card is a ring (RateRing, the shared Donut)
  // with the value in the centre; its dash or state chip still draws as the MetricCell.
  let { name, defs, pres, chip = null, format = null } = $props();
  const def = $derived(defs.get(name));
  const ring = $derived(def?.format === 'percent');
</script>

<StatCard label={def?.title || name} labelTitle={def?.doc} title={def?.doc}>
  {#snippet valueSlot()}
    {#if ring}
      <RateRing {pres} {chip} prefix={def?.title || name} />
    {:else}
      <MetricCell {pres} format={format ?? cellFormat(defs, name)} {chip} />
    {/if}
  {/snippet}
</StatCard>
