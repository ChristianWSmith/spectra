// Tests for the chart house style (DESIGN 7.7). Run: node --test src/lib/echartstyle.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { withHouseStyle, FIRST_VIEW_ANIMATION_MS } from './echartstyle.js';

test('animates once on first view and never on update', () => {
  const o = withHouseStyle({});
  assert.equal(o.animation, true);
  assert.equal(o.animationDuration, FIRST_VIEW_ANIMATION_MS);
  assert.equal(o.animationDurationUpdate, 0);
});

test('legend sits top right on one line by default, and a chart can override it', () => {
  const o = withHouseStyle({});
  assert.deepEqual(o.legend, { top: 0, right: 0, orient: 'horizontal' });
  const custom = withHouseStyle({ legend: { right: 10 } });
  assert.equal(custom.legend.right, 10);
  assert.equal(custom.legend.top, 0);
});

test('gridlines are horizontal only, one pixel, and never on the category axis', () => {
  const o = withHouseStyle({ xAxis: { type: 'category' }, yAxis: { type: 'value' } });
  assert.equal(o.yAxis[0].splitLine.show, true);
  assert.equal(o.yAxis[0].splitLine.lineStyle.width, 1);
  assert.equal(o.yAxis[0].splitNumber, 5);
  assert.equal(o.xAxis[0].splitLine.show, false);
});

test('multiple y axes are styled, and the caller keeps its own values', () => {
  const o = withHouseStyle({ yAxis: [{ name: 'ADR' }, { name: 'K/D', splitNumber: 4 }] });
  assert.equal(o.yAxis.length, 2);
  assert.equal(o.yAxis[0].name, 'ADR');
  assert.equal(o.yAxis[1].splitNumber, 4);
});

test('accessibility support is on by default, and a chart can set its own aria', () => {
  assert.equal(withHouseStyle({}).aria.enabled, true);
  assert.equal(withHouseStyle({ aria: { enabled: false } }).aria.enabled, false);
});
