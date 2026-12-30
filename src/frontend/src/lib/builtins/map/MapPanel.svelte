<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. Its tabs, named after the Match and Profile analogs: Overview (map-overview, the
  // totals, round-win, round-end and bomb cards), Economy (map-economy, the buy-class and
  // favourite/underdog cards), XvY (map-xvy), Positioning (the Heatmaps and Zones sub-tabs:
  // map-heatmaps, the heatmap card, and map-zones, the zone table) and Reports (map-reports, the
  // Reports builtin over the map's scope). The map's name is the page
  // header's; each tab reads it from the context (context.mapName). The tab choice lives in the
  // view registry under the map's key (mapKey, viewstate.svelte.js): leaving the page and coming
  // back (or an unmount) restores it, and another map's pick never leaks in. The URL carries no
  // tab segment, so nothing here is URL-owned. The Positioning sub-tab is picked the same way,
  // under the map's own subtabs record (the Profile sub-tabs' shape), and its two panes stay
  // mounted once the tab shows (warm-hidden while the other shows — the Profile/Match spelling),
  // so switching never rebuilds the radar.
  import { S, SubTabs, seed, remember, mapKey } from 'spectra/helpers';

  let { context, spectra } = $props();
  const mapName = $derived(context?.mapName || '');

  const TABS = [
    { id: 'overview', label: S.maps.tabOverview, name: 'map-overview' },
    { id: 'economy', label: S.maps.tabEconomy, name: 'map-economy' },
    { id: 'xvy', label: S.maps.tabXvy, name: 'map-xvy' },
    { id: 'positioning', label: S.maps.tabPositioning, name: 'map-heatmaps' },
    { id: 'communication', label: S.maps.tabCommunication, name: 'map-comms' },
    { id: 'reports', label: S.maps.tabReports, name: 'map-reports' },
  ];
  // The Positioning tab's sub-tabs: the heatmap card and the zone table, in display order
  // (the first is the one shown when the tab opens).
  const POSITIONING_SUBS = [
    { id: 'heatmaps', label: S.heatmaps.subTabHeatmaps },
    { id: 'zones', label: S.heatmaps.subTabZones },
  ];
  // The tab pick, recorded under this map's key (mapKey's `map:<name>:tabs`). The init
  // capture reads the map name directly (a derived value read at init would keep only its
  // first value); the effect reads the derived key, so it re-seeds when the page moves to
  // another map without a remount (matchRecord's self-ordering in viewstate.svelte.js:
  // the new map's record lands before any write can reach the key).
  const tabKey = $derived(mapKey('tabs', mapName));
  // The init capture reads the map name directly, wrapped in a function so the
  // reference is not in the initializer — the compiler's state_referenced_locally
  // gate stays quiet (the same rule as initSubKey below).
  const initTabKey = () => mapKey('tabs', context?.mapName || '');
  let lastKey = initTabKey();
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

  // The Positioning sub-tab pick, in the map's own subtabs record (mapKey's
  // `map:<name>:subtabs`, a field per tab — the Profile sub-tabs' shape). The same
  // init-capture and re-seed rules as the tab pick above: another map's pick never
  // leaks into this one.
  const subKey = $derived(mapKey('subtabs', mapName));
  // The init capture reads the map name directly (a derived value read at init would keep
  // only its first value), wrapped in a function so the reference is not in the
  // initializer — the compiler's state_referenced_locally gate stays quiet.
  const initSubKey = () => mapKey('subtabs', context?.mapName || '');
  let lastSubKey = initSubKey();
  let subPick = $state(seed(lastSubKey, { positioning: '' }).positioning || '');
  $effect(() => {
    const k = subKey;
    if (k !== lastSubKey) {
      lastSubKey = k;
      subPick = seed(k, { positioning: '' }).positioning || '';
      return;
    }
    if (subPick) remember(k, { positioning: subPick });
  });
  const sub = $derived(
    POSITIONING_SUBS.some((s) => s.id === subPick) ? subPick : POSITIONING_SUBS[0].id,
  );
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
    {:else if current.id === 'communication'}
      <spectra.Child name="map-comms" props={{}} />
    {:else if current.id === 'reports'}
      <spectra.Child name="map-reports" props={{ surface: 'map' }} />
    {:else if current.id === 'positioning'}
      <!-- The Positioning tab's own level: the heatmap card and the zone table, one at a
           time — but BOTH stay mounted once this tab shows, the Profile sub-tab panes'
           spelling (ProfileView's prof-subpane / MatchTabs' tab-subpane): the hidden one
           is warm-hidden (clipped, out of the flow) and the shown one lays out with
           display: contents. A sub-tab switch therefore only moves the class, so the
           radar is never destroyed and rebuilt — the map page's own flash (owner bug:
           switching Heatmaps → Zones tore the whole radar down for a split second, blank
           until the pack, image and fit settled again; loadMapPack never caches). -->
      <SubTabs label={S.maps.tabPositioning} items={POSITIONING_SUBS} selected={sub} onselect={(id) => (subPick = id)} />
      {#each POSITIONING_SUBS as s (s.id)}
        <div
          class={["map-subpane", { "warm-hidden": s.id !== sub }]}
          data-sub={s.id}
          style:display={s.id === sub ? 'contents' : null}
        >
          {#if s.id === 'zones'}
            <spectra.Child name="map-zones" props={{}} />
          {:else}
            <spectra.Child name="map-heatmaps" props={{}} />
          {/if}
        </div>
      {/each}
    {/if}
  </section>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
