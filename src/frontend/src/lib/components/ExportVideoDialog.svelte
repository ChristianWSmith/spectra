<script>
  // ExportVideoDialog — the "Export video" settings popup. It edits one
  // export settings object (lib/replay/exportSettings.js) and calls
  // onStart(settings) with a copy when the user presses Export. It NEVER
  // renders or encodes anything itself: the export driver owns that.
  //
  // Export settings are not read from the live replay view. Each open starts
  // from defaultExportSettings({ rounds, players }): the interval is the whole
  // match (first to last counted round), every team is shown, and the voice
  // levels are the defaults. The export always renders the smart camera.
  //
  // The popup is tabbed (SubTabs, the app's second-level tab strip):
  //   General  Interval, Playback, Notes (the callouts at each note's moment)
  //   Video    Output, On-screen layers (score, feed, chat, trails, player
  //            cards, drops, team visibility)
  //   Audio    Sound (spatial audio, the sound buckets), Team voice, Player voice
  // All three panels stay mounted (hidden attribute), so each open resets the
  // whole form at once and the tabs only change what is shown.
  //
  // Props:
  //   open      boolean — the dialog is shown while true.
  //   rounds    the replay's round rows (the match's rounds, lib/rounds.js).
  //   roster    [{ steamId, name, team: 'ct' | 't' | null, color }] — the match's players
  //             (color: the raw card colour, orders the player voice rows).
  //   teamNames { ct, t } — the live team names (the card column headers).
  //   onStart   (settings) => void — called with the validated settings copy.
  //   remembered  the stored export preference (decoded), or null: applied on each open.
  //   onRemember  (choice) => void — the export-only choices the user made, saved on Export.
  //   onClose   () => void — the X button, Escape, or a backdrop click.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import SoundBucketControl from './SoundBucketControl.svelte';
  import SubTabs from './SubTabs.svelte';
  import InfoPopover from './InfoPopover.svelte';
  import * as S from '../strings/index.js';
  import {
    defaultExportSettings,
    validateExportSettings,
    exportRoundNumbers,
    EXPORT_FPS,
    EXPORT_RESOLUTIONS,
    EXPORT_RESOLUTION_LABEL_KEYS,
    EXPORT_BITRATES,
    bitrateMbps,
    EXPORT_ENCODER_QUALITIES,
    EXPORT_SPEEDS,
    EXPORT_AUDIO_BUCKETS,
    EXPORT_DROP_KINDS,
    EXPORT_TEAMS,
    playerVoiceMuted,
    hiddenTeamOf,
    setHiddenTeam,
    applyRememberedExportSettings,
    rememberedExportSettings,
    EXPORT_NOTE_SECONDS,
    exportLengthEstimate,
  } from '../replay/exportSettings.js';
  import { fmtDuration } from '../fmt.js';
  import { colorRankOf } from '../replay/playercolor.js';
  import { probeExportCapability, effectiveExportChoice, SIZE_KEYS } from '../replay/exportCapability.js';
  import { tileDetailNote } from '../services.js';

  let {
    open = false,
    rounds = null,
    roster = [],
    teamNames = { ct: 'CT', t: 'T' },
    onStart = () => {},
    onClose = () => {},
    remembered = null,
    onRemember = () => {},
    mapName = '', // the replay's map: its radar tiles' detail decides the export note
    notes = [], // the match's notes (records with tick), for the length estimate
    tickRate = 0, // the match's tick rate and last tick: the round interval's span
    lastTick = 0,
  } = $props();

  let settings = $state(defaultExportSettings());
  let errorKeys = $state([]);
  let tab = $state('general');
  // The detail the replay's map is drawn in, when the chosen resolution is finer ('' = no note).
  let softKey = $state('');
  // What this web view can encode at the bitrate and quality in force: null while the
  // answer is pending or unavailable (then nothing is disabled), else { known, table }.
  let capability = $state(null);
  let probedKey = '';
  let probeSeq = 0;
  // Asked once per opening, and again only when the bitrate or the encoder quality
  // changes (both change the config the export would start with).
  $effect(() => {
    const key = open ? `${settings.bitrate}|${settings.encoderQuality}` : '';
    if (key === probedKey) return;
    probedKey = key;
    const seq = ++probeSeq;
    capability = null;
    if (!key) return;
    probeExportCapability($state.snapshot(settings)).then((answer) => {
      if (seq === probeSeq) capability = answer;
    });
  });
  const table = $derived(capability && capability.known ? capability.table : null);
  // The size and rate the window shows and exports: the choice, or the nearest supported one.
  // The stored choice in settings is not changed by this.
  const effective = $derived(table ? effectiveExportChoice(table, settings.resolution, settings.fps) : null);
  const shownResolution = $derived(effective ? effective.resolution : settings.resolution);
  const shownFps = $derived(effective ? effective.fps : settings.fps);
  const shownSettings = $derived({ ...settings, resolution: shownResolution, fps: shownFps });
  const sizeOn = (r) => !table || EXPORT_FPS.some((f) => table[r][f]);
  const fpsOn = (f) => !table || table[shownResolution][f];
  const sizesGreyed = $derived(SIZE_KEYS.some((r) => !sizeOn(r)));
  const fpsGreyed = $derived(EXPORT_FPS.some((f) => !fpsOn(f)));
  const nothingSupported = $derived(table !== null && effective === null);
  // A read per change of the map or the resolution; a late answer for an old pair is dropped.
  $effect(() => {
    const map = mapName;
    const res = shownResolution;
    if (!open || !map) {
      softKey = '';
      return;
    }
    let live = true;
    tileDetailNote(map, res)
      .then((key) => {
        if (live) softKey = key || '';
      })
      .catch(() => {
        if (live) softKey = '';
      });
    return () => {
      live = false;
    };
  });

  // Each open resets to the defaults (never to the previous edit or the live
  // view). Reads of rounds and roster are untracked: only the open transition resets.
  $effect.pre(() => {
    if (!open) return;
    untrack(() => {
      const defaults = defaultExportSettings({ rounds, players: roster });
      settings = remembered ? applyRememberedExportSettings(remembered, defaults) : defaults;
      errorKeys = [];
      tab = 'general';
    });
  });

  const roundNumbers = $derived(exportRoundNumbers(rounds));
  // The length the settings make, the holds included (the export's own plan: exportPlan.js).
  const lengthEstimate = $derived(exportLengthEstimate(settings, { rounds, notes, tickRate, lastTick }));
  const roundLabel = (n) => S.exportVideo.roundOption.replace('{n}', String(n));
  const tabItems = $derived([
    { id: 'general', label: S.exportVideo.tabGeneral },
    { id: 'video', label: S.exportVideo.tabVideo },
    { id: 'audio', label: S.exportVideo.tabAudio },
  ]);

  // Team order for the voice and visibility rows: CT, then T.
  const teamLabel = (team) => (team === 'ct' ? teamNames.ct : teamNames.t);
  // Player voice rows: one list per team (CT first), each in the card column
  // order the live view uses (colour rank, an unknown colour last, roster order
  // on ties: cardmodel.js cardSlotsFor). A player in neither column has no row.
  const cardRank = (r) => colorRankOf(r.color) ?? Infinity;
  const playersByTeam = $derived(
    EXPORT_TEAMS.map((t) => ({
      team: t,
      players: roster
        .map((r, i) => ({ r, i }))
        .filter(({ r }) => r.team === t)
        .sort((a, b) => {
          const ra = cardRank(a.r);
          const rb = cardRank(b.r);
          if (ra !== rb) return ra < rb ? -1 : 1;
          return a.i - b.i;
        })
        .map(({ r }) => r),
    })),
  );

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
      else if (field === 'fps') add('errorFps');
      else if (field === 'resolution') add('errorResolution');
      else if (field === 'bitrate') add('errorBitrate');
      else add('errorGeneric');
    }
    return keys;
  }

  function start() {
    if (nothingSupported) return;
    const errors = validateExportSettings(settings, { rounds, players: roster });
    if (errors.length) {
      errorKeys = messageKeysFor(errors);
      return;
    }
    errorKeys = [];
    // The user's own choices are remembered (not the size the probe forces for this window).
    onRemember(rememberedExportSettings($state.snapshot(settings)));
    // The export gets the size and rate the window shows (the nearest supported one when the choice is not).
    const payload = $state.snapshot(settings);
    if (effective) {
      payload.resolution = effective.resolution;
      payload.fps = effective.fps;
    }
    onStart(payload);
  }

  // A fader stores 0..1 from its 0..100 position.
  function levelFrom(e) {
    const n = Number(e.currentTarget.value);
    if (!Number.isFinite(n)) return null;
    return Math.min(100, Math.max(0, n)) / 100;
  }
  function setVolume(bucket, e) {
    const v = levelFrom(e);
    if (v !== null) settings.volume[bucket] = v;
  }
  function toggleMute(bucket) {
    settings.muted[bucket] = !settings.muted[bucket];
  }
  function setEntryLevel(entry, e) {
    const v = levelFrom(e);
    if (v !== null) entry.level = v;
  }
  function toggleEntryMute(entry) {
    entry.muted = !entry.muted;
  }

  // The sound rows are the replay's own SoundBucketControl rows, with the
  // replay's catalog strings, so the labels and the mute titles match the live
  // volume popover.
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
  // The drop layers' labels (the live drop popover's names).
  const dropLabel = { guns: () => S.exportVideo.dropGuns, util: () => S.exportVideo.dropUtil, kits: () => S.exportVideo.dropKits };
  const fpsLabel = { 30: () => S.exportVideo.fps30, 60: () => S.exportVideo.fps60, 90: () => S.exportVideo.fps90 };
  // The resolution labels, in EXPORT_RESOLUTIONS order (the selector's order).
  const resolutionLabel = Object.fromEntries(Object.entries(EXPORT_RESOLUTION_LABEL_KEYS).map(([k, name]) => [k, () => S.exportVideo[name]]));
  const bitrateName = { low: () => S.exportVideo.bitrateLow, standard: () => S.exportVideo.bitrateStandard, high: () => S.exportVideo.bitrateHigh };
  const encoderQualityName = { best: () => S.exportVideo.encoderQualityBest, faster: () => S.exportVideo.encoderQualityFaster };
  // The voice rows reuse the live voice popover's strings (VoicePopover).
  const voiceAria = (name) => S.fill(S.replay.voiceSliderAria, { name });
  const voiceMuteAria = (name) => S.fill(S.replay.voiceMuteAria, { name });
  const voiceUnmuteAria = (name) => S.fill(S.replay.voiceUnmuteAria, { name });
</script>

<Dialog {open} label={S.exportVideo.dialogLabel} panelClass="ev-prompt" {onClose}>
  <div class="ev-body">
    <div class="ev-head">
      <h2 class="ev-title">{S.exportVideo.dialogTitle}</h2>
      <button class="btn small ghost ev-close" aria-label={S.exportVideo.close} title={S.exportVideo.close} onclick={onClose}
        ><span class="codicon codicon-close" aria-hidden="true"></span></button
      >
    </div>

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

    <SubTabs items={tabItems} selected={tab} label={S.exportVideo.tabsLabel} onselect={(id) => (tab = id)} />

    <div role="tabpanel" aria-label={S.exportVideo.tabGeneral} hidden={tab !== 'general'}>
      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionInterval}</legend>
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
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.skipFreezeLabel}</span>
          </span>
          <div class="sett-seg" role="group" aria-label={S.exportVideo.skipFreezeLabel}>
            <button
              class={["btn", { primary: settings.skipFreeze === true }]}
              aria-pressed={settings.skipFreeze === true}
              onclick={() => (settings.skipFreeze = true)}>{S.settings.spatialOn}</button
            >
            <button
              class={["btn", { primary: settings.skipFreeze !== true }]}
              aria-pressed={settings.skipFreeze !== true}
              onclick={() => (settings.skipFreeze = false)}>{S.settings.spatialOff}</button
            >
          </div>
        </div>
      </fieldset>

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionNotes}</legend>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.notesLabel}</span>
          </span>
          <div class="sett-seg" role="group" aria-label={S.exportVideo.notesLabel}>
            <button
              class={["btn", { primary: settings.notes.include !== true }]}
              aria-pressed={settings.notes.include !== true}
              onclick={() => (settings.notes.include = false)}>{S.exportVideo.notesExclude}</button
            >
            <button
              class={["btn", { primary: settings.notes.include === true }]}
              aria-pressed={settings.notes.include === true}
              onclick={() => (settings.notes.include = true)}>{S.exportVideo.notesInclude}</button
            >
          </div>
        </div>
        {#if settings.notes.include === true}
          <label class="ev-row">
            <span>{S.exportVideo.notesSecondsLabel}</span>
            <select class="input" bind:value={settings.notes.seconds}>
              {#each EXPORT_NOTE_SECONDS as n (n)}
                <option value={n}>{S.fill(S.exportVideo.notesSecondsOption, { n })}</option>
              {/each}
            </select>
          </label>
        {/if}
        <p class="muted">{S.exportVideo.notesHint}</p>
      </fieldset>

      {#if lengthEstimate}
        <p class="muted">
          {S.fill(S.exportVideo.lengthLine, { total: fmtDuration(lengthEstimate.videoSec) })}{#if settings.notes.include === true},
            {S.fill(S.exportVideo.lengthHeldLine, { held: fmtDuration(lengthEstimate.heldSec), n: lengthEstimate.noteCount })}{/if}
        </p>
      {/if}
    </div>

    <div role="tabpanel" aria-label={S.exportVideo.tabVideo} hidden={tab !== 'video'}>
      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionOutput}</legend>
        <label class="ev-row">
          <span>{S.exportVideo.resolutionLabel}</span>
          <select class="input" bind:value={() => shownResolution, (v) => (settings.resolution = v)}>
            {#each Object.keys(EXPORT_RESOLUTIONS) as r (r)}
              <option value={r} disabled={!sizeOn(r)}>{resolutionLabel[r]()}</option>
            {/each}
          </select>
        </label>
        {#if sizesGreyed}
          <p class="muted ev-note" role="status">{S.exportVideo.resolutionUnsupported}</p>
        {/if}
        {#if softKey}
          <p class="muted ev-note" role="status">{S.fill(S.exportVideo.mapSoftNote, { label: resolutionLabel[softKey]() })}</p>
        {/if}
        <label class="ev-row">
          <span>{S.exportVideo.fpsLabel}</span>
          <select class="input" bind:value={() => shownFps, (v) => (settings.fps = v)}>
            {#each EXPORT_FPS as f (f)}
              <option value={f} disabled={!fpsOn(f)}>{fpsLabel[f]()}</option>
            {/each}
          </select>
        </label>
        {#if fpsGreyed}
          <p class="muted ev-note" role="status">{S.exportVideo.fpsUnsupported}</p>
        {/if}
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.bitrateLabel}</span>
            <InfoPopover name={S.exportVideo.bitrateLabel} text={S.exportVideo.bitrateHint} />
          </span>
          <select class="input" aria-label={S.exportVideo.bitrateLabel} bind:value={settings.bitrate}>
            {#each EXPORT_BITRATES as b (b)}
              <option value={b}>{bitrateName[b]()} · {bitrateMbps(shownSettings, b)} Mbps</option>
            {/each}
          </select>
        </div>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.encoderQualityLabel}</span>
            <InfoPopover name={S.exportVideo.encoderQualityLabel} text={S.exportVideo.encoderQualityHint} />
          </span>
          <select class="input" aria-label={S.exportVideo.encoderQualityLabel} bind:value={settings.encoderQuality}>
            {#each EXPORT_ENCODER_QUALITIES as q (q)}
              <option value={q}>{encoderQualityName[q]()}</option>
            {/each}
          </select>
        </div>
      </fieldset>

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionOverlays}</legend>
        <label class="ev-check"><input type="checkbox" bind:checked={settings.playerCards} /><span>{S.exportVideo.playerCardsLabel}</span></label>
        <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.score} /><span>{S.exportVideo.overlayScore}</span></label>
        <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.feed} /><span>{S.exportVideo.overlayFeed}</span></label>
        <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.chat} /><span>{S.exportVideo.overlayChat}</span></label>
        <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.trails} /><span>{S.exportVideo.overlayTrails}</span></label>
        {#each EXPORT_DROP_KINDS as k (k)}
          <label class="ev-check"><input type="checkbox" bind:checked={settings.overlays.drops[k]} /><span>{dropLabel[k]()}</span></label>
        {/each}
      </fieldset>

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionVisibility}</legend>
        <div class="sett-seg ev-seg-stack" role="group" aria-label={S.exportVideo.sectionVisibility}>
          <button
            class={["btn", { primary: hiddenTeamOf(settings) === null }]}
            aria-pressed={hiddenTeamOf(settings) === null}
            onclick={() => (settings.visibility = setHiddenTeam(settings.visibility, null))}>{S.exportVideo.showBothTeams}</button
          >
          {#each EXPORT_TEAMS as t (t)}
            <button
              class={["btn", { primary: hiddenTeamOf(settings) === t }]}
              aria-pressed={hiddenTeamOf(settings) === t}
              onclick={() => (settings.visibility = setHiddenTeam(settings.visibility, t))}>{S.fill(S.exportVideo.teamHideLabel, { name: teamLabel(t) })}</button
            >
          {/each}
        </div>
      </fieldset>
    </div>

    <div role="tabpanel" aria-label={S.exportVideo.tabAudio} hidden={tab !== 'audio'}>
      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionAudio}</legend>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.settings.spatialAudioLabel}</span>
            <InfoPopover name={S.settings.spatialAudioLabel} text={S.settings.spatialAudioHint} />
          </span>
          <div class="sett-seg" role="group" aria-label={S.settings.spatialAudioLabel}>
            <button
              class={["btn", { primary: settings.spatialAudio === 'attenuated' }]}
              aria-pressed={settings.spatialAudio === 'attenuated'}
              onclick={() => (settings.spatialAudio = 'attenuated')}>{S.settings.spatialOn}</button
            >
            <button
              class={["btn", { primary: settings.spatialAudio !== 'attenuated' }]}
              aria-pressed={settings.spatialAudio !== 'attenuated'}
              onclick={() => (settings.spatialAudio = 'off')}>{S.settings.spatialOff}</button
            >
          </div>
        </div>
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

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionTeamVoice}</legend>
        {#each EXPORT_TEAMS as t (t)}
          {const entry = $derived(settings.voice.teams[t])}
          <SoundBucketControl
            id={`ev-team-${t}`}
            label={teamLabel(t)}
            value={Math.round(entry.level * 100)}
            muted={entry.muted}
            rangeAria={voiceAria(teamLabel(t))}
            muteAria={voiceMuteAria(teamLabel(t))}
            muteTitle={voiceMuteAria(teamLabel(t))}
            unmuteTitle={voiceUnmuteAria(teamLabel(t))}
            onInput={(e) => setEntryLevel(entry, e)}
            onToggleMute={() => toggleEntryMute(entry)}
          />
        {/each}
      </fieldset>

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionPlayerVoice}</legend>
        {#each playersByTeam as group (group.team)}
          <div role="group" aria-label={teamLabel(group.team)}>
            <p class="ev-sublabel">{teamLabel(group.team)}</p>
            {#each group.players as r (r.steamId)}
              {#if settings.voice.players[r.steamId]}
                {const entry = $derived(settings.voice.players[r.steamId])}
                <SoundBucketControl
                  id={`ev-player-${r.steamId}`}
                  label={r.name}
                  value={Math.round(entry.level * 100)}
                  muted={playerVoiceMuted(settings, r.steamId, group.team)}
                  rangeAria={voiceAria(r.name)}
                  muteAria={voiceMuteAria(r.name)}
                  muteTitle={voiceMuteAria(r.name)}
                  unmuteTitle={voiceUnmuteAria(r.name)}
                  onInput={(e) => setEntryLevel(entry, e)}
                  onToggleMute={() => toggleEntryMute(entry)}
                />
              {/if}
            {/each}
          </div>
        {/each}
      </fieldset>
    </div>

    {#if nothingSupported}
      <p class="muted ev-note" role="status">{S.exportVideo.noneSupported}</p>
    {/if}
    <div class="toolbar ev-actions">
      <span class="spacer"></span>
      <button class="btn primary" disabled={nothingSupported} onclick={start}><span class="codicon codicon-export" aria-hidden="true"></span> {S.exportVideo.start}</button>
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
  .ev-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 8px;
  }
  .ev-title {
    margin: 0 0 6px;
    font-size: 1.1em;
  }
  .ev-close {
    margin-left: auto;
  }
  .ev-sublabel {
    margin: 10px 0 2px;
    font-weight: 600;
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
  .ev-seg-stack {
    flex-direction: column;
    align-items: stretch;
    margin: 6px 0;
  }
  .ev-seg-stack .btn {
    width: 100%;
    text-align: left;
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
