<script>
  // ExportVideoDialog — the "Export video" settings popup. It edits one
  // export settings object (lib/replay/exportSettings.js) and calls
  // onStart(settings) with a copy when the user presses Start. It NEVER
  // renders or encodes anything itself: the export driver owns that.
  //
  // Export settings are not read from the live replay view. Each open starts
  // from defaultExportSettings({ rounds }): the interval is the whole match
  // (first to last counted round). The interval is a range of ROUNDS; the
  // export host converts it to game ticks (exportSettings roundIntervalTicks).
  //
  // Props:
  //   open      boolean — the dialog is shown while true.
  //   rounds    the replay's round rows (the match's rounds, lib/rounds.js).
  //   onStart   (settings) => void — called with the validated settings copy.
  //   onClose   () => void — Cancel, Escape, or a backdrop click.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import SoundBucketControl from './SoundBucketControl.svelte';
  import * as S from '../strings/index.js';
  import {
    defaultExportSettings,
    validateExportSettings,
    exportRoundNumbers,
    EXPORT_FPS,
    EXPORT_SPEEDS,
    EXPORT_CAMERA_MODES,
    EXPORT_AUDIO_BUCKETS,
  } from '../replay/exportSettings.js';

  let { open = false, rounds = null, onStart = () => {}, onClose = () => {} } = $props();

  let settings = $state(defaultExportSettings());
  let errorKeys = $state([]);

  // Each open resets to the defaults (never to the previous edit or the live
  // view). Reads of rounds are untracked: only the open transition resets.
  $effect.pre(() => {
    if (!open) return;
    untrack(() => {
      settings = defaultExportSettings({ rounds });
      errorKeys = [];
    });
  });

  const roundNumbers = $derived(exportRoundNumbers(rounds));
  const cameraMode = $derived(settings.camera.mode);
  const roundLabel = (n) => S.exportVideo.roundOption.replace('{n}', String(n));

  // Validation codes become catalog messages (deduplicated, in order).
  function messageKeysFor(errors) {
    const keys = [];
    const add = (k) => {
      if (!keys.includes(k)) keys.push(k);
    };
    for (const { field, code } of errors) {
      if (field === 'interval') {
        if (code === 'missing') add('errorIntervalMissing');
        else if (code === 'range') add('errorIntervalRange');
        else add('errorInterval');
      }
      else if (field === 'camera.followSlot') add('errorFollowSlot');
      else if (field === 'fps') add('errorFps');
      else if (field === 'resolution') add('errorResolution');
      else add('errorGeneric');
    }
    return keys;
  }

  function start() {
    const errors = validateExportSettings(settings, { rounds });
    if (errors.length) {
      errorKeys = messageKeysFor(errors);
      return;
    }
    errorKeys = [];
    onStart($state.snapshot(settings));
  }

  // The sound rows are the replay's own SoundBucketControl rows, with the
  // replay's catalog strings, so the labels and the mute titles match the live
  // volume popover. The fader stores 0..1 from its 0..100 position.
  function setVolume(bucket, e) {
    const n = Number(e.currentTarget.value);
    if (!Number.isFinite(n)) return;
    settings.volume[bucket] = Math.min(100, Math.max(0, n)) / 100;
  }

  function toggleMute(bucket) {
    settings.muted[bucket] = !settings.muted[bucket];
  }

  const bucketStrings = {
    voice: {
      label: S.replay.volVoiceLabel,
      rangeAria: S.replay.volVoiceAria,
      muteAria: S.replay.muteVoice,
      muteTitle: S.replay.muteVoice,
      unmuteTitle: S.replay.unmuteVoice,
    },
    guns: {
      label: S.replay.volGunsLabel,
      rangeAria: S.replay.volGunsAria,
      muteAria: S.replay.muteGuns,
      muteTitle: S.replay.muteGuns,
      unmuteTitle: S.replay.unmuteGuns,
    },
    utility: {
      label: S.replay.volUtilityLabel,
      rangeAria: S.replay.volUtilityAria,
      muteAria: S.replay.muteUtility,
      muteTitle: S.replay.muteUtility,
      unmuteTitle: S.replay.unmuteUtility,
    },
    c4: {
      label: 'C4',
      rangeAria: S.replay.volC4Aria,
      muteAria: S.replay.muteC4Aria,
      muteTitle: S.replay.muteC4,
      unmuteTitle: S.replay.unmuteC4,
    },
    announcer: {
      label: S.replay.volAnnouncerLabel,
      rangeAria: S.replay.volAnnouncerAria,
      muteAria: S.replay.muteAnnouncer,
      muteTitle: S.replay.muteAnnouncer,
      unmuteTitle: S.replay.unmuteAnnouncer,
    },
    footsteps: {
      label: S.replay.volFootstepsLabel,
      rangeAria: S.replay.volFootstepsAria,
      muteAria: S.replay.muteFootsteps,
      muteTitle: S.replay.muteFootsteps,
      unmuteTitle: S.replay.unmuteFootsteps,
    },
    drops: {
      label: S.replay.volDropsLabel,
      rangeAria: S.replay.volDropsAria,
      muteAria: S.replay.muteDrops,
      muteTitle: S.replay.muteDrops,
      unmuteTitle: S.replay.unmuteDrops,
    },
  };
  const cameraLabel = { smart: () => S.exportVideo.cameraSmart, free: () => S.exportVideo.cameraFree, follow: () => S.exportVideo.cameraFollow };
  const fpsLabel = { 30: () => S.exportVideo.fps30, 60: () => S.exportVideo.fps60 };
</script>

<Dialog {open} label={S.exportVideo.dialogLabel} panelClass="ev-prompt" {onClose}>
  <div class="ev-body">
    <h2 class="ev-title">{S.exportVideo.dialogTitle}</h2>
    <p class="muted ev-intro">{S.exportVideo.dialogIntro}</p>

    {#if errorKeys.length}
      <div class="ev-errors" role="alert">
        <p class="ev-error-lead">{S.exportVideo.errorPrefix}</p>
        <ul>
          {#each errorKeys as k (k)}
            <li>{S.exportVideo[k]}</li>
          {/each}
        </ul>
      </div>
    {/if}

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionOutput}</legend>
      <label class="ev-row">
        <span>{S.exportVideo.resolutionLabel}</span>
        <select class="input" bind:value={settings.resolution}>
          <option value="720p">{S.exportVideo.resolution720}</option>
          <option value="1080p">{S.exportVideo.resolution1080}</option>
        </select>
      </label>
      <label class="ev-row">
        <span>{S.exportVideo.fpsLabel}</span>
        <select class="input" bind:value={settings.fps}>
          {#each EXPORT_FPS as f (f)}
            <option value={f}>{fpsLabel[f]()}</option>
          {/each}
        </select>
      </label>
    </fieldset>

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionInterval}</legend>
      <p class="muted ev-hint">{S.exportVideo.intervalHint}</p>
      <label class="ev-row">
        <span>{S.exportVideo.intervalStartLabel}</span>
        <select class="input" bind:value={settings.interval.startRound}>
          {#each roundNumbers as n (n)}
            <option value={n}>{roundLabel(n)}</option>
          {/each}
        </select>
      </label>
      <label class="ev-row">
        <span>{S.exportVideo.intervalEndLabel}</span>
        <select class="input" bind:value={settings.interval.endRound}>
          {#each roundNumbers as n (n)}
            <option value={n}>{roundLabel(n)}</option>
          {/each}
        </select>
      </label>
    </fieldset>

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionPlayback}</legend>
      <label class="ev-row">
        <span>{S.exportVideo.speedLabel}</span>
        <select class="input" bind:value={settings.speed}>
          {#each EXPORT_SPEEDS as s (s)}
            <option value={s}>{s}×</option>
          {/each}
        </select>
      </label>
      <label class="ev-check">
        <input type="checkbox" bind:checked={settings.skipFreeze} />
        <span>{S.exportVideo.skipFreezeLabel}</span>
      </label>
      <p class="muted ev-hint">{S.exportVideo.skipFreezeHint}</p>
      <label class="ev-check">
        <input type="checkbox" bind:checked={settings.playerCards} />
        <span>{S.exportVideo.playerCardsLabel}</span>
      </label>
      <p class="muted ev-hint">{S.exportVideo.playerCardsHint}</p>
    </fieldset>

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionCamera}</legend>
      <label class="ev-row">
        <span>{S.exportVideo.cameraLabel}</span>
        <select class="input" bind:value={settings.camera.mode}>
          {#each EXPORT_CAMERA_MODES as m (m)}
            <option value={m}>{cameraLabel[m]()}</option>
          {/each}
        </select>
      </label>
      {#if cameraMode === 'follow'}
        <label class="ev-row">
          <span>{S.exportVideo.followSlotLabel}</span>
          <input class="input mono" type="number" min="0" max="9" step="1" bind:value={settings.camera.followSlot} />
        </label>
      {/if}
    </fieldset>

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionOverlays}</legend>
      <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.score} /><span>{S.exportVideo.overlayScore}</span></label>
      <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.feed} /><span>{S.exportVideo.overlayFeed}</span></label>
      <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.chat} /><span>{S.exportVideo.overlayChat}</span></label>
      <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.trails} /><span>{S.exportVideo.overlayTrails}</span></label>
    </fieldset>

    <fieldset class="ev-group">
      <legend>{S.exportVideo.sectionAudio}</legend>
      <label class="ev-row">
        <span>{S.exportVideo.audioSpatialLabel}</span>
        <select class="input" bind:value={settings.spatialAudio}>
          <option value="off">{S.exportVideo.spatialOff}</option>
          <option value="attenuated">{S.exportVideo.spatialAttenuated}</option>
        </select>
      </label>
      {#each EXPORT_AUDIO_BUCKETS as b (b)}
        <SoundBucketControl
          id={`ev-vol-${b}`}
          label={bucketStrings[b].label}
          value={Math.round(settings.volume[b] * 100)}
          muted={settings.muted[b]}
          rangeAria={bucketStrings[b].rangeAria}
          muteAria={bucketStrings[b].muteAria}
          muteTitle={bucketStrings[b].muteTitle}
          unmuteTitle={bucketStrings[b].unmuteTitle}
          onInput={(e) => setVolume(b, e)}
          onToggleMute={() => toggleMute(b)}
        />
      {/each}
    </fieldset>

    <div class="toolbar ev-actions">
      <span class="spacer"></span>
      <button class="btn" onclick={onClose}>{S.exportVideo.cancel}</button>
      <button class="btn primary" onclick={start}>{S.exportVideo.start}</button>
    </div>
  </div>
</Dialog>

<style>
  /* The panel element belongs to Dialog.svelte, so the dialog's size reaches
     it through a global selector (ev- = ExportVideoDialog). */
  :global(.dlg-panel.ev-prompt) {
    width: min(560px, 94vw);
    max-height: 88vh;
    overflow-y: auto;
    padding: 18px 20px;
  }
  .ev-title {
    margin: 0 0 6px;
    font-size: 1.1em;
  }
  .ev-intro,
  .ev-hint {
    margin: 4px 0 8px;
    line-height: 1.45;
  }
  .ev-group {
    margin: 12px 0 0;
    padding: 8px 10px 10px;
    border: 1px solid var(--border, #333);
    border-radius: 6px;
  }
  .ev-group legend {
    padding: 0 4px;
    font-weight: 600;
  }
  .ev-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin: 6px 0;
  }
  .ev-check {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 6px 0;
  }
  .ev-errors {
    margin: 10px 0 0;
    padding: 8px 10px;
    border-radius: 6px;
    border: 1px solid var(--warn, #b8860b);
  }
  .ev-error-lead {
    margin: 0 0 4px;
    font-weight: 600;
  }
  .ev-errors ul {
    margin: 0;
    padding-left: 18px;
  }
  .ev-actions {
    margin-top: 16px;
  }
  .ev-actions .spacer {
    flex: 1;
  }
</style>
