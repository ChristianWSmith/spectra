<script>
  // MetricCell — the body of a stored-value table cell, drawn from one
  // presentation (metricstate.js metricPresentation): the formatted value, or the
  // Slot's dot for the state. Pending is the grey dot, no data the yellow dot, and
  // a failed read the red dot (the only chip state the presentation keeps).
  import PendingDot from './PendingDot.svelte';

  let { pres, format } = $props();
  // The dot's tone per state: constants, so the markup names no literal (as Slot.svelte does).
  const NODATA = 'nodata';
  const FAILED = 'failed';
</script>

{#if pres.kind === 'value'}{format(pres.value)}{:else if pres.kind === 'pending'}<PendingDot />{:else if pres.kind === 'nodata'}<PendingDot tone={NODATA} />{:else}<PendingDot tone={FAILED} />{/if}

<style>
  /* The pending marker (a read still in flight): the best-in-column dot's geometry (6 px, round, at
     the cell's edge, as the Match scoreboard), in the neutral grey (--muted). */
</style>
