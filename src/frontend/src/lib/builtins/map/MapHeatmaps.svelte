<script>
  // The map heatmaps (builtin map-heatmaps): one official map's raster, pooled over ALL its ready
  // matches (no window). The side selector (all, CT or T) is the card's own side control; the
  // raster is the map read's (getMapHeatmap), drawn by the shared heatmap card.
  import { S, HeatmapCard, settledValue, KIND_GROUPS } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The kind groups are the shared heatmap registry (lib/heatmapshared.js KIND_GROUPS), the same
  // list the match and profile heatmaps show.

  // The card's side-at-round value is the side ('' for both); the raster takes all|ct|t.
  const generate = (kind, filter, def) =>
    settledValue(
      def
        ? spectra.stateful.getUserHeatmap({ kind: 'map', map: mapName }, def, filter || {})
        : spectra.stateful.getMapHeatmap(mapName, filter?.team || 'all', kind, filter || {}),
    );
  const key = $derived(`map:${mapName}:heatmaps`);
</script>

{#if mapName}
  <div class="map-heatmaps">
    <HeatmapCard
      {spectra}
      map={mapName}
      registryKey={key}
      {generate}
      listScope={{ kind: 'map', map: mapName }}
      showMap={true}
      showTeam={false}
      showPlayer={false}
      kindGroups={KIND_GROUPS}
      defaultKind="kd"
      reserveRadar={true}
      showRoundRange={false}
    />
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
