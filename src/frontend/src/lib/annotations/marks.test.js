// The mark validator and encoder (lib/annotations/marks.js) against the shared fixture that the Go
// test (internal/annotation/marks_test.go) reads too. Run: node --test src/lib/annotations/marks.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { CODES, MAX_ENCODED_BYTES, MarkError, encodeMarks, parseMarks, validateMarks } from './marks.js';

const fixture = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../test/fixtures/annotation-marks.json', import.meta.url)), 'utf8'),
);

const ID = '0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e90';
const circle = (over = {}) => ({ id: ID, kind: 'circle', layer: 'default', color: 'c1', center: [0, 0], radius: 5, ...over });

for (const c of fixture.cases.filter((x) => !x.code)) {
  test(`valid fixture: ${c.name}`, () => {
    assert.doesNotThrow(() => validateMarks(c.marks));
    if (c.canonical) assert.deepEqual(JSON.parse(encodeMarks(c.marks)), c.canonical);
  });
}

for (const c of fixture.cases.filter((x) => x.code)) {
  test(`invalid fixture: ${c.name}`, () => {
    assert.throws(
      () => validateMarks(c.marks),
      (err) => err instanceof MarkError && err.code === c.code && err.index === c.index,
    );
  });
}

test('the fixture rule codes are the ones this module exports', () => {
  const known = new Set(Object.values(CODES));
  for (const c of fixture.cases.filter((x) => x.code)) assert.ok(known.has(c.code), c.code);
});

test('an encoded record parses back to the same marks', () => {
  const marks = [circle(), { id: ID.replace('90', '91'), kind: 'label', layer: 'lower', color: 'c6', at: [1, 2], text: 'Q' }];
  const text = encodeMarks(marks);
  assert.deepEqual(parseMarks(text), validateMarks(marks));
});

test('encode rounds to two decimals and never writes negative zero', () => {
  const text = encodeMarks([{ id: ID, kind: 'label', layer: 'default', color: 'c1', at: [-0.001, 2.005], text: '1' }]);
  assert.equal(text.includes('-0'), false);
  assert.deepEqual(JSON.parse(text)[0].at, [0, 2.01]);
});

test('encode refuses a radius that rounds to zero', () => {
  assert.throws(
    () => encodeMarks([circle({ radius: 0.004 })]),
    (err) => err.code === CODES.BAD_RADIUS,
  );
});

test('encode refuses a line whose points round to the same place', () => {
  const line = { id: ID, kind: 'line', layer: 'default', color: 'c1', curved: false, arrow: true, points: [[0, 0], [0.001, 0.001]] };
  assert.throws(
    () => encodeMarks([line]),
    (err) => err.code === CODES.ZERO_LENGTH,
  );
});

test('an unknown field, including a stored time, is refused on encode too', () => {
  assert.throws(
    () => encodeMarks([circle({ start_tick: 10 })]),
    (err) => err.code === CODES.UNKNOWN_FIELD && err.index === 0,
  );
});

test('the array caps: 50 marks is the most, and a 51st is refused', () => {
  const fifty = Array.from({ length: 50 }, (_, i) => circle({ id: uuidFor(i) }));
  assert.doesNotThrow(() => validateMarks(fifty));
  assert.throws(() => validateMarks([...fifty, circle({ id: uuidFor(50) })]), (err) => err.code === CODES.TOO_MANY);
  assert.throws(() => encodeMarks([...fifty, circle({ id: uuidFor(50) })]), (err) => err.code === CODES.TOO_MANY);
});

test('parseMarks checks the byte size before parsing', () => {
  const big = ' '.repeat(MAX_ENCODED_BYTES + 1);
  assert.throws(() => parseMarks(big), (err) => err.code === CODES.TOO_LARGE);
  assert.throws(() => parseMarks('[1,'), (err) => err.code === CODES.MALFORMED);
  assert.throws(() => parseMarks('{}'), (err) => err.code === CODES.MALFORMED);
});

test('a hostile object with a prototype-style key is an unknown field, not a crash', () => {
  const bad = JSON.parse('[{"id":"' + ID + '","kind":"circle","layer":"default","color":"c1","center":[0,0],"radius":5,"__proto__":{"x":1}}]');
  assert.throws(() => validateMarks(bad), (err) => err.code === CODES.UNKNOWN_FIELD);
});

function uuidFor(i) {
  return `0b6f6a7e-3c1d-4f5a-9b8e-${String(i).padStart(12, '0')}`;
}
