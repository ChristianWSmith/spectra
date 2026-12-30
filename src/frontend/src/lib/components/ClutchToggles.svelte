<script>
  // ClutchToggles: the won / lost outcome toggles of a clutch list. Two independent booleans
  // (not one enum): both on lists every clutch, both off is the empty state. The caller binds
  // `won` and `lost` to its own state, so a view that persists them (matchRecord) keeps doing so.
  let { won = $bindable(), lost = $bindable(), label, wonText, lostText } = $props();
</script>

<div class="comb-kinds" role="group" aria-label={label}>
  <button type="button" class={["btn small comb-kind", { active: won }]} aria-pressed={won} onclick={() => (won = !won)}>
    {wonText}
  </button>
  <button type="button" class={["btn small comb-kind", { active: lost }]} aria-pressed={lost} onclick={() => (lost = !lost)}>
    {lostText}
  </button>
</div>
