<script>
  // Maps: the Maps pillar's directory (#/maps) — every official map that has extracted CS2 data
  // or any match in the library, one click away from its own page (#/map/:name). A map with no
  // match is a disabled tile. The two reads are the library's map list (services.js loadMapNames,
  // MapService.ListMaps) and the extracted maps (services.js extractedMaps, MapPackService.ExtractedMaps).
  // Each row shows the map's own logo when the icon manifest has one, the bare name otherwise, and
  // its match and round counts.
  import * as S from '../strings/index.js';
  import { loadMapNames, extractedMaps, onLibraryChanged, onAssetsChanged, errText } from '../services.js';
  import { mapPath, mapIdFromName } from '../maps.js';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import HelpButton from '../components/HelpButton.svelte';
  import MapTile from '../components/MapTile.svelte';

  let { nav = () => {}, openDocs = () => {} } = $props();

  let maps = $state([]);
  let loaded = $state(false);
  let error = $state('');
  const iconHolder = liveIconManifest();
  const iconManifest = $derived(iconHolder.value);

  // One generation per read: a stale result never lands. The list re-reads on every library change.
  let gen = 0;
  function load() {
    const my = ++gen;
    Promise.all([loadMapNames(), extractedMaps()])
      .then(([counted, extracted]) => {
        if (my !== gen) return;
        maps = directoryRows(counted, extracted);
        error = '';
        loaded = true;
      })
      .catch((e) => {
        if (my !== gen) return;
        error = errText(e);
        loaded = true;
      });
  }
  // The rows: every library map (its counts), plus every extracted map the library has no match on
  // (zero counts, a disabled tile). Sorted by map id, as the library list is.
  function directoryRows(counted, extracted) {
    const byName = new Map(counted.map((r) => [r.map, r]));
    for (const e of extracted || []) {
      if (mapIdFromName(e.name) && !byName.has(e.name)) {
        byName.set(e.name, { map: e.name, matchCount: 0, roundCount: 0 });
      }
    }
    return [...byName.values()].sort((a, b) => (a.map < b.map ? -1 : a.map > b.map ? 1 : 0));
  }

  $effect(() => {
    load();
    const off = onLibraryChanged(() => load());
    return () => {
      off?.();
      gen++;
    };
  });

  // The tile background (loading.png) is a FILE the extraction writes, so the
  // assets announcement bumps the tick that suffixes its URL: re-reading the
  // list alone keeps the same URL and the webview would keep showing its
  // cached miss instead of the file that now exists (a first-run extraction).
  // The list re-reads too — a run can add maps to the library.
  let assetsTick = $state(0);
  $effect(() => {
    const off = onAssetsChanged(() => {
      assetsTick++;
      load();
    });
    return () => off?.();
  });
</script>

<div class="view">
  <header class="view-header">
    <h1>{S.maps.title}</h1>
    <span class="muted">{S.maps.directoryHint}</span>
    <div class="spacer"></div>
    <!-- The view's help affordance (HelpButton.svelte): the header's `?`,
         opening the guide's maps section. -->
    <HelpButton section="maps" {openDocs} />
  </header>

  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}

  {#if loaded && maps.length === 0 && !error}
    <div class="empty">
      <p class="empty-title" role="status">{S.maps.emptyTitle}</p>
      <p class="muted">{S.maps.emptyBody}</p>
    </div>
  {:else if maps.length > 0}
    <ul class="maps-list">
      {#each maps as m (m.map)}
        {@const none = m.matchCount === 0}
        <li>
          <MapTile
            map={m.map}
            logo={mapIconURL(m.map, iconManifest)}
            tick={assetsTick}
            disabled={none}
            title={none ? S.maps.noMatchesTitle : S.fill(S.maps.openMapTitle, { map: m.map })}
            onclick={() => {
              if (!none) nav(mapPath(m.map));
            }}
          >
            {#snippet counts()}
              <span class="maps-counts muted">
                {m.matchCount === 1 ? S.maps.matchesOne : S.fill(S.maps.matchesMany, { n: m.matchCount })}
                · {m.roundCount === 1 ? S.maps.roundsOne : S.fill(S.maps.roundsMany, { n: m.roundCount })}
              </span>
            {/snippet}
          </MapTile>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  /* A card pile of square tiles, four to a row: the last row is centred (flex-wrap with
     justify-content: center). Each tile is a quarter of the row less its share of the gap. */
  .maps-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 12px;
  }
  .maps-list > li {
    flex: 0 0 calc(25% - 9px);
    min-width: 0;
  }
  .maps-counts {
    font-size: 0.85em;
    white-space: nowrap;
  }
</style>
