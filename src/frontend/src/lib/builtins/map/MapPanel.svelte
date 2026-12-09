<script>
  // The map view's shipped builtin (map-view): Phase 0 placeholder. It shows that a map
  // is open and says plainly that its statistics are still to come. The map's name is the
  // page header's; this panel reads it from the context (context.mapName), so a later
  // panel that needs the map gets it the same way.
  import { S } from 'spectra/helpers';

  let { context } = $props();
  const mapName = $derived(context?.mapName || '');
</script>

<div>
  <h2>{S.maps.panelTitle}</h2>
  <p class="muted">{mapName ? S.maps.panelPending : S.maps.panelNoMap}</p>
</div>
