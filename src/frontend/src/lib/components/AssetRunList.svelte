<script>
  // AssetRunList — the one progress list of a CS2 data read. Only the CS2
  // data dialog (MapPackPrompt) renders it; Settings opens that dialog and
  // shows nothing of its own. The overall line sits on top (count, time
  // left) with the overall bar over the full width. Under it one line per
  // map and per install step: name, what it is doing (the step while it
  // runs, else the state word), and the row's progress while it runs. Notes
  // and errors sit under their row over the full width. The list scrolls
  // inside half the window. The rows come from the Go run state
  // (assetRunSnapshot.items); this component only presents them.
  import * as S from '../strings/index.js';
  import StatusChip from './StatusChip.svelte';
  import { estimateLeftMs, leftText, countLine, stepText, stateText } from '../assetrunrows.js';

  // items: the Go rows. fraction: the overall 0..1. startedAt: ms when the
  // read's own work began (the estimate counts from it; 0 = no read going or
  // still waiting). waiting: the wait in progress ("imports" while running
  // imports finish); the time left then says so instead of a number.
  let { items = [], fraction = 0, startedAt = 0, waiting = '' } = $props();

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
  // The time left shows only while the read's own work runs: a wait says so,
  // and a finished read (startedAt 0 again) shows no time left at all.
  const left = $derived(
    waiting
      ? t.runWaitingImports
      : startedAt
        ? leftText(estimateLeftMs({ startedAt, now, fraction }), t)
        : '',
  );
  const rowName = (it) => {
    if (it.kind === 'map') return it.name;
    return {
      icons: t.runNameIcons,
      sounds: t.runNameSounds,
      weapons: t.runNameWeapons,
      promote: t.runNamePromote,
    }[it.kind] || it.id;
  };
  // A running row names its step in place of the state word; every other
  // state keeps its word (Waiting, Done, Failed, Not started).
  const doing = (it) => (it.state === 'running' && stepText(it, t)) || stateText(it.state, t);
  // Only a running row shows progress: a finished row has no pill.
  const showProgress = (it) => it.state === 'running';
</script>

<div class="arl">
  <div class="arl-overall">
    <p class="arl-top">
      <span>{countLine(items, t)}</span>
      <span class="muted">{left}</span>
    </p>
    <StatusChip block={false} progress={fraction} />
  </div>
  <ul class="arl-rows" role="list" aria-label={t.runListLabel} tabindex="0">
    {#each items as it (it.id)}
      <li class="arl-row arl-{it.state}">
        <div class="arl-line">
          <span class="arl-name">{rowName(it)}</span>
          <span class="arl-state">{doing(it)}</span>
          <span class="arl-bar">
            {#if showProgress(it)}
              <StatusChip inline progress={it.fraction} />
            {/if}
          </span>
        </div>
        {#if it.error}
          <p class="error arl-extra" role="status">{S.fill(t.runRowError, { error: it.error })}</p>
        {/if}
        {#if it.note}
          <p class="arl-note muted arl-extra">{S.fill(t.runRowNote, { note: it.note })}</p>
        {/if}
      </li>
    {/each}
  </ul>
</div>

<style>
  .arl {
    min-width: 0;
  }
  .arl-top {
    display: flex;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 4px 12px;
    margin: 8px 0 6px;
  }
  /* The overall bar takes the full width: the chip and its bar stretch. */
  .arl-overall :global(.chip) {
    display: flex;
    width: 100%;
    box-sizing: border-box;
  }
  .arl-overall :global(.chip-bar) {
    flex: 1 1 auto;
    width: auto;
    height: 8px;
    min-width: 0;
  }
  .arl-rows {
    list-style: none;
    margin: 8px 0;
    padding: 0 6px 0 0;
    /* Half the window at most (the dialog is a column with a fixed top),
       and never a horizontal scroll: long names wrap inside the line. */
    max-height: min(50vh, 26rem);
    overflow-x: hidden;
    overflow-y: auto;
  }
  .arl-row {
    padding: 6px 0;
    border-bottom: 1px solid var(--border, rgba(127, 127, 127, 0.25));
  }
  .arl-line {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto;
    gap: 4px 12px;
    align-items: center;
  }
  .arl-name {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .arl-state {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .arl-bar :global(.chip-bar) {
    width: 5rem;
  }
  .arl-extra {
    margin: 4px 0 0;
    font-size: 0.85em;
    overflow-wrap: anywhere;
  }
</style>
