<script>
  // UtilityLibrary: the Utility library view (#/utility-library/<kind>). It lists the grenades the
  // owner pinned from a match's throw log or the heatmap popup, one kind tab per path segment
  // (flash, smoke, he, fire, decoy; fire is molotov and incendiary). Each pin shows its stored
  // snapshot; the detonation's damage, blind and affected players are the live join (a dash when
  // the pin is stale or its match was deleted). Unpin writes through the same toggle as the rows.
  // A row click (or Enter / Space) opens the pin in a fullscreen dialog (?pin=<match>:<throw tick>:<thrower>
  // in the route query): the row's fields in the header, and a Render tab and a Replay tab (the
  // Replay tab loops the throw in isolation).
  import * as S from '../strings/index.js';
  import { componentQuery, loadUtilityPins, unpinUtility, errText } from '../services.js';
  import { refreshUtilPins } from '../utilitypins.svelte.js';
  import { DASH, fmtMs, fmtZeroDash } from '../fmt.js';
  import { utilKindLabel } from '../heatkinds.js';
  import { parseJsonArray } from '../helperdefs.js';
  import { UTILITY_KINDS } from '../router.js';
  import HelpButton from '../components/HelpButton.svelte';
  import DataTable from '../components/DataTable.svelte';
  import Dialog from '../components/Dialog.svelte';
  import StatusChip from '../components/StatusChip.svelte';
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
  const STATE_LABEL = {
    current: '',
    stale: S.utility.libStateStale,
    missing: S.utility.libStateMissing,
  };

  let pins = $state([]);
  let loaded = $state(false);
  let error = $state('');
  let gen = 0;

  // One generation per read: a stale result never lands, and a kind change re-reads.
  function load(k) {
    const my = ++gen;
    loaded = false;
    loadUtilityPins(k).then(
      (rows) => {
        if (my !== gen) return;
        pins = rows;
        error = '';
        loaded = true;
      },
      (e) => {
        if (my !== gen) return;
        error = errText(e);
        loaded = true;
      },
    );
  }
  $effect(() => {
    const k = UTILITY_KINDS.includes(kind) ? kind : 'flash';
    load(k);
    return () => {
      gen++;
    };
  });

  // Every row here is pinned, so unpin writes the unpin directly (the toggle decides from the shared
  // set, which this view does not load, and would send an already-pinned row to pin). The shared set
  // is re-read after, so the throw log rows agree with the store.
  function unpin(p) {
    unpinUtility(p.matchId, p.throwTick, p.thrower, p.kind)
      .then(() => {
        refreshUtilPins();
        load(UTILITY_KINDS.includes(kind) ? kind : 'flash');
      })
      .catch((e) => (error = errText(e)));
  }

  const affectedCount = (p) => (p.affected == null ? null : parseJsonArray(p.affected).length);
  const zoneCell = (z) => z || DASH;

  const activeKind = $derived(UTILITY_KINDS.includes(kind) ? kind : 'flash');
  // The popup's pin: the route's triple, matched against the loaded rows of this tab.
  const pinSel = $derived(parsePinQuery(query && query.pin));
  const selected = $derived(
    pinSel
      ? pins.find(
          (p) => p.matchId === pinSel.matchId && p.throwTick === pinSel.throwTick && String(p.thrower) === pinSel.thrower,
        ) || null
      : null,
  );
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
  // The Replay tab is the default: the throw's loop is what the popup is for.
  let popTab = $state('replay');

  function openPin(p) {
    popTab = 'replay';
    nav(`/utility-library/${activeKind}?pin=${pinQuery(p)}`);
  }
  // The row is the open target. Enter and Space open it only when the row itself has focus, so a
  // key on the match or unpin button does not also open the popup.
  function rowKey(e, p) {
    if (e.target !== e.currentTarget) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      openPin(p);
    }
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
  let still = $state(null); // { key, status: 'ready' | 'error', url?, textured? }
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
      still = { key, status: 'ready', url: hit.url, textured: hit.textured };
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
        still = { key, status: 'ready', url: r.url, textured: r.textured };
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
          <th scope="col">{S.utility.colKind}</th>
          <th scope="col">{S.utility.libColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col">{S.heatmaps.listColRound}</th>
          <th scope="col">{S.utility.colThrower}</th>
          <th scope="col">{S.utility.colPosition}</th>
          <th scope="col" class="num">{S.utility.colDamage}</th>
          <th scope="col" class="num">{S.utility.colBlind}</th>
          <th scope="col" class="num">{S.utility.colAffected}</th>
          <th scope="col">{S.utility.libColState}</th>
          <th scope="col"><span class="sr-only">{S.utility.libUnpin}</span></th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each pins as p (p.matchId + ':' + p.throwSeq)}
          <tr
            class="util-row"
            role="button"
            tabindex="0"
            aria-haspopup="dialog"
            onclick={() => openPin(p)}
            onkeydown={(e) => rowKey(e, p)}
          >
            <td><span class="chip util-kind {p.kind}">{utilKindLabel(p.kind)}</span></td>
            <td>
              {#if p.state !== 'missing'}
                <button
                  class="btn small ghost"
                  title={S.utility.libOpenMatch}
                  onclick={(e) => {
                    e.stopPropagation();
                    nav(`/match/${p.matchId}`);
                  }}
                  >#{p.matchId}</button
                >
              {:else}
                <span class="muted" title={S.utility.libDeletedMatch}>{DASH}</span>
              {/if}
            </td>
            <td class="mono">{p.map || DASH}</td>
            <td class="mono">{p.round}</td>
            <td>{p.throwerName || p.thrower || DASH}</td>
            <td class="muted">{zoneCell(p.zone)}</td>
            <td class="num">{p.damage == null ? DASH : fmtZeroDash(p.damage, S.utility.unitDamage)}</td>
            <td class="num">{p.flashMs == null || p.flashMs <= 0 ? DASH : fmtMs(p.flashMs)}</td>
            <td class="num">{affectedCount(p) == null ? DASH : fmtZeroDash(affectedCount(p), S.utility.unitAffected)}</td>
            <td class="muted">{STATE_LABEL[p.state] || DASH}</td>
            <td>
              <button
                class="btn small ghost util-unpin"
                title={S.utility.libUnpinTitle}
                aria-label={S.utility.libUnpinTitle}
                onclick={(e) => {
                  e.stopPropagation();
                  unpin(p);
                }}
              >
                <span class="codicon codicon-pinned" aria-hidden="true"></span>
              </button>
            </td>
          </tr>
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
            <dt>{S.utility.colKind}</dt>
            <dd>{utilKindLabel(selected.kind)}</dd>
          </div>
          <div>
            <dt>{S.utility.colThrower}</dt>
            <dd>{selected.throwerName || selected.thrower || DASH}</dd>
          </div>
          <div>
            <dt>{S.utility.popFieldMap}</dt>
            <dd class="mono">{selected.map || DASH}</dd>
          </div>
          <div>
            <dt>{S.utility.popFieldRound}</dt>
            <dd class="mono">{selected.round}</dd>
          </div>
          <div>
            <dt>{S.utility.popFieldTick}</dt>
            <dd class="mono">{selected.throwTick}</dd>
          </div>
          <div>
            <dt>{S.utility.popFieldZone}</dt>
            <dd>{zoneCell(selected.zone)}</dd>
          </div>
          <div>
            <dt>{S.utility.colDamage}</dt>
            <dd class="num">{selected.damage == null ? DASH : fmtZeroDash(selected.damage, S.utility.unitDamage)}</dd>
          </div>
          <div>
            <dt>{S.utility.colBlind}</dt>
            <dd class="num">{selected.flashMs == null || selected.flashMs <= 0 ? DASH : fmtMs(selected.flashMs)}</dd>
          </div>
          <div>
            <dt>{S.utility.colAffected}</dt>
            <dd class="num">{affectedCount(selected) == null ? DASH : fmtZeroDash(affectedCount(selected), S.utility.unitAffected)}</dd>
          </div>
          <div>
            <dt>{S.utility.libColState}</dt>
            <dd>{STATE_LABEL[selected.state] || DASH}</dd>
          </div>
        </dl>
        <button class="btn utility-pin-close" title={S.common.closeLabel} aria-label={S.common.closeLabel} onclick={closePin}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      </header>
      <div class="utility-pin-body">
        {#if NOTICE[replayState]}
          <p class="muted" role="status">{NOTICE[replayState]()}</p>
        {/if}
        <div class="tabs" role="tablist" aria-label={S.utility.libTitle}>
          <button type="button" role="tab" class="tab" class:active={popTab === 'render'} aria-selected={popTab === 'render'}
            onclick={() => (popTab = 'render')}>{S.utility.popTabRender}</button>
          <button type="button" role="tab" class="tab" class:active={popTab === 'replay'} aria-selected={popTab === 'replay'}
            onclick={() => (popTab = 'replay')}>{S.utility.popTabReplay}</button>
        </div>
        {#if popTab === 'render'}
          {#if still && still.key === selKey && still.status === 'ready'}
            <figure class="utility-still">
              <img class="utility-still-img" src={still.url} alt={S.utility.popStillAlt} />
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
    {/if}
  </Dialog>
</div>

<style>
  .util-unpin {
    color: var(--accent);
    background: var(--accent-12);
    box-shadow: inset 0 0 0 1px var(--accent-40);
  }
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
  .utility-still-pending {
    display: flex;
    justify-content: center;
    padding: 2rem 0;
  }
  .utility-still {
    margin: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
  }
  .utility-still-img {
    display: block;
    width: 100%;
    height: calc(100vh - 16rem);
    object-fit: contain;
    background: var(--bg-deep, #000);
    border-radius: 4px;
  }
  .utility-pin-fields {
    flex: 1 1 auto;
    min-width: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr));
    gap: 0.5rem 1rem;
    margin: 0;
  }
  .utility-pin-fields > div {
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
  }
  .utility-pin-fields dt {
    font-size: 0.85em;
    color: var(--muted);
  }
  .utility-pin-fields dd {
    margin: 0;
  }
  .utility-pin-body {
    flex: 1 1 auto;
    min-height: 0;
    overflow: auto;
    padding: 1rem 1.25rem;
  }
</style>
