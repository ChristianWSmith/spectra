// strings/export.js — the "Export video" dialog and its replay button
// (components/ExportVideoDialog.svelte, views/Replay.svelte transport).
// Values are plain strings with {arg} placeholders (strings/index.js contract).
// Field labels name the replay control each setting mirrors, so the user reads
// the same vocabulary as the live view.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const exportVideo = {
  buttonAria: 'Export video',
  buttonTitle: 'Export video — render this replay to an MP4 (H.264) file in the background',

  dialogLabel: 'Export video',
  dialogTitle: 'Export video',
  close: 'Close',
  tabsLabel: 'Export settings sections',
  tabGeneral: 'General',
  tabVideo: 'Video',
  tabAudio: 'Audio',

  sectionOutput: 'Output',
  resolutionLabel: 'Resolution',
  resolutionSd: 'SD (720x480)',
  resolutionHd: 'HD (1280x720)',
  resolutionFhd: 'FHD (1920x1080)',
  resolutionQhd: 'QHD (2560x1440)',
  resolutionUhd4k: '4K UHD (3840x2160)',
  // The export note when the map's tiles are coarser than the chosen resolution (ExportVideoDialog).
  mapSoftNote: 'The map is rendered in {label}; it may look soft when zoomed in. Render it at a higher resolution under CS2 data in Settings.',
  // Shown under the Resolution select when a size is greyed out (the probe's answer, ExportVideoDialog).
  resolutionUnsupported: "Greyed-out sizes are not supported by this PC's video encoder.",
  fpsLabel: 'Frame rate',
  fps30: '30 fps',
  fps60: '60 fps',
  fps90: '90 fps',
  // Shown under the Frame rate select when a rate is greyed out at the chosen size.
  fpsUnsupported: 'Greyed-out frame rates are not supported at this size.',
  bitrateLabel: 'Bitrate',
  bitrateLow: 'Low (half)',
  bitrateStandard: 'Standard',
  bitrateHigh: 'High (double)',
  bitrateHint: 'The bitrate is the target size of the video stream: more bits mean more detail and a larger file. It does not change how the encoder works.',
  encoderQualityLabel: 'Encoder quality',
  encoderQualityBest: 'Best',
  encoderQualityFaster: 'Faster',
  encoderQualityHint: 'Best takes longer to make the file and keeps more detail. Faster uses the encoder\'s realtime mode: it finishes sooner and, at the same bitrate, may keep less detail.',

  sectionInterval: 'Interval',
  intervalStartLabel: 'Start round',
  intervalEndLabel: 'End round',
  roundOption: 'Round {n}',

  sectionPlayback: 'Playback',
  speedLabel: 'Playback speed',
  skipFreezeLabel: 'Skip freeze time',

  sectionNotes: 'Notes',
  notesLabel: 'Notes',
  notesExclude: 'Leave out',
  notesInclude: 'Show as callouts',
  notesSecondsLabel: 'Each note holds for',
  notesSecondsOption: '{n} s',
  notesHint: 'At each note the replay stops and shows its text, marks and pictures.',
  lengthLine: 'Video about {total}',
  lengthHeldLine: '{held} of it held on {n} notes',


  sectionOverlays: 'On-screen layers',
  overlayScore: 'Score and timer',
  overlayFeed: 'Kill feed',
  overlayChat: 'Chat',
  overlayTrails: 'Player trails',
  playerCardsLabel: 'Player cards',
  dropGuns: 'Guns',
  dropUtil: 'Utility',
  dropKits: 'Kits',
  sectionVisibility: 'Team visibility',
  showBothTeams: 'Show Both Teams',
  teamHideLabel: 'Hide {name}',

  sectionAudio: 'Sound',
  sectionTeamVoice: 'Team voice',
  sectionPlayerVoice: 'Player voice',

  start: 'Export',
  // Shown in the replay view while an export start waits for the analysis to settle.
  analysisWaiting: 'Waiting for the replay analysis to finish. The export starts after it.',

  errorPrefix: 'Fix these before starting:',
  errorInterval: 'Choose an end round that is not before the start round.',
  errorIntervalMissing: 'Choose a start round and an end round.',
  errorIntervalRange: 'Choose rounds that belong to this match.',
  errorFps: 'Choose 30, 60 or 90 fps.',
  errorBitrate: 'Choose a bitrate.',
  errorResolution: 'Choose a resolution from the list.',
  errorGeneric: 'Some export settings are not valid.',
  // Shown above Export, which is disabled, when this PC's video encoder supports no size and rate.
  noneSupported: "This PC's video encoder cannot export at any size.",

  // The export window's panel (components/ExportProgress.svelte). The main window shows none.
  jobRegionLabel: 'Video export progress',
  jobStarting: 'Starting the export…',
  // Shown while the export waits for a free budget token (another export is rendering).
  jobQueued: 'Waiting for a free export slot. The export starts when one is free.',
  jobFormat: '{width}x{height} at {fps} fps',
  jobRemainingEstimating: 'Estimating time left…',
  jobRemaining: '{time} left',
  durationSeconds: '{n} s',
  durationMinutes: '{n} min',
  durationHoursMinutes: '{h} h {m} min',
  jobWritten: '{mb} MB written',
  jobFinishing: 'Saving the file…',
  jobCancelling: 'Cancelling…',
  jobDone: 'Export saved to {path}',
  jobCancelled: 'Export cancelled. Nothing was saved.',
  jobError: 'Export failed: {error}',
  // Recorded in the job's note when the export window could not open and the export runs here (not shown).
  jobFallback: 'The export window could not open, so the export runs in this window.',
  // The export did not start because a CS2 data read runs (no fallback: the export waits for the read).
  readRunning: 'Counter-Strike 2 data is being read. Export again when it is done.',
  // The finished export's notice when some map tiles failed for good (drawn from a coarser tile).
  tilesDegraded: 'Some map tiles could not be read. Those areas are less sharp.',
  // The export window's exit confirmation (ExportProgress, ExportCloseTrap).
  exitTitle: 'Stop the export?',
  exitMainMessage: 'Closing the app cancels the export and removes the partial file.',
  // The export window's confirm is shorter: that window is small (360x120).
  exitExportMessage: 'Cancels the export and removes the partial file.',
  exitConfirm: 'Cancel export and close',
  exitKeep: 'Keep exporting',
};
