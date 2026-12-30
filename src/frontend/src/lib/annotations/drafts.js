// The annotation editor's draft, kept per match for the session: leaving the replay (or the
// whole view) and coming back shows the same text bound to the same moment. Module state, like
// the other view state the session keeps; nothing is written to disk until a save.

const drafts = new Map();

// draftOf(matchId) → { id, tick, text } or null. id is '' for a new note.
export function draftOf(matchId) {
  return drafts.get(String(matchId)) ?? null;
}

// setDraft(matchId, draft) keeps the draft; null clears it (a save, a cancel or a delete).
export function setDraft(matchId, draft) {
  if (draft == null) drafts.delete(String(matchId));
  else drafts.set(String(matchId), { id: draft.id ?? '', tick: draft.tick, text: draft.text ?? '' });
}
