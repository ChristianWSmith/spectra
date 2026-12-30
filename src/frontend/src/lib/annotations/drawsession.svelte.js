// The replay's draw mode for one match: the tool and colour picked, the drag in progress, and the
// edits to the note draft's marks (drafts.js), with a session undo and redo over those edits. The
// marks belong to the draft, so Save writes them with the text and Cancel discards them; this
// store only edits them. Pure parts (building a mark, the history, the labels) are in telestration.js.
//
// Coordinates come in as CSS px of the canvas and go through toWorld (the renderer's screenToWorld):
// { id, x, y } in world units on the layer id, or null in the gap between two floors.
import { draftOf, setDraft, subscribeDraft } from './drafts.js';
import { buildMark, createHistory, nextLabel, LABEL_TOOLS } from './telestration.js';
import { hitTest } from './geometry.js';

// A drag shorter than this many CSS px is a click: it makes no mark.
export const MIN_DRAG_PX = 4;
// The pointer's reach for a delete, and the label badge's radius, in CSS px.
export const HIT_PX = 8;
export const BADGE_PX = 10;

// createDrawSession({ matchId, toWorld, canDraw, onPause, seek }) → the session. canDraw() says whether
// the replay is at a moment that can be drawn on (paused, on the draft's frame); onPause() pauses it;
// seek(tick) moves it to the draft's moment. Entering pauses and seeks, then waits (wanted) until the
// replay reports the moment: the view calls settle() whenever its state changes.
export function createDrawSession({ matchId, toWorld, canDraw, onPause, seek }) {
  let on = $state(false);
  let wanted = $state(false);
  let tool = $state('line');
  let colour = $state('c1');
  let gesture = $state.raw(null);
  let preview = $state.raw(null);
  let draft = $state.raw(draftOf(matchId));
  let canUndo = $state(false);
  let canRedo = $state(false);
  let lastKey = draftOf(matchId)?.key ?? null;
  const history = createHistory();

  const marksNow = () => draftOf(matchId)?.marks ?? [];
  const flags = () => {
    canUndo = history.canUndo;
    canRedo = history.canRedo;
  };

  // A new draft or a cleared one starts with no history and no draw mode.
  const off = subscribeDraft(matchId, (d) => {
    draft = d;
    if (!d || d.key !== lastKey) {
      history.reset();
      exit();
    }
    lastKey = d?.key ?? null;
    flags();
  });

  function setMarks(next) {
    const cur = draftOf(matchId);
    if (cur) setDraft(matchId, { ...cur, marks: next });
  }

  function commit(next) {
    history.push(marksNow());
    setMarks(next);
    flags();
  }

  // The world size of a CSS px at a point, read from two conversions (the same as the camera's).
  function worldPx(sx, sy, w, px) {
    const w2 = toWorld(sx + px, sy);
    if (!w2 || w2.id !== w.id) return 1;
    return Math.hypot(w2.x - w.x, w2.y - w.y);
  }

  // enter() → true when draw mode is on at once. Otherwise draw mode waits for settle().
  function enter() {
    if (on) return true;
    if (!draftOf(matchId)) return false;
    onPause?.();
    wanted = true;
    if (!canDraw() && draft) seek?.(draft.tick);
    return settle();
  }

  // settle() turns a pending draw mode on once the replay rests on the draft's moment. A draft that
  // has gone drops the request.
  function settle() {
    if (on) return true;
    if (!wanted) return false;
    if (!draft) {
      wanted = false;
      return false;
    }
    if (!canDraw()) return false;
    wanted = false;
    on = true;
    gesture = null;
    preview = null;
    return true;
  }

  function exit() {
    on = false;
    wanted = false;
    gesture = null;
    preview = null;
  }

  // check() leaves draw mode when the replay has moved off the moment or started to play.
  function check() {
    if (on && !canDraw()) exit();
  }

  function toggle() {
    if (on || wanted) exit();
    else enter();
  }

  function setTool(t) {
    tool = t;
    gesture = null;
    preview = null;
  }

  function setColour(c) {
    colour = c;
  }

  function down(sx, sy) {
    if (!on) return false;
    const w = toWorld(sx, sy);
    if (!w) return true;
    const marks = marksNow();
    if (tool === 'delete') {
      const tol = worldPx(sx, sy, w, HIT_PX);
      const hit = hitTest(marks, w.id, w.x, w.y, tol, worldPx(sx, sy, w, BADGE_PX));
      if (hit) commit(marks.filter((m) => m.id !== hit.id));
      return true;
    }
    if (LABEL_TOOLS.includes(tool)) {
      const text = nextLabel(marks, tool);
      const m = text ? buildMark({ tool, colour, layer: w.id, a: [w.x, w.y], text }) : null;
      if (m) commit([...marks, m]);
      return true;
    }
    gesture = { tool, colour, layer: w.id, a: [w.x, w.y], b: [w.x, w.y], sx, sy };
    preview = buildMark({ ...gesture, b: gesture.b });
    return true;
  }

  function move(sx, sy) {
    if (!gesture) return;
    const w = toWorld(sx, sy);
    if (!w || w.id !== gesture.layer) return;
    gesture = { ...gesture, b: [w.x, w.y] };
    preview = buildMark(gesture);
  }

  function up(sx, sy) {
    if (!gesture) return;
    move(sx, sy);
    const g = gesture;
    const short = Math.hypot(sx - g.sx, sy - g.sy) < MIN_DRAG_PX;
    gesture = null;
    preview = null;
    if (short) return;
    const m = buildMark(g);
    if (m) commit([...marksNow(), m]);
  }

  // cancel() drops a drag in progress (a pointer cancel); draw mode stays on.
  function cancel() {
    gesture = null;
    preview = null;
  }

  // escape() → true when it took the key: a drag in progress is cancelled first, then draw mode
  // is left. false when draw mode is not on (the key goes on to the rest of the page).
  function escape() {
    if (!on) return false;
    if (gesture) {
      gesture = null;
      preview = null;
    } else exit();
    return true;
  }

  function undo() {
    if (!on) return false;
    const prev = history.undo(marksNow());
    if (prev) setMarks(prev);
    flags();
    return true;
  }

  function redo() {
    if (!on) return false;
    const next = history.redo(marksNow());
    if (next) setMarks(next);
    flags();
    return true;
  }

  function clear() {
    if (on && marksNow().length) commit([]);
  }

  // deleteAt(index) removes one mark of the draft by its place in the list (the toolbar's list).
  function deleteAt(index) {
    const marks = marksNow();
    if (index >= 0 && index < marks.length) commit(marks.filter((_, i) => i !== index));
  }

  return {
    get on() {
      return on;
    },
    get tool() {
      return tool;
    },
    get colour() {
      return colour;
    },
    get preview() {
      return preview;
    },
    get marks() {
      return draft?.marks ?? [];
    },
    // The note's draft as drafts.js holds it (null when no editor is open), and its moment's tick.
    get draft() {
      return draft;
    },
    get draftTick() {
      return draft ? draft.tick : null;
    },
    get wanted() {
      return wanted;
    },
    get canUndo() {
      return canUndo;
    },
    get canRedo() {
      return canRedo;
    },
    enter,
    exit,
    settle,
    check,
    toggle,
    setTool,
    setColour,
    down,
    move,
    up,
    cancel,
    escape,
    undo,
    redo,
    clear,
    deleteAt,
    destroy() {
      off();
      exit();
    },
  };
}
