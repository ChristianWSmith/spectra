<script>
  import PendingDot from './PendingDot.svelte';
  import { slotState } from './slotstate.js';
  // Slot: one value on screen, from one read. The read is a spectra.metric read (MetricRead) or a
  // progressive slot, or undefined while it has not arrived. It draws the blue pending dot while in
  // flight (or behind with nothing stored), the formatted value when fresh, a yellow dot for no data
  // (or the fallback text when asked), a red dot when it failed, a red dot for not applicable, and
  // nothing once its owner has gone. The normalization is slotstate.js.
  //   read      the read (undefined: not arrived yet)
  //   format    applied to the value (default String)
  //   fallback  text shown for no data, in place of the yellow dot (default: none, the dot)
  //   failed    the error text, in place of the read's own error (the red dot carries no text)
  //   box       passed to the dot (the box form)
  let { read = undefined, format = String, fallback = null, failed = null, box = false } = $props();
  const s = $derived(slotState(read, { format, fallback, failed }));
  // The dot's tone for each state (PendingDot's tone prop); constants, so the markup names no literal.
  const NODATA = 'nodata';
  const FAILED = 'failed';
  const NA = 'na';
</script>

{#if s.kind === 'pending'}
  <PendingDot {box} />
{:else if s.kind === 'value'}
  {s.text}
{:else if s.kind === 'fallback'}
  {#if s.text != null}{s.text}{:else}<PendingDot {box} tone={NODATA} />{/if}
{:else if s.kind === 'error'}
  <PendingDot {box} tone={FAILED} />
{:else if s.kind === 'na'}
  <PendingDot {box} tone={NA} />
{/if}
