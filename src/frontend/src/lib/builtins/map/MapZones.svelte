<script>
  // The Positioning tab's Zones panel (map-zones): the map's ZONES as the subject, the map's
  // all-players zone figure for the chosen kind. The composition is the shared zones scope
  // (components/ZonesScope.svelte); the aggregate-only rule (AGENTS "View computation") lives there.
  import { S, ZonesScope } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');
</script>

{#if mapName}
  <ZonesScope {spectra} scope={{ kind: 'map', map: mapName }} />
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
