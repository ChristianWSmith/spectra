<script>
  import { DASH } from '../fmt.js';
  // MetricCell — the body of a stored-value table cell, drawn from one
  // presentation (metricstate.js metricPresentation): the formatted value, the
  // dash for no value, or the state. A state is drawn as a chip when `chip`
  // (the progress and stage props, sweep.chip) is given, and as its word from
  // `words` otherwise.
  import StatusChip from './StatusChip.svelte';

  let { pres, format, chip = null, words = null } = $props();
</script>

{#if pres.kind === 'value'}{format(pres.value)}{:else if pres.kind === 'pending'}<span class="pending-dot" role="img" aria-label={pres.label}></span>{:else if pres.kind === 'nodata'}{DASH}{:else if chip}<StatusChip status={pres.state} title={pres.title} {...chip} />{:else}{(words && words[pres.state]) || pres.state}{/if}

<style>
  /* The pending marker (a read still in flight): the best-in-column dot's geometry (6 px, round, at
     the cell's edge, as the Match scoreboard), in the CT side colour. */
  .pending-dot {
    display: inline-block;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ct);
    vertical-align: middle;
  }
</style>
