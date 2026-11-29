<script>
  // The Combat tab. It composes
  // its panels: the kill tags (duels), the clutches, the trades, the M6 duels and the M10
  // weapons. Each panel reads the match from the context it inherits and loads its own data.
  let { spectra } = $props();
</script>

<div class="view comb-view tab-root">
  <spectra.Child name="match-combat-kill-tags" />
  <spectra.Child name="match-combat-clutches" />
  <spectra.Child name="match-trades" />
  <spectra.Child name="match-duels" />
  <spectra.Child name="match-weapons" />
</div>
