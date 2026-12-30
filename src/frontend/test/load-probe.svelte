<script>
  // Test probe for spectra.loadForMatch: a match load that always fails, with no failure
  // handler, so the failure must reach the frame banner.
  import { untrack } from 'svelte';
  let { spectra, context } = $props();
  // The same call as before, evaluated at setup; untrack makes the props it reads
  // non-reactive for the effect (the warning gate's state_referenced_locally).
  $effect(untrack(() => spectra.loadForMatch(
    () => context.matchId,
    () => Promise.reject(new Error('probe match load failed')),
    () => {},
  )));
</script>

<p>load body</p>
