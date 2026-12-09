<script>
  // Maps: the Maps pillar's directory (#/maps) — every map in the library, one click away
  // from its own page (#/map/:name). The list is one read (services.js loadMapNames, the
  // single place the map list is fetched); each row shows the map's own logo when the icon
  // manifest has one, and the bare name otherwise.
  import * as S from '../strings/index.js';
  import { loadMapNames, onLibraryChanged, errText } from '../services.js';
  import { mapPath } from '../maps.js';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';

  let { nav = () => {} } = $props();

  let names = $state([]);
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
        names = rows;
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
</script>

<div class="view">
  <header class="view-header">
    <h1>{S.maps.title}</h1>
    <span class="muted">{S.maps.directoryHint}</span>
  </header>

  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}

  {#if loaded && names.length === 0 && !error}
    <div class="empty">
      <p class="empty-title" role="status">{S.maps.emptyTitle}</p>
      <p class="muted">{S.maps.emptyBody}</p>
    </div>
  {:else if names.length > 0}
    <ul class="maps-list">
      {#each names as id (id)}
        {@const logo = mapIconURL(id, iconManifest)}
        <li>
          <button class="btn maps-row" title={S.fill(S.maps.openMapTitle, { map: id })} onclick={() => nav(mapPath(id))}>
            {#if logo}<img src={logo} alt="" class="maps-logo" />{/if}
            <span class="maps-name">{id}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .maps-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 8px;
  }
  .maps-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    text-align: left;
  }
  .maps-logo {
    width: 32px;
    height: 32px;
    object-fit: contain;
  }
  .maps-name {
    font-family: var(--font-mono, monospace);
  }
</style>
