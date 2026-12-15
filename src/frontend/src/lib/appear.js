// Appear animations: content fades and rises in as it arrives, from one MutationObserver on the
// document body. Nothing is written per component: a page, panel or row that is added to the DOM
// animates by itself, including user components and dialogs, menus and toasts mounted outside #app.
// Only arrivals animate. Moves, reorders and removals are Svelte's, and nothing is re-inserted.
//
//   * data-no-animate on an element exempts it and everything inside it (the replay view uses it).
//   * built-in exclusions, each for what it would break: SVG and canvas (drawn in their own
//     coordinates), ECharts instances and Monaco (both measure their box when they start, so a
//     moving ancestor would skew them). A container that holds one of those gets opacity only.
//   * table rows and sticky or positioned elements get opacity only: a transform moves a row
//     out of its cell and re-anchors a fixed box's children.
//   * reduced motion and the Settings switch (the kvstore pref 'appearance', cached in
//     localStorage like the colorblind mode) turn it off. No-op where element.animate is missing.
// DATA-BOUNDARY-EXCEPTION-9 — Five pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
//
// Flicker guards: a parent that animated a child in the last second skips further arrivals, so
// content that is replaced on every refresh does not blink; nothing animates inside the element
// being typed in.
import { getPref } from './services.js';

const KEY = 'spectra:animations'; // localStorage cache: 'system' | 'on' | 'off'
const PREF = 'animations'; // kvstore key
const MODES = new Set(['system', 'on', 'off']);
const INPUT_WINDOW_MS = 500; // arrivals this soon after a click or key are the user's doing

const DURATION_MS = 160;
const RISE_PX = 6;
const REPEAT_WINDOW_MS = 1000; // a parent that animated a child this recently skips arrivals
const STAGGER_CAP_MS = 200; // siblings arriving together start up to this far apart in total
const BATCH_CAP = 60; // more arrivals than this in one batch: animate their parents, not each one

const FADE = [{ opacity: 0 }, { opacity: 1 }];
const FULL = [
  { opacity: 0, translate: `0 ${RISE_PX}px` },
  { opacity: 1, translate: '0 0' },
];

// The app's hide classes (style.css): a pane hidden with one of these has a box and is visibility
// hidden, so its becoming visible is an arrival. Defined once here.
export const HIDE_CLASSES = ['warm-hidden'];

const SKIP = 'svg, canvas, [_echarts_instance_], .monaco-editor';
const INSIDE_SKIP = 'canvas, [_echarts_instance_], .monaco-editor';
const NO_TRANSLATE_TAGS = new Set(['TR', 'TBODY', 'THEAD', 'TFOOT', 'TD', 'TH']);

let mode = getAppear();
let lastInputAt = -Infinity;
let started = false;
const lastAnimated = new WeakMap(); // parent element → time it last animated a child

// normalizeAppear maps anything to a mode. 'system' follows the OS reduced-motion setting, 'on'
// animates even when it is set, 'off' never animates. Unset and corrupt values are 'system'.
export function normalizeAppear(v) {
  return MODES.has(v) ? v : 'system';
}

// getAppear reads the pre-paint cache; absent or unreadable → 'system'.
export function getAppear() {
  try {
    return normalizeAppear(localStorage.getItem(KEY));
  } catch {
    /* private mode / disabled storage — fall through to the default */
  }
  return 'system';
}

// systemReducesMotion is true when the OS asks for reduced motion (the Settings hint shows it).
export function systemReducesMotion() {
  return globalThis.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true;
}

// applyAppear sets the mode and mirrors it into the cache. Takes effect on the next arrival,
// without a reload.
export function applyAppear(v) {
  mode = normalizeAppear(v);
  try {
    localStorage.setItem(KEY, mode);
  } catch {
    /* non-fatal — the choice still applies for this session */
  }
  return mode;
}

// reconcileAppear re-reads the durable kvstore pref after boot and applies it when it differs
// from the cached value (the kvstore wins). Failures keep what is in effect.
export async function reconcileAppear() {
  let stored;
  try {
    stored = await getPref(PREF);
  } catch {
    return mode; // bindings unavailable — keep what is in effect
  }
  const want = normalizeAppear(stored);
  if (want !== mode) return applyAppear(want);
  return want;
}

// startAppear begins observing the body. Called once from main.js after mount, so the initial
// boot render is not animated.
export function startAppear() {
  if (started || typeof MutationObserver !== 'function') return;
  started = true;
  // The user's own input: clicks and non-typing keys open a row or switch a tab, and the
  // arrivals they cause are not a refresh (passive, so they never delay the input).
  const mark = () => (lastInputAt = performance.now());
  document.addEventListener('pointerdown', mark, { capture: true, passive: true });
  document.addEventListener(
    'keydown',
    (e) => {
      if (!isTextTarget(e.target)) mark();
    },
    { capture: true, passive: true },
  );
  new MutationObserver(onMutations).observe(document.body, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['class', 'style', 'hidden', 'open'],
    attributeOldValue: true,
  });
}

// isTextTarget: is the event's target a field the user types into?
function isTextTarget(el) {
  return !!el?.matches?.('textarea, select, input:not([type=checkbox]):not([type=radio]):not([type=button]):not([type=submit]):not([type=range]):not([type=file]), [contenteditable]:not([contenteditable=false])');
}

// typingScope returns the region a text field has focus in (null when no text field is focused).
function typingScope() {
  const a = document.activeElement;
  if (!a) return null;
  const text =
    a.isContentEditable ||
    a.matches('textarea, select, input:not([type=checkbox]):not([type=radio]):not([type=button]):not([type=submit]):not([type=range]):not([type=file])');
  if (!text) return null;
  return a.closest('form, [role="dialog"], [role="listbox"], [role="search"], section, .view') || document.body;
}

// eligible reports whether an arrival may animate at all. Built-in exclusions and the escape
// hatch live here; `opacityOnly` is set for elements whose own box must not move.
function eligible(el) {
  if (!el.isConnected || el.closest('[data-no-animate]') || el.closest(SKIP)) return false;
  // Premounted panes arrive hidden: nothing to show yet, so nothing to animate.
  if (isHidden(el)) return false;
  const scope = typingScope();
  if (scope && (scope.contains(el) || el.contains(document.activeElement))) return false;
  return true;
}

function opacityOnly(el) {
  if (NO_TRANSLATE_TAGS.has(el.tagName)) return true;
  const pos = getComputedStyle(el).position;
  if (pos === 'fixed' || pos === 'absolute' || pos === 'sticky') return true;
  return !!el.querySelector(INSIDE_SKIP);
}

// hasAncestorIn: is any ancestor of el in the set? (Only the outermost arrival animates.)
function hasAncestorIn(el, set) {
  for (let p = el.parentElement; p; p = p.parentElement) if (set.has(p)) return true;
  return false;
}

// isHidden: does the element carry one of the app's hide markers right now?
function isHidden(el) {
  if (el.hasAttribute('hidden') || el.style.display === 'none') return true;
  return HIDE_CLASSES.some((c) => el.classList.contains(c));
}

// becameVisible: did this one attribute change show its element? Cheap by design: the old value
// is a string test, and only the four watched attributes reach it. Charts and live views write
// style constantly, so anything that is not a hide marker going away returns false at once.
function becameVisible(rec) {
  const el = rec.target;
  const old = rec.oldValue;
  if (old === null) return false;
  switch (rec.attributeName) {
    case 'hidden':
      return !el.hasAttribute('hidden');
    case 'open':
      return false; // see onMutations: an added open is checked against its old value there
    case 'class':
      return HIDE_CLASSES.some((c) => old.includes(c)) && !isHidden(el);
    case 'style':
      return old.includes('display') && /display:\s*none/.test(old) && el.style.display !== 'none';
    default:
      return false;
  }
}

function onMutations(records) {
  if (mode === 'off' || typeof Element.prototype.animate !== 'function') return;
  if (mode === 'system' && systemReducesMotion()) return;
  const removed = new Set();
  const added = new Set();
  const shown = new Set();
  for (const r of records) {
    if (r.type === 'attributes') {
      const el = r.target;
      if (r.attributeName === 'open') {
        // open added on a disclosure or dialog: the old value was null, the new one is set.
        if (r.oldValue === null && el.hasAttribute('open') && (el.tagName === 'DETAILS' || el.tagName === 'DIALOG')) shown.add(el);
      } else if (becameVisible(r)) {
        shown.add(el);
      }
      continue;
    }
    for (const n of r.removedNodes) if (n instanceof Element) removed.add(n);
    for (const n of r.addedNodes) if (n instanceof Element) added.add(n);
  }
  // Still connected and not also removed in this batch (a move or reorder is not an arrival).
  const live = new Set([...added].filter((n) => n.isConnected && !removed.has(n)));
  // A pane that became visible. display: contents has no box, so its children animate instead.
  for (const el of shown) {
    if (!el.isConnected || el.closest('[data-no-animate]')) continue;
    const display = getComputedStyle(el).display;
    if (display === 'contents') for (const c of el.children) live.add(c);
    else live.add(el);
  }
  // Outermost arrivals only: a page arrives as one piece.
  const top = [...live].filter((n) => !hasAncestorIn(n, live));
  if (!top.length) return;

  // Group siblings by parent, so their stagger is per group.
  const groups = new Map();
  for (const n of top) {
    const p = n.parentElement;
    if (!groups.has(p)) groups.set(p, []);
    groups.get(p).push(n);
  }
  // Units are what one decision covers: a parent's siblings together, or, above the cap, the
  // parents themselves (the arrivals are not animated one by one).
  const units = [];
  if (top.length > BATCH_CAP) {
    for (const p of groups.keys()) {
      if (p && p !== document.body && p !== document.documentElement && eligible(p)) {
        units.push({ owner: p.parentElement, els: [{ el: p, delay: 0 }] });
      }
    }
  } else {
    for (const [owner, nodes] of groups) {
      const ok = nodes.filter(eligible);
      if (!ok.length) continue;
      const step = Math.min(12, STAGGER_CAP_MS / Math.max(1, ok.length - 1));
      units.push({ owner, els: ok.map((el, i) => ({ el, delay: Math.round(i * step) })) });
    }
  }

  const now = performance.now();
  for (const { owner, els } of units) {
    const userCaused = now - lastInputAt < INPUT_WINDOW_MS;
    if (owner && !userCaused && now - (lastAnimated.get(owner) ?? -Infinity) < REPEAT_WINDOW_MS) continue;
    if (owner) lastAnimated.set(owner, now);
    for (const { el, delay } of els) run(el, delay);
  }
}

// run starts the fade and rise. The backwards fill hides a staggered element until its turn;
// nothing is left behind when it finishes.
function run(el, delay) {
  if (typeof el.animate !== 'function') return;
  // A new table row: its cells' contents get the full fade and rise (a row itself moves nothing),
  // so an expanded row is visible. A cell with no element children fades as a whole.
  if (el.tagName === 'TR') {
    for (const cell of el.cells) {
      const targets = cell.children.length ? [...cell.children] : [cell];
      for (const t of targets) {
        if (t.matches(SKIP) || t.querySelector(INSIDE_SKIP)) continue;
        const frames = t === cell ? FADE : FULL;
        t.animate(frames, { duration: DURATION_MS, delay, easing: 'ease-out', fill: 'backwards' });
      }
    }
    return;
  }
  const frames = opacityOnly(el) ? FADE : FULL;
  el.animate(frames, { duration: DURATION_MS, delay, easing: 'ease-out', fill: 'backwards' });
}
