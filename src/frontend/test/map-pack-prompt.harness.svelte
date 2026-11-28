<script>
  // Test harness for MapPackPrompt: mounts one instance, exposes its
  // maybePrompt() to the driver through globalThis, and mirrors the bound
  // `active` flag (App hides the work pill while it is true).
  import MapPackPrompt from './mappackprompt-bundle.js';

  let dlg = $state(null);
  let active = $state(false);

  globalThis.__prompt = {
    maybePrompt: () => {
      if (!dlg) throw new Error('MapPackPrompt not mounted');
      return dlg.maybePrompt();
    },
  };
  globalThis.__active = () => active;
</script>

<MapPackPrompt bind:this={dlg} bind:active />
