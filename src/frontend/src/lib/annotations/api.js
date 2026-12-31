// The annotation service's calls for the frontend. Each call names the match by its id; the Go side
// resolves it to the content hash, so every copy of one demo shares the notes. Refusals reach the
// caller as the binding's error text: read them with records.js (refusalCode, refusalText).
import {
  getMatchAnnotations as readMatchAnnotations,
  saveAnnotationRecord,
  deleteAnnotationRecord,
  deleteAnnotationDocument as removeAnnotationDocument,
  deleteOtherAnnotationDocument as removeOtherAnnotationDocument,
  exportAnnotationBundle as writeAnnotationBundle,
  saveFile,
  getAnnotatorIdentity as readAnnotatorIdentity,
  setAnnotatorNickname as writeAnnotatorNickname,
  startVoiceNote,
  stopVoiceNote,
  discardRecording,
  getRecordingStatus,
  onEvent,
} from '../services.js';
import { MarkError, encodeMarks } from './marks.js';

// getMatchAnnotations resolves to { document, records, others }: the signed-in install's document
// on the match (null when none exists yet) and its records in order, and the other annotators'
// sets on the same demo ({ document, records }, read-only). A record's marks are JSON text
// (parseMarks reads it).
export function getMatchAnnotations(matchId) {
  return readMatchAnnotations(matchId);
}

// uploadImage posts one picture's bytes to the media route and resolves to { sha256, mime, width,
// height }. The server normalises it; a refusal rejects with the code as the message (records.js).
export async function uploadImage(blob) {
  const res = await fetch('/api/annotation-media/', {
    method: 'POST',
    // Raw bytes, as the video export sends its chunks to this handler.
    body: await blob.arrayBuffer(),
    headers: blob.type ? { 'Content-Type': blob.type } : {},
  });
  const text = (await res.text()).trim();
  if (!res.ok) throw new Error(text || 'image_unreadable');
  return JSON.parse(text);
}

// imageUrl is the served address of a stored image, by its hash.
export function imageUrl(sha256) {
  return `/api/annotation-media/${sha256}`;
}

// saveRecord creates a record (no id) or replaces one (the id of a record from this list) and
// resolves to the record as stored. Marks are checked and canonicalised here first, so a bad mark
// is refused before the call: the refusal reads "invalid_mark <rule> <index>", as the Go side does.
// images and audio are the note's picture and voice-note hashes in order.
export async function saveRecord(matchId, { id = '', tick, commentary = '', marks = [], images = [], audio = [] }) {
  let text;
  try {
    text = encodeMarks(marks);
  } catch (e) {
    if (e instanceof MarkError) throw new Error(`invalid_mark ${e.code} ${e.index}`);
    throw e;
  }
  return saveAnnotationRecord(matchId, id, tick, commentary, text, images, audio);
}

// voiceNoteOps are the recorder's calls for a voice note (voice.js createVoiceRecorder).
export const voiceNoteOps = { start: startVoiceNote, stop: stopVoiceNote, discard: discardRecording, status: getRecordingStatus };

// getAnnotatorIdentity resolves to { uuid, nickname } of this install; the nickname is '' until one
// is set. setAnnotatorNickname stores it (the save that refused for want of one is retried after).
export function getAnnotatorIdentity() {
  return readAnnotatorIdentity();
}

export function setAnnotatorNickname(name) {
  return writeAnnotatorNickname(name);
}

// deleteRecord removes one record of the match's document.
export function deleteRecord(matchId, id) {
  return deleteAnnotationRecord(matchId, id);
}

// exportBundle asks where to save, then writes this annotator's notes on the match there as one
// bundle (internal/annotation/bundle.go). Resolves to the path written, or '' when the dialog is
// cancelled. Refusals reject with their code as the message (no_notes when there are none).
export async function exportBundle(matchId, defaultName = 'spectra-notes.spectra-annot') {
  const path = await saveFile(defaultName, ['spectra-annot']);
  if (!path) return '';
  await writeAnnotationBundle(matchId, path);
  return path;
}

// deleteDocument removes the whole document (every record) on the match.
export function deleteDocument(matchId) {
  return removeAnnotationDocument(matchId);
}

// deleteOtherDocument removes another annotator's set on the match (every record of it). The
// service refuses the signed-in install's own UUID, so this never reaches the own document.
export function deleteOtherDocument(matchId, annotatorUuid) {
  return removeOtherAnnotationDocument(matchId, annotatorUuid);
}

// onAnnotationsChanged calls back with { matchIds } after a save or a delete: the matches whose
// notes changed (every copy of the demo). Returns the unsubscribe function.
export function onAnnotationsChanged(callback) {
  return onEvent('spectra:annotations-changed', (data) => callback(data ?? {}));
}
