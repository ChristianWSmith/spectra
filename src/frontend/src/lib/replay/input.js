// M2 replay input: keyboard transport hotkeys + canvas pan/zoom.
//
// Key map: Space play/pause · , / . speed down/up · ← / → frame step ·
// Shift+← / → ±64 frames (~1 s) · [ / ] previous/next round · L toggle
// loop · F toggle follow · 1-9, 0 select (+follow) player slot · X skip
// freeze · S snapshot PNG.

import { downloadCanvasPNG } from '../download.js';
import { DRAW_BLOCKED_KEYS, isRedoKey, isUndoKey } from '../annotations/telestration.js';

// snapshot saves the canvas as replay-<matchId>-<tick>.png through the
// native save dialog (lib/save.js → download.js).
//
// Settle contract (onResult, optional): save.js's cancel contract means a
// CANCELLED save resolves "" and never rejects, so onResult is called with
// null on every non-failure settle (written OR cancelled — both are silent,
// and null lets the view clear a stale error on a retry) and with the Error
// only on a genuine failure (dialog/backend write, no PNG data). With no
// callback the failure falls back to the console — a bare caller has no
// surface of its own. The callback is view-owned, the same pattern as
// onRound/onSkipFreeze: this module stays the key OWNER, never the owner
// of the status area.
//
// renderer (optional): when the frame on screen is already sharp, its canvas is copied at
// once (renderer.sharpSnapshot) and saved with the tick it shows. Otherwise the save waits for
// the first paint whose own tiles are sharp (renderer.settleSnapshot), and takes the canvas then.
// The file is named for the tick of the picture, so the two always match.
export function snapshot(canvas, matchId, tick, onResult, renderer) {
  const sharp = renderer && renderer.sharpSnapshot ? renderer.sharpSnapshot() : null;
  let ready;
  if (sharp) ready = Promise.resolve(sharp);
  else if (renderer && renderer.settleSnapshot) {
    ready = renderer.settleSnapshot().then((t) => ({ canvas, tick: t }));
  } else ready = Promise.resolve({ canvas, tick });
  ready
    .then(({ canvas: pic, tick: t }) => downloadCanvasPNG(pic, `replay-${matchId}-${t ?? tick}.png`))
    .then(
      () => onResult?.(null),
      (e) => {
        if (onResult) onResult(e);
        else console.error('snapshot save failed:', e);
      },
    );
}

// REPEATABLE — the keys whose auto-repeat is welcome: frame stepping and
// the speed ladder. Everything else held down would strobe its action (a
// held Space/L/F/S must toggle ONCE, not on every key repeat).
const REPEATABLE = new Set(['ArrowLeft', 'ArrowRight', ',', '.']);

// isTextEntry — the focused element swallows EVERY key: a real text
// field (the loop from/to times, filter boxes), a select, a textarea or
// a contenteditable. INPUT[type=range] (the scrubber and the five volume
// faders) is deliberately NOT text entry — its native arrow handling
// owns only the ARROWS (see onKey) while Space/letters/digits keep
// working, so clicking the timeline can never leave Space dead.
function isTextEntry(e) {
  const t = e.target;
  if (!t) return false;
  const tag = t.tagName;
  if (tag === 'TEXTAREA' || tag === 'SELECT' || t.isContentEditable) return true;
  if (tag === 'INPUT') return (t.type || 'text').toLowerCase() !== 'range';
  return false;
}

// isRange — a focused slider: the arrows are its native step/scrub.
function isRange(e) {
  const t = e.target;
  return !!t && t.tagName === 'INPUT' && String(t.type || '').toLowerCase() === 'range';
}

// isControlTarget — the event landed on (or inside) a focusable control
// Space would activate natively: the native activation wins, so the key
// can never double-fire through this handler.
function isControlTarget(t) {
  if (!t) return false;
  if (typeof t.closest === 'function') return t.closest('button, a, [role=button]') != null;
  return t.tagName === 'BUTTON' || t.tagName === 'A' || t.getAttribute?.('role') === 'button';
}

// attachReplayInput wires keys + pointer pan/wheel zoom; returns {detach}.
// onRound(dir) / onSkipFreeze() hand the two VIEW-owned actions back to
// the caller (round navigation and the skip-freeze toggle persist the
// `skip_freeze` pref view-side) — this module stays the key OWNER, never
// the owner of those decisions. onSnapshotResult does the same for the S
// key's PNG save (the settle contract in snapshot above): the view owns
// the status chip, so a failed save surfaces there instead of the console.
// draw (optional) is the draw mode's adapter (annotations/drawsession.svelte.js, through the view):
// { active(), down(x, y), move(x, y), up(x, y), cancel(), escape(), undo(), redo() } in CSS px of the
// canvas. While active, a left press is a mark's gesture, not a pan; a middle press or Shift+press
// still pans; the keys draw mode holds back are refused; Escape and Ctrl+Z / Ctrl+Shift+Z / Ctrl+Y
// are its own.
// isActive (optional) gates EVERY handler — the keep-alive mini-player
// dock passes () => active: while the replay is collapsed the window
// keys (Space etc.) and the canvas pointer/wheel must be inert (audio
// and camera over the match view are a bug; the panel's own click is the
// expand path), and they come back automatically when it expands. The
// handlers stay ATTACHED (detach/re-attach would race the engine rebuild)
// — they just no-op; omitting isActive preserves the always-live behavior.
export function attachReplayInput({
  canvas,
  engine,
  renderer,
  matchId,
  slotCount,
  onRound,
  onSkipFreeze,
  onSnapshotResult,
  isActive,
  draw,
}) {
  let lastSlot = 0;
  const drawing = () => !!draw && draw.active();

  // The F-resume target mirrors the VIEW's lastFollowed: any engine
  // change reporting a follow records it, so F after a Free/Smart detour
  // resumes the player the camera was actually on — not a stale slot.
  const offChange = engine.onChange((st) => {
    if (st.followSlot != null) lastSlot = st.followSlot;
  });

  function onKey(e) {
    if (isActive && !isActive()) return; // collapsed to the mini dock
    if (drawing() && !e.defaultPrevented && !isTextEntry(e)) {
      if (isUndoKey(e)) {
        e.preventDefault();
        draw.undo();
        return;
      }
      if (isRedoKey(e)) {
        e.preventDefault();
        draw.redo();
        return;
      }
    }
    if (e.metaKey || e.ctrlKey || e.altKey) return; // browser/app shortcuts
    // A focused component that already handled the key wins (a
    // role=button row preventDefaults its own Space).
    if (e.defaultPrevented) return;
    if (isTextEntry(e)) return; // typing swallows every key
    if (e.repeat && !REPEATABLE.has(e.key)) return; // no strobing toggles
    if (e.key === ' ' && isControlTarget(e.target)) return; // native activation
    if (isRange(e) && e.key.startsWith('Arrow')) return; // native scrub/fader step
    if (drawing()) {
      if (e.key === 'Escape') {
        if (draw.escape()) e.preventDefault();
        return;
      }
      if (DRAW_BLOCKED_KEYS.includes(e.key)) {
        e.preventDefault();
        return;
      }
    }
    switch (e.key) {
      case ' ':
        e.preventDefault();
        engine.toggle();
        break;
      case ',':
        engine.stepSpeed(-1);
        break;
      case '.':
        engine.stepSpeed(1);
        break;
      case 'ArrowLeft':
        e.preventDefault();
        engine.step(e.shiftKey ? -64 : -1);
        break;
      case 'ArrowRight':
        e.preventDefault();
        engine.step(e.shiftKey ? 64 : 1);
        break;
      case '[':
        onRound?.(-1);
        break;
      case ']':
        onRound?.(1);
        break;
      case 'l':
      case 'L':
        engine.toggleLoop();
        break;
      case 'f':
      case 'F':
        engine.setFollow(engine.state.followSlot == null ? lastSlot : null);
        break;
      case 'x':
      case 'X':
        onSkipFreeze?.();
        break;
      case 's':
      case 'S':
        snapshot(canvas, matchId, engine.state.tick, onSnapshotResult, renderer);
        break;
      default: {
        // Player slots: 1-9 are slots 0-8, 0 is slot 10 (only in a
        // match that HAS ten slots — a 9-player match has no slot 9).
        let slot = -1;
        if (e.key >= '1' && e.key <= '9') slot = Number(e.key) - 1;
        else if (e.key === '0' && slotCount > 9) slot = 9;
        if (slot >= 0 && slot < slotCount) {
          lastSlot = slot;
          engine.setFollow(slot);
        }
      }
    }
  }

  // Pointer pan (middle-drag, the pan of every radar view) — panning the map
  // clears follow so the camera is free again. (The WHEEL is different:
  // zooming keeps follow and scales around the followed player — renderer
  // zoomAt.) Shift+drag and a touch drag pan too, for a trackpad or a screen
  // with no middle button; a plain left press never pans.
  let panning = false;
  let lastX = 0;
  let lastY = 0;

  // The canvas-local CSS px of a pointer event.
  function local(e) {
    const r = canvas.getBoundingClientRect();
    return [e.clientX - r.left, e.clientY - r.top];
  }

  // drawGesture: a left press that began a mark in draw mode; its moves and its release belong to
  // the draw mode until the release. Its press never releases the follow or starts a pan.
  let drawGesture = false;

  function onPointerDown(e) {
    if (isActive && !isActive()) return; // collapsed: no pan, no follow release
    const drawNow = drawing();
    if (drawNow && e.button === 0 && !e.shiftKey) {
      drawGesture = true;
      canvas.setPointerCapture(e.pointerId);
      draw.down(...local(e));
      return;
    }
    const middle = e.button === 1;
    const touch = e.button === 0 && e.pointerType === 'touch';
    if (!middle && !touch && !(e.button === 0 && e.shiftKey)) return;
    // A middle press: no browser autoscroll (the radars' pan rule).
    if (middle) e.preventDefault();
    panning = true;
    lastX = e.clientX;
    lastY = e.clientY;
    if (engine.state.followSlot != null) engine.setFollow(null);
    canvas.setPointerCapture(e.pointerId);
  }

  // endPan clears the drag and releases the pointer capture. Idempotent:
  // safe after a failed move, and on a pointerup/cancel with no drag.
  function endPan(pointerId) {
    panning = false;
    try {
      canvas.releasePointerCapture(pointerId);
    } catch {
      /* already released */
    }
  }

  // Each move moves the camera at once (panBy is synchronous, so no movement
  // is lost) and asks for ONE paint on the next animation frame (requestDraw
  // paints the latest camera). A mouse reports 125 to 1000 moves a second: a
  // synchronous paint per move repainted the whole replay several times in one
  // display frame. A throw in the synchronous pan path (panBy → onUserCamera →
  // spatial refresh) must not leave the drag latched: the catch ends the pan
  // and releases the capture, so the cursor and clicks recover. The paint runs
  // later, in the frame callback, so a paint error is no longer caught here; it
  // surfaces as an uncaught error, and the next pointerup still ends the drag.
  function onPointerMove(e) {
    if (drawGesture) {
      draw.move(...local(e));
      return;
    }
    if (!panning) return;
    try {
      renderer.panBy(e.clientX - lastX, e.clientY - lastY);
      lastX = e.clientX;
      lastY = e.clientY;
      renderer.requestDraw();
    } catch (err) {
      endPan(e.pointerId);
      console.error('replay pan failed; drag ended:', err);
    }
  }

  function onPointerUp(e) {
    if (drawGesture) {
      drawGesture = false;
      draw.up(...local(e));
      try {
        canvas.releasePointerCapture(e.pointerId);
      } catch {
        /* already released */
      }
      return;
    }
    if (!panning) return;
    endPan(e.pointerId);
  }

  function onPointerCancel(e) {
    if (drawGesture) {
      drawGesture = false;
      draw.cancel();
      return;
    }
    onPointerUp(e);
  }

  function onWheel(e) {
    if (isActive && !isActive()) return; // collapsed: inert (no preventDefault either)
    e.preventDefault();
    const rect = canvas.getBoundingClientRect();
    renderer.zoomAt(
      e.deltaY < 0 ? 1.15 : 1 / 1.15,
      e.clientX - rect.left,
      e.clientY - rect.top,
    );
    renderer.requestDraw();
  }

  window.addEventListener('keydown', onKey);
  canvas.addEventListener('pointerdown', onPointerDown);
  canvas.addEventListener('pointermove', onPointerMove);
  canvas.addEventListener('pointerup', onPointerUp);
  canvas.addEventListener('pointercancel', onPointerCancel);
  canvas.addEventListener('wheel', onWheel, { passive: false });

  return {
    detach() {
      offChange();
      window.removeEventListener('keydown', onKey);
      canvas.removeEventListener('pointerdown', onPointerDown);
      canvas.removeEventListener('pointermove', onPointerMove);
      canvas.removeEventListener('pointerup', onPointerUp);
      canvas.removeEventListener('pointercancel', onPointerCancel);
      canvas.removeEventListener('wheel', onWheel);
    },
  };
}
