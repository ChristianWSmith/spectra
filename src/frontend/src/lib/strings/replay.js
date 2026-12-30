// strings/replay.js — Replay view chrome (views/Replay.svelte): top bar,
// stage, transport, camera/UI/drops/volume popovers, mini dock, event feed
// and the detail pane.
// Values are plain strings with {arg} placeholders (the catalog contract,
// strings/index.js); the view composes them with S.fill at the call site.
// The four StatusChip detail literals and the feed busy ternary stay
// inline (source-pinned by progress-presentation.dom.mjs).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const replay = {
  // top bar
  closeLabel: 'Close',
  minimizeLabel: 'Minimize',
  theaterModeAria: 'Theater mode',
  theaterModeTitle: 'Theater mode — hide the top bar and controls',

  // no-sidecar empty state + frame-mismatch note
  noReplayData: 'No replay data for this match',
  // A match whose replay data another Spectra version wrote (409 from the sidecar route).
  sidecarFormatVersion: 'This match was recorded by a different version of Spectra.',
  sidecarFormatUpdate: 'Update Spectra to view it.',
  noSidecarNote:
    'This match was imported without position data — run Re-parse on it in\n          the Library, then come back.',
  positionsMissing: 'No position data for this match. Re-parse it in the Library.',
  startFailed: 'This replay could not start. Re-parse the match in the Library.',
  analysisPending: 'Analysis pending: kill credit, drops and visibility are not shown yet.',
  eventDataUnavailable:
    'Chat, sounds and buy-time data are unavailable for this match.',
  eventDataUnavailableNote:
    'Replay event data is missing — Re-parse this match in the Library.',
  goToLibrary: 'Go to Library',
  frameMismatchLead: 'frame count mismatch: stream has',
  frameMismatchMid: ', meta says',

  // loading placeholder (the sound gate's status line)
  preparingSounds: 'Preparing sounds…',

  // stage
  canvasAria: 'Replay canvas',
  exitTheaterLabel: 'Exit theater mode',
  followingRow: 'Following {name}',

  // transport
  transportAria: 'Replay transport',
  frameAria: 'Frame',
  readoutTitle: 'frame {frame}/{frames} · tick {tick}',
  prevRoundLabel: 'Previous round',
  // The back/forward skip amount is LOOP_SECS,
  // read at the call site with S.fill — the same number the loop
  // quick-range button shows, so the two can never disagree.
  seekBackLabel: 'Seek −{n} s',
  pause: 'Pause',
  play: 'Play',
  pauseSpace: 'Pause (Space)',
  playSpace: 'Play (Space)',
  seekFwdLabel: 'Seek +{n} s',
  nextRoundLabel: 'Next round',
  speedTriggerTitle: 'Playback speed (, / .)',
  speedAria: 'Playback speed',
  skipFreezeAria: 'Skip freeze time',
  skipFreezeTitle: 'Skip freeze time — auto-jump the pre-round freeze during playback (X)',
  pauseAtNotesAria: 'Pause at notes',
  pauseAtNotesOnTitle: 'Pause at notes: on — playback stops at each note and shows it',
  pauseAtNotesOffTitle: 'Pause at notes: off — playback passes notes and shows nothing',
  loopRangeAria: 'Loop range',
  loopRangeTitle: 'Loop range (L) — set the from/to times, then turn the loop on',
  loopRangeOnTitle: 'Loop on (L) — click to turn the loop off',
  loopStartTime: 'Loop start time',
  loopStartPlaceholder: 'start',
  loopStopTime: 'Loop stop time',
  loopStopPlaceholder: 'stop',
  toggleLoopTitle: 'Toggle loop (L)',
  loopBtnLabel: 'Loop',
  // The quick-range button: label + tooltip read LOOP_SECS (S.fill at the
  // call site), so the button can never advertise a width it does not arm.
  loop10Label: '±{n} s',
  loop10Title: 'Loop ±{n} s around the playhead',

  // camera / follow / UI overlays / drop markers
  cameraHelpTitle:
    'Smart keeps every player and the bomb on screen — drag or wheel takes over → Free; Free is manual; Follow locks onto a player (1-9, F toggles) — dragging releases.',
  cameraModeAria: 'Camera mode',
  followPlayerAria: 'Follow player',
  followPlayerTitle:
    'The player the camera follows — 1-9, 0 picks one, F toggles follow, dragging releases',
  uiOverlaysAria: 'Overlays and drops',
  uiOverlaysTitle:
    'Overlays and drops — show/hide the score, kill feed, chat, stage indicators and player trails; pick dropped guns, utility or kits (never hides the theater-exit button)',
  overlaysHeadUi: 'UI',
  overlayTrails: 'Player trails',
  overlayTrailsTitle: "Draw each player's trail on the map (off by default)",
  overlayScoreTitle: 'Show the team score and round clock',
  overlayScore: 'Score/timer',
  overlayFeedTitle: 'Show the kill feed',
  overlayFeed: 'Kill feed',
  overlayChatTitle: 'Show the in-game chat',
  overlayChat: 'Chat',
  overlayStageTitle: "Show the stage's status rows (following, loop, map-pack note)",
  overlayStage: 'Stage indicators',
  dropMarkersAria: 'Drop markers',
  dropsLabel: 'Drops',

  // volume popover
  volumeAria: 'Volume',
  volumeTitle: 'Volume — voice, guns, utility, C4, announcer, footsteps and drops',
  volVoiceLabel: 'Voice',
  volVoiceAria: 'Voice volume',
  muteVoice: 'Mute voice',
  unmuteVoice: 'Unmute voice',
  volGunsLabel: 'Guns',
  volGunsAria: 'Guns volume',
  muteGuns: 'Mute guns',
  unmuteGuns: 'Unmute guns',
  volUtilityLabel: 'Utility',
  volUtilityAria: 'Utility volume',
  muteUtility: 'Mute utility',
  unmuteUtility: 'Unmute utility',
  volC4Aria: 'C4 volume',
  muteC4Aria: 'Mute c4',
  muteC4: 'Mute C4',
  unmuteC4: 'Unmute C4',
  volAnnouncerLabel: 'Announcer',
  volAnnouncerAria: 'Announcer volume',
  muteAnnouncer: 'Mute announcer',
  unmuteAnnouncer: 'Unmute announcer',
  volFootstepsLabel: 'Footsteps',
  volFootstepsAria: 'Footsteps volume',
  muteFootsteps: 'Mute footsteps',
  unmuteFootsteps: 'Unmute footsteps',
  volDropsLabel: 'Drops',
  volDropsAria: 'Drops volume',
  muteDrops: 'Mute drops',
  unmuteDrops: 'Unmute drops',

  // voice device error hint
  voiceErrLead: '— install',
  gstPluginsGood: 'gst-plugins-good',
  voiceErrTail: '(GStreamer) if audio fails to start.',

  // snapshot
  snapshotAria: 'Snapshot',
  snapshotTitle: 'Save a PNG snapshot of the current frame (S)',
  dismissSnapshotErrorAria: 'Dismiss snapshot error',
  dismissLabel: 'Dismiss',

  // mini dock
  playheadTitle: 'Playhead',
  miniSmaller: 'Smaller',
  miniLarger: 'Larger',

  filtersLabel: 'Filters',

  openProfile: 'Open {name} profile',
  copied: 'Copied',

  // per-player and per-team voice popovers (the card / team mute buttons
  // open them; fill: name = the player or the team)
  voiceVolumeTitle: 'Voice volume and mute for {name}',
  // per-team show/hide on the radar (TeamColumn's eye button; the aria label
  // stays fixed and aria-pressed carries the hidden state, like the mute button)
  teamHideAria: 'Hide {name} on the radar',
  hideTeamTitle: 'Hide {name} on the radar unless an enemy can see them',
  showTeamTitle: 'Show {name} on the radar',
  voicePopoverAria: 'Voice controls for {name}',
  voiceSliderAria: 'Voice volume for {name}',
  voiceMuteAria: 'Mute {name} voice',
  voiceUnmuteAria: 'Unmute {name} voice',
};
