// The annotation records' helpers (records.js): the refusal codes, the sorted list, the resting
// record and the forward crossing. Run: node --test src/lib/annotations/records.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { annotations } from '../strings/annotations.js';
import {
  CODES,
  compareRecords,
  insertRecord,
  invalidMarkAt,
  isNicknameRequired,
  recordsAtTick,
  recordsCrossed,
  refusalCode,
  refusalText,
  removeRecord,
  restingRecord,
} from './records.js';

const rec = (id, tick, createdAt = '2026-12-30T10:00:00.000Z') => ({
  id,
  tick,
  commentary: '',
  marks: '[]',
  createdAt,
  updatedAt: createdAt,
});
const ids = (list) => list.map((r) => r.id);

test('refusalCode reads the first word of a refusal and ignores others', () => {
  assert.equal(refusalCode(new Error('nickname_required')), 'nickname_required');
  assert.equal(refusalCode('tick_out_of_range'), 'tick_out_of_range');
  assert.equal(refusalCode('invalid_mark marks.bad_color 2'), 'invalid_mark');
  assert.equal(refusalCode(new Error("couldn't save the annotation: disk full")), '');
  assert.equal(refusalCode(null), '');
  assert.equal(refusalCode(undefined), '');
  assert.equal(refusalCode(new Error('')), '');
});

test('every code the Go side names is known', () => {
  for (const code of [
    'nickname_required',
    'match_unidentified',
    'tick_out_of_range',
    'record_not_found',
    'invalid_mark',
    'commentary_too_long',
    'commentary_invalid',
    'too_many_records',
    'empty_record',
  ]) {
    assert.ok(CODES.includes(code), code);
  }
});

test('invalidMarkAt reads the rule and index, and nothing else', () => {
  assert.deepEqual(invalidMarkAt(new Error('invalid_mark marks.point_count 0')), {
    rule: 'marks.point_count',
    index: 0,
  });
  assert.deepEqual(invalidMarkAt('invalid_mark marks.too_many -1'), { rule: 'marks.too_many', index: -1 });
  assert.equal(invalidMarkAt(new Error('invalid_mark marks.point_count')), null);
  assert.equal(invalidMarkAt(new Error('tick_out_of_range')), null);
});

test('isNicknameRequired matches only that code', () => {
  assert.equal(isNicknameRequired(new Error('nickname_required')), true);
  assert.equal(isNicknameRequired(new Error('tick_out_of_range')), false);
});

test('refusalText maps each code to its player-facing string', () => {
  const pairs = {
    nickname_required: annotations.nicknameRequired,
    match_unidentified: annotations.matchUnidentified,
    tick_out_of_range: annotations.tickOutOfRange,
    record_not_found: annotations.recordNotFound,
    invalid_mark: annotations.invalidMark,
    commentary_too_long: annotations.commentaryTooLong,
    commentary_invalid: annotations.commentaryInvalid,
    too_many_records: annotations.tooManyRecords,
    empty_record: annotations.emptyRecord,
  };
  for (const [code, text] of Object.entries(pairs)) {
    assert.equal(refusalText(new Error(code)), text, code);
  }
});

test('refusalText falls back for a foreign error and honours the caller fallback', () => {
  assert.equal(refusalText(new Error('something else')), annotations.saveFailed);
  assert.equal(refusalText(new Error('something else'), annotations.deleteFailed), annotations.deleteFailed);
});

test('every annotation string is plain and non-empty', () => {
  for (const [key, text] of Object.entries(annotations)) {
    assert.equal(typeof text, 'string', key);
    assert.ok(text.trim().length > 0, key);
    assert.ok(!/\{\w+\}/.test(text), `${key} has a placeholder`);
  }
});

test('compareRecords orders by tick, then creation, then id', () => {
  const a = rec('b', 10, '2026-12-30T10:00:00.000Z');
  const b = rec('a', 10, '2026-12-30T10:00:01.000Z');
  const c = rec('z', 5, '2026-12-30T12:00:00.000Z');
  const d = rec('a', 10, '2026-12-30T10:00:00.000Z');
  assert.deepEqual([a, b, c].sort(compareRecords).map((r) => r.id), ['z', 'b', 'a']);
  assert.deepEqual([a, d].sort(compareRecords).map((r) => r.id), ['a', 'b']);
});

test('insertRecord keeps the order and replaces an entry of the same id', () => {
  const list = [rec('x', 100), rec('y', 300)];
  const out = insertRecord(list, rec('z', 200));
  assert.deepEqual(ids(out), ['x', 'z', 'y']);
  assert.deepEqual(ids(list), ['x', 'y'], 'input unchanged');

  const moved = insertRecord(out, { ...rec('x', 400), commentary: 'moved' });
  assert.deepEqual(ids(moved), ['z', 'y', 'x']);
  assert.equal(moved.length, 3);
  assert.equal(moved[2].commentary, 'moved');
});

test('insertRecord places a same-tick record by creation time', () => {
  const list = [rec('late', 50, '2026-12-30T10:00:05.000Z')];
  const out = insertRecord(list, rec('early', 50, '2026-12-30T10:00:01.000Z'));
  assert.deepEqual(ids(out), ['early', 'late']);
});

test('removeRecord drops only the named record and leaves the input alone', () => {
  const list = [rec('x', 1), rec('y', 2)];
  assert.deepEqual(ids(removeRecord(list, 'x')), ['y']);
  assert.deepEqual(ids(removeRecord(list, 'nope')), ['x', 'y']);
  assert.equal(list.length, 2);
});

test('recordsAtTick returns exact matches in order, and restingRecord the first', () => {
  const list = [rec('b', 100, '2026-12-30T10:00:02.000Z'), rec('a', 100, '2026-12-30T10:00:01.000Z'), rec('c', 101)];
  assert.deepEqual(ids(recordsAtTick(list, 100)), ['a', 'b']);
  assert.equal(restingRecord(list, 100).id, 'a');
  assert.equal(restingRecord(list, 102), null);
  assert.deepEqual(recordsAtTick([], 5), []);
});

test('recordsCrossed is forward only, exclusive of the start and inclusive of the end', () => {
  const list = [rec('a', 10), rec('b', 20), rec('c', 20), rec('d', 30)];
  assert.deepEqual(ids(recordsCrossed(list, 10, 20)), ['b', 'c'], 'start excluded, end included');
  assert.deepEqual(ids(recordsCrossed(list, 9, 10)), ['a']);
  assert.deepEqual(recordsCrossed(list, 20, 20), [], 'standing still crosses nothing');
  assert.deepEqual(recordsCrossed(list, 30, 10), [], 'backwards crosses nothing');
});

test('recordsCrossed cannot miss a record on a large jump', () => {
  const list = [rec('a', 100), rec('b', 500), rec('c', 900)];
  assert.deepEqual(ids(recordsCrossed(list, 50, 1000)), ['a', 'b', 'c']);
  assert.deepEqual(ids(recordsCrossed(list, 100, 900)), ['b', 'c']);
});

test('recordsCrossed reports nothing twice across consecutive moves', () => {
  const list = [rec('a', 5), rec('b', 15), rec('c', 25)];
  const path = [0, 4, 10, 10, 16, 30];
  const seen = [];
  for (let i = 1; i < path.length; i++) {
    seen.push(...ids(recordsCrossed(list, path[i - 1], path[i])));
  }
  assert.deepEqual(seen, ['a', 'b', 'c']);
});

test('recordsCrossed reads an unsorted list in order', () => {
  const list = [rec('c', 25), rec('a', 5), rec('b', 15)];
  assert.deepEqual(ids(recordsCrossed(list, 0, 30)), ['a', 'b', 'c']);
});

test('the picture refusals each read as their own sentence', () => {
  const cases = {
    image_too_large: annotations.imageTooLarge,
    image_too_many_pixels: annotations.imageTooManyPixels,
    image_unsupported: annotations.imageUnsupported,
    image_unreadable: annotations.imageUnreadable,
    image_animated: annotations.imageAnimated,
    too_many_images: annotations.tooManyImages,
    image_not_found: annotations.imageNotFound,
  };
  for (const [code, text] of Object.entries(cases)) {
    assert.equal(refusalCode(code), code);
    assert.equal(refusalText(new Error(code)), text);
  }
});
