<script>
  // AssetRunList — the one progress list of a CS2 data read. Only the CS2
  // data dialog (MapPackPrompt) renders it; Settings opens that dialog and
  // shows nothing of its own. The overall line sits on top (count, time
  // left) with the overall bar over the full width. Under it one line per
  // map and per install step: name, what it is doing (the step while it
  // runs, else the state word), and the row's progress while it runs. Notes
  // and errors sit under their row over the full width. The list scrolls
  // inside the panel that holds it (the CS2 data popup's tab panel scrolls). The rows come from the Go run state
  // (assetRunSnapshot.items); this component only presents them.
  import * as S from '../strings/index.js';
  import { untrack } from 'svelte';
  import StatusChip from './StatusChip.svelte';
  import { estimateLeftMs, leftText, countLine, stepText, stateText } from '../assetrunrows.js';

  // items: the Go rows. fraction: the overall 0..1. startedAt: ms when the
  // read's own work began (the estimate counts from it; 0 = no read going or
  // still waiting). waiting: the wait in progress ("imports" while running
  // imports finish); the time left then says so instead of a number.
  // running: a read is going (the overall bar and the time left show). After
  // a read the overall line gives the result, and no bar is drawn.
  let { items = [], fraction = 0, startedAt = 0, waiting = '', running = false } = $props();
  const failedCount = $derived(items.filter((it) => it.state === 'failed').length);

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
    !running
      ? ''
      : waiting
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
      verify: t.runNameVerify,
      unpack: t.runNameUnpack,
      hash: t.runNameHash,
      write: t.runNameWrite,
    }[it.kind] || it.id;
  };
  // A running row names its step in place of the state word; every other
  // state keeps its word (Waiting, Done, Failed, Not started).
  const doing = (it) => (it.state === 'running' && stepText(it, t)) || stateText(it.state, t);
  // Only a running row shows progress: a finished row has no pill.
  const showProgress = (it) => it.state === 'running';

  // Follow: while the work goes the first running row is kept in view, and the list never scrolls when
  // that row is still the same. The user's own scrolling (wheel, touch, keys, the pointer on the
  // scroller) ends the following until the next run.
  let root = $state(null);
  const firstRunningId = $derived(items.find((it) => it.state === 'running')?.id || '');
  let followedId = '';
  let userScrolled = false;
  // The nearest ancestor that scrolls (the CS2 data popup's tab panel).
  function scroller() {
    let el = root?.parentElement ?? null;
    while (el && el !== document.body) {
      const o = getComputedStyle(el).overflowY;
      if (o === 'auto' || o === 'scroll') return el;
      el = el.parentElement;
    }
    return null;
  }
  $effect(() => {
    const sc = scroller();
    if (!sc) return;
    const stop = () => (userScrolled = true);
    const opts = { passive: true };
    sc.addEventListener('wheel', stop, opts);
    sc.addEventListener('touchmove', stop, opts);
    sc.addEventListener('keydown', stop);
    sc.addEventListener('pointerdown', stop);
    return () => {
      sc.removeEventListener('wheel', stop);
      sc.removeEventListener('touchmove', stop);
      sc.removeEventListener('keydown', stop);
      sc.removeEventListener('pointerdown', stop);
    };
  });
  $effect(() => {
    const id = firstRunningId;
    untrack(() => {
      if (!id) {
        followedId = '';
        userScrolled = false;
        return;
      }
      if (id === followedId || userScrolled) return;
      followedId = id;
      // nearest: a row that is already in view does not move the list.
      const row = [...(root?.querySelectorAll('[data-row]') ?? [])].find((el) => el.dataset.row === id);
      row?.scrollIntoView?.({ block: 'nearest' });
    });
  });
</script>

<div class="arl" bind:this={root}>
  <div class="arl-overall">
    <p class="arl-top">
      <span>{countLine(items, t)}{#if !running && failedCount > 0}, {S.fill(t.runFailedCount, { n: failedCount })}{/if}</span>
      <span class="muted">{left}</span>
    </p>
    {#if running}
      <StatusChip block={false} progress={fraction} />
    {/if}
  </div>
  <ul class="arl-rows" role="list" aria-label={t.runListLabel}>
    {#each items as it (it.id)}
      <li class="arl-row arl-{it.state}" data-row={it.id}>
        <div class="arl-line">
          <span class="arl-name" title={rowName(it)}>{rowName(it)}</span>
          <span class="arl-state" title={doing(it)}>{doing(it)}</span>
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
  /* One set of tracks for every row, so the columns line up and a count that
     changes moves nothing (tabular figures). */
  .arl {
    min-width: 0;
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .arl-overall {
    flex: none;
  }
  .arl-top {
    display: flex;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 4px 12px;
    margin: 8px 0 6px;
    font-variant-numeric: tabular-nums;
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
  /* The list takes the rest of the dialog and is the only scroll area. */
  .arl-rows {
    list-style: none;
    margin: 6px 0 0;
    padding: 0 6px 0 0;
    flex: 1 1 0;
    min-height: 0;
    overflow-x: hidden;
    overflow-y: auto;
  }
  .arl-row {
    padding: 6px 0;
    border-bottom: 1px solid var(--border, rgba(127, 127, 127, 0.25));
  }
  .arl-line {
    display: grid;
    grid-template-columns: 9rem minmax(0, 1fr) 7.5rem;
    gap: 0 12px;
    align-items: center;
    font-variant-numeric: tabular-nums;
  }
  .arl-name,
  .arl-state {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .arl-bar {
    display: flex;
    justify-content: flex-end;
    min-width: 0;
  }
  /* A running row at 0 shows no percent and no bar (StatusChip), so its chip would be only the border
     and padding: a squashed pill. The chip keeps the height of a chip with a percent, which is the line
     box of its text (line-height 1.6 of the chip's own font) plus the 1px border and 1px padding each side. */
  .arl-bar :global(.chip) {
    display: flex;
    width: 100%;
    min-height: calc(1.6em + 4px);
    justify-content: flex-end;
    box-sizing: border-box;
  }
  .arl-bar :global(.chip-bar) {
    flex: 1 1 auto;
    width: auto;
    min-width: 2rem;
  }
  .arl-bar :global(.chip-pct) {
    min-width: 3.2ch;
    text-align: right;
  }
  /* A narrower progress column leaves the step text its room (500 px wide). */
  @media (max-width: 560px) {
    .arl-line {
      grid-template-columns: 7rem minmax(0, 1fr) 5rem;
    }
  }
  .arl-extra {
    margin: 4px 0 0;
    font-size: 0.85em;
    overflow-wrap: anywhere;
  }
</style>
