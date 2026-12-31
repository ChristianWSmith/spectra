<script>
  // The map heatmaps (builtin map-heatmaps): one official map's raster, pooled over ALL its
  // ready matches (no window). The composition is the shared heatmap scope; the side selector
  // (all, CT or T) is the card's own side control.
  import { S, HeatmapScope } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');
</script>

{#if mapName}
  <div class="map-heatmaps">
    <HeatmapScope {spectra} scope={{ kind: 'map', map: mapName }} />
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
