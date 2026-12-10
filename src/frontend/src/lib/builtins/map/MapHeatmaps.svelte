<script>
  // The map heatmaps (builtin map-heatmaps): one official map's raster, pooled over ALL its ready
  // matches (no window). The side selector (all, CT or T) is the card's own side control; the
  // raster is the map read's (getMapHeatmap), drawn by the shared heatmap card.
  import { S, HeatmapCard, settledValue, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The kinds the map raster's entry point takes: presence and the three event kinds, then the grenade
  // throw and detonation kinds from the shared registry (lib/heatkinds.js).
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: ['presence', 'kills', 'deaths', 'damage', 'kd'] },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The card's side-at-round value is the side ('' for both); the raster takes all|ct|t.
  const generate = (kind, filter) =>
    settledValue(spectra.stateful.getMapHeatmap(mapName, filter?.team || 'all', kind, filter || {}));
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
      defaultKind="kills"
      reserveRadar={true}
      showRoundRange={false}
    />
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
