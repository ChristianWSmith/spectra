// The annotation service's calls for the frontend. Each call names the match by its id; the Go side
// resolves it to the content hash, so every copy of one demo shares the notes. Refusals reach the
// caller as the binding's error text: read them with records.js (refusalCode, refusalText).
import { AnnotationService, AppService } from '../../../bindings/github.com/ChristianWSmith/spectra';
import { onEvent } from '../services.js';
import { MarkError, encodeMarks } from './marks.js';

// getMatchAnnotations resolves to { document, records }: the signed-in install's document on the
// match (null when none exists yet) and its records in order. A record's marks are JSON text
// (parseMarks reads it).
export function getMatchAnnotations(matchId) {
  return AnnotationService.GetMatchAnnotations(matchId);
}

// saveRecord creates a record (no id) or replaces one (the id of a record from this list) and
// resolves to the record as stored. Marks are checked and canonicalised here first, so a bad mark
// is refused before the call: the refusal reads "invalid_mark <rule> <index>", as the Go side does.
export async function saveRecord(matchId, { id = '', tick, commentary = '', marks = [] }) {
  let text;
  try {
    text = encodeMarks(marks);
  } catch (e) {
    if (e instanceof MarkError) throw new Error(`invalid_mark ${e.code} ${e.index}`);
    throw e;
  }
  return AnnotationService.SaveAnnotationRecord(matchId, id, tick, commentary, text);
}

// getAnnotatorIdentity resolves to { uuid, nickname } of this install; the nickname is '' until one
// is set. setAnnotatorNickname stores it (the save that refused for want of one is retried after).
export function getAnnotatorIdentity() {
  return AppService.GetAnnotatorIdentity();
}

export function setAnnotatorNickname(name) {
  return AppService.SetAnnotatorNickname(name);
}

// deleteRecord removes one record of the match's document.
export function deleteRecord(matchId, id) {
  return AnnotationService.DeleteAnnotationRecord(matchId, id);
}

// deleteDocument removes the whole document (every record) on the match.
export function deleteDocument(matchId) {
  return AnnotationService.DeleteAnnotationDocument(matchId);
}

// onAnnotationsChanged calls back with { matchIds } after a save or a delete: the matches whose
// notes changed (every copy of the demo). Returns the unsubscribe function.
export function onAnnotationsChanged(callback) {
  return onEvent('spectra:annotations-changed', (data) => callback(data ?? {}));
}
