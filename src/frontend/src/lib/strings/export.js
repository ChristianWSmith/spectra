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
  dialogIntro: 'Choose what the exported WebM shows and plays.',

  sectionOutput: 'Output',
  resolutionLabel: 'Resolution',
  resolution720: '720p (1280 × 720)',
  resolution1080: '1080p (1920 × 1080)',
  fpsLabel: 'Frame rate',
  fps30: '30 fps',
  fps60: '60 fps',

  sectionInterval: 'Interval',
  intervalHint: 'Game ticks. The end tick is not included.',
  intervalStartLabel: 'Start tick',
  intervalEndLabel: 'End tick',
  intervalFromLoop: 'Taken from the loop range.',
  intervalFromSpan: 'Taken from the whole round span.',

  sectionPlayback: 'Playback',
  speedLabel: 'Playback speed',
  skipFreezeLabel: 'Skip freeze time',
  skipFreezeHint: 'Pre-round freeze time does not use up output frames.',
  playerCardsLabel: 'Player cards',
  playerCardsHint: 'Draws the team card columns, as theater mode shows them.',

  sectionCamera: 'Camera',
  cameraLabel: 'Camera mode',
  cameraSmart: 'Smart',
  cameraFree: 'Free',
  cameraFollow: 'Follow player',
  followSlotLabel: 'Player slot (0–9)',

  sectionOverlays: 'On-screen layers',
  overlayScore: 'Score and timer',
  overlayFeed: 'Kill feed',
  overlayChat: 'Chat',
  overlayCtrl: 'Control status rows',
  overlayTrails: 'Player trails',

  sectionAudio: 'Sound',
  audioSpatialLabel: 'Spatial audio',
  spatialOff: 'Off',
  spatialAttenuated: 'Attenuated',
  volumeLabel: 'Volume',
  muteLabel: 'Mute',
  bucketVoice: 'Voice',
  bucketGuns: 'Guns',
  bucketUtility: 'Utility',
  bucketC4: 'C4',
  bucketAnnouncer: 'Announcer',
  bucketFootsteps: 'Footsteps',
  bucketDrops: 'Item drops',

  start: 'Start export',
  cancel: 'Cancel',

  errorPrefix: 'Fix these before starting:',
  errorInterval: 'Set a start and end tick, with the end after the start.',
  errorIntervalMissing: 'Set both a start and an end tick.',
  errorFollowSlot: 'Choose a player slot between 0 and 9 to follow.',
  errorFps: 'Choose 30 or 60 fps.',
  errorResolution: 'Choose 720p or 1080p.',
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
