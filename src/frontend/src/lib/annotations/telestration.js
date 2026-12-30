// Telestration, pure: the drawing tools of the replay's draw mode and the session history of the
// marks a note's draft holds. No DOM, no renderer (node --test runs it).
//
// A drag makes a mark from its start point a and its end point b, both in world units on one
// layer. The mark the gesture builds is checked by the codec (marks.js validateMark), so a mark
// that would not encode is never made: the builder returns null and nothing is drawn.
import { validateMark, MarkError } from './marks.js';
import { COLOR_KEYS } from './palette.js';

// The toolbar's tools, in order. 'delete' removes the topmost mark under the pointer.
export const TOOLS = Object.freeze([
  'line',
  'arrow',
  'curve',
  'curvedArrow',
  'circle',
  'cross',
  'square',
  'triangle',
  'number',
  'letter',
  'delete',
]);

// A tool that places a single label with one click (no drag).
export const LABEL_TOOLS = Object.freeze(['number', 'letter']);

// The curve's bend: the control point sits this far off the chord, as a share of its length.
export const CURVE_BEND = 0.25;
// The history keeps this many steps back; older steps are dropped.
export const HISTORY_LIMIT = 100;

const UUID = () => globalThis.crypto.randomUUID();

// nextLabel(marks, tool) → the label a new number or letter takes: the lowest value not on the
// notes' marks yet ('1'…'99' for numbers, 'A'…'Z' for letters). null when all of them are used.
export function nextLabel(marks, tool) {
  const used = new Set(marks.filter((m) => m.kind === 'label').map((m) => m.text));
  if (tool === 'number') {
    for (let n = 1; n <= 99; n++) if (!used.has(String(n))) return String(n);
    return null;
  }
  for (let c = 65; c <= 90; c++) {
    const ch = String.fromCharCode(c);
    if (!used.has(ch)) return ch;
  }
  return null;
}

// buildMark({ tool, colour, layer, a, b, text, id }) → a canonical mark, or null when the gesture
// makes no valid mark (a zero-length drag, a label with no text left, an unknown tool).
//   a, b      [x, y] world points (b is the drag's end; ignored by labels)
//   text      the label text for number and letter
//   id        the mark's UUID (minted when absent)
export function buildMark({ tool, colour, layer, a, b, text, id }) {
  if (!COLOR_KEYS.includes(colour)) return null;
  const base = { id: id ?? UUID(), layer, color: colour };
  let raw;
  const dx = b ? b[0] - a[0] : 0;
  const dy = b ? b[1] - a[1] : 0;
  const len = Math.hypot(dx, dy);
  switch (tool) {
    case 'line':
    case 'arrow':
      raw = { ...base, kind: 'line', curved: false, arrow: tool === 'arrow', points: [a, b] };
      break;
    case 'curve':
    case 'curvedArrow': {
      // The control point is the chord's midpoint pushed to one side, so the curve bends.
      const mx = a[0] + dx / 2 - dy * CURVE_BEND;
      const my = a[1] + dy / 2 + dx * CURVE_BEND;
      raw = { ...base, kind: 'line', curved: true, arrow: tool === 'curvedArrow', points: [a, [mx, my], b] };
      break;
    }
    case 'circle':
      raw = { ...base, kind: 'circle', center: a, radius: len };
      break;
    case 'cross':
    case 'square':
    case 'triangle':
      // The span is the drag's larger side, so the far corner or tip lands where the pointer ends.
      raw = { ...base, kind: tool, center: a, size: 2 * Math.max(Math.abs(dx), Math.abs(dy)) };
      break;
    case 'number':
    case 'letter':
      if (typeof text !== 'string') return null;
      raw = { ...base, kind: 'label', at: a, text };
      break;
    default:
      return null;
  }
  try {
    return validateMark(raw, 0);
  } catch (e) {
    if (e instanceof MarkError) return null;
    throw e;
  }
}

// createHistory() → { push(marks), undo(current), redo(current), reset(), canUndo, canRedo }.
// Snapshots of a mark list. push records the list as it was before an edit; undo and redo take the
// list as it is now and return the one to restore, or null when there is nothing to step to.
// Any new push drops the redo steps.
export function createHistory(limit = HISTORY_LIMIT) {
  let past = [];
  let future = [];
  return {
    push(before) {
      past.push(before.slice());
      if (past.length > limit) past.shift();
      future = [];
    },
    undo(current) {
      if (!past.length) return null;
      future.push(current.slice());
      return past.pop();
    },
    redo(current) {
      if (!future.length) return null;
      past.push(current.slice());
      return future.pop();
    },
    reset() {
      past = [];
      future = [];
    },
    get canUndo() {
      return past.length > 0;
    },
    get canRedo() {
      return future.length > 0;
    },
  };
}

// Keys that a draw mode holds back: playback, speed, loop, follow and the round keys. Arrows (frame
// steps), S (snapshot) and X (skip freeze) stay live.
export const DRAW_BLOCKED_KEYS = Object.freeze([' ', ',', '.', 'l', 'L', 'f', 'F', '[', ']', '1', '2', '3', '4', '5', '6', '7', '8', '9', '0']);

// isUndoKey(e) / isRedoKey(e): the editing shortcuts of draw mode. Ctrl or Cmd with Z (Shift+Z
// redoes), or Ctrl+Y.
export function isUndoKey(e) {
  return !!(e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && String(e.key).toLowerCase() === 'z';
}
export function isRedoKey(e) {
  if (!(e.ctrlKey || e.metaKey) || e.altKey) return false;
  const k = String(e.key).toLowerCase();
  return (k === 'z' && e.shiftKey) || (k === 'y' && !e.shiftKey);
}
