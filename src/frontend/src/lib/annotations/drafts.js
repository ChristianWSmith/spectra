// The annotation editor's draft, kept per match for the session: leaving the replay (or the
// whole view) and coming back shows the same text bound to the same moment. Module state, like
// the other view state the session keeps; nothing is written to disk until a save.
//
// A draft has a key, minted when its editor opens. A save names the key it writes, so a save that
// lands after its editor was cancelled, or after the panel was unmounted, only ever clears the
// draft it wrote. Listeners (one per open panel) hear every change: a null draft closes an editor
// that is still showing it, and a saving flag locks it.

const drafts = new Map();
const listeners = new Map();
let keySeq = 0;

// newDraftKey mints the key of a new editor's draft.
export function newDraftKey() {
  keySeq += 1;
  return keySeq;
}

// draftOf(matchId) → { key, id, tick, text, images, audio, marks, saving } or null. id is '' for a new note.
// images is the note's stored images ({ sha256, mime, width, height }) in order, audio its voice notes
// in the same shape. marks is the note's
// telestration marks (marks.js canonical objects) in draw order; a save writes them with the text.
export function draftOf(matchId) {
  return drafts.get(String(matchId)) ?? null;
}

// setDraft(matchId, draft) keeps the draft and tells the listeners; null clears it. The key is
// kept when given and minted otherwise.
export function setDraft(matchId, draft) {
  const k = String(matchId);
  if (draft == null) drafts.delete(k);
  else
    drafts.set(k, {
      key: draft.key ?? newDraftKey(),
      id: draft.id ?? '',
      tick: draft.tick,
      text: draft.text ?? '',
      images: draft.images ?? [],
      audio: draft.audio ?? [],
      marks: draft.marks ?? [],
      saving: !!draft.saving,
    });
  const now = drafts.get(k) ?? null;
  for (const fn of [...(listeners.get(k) ?? [])]) fn(now);
}

// subscribeDraft(matchId, fn) hears every change of that match's draft (null when it is cleared).
// Returns the unsubscribe function.
export function subscribeDraft(matchId, fn) {
  const k = String(matchId);
  if (!listeners.has(k)) listeners.set(k, new Set());
  listeners.get(k).add(fn);
  return () => listeners.get(k)?.delete(fn);
}
