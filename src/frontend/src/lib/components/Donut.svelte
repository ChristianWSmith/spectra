<script>
  // A percent donut (the profile ring): a track circle and one slice whose dash is the value of the
  // total. `value` and `total` set the slice (a percent ring is total 100), `label` is the accessible
  // name and `text` the centre figure, both formatted by the view. The view computes nothing.
  // `side` ('ct' or 't') colours the slice in that side's colour; without it the slice is the accent.
  let { value, total = 100, label, text, side = '' } = $props();
</script>

<span class="prof-ring" role="img" aria-label={label}>
  <svg viewBox="0 0 36 36" aria-hidden="true">
    <circle class="prof-ring-track" cx="18" cy="18" r="15.915" />
    <circle class="prof-ring-slice {side ? `prof-ring-${side}` : ''}" cx="18" cy="18" r="15.915" pathLength={total} stroke-dasharray="{value} {total}" transform="rotate(-90 18 18)" />
  </svg>
  <span class="prof-ring-value">{text}</span>
</span>

<style>
  .prof-ring {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 64px;
    height: 64px;
  }
  .prof-ring svg {
    width: 100%;
    height: 100%;
  }
  .prof-ring-track,
  .prof-ring-slice {
    fill: none;
    stroke-width: 4;
  }
  .prof-ring-track {
    stroke: var(--border);
  }
  .prof-ring-slice {
    stroke: var(--accent);
  }
  .prof-ring-ct {
    stroke: var(--ct);
  }
  .prof-ring-t {
    stroke: var(--t);
  }
  .prof-ring-value {
    position: absolute;
    font-size: 0.85em;
  }
</style>
