<script>
  // The Heatmaps content, mounted by the Positioning tab (the Heatmaps tab was
  // folded into it, owner decision 2026-11-29). It
  // composes its panels and reads nothing itself: the card (HeatmapsPanel)
  // reads the match from the context it inherits. The Match tab mounts this
  // with `context` = { matchId }.
  let { spectra } = $props();
</script>

<spectra.Child name="match-heatmap" />
