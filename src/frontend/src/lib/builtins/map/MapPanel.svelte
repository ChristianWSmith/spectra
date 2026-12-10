<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. Its tabs, named after the Match and Profile analogs: Overview (map-overview, the
  // totals, round-win, round-end and bomb cards), Economy (map-economy, the buy-class and
  // favourite/underdog cards), XvY (map-xvy), Heatmaps (map-heatmaps) and Reports (map-reports,
  // the Reports builtin over the map's scope). The map's name is the page header's; each tab
  // reads it from the context (context.mapName). The tab choice is local.
  import { S, SubTabs } from 'spectra/helpers';

  let { context, spectra } = $props();
  const mapName = $derived(context?.mapName || '');

  const TABS = [
    { id: 'overview', label: S.maps.tabOverview, name: 'map-overview' },
    { id: 'economy', label: S.maps.tabEconomy, name: 'map-economy' },
    { id: 'xvy', label: S.maps.tabXvy, name: 'map-xvy' },
    { id: 'heatmaps', label: S.maps.tabHeatmaps, name: 'map-heatmaps' },
    { id: 'reports', label: S.maps.tabReports, name: 'map-reports' },
  ];
  let picked = $state('overview');
  const current = $derived(TABS.find((t) => t.id === picked) || TABS[0]);
</script>

{#if mapName}
  <SubTabs label={S.maps.title} items={TABS} selected={current.id} onselect={(id) => (picked = id)} />
  <section class="map-section">
    {#if current.id === 'overview'}
      <spectra.Child name="map-overview" props={{}} />
    {:else if current.id === 'economy'}
      <spectra.Child name="map-economy" props={{}} />
    {:else if current.id === 'xvy'}
      <spectra.Child name="map-xvy" props={{}} />
    {:else if current.id === 'reports'}
      <spectra.Child name="map-reports" props={{ map: true }} />
    {:else}
      <spectra.Child name="map-heatmaps" props={{}} />
    {/if}
  </section>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
