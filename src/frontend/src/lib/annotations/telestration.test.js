// The telestration tools (telestration.js): the marks a drag builds, the labels, the history and
// the keys draw mode takes. Run: node --test src/lib/annotations/telestration.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { buildMark, createHistory, nextLabel, TOOLS, DRAW_BLOCKED_KEYS, isUndoKey, isRedoKey, CURVE_BEND } from './telestration.js';
import { validateMarks } from './marks.js';

const ID = '11111111-1111-4111-8111-111111111111';
const base = { colour: 'c2', layer: 'default', id: ID };

test('a drag makes a straight line and an arrow with two points', () => {
  const line = buildMark({ ...base, tool: 'line', a: [0, 0], b: [30, 40] });
  assert.equal(line.kind, 'line');
  assert.equal(line.curved, false);
  assert.equal(line.arrow, false);
  assert.deepEqual(line.points, [[0, 0], [30, 40]]);
  assert.equal(line.color, 'c2');
  assert.equal(buildMark({ ...base, tool: 'arrow', a: [0, 0], b: [1, 0] }).arrow, true);
});

test('a curve has three points, the control point off the chord, and a curved arrow keeps its head', () => {
  const c = buildMark({ ...base, tool: 'curve', a: [0, 0], b: [10, 0] });
  assert.equal(c.curved, true);
  assert.equal(c.points.length, 3);
  assert.deepEqual(c.points[0], [0, 0]);
  assert.deepEqual(c.points[2], [10, 0]);
  assert.equal(c.points[1][0], 5);
  assert.equal(c.points[1][1], Number((10 * CURVE_BEND).toFixed(2)));
  const ca = buildMark({ ...base, tool: 'curvedArrow', a: [0, 0], b: [10, 0] });
  assert.equal(ca.curved, true);
  assert.equal(ca.arrow, true);
});

test('shapes take their centre at the press and their size from the drag', () => {
  const circle = buildMark({ ...base, tool: 'circle', a: [5, 5], b: [8, 9] });
  assert.deepEqual(circle.center, [5, 5]);
  assert.equal(circle.radius, 5);
  for (const tool of ['cross', 'square', 'triangle']) {
    const m = buildMark({ ...base, tool, a: [0, 0], b: [-3, 7] });
    assert.equal(m.kind, tool);
    assert.deepEqual(m.center, [0, 0]);
    assert.equal(m.size, 14);
  }
});

test('a label is one click at the press, with its text', () => {
  const m = buildMark({ ...base, tool: 'number', a: [12, -4], text: '7' });
  assert.equal(m.kind, 'label');
  assert.deepEqual(m.at, [12, -4]);
  assert.equal(m.text, '7');
  assert.equal(buildMark({ ...base, tool: 'letter', a: [0, 0], text: 'Q' }).text, 'Q');
});

test('a gesture that would not encode makes no mark', () => {
  assert.equal(buildMark({ ...base, tool: 'line', a: [1, 1], b: [1, 1] }), null);
  assert.equal(buildMark({ ...base, tool: 'circle', a: [1, 1], b: [1, 1] }), null);
  assert.equal(buildMark({ ...base, tool: 'number', a: [0, 0], text: '100' }), null);
  assert.equal(buildMark({ ...base, tool: 'number', a: [0, 0] }), null);
  assert.equal(buildMark({ ...base, tool: 'delete', a: [0, 0], b: [1, 1] }), null);
  assert.equal(buildMark({ ...base, colour: '#ff0000', tool: 'line', a: [0, 0], b: [1, 1] }), null);
});

test('every mark a tool builds passes the codec', () => {
  const marks = [];
  for (const tool of TOOLS.filter((t) => t !== 'delete')) {
    const isLabel = tool === 'number' || tool === 'letter';
    const m = buildMark({
      tool,
      colour: 'c5',
      layer: 'default',
      a: [3.333, -2.5],
      b: [-12.345, 8.1],
      text: isLabel ? (tool === 'number' ? '3' : 'K') : undefined,
    });
    assert.ok(m, tool);
    marks.push({ ...m, id: globalThis.crypto.randomUUID() });
  }
  assert.doesNotThrow(() => validateMarks(marks));
});

test('nextLabel takes the lowest unused number or letter', () => {
  const marks = [
    { kind: 'label', text: '1' },
    { kind: 'label', text: '2' },
    { kind: 'label', text: 'A' },
    { kind: 'circle', text: undefined },
  ];
  assert.equal(nextLabel(marks, 'number'), '3');
  assert.equal(nextLabel(marks, 'letter'), 'B');
  assert.equal(nextLabel([], 'number'), '1');
  const all = Array.from({ length: 99 }, (_, i) => ({ kind: 'label', text: String(i + 1) }));
  assert.equal(nextLabel(all, 'number'), null);
});

test('history steps back and forward over snapshots, and a new edit drops the redo steps', () => {
  const h = createHistory();
  let cur = [];
  h.push(cur); // the caller records the list before each edit
  cur = ['a'];
  h.push(cur);
  cur = ['a', 'b'];
  assert.equal(h.canUndo, true);
  assert.equal(h.canRedo, false);
  cur = h.undo(cur);
  assert.deepEqual(cur, ['a']);
  cur = h.undo(cur);
  assert.deepEqual(cur, []);
  assert.equal(h.canUndo, false);
  assert.equal(h.canRedo, true);
  cur = h.redo(cur);
  assert.deepEqual(cur, ['a']);
  h.undo(cur);
  h.push(['x']);
  assert.equal(h.canRedo, false);
  assert.equal(h.redo(['y']), null);
  h.reset();
  assert.equal(h.canUndo, false);
  assert.equal(h.undo(['z']), null);
});

test('history holds at most its limit of steps', () => {
  const h = createHistory(3);
  for (let i = 0; i < 5; i++) h.push([i]);
  let steps = 0;
  let cur = [99];
  while (h.canUndo) {
    cur = h.undo(cur);
    steps++;
  }
  assert.equal(steps, 3);
  assert.deepEqual(cur, [2]);
});

test('draw mode holds back playback, speed, loop, follow and round keys; arrows and S stay live', () => {
  for (const k of [' ', ',', '.', 'l', 'L', 'f', 'F', '[', ']', '1', '0']) assert.ok(DRAW_BLOCKED_KEYS.includes(k), k);
  for (const k of ['ArrowLeft', 'ArrowRight', 's', 'x']) assert.ok(!DRAW_BLOCKED_KEYS.includes(k), k);
});

test('undo, redo and their shortcuts', () => {
  assert.equal(isUndoKey({ ctrlKey: true, key: 'z' }), true);
  assert.equal(isUndoKey({ metaKey: true, key: 'Z' }), true);
  assert.equal(isUndoKey({ ctrlKey: true, shiftKey: true, key: 'z' }), false);
  assert.equal(isRedoKey({ ctrlKey: true, shiftKey: true, key: 'z' }), true);
  assert.equal(isRedoKey({ ctrlKey: true, key: 'y' }), true);
  assert.equal(isRedoKey({ key: 'y' }), false);
  assert.equal(isUndoKey({ key: 'z' }), false);
});
