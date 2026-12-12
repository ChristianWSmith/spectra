<script>
  // Maps: the Maps pillar's directory (#/maps) — every official map in the library, one click
  // away from its own page (#/map/:name). The list is one read (services.js loadMapNames, the
  // single place the map list is fetched, MapService.ListMaps); each row shows the map's own
  // logo when the icon manifest has one, the bare name otherwise, and its match and round counts.
  import * as S from '../strings/index.js';
  import { loadMapNames, onLibraryChanged, onAssetsChanged, errText } from '../services.js';
  import { mapPath } from '../maps.js';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import HelpButton from '../components/HelpButton.svelte';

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
    loadMapNames()
      .then((rows) => {
        if (my !== gen) return;
        maps = rows;
        error = '';
        loaded = true;
      })
      .catch((e) => {
        if (my !== gen) return;
        error = errText(e);
        loaded = true;
      });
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
        {@const logo = mapIconURL(m.map, iconManifest)}
        <li>
          <button
            class="btn maps-tile"
            title={S.fill(S.maps.openMapTitle, { map: m.map })}
            style={`background-image: url('/api/mappack/${m.map}/loading.png?v=${assetsTick}')`}
            onclick={() => nav(mapPath(m.map))}
          >
            {#if logo}<img src={logo} alt="" class="maps-logo" />{/if}
            <span class="maps-name">{m.map}</span>
            <span class="maps-counts muted">
              {m.matchCount === 1 ? S.maps.matchesOne : S.fill(S.maps.matchesMany, { n: m.matchCount })}
              · {m.roundCount === 1 ? S.maps.roundsOne : S.fill(S.maps.roundsMany, { n: m.roundCount })}
            </span>
          </button>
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
  .maps-tile {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    width: 100%;
    aspect-ratio: 1;
    padding: 12px;
    box-sizing: border-box;
    text-align: center;
    /* The map's own loading-screen art, cropped and dimmed by the extractor
       (no CSS filter — the file ships ready): a missing file 404s and the tile
       keeps its plain styling. */
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    /* Legibility over that art (its brightest patches are still a background):
       a soft shadow, inherited by the name and the counts line. */
    text-shadow: 0 1px 3px rgb(0 0 0 / 0.6);
  }
  .maps-logo {
    width: 85%;
    max-height: 60%;
    object-fit: contain;
  }
  .maps-name {
    font-family: var(--mono, monospace);
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 100%;
    white-space: nowrap;
  }
  .maps-counts {
    font-size: 0.85em;
    white-space: nowrap;
  }
</style>
