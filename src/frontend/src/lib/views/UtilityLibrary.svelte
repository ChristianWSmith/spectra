<script>
  // UtilityLibrary: the Utility library view (#/utility-library/<kind>). It lists the grenades the
  // owner pinned from a match's throw log or the heatmap popup, one kind tab per path segment
  // (flash, smoke, he, fire, decoy; fire is molotov and incendiary). Each pin shows its stored
  // snapshot; the detonation's damage, blind and affected players are the live join (a dash when
  // the pin is stale or its match was deleted). Unpin writes through the same toggle as the rows.
  // A row's Details button opens the pin in a dialog (?pin=<match>:<throw tick>:<thrower> in the
  // route query): its snapshot and live values, and a Replay tab that loops the throw in isolation.
  import * as S from '../strings/index.js';
  import { loadUtilityPins, errText } from '../services.js';
  import { toggleUtilPin } from '../utilitypins.svelte.js';
  import { DASH, fmtMs, fmtZeroDash } from '../fmt.js';
  import { utilKindLabel } from '../heatkinds.js';
  import { parseJsonArray } from '../helperdefs.js';
  import { UTILITY_KINDS } from '../router.js';
  import HelpButton from '../components/HelpButton.svelte';
  import DataTable from '../components/DataTable.svelte';
  import Dialog from '../components/Dialog.svelte';
  import UtilityThrowReplay from '../components/UtilityThrowReplay.svelte';
  import { parsePinQuery, pinQuery } from '../replay/utilitywindow.js';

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

  function unpin(p) {
    toggleUtilPin(p.matchId, p.throwTick, p.thrower, p.kind)
      .then(() => load(UTILITY_KINDS.includes(kind) ? kind : 'flash'))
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
  let popTab = $state('details');

  function openPin(p) {
    popTab = 'details';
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
          <th scope="col"><span class="sr-only">{S.utility.libOpenPin}</span></th>
          <th scope="col"><span class="sr-only">{S.utility.libUnpin}</span></th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each pins as p (p.matchId + ':' + p.throwSeq)}
          <tr>
            <td><span class="chip util-kind {p.kind}">{utilKindLabel(p.kind)}</span></td>
            <td>
              {#if p.state !== 'missing'}
                <button class="btn small ghost" title={S.utility.libOpenMatch} onclick={() => nav(`/match/${p.matchId}`)}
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
              <button class="btn small ghost" title={S.utility.libOpenPinTitle} onclick={() => openPin(p)}
                >{S.utility.libOpenPin}</button
              >
            </td>
            <td>
              <button class="btn small ghost" title={S.utility.libUnpinTitle} aria-label={S.utility.libUnpinTitle} onclick={() => unpin(p)}>
                <span class="codicon codicon-pinned" aria-hidden="true"></span>
              </button>
            </td>
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {/if}

  <Dialog open={!!selected} label={S.utility.popTitle} panelClass="utility-pin-panel" onClose={closePin}>
    {#if selected}
      <header class="dialog-head">
        <h2>{S.utility.popTitle}</h2>
        <span class="chip util-kind {selected.kind}">{utilKindLabel(selected.kind)}</span>
      </header>
      <div class="tabs" role="tablist" aria-label={S.utility.popTitle}>
        <button type="button" role="tab" class="tab" class:active={popTab === 'details'} aria-selected={popTab === 'details'}
          onclick={() => (popTab = 'details')}>{S.utility.popTabDetails}</button>
        <button type="button" role="tab" class="tab" class:active={popTab === 'replay'} aria-selected={popTab === 'replay'}
          onclick={() => (popTab = 'replay')}>{S.utility.popTabReplay}</button>
      </div>
      {#if popTab === 'details'}
        {#if NOTICE[replayState]}
          <p class="muted" role="status">{NOTICE[replayState]()}</p>
        {:else if replayState === 'replay'}
          <p class="muted">{S.utility.popNoLive}</p>
        {/if}
        <dl class="kv utility-pin-fields">
          <dt>{S.utility.colKind}</dt>
          <dd>{utilKindLabel(selected.kind)}</dd>
          <dt>{S.utility.colThrower}</dt>
          <dd>{selected.throwerName || selected.thrower || DASH}</dd>
          <dt>{S.utility.popFieldMap}</dt>
          <dd class="mono">{selected.map || DASH}</dd>
          <dt>{S.utility.popFieldRound}</dt>
          <dd class="mono">{selected.round}</dd>
          <dt>{S.utility.popFieldTick}</dt>
          <dd class="mono">{selected.throwTick}</dd>
          <dt>{S.utility.popFieldZone}</dt>
          <dd>{zoneCell(selected.zone)}</dd>
          <dt>{S.utility.colDamage}</dt>
          <dd class="num">{selected.damage == null ? DASH : fmtZeroDash(selected.damage, S.utility.unitDamage)}</dd>
          <dt>{S.utility.colBlind}</dt>
          <dd class="num">{selected.flashMs == null || selected.flashMs <= 0 ? DASH : fmtMs(selected.flashMs)}</dd>
          <dt>{S.utility.colAffected}</dt>
          <dd class="num">{affectedCount(selected) == null ? DASH : fmtZeroDash(affectedCount(selected), S.utility.unitAffected)}</dd>
          <dt>{S.utility.libColState}</dt>
          <dd>{STATE_LABEL[selected.state] || DASH}</dd>
        </dl>
      {:else if replayState === 'replay'}
        {#key selected.matchId + ':' + selected.throwTick + ':' + selected.thrower}
          <UtilityThrowReplay
            matchId={selected.matchId}
            throwTick={selected.throwTick}
            detTick={selected.detTick}
            thrower={selected.thrower}
          />
        {/key}
      {:else}
        <p class="muted" role="status">{NOTICE[replayState] ? NOTICE[replayState]() : ''}</p>
      {/if}
    {/if}
  </Dialog>
</div>

<style>
  .utility-pin-fields {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 0.25rem 1rem;
    margin: 0.75rem 0 0;
  }
  .utility-pin-fields dd {
    margin: 0;
  }
</style>
