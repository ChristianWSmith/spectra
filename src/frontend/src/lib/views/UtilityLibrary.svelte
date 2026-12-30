<script>
  // UtilityLibrary: the Utility library view (#/utility-library). It lists the grenades the owner
  // pinned from a match's throw log or the heatmap popup, in ONE table (every kind, every map). Two
  // filter rows above it: a map filter (one toggle per extracted map, pinned or not, all on by default) and a
  // kind filter (one icon toggle per kind; fire is molotov and incendiary, and uses the molotov icon).
  // A toggle off hides that map's or kind's rows. Each column header sorts the rows (a second click
  // reverses; missing values sort last, see utilSortValue). Each row is the shared grenade row
  // (UtilLogRow) over the pin's snapshot, with the map as its leftmost cell; the detonation's damage,
  // blind and affected players are the live join (a dash when the pin is stale or its match was deleted).
  // The rows follow the shared pin set (utilitypins.svelte.js): a pin or unpin anywhere (this view's
  // row, the match view's throw log) adds or removes only the affected rows, keyed by matchId:throwSeq,
  // so the rest of the table is not redrawn.
  // A row click (or Enter / Space) opens the pin in a fullscreen dialog (?pin=<match>:<throw tick>:<thrower>
  // in the route query): the pin's fields in the header (the map leftmost), and a Replay tab (the throw
  // looped in isolation) and a Render tab (the first-person still).
  import { untrack } from 'svelte';
  import * as S from '../strings/index.js';
  import { loadUtilityPins, unpinUtility, errText, onAssetsChanged, getMapPackStatus } from '../services.js';
  import { mapIdFromName } from '../maps.js';
  import { refreshUtilPins, utilPinSet, utilPinKey, utilPinsLoaded } from '../utilitypins.svelte.js';
  import { DASH } from '../fmt.js';
  import { downloadBlob } from '../download.js';
  import { utilRowCells, utilKindGroup, utilSortValue } from '../utilcells.js';
  import { UTILITY_KINDS } from '../router.js';
  import { scoreline } from '../teams.js';
  import { copyText } from '../clipboard.js';
  import { pinRowOf, setposCommand } from '../throwfacts.js';
  import { nextSort, sortRows } from '../sortstate.js';
  import { iconURL, mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import HelpButton from '../components/HelpButton.svelte';
  import DataTable from '../components/DataTable.svelte';
  import Dialog from '../components/Dialog.svelte';
  import MapTile from '../components/MapTile.svelte';
  import SortTh from '../components/SortTh.svelte';
  import StatusChip from '../components/StatusChip.svelte';
  import ThrowChips from '../components/ThrowChips.svelte';
  import UtilLogRow from '../components/UtilLogRow.svelte';
  import UtilityThrowReplay from '../components/UtilityThrowReplay.svelte';
  import { parsePinQuery, pinQuery } from '../replay/utilitywindow.js';
  import { fetchUtilityStill, pinEye } from '../utilitystill.js';

  let { nav = () => {}, openDocs = () => {}, query = null } = $props();

  // The kind filter's labels and icons. The icon is the canonical grenade name's icon in the manifest
  // (the same icon the match and economy tables draw); fire is the molotov's icon.
  const KIND_LABEL = {
    flash: S.utility.libKindFlash,
    smoke: S.utility.libKindSmoke,
    he: S.utility.libKindHe,
    fire: S.utility.libKindFire,
    decoy: S.utility.libKindDecoy,
  };
  const KIND_ICON = {
    flash: 'Flashbang',
    smoke: 'Smoke Grenade',
    he: 'HE Grenade',
    fire: 'Molotov',
    decoy: 'Decoy Grenade',
  };
  // The sort columns' first-click direction: numbers start largest first, text starts A to Z.
  const SORT_DEFAULT_DESC = {
    map: false,
    match: false,
    kind: false,
    thrower: false,
    damage: true,
    blind: true,
    affected: true,
    detZone: false,
    throwZone: false,
  };
  const STATE_LABEL = {
    current: '',
    stale: S.utility.libStateStale,
    missing: S.utility.libStateMissing,
  };

  let pins = $state([]);
  let loaded = $state(false);
  let error = $state('');
  let gen = 0;
  // The filters: the maps and kinds the owner has toggled OFF (everything is on by default).
  let mapOff = $state([]);
  let kindOff = $state([]);
  // The sort: the column key ('' = the read order) and its direction.
  let sort = $state({ key: '', desc: false });
  // The map and kind toggles: a map's art is a file the extraction writes, so the assets announcement
  // bumps the tick that suffixes its URL (the same as the Maps directory).
  let assetsTick = $state(0);
  // The extracted maps (MapPackStatus.maps): one map button per extracted map, pins or not.
  let extracted = $state([]);
  let extractedGen = 0;
  function loadExtracted() {
    const my = ++extractedGen;
    getMapPackStatus().then(
      (st) => {
        if (my !== extractedGen) return;
        extracted = [...new Set((st?.maps ?? []).map(mapIdFromName).filter(Boolean))].sort();
      },
      () => {}, // a failed read keeps the last list
    );
  }
  $effect(() => {
    const off = onAssetsChanged(() => {
      assetsTick++;
      loadExtracted();
    });
    return () => off?.();
  });
  const iconHolder = liveIconManifest();
  const iconManifest = $derived(iconHolder.value);

  // One generation per read: a stale result never lands. The one read carries every kind.
  function load() {
    const my = ++gen;
    loaded = false;
    loadUtilityPins('').then(
      (rows) => {
        if (my !== gen) return;
        pins = rows;
        error = '';
        loaded = true;
        // The shared set is the live source the rows follow: read it once here if no surface has.
        if (!utilPinsLoaded()) refreshUtilPins();
      },
      (e) => {
        if (my !== gen) return;
        error = errText(e);
        loaded = true;
      },
    );
  }
  $effect(() => {
    load();
    loadExtracted();
    return () => {
      gen++;
      extractedGen++;
    };
  });

  // The triple a row is named by in the shared set (utilPinKey), and the row key the table keys on.
  const tripleOf = (p) => utilPinKey(p.matchId, p.throwTick, p.thrower, p.kind);
  const rowKeyOf = (p) => p.matchId + ':' + p.throwSeq;

  // The live reconcile: the shared pin set changed. Rows whose pin is gone are removed in place;
  // when a pin was added, the rows are read once and only the new rows are inserted (the kept rows
  // are the same objects, so their table rows are not redrawn). A failed read leaves the rows as they were.
  let reGen = 0;
  function reconcile() {
    if (!loaded || !utilPinsLoaded()) return; // the first load lands the set itself
    const keys = utilPinSet();
    const kept = pins.filter((p) => keys[tripleOf(p)]);
    if (kept.length !== pins.length) pins = kept;
    const have = new Set(kept.map(tripleOf));
    const added = Object.keys(keys).some((key) => !have.has(key));
    if (!added) return;
    const my = ++reGen;
    const myGen = gen;
    loadUtilityPins('').then(
      (rows) => {
        if (my !== reGen || myGen !== gen || !loaded) return;
        const byKey = new Map(pins.map((p) => [rowKeyOf(p), p]));
        pins = rows.map((r) => byKey.get(rowKeyOf(r)) ?? r);
      },
      () => {},
    );
  }
  $effect(() => {
    utilPinSet(); // tracked: a replaced set (any pin change) runs the reconcile
    untrack(() => reconcile());
  });

  // Unpin writes the unpin directly (the toggle decides from the shared set, and a row is always pinned).
  // The shared set is re-read after, and this view's rows follow it through reconcile.
  function unpin(p) {
    unpinUtility(p.matchId, p.throwTick, p.thrower, p.kind)
      .then(() => refreshUtilPins())
      .catch((e) => (error = errText(e)));
  }


  // The match name as the library names a match: the score line (scoreline, teams.js).
  const matchNameOf = (p) =>
    p.state === 'missing'
      ? DASH
      : scoreline({ ctName: p.ctName, tName: p.tName, scoreCt: p.scoreCt, scoreT: p.scoreT });

  const pinSel = $derived(parsePinQuery(query && query.pin));
  const selected = $derived(
    pinSel
      ? pins.find(
          (p) => p.matchId === pinSel.matchId && p.throwTick === pinSel.throwTick && String(p.thrower) === pinSel.thrower,
        ) || null
      : null,
  );
  const selRow = $derived(selected ? pinRowOf(selected) : null);
  // The replay tab's state: a stale pin's throw changed, a missing pin's match is gone, and an
  // undetonated throw has no window to end on. Only a current, detonated pin plays.
  const replayState = $derived(
    !selected
      ? ''
      : selected.state === 'stale'
        ? 'stale'
        : selected.state === 'missing'
          ? 'missing'
          : selected.detTick == null
            ? 'undetonated'
            : 'replay',
  );
  // The Replay tab is the default and the left tab: the throw's loop is what the popup is for.
  let popTab = $state('replay');

  function openPin(p) {
    popTab = 'replay';
    nav(`/utility-library?pin=${pinQuery(p)}`);
  }
  function closePin() {
    nav('/utility-library');
  }
  const NOTICE = {
    stale: () => S.utility.popStaleNotice,
    missing: () => S.utility.popMissingNotice,
    undetonated: () => S.utility.popNoDetonation,
  };

  // The Render tab's still: one fetch per pin, cached in this view (its blob URLs are revoked when the
  // view unmounts). The fetch runs while the Render tab is shown and survives a switch to Replay; a
  // pin change or a closed popup aborts it, and an aborted fetch never sets state.
  const pinKey = (p) => p.matchId + ':' + p.throwTick + ':' + p.thrower;
  const selKey = $derived(selected ? pinKey(selected) : null);
  const stillCache = new Map(); // pinKey -> { url, textured }
  let still = $state(null); // { key, status: 'ready' | 'error', url?, blob?, textured? }
  let inflight = null; // { key, ac }
  $effect(() => {
    const p = selected;
    const tab = popTab;
    if (!p) {
      inflight?.ac.abort();
      inflight = null;
      still = null;
      return;
    }
    const key = pinKey(p);
    const hit = stillCache.get(key);
    if (hit) {
      still = { key, status: 'ready', url: hit.url, blob: hit.blob, textured: hit.textured };
      return;
    }
    if (tab !== 'render') return;
    if (inflight && inflight.key === key) return;
    inflight?.ac.abort();
    inflight = null;
    // A pin the demo recorded no eye height for has no still: no request, a plain unavailable state.
    if (pinEye(p) === null) {
      still = { key, status: 'unavailable' };
      return;
    }
    const ac = new AbortController();
    inflight = { key, ac };
    still = null;
    const finish = () => {
      if (inflight && inflight.ac === ac) inflight = null;
    };
    (async () => {
      try {
        const r = await fetchUtilityStill(p, ac.signal);
        if (ac.signal.aborted) {
          URL.revokeObjectURL(r.url);
          return;
        }
        stillCache.set(key, r);
        finish();
        still = { key, status: 'ready', url: r.url, blob: r.blob, textured: r.textured };
      } catch {
        if (ac.signal.aborted) return;
        finish();
        still = { key, status: 'error' };
      }
    })();
  });
  $effect(() => () => {
    inflight?.ac.abort();
    inflight = null;
    for (const v of stillCache.values()) URL.revokeObjectURL(v.url);
    stillCache.clear();
  });

  // Save the still: the cached PNG through the native save dialog (downloadBlob), the same path every
  // other export takes. An anchor download is silent in the desktop webview, so it cannot be used here.
  // The name carries the thrower so two pins at one tick do not collide.
  async function saveStill() {
    if (!selected || !still || still.key !== selKey || still.status !== 'ready') return;
    const p = selected;
    try {
      await downloadBlob(`utility-${p.matchId}-${p.throwTick}-${p.thrower}.png`, still.blob);
    } catch (e) {
      error = errText(e);
    }
  }

  // The filters and the sort. A row shows unless its map or its kind group is toggled off (a row with
  // no map is never hidden by the map filter). The sort is the one column's key, applied through the
  // shared sortRows (missing values last in both directions).
  const toggleIn = (list, v) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  // The map buttons are the extracted maps (not the pinned maps); the filter still applies to pinned rows only.
  const mapOptions = $derived(extracted);
  const visible = $derived(
    sortRows(
      pins.filter((p) => (!p.map || !mapOff.includes(p.map)) && !kindOff.includes(utilKindGroup(p.kind))),
      sort.key ? [{ key: sort.key, desc: sort.desc }] : [],
      utilSortValue,
    ),
  );
  function toggleSort(key) {
    sort = nextSort(sort, key, SORT_DEFAULT_DESC);
  }
  const ariaSort = (key) => (sort.key !== key ? 'none' : sort.desc ? 'descending' : 'ascending');

  // The popup's copy button: the same setpos/setang pair the row's copy button puts on the clipboard.
  const selCmd = $derived(selRow ? setposCommand(selRow.throw?.pos, selRow.throw?.ang) : null);
  // The popup header's values: the row's own cells (utilRowCells), so the header reads the row exactly.
  const selCells = $derived(selRow ? utilRowCells(selRow) : null);
  function copySelected() {
    if (selCmd) copyText(selCmd).catch((e) => (error = errText(e)));
  }
</script>

<div class="view utility-library-view">
  <header class="view-header">
    <h1>{S.utility.libTitle}</h1>
    <span class="muted">{S.utility.libHint}</span>
    <div class="spacer"></div>
    <HelpButton section="utility-library" {openDocs} />
  </header>

  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}

  {#if loaded && pins.length === 0 && !error}
    <div class="empty">
      <p class="empty-title" role="status">{S.utility.libEmpty}</p>
    </div>
  {:else if pins.length}
    <div class="util-filters">
      {#if mapOptions.length}
        <div class="util-filter-row util-map-filter" role="group" aria-label={S.utility.libMapFilterLabel}>
          {#each mapOptions as m (m)}
            <span class="util-map-tile">
              <MapTile
                map={m}
                logo={mapIconURL(m, iconManifest)}
                tick={assetsTick}
                pressed={!mapOff.includes(m)}
                showName={false}
                title={S.fill(S.utility.libMapFilterTitle, { map: m })}
                onclick={() => (mapOff = toggleIn(mapOff, m))}
              />
            </span>
          {/each}
        </div>
      {/if}
      <div class="util-filter-row util-kind-filter" role="group" aria-label={S.utility.libKindFilterLabel}>
        {#each UTILITY_KINDS as k (k)}
          {const icon = $derived(iconURL(KIND_ICON[k], iconManifest))}
          <button
            type="button"
            class="btn small util-kind-toggle"
            aria-pressed={!kindOff.includes(k)}
            aria-label={KIND_LABEL[k]}
            title={S.fill(S.utility.libKindFilterTitle, { kind: KIND_LABEL[k] })}
            onclick={() => (kindOff = toggleIn(kindOff, k))}
          >
            {#if icon}<img src={icon} alt="" class="util-kind-icon" />{/if}
          </button>
        {/each}
      </div>
    </div>

    {#if visible.length === 0}
      <p class="muted util-no-match" role="status">{S.utility.libNoMatch}</p>
    {:else}
    <DataTable wrapClass="sql-results utility-library-results">
      {#snippet thead()}
        <tr>
          <SortTh label={S.utility.libColMap} active={sort.key === 'map'} desc={sort.desc} ariaSort={ariaSort('map')} onclick={() => toggleSort('map')} />
          <SortTh label={S.utility.libColMatch} active={sort.key === 'match'} desc={sort.desc} ariaSort={ariaSort('match')} onclick={() => toggleSort('match')} />
          <SortTh label={S.utility.colKind} active={sort.key === 'kind'} desc={sort.desc} ariaSort={ariaSort('kind')} onclick={() => toggleSort('kind')} />
          <SortTh label={S.utility.colThrower} active={sort.key === 'thrower'} desc={sort.desc} ariaSort={ariaSort('thrower')} onclick={() => toggleSort('thrower')} />
          <SortTh label={S.utility.colDamage} cls="num" active={sort.key === 'damage'} desc={sort.desc} ariaSort={ariaSort('damage')} onclick={() => toggleSort('damage')} />
          <SortTh label={S.utility.colBlind} cls="num" active={sort.key === 'blind'} desc={sort.desc} ariaSort={ariaSort('blind')} onclick={() => toggleSort('blind')} />
          <SortTh label={S.utility.colAffected} cls="num" active={sort.key === 'affected'} desc={sort.desc} ariaSort={ariaSort('affected')} onclick={() => toggleSort('affected')} />
          <SortTh label={S.utility.colDetPosition} active={sort.key === 'detZone'} desc={sort.desc} ariaSort={ariaSort('detZone')} onclick={() => toggleSort('detZone')} />
          <SortTh label={S.utility.colPosition} active={sort.key === 'throwZone'} desc={sort.desc} ariaSort={ariaSort('throwZone')} onclick={() => toggleSort('throwZone')} />
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each visible as p (rowKeyOf(p))}
          <UtilLogRow
            r={pinRowOf(p)}
            map={p.map || ''}
            matchId={p.matchId}
            matchName={matchNameOf(p)}
            matchHref={p.state === 'missing' ? null : `/match/${p.matchId}`}
            matchNote={STATE_LABEL[p.state] || ''}
            showTime={false}
            showPlay={false}
            onopen={() => openPin(p)}
            navigate={nav}
            report={(e) => (error = errText(e))}
          />
        {/each}
      {/snippet}
    </DataTable>
    {/if}
  {/if}

  <Dialog
    open={!!selected}
    label={S.utility.libTitle}
    backClass="utility-pin-back"
    panelClass="utility-pin-panel"
    onClose={closePin}
  >
    {#if selected}
      <header class="utility-pin-head">
        <dl class="utility-pin-fields">
          <div>
            <dt>{S.utility.libColMap}</dt>
            <dd><span>{selected.map || DASH}</span></dd>
          </div>
          <div>
            <dt>{S.utility.libColMatch}</dt>
            <dd>
              <span>{matchNameOf(selected)}</span>
              {#if STATE_LABEL[selected.state]}<span class="chip util-match-note muted">{STATE_LABEL[selected.state]}</span>{/if}
            </dd>
          </div>
          <div>
            <dt>{S.utility.colKind}</dt>
            <dd><span class="chip util-kind {selected.kind}">{selCells.kind}</span></dd>
          </div>
          <div>
            <dt>{S.utility.colThrower}</dt>
            <dd class="utility-pin-thrower">
              <span>{selected.throwerName || selected.thrower || DASH}</span>
              <ThrowChips t={selRow.throw} />
            </dd>
          </div>
          <div>
            <dt>{S.utility.colDamage}</dt>
            <dd class="num">{selCells.damage}</dd>
          </div>
          <div>
            <dt>{S.utility.colBlind}</dt>
            <dd class="num">{selCells.blind}</dd>
          </div>
          <div>
            <dt>{S.utility.colAffected}</dt>
            <dd class="num">{selCells.affected}</dd>
          </div>
          <div>
            <dt>{S.utility.colDetPosition}</dt>
            <dd>{selCells.detZone}</dd>
          </div>
          <div>
            <dt>{S.utility.colPosition}</dt>
            <dd class="utility-pin-position">
              <span>{selCells.throwZone}</span>
              {#if selCmd}
                <button class="btn small ghost" title={S.utility.copySetpos} aria-label={S.utility.copySetpos} onclick={copySelected}>
                  <span class="codicon codicon-copy" aria-hidden="true"></span>
                </button>
              {/if}
            </dd>
          </div>
        </dl>
        <button class="btn utility-pin-close" title={S.common.closeLabel} aria-label={S.common.closeLabel} onclick={closePin}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      </header>
      <div class="utility-pin-body">
        {#if NOTICE[replayState]}
          <p class="muted utility-pin-notice" role="status">{NOTICE[replayState]()}</p>
        {/if}
        <div class="tabs" role="tablist" aria-label={S.utility.libTitle}>
          <button type="button" role="tab" class={["tab", { active: popTab === 'replay' }]} aria-selected={popTab === 'replay'}
            onclick={() => (popTab = 'replay')}>{S.utility.popTabReplay}</button>
          <button type="button" role="tab" class={["tab", { active: popTab === 'render' }]} aria-selected={popTab === 'render'}
            onclick={() => (popTab = 'render')}>{S.utility.popTabRender}</button>
        </div>
        <div class="utility-pin-pane">
          {#if popTab === 'render'}
            {#if still && still.key === selKey && still.status === 'ready'}
              <figure class="utility-still">
                <div class="utility-still-frame">
                  <img class="utility-still-img" src={still.url} alt={S.utility.popStillAlt} />
                  <button type="button" class="btn primary utility-still-save" title={S.utility.saveStillTitle} onclick={saveStill}>
                    <span class="codicon codicon-save" aria-hidden="true"></span>{S.utility.save}
                  </button>
                </div>
                {#if !still.textured}
                  <figcaption class="muted">{S.utility.popStillUntextured}</figcaption>
                {/if}
              </figure>
            {:else}
              <!-- Pending and error states fill the still box itself (the same frame the image
                   takes), so the image replaces the overlay in place and nothing below it moves. -->
              <figure class="utility-still">
                <div class="utility-still-frame">
                  <div class="utility-still-overlay">
                    {#if still && still.key === selKey && still.status === 'error'}
                      <p class="error" role="alert">{S.utility.popStillError}</p>
                    {:else if still && still.key === selKey && still.status === 'unavailable'}
                      <p class="muted">{S.utility.popStillUnavailable}</p>
                    {:else}
                      <div class="utility-still-pending" role="status" aria-label={S.utility.popRenderPending}>
                        <StatusChip block detail={S.utility.popRenderPending} />
                      </div>
                    {/if}
                  </div>
                </div>
              </figure>
            {/if}
          {:else if replayState === 'replay'}
            {#key selected.matchId + ':' + selected.throwTick + ':' + selected.thrower}
              <UtilityThrowReplay
                matchId={selected.matchId}
                throwTick={selected.throwTick}
                detTick={selected.detTick}
                decoyDetTick={selected.decoyDetTick ?? null}
                thrower={selected.thrower}
              />
            {/key}
          {/if}
        </div>
      </div>
    {/if}
  </Dialog>
</div>

<style>
  :global(.utility-library-results tbody tr) {
    cursor: pointer;
  }
  /* The view fills the content area's height. .content (main, style.css) is the scroller with 16px
     top and bottom padding and its height is the viewport's, but .app-views between it and this
     root has no height, so a percentage would not resolve: the root takes the content box directly.
     The root is a flex column: the header and filters keep their height, the table takes the rest. */
  .view.utility-library-view {
    height: calc(100vh - 32px);
    min-height: 0;
  }
  /* The table wrapper is the one scroller: the content scrolls under the sticky header, the header
     never moves. The global .sql-results rule caps it at 44vh; this view takes the remaining height.
     Its header is the table's own thead (one table, so the column widths stay aligned with the body). */
  .view.utility-library-view > :global(.utility-library-results) {
    flex: 1 1 0;
    min-height: 0;
    max-height: none;
    overflow-y: auto;
  }
  .view.utility-library-view > :global(.utility-library-results) :global(thead th) {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--panel);
  }
  :global(.dlg-back.utility-pin-back) {
    justify-content: center;
    align-items: center;
    padding: 16px;
  }
  :global(.dlg-panel.utility-pin-panel) {
    width: calc(100vw - 32px);
    height: calc(100vh - 32px);
    max-height: none;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    padding: 0;
    gap: 0;
  }
  .utility-pin-head {
    flex: 0 0 auto;
    display: flex;
    align-items: flex-start;
    gap: 1rem;
    padding: 1rem 1.25rem;
    border-bottom: 1px solid var(--border);
  }
  .utility-pin-close {
    flex: 0 0 auto;
    margin-left: auto;
  }
  .utility-pin-thrower,
  .utility-pin-position {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem;
  }
  /* The filter rows: the map tiles (the Maps directory's tile, logo only) over the kind toggles (icon
     only). Every filter button is one square of --util-filter-size, so both rows read as one set of
     tiles; each row centres its buttons and wraps onto the next line as needed. */
  .util-filters {
    --util-filter-size: 64px;
    flex: 0 0 auto;
    display: flex;
    flex-direction: column;
    /* stretch, not the global .util-filters flex-end (style-m3a.css): each row spans the column,
       so its justify-content: center centres the buttons. */
    align-items: stretch;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }
  .util-filter-row {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    align-items: center;
    gap: 0.5rem;
  }
  /* The map tiles are twice the kind toggles' square, the picture and its padding with them. */
  .util-map-tile {
    --util-map-tile-size: calc(var(--util-filter-size) * 2);
    flex: 0 0 var(--util-map-tile-size);
    width: var(--util-map-tile-size);
    height: var(--util-map-tile-size);
    min-width: 0;
  }
  .util-map-tile :global(.maps-tile) {
    padding: 12px;
  }
  .btn.util-kind-toggle {
    flex: 0 0 auto;
    width: var(--util-filter-size);
    height: var(--util-filter-size);
    padding: 0;
    box-sizing: border-box;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .btn.util-kind-toggle[aria-pressed='false'] {
    opacity: 0.45;
  }
  .util-kind-icon {
    width: 40px;
    height: 40px;
    object-fit: contain;
  }
  .util-no-match {
    margin: 0;
  }
  .utility-pin-notice {
    flex: 0 0 auto;
    margin: 0 0 0.5rem;
  }
  /* The pending and error states sit in an overlay that fills the still box, centred both ways. */
  .utility-still-overlay {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 1rem;
    box-sizing: border-box;
  }
  .utility-still-pending {
    display: flex;
    justify-content: center;
  }
  /* The Render pane fills the popup's height: the figure is a flex column, the frame takes the rest
     and the still (object-fit contain) centres in it. */
  .utility-still {
    margin: 0;
    flex: 1 1 0;
    min-height: 0;
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .utility-still-frame {
    position: relative;
    flex: 1 1 0;
    min-height: 0;
    width: 100%;
    background: var(--bg-deep, #000);
    border-radius: 4px;
    overflow: hidden;
  }
  .utility-still-img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  .utility-still-save {
    position: absolute;
    right: 0.75rem;
    bottom: 0.75rem;
  }
  /* The cells form one row that takes the header's full width: each cell is its content's width (min
     max-content, so a cell never wraps its own text) and the free space is shared among them, so no
     empty tracks sit between the last cell and the close button. Match and Thrower carry the most text,
     so they grow twice as fast as the rest. A narrow popup wraps the cells onto a second line. */
  .utility-pin-fields {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 0.5rem 1rem;
    margin: 0;
  }
  .utility-pin-fields > div {
    flex: 1 1 auto;
    min-width: max-content;
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
  }
  .utility-pin-fields > div:is(:nth-child(2), :nth-child(4)) {
    flex-grow: 2;
  }
  .utility-pin-fields dd {
    white-space: nowrap;
  }
  .utility-pin-fields .utility-pin-position {
    white-space: normal;
  }
  .utility-pin-fields dt {
    font-size: 0.85em;
    color: var(--muted);
  }
  .utility-pin-fields dd {
    margin: 0;
  }
  .utility-pin-fields .util-match-note {
    margin-left: 0.25rem;
  }
  /* The body is a flex column: the notice and the tabs keep their height, the pane below takes the
     rest (both tabs fill the vertical space). */
  .utility-pin-body {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    padding: 1rem 1.25rem;
  }
  .utility-pin-pane {
    flex: 1 1 0;
    min-height: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
  }
</style>
