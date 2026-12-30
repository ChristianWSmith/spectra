// strings/annotations.js — the player-facing copy of the notes: the sidebar in the replay (the UI
// word is "note"), its editor and the refusals of the record service (lib/annotations/records.js
// maps the stable codes the Go side returns to these). Plain values; {n}, {moment} and {name}
// are filled with S.fill at the call site.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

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
  emptyRecord: 'Write something or draw a mark before saving.',
  saveFailed: "Couldn't save the note.",
  deleteFailed: "Couldn't delete the note.",
  loadFailed: "Couldn't load the notes.",

  // the panel
  panelToggleOpen: 'Show notes',
  panelToggleClose: 'Hide notes',
  panelAria: 'Notes',
  loading: 'Loading notes…',
  empty: 'No notes on this match yet. Pause on a moment and press Add note to write the first one.',
  addNote: 'Add note',
  addAnotherHere: 'Add another note here',
  thisMomentHasNote: 'This moment already has a note.',
  editNote: 'Edit note',
  deleteNote: 'Delete note',
  marksOnly: 'Marks only',
  marksCount: '{n} marks',
  noteAt: 'Note at {moment}',

  // moments
  momentRound: 'Round {n} · {clock}',
  momentWarmup: 'Warmup',
  momentFreeze: 'Freeze time, round {n}',
  momentAfter: 'After round {n}',

  // the editor
  editorNew: 'New note at {moment}',
  editorEdit: 'Editing the note at {moment}',
  placeholder: 'Write about this moment',
  counter: '{count} / {limit}',
  save: 'Save',
  cancel: 'Cancel',

  // nickname
  nicknameAsk: 'Your nickname signs the notes you write.',
  nicknameLabel: 'Nickname',
  nicknameSave: 'Use this nickname',
  nicknameEmpty: 'Enter a nickname.',
  signedAs: 'Signed as {name}',
  changeNickname: 'Change',

  // delete
  deleteTitle: 'Delete this note?',
  deleteMessage: 'The note and its marks are removed. This cannot be undone.',
  deleteConfirm: 'Delete',
};
