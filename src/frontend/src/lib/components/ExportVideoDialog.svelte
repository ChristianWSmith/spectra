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
  //   General  Interval, Playback, Quality (radar backdrop, map edge trim, rounded
  //            map edges, high-quality map scaling)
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
    EXPORT_SPEEDS,
    EXPORT_AUDIO_BUCKETS,
    EXPORT_DROP_KINDS,
    EXPORT_TEAMS,
    playerVoiceMuted,
  } from '../replay/exportSettings.js';
  import { colorRankOf } from '../replay/playercolor.js';

  let {
    open = false,
    rounds = null,
    roster = [],
    teamNames = { ct: 'CT', t: 'T' },
    onStart = () => {},
    onClose = () => {},
  } = $props();

  let settings = $state(defaultExportSettings());
  let errorKeys = $state([]);
  let tab = $state('general');

  // Each open resets to the defaults (never to the previous edit or the live
  // view). Reads of rounds and roster are untracked: only the open transition resets.
  $effect.pre(() => {
    if (!open) return;
    untrack(() => {
      settings = defaultExportSettings({ rounds, players: roster });
      errorKeys = [];
      tab = 'general';
    });
  });

  const roundNumbers = $derived(exportRoundNumbers(rounds));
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
      else add('errorGeneric');
    }
    return keys;
  }

  function start() {
    const errors = validateExportSettings(settings, { rounds, players: roster });
    if (errors.length) {
      errorKeys = messageKeysFor(errors);
      return;
    }
    errorKeys = [];
    onStart($state.snapshot(settings));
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
  const fpsLabel = { 30: () => S.exportVideo.fps30, 60: () => S.exportVideo.fps60 };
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
        <label class="ev-check">
          <input type="checkbox" bind:checked={settings.skipFreeze} />
          <span>{S.exportVideo.skipFreezeLabel}</span>
        </label>
      </fieldset>

      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionQuality}</legend>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.qualityBackdropLabel}</span>
            <InfoPopover name={S.exportVideo.qualityBackdropLabel} text={S.exportVideo.qualityBackdropHint} />
          </span>
          <div class="sett-seg" role="group" aria-label={S.exportVideo.qualityBackdropLabel}>
            <button
              class="btn"
              class:primary={settings.quality.backdrop === true}
              aria-pressed={settings.quality.backdrop === true}
              onclick={() => (settings.quality.backdrop = true)}>{S.exportVideo.qualityOn}</button
            >
            <button
              class="btn"
              class:primary={settings.quality.backdrop !== true}
              aria-pressed={settings.quality.backdrop !== true}
              onclick={() => (settings.quality.backdrop = false)}>{S.exportVideo.qualityOff}</button
            >
          </div>
        </div>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.qualityEdgeTrimLabel}</span>
            <InfoPopover name={S.exportVideo.qualityEdgeTrimLabel} text={S.exportVideo.qualityEdgeTrimHint} />
          </span>
          <select class="input" aria-label={S.exportVideo.qualityEdgeTrimLabel} bind:value={settings.quality.edgeTrim}>
            <option value="off">{S.exportVideo.qualityEdgeTrimOff}</option>
            <option value="standard">{S.exportVideo.qualityEdgeTrimStandard}</option>
            <option value="wide">{S.exportVideo.qualityEdgeTrimWide}</option>
          </select>
        </div>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.qualityRoundEdgesLabel}</span>
            <InfoPopover name={S.exportVideo.qualityRoundEdgesLabel} text={S.exportVideo.qualityRoundEdgesHint} />
          </span>
          <div class="sett-seg" role="group" aria-label={S.exportVideo.qualityRoundEdgesLabel}>
            <button
              class="btn"
              class:primary={settings.quality.roundEdges === true}
              aria-pressed={settings.quality.roundEdges === true}
              onclick={() => (settings.quality.roundEdges = true)}>{S.exportVideo.qualityOn}</button
            >
            <button
              class="btn"
              class:primary={settings.quality.roundEdges !== true}
              aria-pressed={settings.quality.roundEdges !== true}
              onclick={() => (settings.quality.roundEdges = false)}>{S.exportVideo.qualityOff}</button
            >
          </div>
        </div>
        <div class="ev-row">
          <span class="sett-row-head">
            <span class="muted">{S.exportVideo.qualityHighScalingLabel}</span>
            <InfoPopover name={S.exportVideo.qualityHighScalingLabel} text={S.exportVideo.qualityHighScalingHint} />
          </span>
          <div class="sett-seg" role="group" aria-label={S.exportVideo.qualityHighScalingLabel}>
            <button
              class="btn"
              class:primary={settings.quality.highQualityScaling === true}
              aria-pressed={settings.quality.highQualityScaling === true}
              onclick={() => (settings.quality.highQualityScaling = true)}>{S.exportVideo.qualityOn}</button
            >
            <button
              class="btn"
              class:primary={settings.quality.highQualityScaling !== true}
              aria-pressed={settings.quality.highQualityScaling !== true}
              onclick={() => (settings.quality.highQualityScaling = false)}>{S.exportVideo.qualityOff}</button
            >
          </div>
        </div>
      </fieldset>
    </div>

    <div role="tabpanel" aria-label={S.exportVideo.tabVideo} hidden={tab !== 'video'}>
      <fieldset class="ev-group">
        <legend>{S.exportVideo.sectionOutput}</legend>
        <label class="ev-row">
          <span>{S.exportVideo.resolutionLabel}</span>
          <select class="input" bind:value={settings.resolution}>
            <option value="480p">{S.exportVideo.resolution480}</option>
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
        {#each EXPORT_TEAMS as t (t)}
          <label class="ev-check">
            <input type="checkbox" bind:checked={settings.visibility.teams[t]} />
            <span>{S.fill(S.exportVideo.teamShownLabel, { name: teamLabel(t) })}</span>
          </label>
        {/each}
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
              class="btn"
              class:primary={settings.spatialAudio === 'attenuated'}
              aria-pressed={settings.spatialAudio === 'attenuated'}
              onclick={() => (settings.spatialAudio = 'attenuated')}>{S.settings.spatialOn}</button
            >
            <button
              class="btn"
              class:primary={settings.spatialAudio !== 'attenuated'}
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
          {@const entry = settings.voice.teams[t]}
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
                {@const entry = settings.voice.players[r.steamId]}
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

    <div class="toolbar ev-actions">
      <span class="spacer"></span>
      <button class="btn primary" onclick={start}><span class="codicon codicon-export" aria-hidden="true"></span> {S.exportVideo.start}</button>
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
  .ev-hint {
    margin: 4px 0 8px;
    line-height: 1.45;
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
