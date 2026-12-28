<script>
  // AssetRunList — the one progress list of a CS2 data read. Only the CS2
  // data dialog (MapPackPrompt) renders it; Settings opens that dialog and
  // shows nothing of its own. The overall line (count, time left) sits on
  // top; under it one row per map and per install step: name, state, the
  // step in words and the row's own progress (StatusChip inline). Failed
  // rows stay first; the list scrolls past 12 rows at a fixed height. The
  // rows come from the Go run state (assetRunSnapshot.items); this component
  // only presents them.
  import * as S from '../strings/index.js';
  import StatusChip from './StatusChip.svelte';
  import { estimateLeftMs, leftText, countLine, stepText, stateText } from '../assetrunrows.js';

  // items: the Go rows. fraction: the overall 0..1. startedAt: ms when the
  // read was first seen (the estimate counts from it; 0 = no read going).
  let { items = [], fraction = 0, startedAt = 0 } = $props();

  const t = S.common;
  // The clock ticks about once a second while a read goes, so the time left
  // moves between progress payloads. Nothing here is a live region, so the
  // ticking text is not announced.
  let now = $state(Date.now());
  $effect(() => {
    if (!startedAt) return;
    now = Date.now();
    const tick = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(tick);
  });
  const left = $derived(leftText(estimateLeftMs({ startedAt, now, fraction }), t));
  const rowName = (it) => {
    if (it.kind === 'map') return it.name;
    return {
      icons: t.runNameIcons,
      sounds: t.runNameSounds,
      weapons: t.runNameWeapons,
      promote: t.runNamePromote,
    }[it.kind] || it.id;
  };
  const showProgress = (it) => it.state === 'running' || it.state === 'done';
</script>

<div class="arl">
  <p class="arl-top">
    <span>{countLine(items, t)}</span>
    <span class="muted">{left}</span>
  </p>
  <StatusChip block={false} progress={fraction} />
  <ul class="arl-rows" role="list" aria-label={t.runListLabel} tabindex="0">
    {#each items as it (it.id)}
      <li class="arl-row arl-{it.state}">
        <span class="arl-name">{rowName(it)}</span>
        <span class="arl-state">{stateText(it.state, t)}</span>
        <span class="arl-step muted">{it.state === 'running' ? stepText(it, t) : ''}</span>
        <span class="arl-bar">
          {#if showProgress(it)}
            <StatusChip inline progress={it.state === 'done' ? 1 : it.fraction} />
          {/if}
        </span>
        {#if it.error}
          <span class="error" role="status">{S.fill(t.runRowError, { error: it.error })}</span>
        {/if}
        {#if it.note}
          <span class="arl-note muted">{S.fill(t.runRowNote, { note: it.note })}</span>
        {/if}
      </li>
    {/each}
  </ul>
</div>

<style>
  .arl-top {
    display: flex;
    justify-content: space-between;
    gap: 12px;
    margin: 8px 0 6px;
  }
  .arl-rows {
    list-style: none;
    margin: 8px 0;
    padding: 0 6px 0 0;
    max-height: 16rem; /* about 12 rows; longer lists scroll */
    overflow-y: auto;
  }
  .arl-row {
    display: grid;
    grid-template-columns: minmax(5.5rem, 1fr) minmax(4.5rem, 0.8fr) minmax(6rem, 1.4fr) 6.5rem;
    gap: 4px 10px;
    align-items: center;
    padding: 4px 0;
    border-bottom: 1px solid var(--border, rgba(127, 127, 127, 0.25));
  }
  .arl-name {
    overflow-wrap: anywhere;
  }
  .arl-row .error {
    grid-column: 1 / -1;
  }
  .arl-note {
    grid-column: 1 / -1;
    font-size: 0.85em;
  }
</style>
