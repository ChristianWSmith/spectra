// The high vis outline helper (lib/replay/outline.js): the two strokes, their widths and
// colours, and that the caller's stroke state comes back. Run: node --test src/lib/replay/outline.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { outlineStroke, HV_INNER, HV_OUTER, HV_STEP } from './outline.js';

// A recording context: every stroke call keeps the style and width it was made with.
function recorder() {
  const strokes = [];
  const calls = [];
  const ctx = {
    strokeStyle: '#123456',
    lineWidth: 7,
    beginPath() {
      calls.push('beginPath');
    },
    arc() {
      calls.push('arc');
    },
    stroke() {
      strokes.push({ style: this.strokeStyle, width: this.lineWidth });
      calls.push('stroke');
    },
  };
  return { ctx, strokes, calls };
}

test('the outline is a white stroke 1 px out inside a black stroke 2 px out, for a filled shape', () => {
  const { ctx, strokes } = recorder();
  outlineStroke(ctx, () => ctx.beginPath(), 0);
  assert.deepEqual(strokes, [
    { style: HV_OUTER, width: 4 * HV_STEP },
    { style: HV_INNER, width: 2 * HV_STEP },
  ]);
});

test('a stroked mark of width w gets widths w+4 (black) and w+2 (white)', () => {
  const { ctx, strokes } = recorder();
  outlineStroke(ctx, () => ctx.beginPath(), 2);
  assert.deepEqual(strokes.map((s) => s.width), [6, 4]);
});

test('the path is rebuilt for each stroke and the caller stroke state is restored', () => {
  const { ctx, calls } = recorder();
  outlineStroke(ctx, () => {
    ctx.beginPath();
    ctx.arc();
  });
  assert.deepEqual(calls, ['beginPath', 'arc', 'stroke', 'beginPath', 'arc', 'stroke']);
  assert.equal(ctx.strokeStyle, '#123456');
  assert.equal(ctx.lineWidth, 7);
});

test('light marks get the black band alone; two-tone marks get both bands', async () => {
  const { outlineBands, isLightTone } = await import('./outline.js');
  assert.deepEqual(outlineBands(false), { inner: 1, outer: 2 });
  assert.deepEqual(outlineBands(true), { inner: 0, outer: 1 });
  assert.equal(isLightTone('#ffffff'), true);
  assert.equal(isLightTone('#fff'), true);
  assert.equal(isLightTone('rgba(255, 255, 255, 0.5)'), true);
  assert.equal(isLightTone('#d0d6e0'), true);
  assert.equal(isLightTone('#fbac18'), false);
  assert.equal(isLightTone('#000'), false);
  assert.equal(isLightTone('rgba(255,70,70,0.95)'), false);
  assert.equal(isLightTone(undefined), false);
});
