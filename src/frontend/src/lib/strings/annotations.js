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
  toolCurve: 'Curved line',
  toolCurvedArrow: 'Curved arrow',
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
  importNotNewer: 'Those notes are no newer than the ones already here, so nothing was imported.',

  // delete
  deleteTitle: 'Delete this note?',
  deleteMessage: 'The note and its marks are removed. This cannot be undone.',
  deleteConfirm: 'Delete',
};

// The bundle import and the notes without a demo (Settings). {name} is the annotator's nickname,
// {when} a local date and time, {records} and {pictures} counts, {hash} a short demo id.
export const annotationBundles = {
  heading: 'Notes files',
  hint: 'Import a notes file exported from a copy of the demo. Notes whose demo is not on this install wait below until it is imported.',
  importButton: 'Import notes file…',
  checking: 'Checking the file…',
  unnamed: 'an unnamed annotator',
  previewSummary: 'From {name}, exported {when}: {records} notes and {pictures} pictures.',
  previewOwn: 'These notes are from this install.',
  previewOther: 'These notes are from another annotator. The replay shows the notes of the annotator signed in on this install, so these show there only after this annotator is used here.',
  previewMatched: 'The demo is in this library, so the notes show on its match.',
  previewOrphan: 'The demo is not in this library. The notes wait below until it is imported.',
  decisionNew: 'Nothing from this annotator is stored for this demo yet, so the file will be imported as new notes.',
  decisionReplace: 'The file is newer than the notes already stored (changed {when}). Importing replaces them.',
  decisionOlder: 'The notes already stored (changed {when}) are as new as this file or newer, so nothing will be imported.',
  decisionEqual: 'The notes already stored (changed {when}) are as new as this file, so nothing will be imported.',
  commit: 'Import',
  cancel: 'Cancel',
  close: 'Close',
  imported: 'Notes imported.',
  importFailed: "Couldn't import the notes.",
  orphanHeading: 'Notes without a demo',
  orphanHint: 'These notes belong to demos this install does not have. They show on the match once its demo is imported. Deleting one removes its notes; its pictures are removed a day later.',
  orphanNone: 'No notes are waiting for a demo.',
  orphanRow: '{name}, {records} notes, changed {when}, demo {hash}',
  orphanDelete: 'Delete',
  orphanDeleteAll: 'Delete all',
  orphanDeleted: 'Notes deleted.',
  orphanDeleteTitle: 'Delete these notes?',
  orphanDeleteMessage: 'The notes and their marks are removed. Their pictures stay for a day, then are removed. This cannot be undone.',
  orphanDeleteAllTitle: 'Delete all notes without a demo?',
  orphanDeleteAllMessage: 'Every note whose demo is not on this install is removed. Their pictures stay for a day, then are removed. This cannot be undone.',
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
};
