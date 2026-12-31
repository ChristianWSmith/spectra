// strings/library.js — match library + Explorer (demo-file diagnostics)
// chrome. Extracted from views/Library.svelte and views/Explorer.svelte
// (Strings Stage 3, Sweep-B); values are plain strings with {arg}
// placeholders — compose at the call site with S.fill(...).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const library = {
  // Explorer — the standalone demo-file diagnostics surface
  explorerTitle: 'Explorer',
  explorerSubtitle: 'Diagnostics for this demo file.',
  retry: 'Retry',
  noMatches: 'No matches',
  noMatchesHint: 'Import a demo in the Library first.',
  networkMessages: 'Network messages',
  protobufTypes: ' protobuf network-message types exist in CS2;',
  goldenDemoShare: ' of them fire in the golden demo (1,965,413 messages total).',
  encPresentPrefix: 'Encrypted messages present (',
  encChip: 'enc',
  encKeyStatus: ' key status is listed under Import details\n            notes above; content is never stored or shown.',
  encNone: 'No encrypted network messages recorded for this match.',

  // Import progress stage labels (StatusChip). Chip text, so lowercase.
  stageSidecar: 'writing replay files',
  stageDetails: 'writing details',
  // The analyze pass is done and the import is being finished (the replay is marked
  // ready, then the job closes). Shown in place of "analyzing" at 100%.
  stageFinishing: 'finishing',

  // Library — the match list, its filters and the import-dirs panel
  title: 'Library',
  importButton: 'Import…',
  dropHint: 'or drop .dem / .dem.zst files',
  filtersLabel: 'Library filters',
  mapLabel: 'Map',
  mapPlaceholder: 'Filter by map...',
  mapAriaLabel: 'Filter by map',
  playerLabel: 'Player',
  clearFiltersTitle: 'Clear the map and player filters',
  clearFilters: 'Clear filters',
  problemsLabel: 'Recent import problems',
  problemsHeading: 'Recent import problems',
  // The problem row's kind tag for a re-parse (a job that re-reads a match already in the library).
  problemReparse: 'Re-parse',
  // Dismiss control on that panel (owner, 2026-11-17): icon-only ✕ —
  // the aria is tier 1, the title a tier-2 hint (title= derivation).
  dismissProblems: 'Dismiss import problems',
  importNoticeOne: '1 imported match has content Spectra doesn\'t know.',
  importNoticeMany: '{n} imported matches have content Spectra doesn\'t know.',
  dismissImportNotice: 'Dismiss content notice',
  dismissProblemsTitle: 'Hide these problems — a new import problem brings them back',
  noDetails: 'no details',
  loadingDetail: 'Loading…',
  emptyStateTitle: 'No matches yet',
  emptyLead: 'Import a CS2 demo with the button above, or drop ',
  demExt: '.dem',
  demZstExt: '.dem.zst',
  emptyTail: ' files anywhere in this panel.',
  thMap: 'Map',
  thMatchup: 'Matchup',
  thWScore: 'W Score',
  thLScore: 'L Score',
  thRounds: 'Rounds',
  thDuration: 'Duration',
  thSize: 'Size',
  thImported: 'Imported',
  thStatus: 'Status',
  thActions: 'Actions',
  importFailed: 'import failed',
  availableAfterParse: 'Available once parsing finishes',
  reparseTitle: 'Re-parse the demo — from Spectra\'s copy when one exists',
  reparseLabel: 'Re-parse',
  freeCopyTitle: 'Free the disk space Spectra’s copy uses — your original file is not touched',
  freeCopy: 'Free copy',
  // The one confirm for freeing a copy — the Library row's Free copy action
  // and a component's spectra.freeDemoCopy both ask it. Two truths only: the
  // copy goes, the original file and the match's data stay.
  freeCopyConfirmTitle: 'Free Spectra’s copy of the demo?',
  freeCopyConfirmMsg: 'Deletes Spectra’s copy. Your original file and match data stay.',
  deleteMatchTitle: 'Delete this match’s data',
  deleteNotesOne: 'Its 1 note (from every annotator) is deleted too.',
  deleteNotesMany: 'Its {count} notes (from every annotator) are deleted too.',
  deleteNotesKept: 'Its notes stay: another copy of this demo still has them.',
  deletePinsOne: 'This also deletes 1 pinned throw:',
  deletePinsMany: 'This also deletes {count} pinned throws:',
  deletePinsMore: 'and {count} more',
  deletePinBy: '{kind} by {thrower}',
  deletePinNoThrower: 'an unknown thrower',
  deletePinRound: 'round {round}',
  deleteLabel: 'Delete',
  // Cancel/Remove — one backend call, two labels: a queued job is
  // waiting in line (Remove takes it out), a running one is being worked
  // (Cancel stops it). The row buttons are icon-only, so the label IS
  // the button's aria-label and the title rides its tooltip.
  cancelLabel: 'Cancel',
  cancelTitle: 'Stop this import now',
  removeLabel: 'Remove',
  removeTitle: 'Take it out of line — nothing has been read yet',
  noMatchesYet: 'No matches yet — imports will appear here.',
  showingPrefix: 'Showing ',
  showingSuffix: ' matches',
  loadingMore: 'Loading…',
  loadMore: 'Load more',
  demosLabel: 'Demos from your import dirs',
  demosHeading: 'Demos from your import dirs',
  rescanTitle: 'Rescan the configured import dirs',
  refresh: 'Refresh',
  importDirsNote: 'Found under your import dirs — subfolders up to four levels deep, hidden folders skipped. Importing never moves your original file; the data-folder copy is optional and can be freed per match row.',
  scanningDetail: 'Scanning folders…',
  noDemosFound: 'No demos found — add import dirs in Settings, or use Import…',
  thDemo: 'Demo',
  thFolder: 'Folder',
  thModified: 'Modified',
  thLibrary: 'Library',
  notInLibrary: 'Not in the library yet',
  notComparedTitle: 'Not compared with the library yet — importing is safe; Spectra spots duplicates itself',
  notImported: 'not imported',
  importRow: 'Import',
  importRowTitle: 'Import this demo into your library',
  deleteDemoFileTitle: 'Delete this demo file from disk',
  deleteFromDisk: 'Delete from disk',
  // Builtin panel copy.
  refUserCommands: "UserCommands dominate: 1,367,690 of 1,965,413 total messages (POV input history).",
  refVoiceData: "CSVCMsg_VoiceData fires 123,507 times — the Opus chunks voice playback decodes.",
  refSosSounds: "CMsgSosStartSoundEvent 25,266 / legacy game events 21,029 — sound + pre-S2 event layers.",
  refBallistics: "Ballistics-adjacent: CMsgTEFireBullets 3,302 + CMsgPlaceDecalEvent 1,514.",

  // Builtin panel copy.

  // Degraded start — the library could not be opened (Degraded.svelte).
  // Each line is a short sentence on its own (tier-1 copy, 70 characters).
  degradedTitle: 'Library is corrupted',
  degradedBody: 'Spectra could not open your library.',
  degradedDamage: 'Its database or import journal is damaged, so matches are hidden.',
  degradedNothingDeleted: 'Nothing has been deleted.',
  degradedResetHow: 'Reset renames the damaged files aside and starts an empty library.',
  degradedKeepDemos: 'Your demo files are not touched.',
  degradedReimport: 'Matches you imported will need to be imported again.',
  degradedDetailLabel: 'Technical details',
  // A library written by another Spectra version (Degraded.svelte, no reset).
  versionTitle: 'Library from another version',
  versionBody: 'This library was made by a different version of Spectra.',
  versionUpdate: 'Update Spectra to open it.',
  degradedResetButton: 'Reset library…',
  degradedResetTitle: 'Reset the library?',
  degradedResetMessage: 'The damaged files are renamed with a .corrupt suffix and kept.',
  degradedResetKeep: 'A new, empty library is created. Your demo files are not touched.',
  degradedResetConfirm: 'Reset library',
  degradedResetFailed: 'The library could not be reset: ',
  degradedResetDone: 'The library was reset. Restart Spectra to use it.',
};
