<script>
  // The CS2 data dialog (IMPLEMENTATION.md Part 5, 5.2). ONE instance, mounted
  // in App, opened two ways:
  //  - by itself at launch when the data is missing or a pack is stale. It
  //    cannot be dismissed while that holds (no close, no Escape, no backdrop).
  //  - from Settings' CS2 card (openCS2Setup, cs2setup.svelte.js). Then it can
  //    be closed, but only while no read runs: a running read locks it.
  // A read runs in this dialog, and the list of its work (AssetRunList) is
  // the Go run state: rows per map and per install step, one overall value.
  // The lock follows that state too, so a window reloaded during a read
  // opens the dialog locked with the list. It unlocks when the read ends,
  // success, partial or failure.
  // The high-res renders: the extracted maps listed with their render state
  // (MapRenderList). A render queue (renderqueue.js, via assets.js) runs one
  // map after another; the dialog is locked while it goes, and the Render
  // buttons of the other maps queue more.
  // Two variants: "Counter-Strike 2 not found" (the only action is "Choose
  // folder…") and "Found Counter-Strike 2" (the one action reads the data).
  // A probe error (the probe itself rejects, not "not found") also offers
  // "Retry", which re-runs the same probe.
  // One status, "CS2 data": Ready only when every part is present (map data,
  // icons, sounds and weapon data) and no pack is stale, since import needs
  // all of it.
  // While this screen is open, App hides the floating work indicator: the
  // read is foreground work, shown here (`active` is bound by App).
  import {
    getMapPackStatus,
    setCS2Dir,
    chooseCS2Dir,
    errText,
    onAssetProgress,
    onAssetRun,
    lowMemoryWarning,
    extractedMaps,
  } from '../services.js';
  import { extractAllAssets, createMapRenderQueue, PROMOTE_FAMILY } from '../assets.js';
  import { cs2Setup } from '../cs2setup.svelte.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)
  import Dialog from './Dialog.svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import MapChoices from './MapChoices.svelte';
  import TileDetailChoice from './TileDetailChoice.svelte';
  import MapRenderList from './MapRenderList.svelte';
  import ErrorBanner from './ErrorBanner.svelte';
  import AssetRunList from './AssetRunList.svelte';
  import CrashNotice from './CrashNotice.svelte';

  // active: the screen is up. Bound by App so the work pill stays hidden.
  let { active = $bindable(false) } = $props();

  let notFound = $state(false); // CS2 missing → the not-found variant
  let probeFailed = $state(false); // the probe itself rejected → Retry is offered
  let status = $state(null); // MapPackStatus once loaded
  let kinds = $state({ maps: false, icons: false, sounds: false, weapons: false });
  // At least one extracted map pack was read by an older version of Spectra
  // (MapPackStatus.stalePacks): the kinds are all present, but the data is
  // out of date, which keeps the screen up on its own.
  let stalePack = $state(false);
  // fromSettings: opened from Settings. Then it closes when no read runs, and
  // a finished read does not close it: its result stays until the user closes it.
  let fromSettings = $state(false);
  let busy = $state(false); // this dialog's own read is going
  let confirm; // the low-memory question (ConfirmDialog), asked before a read starts
  let asking = false; // the check or the question is open: a second click starts nothing
  let error = $state('');
  // Findings that do not fail the run (an optional map that did not read); each
  // names its map.
  let notes = $state([]);
  let pickedDir = $state(''); // manual folder override
  // The overall read of this dialog's run (assets.js onProgress snapshot:
  // value, detail, items), null between runs.
  let run = $state(null);
  // The Go run state (onAssetRun): the rows and the overall fraction, also
  // while another surface started the read. goRun.active locks the dialog.
  let goRun = $state(null);
  // When the read was first seen, for the time-left estimate.
  let startedAt = $state(0);

  // The render queue (one map after another): its state, shown by the list.
  const renders = createMapRenderQueue({ afterMap: () => void loadMaps() });
  let rq = $state({ busy: false, current: null, waiting: [], failed: {}, run: null });
  // The extracted maps (ExtractedMaps): loaded on every probe, after each render and after a read.
  let maps = $state([]);

  const goActive = $derived(!!goRun?.active);
  const listRows = $derived(run ? run.items || [] : goRun?.items || []);
  // Renders run only from this dialog (its queue), so the queue is the render's state.
  const renderNow = $derived(rq.busy);
  // A read running, however started (this dialog or another surface).
  const readNow = $derived(busy || (goActive && !renderNow));
  // Locked while a read or a render runs, however the dialog was opened.
  const locked = $derived(readNow || renderNow);
  // The read's own list. Once this dialog has rendered, the Go run's rows are the renders', and the
  // read's list comes back only with the next read (renderedHere is cleared when a read starts).
  let renderedHere = $state(false);
  const showReadList = $derived(!renderNow && !renderedHere && listRows.length > 0);
  // The map list shows when the dialog is not reading (a render shows it).
  const showMaps = $derived(maps.length > 0 && !readNow);
  // Only the Settings-opened dialog can be closed, and only when unlocked.
  const canClose = $derived(fromSettings && !locked);
  const allReady = $derived(kinds.maps && kinds.icons && kinds.sounds && kinds.weapons);
  // The one status word: reading while a run goes, Missing while a kind is
  // absent, Outdated while a pack needs a re-read even though every kind is
  // present (the state that holds this screen open on its own), else Ready.
  const cs2Text = $derived(
    locked
      ? S.common.cs2StateReading
      : !allReady
        ? S.common.cs2StateMissing
        : stalePack
          ? S.common.cs2StateStale
          : S.common.cs2StateReady,
  );
  // The list shows this dialog's run, or the Go state (a read started
  // elsewhere, or the last read's final rows after it ended).
  const listFraction = $derived(run ? run.value : goRun?.fraction || 0);
  // After a read with failures the result and the list come first; the intro,
  // the folder and the map choice follow below the list.
  const afterFailures = $derived(!locked && showReadList && listRows.some((it) => it.state === 'failed'));

  $effect(() => {
    const off = onAssetProgress((p) => {
      // The promote closing payload is emitted only after the staged run is
      // live, so a probe here reads the new data, whichever surface started
      // the run (this dialog, Replay's background extract).
      if (p && p.family === PROMOTE_FAMILY && p.total > 0 && p.done >= p.total) refresh();
    });
    return off;
  });

  // The run state from Go: a read running (however started) locks the dialog
  // and opens it, so a window reloaded mid-read shows the list locked.
  $effect(() => {
    const off = onAssetRun((snap) => {
      goRun = snap;
      // The clock is the Go work start (workStarted): a wait for running
      // imports is not counted in the time left, and it is 0 until the wait ends.
      if (snap?.active) {
        startedAt = snap.workStarted || 0;
        active = true;
      } else {
        startedAt = 0;
      }
    });
    return off;
  });

  // The render queue's state: the list and the lock follow it.
  $effect(() => renders.subscribe((st) => (rq = st)));

  // Opened from Settings: the request counter moves on every openCS2Setup.
  // The first value (0) is the launch state and opens nothing.
  let lastRequest = 0;
  $effect(() => {
    const req = cs2Setup.request;
    if (req === lastRequest) return;
    lastRequest = req;
    openFromSettings(cs2Setup.returnTo);
  });

  // loadMaps reads the extracted maps and their render state.
  async function loadMaps() {
    maps = (await extractedMaps().catch(() => [])) || [];
  }

  // probe reads the four kinds and the pack staleness from the Go status and
  // updates the screen's state. It returns the status (null when the probe
  // rejected, after setting the not-found variant with Retry).
  async function probe() {
    void loadMaps();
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
      stalePack = false;
      error = `Couldn’t check the CS2 data: ${errText(e)}`;
      return null;
    }
    // Every kind is read from the Go status (MapPackStatus): the same
    // completeness answer the import gate uses, never a file listing here.
    kinds = {
      maps: !!st && st.packs === true && st.shapes === true,
      icons: !!st && st.icons === true,
      sounds: !!st && st.sounds === true,
      weapons: !!st && st.weapons === true,
    };
    // Staleness rides the same status (MapPackStatus.stalePacks): a pack
    // read by an older version of Spectra is out of date even though every
    // kind is present, and the same "Read CS2 data" run clears it.
    stalePack = !!st && st.stalePacks === true;
    status = st;
    pickedDir = (st && st.path) || pickedDir;
    notFound = !st || !st.found;
    probeFailed = false;
    return st;
  }

  // refresh probes, then decides whether the screen stays up: it opens (or
  // stays open) until every kind is present AND no pack is stale. Opened from
  // Settings it never closes itself.
  async function refresh() {
    const st = await probe();
    if (st === null) {
      active = true;
      return;
    }
    // skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag
    // (MapPackStatus): it hides the prompt for this launch only. The kinds
    // above still report the true state, and nothing is extracted or stored.
    if (!fromSettings && (st.skipFirstRunPrompt === true || (st.complete === true && !stalePack))) {
      active = false;
      return;
    }
    active = true;
  }

  // Called once at launch by App. Never throws, never blocks startup.
  export async function maybePrompt() {
    error = '';
    await refresh();
  }

  // openFromSettings shows the dialog for a user who asked for it. The
  // element that held focus (the Settings button) gets it back on close.
  async function openFromSettings(returnTo) {
    fromSettings = true;
    error = '';
    notes = [];
    // The rows of an older run are cleared; a run that is going stays listed.
    if (!goRun?.active) goRun = null;
    await probe();
    returnFocusTo = returnTo || null;
    active = true;
  }
  let returnFocusTo = null;

  // closeIt is the Settings-opened dialog's close (close button, Escape, the
  // backdrop). Refused while a read runs.
  function closeIt() {
    if (!canClose) return;
    active = false;
    fromSettings = false;
    const el = returnFocusTo;
    returnFocusTo = null;
    if (el && typeof el.focus === 'function') el.focus();
  }

  async function accept() {
    const dir = pickedDir || (status && status.path) || '';
    // The backend decides whether to ask (maps among the work and free memory
    // at or below headroom + reserve). Asked before anything is locked or started:
    // Cancel returns here and nothing runs.
    if (busy || asking || renderNow) return;
    asking = true;
    try {
      const short = await lowMemoryWarning(dir).catch(() => false);
      if (short) {
        const go = await confirm?.ask({
          title: S.common.mapPackLowMemoryTitle,
          message: S.common.mapPackLowMemoryMessage,
          confirmLabel: S.common.mapPackLowMemoryContinue,
          cancelLabel: S.common.mapPackLowMemoryCancel,
          danger: false,
        });
        if (!go) return;
      }
    } finally {
      asking = false;
    }
    busy = true;
    renderedHere = false;
    error = '';
    notes = [];
    run = null;
    try {
      const out = await extractAllAssets({
        dir,
        onProgress: (snap) => (run = snap),
      });
      // The run is over: clear the read before the probe so the kinds are
      // read as settled, not as "Reading…".
      run = null;
      if (fromSettings) {
        // Settings-opened: the result stays on screen until the user closes it.
        await probe();
      } else {
        await refresh();
      }
      // Still missing after the run: the screen stays up and says why.
      if (active || fromSettings) error = out.error;
      if (active || fromSettings) notes = out.notes || [];
    } catch (e) {
      error = errText(e);
    } finally {
      run = null;
      busy = false;
    }
  }

  // renderMaps starts the high-res renders of the named maps. The queue runs them one
  // after the other; a map queued while the queue runs joins it without a new question.
  // The low-memory question is asked once, before the queue starts (Cancel starts nothing).
  async function renderMaps(names) {
    if (readNow || asking || !names.length) return;
    const dir = pickedDir || (status && status.path) || '';
    if (!renders.busy) {
      asking = true;
      try {
        const short = await lowMemoryWarning(dir).catch(() => false);
        if (short) {
          const go = await confirm?.ask({
            title: S.common.mapPackLowMemoryTitle,
            message: S.common.mapPackLowMemoryMessage,
            confirmLabel: S.common.mapPackLowMemoryContinue,
            cancelLabel: S.common.mapPackLowMemoryCancel,
            danger: false,
          });
          if (!go) return;
        }
      } finally {
        asking = false;
      }
    }
    error = '';
    renderedHere = true;
    void renders.queue(names, dir);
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
  panelClass={listRows.length > 0 || maps.length > 0 ? 'pk-prompt pk-with-list' : 'pk-prompt'}
  label={S.common.cs2SetupHeading}
  dismissable={canClose}
  onClose={closeIt}
>
  {#snippet intro()}
    {#if notFound}
      <p class="muted">
        {S.common.mapPackNotFoundIntro}
      </p>
      <p class="muted pk-fine">
        {S.common.mapPackNotFoundFine}
      </p>
    {:else if !locked}
      <p class="muted">
        {fromSettings && allReady && !stalePack ? S.common.cs2SetupFromSettingsIntro : S.common.mapPackFoundIntro}
      </p>
      <p class="muted pk-path mono">{pickedDir || status?.path || S.common.mapPackInstallFallback}</p>
      <p class="muted pk-fine">
        {S.common.mapPackFoundFine}
      </p>
    {/if}
    {#if !locked && !notFound}
      <MapChoices cs2Dir={pickedDir || status?.path || ''} disabled={locked} />
    {/if}
    {#if !locked}
      <ul class="pk-kinds">
        <li><span>{S.common.cs2DataName}</span><span class="pk-state">{cs2Text}</span></li>
      </ul>
    {/if}
  {/snippet}
  {#snippet result()}
    {#each notes as note}<p class="muted pk-fine" role="status">{S.fill(S.settings.mapNoteLine, { note })}</p>{/each}
    {#if locked}
      <p class="muted pk-fine" role="status">
        {renderNow ? S.common.renderLocked : fromSettings ? S.common.cs2SetupLockedFromSettings : S.common.cs2SetupLocked}
      </p>
    {/if}
    {#if error}
      <ErrorBanner>{error}</ErrorBanner>
    {/if}
    {#if showReadList}
      <div class="pk-list">
        <AssetRunList items={listRows} fraction={listFraction} startedAt={startedAt} waiting={goRun?.waiting || ''} running={readNow} />
      </div>
    {/if}
    {#if showMaps}
      <section class="pk-renders" aria-labelledby="pk-renders-h">
        <h3 id="pk-renders-h" class="pk-sub">{S.common.renderHeading}</h3>
        <p class="muted pk-fine">{S.common.renderHint}</p>
        <TileDetailChoice disabled={locked} />
        <MapRenderList
          {maps}
          queue={rq}
          locked={readNow}
          onRender={(name) => renderMaps([name])}
          onCancel={(name) => renders.remove(name)}
        />
      </section>
    {/if}
  {/snippet}
  <div class="pk-body">
    <CrashNotice />
    {#if renderNow}
      <h2 class="pk-title">{S.common.renderingTitle}</h2>
    {:else if locked}
      <h2 class="pk-title">{S.common.cs2ReadingTitle}</h2>
    {:else if notFound}
      <h2 class="pk-title">{S.common.mapPackNotFoundTitle}</h2>
    {:else}
      <h2 class="pk-title">{S.common.mapPackFoundTitle}</h2>
    {/if}
    {#if afterFailures}
      {@render result()}
      <details class="pk-more">
        <summary class="muted">{S.common.cs2MoreDetails}</summary>
        {@render intro()}
      </details>
    {:else}
      {@render intro()}
      {@render result()}
    {/if}
  </div>
  <div class="toolbar pk-actions">
    {#if !locked}
      <button class="btn" onclick={pickFolder}>
        {S.common.mapPackChooseFolder}
      </button>
    {/if}
    {#if probeFailed && !locked}
      <button class="btn" onclick={retry}>
        {S.common.mapPackRetry}
      </button>
    {/if}
    <span class="spacer"></span>
    {#if fromSettings}
      <button class="btn" disabled={!canClose} onclick={closeIt}>{S.common.cs2SetupClose}</button>
    {/if}
    {#if !notFound && !locked}
      <button class="btn primary" onclick={accept}>
        {S.common.mapPackExtractAll}
      </button>
    {/if}
  </div>
</Dialog>
<ConfirmDialog bind:this={confirm} />

<style>
  /* The panel element belongs to Dialog.svelte, so the prompt's own size
     has to reach it through a global selector (pk- = MapPackPrompt). */
  /* The panel is a column of fixed height up to the window: the list takes
     the rest and is the only scroll area (the body never scrolls). */
  :global(.dlg-panel.pk-prompt) {
    width: min(640px, 94vw);
    padding: 20px 22px;
    max-height: calc(100vh - 32px);
    overflow: hidden;
  }
  /* With the list shown the panel is as tall as the window allows, so the
     list takes the room that is left (its own scroll, and nothing else). */
  :global(.dlg-panel.pk-prompt.pk-with-list) {
    height: calc(100vh - 220px);
    max-height: calc(100vh - 220px);
  }
  /* The body is the one scroll area: the intro, the list of maps and the notes scroll together,
     and the actions below stay in view. */
  .pk-body {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
  }
  .pk-body > :global(*) {
    flex: none;
  }
  .pk-more {
    flex: none;
    margin-top: 8px;
  }
  .pk-more summary {
    cursor: pointer;
    font-size: 0.9em;
  }
  .pk-list {
    flex: none;
  }
  .pk-renders {
    margin-top: 12px;
  }
  .pk-sub {
    margin: 0 0 4px;
    font-size: 1em;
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
    font-size: 0.85em; /* muted already dims it; an opacity on top took it under 4.5:1 */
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
