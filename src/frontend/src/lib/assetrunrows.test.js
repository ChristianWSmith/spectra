// assetrunrows unit tests: the progress list's pure presentation — the
// time-left estimate (shown only once stable), its text, the count line and
// the step words of a row. Run: node --test src/lib/assetrunrows.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import * as rows from './assetrunrows.js';
import * as S from './strings/index.js';

const t = S.common;

test('estimateLeftMs: null until the read is far enough along and has run long enough', () => {
  assert.equal(rows.estimateLeftMs({ startedAt: 1000, now: 1000 + 60000, fraction: 0.01 }), null, 'below 5%');
  assert.equal(rows.estimateLeftMs({ startedAt: 1000, now: 1000 + 2000, fraction: 0.5 }), null, 'under 3 s elapsed');
  assert.equal(rows.estimateLeftMs({ startedAt: 0, now: 99999, fraction: 0.5 }), null, 'no start');
});

test('estimateLeftMs: elapsed over the fraction done, times what is left', () => {
  // 10 s elapsed at 25%: 30 s left.
  assert.equal(rows.estimateLeftMs({ startedAt: 1000, now: 11000, fraction: 0.25 }), 30000);
  assert.equal(rows.estimateLeftMs({ startedAt: 1000, now: 11000, fraction: 1 }), null, "done: nothing to estimate");
});

test('leftText: seconds, minutes, hours, and the placeholder while the estimate is null', () => {
  assert.equal(rows.leftText(null, t), t.runEstimating);
  assert.equal(rows.leftText(45000, t), '45 s left');
  assert.equal(rows.leftText(2 * 60000, t), '2 min left');
  assert.equal(rows.leftText((3600 + 300) * 1000, t), '1 h 5 min left');
});

test('countLine: counts every row and the done ones', () => {
  const items = [{ state: 'done' }, { state: 'running' }, { state: 'queued' }, { state: 'done' }];
  assert.equal(rows.countLine(items, t), '2 of 4 done');
  assert.equal(rows.countLine([], t), '0 of 0 done');
});

test('stepText: a map names its step, drawing carries the block count', () => {
  assert.equal(rows.stepText({ step: 'geometry' }, t), 'Reading geometry');
  assert.equal(rows.stepText({ step: 'floors' }, t), 'Learning floors');
  assert.equal(rows.stepText({ step: 'planning' }, t), 'Planning the picture');
  assert.equal(rows.stepText({ step: 'drawing', done: 12, total: 43 }, t), 'Making tiles, 12 of 43');
  // a later section's planning reports the drawing with no total: only the step's name
  assert.equal(rows.stepText({ step: 'drawing', done: 0, total: 0 }, t), 'Making tiles');
  assert.equal(rows.stepText({ step: 'promote' }, t), 'Saving the new data');
  assert.equal(rows.stepText({ step: '' }, t), '');
});

test('stateText: every Go state has a word, and an unknown one reads as waiting', () => {
  assert.equal(rows.stateText('running', t), 'In progress');
  assert.equal(rows.stateText('done', t), 'Done');
  assert.equal(rows.stateText('failed', t), 'Failed');
  assert.equal(rows.stateText('skipped', t), 'Not started');
  assert.equal(rows.stateText('queued', t), 'Waiting');
  assert.equal(rows.stateText('mystery', t), 'Waiting');
});

test('stepText: an import or export phase names its own step', () => {
  assert.equal(rows.stepText({ step: 'verify' }, t), 'Checking the archive');
  assert.equal(rows.stepText({ step: 'unpack' }, t), 'Unpacking the archive');
  assert.equal(rows.stepText({ step: 'hash' }, t), 'Checking the files');
  assert.equal(rows.stepText({ step: 'write' }, t), 'Writing the archive');
  assert.equal(rows.stepText({ step: 'promote' }, t), 'Saving the new data');
});
