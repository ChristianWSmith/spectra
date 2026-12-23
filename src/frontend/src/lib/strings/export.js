// strings/export.js — the "Export video" dialog and its replay button
// (components/ExportVideoDialog.svelte, views/Replay.svelte transport).
// Values are plain strings with {arg} placeholders (strings/index.js contract).
// Field labels name the replay control each setting mirrors, so the user reads
// the same vocabulary as the live view.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const exportVideo = {
  buttonAria: 'Export video',
  buttonTitle: 'Export video — render this replay to a WebM file in the background',

  dialogLabel: 'Export video',
  dialogTitle: 'Export video',
  close: 'Close',
  tabsLabel: 'Export settings sections',
  tabGeneral: 'General',
  tabVideo: 'Video',
  tabAudio: 'Audio',

  sectionOutput: 'Output',
  resolutionLabel: 'Resolution',
  resolution480: '480p (854 × 480)',
  resolution720: '720p (1280 × 720)',
  resolution1080: '1080p (1920 × 1080)',
  fpsLabel: 'Frame rate',
  fps30: '30 fps',
  fps60: '60 fps',

  sectionInterval: 'Interval',
  intervalStartLabel: 'Start round',
  intervalEndLabel: 'End round',
  roundOption: 'Round {n}',

  sectionPlayback: 'Playback',
  speedLabel: 'Playback speed',
  skipFreezeLabel: 'Skip freeze time',

  sectionQuality: 'Quality',
  qualityBackdropLabel: 'Radar backdrop',
  qualityBackdropHint: 'Fills the map area with the dark background colour.',
  qualityEdgeTrimLabel: 'Map edge trim',
  qualityEdgeTrimHint: 'Trims a thin strip off each map edge to hide faint outlines.',
  qualityEdgeTrimOff: 'Off',
  qualityEdgeTrimStandard: 'Standard',
  qualityEdgeTrimWide: 'Wide',
  qualityRoundEdgesLabel: 'Round map edges to whole pixels',
  qualityRoundEdgesHint: 'Keeps edges sharp. Off lets them fall between pixels.',
  qualityHighScalingLabel: 'High-quality map scaling',
  qualityHighScalingHint: 'Smoother when the map is scaled. Renders more slowly.',
  qualityOn: 'On',
  qualityOff: 'Off',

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
  teamShownLabel: 'Show {name} on the map',

  sectionAudio: 'Sound',
  sectionTeamVoice: 'Team voice',
  sectionPlayerVoice: 'Player voice',

  start: 'Export',

  errorPrefix: 'Fix these before starting:',
  errorInterval: 'Choose an end round that is not before the start round.',
  errorIntervalMissing: 'Choose a start round and an end round.',
  errorIntervalRange: 'Choose rounds that belong to this match.',
  errorFps: 'Choose 30 or 60 fps.',
  errorResolution: 'Choose 480p, 720p or 1080p.',
  errorGeneric: 'Some export settings are not valid.',

  // The export job panel (components/ExportProgress.svelte).
  jobRegionLabel: 'Video export progress',
  jobSaving: 'Choose where to save the video…',
  jobRendering: 'Rendering frame {done} of {total}',
  jobRenderingOpen: 'Rendering…',
  jobWritten: '{mb} MB written',
  jobFinishing: 'Saving the file…',
  jobCancelling: 'Cancelling…',
  jobDone: 'Export saved to {path}',
  jobCancelled: 'Export cancelled. Nothing was saved.',
  jobError: 'Export failed: {error}',
  jobCancel: 'Cancel export',
  jobDismiss: 'Dismiss',
};
