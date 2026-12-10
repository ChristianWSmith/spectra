<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. Its tabs: Overview (map-overview), XvY (map-xvy), Heatmaps (map-heatmaps) and
  // Utility (map-utility, the map's throw logs). The map's name is the page header's; each tab
  // reads it from the context (context.mapName). The tab choice is local.
  import { S, SubTabs } from 'spectra/helpers';

  let { context, spectra } = $props();
  const mapName = $derived(context?.mapName || '');

  const TABS = [
    { id: 'overview', label: S.maps.tabOverview, name: 'map-overview' },
    { id: 'xvy', label: S.maps.tabXvy, name: 'map-xvy' },
    { id: 'heatmaps', label: S.maps.tabHeatmaps, name: 'map-heatmaps' },
    { id: 'utility', label: S.maps.utilTitle, name: 'map-utility' },
  ];
  let picked = $state('overview');
  const current = $derived(TABS.find((t) => t.id === picked) || TABS[0]);
</script>

{#if mapName}
  <SubTabs label={S.maps.title} items={TABS} selected={current.id} onselect={(id) => (picked = id)} />
  <section class="map-section">
    {#if current.id === 'overview'}
      <spectra.Child name="map-overview" props={{}} />
    {:else if current.id === 'xvy'}
      <spectra.Child name="map-xvy" props={{}} />
    {:else if current.id === 'heatmaps'}
      <spectra.Child name="map-heatmaps" props={{}} />
    {:else}
      <h2>{S.maps.utilTitle}</h2>
      <spectra.Child name="map-utility" props={{}} />
    {/if}
  </section>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
