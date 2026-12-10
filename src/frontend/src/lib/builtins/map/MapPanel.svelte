<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. Its sections: the map's utility log (map-utility). The map's name is the page
  // header's; this panel reads it from the context (context.mapName).
  import { S } from 'spectra/helpers';

  let { context, spectra } = $props();
  const mapName = $derived(context?.mapName || '');
</script>

{#if mapName}
  <section class="map-section">
    <h2>{S.maps.utilTitle}</h2>
    <spectra.Child name="map-utility" props={{}} />
  </section>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
