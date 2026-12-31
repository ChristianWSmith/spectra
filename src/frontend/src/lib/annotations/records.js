// The annotation records' pure helpers: the refusal codes the Go service returns, the sorted list
// the sidebar and playback keep, the record resting on a tick, and the records a forward move
// crosses. No I/O here (api.js calls the service), so these run under node --test.
//
// A record is { id, tick, commentary, marks, createdAt, updatedAt } as the service returns it
// (marks is the stored JSON text). Records are ordered by tick, then creation, then id: the order
// the store reads them in.
import { annotations } from '../strings/annotations.js';

// The stable refusal codes (internal/annotation/record.go). The first word of a refusal's text is
// one of these; invalid_mark is followed by the rule and the index of the mark.
export const CODES = Object.freeze([
  'nickname_required',
  'match_unidentified',
  'tick_out_of_range',
  'record_not_found',
  'invalid_mark',
  'commentary_invalid',
  'empty_record',
  'image_too_large',
  'image_too_many_pixels',
  'image_unsupported',
  'image_unreadable',
  'image_animated',
  'image_not_found',
  'audio_unreadable',
  'audio_not_found',
  'no_notes',
  'import_not_newer',
  'bundle_other_match',
]);

// refusalCode returns the code a refusal's text carries, or '' when the error is not one of ours.
// err may be an Error (the binding's RuntimeError), its message string, or null.
export function refusalCode(err) {
  const text = typeof err === 'string' ? err : String(err?.message ?? '');
  const word = text.trim().split(/\s+/)[0] ?? '';
  return CODES.includes(word) ? word : '';
}

// invalidMarkAt reads the rule and the index of an invalid_mark refusal ({rule, index}), or null.
export function invalidMarkAt(err) {
  const text = typeof err === 'string' ? err : String(err?.message ?? '');
  const m = /^invalid_mark (\S+) (-?\d+)$/.exec(text.trim());
  return m ? { rule: m[1], index: Number(m[2]) } : null;
}

// isNicknameRequired is true when a save was refused for want of a nickname: the view asks once
// for one and retries the save.
export function isNicknameRequired(err) {
  return refusalCode(err) === 'nickname_required';
}

// refusalText maps a refusal to the player-facing sentence. An error that is not a refusal of ours
// shows the generic save text; the caller passes the operation's own fallback when it has one.
export function refusalText(err, fallback = annotations.saveFailed) {
  switch (refusalCode(err)) {
    case 'nickname_required':
      return annotations.nicknameRequired;
    case 'match_unidentified':
      return annotations.matchUnidentified;
    case 'tick_out_of_range':
      return annotations.tickOutOfRange;
    case 'record_not_found':
      return annotations.recordNotFound;
    case 'invalid_mark':
      return annotations.invalidMark;
    case 'commentary_invalid':
      return annotations.commentaryInvalid;
    case 'empty_record':
      return annotations.emptyRecord;
    case 'image_too_large':
      return annotations.imageTooLarge;
    case 'image_too_many_pixels':
      return annotations.imageTooManyPixels;
    case 'image_unsupported':
      return annotations.imageUnsupported;
    case 'image_unreadable':
      return annotations.imageUnreadable;
    case 'image_animated':
      return annotations.imageAnimated;
    case 'image_not_found':
      return annotations.imageNotFound;
    case 'audio_unreadable':
      return annotations.audioUnreadable;
    case 'audio_not_found':
      return annotations.audioNotFound;
    case 'import_not_newer':
      return annotations.importNotNewer;
    case 'bundle_other_match':
      return annotations.bundleOtherMatch;
    default:
      return fallback;
  }
}

// createdMs is a record's creation time as milliseconds (0 when it does not parse).
function createdMs(record) {
  return Date.parse(record.createdAt) || 0;
}

// compareRecords orders two records the store's way: tick, creation, id.
export function compareRecords(a, b) {
  if (a.tick !== b.tick) return a.tick - b.tick;
  const ca = createdMs(a);
  const cb = createdMs(b);
  if (ca !== cb) return ca - cb;
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
}

// insertRecord returns a new sorted list with the record in it. A record whose id is already in
// the list replaces that entry (a save that moved its tick lands in its new place). The input list
// is not changed.
export function insertRecord(list, record) {
  const rest = list.filter((r) => r.id !== record.id);
  const out = rest.concat([record]);
  out.sort(compareRecords);
  return out;
}

// removeRecord returns a new list without the record of that id (the input is not changed).
export function removeRecord(list, id) {
  return list.filter((r) => r.id !== id);
}

// recordsAtTick returns the records whose moment is exactly tick, in order. Two records may share a
// tick, so this is a list.
export function recordsAtTick(list, tick) {
  return list.filter((r) => r.tick === tick).sort(compareRecords);
}

// restingRecord is the record the paused replay rests on: the first of the records at its frame's
// tick, or null when no record sits there. The list may be in any order.
export function restingRecord(list, tick) {
  return recordsAtTick(list, tick)[0] ?? null;
}

// recordsCrossed returns the records a FORWARD move from tick fromTick to tick toTick passes: those
// with fromTick < tick <= toTick, in order. A move that goes backwards or stands still crosses
// nothing. Because the test is a range, a jump of any size (high speed, a freeze skip, a shift-step)
// cannot miss a record, and a move that starts on a record's tick does not report that record again.
export function recordsCrossed(list, fromTick, toTick) {
  if (!(toTick > fromTick)) return [];
  return list.filter((r) => r.tick > fromTick && r.tick <= toTick).sort(compareRecords);
}
