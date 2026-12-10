<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. Its tabs, named after the Match and Profile analogs: Overview (map-overview, the
  // totals, round-win, round-end and bomb cards), Economy (map-economy, the buy-class and
  // favourite/underdog cards), XvY (map-xvy), Positioning (map-heatmaps, the heatmap card) and
  // Reports (map-reports, the Reports builtin over the map's scope). The map's name is the page
  // header's; each tab reads it from the context (context.mapName). The tab choice lives in the
  // view registry under the map's key (mapKey, viewstate.svelte.js): leaving the page and coming
  // back (or an unmount) restores it, and another map's pick never leaks in. The URL carries no
  // tab segment, so nothing here is URL-owned.
  import { S, SubTabs, seed, remember, mapKey } from 'spectra/helpers';

  let { context, spectra } = $props();
  const mapName = $derived(context?.mapName || '');

  const TABS = [
    { id: 'overview', label: S.maps.tabOverview, name: 'map-overview' },
    { id: 'economy', label: S.maps.tabEconomy, name: 'map-economy' },
    { id: 'xvy', label: S.maps.tabXvy, name: 'map-xvy' },
    { id: 'positioning', label: S.maps.tabPositioning, name: 'map-heatmaps' },
    { id: 'reports', label: S.maps.tabReports, name: 'map-reports' },
  ];
  // The tab pick, recorded under this map's key (mapKey's `map:<name>:tabs`). The init
  // capture reads the map name directly (a derived value read at init would keep only its
  // first value); the effect reads the derived key, so it re-seeds when the page moves to
  // another map without a remount (matchRecord's self-ordering in viewstate.svelte.js:
  // the new map's record lands before any write can reach the key).
  const tabKey = $derived(mapKey('tabs', mapName));
  let lastKey = mapKey('tabs', context?.mapName || '');
  let picked = $state(seed(lastKey, { tab: 'overview' }).tab);
  $effect(() => {
    const k = tabKey;
    if (k !== lastKey) {
      lastKey = k;
      picked = seed(k, { tab: 'overview' }).tab;
      return;
    }
    if (picked) remember(k, { tab: picked });
  });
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
