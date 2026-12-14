<script>
  // The required first-run CS2 data screen (IMPLEMENTATION.md Part 5, 5.2).
  // It gates the library: it opens whenever any of the kinds is
  // missing OR any extracted map pack is stale (read by an older
  // version of Spectra — MapPackStatus.stalePacks), cannot be dismissed
  // (no "Not now", no Escape, no backdrop close), and stays open until
  // reading finishes with everything present AND current.
  // Two variants: "Counter-Strike 2 not found" (the only action is "Choose
  // folder…") and "Found Counter-Strike 2" (the one action reads the data).
  // A probe error (the probe itself rejects, not "not found") also offers
  // "Retry", which re-runs the same probe.
  // One status, "CS2 data": Ready only when every part is present (map data,
  // icons, sounds and weapon data) and no pack is stale, since import needs
  // all of it. A missing part after a CS2 update or a deleted data directory
  // returns the same screen, and so does a pack read by an older Spectra.
  // While this screen is open, App hides the floating work indicator: the
  // read is foreground work, shown here (`active` is bound by App).
  import {
    getMapPackStatus,
    setCS2Dir,
    chooseCS2Dir,
    errText,
    onAssetProgress,
  } from '../services.js';
  import { extractAllAssets, PROMOTE_FAMILY } from '../assets.js';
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
  // At least one extracted map pack was read by an older version of Spectra
  // (MapPackStatus.stalePacks): the kinds are all present, but the data is
  // out of date, which keeps the screen up on its own.
  let stalePack = $state(false);
  let busy = $state(false);
  let error = $state('');
  // Findings that do not fail the run (an optional map that did not read); each
  // names its map.
  let notes = $state([]);
  let pickedDir = $state(''); // manual folder override
  // The overall read of the running extraction (assets.js onProgress snapshot,
  // the same one Settings renders), null between runs.
  let run = $state(null);
  // The map list: how many maps the read selects, and why none (Read is disabled then).
  let mapCount = $state(0);
  let mapNone = $state('');

  const allReady = $derived(kinds.maps && kinds.icons && kinds.sounds && kinds.weapons);
  // The one status word: reading while a run goes, Missing while a kind is
  // absent, Outdated while a pack needs a re-read even though every kind is
  // present (the state that holds this screen open on its own), else Ready.
  const cs2Text = $derived(
    busy
      ? S.common.cs2StateReading
      : !allReady
        ? S.common.cs2StateMissing
        : stalePack
          ? S.common.cs2StateStale
          : S.common.cs2StateReady,
  );

  // The one overall value and its details line (assets.js): the same
  // numbers Settings shows, never a per-kind bar.
  const stepPct = $derived(run ? run.value : 0);
  const stepDetail = $derived(run ? run.detail : '');

  $effect(() => {
    const off = onAssetProgress((p) => {
      // The promote closing payload is emitted only after the staged run is
      // live, so a probe here reads the new data, whichever surface started
      // the run (this prompt, Settings, Replay's background extract).
      if (p && p.family === PROMOTE_FAMILY && p.total > 0 && p.done >= p.total) refresh();
    });
    return off;
  });

  // refresh probes the four kinds and the pack staleness. The screen opens
  // (or stays open) until every kind is present AND no pack is stale; the
  // map data part needs the map packs AND the map shapes (status.shapes).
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
      stalePack = false;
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
    // Staleness rides the same status (MapPackStatus.stalePacks): a pack
    // read by an older version of Spectra is out of date even though every
    // kind is present, and the same "Read CS2 data" run clears it.
    stalePack = !!st && st.stalePacks === true;
    // skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag
    // (MapPackStatus): it hides the prompt for this launch only. The kinds
    // above still report the true state, and nothing is extracted or stored.
    // Otherwise the screen closes only when the data is complete AND current.
    if (!!st && (st.skipFirstRunPrompt === true || (st.complete === true && !stalePack))) {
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
    run = null;
    try {
      const out = await extractAllAssets({
        dir: pickedDir || (status && status.path) || '',
        onProgress: (snap) => (run = snap),
      });
      // The run is over: clear the read before the probe so the kinds are
      // read as settled, not as "Reading…".
      run = null;
      await refresh();
      // Still missing after the run: the screen stays up and says why.
      if (active) error = out.error;
      if (active) notes = out.notes || [];
    } catch (e) {
      error = errText(e);
    } finally {
      run = null;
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
    </ul>
    {#if busy && run}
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
