<script>
  import { createLoadState } from '../loadstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import AssetRunList from '../components/AssetRunList.svelte';
  import InfoPopover from '../components/InfoPopover.svelte';
  import * as S from '../strings/index.js';
  import { onMount, onDestroy, untrack } from 'svelte';
  import SourceEditor from '../components/SourceEditor.svelte';
  import {
    getVersion,
    getDataInfo,
    listPlugins,
    installPlugin,
    choosePluginFile,
    setPluginEnabled,
    removePlugin,
    getMapPackStatus,
    checkForUpdateNow,
    getPref,
    setPref,
    notifySpatialPrefChanged,
    deletePref,
    getDemoDirs,
    setDemoDirs,
    resetDemoDirs,
    chooseDemoDir,
    getDemoCopyOnImport,
    setDemoCopyOnImport,
    getParallelWork,
    setParallelWork,
    getMemoryHeadroom,
    setMemoryHeadroom,
    getFirstReserve,
    setFirstReserve,
    freeAllDemoCopies,
    listJobs,
    onAssetProgress,
    onAssetRun,
    highResRadar,
    setHighResRadar,
    errText,
    saveFile,
    cs2DataDefaultName,
    chooseCS2DataFile,
    exportCS2Data,
    importCS2Data,
    getAudioInput,
    setAudioInputDevice,
    startTestRecording,
    stopTestRecording,
    discardRecording,
    getRecordingStatus,
  } from '../services.js';
  import { openCS2Setup } from '../cs2setup.svelte.js';
  import { invalidateTiles } from '../components/radartiles.js';
  import { probeAudio } from '../replay/audio.js';
  import { createVoiceRecorder, formatElapsed, meterPercent, bytesOf, playClip, recordingErrorText } from '../annotations/voice.js';
  import {
    AUDIO_VOL_DEFAULT,
    FOOTSTEPS_VOL_DEFAULT,
    MUTE_DEFAULTS,
    MUTE_PREFS,
    SPATIAL_PREF,
    prefMute,
    prefSpatial,
    prefVolume,
  } from '../replay/sfx.js';
  import { fmtBytes, plural } from '../fmt.js';
  import { getTheme, applyTheme, reconcileTheme, PREF as THEME_PREF } from '../theme.js';
  import { getFontSize, applyFontSize, reconcileFontSize, FONT_SIZES } from '../fontsize.js';
  import { getColorblind, applyColorblind, reconcileColorblind } from '../colorblind.js';
  import { getHighVis, applyHighVis, reconcileHighVis } from '../highvis.js';
  import { getAppear, applyAppear, reconcileAppear, systemReducesMotion } from '../appear.js';
  import { applyPreset, clearCategory, resetText } from '../cssoverrides.js';
  import {
    getCachedOverrides,
    applyOverrideCSS,
    reconcileOverrides,
    createOverrideSaver,
  } from '../cssoverrides-apply.js';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import ErrorBanner from '../components/ErrorBanner.svelte';
  import AnnotationBundles from '../components/AnnotationBundles.svelte';
  import PluginBuildDialog from '../components/PluginBuildDialog.svelte';
  import HelpButton from '../components/HelpButton.svelte';

  // The header `?` (HelpButton.svelte) — App hands the view its
  // openDocs; Settings is the one view that had no props at all.
  let { openDocs = () => {} } = $props();

  let version = $state('…');
  let info = $state(null);
  let error = $state('');
  let updateBusy = $state(false);

  // The one confirmation modal (ConfirmDialog.svelte) shared by the
  // plugin-removal and free-copies prompts below — a bare window.confirm()
  // would take its title from the page ("JavaScript - wails://…").
  let confirmDlg = $state(null);

  // Settings → About → Check for Updates: the in-app update dialog shows the
  // outcome (up to date, a release, an error or a development build), so this
  // only guards the button while the check is started.
  async function checkForUpdates() {
    error = ''; // clears-on-retry: a new attempt starts with a clean banner
    updateBusy = true;
    try {
      await checkForUpdateNow();
    } catch (e) {
      error = errText(e);
    } finally {
      updateBusy = false;
    }
  }

  // Theme: System (follows the OS), Dark or Light. The choice is the saved pref (theme);
  // the resolved theme paints on <html> (theme.js). A Dark or Light choice also inserts its
  // colour rule into Custom CSS; System removes that rule, so a live OS change restyles everything.
  let theme = $state(getTheme());
  const THEME_MODES = ['system', 'dark', 'light'];
  const THEME_LABELS = { system: S.settings.themeSystem, dark: S.settings.themeDark, light: S.settings.themeLight };

  function setTheme(t) {
    error = ''; // clears-on-retry
    theme = applyTheme(t);
    setPref(THEME_PREF, theme).catch((e) => (error = errText(e)));
    overrides = theme === 'system' ? clearCategory(overrides, 'theme') : applyPreset(overrides, theme);
  }

  // Font size: small/medium/large segmented control.
  // applyFontSize paints immediately (localStorage cache — main.js applied
  // the same value pre-paint) and the kvstore pref font_size is the durable
  // record, reconciled on every boot by reconcileFontSize(). medium IS the
  // default, so it is stored as the pref's ABSENCE — picking it removes the
  // pref and reads fall back to medium.
  let fontSize = $state(getFontSize());

  function setFontSize(sz) {
    error = ''; // clears-on-retry
    fontSize = applyFontSize(sz);
    const saved = sz === 'medium' ? deletePref('font_size') : setPref('font_size', sz);
    saved.catch((e) => (error = errText(e)));
  }

  const FONT_LABELS = { small: 'Small', medium: 'Medium', large: 'Large' };

  // Colorblind mode: an Off/On preset (see setColorblind). applyColorblind sets data-colorblind on <html> at once
  // (the replay canvas repaints through its chart-theme listener); the kvstore pref is durable.
  let colorblind = $state(getColorblind());

  // On is a preset like theme and size: it also writes the mode's colour block into the CSS
  // overrides (replacing an old one). Off removes that block and inserts nothing.
  function setColorblind(on) {
    error = '';
    colorblind = applyColorblind(on);
    setPref('colorblind', colorblind).catch((e) => (error = errText(e)));
    overrides = colorblind ? applyPreset(overrides, 'on') : clearCategory(overrides, 'colorblind');
  }

  // High vis replay: a plain On/Off setting (default Off). applyHighVis sets data-highvis on <html>
  // at once; a replay open now repaints its outlines, and an export reads the value when it starts.
  let highVis = $state(getHighVis());

  function setHighVis(on) {
    error = '';
    highVis = applyHighVis(on);
    setPref('highvis', highVis).catch((e) => (error = errText(e)));
  }

  // High-res radar: On (the default) shows a map's high-res render where one exists, Off the game's own
  // radar everywhere. The change applies at once: the cached tiles are dropped after a saved change, so
  // replay, heatmaps, zones and export show the other picture. A refused save rolls back and says so.
  let highRes = $state(true);
  async function setHighRes(on) {
    error = ''; // clears-on-retry
    const prev = highRes;
    highRes = on;
    try {
      await setHighResRadar(on);
      invalidateTiles();
    } catch (e) {
      highRes = prev;
      error = `${S.settings.highResFailed} ${errText(e)}`;
    }
  }

  // Appear animations: one on/off switch, default on. applyAppear takes effect on the next
  // arrival; the kvstore pref is durable and reconciles on boot like the colorblind mode.
  let appear = $state(getAppear());
  const APPEAR_MODES = ['system', 'on', 'off'];
  const APPEAR_LABELS = { system: 'Match system', on: 'On', off: 'Off' };
  // Shown in the hint when the OS asks for reduced motion, so "Match system" is not a mystery.
  const systemMotionOff = systemReducesMotion();

  function setAppear(mode) {
    error = '';
    appear = applyAppear(mode);
    setPref('animations', appear).catch((e) => (error = errText(e)));
  }

  // CSS overrides: a stylesheet layered on the base theme and size. The text is
  // the source of truth for the editor; the <style id="spectra-overrides"> element
  // mirrors it (debounced), and the kvstore copy is written debounced on change.
  // `persisted` is the last text applied or saved, so a plain mount writes nothing.
  let overrides = $state(getCachedOverrides());
  let persisted = untrack(() => overrides);
  const overrideSaver = createOverrideSaver((e) => (error = errText(e)));
  $effect(() => {
    const text = overrides;
    if (text === persisted) return;
    persisted = text;
    overrideSaver.change(text);
  });
  onDestroy(() => overrideSaver.flush());

  // insertOverride: a size button sets the base as well (the same setter the
  // size control uses), then applies its rule to the current text.
  // applyPreset replaces the category's block, so the size rule is never
  // stacked; medium is the default and inserts no rule — it removes an
  // existing one instead, like the theme's Match system.
  function insertOverride(key) {
    error = ''; // clears-on-retry
    setFontSize(key);
    overrides = key === 'medium' ? clearCategory(overrides, 'size') : applyPreset(overrides, key);
  }

  // Reset removes the user's own rules. It does not turn the base settings off (theme,
  // UI scale and colorblind mode keep their values), so an On colorblind mode writes its
  // block back, the same block setColorblind inserts. The editor and the mode then agree.
  function resetOverrides() {
    overrides = colorblind ? applyPreset(resetText(), 'on') : resetText();
    applyOverrideCSS(overrides); // clear the live element now, not after the debounce
  }

  // Replay-audio faders (Audio & voice): the SAME kvstore keys and
  // defaults as Replay's volume popover (voice_volume / guns_volume /
  // utility_volume / c4_volume / announcer_volume / footsteps_volume —
  // prefs.go) —
  // optimistic local state on
  // every input, durable via setPref, read back in onMount (the
  // font-size pattern). The FOOTSTEPS level defaults to
  // FOOTSTEPS_VOL_DEFAULT (0.8 = 80 %). The mute is a separate control
  // (the starting mute, below), never the fader (owner instruction 2026-11-10).
  let volVoice = $state(AUDIO_VOL_DEFAULT);
  let volGuns = $state(AUDIO_VOL_DEFAULT);
  let volUtil = $state(AUDIO_VOL_DEFAULT);
  let volC4 = $state(AUDIO_VOL_DEFAULT);
  let volAnnouncer = $state(AUDIO_VOL_DEFAULT);
  let volSteps = $state(FOOTSTEPS_VOL_DEFAULT);
  let volDrops = $state(AUDIO_VOL_DEFAULT);

  // The starting mutes: every replay opens with these. The replay's own Volume popover mutes
  // only the replay on screen and never writes these prefs. Same keys and defaults as Replay.
  let mutes = $state({ ...MUTE_DEFAULTS });

  // Attenuation: 'attenuated' (the default: prefSpatial maps an unset key to it) or 'off' (today's audio; replay
  // sounds outside the view fade and muffle with distance). The same kvstore key the replays read at load, and
  // the replays follow a change live through onSpatialPrefChanged.
  let spatialMode = $state(prefSpatial(null));
  function setSpatialMode(v) {
    spatialMode = prefSpatial(v);
    // The running replays apply the new mode live: notify only once the write landed.
    setPref(SPATIAL_PREF, spatialMode)
      .then(() => notifySpatialPrefChanged(spatialMode))
      .catch((e) => (error = errText(e)));
  }
  // The popover's labels (the replay strings), so the two surfaces read the same.
  const MUTE_ARIA = {
    voice: S.replay.muteVoice,
    guns: S.replay.muteGuns,
    utility: S.replay.muteUtility,
    c4: S.replay.muteC4Aria,
    announcer: S.replay.muteAnnouncer,
    footsteps: S.replay.muteFootsteps,
    drops: S.replay.muteDrops,
  };
  const MUTE_TITLE = {
    voice: [S.replay.muteVoice, S.replay.unmuteVoice],
    guns: [S.replay.muteGuns, S.replay.unmuteGuns],
    utility: [S.replay.muteUtility, S.replay.unmuteUtility],
    c4: [S.replay.muteC4, S.replay.unmuteC4],
    announcer: [S.replay.muteAnnouncer, S.replay.unmuteAnnouncer],
    footsteps: [S.replay.muteFootsteps, S.replay.unmuteFootsteps],
    drops: [S.replay.muteDrops, S.replay.unmuteDrops],
  };

  function setMute(bucket) {
    error = ''; // clears-on-retry
    mutes[bucket] = !mutes[bucket];
    setPref(MUTE_PREFS[bucket], mutes[bucket]).catch((e) => (error = errText(e)));
  }

  function setVol(bucket, raw) {
    error = ''; // clears-on-retry
    const level = prefVolume(Number(raw) / 100, bucket === 'footsteps' ? FOOTSTEPS_VOL_DEFAULT : AUDIO_VOL_DEFAULT);
    if (bucket === 'voice') volVoice = level;
    else if (bucket === 'guns') volGuns = level;
    else if (bucket === 'c4') volC4 = level;
    else if (bucket === 'announcer') volAnnouncer = level;
    else if (bucket === 'footsteps') volSteps = level;
    else if (bucket === 'drops') volDrops = level;
    else volUtil = level;
    const key =
      bucket === 'voice'
        ? 'voice_volume'
        : bucket === 'guns'
          ? 'guns_volume'
          : bucket === 'c4'
            ? 'c4_volume'
            : bucket === 'announcer'
              ? 'announcer_volume'
              : bucket === 'footsteps'
                ? 'footsteps_volume'
                : bucket === 'drops'
                  ? 'drops_volume'
                  : 'utility_volume';
    setPref(key, level).catch((e) => (error = errText(e)));
  }

  // Import dirs (the Settings panel of the same name): the Library lists
  // .dem / .dem.zst files found under them that are not in the library
  // yet, each with a one-click Import. The backend owns the pref — an
  // unset pref means "defaults in effect" (Downloads + the CS2 replay
  // folder, recomputed on every read), so the list below always shows the
  // effective import dirs.
  let demoDirs = $state([]);
  let demoDirsCustom = $state(false);
  let demoDirError = $state('');

  async function refreshDemoDirs() {
    try {
      const r = await getDemoDirs();
      demoDirs = (r && r.dirs) || [];
      demoDirsCustom = !!(r && r.custom);
      demoDirError = ''; // a successful panel read clears the slot (Retry below)
    } catch (e) {
      demoDirError = errText(e);
    }
  }

  async function saveDemoDirs(dirs) {
    try {
      await setDemoDirs(dirs);
      await refreshDemoDirs();
      demoDirError = '';
    } catch (e) {
      demoDirError = errText(e);
    }
  }

  function removeDemoDir(dir) {
    saveDemoDirs(demoDirs.filter((d) => d !== dir));
  }

  async function addDemoDir() {
    try {
      const dir = await chooseDemoDir();
      if (dir && !demoDirs.includes(dir)) await saveDemoDirs([...demoDirs, dir]);
    } catch (e) {
      demoDirError = errText(e);
    }
  }

  async function onResetDemoDirs() {
    try {
      await resetDemoDirs();
      await refreshDemoDirs();
      demoDirError = '';
    } catch (e) {
      demoDirError = errText(e);
    }
  }

  // Copy-on-import (the copy_on_import pref — Go reads it PER JOB
  // through library.Options.CopyEnabled, so a flip here applies to
  // queued jobs too). On is the default, and a read failure keeps it on:
  // the toggle must never fail "closed" into silently skipping copies.
  let copyOnImport = $state(true);

  async function refreshCopyOnImport() {
    try {
      copyOnImport = await getDemoCopyOnImport();
    } catch (e) {
      demoDirError = errText(e);
    }
  }

  async function setCopyOnImport(v) {
    const prev = copyOnImport;
    copyOnImport = v; // optimistic: the checkbox paints immediately
    try {
      await setDemoCopyOnImport(v);
      demoDirError = '';
    } catch (e) {
      copyOnImport = prev; // roll back — the pref didn't take
      demoDirError = errText(e);
    }
  }

  // Parallel work (the parallel_work pref — Go resizes the ONE shared
  // work-token budget on set, so a change applies to work already
  // queued or waiting, exactly like copy-on-import above). 1 = one
  // heavy background task at a time; the default AND the ceiling come
  // from the backend (budget.MachineTokens — this machine's
  // parallelism) — never guessed in the frontend. A read failure keeps
  // the floor view (the control must never paint a value the backend
  // didn't say) and says so in the card's own error slot.
  let parallelWork = $state(1);
  let parallelMax = $state(1);
  let parallelError = $state('');

  async function refreshParallelWork() {
    try {
      const p = await getParallelWork();
      parallelWork = p.value;
      parallelMax = p.max;
      parallelError = ''; // a successful panel read clears the slot (Retry below)
    } catch (e) {
      parallelError = errText(e);
    }
  }

  async function saveParallelWork(n) {
    const prev = parallelWork;
    parallelWork = n; // optimistic: the input paints immediately
    try {
      await setParallelWork(n);
      parallelError = '';
    } catch (e) {
      parallelWork = prev; // roll back — the pref didn't take
      parallelError = errText(e);
    }
  }

  // onParallelWorkChange snaps out-of-range or non-numeric input to the
  // honest clamped value BEFORE saving (the input's own min/max are
  // advisory — typed values still land on [1, parallelMax], never 0).
  function onParallelWorkChange(e) {
    const n = Math.min(Math.max(Number.parseInt(e.target.value, 10) || 1, 1), parallelMax);
    e.target.value = String(n); // snap the DOM even when state doesn't move
    saveParallelWork(n);
  }

  // Memory headroom (the memory_headroom pref — Go re-gates the live
  // work-token budget on set, so a change applies to work already held,
  // no restart). The control speaks MB; the pref stores bytes (the
  // gate's own unit) and Go converts at the service boundary, so the
  // frontend never carries a byte figure. The default (1024 MB) and the
  // ceiling come from the backend — never guessed here. 0 = the gate
  // off (never wait for memory). A read failure keeps the floor view
  // and says so in the card's own error slot, exactly like Parallel
  // work above.
  let headroomMB = $state(1024);
  let headroomMax = $state(1048576);
  let headroomError = $state('');

  async function refreshMemoryHeadroom() {
    try {
      const h = await getMemoryHeadroom();
      headroomMB = h.value;
      headroomMax = h.max;
      headroomError = '';
    } catch (e) {
      headroomError = errText(e);
    }
  }

  async function saveMemoryHeadroom(mb) {
    const prev = headroomMB;
    headroomMB = mb; // optimistic: the input paints immediately
    try {
      await setMemoryHeadroom(mb);
      headroomError = '';
    } catch (e) {
      headroomMB = prev; // roll back — the pref didn't take
      headroomError = errText(e);
    }
  }

  // onHeadroomChange snaps out-of-range input to the honest clamped
  // value BEFORE saving (typed values land on [0, headroomMax]; 0 is a
  // legal reading — the gate off). Unparseable input snaps BACK to the
  // current value instead of falling to the floor: the floor here would
  // silently switch the gate off, which is not what an empty box means.
  function onHeadroomChange(e) {
    const parsed = Number.parseInt(e.target.value, 10);
    const n = Number.isNaN(parsed) ? headroomMB : Math.min(Math.max(parsed, 0), headroomMax);
    e.target.value = String(n); // snap the DOM even when state doesn't move
    saveMemoryHeadroom(n);
  }

  // First-job reserve (the first_job_reserve pref — the extra free memory
  // a map drawing needs on top of the headroom before it starts beside
  // another one, until one is measured). Same MB control, same ceiling,
  // same error, retry and rollback as the headroom above; Go applies a
  // change to the live budget at once. 0 = no extra reserve.
  let firstReserveMB = $state(4096);
  let firstReserveMax = $state(1048576);
  let firstReserveError = $state('');

  async function refreshFirstReserve() {
    try {
      const r = await getFirstReserve();
      firstReserveMB = r.value;
      firstReserveMax = r.max;
      firstReserveError = '';
    } catch (e) {
      firstReserveError = errText(e);
    }
  }

  async function saveFirstReserve(mb) {
    const prev = firstReserveMB;
    firstReserveMB = mb; // optimistic: the input paints immediately
    try {
      await setFirstReserve(mb);
      firstReserveError = '';
    } catch (e) {
      firstReserveMB = prev; // roll back — the pref didn't take
      firstReserveError = errText(e);
    }
  }

  // onFirstReserveChange snaps input to [0, firstReserveMax] BEFORE saving;
  // unparseable input snaps back to the current value, never to 0.
  function onFirstReserveChange(e) {
    const parsed = Number.parseInt(e.target.value, 10);
    const n = Number.isNaN(parsed) ? firstReserveMB : Math.min(Math.max(parsed, 0), firstReserveMax);
    e.target.value = String(n); // snap the DOM even when state doesn't move
    saveFirstReserve(n);
  }

  // Plugins: declarative bundles installed by
  // path; enable/disable/remove reflected on the next list — no restart.
  let plugins = $state([]);  let pluginsError = $state('');
  const pluginsState = createLoadState();
  let installPath = $state('');
  let installBusy = $state(false);
  let pluginMsg = $state('');
  let pluginOp = $state({}); // plugin id → 'busy' | error text
  // The Build-plugin dialog (w23) — transient open state; its own
  // component owns the compose/save flow.
  let buildOpen = $state(false);

  // CS2 data: what the app reads from a local CS2 install (map packs and
  // map shapes, icons, sounds and the weapon stats). One status answers for
  // all of it: Ready only when every part is there, since import needs all.
  // Valve IP stays local; status loads on mount; the read below re-runs
  // idempotently after game updates.
  let mpStatus = $state(null); // MapPackStatus
  // The card shows the facts and opens the CS2 data dialog (MapPackPrompt);
  // the read itself and its progress list live there. mpBusy follows the Go
  // run state, so the status reads Reading while a read runs anywhere.
  let mpBusy = $state(false);
  let mpError = $state('');
  // The one CS2 data status: reading while a read runs, else Ready or Missing.
  const cs2Ready = $derived(
    !!mpStatus && !!(mpStatus.packs && mpStatus.shapes && mpStatus.icons && mpStatus.sounds && mpStatus.weapons),
  );
  const cs2State = $derived(
    mpBusy ? S.common.cs2StateReading : cs2Ready ? S.common.cs2StateReady : S.common.cs2StateMissing,
  );

  // Subscribe for the whole view lifetime; the unsubscribe is the $effect
  // cleanup (the pattern documented at services.js onEvent). Only the
  // RUNNING step's family is accepted: a concurrent run's payloads
  // (Replay's background icon auto-extract) and the previous step's
  // closing payload can never clobber this step's numbers — worst case
  // the bar stays indeterminate, never wrong.
  // The closing payload (done reached total; the emitter never throttles
  // it) is the re-read signal: refreshCS2 probes the map-pack status
  // (mpStatus) and both manifests. The family closes are emitted before the
  // staged run is promoted, so the promote family's closing payload (sent
  // after promote, cs2extract.go promoteStaged) is the one that sees the live
  // data; the family closes re-read too, for runs whose promote is still
  // pending. This covers every surface that starts a run (MapPackPrompt,
  // Replay's background icon extract, this view).
  $effect(() => {
    const off = onAssetProgress((p) => {
      if (!p) return;
      if (p.total > 0 && p.done >= p.total) refreshCS2();
    });
    return off;
  });
  // The read's state from Go: a read running anywhere (the CS2 data dialog
  // or Replay's background icons) reads as Reading here; its end re-reads the status.
  // An export or import run (kind from Go) also feeds the transfer list below.
  $effect(() => {
    const off = onAssetRun((snap) => {
      if (snap?.kind === 'import' || snap?.kind === 'export') xferRun = snap;
      const was = mpBusy;
      mpBusy = !!snap?.active;
      if (was && !mpBusy) refreshCS2();
    });
    return off;
  });

  function refreshCS2() {
    refreshMapPacks();
  }

  async function refreshMapPacks() {
    try {
      mpStatus = await getMapPackStatus();
    } catch (e) {
      mpError = errText(e);
    }
  }

  // The CS2 data as one zip and back (MapPackService.ExportCS2Data / ImportCS2Data, the same
  // run a read is). xferBusy names the running call; the result line says where the zip was
  // saved (or which file it came from) and how many maps it holds; a failure stays until dismissed.
  let xferBusy = $state(''); // '' | 'export' | 'import'
  let xferError = $state('');
  let xferDone = $state('');
  // The transfer's run (its rows, as the CS2 data dialog shows them): the last export or import, live while it goes.
  let xferRun = $state(null);
  async function exportData() {
    xferError = '';
    xferDone = '';
    xferRun = null;
    xferBusy = 'export';
    try {
      const dest = await saveFile(await cs2DataDefaultName(), ['zip']);
      if (!dest) return; // cancel: nothing written
      const r = await exportCS2Data(dest);
      if (r.run) xferRun = r.run;
      if (r.error) xferError = r.error;
      else {
        const n = r.maps?.length || 0;
        xferDone = S.fill(S.settings.cs2ExportDone, {
          path: r.path,
          count: n,
          word: plural(n, 'map', 'maps'),
          size: fmtBytes(r.bytes),
        });
      }
    } catch (e) {
      xferError = errText(e);
    } finally {
      xferBusy = '';
    }
  }
  async function importData() {
    xferError = '';
    xferDone = '';
    xferRun = null;
    xferBusy = 'import';
    try {
      const src = await chooseCS2DataFile();
      if (!src) return; // cancel: nothing read
      const r = await importCS2Data(src);
      if (r.run) xferRun = r.run;
      if (r.error) xferError = r.error;
      else {
        const n = r.maps?.length || 0;
        xferDone = S.fill(S.settings.cs2ImportDone, {
          count: n,
          word: plural(n, 'map', 'maps'),
          file: src.split(/[\\/]/).pop(),
        });
      }
      await refreshMapPacks();
    } catch (e) {
      xferError = errText(e);
    } finally {
      xferBusy = '';
    }
  }

  async function refreshPlugins() {
    try {
      await pluginsState.track(listPlugins(), 'plugins', (v) => {
        plugins = v || [];
      });
      pluginsError = '';
    } catch (e) {
      pluginsError = errText(e);
    }
  }

  async function browsePlugin() {
    // THE plugin-source picker (w27 file-only): a manifest FILE, shown in
    // the read-only display below; cancel resolves "" and leaves the
    // current selection alone.
    try {
      const chosen = await choosePluginFile();
      if (chosen) installPath = chosen;
    } catch (e) {
      pluginsError = errText(e);
    }
  }

  async function doInstall() {
    const path = installPath.trim();
    if (!path) return;
    installBusy = true;
    pluginMsg = '';
    pluginsError = '';
    try {
      const st = await installPlugin(path);
      if (st && st.error) pluginMsg = `Installed with validation error: ${st.error}`;
      else pluginMsg = `Installed ${(st && st.manifest && st.manifest.id) || path}.`;
      installPath = '';
      await refreshPlugins();
    } catch (e) {
      pluginsError = errText(e);
    } finally {
      installBusy = false;
    }
  }

  async function togglePlugin(p) {
    const pid = p.manifest.id;
    pluginOp = { ...pluginOp, [pid]: 'busy' };
    try {
      await setPluginEnabled(pid, !p.enabled);
      await refreshPlugins();
    } catch (e) {
      pluginOp = { ...pluginOp, [pid]: errText(e) };
      return;
    }
    const next = { ...pluginOp };
    delete next[pid];
    pluginOp = next;
  }

  async function doRemove(p) {
    const pid = p.manifest.id;
    const ok = await confirmDlg?.ask({
      title: 'Remove plugin?',
      message: `Removes "${p.manifest.name || pid}" (${pid}) and deletes its bundle from disk.`,
      confirmLabel: 'Remove',
    });
    if (!ok) {
      return;
    }
    pluginOp = { ...pluginOp, [pid]: 'busy' };
    try {
      await removePlugin(pid);
      await refreshPlugins();
    } catch (e) {
      pluginOp = { ...pluginOp, [pid]: errText(e) };
      return;
    }
    const next = { ...pluginOp };
    delete next[pid];
    pluginOp = next;
  }

  // M4 audio self-test: probe creates a throwaway AudioContext,
  // resumes it (user click = gesture), and reports state/rate or the exact
  // device failure with the gst-plugins-good hint.
  let audioProbe = $state(null); // null | {ok, state, sampleRate, error}
  let audioRunning = $state(false);

  async function runAudioSelfTest() {
    audioRunning = true;
    audioProbe = await probeAudio();
    audioRunning = false;
  }

  // Audio & voice: the input device a voice note records from, and the test that records a few
  // seconds from it, shows the level, and plays the recording back. The test recording is never
  // stored: the Go side drops it when it is read.
  const TEST_SECONDS = 5;
  let input = $state(null); // null until read: { device, devices, missing, available }
  let inputError = $state('');
  let micRec = $state({ recording: false, elapsedMs: 0, level: 0, fellBack: false, device: '', error: '' });
  let micNotice = $state('');
  let micError = $state('');
  let micClip = $state(null); // the test recording's bytes while they play, else null
  let micTimer = null;
  let clipHandle = null;
  const micRecorder = createVoiceRecorder(
    { start: startTestRecording, stop: stopTestRecording, discard: discardRecording, status: getRecordingStatus },
    (st) => (micRec = st),
  );

  $effect(() => {
    getAudioInput()
      .then((r) => (input = r))
      .catch((err) => (inputError = recordingErrorText(err, S.settings.audioTestFailed)));
    return () => {
      clearTimeout(micTimer);
      clipHandle?.stop();
      micRecorder.destroy();
    };
  });

  async function chooseInput(e) {
    inputError = '';
    try {
      await setAudioInputDevice(e.currentTarget.value);
      input = await getAudioInput();
    } catch (err) {
      inputError = recordingErrorText(err, S.settings.audioTestFailed);
      input = await getAudioInput().catch(() => input);
    }
  }

  async function startMicTest() {
    micError = '';
    micNotice = '';
    clipHandle?.stop();
    micClip = null;
    try {
      await micRecorder.start();
      if (micRec.fellBack) micNotice = S.settings.audioInputFellBack;
      micTimer = setTimeout(stopMicTest, TEST_SECONDS * 1000);
    } catch (err) {
      micError = recordingErrorText(err, S.settings.audioTestFailed);
    }
  }

  async function stopMicTest() {
    clearTimeout(micTimer);
    if (!micRec.recording) return;
    try {
      const bytes = bytesOf(await micRecorder.stop());
      micClip = bytes;
      clipHandle = playClip(bytes);
      await clipHandle.ready;
    } catch (err) {
      micError = recordingErrorText(err, S.settings.audioTestFailed);
    }
  }

  // Settings → Data: refresh keeps info (and the copy count/bytes it
  // shows) current after a free; jobsPending gates the bulk free so a
  // sweep can never race an import that is mid-copy (the frontend gate —
  // re-read right before the dialog, and again after confirming).
  let dataBusy = $state(false);
  let dataMsg = $state('');
  let dataError = $state('');
  let jobsPending = $state(false);

  function refreshDataInfo() {
    error = ''; // clears-on-retry: a fresh read starts with a clean banner
    return getDataInfo()
      .then((d) => (info = d))
      .catch((e) => (error = errText(e)));
  }

  // Fail CLOSED: when the job list cannot be read, jobsPending stays true (the free stays disabled) and
  // the error is shown. Returns false on a failed read.
  async function refreshJobsPending() {
    try {
      const jobs = await listJobs();
      jobsPending = (jobs || []).some((j) => j.status === 'queued' || j.status === 'running');
      return true;
    } catch (e) {
      jobsPending = true;
      dataError = 'Could not read the import queue, so Free all copies stays off: ' + errText(e);
      return false;
    }
  }

  async function onFreeAllCopies() {
    dataMsg = '';
    dataError = '';
    if (!(await refreshJobsPending())) return;
    if (jobsPending) {
      dataError = 'An import is still running — try again once it finishes.';
      return;
    }
    if (!info || info.demoCount === 0) return;
    const ok = await confirmDlg?.ask({
      title: 'Free all demo copies?',
      message:
        `Removes the ${info.demoCount} demo files (${fmtBytes(info.demoBytes)}) Spectra keeps under ` +
        `${info.demosDir}. Your matches, sidecars and original files stay untouched — Re-parse ` +
        'will then need your original file to still exist.',
      confirmLabel: 'Free all copies',
      danger: true,
    });
    if (!ok) return;
    dataBusy = true;
    try {
      const freed = await freeAllDemoCopies();
      // The byte figure only when the reply carries one; never "Freed 0 B" for an unknown amount.
      dataMsg = typeof freed === 'number' ? `Freed ${fmtBytes(freed)}.` : 'Demo copies freed.';
      await refreshDataInfo();
      await refreshJobsPending();
    } catch (e) {
      dataError = errText(e);
    } finally {
      dataBusy = false;
    }
  }

  onMount(() => {
    error = ''; // the banner starts clean on every mount
    getVersion()
      .then((v) => (version = v))
      .catch((e) => (error = errText(e)));
    refreshDataInfo();
    refreshJobsPending();
    refreshMapPacks();
    refreshPlugins();
    // Prefs: the font size re-reconciles against the durable kvstore (the
    // boot-time pass may still be in flight for a deep-linked Settings).
    reconcileFontSize()
      .then((v) => (fontSize = v))
      .catch(() => {});
    reconcileColorblind()
      .then((v) => (colorblind = v))
      .catch(() => {});
    reconcileHighVis()
      .then((v) => (highVis = v))
      .catch(() => {});
    reconcileAppear()
      .then((v) => (appear = v))
      .catch(() => {});
    highResRadar()
      .then((v) => (highRes = v !== false))
      .catch(() => {});
    // Theme: the kvstore choice wins over the cache. A change also re-syncs the Custom CSS rule.
    getPref(THEME_PREF)
      .then((v) => {
        const before = theme;
        const after = reconcileTheme(v);
        if (after === before) return;
        theme = after;
        overrides = after === 'system' ? clearCategory(overrides, 'theme') : applyPreset(overrides, after);
      })
      .catch(() => {});
    // CSS overrides: the kvstore copy wins over the cache. Applied only if the
    // user has not typed into the editor while the read was in flight.
    const seenOverrides = overrides;
    reconcileOverrides()
      .then((v) => {
        if (overrides === seenOverrides) {
          overrides = v;
          persisted = v;
        }
      })
      .catch(() => {});
    // Replay-audio faders: read the persisted values back (the boot-time
    // pass may still be in flight for a deep-linked Settings); never-set
    // or corrupt falls to each key's OWN default, so a broken pref can
    // never bind a wrong control value.
    // The starting mutes are read in the same pass (Replay seeds from the same keys).
    Promise.all([
      getPref('voice_volume').catch(() => null),
      getPref('guns_volume').catch(() => null),
      getPref('utility_volume').catch(() => null),
      getPref('c4_volume').catch(() => null),
      getPref('announcer_volume').catch(() => null),
      getPref('footsteps_volume').catch(() => null),
      getPref('drops_volume').catch(() => null),
      getPref(SPATIAL_PREF).catch(() => null),
      ...Object.values(MUTE_PREFS).map((k) => getPref(k).catch(() => null)),
    ])
      .then(([v, g, u, c, a, s, dr, sp, ...ms]) => {
        volVoice = prefVolume(v);
        volGuns = prefVolume(g);
        volUtil = prefVolume(u);
        volC4 = prefVolume(c);
        volAnnouncer = prefVolume(a);
        volSteps = prefVolume(s, FOOTSTEPS_VOL_DEFAULT);
        volDrops = prefVolume(dr);
        spatialMode = prefSpatial(sp);
        mutes = Object.fromEntries(Object.keys(MUTE_PREFS).map((b, i) => [b, prefMute(ms[i], b)]));
      })
      .catch(() => {
        /* keep the defaults */
      });
    refreshDemoDirs();
    refreshCopyOnImport();
    refreshParallelWork();
    refreshMemoryHeadroom();
    refreshFirstReserve();
  });

</script>

<div class="view">
  <header class="view-header">
    <h1>{S.settings.settingsHeading}</h1>
    <!-- The view's help affordance (HelpButton.svelte): one `?` at the
         header's right end (the .spacer the header did not have yet),
         opening the guide's settings section. -->
    <div class="spacer"></div>
    <HelpButton section="settings" {openDocs} />
  </header>

  {#if error}
    <p class="error" role="alert">
      {error}
      <button class="btn small" aria-label={S.settings.dismissAria} onclick={() => (error = '')}
        ><span class="codicon codicon-close"></span></button
      >
    </p>
  {/if}

  <section class="panel sett-about">
    <h2>{S.settings.aboutHeading}</h2>
    <img class="sett-about-mark" src="/logo.png" alt={S.common.appMarkAlt} width="96" height="96" />
    <p>
      {S.settings.spectraName} <span class="muted">v{version}</span> {S.settings.aboutTagline}
    </p>
    <button class="btn" disabled={updateBusy} onclick={checkForUpdates}>
      <span class="codicon codicon-sync" aria-hidden="true"></span>
      {updateBusy ? S.settings.checking : S.settings.checkForUpdates}
    </button>
  </section>

  <!-- Appearance and Audio & voice side by side (one column under 760px, the .sett-pair rule). -->
  <div class="sett-pair">
  <section class="panel">
    <h2>{S.settings.appearanceHeading}</h2>
    <!-- JavaScript, not CSS: the animations switch sits above the CSS-bound presets below. -->
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.appearName}</span>
        <InfoPopover
          name={S.settings.appearName}
          text={systemMotionOff ? S.settings.appearHintSystemOff : S.settings.appearHint}
        />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.appearLabel}>
        {#each APPEAR_MODES as m (m)}
          <button
            class={["btn", { primary: appear === m }]}
            aria-pressed={appear === m}
            onclick={() => setAppear(m)}>{APPEAR_LABELS[m]}</button
          >
        {/each}
      </div>
    </div>
    <!-- Theme, then the presets: Dark and Light also write their rules into the Custom CSS panel. -->
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.themeName}</span>
        <InfoPopover name={S.settings.themeName} text={S.settings.themeHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.themeAria}>
        {#each THEME_MODES as m (m)}
          <button
            class={["btn", { primary: theme === m }]}
            aria-pressed={theme === m}
            onclick={() => setTheme(m)}>{THEME_LABELS[m]}</button
          >
        {/each}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.colorblindName}</span>
        <InfoPopover name={S.settings.colorblindName} text={S.settings.colorblindHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.colorblindLabel}>
        <button
          class={["btn", { primary: colorblind }]}
          aria-pressed={colorblind}
          onclick={() => setColorblind(true)}>{S.settings.colorblindOn}</button
        >
        <button
          class={["btn", { primary: !colorblind }]}
          aria-pressed={!colorblind}
          onclick={() => setColorblind(false)}>{S.settings.colorblindOff}</button
        >
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.highVisName}</span>
        <InfoPopover name={S.settings.highVisName} text={S.settings.highVisHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.highVisName}>
        <button
          class={["btn", { primary: highVis }]}
          aria-pressed={highVis}
          onclick={() => setHighVis(true)}>{S.settings.highVisOn}</button
        >
        <button
          class={["btn", { primary: !highVis }]}
          aria-pressed={!highVis}
          onclick={() => setHighVis(false)}>{S.settings.highVisOff}</button
        >
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.highResName}</span>
        <InfoPopover name={S.settings.highResName} text={S.settings.highResHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.highResName}>
        <button class={["btn", { primary: highRes }]} aria-pressed={highRes} onclick={() => setHighRes(true)}
          >{S.settings.highResOn}</button
        >
        <button class={["btn", { primary: !highRes }]} aria-pressed={!highRes} onclick={() => setHighRes(false)}
          >{S.settings.highResOff}</button
        >
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.fontSizeName}</span>
        <InfoPopover name={S.settings.fontSizeName} text={S.settings.fontSizeHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.fontSizeAria}>
        {#each FONT_SIZES as sz (sz)}
          <button
            class={["btn", { primary: fontSize === sz }]}
            aria-pressed={fontSize === sz}
            onclick={() => insertOverride(sz)}>{FONT_LABELS[sz]}</button
          >
        {/each}
      </div>
    </div>
  </section>

{#snippet muteButton(bucket)}
  <!-- The starting mute: the same button, icon and labels as the replay's Volume popover. -->
  <button
    class={["btn small", { warn: mutes[bucket] }]}
    aria-pressed={mutes[bucket]}
    aria-label={MUTE_ARIA[bucket]}
    title={mutes[bucket] ? MUTE_TITLE[bucket][1] : MUTE_TITLE[bucket][0]}
    onclick={() => setMute(bucket)}
    ><span class="codicon {mutes[bucket] ? 'codicon-mute' : 'codicon-unmute'}" aria-hidden="true"></span></button
  >
{/snippet}

  <section class="panel">
    <h2>{S.settings.audioVoiceHeading}</h2>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.audioSelfTestName}</span>
        <InfoPopover name={S.settings.audioSelfTestName} text={S.settings.audioSelfTestHint} />
      </span>
      <button class="btn" onclick={runAudioSelfTest} disabled={audioRunning}>
        <span class="codicon codicon-check" aria-hidden="true"></span>
        {audioRunning ? 'Testing…' : 'Run audio self-test'}
      </button>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.audioInputLabel}</span>
        <InfoPopover name={S.settings.audioInputLabel} text={S.settings.audioInputHint} />
      </span>
      {#if input?.available}
        <select value={input.device} onchange={chooseInput} aria-label={S.settings.audioInputLabel} disabled={micRec.recording}>
          <option value="">{S.settings.audioInputDefault}</option>
          {#each input.devices as d (d.id)}
            <option value={d.id}>{d.name}</option>
          {/each}
        </select>
      {:else if input}
        <span class="muted">{S.settings.audioInputUnavailable}</span>
      {/if}
    </div>
    {#if input?.missing}
      <p class="muted" role="status">{S.settings.audioInputMissing}</p>
    {/if}
    {#if inputError}<p class="error" role="alert">{inputError}</p>{/if}
    {#if input?.available}
      <div class="row-between">
        <span class="sett-row-head">
          <span class="muted">{S.settings.audioTestMicLabel}</span>
          <InfoPopover name={S.settings.audioTestMicLabel} text={S.settings.audioTestMicHint} />
        </span>
        {#if micRec.recording}
          <span class="sett-mic-live">
            <span class="codicon codicon-record voice-dot" aria-hidden="true"></span>
            <span class="mono">{formatElapsed(micRec.elapsedMs)}</span>
            <span class="voice-meter" role="meter" aria-label={S.settings.audioInputLevel} aria-valuemin="0" aria-valuemax="100" aria-valuenow={meterPercent(micRec.level)}>
              <span class="voice-meter-fill" style="width: {meterPercent(micRec.level)}%"></span>
            </span>
            <button class="btn" onclick={stopMicTest}>{S.settings.audioTestMicStop}</button>
          </span>
        {:else}
          <button class="btn" onclick={startMicTest} disabled={audioRunning}>
            <span class="codicon codicon-mic" aria-hidden="true"></span>
            {S.settings.audioTestMicStart}
          </button>
        {/if}
      </div>
      {#if micNotice}<p class="muted" role="status">{micNotice}</p>{/if}
      {#if micClip}<p class="muted" role="status">{S.settings.audioTestMicPlayed}</p>{/if}
      {#if micError}<p class="error" role="alert">{micError}</p>{/if}
    {/if}
    {#if audioProbe}
      {#if audioProbe.ok}
        <p class="sett-audio-ok" role="status">
          {S.settings.audioPass} {audioProbe.sampleRate} Hz.
        </p>
      {:else}
        <p class="error" role="alert">
          {S.settings.audioFail} {audioProbe.error}
        </p>
        {#if !audioProbe.error.includes('gst-plugins-good')}
          <p class="muted">
            {S.settings.audioHintLead} <span class="mono">{S.settings.gstPluginsGood}</span>
            {S.settings.audioHintTail}
          </p>
        {/if}
      {/if}
    {/if}
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.spatialAudioLabel}</span>
        <InfoPopover name={S.settings.spatialAudioLabel} text={S.settings.spatialAudioHint} />
      </span>
      <div class="sett-seg" role="group" aria-label={S.settings.spatialAudioLabel}>
        <button
          class={["btn", { primary: spatialMode === 'attenuated' }]}
          aria-pressed={spatialMode === 'attenuated'}
          onclick={() => setSpatialMode('attenuated')}>{S.settings.spatialOn}</button
        >
        <button
          class={["btn", { primary: spatialMode !== 'attenuated' }]}
          aria-pressed={spatialMode !== 'attenuated'}
          onclick={() => setSpatialMode('off')}>{S.settings.spatialOff}</button
        >
      </div>
    </div>
    <!-- The seven replay-audio faders: same kvstore keys (and defaults)
         as the transport's Volume popover — moving one here moves the
         other, and both survive restarts. -->
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volVoiceName}</span>
        <InfoPopover name={S.settings.volVoiceName} text={S.settings.volVoiceHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volVoice * 100)}
          aria-label={S.settings.volVoiceAria}
          oninput={(e) => setVol('voice', e.currentTarget.value)}
        />
        {@render muteButton('voice')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volGunsName}</span>
        <InfoPopover name={S.settings.volGunsName} text={S.settings.volGunsHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volGuns * 100)}
          aria-label={S.settings.volGunsAria}
          oninput={(e) => setVol('guns', e.currentTarget.value)}
        />
        {@render muteButton('guns')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volUtilityName}</span>
        <InfoPopover name={S.settings.volUtilityName} text={S.settings.volUtilityHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volUtil * 100)}
          aria-label={S.settings.volUtilityAria}
          oninput={(e) => setVol('utility', e.currentTarget.value)}
        />
        {@render muteButton('utility')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volC4Name}</span>
        <InfoPopover name={S.settings.volC4Name} text={S.settings.volC4Hint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volC4 * 100)}
          aria-label={S.settings.volC4Aria}
          oninput={(e) => setVol('c4', e.currentTarget.value)}
        />
        {@render muteButton('c4')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volAnnouncerName}</span>
        <InfoPopover name={S.settings.volAnnouncerName} text={S.settings.volAnnouncerHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volAnnouncer * 100)}
          aria-label={S.settings.volAnnouncerAria}
          oninput={(e) => setVol('announcer', e.currentTarget.value)}
        />
        {@render muteButton('announcer')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volFootstepsName}</span>
        <InfoPopover name={S.settings.volFootstepsName} text={S.settings.volFootstepsHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volSteps * 100)}
          aria-label={S.settings.volFootstepsAria}
          oninput={(e) => setVol('footsteps', e.currentTarget.value)}
        />
        {@render muteButton('footsteps')}
      </div>
    </div>
    <div class="row-between">
      <span class="sett-row-head">
        <span class="muted">{S.settings.volDropsName}</span>
        <InfoPopover name={S.settings.volDropsName} text={S.settings.volDropsHint} />
      </span>
      <div class="sett-vol-row">
        <input
          class="sett-vol"
          type="range"
          min="0"
          max="100"
          value={Math.round(volDrops * 100)}
          aria-label={S.settings.volDropsAria}
          oninput={(e) => setVol('drops', e.currentTarget.value)}
        />
        {@render muteButton('drops')}
      </div>
    </div>
    <p class="muted">{S.settings.audioMuteNote}</p>
    <p class="muted">
      {S.settings.soundEffectsNote}
    </p>
  </section>
  </div>

  <!-- Two sparse panels side by side: the import folders (the replay and Library read them) and the data locations. -->
  <div class="sett-pair">
  <section class="panel">
    <h2>{S.settings.importDirsHeading}</h2>
    <p class="muted">
      {S.settings.libraryListsLead} <span class="mono">{S.settings.extDem}</span> /
      <span class="mono">{S.settings.extDemZst}</span> {S.settings.importDirsNote}
    </p>
    {#if demoDirs.length === 0}
      {#if !demoDirError}
        <!-- Gated on the panel's error: a failed read means the dirs are
             UNKNOWN, never "none" — the alert below carries the failure. -->
        <p class="muted" role="status">
          {S.settings.noImportDirs}
        </p>
      {/if}
    {:else}
      <div class="sett-dirs">
        {#each demoDirs as dir (dir)}
          <div class="sett-dir-row">
            <span class="mono sett-dir-path" title={dir}>{dir}</span>
            <button
              class="btn small ghost"
              aria-label={`Remove ${dir} from the list`}
              title={S.settings.removeDirFromList}
              onclick={() => removeDemoDir(dir)}
              ><span class="codicon codicon-close" aria-hidden="true"></span></button
            >
          </div>
        {/each}
      </div>
    {/if}
    {#if demoDirError}
      <p class="error" role="alert">
        {demoDirError}
        <button class="btn small" onclick={refreshDemoDirs}>{S.settings.retry}</button>
      </p>
    {/if}
    <div class="row-between">
      <span class="muted">
        {demoDirsCustom
          ? S.settings.defaultsCustom
          : S.settings.defaultsEffect}
      </span>
      <div class="sett-seg">
        <button class="btn" onclick={addDemoDir}
          ><span class="codicon codicon-folder" aria-hidden="true"></span>
          {S.settings.addFolder}</button
        >
        <button class="btn" disabled={!demoDirsCustom} onclick={onResetDemoDirs}
          ><span class="codicon codicon-discard" aria-hidden="true"></span>
          {S.settings.resetDefaults}</button
        >
      </div>
    </div>
    <div class="row-between">
      <label class="filt-check" for="sett-copy-on-import">
        <input
          id="sett-copy-on-import"
          type="checkbox"
          checked={copyOnImport}
          onchange={(e) => setCopyOnImport(e.target.checked)}
        />
        <span>{S.settings.copyOnImportLabel}</span>
      </label>
      <span class="muted"
        >{S.settings.copyOnImportHint}</span>
    </div>
  </section>

  <section class="panel">
    <h2>{S.settings.dataHeading}</h2>
    {#if info}
      <dl class="facts">
        <div class="fact-wide">
          <dt>{S.settings.factDatabase}</dt>
          <dd class="mono">{info.dbPath}</dd>
        </div>
        <div class="fact-wide">
          <dt>{S.settings.factMatchesDir}</dt>
          <dd class="mono">{info.matchesDir}</dd>
        </div>
        <div class="fact-wide">
          <dt>{S.settings.factDemoCopies}</dt>
          <dd class="mono">
            {info.demosDir}
            <span class="muted">
              — {info.demoCount === 0
                ? 'none'
                : `${info.demoCount} files · ${fmtBytes(info.demoBytes)}`}
            </span>
          </dd>
        </div>
        <div class="fact-wide">
          <dt>{S.settings.factParserVersion}</dt>
          <dd class="mono">{info.parserVersion}</dd>
        </div>
      </dl>
      <div class="row-between">
        <span class="muted"
          >{S.settings.demoCopyHint}</span
        >
        <button
          class="btn danger"
          disabled={dataBusy || jobsPending || info.demoCount === 0}
          title={jobsPending
            ? S.settings.freeCopiesBusyTitle
            : info.demoCount === 0
              ? S.settings.freeCopiesEmptyTitle
              : S.settings.freeCopiesTitle}
          onclick={onFreeAllCopies}
        >
          <span class="swap-label">
            <span class={{ "swap-off": dataBusy }} aria-hidden={dataBusy}><span class="codicon codicon-trash" aria-hidden="true"></span> {S.settings.freeAllCopies}</span>
            <span class={{ "swap-off": !dataBusy }} aria-hidden={!dataBusy}><span class="chip-spin chip-spin-inline" aria-hidden="true"></span> {S.settings.freeing}</span>
          </span>
        </button>
      </div>
      {#if dataMsg}
        <p class="muted" role="status">{dataMsg}</p>
      {/if}
      {#if dataError}
        <p class="error" role="alert">{dataError}</p>
      {/if}
    {:else if !error}
      <p class="muted sett-pending" aria-busy="true">…</p>
    {/if}
  </section>
  </div>

  <AnnotationBundles />

  <!-- Two panels side by side: background work and the CS2 data (its map list starts collapsed). -->
  <div class="sett-pair">
  <section class="panel">
      <h2>{S.settings.backgroundWorkHeading}</h2>
      <p class="muted">{S.settings.backgroundWorkNote}</p>
      <div class="row-between">
        <div class="field-col">
          <label class="field-label" for="sett-parallel-work">{S.settings.parallelWorkLabel}</label>
          <input
            class="input"
            id="sett-parallel-work"
            type="number"
            min="1"
            max={parallelMax}
            value={parallelWork}
            onchange={onParallelWorkChange}
          />
        </div>
        <span class="muted">{S.fill(S.settings.parallelWorkHint, { max: parallelMax })}</span>
      </div>
      <div class="row-between">
        <div class="field-col">
          <label class="field-label" for="sett-memory-headroom">{S.settings.memoryHeadroomLabel}</label>
          <input
            class="input"
            id="sett-memory-headroom"
            type="number"
            min="0"
            max={headroomMax}
            value={headroomMB}
            onchange={onHeadroomChange}
          />
        </div>
        <span class="muted">{S.settings.memoryHeadroomHint}</span>
      </div>
      <div class="row-between">
        <div class="field-col">
          <label class="field-label" for="sett-first-reserve">{S.settings.firstReserveLabel}</label>
          <input
            class="input"
            id="sett-first-reserve"
            type="number"
            min="0"
            max={firstReserveMax}
            value={firstReserveMB}
            onchange={onFirstReserveChange}
          />
        </div>
        <span class="muted">{S.settings.firstReserveHint}</span>
      </div>
      {#if parallelError}
        <p class="error" role="alert">
          {parallelError}
          <button class="btn small" onclick={refreshParallelWork}>{S.settings.retry}</button>
        </p>
      {/if}
      {#if headroomError}
        <p class="error" role="alert">
          {headroomError}
          <button class="btn small" onclick={refreshMemoryHeadroom}>{S.settings.retry}</button>
        </p>
      {/if}
      {#if firstReserveError}
        <p class="error" role="alert">
          {firstReserveError}
          <button class="btn small" onclick={refreshFirstReserve}>{S.settings.retry}</button>
        </p>
      {/if}
  </section>

  <section class="panel">
    <h2>{S.common.cs2DataName}</h2>
    <p class="muted">{S.settings.cs2AssetsNote}</p>
    {#if mpStatus}
      <dl class="facts">
        <div class="fact-wide">
          <dt>{S.settings.factCs2Install}</dt>
          <dd class="mono">
            {mpStatus.found ? mpStatus.path : S.settings.notFound}
            {#if mpStatus.manual}<span class="chip">{S.settings.manualChip}</span>{/if}
          </dd>
        </div>
        <div>
          <dt>{S.settings.factCs2Status}</dt>
          <dd>{cs2State}</dd>
        </div>
      </dl>
      {#if !mpBusy && !cs2Ready}<p class="muted" role="status">{S.settings.cs2MissingNote}</p>{/if}
    {:else}
      <p class="muted sett-pending" aria-busy="true">…</p>
    {/if}
    {#if mpError}<p class="error" role="alert">{mpError}</p>{/if}
    <div class="row-between">
      <span class="muted">{S.settings.cs2OpenHint}</span>
      <button class="btn" onclick={(e) => openCS2Setup(e.currentTarget)}>
        <span class="codicon codicon-database" aria-hidden="true"></span>
        {S.common.cs2SetupOpenSettings}
      </button>
    </div>
    <div class="row-between">
      <span class="muted">{S.settings.cs2TransferNote}</span>
      <span class="toolbar">
        <button class="btn" disabled={!cs2Ready || mpBusy || !!xferBusy} onclick={exportData}>
          <span class="codicon codicon-export" aria-hidden="true"></span>
          {xferBusy === 'export' ? S.settings.cs2ExportBusy : S.settings.cs2ExportButton}
        </button>
        <button class="btn" disabled={mpBusy || !!xferBusy} onclick={importData}>
          <span class="codicon codicon-desktop-download" aria-hidden="true"></span>
          {xferBusy === 'import' ? S.settings.cs2ImportBusy : S.settings.cs2ImportButton}
        </button>
      </span>
    </div>
    {#if xferRun}
      <div class="sett-xfer-list">
        <AssetRunList
          items={xferRun.items || []}
          fraction={xferRun.fraction || 0}
          startedAt={xferRun.active ? xferRun.workStarted || 0 : 0}
          waiting={xferRun.waiting || ''}
          running={!!xferRun.active}
        />
      </div>
    {/if}
    {#if xferError}
      <ErrorBanner ondismiss={() => (xferError = '')} dismissLabel={S.common.dismissErrorLine}>{xferError}</ErrorBanner>
    {/if}
    {#if xferDone}<p class="muted" role="status">{xferDone}</p>{/if}
  </section>
  </div>

  <section class="panel">
    <!-- The card header row (the Reports-builder header idiom): the
         heading beside the Build-plugin trigger (w23) — clear of the
         source/install row below, which stays the install path. -->
    <div class="row-between">
      <h2>{S.settings.pluginsHeading}</h2>
      <button class="btn small" onclick={() => (buildOpen = true)}>
        <span class="codicon codicon-export" aria-hidden="true"></span>
        {S.settings.buildPlugin}
      </button>
    </div>
    <p class="muted">
      {S.settings.pluginsNoteLead}
      <span class="mono">{S.settings.pluginManifestName}</span> {S.settings.pluginsNoteTail}
    </p>
    <!-- The source row is a READ-ONLY display + ONE native file picker
         (w27 file-only ruling): no free typing — install takes a single
         spectra-plugin.json, so Browse… picks that manifest file, the
         display shows the picked path, and Install hands it straight to
         PlatformService.InstallPlugin. -->
    <div class="row-between">
      <input
        class="input sett-plugin-path"
        readonly
        value={installPath}
        aria-label={S.settings.pluginPathAria}
      />
      <div class="sett-seg">
        <button
          class="btn"
          title={S.settings.choosePluginFileTitle}
          onclick={browsePlugin}
        >
          <span class="codicon codicon-search" aria-hidden="true"></span>
          {S.settings.browsePlugin}
        </button>
        <button class="btn primary" disabled={installBusy || !installPath.trim()} onclick={doInstall}>
          <span class="swap-label">
            <span class={{ "swap-off": installBusy }} aria-hidden={installBusy}>{S.settings.installFromPath}</span>
            <span class={{ "swap-off": !installBusy }} aria-hidden={!installBusy}><span class="chip-spin chip-spin-inline" aria-hidden="true"></span> {S.settings.installing}</span>
          </span>
        </button>
      </div>
    </div>
    {#if pluginsError}
      <p class="error" role="alert">
        {pluginsError}
        <button class="btn small" onclick={refreshPlugins}>{S.settings.retry}</button>
      </p>
    {/if}
    {#if pluginMsg}
      <p class="ok-msg" role="status">{pluginMsg}</p>
    {/if}
    <LoadBox tag="div" class="sett-plugins-body" busy={pluginsState.busy && pluginsState.settled} key={pluginsState.key} name="view:settings-plugins">
    {#if !pluginsState.settled}
      <p class="muted sett-pending" aria-busy="true">…</p>
    {:else if plugins.length === 0}
      {#if !pluginsError}
        <!-- Gated on the list error: a failed read is UNKNOWN, not
             "none installed" — the alert above carries the failure. -->
        <p class="muted" role="status">{S.settings.noPluginsYet}</p>
      {/if}
    {:else}
      <div class="sett-plugins">
        {#each plugins as p (p.manifest.id)}
          {const op = $derived(pluginOp[p.manifest.id])}
          {const comps = $derived((p.manifest.components || []).length)}
          {const metrics = $derived((p.manifest.metrics || []).length)}
          {const tpls = $derived((p.manifest.reportTpls || []).length)}
          <div class={["plugin-row", { "plugin-disabled": !p.enabled }]}>
            <span class="plugin-name">
              <strong>{p.manifest.name || p.manifest.id}</strong>
              <span class="mono muted"> {p.manifest.id} · v{p.manifest.version}</span>
            </span>
            <span class="chip" title={S.settings.metricsContributedTitle}
              >{metrics} {plural(metrics, S.settings.metricWord, S.settings.metricsWord)}</span
            >
            <span class="chip" title={S.settings.reportTplsContributedTitle}
              >{tpls} {plural(tpls, S.settings.templateWord, S.settings.templatesWord)}</span
            >
            <span class="chip" title={S.settings.componentsContributedTitle}
              >{comps} {plural(comps, S.settings.componentWord, S.settings.componentsWord)}</span
            >
            {#if p.error}
              <span class="error-text" title={p.error}>{S.settings.invalid}</span>
            {:else}
              <button
                class={["btn small", { on: p.enabled }]}
                disabled={op === 'busy'}
                aria-pressed={p.enabled}
                onclick={() => togglePlugin(p)}
                title={p.enabled ? S.settings.disablePlugin : S.settings.enablePlugin}
                >{p.enabled ? S.settings.enabled : S.settings.disabled}</button
              >
            {/if}
            {#if op && op !== 'busy'}
              <span class="error-text" title={op}>{S.settings.failed}</span>
            {/if}
            <span class="spacer"></span>
            <button
              class="btn small danger"
              disabled={op === 'busy'}
              title={S.settings.removePluginTitle}
              aria-label={S.settings.removePluginLabel}
              onclick={() => doRemove(p)}
              ><span class="codicon codicon-trash" aria-hidden="true"></span></button
            >
            {#if p.error}
              <p class="plugin-err error-text">{p.error}</p>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
    </LoadBox>
    <p class="muted">
      {S.settings.trustModelNote}
    </p>
  </section>

  <section class="panel">
    <h2>{S.settings.overridesHeading}</h2>
    <div class="row-between">
      <span class="muted">{S.settings.overridesHint}</span>
      <button class="btn" onclick={resetOverrides}>{S.settings.overridesReset}</button>
    </div>
    <SourceEditor
      bind:value={overrides}
      language="css"
      id="css-overrides"
      ariaLabel={S.settings.overridesAria}
      rows={10}
      expandable={false}
    />
  </section>

  <ConfirmDialog bind:this={confirmDlg} />
  <!-- The Build-plugin dialog (w23): its own component owns the flow;
       Escape/outside-click/focus-return ride Dialog.svelte. -->
  <PluginBuildDialog open={buildOpen} onClose={() => (buildOpen = false)} />
</div>

<style>
  /* The export or import's rows: this wrapper is the one scroll area (AssetRunList follows the running row in it). */
  .sett-xfer-list {
    max-height: 16rem;
    overflow-y: auto;
    margin-top: 8px;
  }
  .sett-xfer-list :global(.arl-rows) {
    flex: none;
    overflow: visible;
  }
</style>
