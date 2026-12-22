<script>
  // UtilityLibrary: the Utility library view (#/utility-library/<kind>). It lists the grenades the
  // owner pinned from a match's throw log or the heatmap popup, one kind tab per path segment
  // (flash, smoke, he, fire, decoy; fire is molotov and incendiary). Each row is the shared grenade
  // row (UtilLogRow) over the pin's snapshot; the detonation's damage, blind and affected players are
  // the live join (a dash when the pin is stale or its match was deleted).
  // The rows follow the shared pin set (utilitypins.svelte.js): a pin or unpin anywhere (this view's
  // row, the match view's throw log) adds or removes only the affected rows, keyed by matchId:throwSeq,
  // so the rest of the table is not redrawn.
  // A row click (or Enter / Space) opens the pin in a fullscreen dialog (?pin=<match>:<throw tick>:<thrower>
  // in the route query): the pin's fields in the header, and a Replay tab (the throw looped in
  // isolation) and a Render tab (the first-person still).
  import { untrack } from 'svelte';
  import * as S from '../strings/index.js';
  import { componentQuery, loadUtilityPins, unpinUtility, errText } from '../services.js';
  import { refreshUtilPins, utilPinSet, utilPinKey, utilPinsLoaded } from '../utilitypins.svelte.js';
  import { DASH } from '../fmt.js';
  import { downloadBlob } from '../download.js';
  import { utilRowCells } from '../utilcells.js';
  import { UTILITY_KINDS } from '../router.js';
  import { scoreline } from '../teams.js';
  import { copyText } from '../clipboard.js';
  import { pinRowOf, setposCommand } from '../throwfacts.js';
  import HelpButton from '../components/HelpButton.svelte';
  import DataTable from '../components/DataTable.svelte';
  import Dialog from '../components/Dialog.svelte';
  import StatusChip from '../components/StatusChip.svelte';
  import ThrowChips from '../components/ThrowChips.svelte';
  import UtilLogRow from '../components/UtilLogRow.svelte';
  import UtilityThrowReplay from '../components/UtilityThrowReplay.svelte';
  import { parsePinQuery, pinQuery } from '../replay/utilitywindow.js';
  import { fetchUtilityStill, throwLookupSql, crouchedOf } from '../utilitystill.js';

  let { nav = () => {}, openDocs = () => {}, kind = 'flash', query = null } = $props();

  const TAB_LABEL = {
    flash: S.utility.libKindFlash,
    smoke: S.utility.libKindSmoke,
    he: S.utility.libKindHe,
    fire: S.utility.libKindFire,
    decoy: S.utility.libKindDecoy,
  };
  // The kinds each tab lists (fire is the molotov and incendiary pair): the live set's keys of
  // another tab's kinds never reload this one.
  const TAB_KINDS = {
    flash: ['flash'],
    smoke: ['smoke'],
    he: ['he'],
    fire: ['molotov', 'incendiary'],
    decoy: ['decoy'],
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

  const activeKind = $derived(UTILITY_KINDS.includes(kind) ? kind : 'flash');

  // One generation per read: a stale result never lands, and a kind change re-reads the whole tab.
  function load(k) {
    const my = ++gen;
    loaded = false;
    loadUtilityPins(k).then(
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
    const k = activeKind;
    load(k);
    return () => {
      gen++;
    };
  });

  // The triple a row is named by in the shared set (utilPinKey), and the row key the table keys on.
  const tripleOf = (p) => utilPinKey(p.matchId, p.throwTick, p.thrower, p.kind);
  const rowKeyOf = (p) => p.matchId + ':' + p.throwSeq;
  const kindOfKey = (key) => key.slice(key.lastIndexOf('|') + 1);

  // The live reconcile: the shared pin set changed. Rows whose pin is gone are removed in place;
  // when a pin of this tab was added, the tab's rows are read once and only the new rows are
  // inserted (the kept rows are the same objects, so their table rows are not redrawn). A failed
  // read leaves the rows as they were.
  let reGen = 0;
  function reconcile(k) {
    if (!loaded || !utilPinsLoaded()) return; // the first load of the tab lands the set itself
    const keys = utilPinSet();
    const kept = pins.filter((p) => keys[tripleOf(p)]);
    if (kept.length !== pins.length) pins = kept;
    const have = new Set(kept.map(tripleOf));
    const kinds = TAB_KINDS[k] || [];
    const added = Object.keys(keys).some((key) => !have.has(key) && kinds.includes(kindOfKey(key)));
    if (!added) return;
    const my = ++reGen;
    const myGen = gen;
    loadUtilityPins(k).then(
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
    untrack(() => reconcile(activeKind));
  });

  // Unpin writes the unpin directly (the toggle decides from the shared set, and a row of this tab is
  // always pinned). The shared set is re-read after, and this view's rows follow it through reconcile.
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
    nav(`/utility-library/${activeKind}?pin=${pinQuery(p)}`);
  }
  function closePin() {
    nav(`/utility-library/${activeKind}`);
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
    const ac = new AbortController();
    inflight = { key, ac };
    still = null;
    const finish = () => {
      if (inflight && inflight.ac === ac) inflight = null;
    };
    (async () => {
      // The crouch state is the throw row's, not the pin's: a failed lookup draws the standing still.
      let crouched = false;
      try {
        crouched = crouchedOf(await componentQuery(throwLookupSql(p)));
      } catch {
        crouched = false;
      }
      if (ac.signal.aborted) return;
      try {
        const r = await fetchUtilityStill(p, ac.signal, { crouched });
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

  // The popup's copy button: the same setpos/setang pair the row's copy button puts on the clipboard.
  const selCmd = $derived(selRow ? setposCommand(selRow.throw?.pos, selRow.throw?.ang) : null);
  // The popup header's values: the row's own cells (utilRowCells), so the header reads the row exactly.
  const selCells = $derived(selRow ? utilRowCells(selRow) : null);
  function copySelected() {
    if (selCmd) copyText(selCmd).catch((e) => (error = errText(e)));
  }
</script>

<div class="view">
  <header class="view-header">
    <h1>{S.utility.libTitle}</h1>
    <span class="muted">{S.utility.libHint}</span>
    <div class="spacer"></div>
    <HelpButton section="utility-library" {openDocs} />
  </header>

  <div class="tabs" role="tablist" aria-label={S.utility.libTitle}>
    {#each UTILITY_KINDS as k (k)}
      <button
        type="button"
        role="tab"
        class="tab"
        class:active={kind === k}
        aria-selected={kind === k}
        tabindex={kind === k ? 0 : -1}
        onclick={() => nav(`/utility-library/${k}`)}>{TAB_LABEL[k]}</button
      >
    {/each}
  </div>

  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}

  {#if loaded && pins.length === 0 && !error}
    <div class="empty">
      <p class="empty-title" role="status">{S.utility.libEmpty}</p>
    </div>
  {:else if pins.length}
    <DataTable wrapClass="sql-results utility-library-results">
      {#snippet thead()}
        <tr>
          <th scope="col">{S.utility.libColMatch}</th>
          <th scope="col">{S.utility.colKind}</th>
          <th scope="col">{S.utility.colThrower}</th>
          <th scope="col" class="num">{S.utility.colDamage}</th>
          <th scope="col" class="num">{S.utility.colBlind}</th>
          <th scope="col" class="num">{S.utility.colAffected}</th>
          <th scope="col">{S.utility.colDetPosition}</th>
          <th scope="col">{S.utility.colPosition}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each pins as p (rowKeyOf(p))}
          <UtilLogRow
            r={pinRowOf(p)}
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
          <button type="button" role="tab" class="tab" class:active={popTab === 'replay'} aria-selected={popTab === 'replay'}
            onclick={() => (popTab = 'replay')}>{S.utility.popTabReplay}</button>
          <button type="button" role="tab" class="tab" class:active={popTab === 'render'} aria-selected={popTab === 'render'}
            onclick={() => (popTab = 'render')}>{S.utility.popTabRender}</button>
        </div>
        <div class="utility-pin-pane">
          {#if popTab === 'render'}
            {#if still && still.key === selKey && still.status === 'ready'}
              <figure class="utility-still">
                <div class="utility-still-frame">
                  <img class="utility-still-img" src={still.url} alt={S.utility.popStillAlt} />
                  <svg class="utility-still-cross" width="24" height="24" viewBox="0 0 24 24" aria-label={S.utility.crosshairTitle} role="img">
                    <path d="M0 12H8M16 12H24M12 0V8M12 16V24" stroke="rgb(0,255,0)" stroke-width="1" fill="none" shape-rendering="crispEdges" />
                  </svg>
                  <button type="button" class="btn primary utility-still-save" title={S.utility.saveStillTitle} onclick={saveStill}>
                    <span class="codicon codicon-save" aria-hidden="true"></span>{S.utility.save}
                  </button>
                </div>
                {#if !still.textured}
                  <figcaption class="muted">{S.utility.popStillUntextured}</figcaption>
                {/if}
              </figure>
            {:else if still && still.key === selKey && still.status === 'error'}
              <p class="error" role="alert">{S.utility.popStillError}</p>
            {:else}
              <div class="utility-still-pending" role="status" aria-label={S.utility.popRenderPending}>
                <StatusChip block detail={S.utility.popRenderPending} />
              </div>
            {/if}
          {:else if replayState === 'replay'}
            {#key selected.matchId + ':' + selected.throwTick + ':' + selected.thrower}
              <UtilityThrowReplay
                matchId={selected.matchId}
                throwTick={selected.throwTick}
                detTick={selected.detTick}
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
  .utility-pin-notice {
    flex: 0 0 auto;
    margin: 0 0 0.5rem;
  }
  .utility-still-pending {
    display: flex;
    justify-content: center;
    padding: 2rem 0;
  }
  /* The Render pane fills the popup's height: the figure is a flex column, the frame takes the rest
     and the still (object-fit contain) centres in it, so the crosshair at the frame's centre is the
     still's centre. */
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
  .utility-still-cross {
    position: absolute;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    pointer-events: none;
    overflow: visible;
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
  .utility-pin-fields > div:is(:first-child, :nth-child(3)) {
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
