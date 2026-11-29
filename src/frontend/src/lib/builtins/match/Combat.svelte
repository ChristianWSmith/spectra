<script>
  // The Combat tab. It composes
  // its three panels: the kill tags (duels), the clutches and the trades. Each panel
  // reads the match from the context it inherits and loads its own data.
  let { spectra } = $props();
</script>

<div class="view comb-view tab-root">
  <spectra.Child name="match-combat-kill-tags" />
  <spectra.Child name="match-combat-clutches" />
  <spectra.Child name="match-trades" />
</div>
