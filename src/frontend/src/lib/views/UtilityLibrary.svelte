<script>
  // UtilityLibrary: the Utility library view (#/utility-library/<kind>). It lists the grenades the
  // owner pinned from a match's throw log or the heatmap popup, one kind tab per path segment
  // (flash, smoke, he, fire, decoy; fire is molotov and incendiary). Each pin shows its stored
  // snapshot; the detonation's damage, blind and affected players are the live join (a dash when
  // the pin is stale or its match was deleted). Unpin writes through the same toggle as the rows.
  import * as S from '../strings/index.js';
  import { loadUtilityPins, errText } from '../services.js';
  import { toggleUtilPin } from '../utilitypins.svelte.js';
  import { DASH, fmtMs, fmtZeroDash } from '../fmt.js';
  import { utilKindLabel } from '../heatkinds.js';
  import { parseJsonArray } from '../helperdefs.js';
  import { UTILITY_KINDS } from '../router.js';
  import HelpButton from '../components/HelpButton.svelte';
  import DataTable from '../components/DataTable.svelte';

  let { nav = () => {}, openDocs = () => {}, kind = 'flash' } = $props();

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
              <button class="btn small ghost" title={S.utility.libUnpinTitle} aria-label={S.utility.libUnpinTitle} onclick={() => unpin(p)}>
                <span class="codicon codicon-pinned" aria-hidden="true"></span>
              </button>
            </td>
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>
