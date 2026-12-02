<script>
  import PendingDot from './PendingDot.svelte';
  import { DASH } from '../fmt.js';
  import { slotState } from './slotstate.js';
  // Slot: one value on screen, from one read. The read is a spectra.metric read (MetricRead) or a
  // progressive slot, or undefined while it has not arrived. It draws the pending dot while in flight,
  // the formatted value when fresh, the dash for no data or behind, the error text when it failed,
  // and nothing once its owner has gone. The normalization is slotstate.js.
  //   read      the read (undefined: not arrived yet)
  //   format    applied to the value (default String)
  //   fallback  the text for no data or behind (default: the dash)
  //   failed    the error text, in place of the read's own error
  //   box       passed to the pending dot (the box form)
  let { read = undefined, format = String, fallback = DASH, failed = null, box = false } = $props();
  const s = $derived(slotState(read, { format, fallback, failed }));
</script>

{#if s.kind === 'pending'}<PendingDot {box} />{:else if s.kind !== 'empty'}{s.text}{/if}
