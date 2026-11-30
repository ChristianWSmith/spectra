<script>
  // The basis line of a Player Profile panel (R-SCOPE, PF-01). The Profile no longer says
  // "All time" (CR3-161): a panel shows this line only when it passes its own `text`, for a
  // fixed recent window. Otherwise it renders nothing. The Profile's scope follows only the
  // Trend (CR-112), so this line never reads the scope.
  let { text = '' } = $props();
</script>

{#if text}<p class="muted prof-basis">{text}</p>{/if}

<style>
  .prof-basis {
    margin: 0 0 6px;
    font-size: 12px;
  }
</style>
