<script>
  // MapRenderList: the extracted maps of the CS2 data dialog, one row per map, with its high-res
  // render state and its button. A render batch draws its maps as the budget allows (renderqueue.js): the running
  // row shows its step and progress, a waiting row can be taken out, a failed row says why. The
  // rows come from the queue's state and the run's rows (Go); this component only presents them.
  import * as S from '../strings/index.js';
  import StatusChip from './StatusChip.svelte';
  import { onMount } from 'svelte';
  import { stepText, stateText } from '../assetrunrows.js';
  import { mapDetailAllowed } from '../replay/exportSettings.js';
  import { tileDetail, loadTileDetail } from '../tiledetailstore.js';

  // maps: [{name, render, sourceUpp}] from ExtractedMaps (sourceUpp: the map's game radar detail). queue: the
  // render queue's state ({running, waiting, failed, run}). locked: a read runs (every button waits for it).
  let { maps = [], queue = { running: [], waiting: [], failed: {}, run: null }, locked = false, onRender, onCancel } =
    $props();

  const t = S.common;
  onMount(() => {
    loadTileDetail();
  });
  const SHORT = {
    sd: t.renderResSd,
    hd: t.renderResHd,
    fhd: t.renderResFhd,
    qhd: t.renderResQhd,
    uhd4k: t.renderResUhd4k,
  };
  const itemOf = (name) => (queue.run?.items || []).find((it) => it.kind === 'map' && it.name === name);

  // The one state of a row: running (its step), waiting, failed (with its reason), else the render.
  function rowOf(m) {
    if ((queue.running || []).includes(m.name)) {
      const it = itemOf(m.name);
      return { kind: 'running', text: (it && stepText(it, t)) || stateText('running', t), fraction: it?.fraction ?? 0 };
    }
    if (queue.waiting.includes(m.name)) return { kind: 'waiting', text: t.runStateQueued };
    if (queue.failed?.[m.name]) return { kind: 'failed', text: t.runStateFailed, reason: queue.failed[m.name] };
    // The chosen resolution is not finer than this map's game radar: no usable Render button, with the reason.
    if (!mapDetailAllowed($tileDetail, m.sourceUpp)) return { kind: 'refused', text: t.renderRefusedReason };
    if (m.render && SHORT[m.render]) return { kind: 'done', text: S.fill(t.renderStateHighRes, { res: SHORT[m.render] }) };
    return { kind: 'none', text: t.renderStateNone };
  }
</script>

<ul class="mrl" role="list" aria-label={t.renderListLabel}>
  {#each maps as m (m.name)}
    {const row = $derived(rowOf(m))}
    <li class="mrl-row mrl-{row.kind}">
      <div class="mrl-line">
        <span class="mrl-name" title={m.name}>{m.name}</span>
        <span class="mrl-state">{row.text}</span>
        <span class="mrl-bar">
          {#if row.kind === 'running'}
            <StatusChip inline progress={row.fraction} />
          {/if}
        </span>
        <span class="mrl-action">
          {#if row.kind === 'waiting'}
            <button type="button" class="btn" onclick={() => onCancel?.(m.name)}>{t.renderCancelButton}</button>
          {:else if row.kind === 'running'}
            <button type="button" class="btn" disabled>{t.renderButton}</button>
          {:else}
            <button
              type="button"
              class="btn"
              disabled={locked || row.kind === 'refused'}
              onclick={() => onRender?.(m.name)}
            >
              {m.render ? t.renderAgainButton : t.renderButton}
            </button>
          {/if}
        </span>
      </div>
      {#if row.kind === 'failed'}
        <p class="error mrl-extra" role="status">{row.reason}</p>
      {/if}
    </li>
  {/each}
</ul>

<style>
  /* One set of tracks for every row, so the columns line up. The list has no scroll of its own:
     the dialog's body is the one scroll area. */
  .mrl {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .mrl-row {
    border-bottom: 1px solid var(--border, rgba(127, 127, 127, 0.25));
    padding: 6px 0;
  }
  .mrl-line {
    display: grid;
    /* Fixed-width tracks: every row shares them, so the columns line up across the rows. */
    grid-template-columns: minmax(0, 1.1fr) minmax(0, 2.4fr) minmax(0, 1fr) 128px;
    align-items: center;
    gap: 8px 12px;
    font-variant-numeric: tabular-nums;
  }
  .mrl-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mrl-state {
    opacity: 0.85;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mrl-bar {
    min-width: 0;
  }
  .mrl-bar :global(.chip) {
    width: 100%;
  }
  .mrl-action {
    justify-self: end;
    white-space: nowrap;
  }
  /* The reason under a failed row: plain text in the error colour, not a banner. */
  .mrl-extra {
    margin: 4px 0 0;
    padding: 0;
    border: 0;
    background: none;
    font-size: 0.85em;
    overflow-wrap: anywhere;
  }
</style>
