// strings/annotations.js — the annotation records' player-facing refusals (lib/annotations/records.js
// maps the stable codes the Go side returns to these). Plain values, no placeholders.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const annotations = {
  nicknameRequired: 'Choose a nickname to sign your annotations.',
  matchUnidentified: "This match can't hold annotations yet. Reprocess it first.",
  tickOutOfRange: 'That moment is outside this match.',
  recordNotFound: 'That annotation was deleted or changed somewhere else.',
  invalidMark: 'One of the marks is not valid and was not saved.',
  commentaryTooLong: 'Commentary can be at most 2000 characters.',
  commentaryInvalid: 'Commentary can only contain text and line breaks.',
  tooManyRecords: 'This match already has 500 annotations.',
  emptyRecord: 'Add commentary or a mark before saving.',
  saveFailed: "Couldn't save the annotation.",
  deleteFailed: "Couldn't delete the annotation.",
};
