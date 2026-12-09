<script>
  // MapView: one map's page (#/map/:name), the Maps pillar's second route. It mirrors
  // PlayerProfile: the chrome (back button, the map's logo and name) and the map's body as a
  // surface (maps-view): the placed components when the user has used one as their map view,
  // else the map-view builtin. The context carries the map's id as mapName; no match, player
  // or round. Phase 0: the builtin is a placeholder (no statistics yet).
  import * as S from '../strings/index.js';
  import ComponentFrame from '../components/ComponentFrame.svelte';
  import SurfaceView from '../components/SurfaceView.svelte';
  import MapPanel from '../builtins/map/MapPanel.svelte';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import { mapIdFromName } from '../maps.js';

  // mapName is the route's map id (the route validates it, MAP_RE).
  let { mapName = '', nav = () => {} } = $props();

  const id = $derived(mapIdFromName(mapName));
  const iconHolder = liveIconManifest();
  const logo = $derived(id ? mapIconURL(id, iconHolder.value) : null);
  let logoBroken = $state(null);

  // The map view's context: the map, nothing else (frozenContext in componentruntime/frameContext.js).
  const mapContext = $derived({ matchId: null, steamId: null, round: null, mapName: id });
</script>

<div class="view">
  <header class="view-header map-head">
    <button class="btn" onclick={() => nav('/maps')}>
      <span class="codicon codicon-arrow-left"></span>
      {S.maps.backToMaps}
    </button>
    {#if logo && logo !== logoBroken}
      <img src={logo} alt={S.fill(S.maps.logoAlt, { map: id })} class="map-head-logo" onerror={() => (logoBroken = logo)} />
    {/if}
    <h1 class="map-head-name">{id || S.maps.mapH1Unknown}</h1>
  </header>

  <SurfaceView surface="maps-view" context={mapContext} {nav}>
    {#snippet fallback()}
      <ComponentFrame component={MapPanel} props={{}} context={mapContext} {nav} />
    {/snippet}
  </SurfaceView>
</div>

<style>
  .map-head-logo {
    width: 32px;
    height: 32px;
    object-fit: contain;
  }
  .map-head-name {
    font-family: var(--font-mono, monospace);
  }
</style>
