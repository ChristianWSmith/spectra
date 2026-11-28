// Tests for the spec formatters (DESIGN 7.9). Run: node --test src/lib/specformat.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { DASH } from './fmt.js';
import * as f from './specformat.js';

test('rates are integer percents, one decimal below a denominator of 20', () => {
  assert.equal(f.rate(0.5234, 40), '52%');
  assert.equal(f.rate(0.5234, 19), '52.3%');
  assert.equal(f.rate(0.5234, 20), '52%');
  assert.equal(f.rate(0.5234), '52%');
  assert.equal(f.rate(null, 40), DASH);
  assert.equal(f.rate(0, 40), '0%', 'zero is a real rate, not a dash');
});

test('ratio and per-round values are two decimals; ADR is an integer', () => {
  assert.equal(f.ratio(1.2), '1.20');
  assert.equal(f.perRound(0.6666), '0.67');
  assert.equal(f.adr(78.4), '78');
  assert.equal(f.ratio(undefined), DASH);
});

test('times are integer milliseconds', () => {
  assert.equal(f.ms(412.6), '413 ms');
  assert.equal(f.ms(NaN), DASH);
});

test('angles have one decimal and a degree sign', () => {
  assert.equal(f.angle(12.34), '12.3°');
  assert.equal(f.angle(-0.04), '-0.0°');
});

test('money and counts take a thousands separator; money has no decimals', () => {
  assert.equal(f.money(16250), '$16,250');
  assert.equal(f.money(16250.7), '$16,251');
  assert.equal(f.count(1234567), '1,234,567');
});

test('deltas are signed in the metric unit; zero carries no sign', () => {
  assert.equal(f.delta(3, ' pp'), '+3 pp');
  assert.equal(f.delta(-2.5, '%'), '−2.5%');
  assert.equal(f.delta(0, ' pp'), '0 pp');
});

test('durations: m:ss under an hour, h:mm from one hour', () => {
  assert.equal(f.duration(45), '0:45');
  assert.equal(f.duration(754.4), '12:34');
  assert.equal(f.duration(3600), '1:00');
  assert.equal(f.duration(3725), '1:02');
  assert.equal(f.duration(-1), DASH);
});

test('dates: relative under seven days, absolute otherwise', () => {
  const now = new Date(2026, 10, 28, 12, 0, 0); // 28 Nov 2026
  assert.equal(f.date(new Date(2026, 10, 26, 9, 0, 0), now), '2 d ago');
  assert.equal(f.date(new Date(2026, 10, 20, 9, 0, 0), now), '20 Nov');
  assert.equal(f.date('not a date', now), DASH);
});
