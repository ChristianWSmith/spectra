// strings/annotations.js — the player-facing copy of the notes: the sidebar in the replay (the UI
// word is "note"), its editor and the refusals of the record service (lib/annotations/records.js
// maps the stable codes the Go side returns to these).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

// The plain copy: every value is a literal sentence (the audit reads them as they are).
export const annotations = {
  // refusals
  nicknameRequired: 'Choose a nickname to sign your notes.',
  matchUnidentified: "This match can't hold notes yet. Re-parse it in the Library.",
  tickOutOfRange: 'That moment is outside this match.',
  recordNotFound: 'That note was deleted or changed somewhere else.',
  invalidMark: 'One of the marks is not valid and was not saved.',
  commentaryInvalid: 'A note can only contain text and line breaks.',
  emptyRecord: 'Write something, draw a mark or add an image before saving.',
  imageTooLarge: 'That image is larger than 20 MB.',
  imageTooManyPixels: 'That image is too large to add (over 25 megapixels).',
  imageUnsupported: 'Only PNG, JPEG and WebP images can be added.',
  imageUnreadable: "That image couldn't be read.",
  imageAnimated: 'Animated images are not supported. Save a still image instead.',
  imageNotFound: 'That image is no longer kept. Add it again.',
  imageAddFailed: "Couldn't add the image.",
  audioUnreadable: "That recording couldn't be read.",
  audioNotFound: 'That recording is no longer kept. Record it again.',
  voiceStartFailed: "Couldn't start recording.",
  voiceStopFailed: "Couldn't save the recording.",
  voiceUnavailable: 'Recording is not available on this computer.',
  voiceFellBack: 'Microphone not connected. Recording from the default input.',
  voiceLost: 'Microphone disconnected. The part recorded before that is kept.',
  saveFailed: "Couldn't save the note.",
  deleteFailed: "Couldn't delete the note.",
  loadFailed: "Couldn't load the notes.",
  noNotes: 'There are no notes to export yet.',
  exportFailed: "Couldn't export the notes.",

  // the panel
  panelToggleOpen: 'Show notes',
  panelToggleClose: 'Hide notes',
  panelAria: 'Notes',
  loading: 'Loading notes…',
  empty: 'No notes yet. Pause on a moment and press Add note.',
  addNote: 'Add note',
  addAnotherHere: 'Add another note here',
  thisMomentHasNote: 'This moment already has a note.',
  editNote: 'Edit note',
  deleteNote: 'Delete note',
  marksOnly: 'Marks only',
  imagesOnly: 'Images only',
  addImage: 'Add image',
  addingImage: 'Adding image…',
  imageRemove: 'Remove image',
  imageOpen: 'Open image',
  imageLarge: 'Image',
  imageClose: 'Close picture',

  // voice notes: recording in the editor and playback on a note
  voiceNote: 'Voice note',
  voiceRecording: 'Recording',
  voiceStop: 'Stop recording',
  voiceDiscard: 'Discard recording',
  voiceLevel: 'Input level',
  voicePlay: 'Play voice note',
  voicePause: 'Pause voice note',
  voiceRemove: 'Remove voice note',
  voiceAdded: 'Voice note',
  voicePlayFailed: "Couldn't play that voice note.",
  voiceNoteCount: 'Voice notes',
  voiceOnly: 'Voice note only',

  // moments
  momentWarmup: 'Warmup',

  // the editor
  placeholder: 'Type a note about this moment',
  save: 'Save',
  cancel: 'Cancel',

  // nickname
  nicknameAsk: 'Your nickname signs the notes you write.',
  nicknameLabel: 'Nickname',
  nicknameSave: 'Use this nickname',
  nicknameEmpty: 'Enter a nickname.',
  nicknameControl: "A nickname can't contain control characters.",
  nicknameSaveFailed: "Couldn't save the nickname.",
  changeNickname: 'Change',

  // telestration: the draw mode and its toolbar
  draw: 'Draw on the map',
  drawStop: 'Stop drawing',
  drawToolbar: 'Drawing tools',
  drawHint: 'Drag on the map to draw. Shift-drag pans. Escape stops.',
  toolGroup: 'Tool',
  colourGroup: 'Colour',
  undo: 'Undo',
  redo: 'Redo',
  clearMarks: 'Clear marks',
  marksCleared: 'All marks removed from this note.',
  toolLine: 'Line',
  toolArrow: 'Arrow',
  toolCircle: 'Circle',
  toolCross: 'Cross',
  toolSquare: 'Square',
  toolTriangle: 'Triangle',
  toolNumber: 'Number',
  toolLetter: 'Letter',
  toolDelete: 'Delete mark',
  colourC1: 'Magenta',
  colourC2: 'Aqua',
  colourC3: 'Green',
  colourC4: 'Violet',
  colourC5: 'Red',
  colourC6: 'Yellow',

  // export
  exportNotes: 'Export notes',
  exporting: 'Exporting…',
  exportDone: 'Notes exported.',

  // import refusals (the bundle import in Settings, lib/components/AnnotationBundles.svelte)
  importNotNewer: 'Those notes are not newer than the ones here. Nothing was imported.',

  // another annotator's notes (read-only, from a bundle imported from another install)
  othersLabel: 'Notes from other annotators',
  othersDelete: 'Delete these notes',
  othersDeleteTitle: 'Delete these notes?',

  // delete
  deleteTitle: 'Delete this note?',
  deleteMessage: 'The note and its marks are removed. This cannot be undone.',
  deleteConfirm: 'Delete',
};

// The bundle import and the notes without a demo (Settings). {name} is the annotator's nickname,
// {when} a local date and time, {records} and {pictures} counts, {hash} a short demo id.
export const annotationBundles = {
  heading: 'Notes files',
  hint: 'Import a notes file exported from a copy of the demo.',
  importButton: 'Import notes file…',
  checking: 'Checking the file…',
  unnamed: 'an unnamed annotator',
  previewSummary: 'From {name}, exported {when}: {records} notes and {pictures} pictures.',
  previewVoices: '{voices} voice notes.',
  previewOwn: 'These notes are from this install.',
  previewOther: 'From another annotator: the replay shows these read only.',
  previewMatched: 'The demo is in this library, so the notes show on its match.',
  previewOrphan: 'The demo is not in this library yet, so the notes wait below.',
  decisionNew: 'No notes from this annotator are here yet. They will be imported.',
  decisionReplace: 'This file is newer than the notes here. Importing replaces them.',
  localWhen: 'Notes here last changed {when}.',
  decisionOlder: 'The notes here are newer than this file. Nothing is imported.',
  decisionEqual: 'The notes here are as new as this file. Nothing is imported.',
  commit: 'Import',
  cancel: 'Cancel',
  close: 'Close',
  imported: 'Notes imported.',
  importFailed: "Couldn't import the notes.",
  orphanHeading: 'Notes without a demo',
  orphanHint: 'Notes for demos not in this library; they show once imported.',
  orphanNone: 'No notes are waiting for a demo.',
  orphanRow: '{name}, {records} notes, changed {when}, demo {hash}',
  orphanDelete: 'Delete',
  orphanDeleteAll: 'Delete all',
  orphanDeleted: 'Notes deleted.',
  orphanDeleteTitle: 'Delete these notes?',
  orphanDeleteMessage: 'The notes and their marks are removed. This cannot be undone.',
  orphanDeleteAllTitle: 'Delete all notes without a demo?',
  orphanDeleteAllMessage: 'Every note without a demo is removed. This cannot be undone.',
  orphanDeleteAllConfirm: 'Delete all',
};

// The copy with placeholders, filled with S.fill at the call site: {n} a number, {clock} a round
// clock, {moment} a moment's copy, {name} a nickname,
export const annotationTemplates = {
  marksCount: '{n} marks',
  momentRound: 'Round {n} · {clock}',
  momentFreeze: 'Freeze time, round {n}',
  momentAfter: 'After round {n}',
  editorNew: 'New note at {moment}',
  editorEdit: 'Editing the note at {moment}',
  signedAs: 'Signed as {name}',
  imageAlt: 'Image {n} of {total}',
  imageCount: '{n} images',
  from: 'From {name}',
  othersHeading: 'Notes from {name} (read only)',
  othersCount: '{n} notes',
  othersDeleteMessage: 'Every note from {name} on this match is removed from this install. This cannot be undone.',
};
