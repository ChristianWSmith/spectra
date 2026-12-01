<script>
  import StatCard from './StatCard.svelte';
  import MetricCell from './MetricCell.svelte';
  import { cellFormat } from '../builtins/profile/shared.js';
  // MetricStatCard: one stored metric as a stat card. The label, its tooltip and the cell's
  // tooltip are the catalog definition's (title, doc); the value is the MetricCell of `pres`
  // (the caller's presentation of the read, sweep.chip as `chip`), formatted by the metric's own
  // catalog format (`format` overrides it). `defs` is the Map of catalog definitions by metric name.
  let { name, defs, pres, chip = null, format = null } = $props();
  const def = $derived(defs.get(name));
</script>

<StatCard label={def?.title || name} labelTitle={def?.doc} title={def?.doc}>
  {#snippet valueSlot()}
    <MetricCell {pres} format={format ?? cellFormat(defs, name)} {chip} />
  {/snippet}
</StatCard>
