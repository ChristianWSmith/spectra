<script>
  // The CS2 data dialog (IMPLEMENTATION.md Part 5, 5.2). ONE instance, mounted
  // in App, opened two ways:
  //  - by itself at launch when the data is missing or a pack is stale. It
  //    cannot be closed while the data is not ready (no close, no Escape, no backdrop).
  //  - from Settings' CS2 card (openCS2Setup, cs2setup.svelte.js). Then it can
  //    be closed, but only while no read runs: a running read locks it.
  // A read or import that ends with the data ready shows the finished view (Done or Back). Nothing
  // closes the screen on its own; only Done, Close, Escape or the backdrop do.
  // A read runs in this dialog, and the list of its work (AssetRunList) is
  // the Go run state: rows per map and per install step, one overall value.
  // The lock follows that state too, so a window reloaded during a read
  // opens the dialog locked with the list. It unlocks when the read ends,
  // success, partial or failure.
  // The high-res renders: the extracted maps listed with their render state
  // (MapRenderList). A render queue (renderqueue.js, via assets.js) draws the
  // maps of a batch as the budget allows; the dialog is locked while it goes, and the Render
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
    chooseCS2DataFile,
    importCS2Data,
  } from '../services.js';
  import { runOpensCS2Screen } from '../assetrunorder.js';
  import { extractAllAssets, createMapRenderQueue, PROMOTE_FAMILY } from '../assets.js';
  import { cs2Setup } from '../cs2setup.svelte.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)
  import { plural } from '../fmt.js';
  import { tick, untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import MapChoices from './MapChoices.svelte';
  import TileDetailChoice from './TileDetailChoice.svelte';
  import MapRenderList from './MapRenderList.svelte';
  import ErrorBanner from './ErrorBanner.svelte';
  import AssetRunList from './AssetRunList.svelte';
  import CrashNotice from './CrashNotice.svelte';
  import SubTabs from './SubTabs.svelte';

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
  // fromSettings: opened from Settings. Then it can be closed when no read runs, and
  // a finished read does not close it: its result stays until the user closes it.
  let fromSettings = $state(false);
  let busy = $state(false); // this dialog's own read is going
  // This dialog's own import (Import data) is going: it locks the dialog like a read does.
  let importing = $state(false);
  // The result line of the last import that left the screen up (its archive applied, a kind still missing).
  let importDone = $state('');
  // The finished view: a read or import ended with the data ready. The screen stays up with the finished
  // list and two actions, Done (closes) and Back (the normal view). Only Done or Back leave it.
  let finishedView = $state(false);
  let doneBtn = $state(null);
  // A run was seen while the screen was open (watched by the run effect below): only its end can show the finished view.
  let watchedRun = false;
  let confirm; // the low-memory question (ConfirmDialog), asked before a render queue starts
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

  // The render queue (the maps of one batch draw together, as the budget allows): its state, shown by the list.
  const renders = createMapRenderQueue({ afterMap: () => void loadMaps() });
  let rq = $state({ busy: false, running: [], waiting: [], failed: {}, run: null });
  // The extracted maps (ExtractedMaps): loaded on every probe, after each render and after a read.
  let maps = $state([]);

  const goActive = $derived(!!goRun?.active);
  const listRows = $derived(run ? run.items || [] : goRun?.items || []);
  // Renders run only from this dialog (its queue), so the queue is the render's state.
  const renderNow = $derived(rq.busy);
  // A read running, however started (this dialog or another surface).
  const readNow = $derived(busy || importing || (goActive && !renderNow));
  // Locked while a read or a render runs, however the dialog was opened.
  const locked = $derived(readNow || renderNow);
  // The read's own list. Once this dialog has rendered, the Go run's rows are the renders', and the
  // read's list comes back only with the next read (renderedHere is cleared when a read starts).
  let renderedHere = $state(false);
  const showReadList = $derived(!renderNow && !renderedHere && listRows.length > 0);
  // The map list shows when the dialog is not reading (a render shows it).
  const showMaps = $derived(maps.length > 0 && !readNow);
  // The two tabs (SubTabs): tab 1 is the CS2 data (the read, the folder, the import and their messages),
  // tab 2 the high-res radars. The second tab exists once a map has been read; before that the popup has
  // no tabs. The tab of the work that runs is forced: renders show tab 2, a read or import tab 1. The
  // other tab is disabled while that work runs, and the user's own choice holds otherwise.
  let tab = $state('cs2');
  const hasTabs = $derived(maps.length > 0);
  const activeTab = $derived(!hasTabs ? 'cs2' : renderNow ? 'renders' : readNow ? 'cs2' : tab);
  const tabItems = $derived([
    { id: 'cs2', label: S.common.cs2DataName, disabled: renderNow },
    { id: 'renders', label: S.common.renderHeading, disabled: readNow },
  ]);
  function selectTab(id) {
    if (id === 'cs2' ? renderNow : readNow) return;
    tab = id;
  }
  // The screen can be closed when no work runs and the CS2 data is ready (Settings always, since its
  // screen is optional; the first start only once every kind is present and current).
  const canClose = $derived(!locked && (fromSettings || (!notFound && allReady && !stalePack)));
  // Done is the first start's closing action once the data is ready (Read stays, but not primary).
  const doneShown = $derived(!fromSettings && !finishedView && canClose);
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
      // This screen's own read settles from its answer (accept), so only another surface's run refreshes here.
      if (p && p.family === PROMOTE_FAMILY && p.total > 0 && p.done >= p.total && !busy && !importing) refresh();
    });
    return off;
  });

  // The run state from Go: a read running (however started) locks the dialog
  // and opens it, so a window reloaded mid-read shows the list locked.
  $effect(() => {
    // The callback runs at subscribe time too, synchronously: its reads stay untracked, or the effect
    // would subscribe again on every change of the run state.
    const off = onAssetRun((snap) => untrack(() => applyRun(snap)));
    return off;
  });

  // applyRun takes one snapshot of the Go run state. Only a read or a render opens the screen (see
  // runOpensCS2Screen): an export or an import from the Settings card never opens or changes it.
  function applyRun(snap) {
    const wasActive = !!goRun?.active;
    goRun = snap;
    // The clock is the Go work start (workStarted): a wait for running
    // imports is not counted in the time left, and it is 0 until the wait ends.
    if (snap?.active) {
      startedAt = snap.workStarted || 0;
      // A read or render seen while the screen is open is the one a finished view may follow.
      if (active && runOpensCS2Screen(snap)) watchedRun = true;
      if (runOpensCS2Screen(snap)) active = true;
    } else {
      startedAt = 0;
      // A read started elsewhere (Replay's background icons) that ends with the data ready shows the
      // finished view here too; this screen's own runs are settled by accept and importArchive.
      const seen = watchedRun;
      watchedRun = false;
      if (wasActive && seen && active && !busy && !importing && !renderNow) void finishIfReady(snap);
    }
  }

  // finishIfReady shows the finished view when a run ended with no failed row and the data is ready.
  async function finishIfReady(snap) {
    if ((snap?.items || []).some((it) => it.state === 'failed')) return;
    const st = await probe();
    if (active && st && st.complete === true && st.stalePacks !== true) {
      finishedView = true;
      await tick();
      doneBtn?.focus();
    }
  }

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
      // The message is about the CS2 data, which is tab 1's work.
      if (!renderNow) tab = 'cs2';
      return null;
    }
    applyStatus(st);
    return st;
  }

  // applyStatus sets the screen's kinds, staleness and status from a Go status (MapPackStatus, from a
  // probe or from a call's own answer).
  function applyStatus(st) {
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
  }

  // refresh probes, then decides whether the screen opens: it opens when a kind is missing or a pack is
  // stale. It never closes an open screen (a status check, a promote payload and a refresh leave it up).
  async function refresh() {
    const st = await probe();
    if (st === null) {
      active = true;
      return;
    }
    // Nothing closes an open screen here: a status check, a promote payload or a refresh never does.
    // skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag
    // (MapPackStatus): it hides the prompt for this launch only.
    if (!fromSettings && (st.skipFirstRunPrompt === true || (st.complete === true && !stalePack))) {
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
    finishedView = false;
    error = '';
    notes = [];
    // The rows of an older run are cleared; a run that is going stays listed.
    if (!goRun?.active) goRun = null;
    await probe();
    returnFocusTo = returnTo || null;
    active = true;
  }
  let returnFocusTo = null;

  // closeIt is the screen's close (Done, Close, Escape, the backdrop). Refused while a read runs or
  // while the data is not ready on the first start.
  function back() {
    finishedView = false;
  }
  function closeIt() {
    if (!canClose) return;
    active = false;
    fromSettings = false;
    finishedView = false;
    const el = returnFocusTo;
    returnFocusTo = null;
    if (el && typeof el.focus === 'function') el.focus();
  }

  async function accept() {
    const dir = pickedDir || (status && status.path) || '';
    // A read is light and asks nothing (the low-memory question is about renders only).
    if (busy || asking || renderNow) return;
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
      // The call's own answer carries the status from the same moment (no second probe): the finished
      // view follows the answer, and the install row was settled from the same answer.
      if (out.status) {
        applyStatus(out.status);
        void loadMaps();
      } else {
        await probe();
      }
      error = out.error || '';
      notes = out.notes || [];
      // Ready after a run without an error: the finished view (Done or Back). Still missing: the
      // normal view stays and the error or the missing kinds say why.
      if (!error) await showFinishedIfReady();
    } catch (e) {
      error = errText(e);
    } finally {
      run = null;
      busy = false;
    }
  }

  // showFinishedIfReady moves to the finished view once the data is ready; the focus goes to Done.
  async function showFinishedIfReady() {
    // A closed screen stays closed: the finished view is for the screen the user is looking at.
    if (!active || !(allReady && !stalePack)) return;
    finishedView = true;
    await tick();
    doneBtn?.focus();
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

  // importArchive reads a CS2 data zip (Settings' Export data, another machine) into the data
  // folder. It is the same run as a read: the dialog locks while it goes. A success shows the finished
  // view when the data is ready (the probe, then showFinishedIfReady); a failure shows its message,
  // frees every action and leaves the screen open.
  async function importArchive() {
    if (busy || importing || asking || renderNow) return;
    importing = true;
    error = '';
    notes = [];
    importDone = '';
    renderedHere = false; // the import's rows show, as a read's do
    try {
      const src = await chooseCS2DataFile();
      if (!src) return; // cancel: nothing read
      const r = await importCS2Data(src);
      if (r.error) {
        error = r.error;
      } else {
        const n = r.maps?.length || 0;
        importDone = S.fill(S.settings.cs2ImportDone, {
          count: n,
          word: plural(n, 'map', 'maps'),
          file: src.split(/[\\/]/).pop(),
        });
      }
    } catch (e) {
      error = errText(e);
    } finally {
      importing = false;
    }
    // The probe after the run, as after a read: the finished view when every kind is present and current.
    await probe();
    if (!error) await showFinishedIfReady();
  }

  // Retry re-runs the same probe (refresh) after a probe error. It never
  // dismisses the screen: the gate is still refresh's allReady check.
  async function retry() {
    error = '';
    await refresh();
    // Ready after the retry: the finished view, so that Done is the way out (refresh never closes).
    if (!probeFailed && !notFound && allReady && !stalePack && active) await showFinishedIfReady();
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
      {#if !fromSettings}<p class="muted pk-fine">{S.common.mapPackImportHint}</p>{/if}
    {:else if !locked}
      <p class="muted">
        {fromSettings && allReady && !stalePack ? S.common.cs2SetupFromSettingsIntro : S.common.mapPackFoundIntro}
      </p>
      <p class="muted pk-path mono">{pickedDir || status?.path || S.common.mapPackInstallFallback}</p>
      <p class="muted pk-fine">
        {S.common.mapPackFoundFine}
      </p>
      {#if !fromSettings}<p class="muted pk-fine">{S.common.mapPackImportHint}</p>{/if}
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
    {#if locked && !renderNow}
      <p class="muted pk-fine" role="status">
        {fromSettings ? S.common.cs2SetupLockedFromSettings : S.common.cs2SetupLocked}
      </p>
    {/if}
    {#if importDone && !locked}<p class="muted pk-fine" role="status">{importDone}</p>{/if}
    {#if error}
      <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.common.dismissErrorLine}>{error}</ErrorBanner>
    {/if}
    {#if showReadList}
      <div class="pk-list">
        <AssetRunList items={listRows} fraction={listFraction} startedAt={startedAt} waiting={goRun?.waiting || ''} running={readNow} />
      </div>
    {/if}
  {/snippet}
  {#snippet rendersPanel()}
    <p class="muted pk-fine">{S.common.renderHint}</p>
    {#if maps.length > 0}
      <TileDetailChoice disabled={locked} />
    {/if}
    {#if showMaps}
      <MapRenderList
        {maps}
        queue={rq}
        locked={readNow}
        onRender={(name) => renderMaps([name])}
        onCancel={(name) => renders.remove(name)}
      />
    {/if}
  {/snippet}
  <div class="pk-head">
    <CrashNotice />
    {#if finishedView}
      <h2 class="pk-title">{S.common.cs2DoneTitle}</h2>
    {:else if renderNow}
      <h2 class="pk-title">{S.common.renderingTitle}</h2>
    {:else if importing}
      <h2 class="pk-title">{S.common.cs2ImportingTitle}</h2>
    {:else if locked}
      <h2 class="pk-title">{S.common.cs2ReadingTitle}</h2>
    {:else if notFound}
      <h2 class="pk-title">{S.common.mapPackNotFoundTitle}</h2>
    {:else}
      <h2 class="pk-title">{S.common.mapPackFoundTitle}</h2>
    {/if}
    {#if hasTabs && !finishedView}
      <SubTabs items={tabItems} selected={activeTab} label={S.common.cs2SetupTabsLabel} onselect={selectTab} />
    {/if}
  </div>
  <!-- The one scroll area: the tab panel, named by its tab (on the first start, with no tabs, the same panel). -->
  <div
    class="pk-body"
    role="tabpanel"
    tabindex="0"
    aria-label={activeTab === 'renders' ? S.common.renderHeading : S.common.cs2DataName}
  >
    {#if finishedView}
      <p class="muted" role="status">{S.common.cs2DoneLine}</p>
      {#if showReadList}
        <div class="pk-list">
          <AssetRunList items={listRows} fraction={listFraction} startedAt={startedAt} waiting={goRun?.waiting || ''} running={readNow} />
        </div>
      {/if}
    {:else if activeTab === 'renders'}
      {@render rendersPanel()}
    {:else if afterFailures}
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
    {#if finishedView}
      <span class="spacer"></span>
      <button class="btn" onclick={back}>{S.common.cs2BackButton}</button>
      <button class="btn primary" bind:this={doneBtn} onclick={closeIt}>{S.common.cs2DoneButton}</button>
    {:else}
    <!-- Down here, not above the list: a line that appears there moves every Render button under the pointer. -->
    {#if renderNow}
      <span class="muted pk-fine" role="status">{S.common.renderLocked}</span>
    {/if}
    {#if activeTab === 'cs2' && !locked}
      <button class="btn" onclick={pickFolder}>
        {S.common.mapPackChooseFolder}
      </button>
    {/if}
    {#if activeTab === 'cs2' && probeFailed && !locked}
      <button class="btn" onclick={retry}>
        {S.common.mapPackRetry}
      </button>
    {/if}
    <span class="spacer"></span>
    {#if activeTab === 'cs2' && !fromSettings && !locked}
      <button class="btn" onclick={importArchive}>
        {S.common.mapPackImport}
      </button>
    {/if}
    {#if activeTab === 'cs2' && !notFound && !locked}
      <button class={["btn", { primary: !doneShown }]} onclick={accept}>
        {S.common.mapPackExtractAll}
      </button>
    {/if}
    {#if doneShown}
      <button class="btn primary" bind:this={doneBtn} onclick={closeIt}>{S.common.cs2DoneButton}</button>
    {/if}
    {#if fromSettings}
      <button class="btn" disabled={!canClose} onclick={closeIt}>{S.common.cs2SetupClose}</button>
    {/if}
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
  .pk-head {
    flex: none;
  }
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
  /* The read's rows sit in the body's one scroll area: no list scrolls inside it. */
  .pk-list :global(.arl-rows) {
    flex: none;
    overflow: visible;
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
