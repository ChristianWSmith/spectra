<script>
  // Test probe for spectra.loadForMatch: a match load that always fails, with no failure
  // handler, so the failure must reach the frame banner.
  import { untrack } from 'svelte';
  let { spectra, context } = $props();
  // untrack: the load is set up once, from the props as they are at mount.
  $effect(() => untrack(() => spectra.loadForMatch(
    () => context.matchId,
    () => Promise.reject(new Error('probe match load failed')),
    () => {},
  )));
</script>

<p>load body</p>
