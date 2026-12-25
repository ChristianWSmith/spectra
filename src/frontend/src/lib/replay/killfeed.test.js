// killfeed.test.js — the row budgets for the kill feed (feedRowBudget) and the
// chat (chatRowBudget). Pure: no canvas. The renderer tests pin what is drawn.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { feedRowBudget, chatRowBudget } from './killfeed.js';

test('chatRowBudget: no ceiling fills the stage upward from the bottom, no cap', () => {
  assert.equal(chatRowBudget(null, 600), 27, '(600 − 8 − 18) / 22 → 26, +1');
  assert.equal(chatRowBudget(undefined, 600), 27);
  assert.equal(chatRowBudget(Number.NaN, 600), 27, 'a non-finite ceiling is no ceiling');
  assert.equal(chatRowBudget(null, 26), 1, 'a stage exactly one box tall fits one row');
  assert.equal(chatRowBudget(null, 25), 0, 'a stage under one box draws nothing');
  assert.equal(chatRowBudget(null, Number.NaN), 0, 'no stage height draws nothing');
  assert.equal(chatRowBudget(null, 10000), 454, 'a tall stage is no cap');
});

test('chatRowBudget: the top row must start at or below the ceiling', () => {
  // the newest row is at 574 (600 − 8 − 18); row count n puts the top at 574 − (n−1)·22
  assert.equal(chatRowBudget(574, 600), 1, 'the newest row alone fits exactly at the ceiling');
  assert.equal(chatRowBudget(575, 600), 0, 'a ceiling below the newest box draws nothing');
  assert.equal(chatRowBudget(552, 600), 2, 'the second row starts at 552');
  assert.equal(chatRowBudget(553, 600), 1, 'one px lower and the second row would reach above the ceiling');
  assert.equal(chatRowBudget(400, 600), 8, 'the top row starts at 420 ≥ 400; a 9th would start at 398');
  assert.equal(chatRowBudget(0, 600), 27, 'a ceiling at the stage top is the same as no ceiling');
});

test('feedRowBudget: unchanged — the floor is the bottom edge of the feed', () => {
  assert.equal(feedRowBudget(null, 600), 27);
  assert.equal(feedRowBudget(70, 600), 3, 'three boxes end at 70');
  assert.equal(feedRowBudget(69, 600), 2);
});
