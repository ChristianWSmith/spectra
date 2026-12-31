<script>
  // The map view's shipped builtin (map-view), the map page's body when no placed component
  // replaces it. A tab group (TabGroup, level sub: the second-level look the page has always had):
  // Overview (map-overview, the totals, round-win, round-end and bomb cards), Economy (map-economy,
  // the buy-class and favourite/underdog cards), XvY (map-xvy), Positioning (a subtab group: the
  // Heatmaps and Zones sub-tabs, map-heatmaps and map-zones), Communication (map-comms) and Reports
  // (map-reports, the Reports builtin over the map's scope). The map's name is the page header's;
  // each tab reads it from the context (context.mapName).
  //
  // The picks live in the view registry under the map's key (mapKey, viewstate.svelte.js): the tab in
  // `map:<name>:tabs`, the Positioning subtab in `map:<name>:subtabs`. Leaving the page and coming back
  // restores them, and another map's pick never leaks in. The URL carries no tab segment. Every tab and
  // subtab pane mounts on its first showing and then stays mounted (warm-hidden), and the premount walk
  // reaches all of them (TabGroup), restarted per map.
  import { S, TabGroup, seed, remember, mapKey } from 'spectra/helpers';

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
  // The Positioning tab's subtabs: the heatmap card and the zone table, in display order
  // (the first is the one shown when the tab opens).
  const POSITIONING_SUBS = [
    { id: 'heatmaps', label: S.heatmaps.subTabHeatmaps },
    { id: 'zones', label: S.heatmaps.subTabZones },
  ];
  const ITEMS = TABS.map((t) => (t.id === 'positioning' ? { id: t.id, label: t.label, subs: POSITIONING_SUBS } : { id: t.id, label: t.label }));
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

  // The Positioning subtab pick, in the map's own subtabs record (mapKey's
  // `map:<name>:subtabs`, a field per tab). The same init-capture and re-seed rules as the
  // tab pick above: another map's pick never leaks into this one.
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
  <section class="map-section">
    <TabGroup
      level="sub"
      label={S.maps.title}
      items={ITEMS}
      selected={current.id}
      onselect={(id) => (picked = id)}
      subOf={(id) => (id === 'positioning' ? sub : null)}
      onsubselect={(_id, s) => (subPick = s)}
      walkKey={mapName}
    >
      {#snippet pane(id, subId)}
        {#if id === 'overview'}
          <spectra.Child name="map-overview" props={{}} />
        {:else if id === 'economy'}
          <spectra.Child name="map-economy" props={{}} />
        {:else if id === 'xvy'}
          <spectra.Child name="map-xvy" props={{}} />
        {:else if id === 'communication'}
          <spectra.Child name="map-comms" props={{}} />
        {:else if id === 'reports'}
          <spectra.Child name="map-reports" props={{ surface: 'map' }} />
        {:else if subId === 'zones'}
          <spectra.Child name="map-zones" props={{}} />
        {:else}
          <spectra.Child name="map-heatmaps" props={{}} />
        {/if}
      {/snippet}
    </TabGroup>
  </section>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
