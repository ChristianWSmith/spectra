<script>
  // The required first-run CS2 data screen (IMPLEMENTATION.md Part 5, 5.2).
  // It gates the library: it opens whenever any of the kinds is
  // missing, cannot be dismissed (no "Not now", no Escape, no backdrop
  // close), and stays open until reading finishes with everything present.
  // Two variants: "Counter-Strike 2 not found" (the only action is "Choose
  // folder…") and "Found Counter-Strike 2" (the one action reads the data).
  // A probe error (the probe itself rejects, not "not found") also offers
  // "Retry", which re-runs the same probe.
  // Kinds: CS2 data (all of the below), Map data (radar images AND the
  // map shapes for sight-line checks), Icons, Sounds. A missing kind after
  // a CS2 update or a deleted data directory returns the same screen.
  // While this screen is open, App hides the floating work indicator: the
  // read is foreground work, shown here (`active` is bound by App).
  import {
    getMapPackStatus,
    setCS2Dir,
    chooseCS2Dir,
    errText,
    onAssetProgress,
  } from '../services.js';
  import { extractAllAssets, assetFamilyForStep, FINISHING_LABEL, PROMOTE_FAMILY } from '../assets.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)
  import Dialog from './Dialog.svelte';
  import StatusChip from './StatusChip.svelte';
  import MapChoices from './MapChoices.svelte';
  import ErrorBanner from './ErrorBanner.svelte';

  // active: the screen is up. Bound by App so the work pill stays hidden.
  let { active = $bindable(false) } = $props();

  let notFound = $state(false); // CS2 missing → the not-found variant
  let probeFailed = $state(false); // the probe itself rejected → Retry is offered
  let status = $state(null); // MapPackStatus once loaded
  let kinds = $state({ maps: false, icons: false, sounds: false, weapons: false });
  let busy = $state(false);
  let error = $state('');
  // Findings that do not fail the run (an optional map that did not read); each
  // names its map.
  let notes = $state([]);
  let pickedDir = $state(''); // manual folder override
  let step = $state(''); // assets.js step label of the kind being read
  let progress = $state(null); // last spectra:asset-progress payload
  // The map list: how many maps the read selects, and why none (Read is disabled then).
  let mapCount = $state(0);
  let mapNone = $state('');

  const allReady = $derived(kinds.maps && kinds.icons && kinds.sounds && kinds.weapons);
  // The kind a step label belongs to (assets.js labels → family → kind).
  const KIND_OF_FAMILY = { 'map-packs': 'maps', icons: 'icons', sounds: 'sounds', weapons: 'weapons' };
  // A step whose closing payload (done reached total) has arrived is done
  // reading: it shows its probed state, never "Reading…", until the next step
  // or the post-promote probe says otherwise.
  const stepClosed = $derived(
    !!progress &&
      progress.family === assetFamilyForStep(step) &&
      progress.total > 0 &&
      progress.done >= progress.total,
  );
  const readingKind = $derived(stepClosed ? '' : KIND_OF_FAMILY[assetFamilyForStep(step)] || '');

  function kindText(key) {
    if (busy && readingKind === key) return S.common.kindStateReading;
    return kinds[key] ? S.common.kindStateReady : S.common.kindStateMissing;
  }
  const cs2Text = $derived(
    busy && readingKind ? S.common.kindStateReading : allReady ? S.common.kindStateReady : S.common.kindStateMissing,
  );

  // Progress line: the running kind's own numbers only (same gate as
  // Settings: a stale or concurrent family's payload never drives it). The
  // count shows from the step's zero call (0 of total) on; the finishing
  // label names no family and carries no count.
  const stepDetail = $derived.by(() => {
    if (!step) return '';
    if (step === FINISHING_LABEL) return S.common.cs2Finishing;
    const p = progress && progress.family === assetFamilyForStep(step) ? progress : null;
    const base = S.fill(S.common.cs2StepDetail, { step });
    return p && p.total > 0 ? `${base} ${S.fill(S.common.cs2StepCount, { done: p.done, total: p.total })}` : base;
  });
  const stepPct = $derived.by(() => {
    if (step === FINISHING_LABEL) return 0;
    const p = progress && progress.family === assetFamilyForStep(step) ? progress : null;
    return p && p.total > 0 ? Math.min(1, p.done / p.total) : 0;
  });

  $effect(() => {
    const off = onAssetProgress((p) => {
      if (p && p.family === assetFamilyForStep(step)) progress = p;
      // The promote closing payload is emitted only after the staged run is
      // live, so a probe here reads the new data, whichever surface started
      // the run (this prompt, Settings, Replay's background extract).
      if (p && p.family === PROMOTE_FAMILY && p.total > 0 && p.done >= p.total) refresh();
    });
    return off;
  });

  // refresh probes the four kinds. The screen opens (or stays open) until
  // allReady; Map data needs the map packs AND the map shapes (status.shapes).
  async function refresh() {
    let st = null;
    try {
      st = await getMapPackStatus();
    } catch (e) {
      // A REAL probe rejection: the screen stays up with the not-found
      // variant (its only action is "Choose folder…", which re-establishes
      // the status through setCS2Dir).
      status = null;
      notFound = true;
      probeFailed = true;
      kinds = { maps: false, icons: false, sounds: false, weapons: false };
      error = `Couldn’t check the CS2 data: ${errText(e)}`;
      active = true;
      return;
    }
    // Every kind is read from the Go status (MapPackStatus): the same
    // completeness answer the import gate uses, never a file listing here.
    kinds = {
      maps: !!st && st.packs === true && st.shapes === true,
      icons: !!st && st.icons === true,
      sounds: !!st && st.sounds === true,
      weapons: !!st && st.weapons === true,
    };
    // skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag
    // (MapPackStatus): it hides the prompt for this launch only. The kinds
    // above still report the true state, and nothing is extracted or stored.
    if (!!st && (st.complete === true || st.skipFirstRunPrompt === true)) {
      active = false;
      return;
    }
    status = st;
    pickedDir = (st && st.path) || '';
    notFound = !st || !st.found;
    probeFailed = false;
    active = true;
  }

  // Called once at launch by App. Never throws, never blocks startup.
  export async function maybePrompt() {
    error = '';
    await refresh();
  }

  async function accept() {
    busy = true;
    error = '';
    notes = [];
    progress = null;
    try {
      const out = await extractAllAssets({
        dir: pickedDir || (status && status.path) || '',
        onStep: (label) => {
          step = label;
          progress = null;
        },
      });
      // The run is over: clear the step before the probe so the kinds are
      // read as settled, not as "Reading…".
      step = '';
      progress = null;
      await refresh();
      // Still missing after the run: the screen stays up and says why.
      if (active) error = out.error;
      if (active) notes = out.notes || [];
    } catch (e) {
      error = errText(e);
    } finally {
      step = '';
      progress = null;
      busy = false;
    }
  }

  // Retry re-runs the same probe (refresh) after a probe error. It never
  // dismisses the screen: the gate is still refresh's allReady check.
  async function retry() {
    error = '';
    await refresh();
  }

  async function pickFolder() {
    try {
      const dir = await chooseCS2Dir();
      if (dir) {
        pickedDir = dir;
        // Persist so future detection/status calls use it.
        await setCS2Dir(dir);
        error = '';
        // A validated folder ends the not-found variant: the probe below
        // flips the screen into the "Found Counter-Strike 2" flow.
        await refresh();
      }
    } catch (e) {
      error = errText(e);
    }
  }
</script>

<Dialog
  open={active}
  backClass="top"
  panelClass="pk-prompt"
  label={S.common.cs2SetupHeading}
  dismissable={false}
  onClose={() => {}}
>
  <div class="pk-body">
    {#if notFound}
      <h2 class="pk-title">{S.common.mapPackNotFoundTitle}</h2>
      <p class="muted">
        {S.common.mapPackNotFoundIntro}
      </p>
      <p class="muted pk-fine">
        {S.common.mapPackNotFoundFine}
      </p>
    {:else}
      <h2 class="pk-title">{S.common.mapPackFoundTitle}</h2>
      <p class="muted">
        {S.common.mapPackFoundIntro}
      </p>
      <p class="muted pk-path mono">{pickedDir || status?.path || S.common.mapPackInstallFallback}</p>
      <p class="muted pk-fine">
        {S.common.mapPackFoundFine}
      </p>
    {/if}
    {#if !notFound}
      <MapChoices
        cs2Dir={pickedDir || status?.path || ''}
        disabled={busy}
        bind:count={mapCount}
        bind:noneReason={mapNone}
      />
      {#if mapNone}<p class="muted pk-fine" role="status">{mapNone}</p>{/if}
    {/if}
    <ul class="pk-kinds">
      <li><span>{S.common.cs2DataName}</span><span class="pk-state">{cs2Text}</span></li>
      <li><span>{S.common.mapDataName}</span><span class="pk-state">{kindText('maps')}</span></li>
      <li><span>{S.common.iconsName}</span><span class="pk-state">{kindText('icons')}</span></li>
      <li><span>{S.common.soundsName}</span><span class="pk-state">{kindText('sounds')}</span></li>
      <li><span>{S.common.weaponsName}</span><span class="pk-state">{kindText('weapons')}</span></li>
    </ul>
    {#if busy && step}
      <p class="muted" role="status">
        <StatusChip block progress={stepPct} detail={stepDetail} />
      </p>
    {/if}
    {#each notes as note}<p class="muted pk-fine" role="status">{S.fill(S.settings.mapNoteLine, { note })}</p>{/each}
    {#if error}
      <ErrorBanner>{error}</ErrorBanner>
    {/if}
  </div>
  <div class="toolbar pk-actions">
    <button class="btn" disabled={busy} onclick={pickFolder}>
      {S.common.mapPackChooseFolder}
    </button>
    {#if probeFailed}
      <button class="btn" disabled={busy} onclick={retry}>
        {S.common.mapPackRetry}
      </button>
    {/if}
    <span class="spacer"></span>
    {#if !notFound}
      <button class="btn primary" disabled={busy || mapCount === 0} title={mapNone || undefined} onclick={accept}>
        {busy ? S.common.mapPackExtracting : S.common.mapPackExtractAll}
      </button>
    {/if}
  </div>
</Dialog>

<style>
  /* The panel element belongs to Dialog.svelte, so the prompt's own size
     has to reach it through a global selector (pk- = MapPackPrompt). */
  :global(.dlg-panel.pk-prompt) {
    width: min(520px, 94vw);
    padding: 20px 22px;
  }
  .pk-title {
    margin: 0 0 8px;
    font-size: 1.1em;
  }
  .pk-body p {
    margin: 8px 0;
    line-height: 1.45;
  }
  .pk-path {
    font-size: 0.9em;
    word-break: break-all;
    color: var(--text);
    opacity: 0.85;
  }
  .pk-fine {
    font-size: 0.85em;
    opacity: 0.75;
  }
  .pk-kinds {
    list-style: none;
    margin: 12px 0;
    padding: 0;
  }
  .pk-kinds li {
    display: flex;
    justify-content: space-between;
    padding: 4px 0;
    border-bottom: 1px solid var(--border, rgba(127, 127, 127, 0.25));
  }
  .pk-state {
    opacity: 0.8;
  }
  .pk-actions {
    margin-top: 14px;
  }
  .pk-actions .spacer {
    flex: 1;
  }
</style>
