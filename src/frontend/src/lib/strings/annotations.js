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
  commentaryTooLong: 'A note can be at most 2000 characters.',
  commentaryInvalid: 'A note can only contain text and line breaks.',
  tooManyRecords: 'This match already has 500 notes.',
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
  drawNeedsMoment: "Pause on this note's moment to draw.",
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

  // delete
  deleteTitle: 'Delete this note?',
  deleteMessage: 'The note and its marks are removed. This cannot be undone.',
  deleteConfirm: 'Delete',
};

// The copy with placeholders, filled with S.fill at the call site: {n} a number, {clock} a round
// clock, {moment} a moment's copy, {name} a nickname, {count} and {limit} the commentary counter.
export const annotationTemplates = {
  marksCount: '{n} marks',
  momentRound: 'Round {n} · {clock}',
  momentFreeze: 'Freeze time, round {n}',
  momentAfter: 'After round {n}',
  editorNew: 'New note at {moment}',
  editorEdit: 'Editing the note at {moment}',
  counter: '{count} / {limit}',
  signedAs: 'Signed as {name}',
  imageAlt: 'Image {n} of {total}',
  imageCount: '{n} images',
};
