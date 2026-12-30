import './compile-worker-node.mjs';
// jsdom driver for HeatmapLayer: the floor-mismatch overlay gate, the
// region drill (bare click + rubber-band drag) and its selection overlay.
//
// Pins the owner's hybrid-timing rule: the radar image follows the LIVE
// floor selection immediately, while the raster overlay draws only while
// the live floor index equals the one the raster was fetched for
// (`layer === gridLayer`) — a floor switch clears the raster from view
// until Regenerate, other pending filter changes on the same floor keep
// it visible, and the no-pack / single-layer (selector-hidden) fallbacks
// keep drawing exactly as before.
//
// The drill pins both gesture shapes: a bare press (down + up, no move —
// the pre-drag click) emits the CELL under the cursor, while a drag past
// the 4px threshold shows the `.heat-selbox` overlay and emits the world
// box it spans AS DRAWN (owner fix 2026-11-16: no clip to the raster, no
// anchor-cell fallback — the old clip/fallback existed only to serve the
// view's cell pad). Every emission carries its gesture tag ('cell' |
// 'drag'), which is what tells the view to pad grid.pad to a clicked cell
// only. Pointer events are constructed on dom.window — jsdom's
// PointerEvent is NOT in the driver's global copy list.
//
// jsdom has no canvas renderer and no image decoder, so the driver
// records what the component paints: getContext returns a recording 2d
// context (drawImage sources distinguish the offscreen overlay canvas
// from the radar image, and the pan/zoom section reads each drawImage's
// destination rectangle), and a fake Image records every requested radar
// file with an immediately-resolved decode().
//
// Section T pins the pan/zoom wiring (lib/radarview.js): the wheel
// zooms-to-cursor and is preventDefault-ed, the middle-button drag
// translates the draw, the left-drag drill still emits the region world
// box through the COMPOSED transform while zoomed (and never the
// unzoomed one), and neither gesture reads or emits anything else.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node --conditions browser test/heatmap-layer.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { copyClosure, freshCache } from './copy-closure.mjs';

// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable"), so
// the driver adds it for every svelte specifier before anything imports
// one (same hook as replay.dom.mjs).
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    return nextResolve(specifier, context);
  },
});

const { JSDOM } = await import('jsdom');
const { compile, compileModule } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync } = await import('node:fs');
const { join } = await import('node:path');
const { pathToFileURL } = await import('node:url');

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, {
      value: dom.window[k],
      configurable: true,
      writable: true,
    });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

// jsdom has no ResizeObserver (bind:clientWidth) — a no-op stub plus a
// fixed content width so the device-pixel backing store gets a real size
// instead of jsdom's permanent 0.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
// IntersectionObserver stub: records each observer and its observed element
// so the visibility section can fire the hidden → visible transition by hand.
globalThis.__ioInstances = [];
globalThis.IntersectionObserver = class {
  constructor(cb) {
    this.cb = cb;
    this.el = null;
    this.disconnected = false;
    globalThis.__ioInstances.push(this);
  }
  observe(el) {
    this.el = el;
  }
  unobserve() {}
  disconnect() {
    this.disconnected = true;
  }
};
// jsdom has no layout: getBoundingClientRect is all zeros, which the
// click path refuses (rect.width <= 0). A fixed 1024×1024 rect at the
// origin keeps the click mapping deterministic: client (x, y) → image
// space (x, y), and W = H = 1024 (the harness pack's radar size), so
// toWorld reads (x − 50, 50 − y) for its pos_x/pos_y/scale.
dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = function () {
  return { left: 0, top: 0, right: 1024, bottom: 1024, width: 1024, height: 1024, x: 0, y: 0 };
};
try {
  Object.defineProperty(dom.window.Element.prototype, 'clientWidth', {
    configurable: true,
    get() {
      return 644;
    },
  });
} catch {
  // jsdom's own (0) stays — the assertions below don't depend on size.
}

// Recording 2d context: every drawImage source is pushed (the overlay is
// an offscreen HTMLCanvasElement; the radar is the fake Image), and
// fillRect counts background/plain-grid paints. The pan/zoom pins also
// read the draw's DESTINATION rectangle (imageArgs — the scaled and
// translated draw the view applies).
const draws = [];
const imageArgs = [];
// The plain backdrop of a map without a picture (fillNoPicture): its fillStyle and rect.
const backdrops = [];
let fills = 0;
globalThis.__draws = draws;
globalThis.__fills = () => fills;
const ctxCache = new WeakMap();
function makeCtx() {
  return {
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 1,
    imageSmoothingEnabled: false,
    imageSmoothingQuality: 'low',
    clearRect() {},
    fillRect(x, y, w, h) {
      fills++;
      backdrops.push({ fillStyle: this.fillStyle, args: [x, y, w, h] });
    },
    drawImage(src, ...rest) {
      draws.push(src);
      imageArgs.push({ src, args: rest });
    },
    beginPath() {},
    moveTo() {},
    lineTo() {},
    stroke() {},
    strokeRect() {},
    save() {},
    restore() {},
    createImageData(w, h) {
      return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) };
    },
    putImageData() {},
  };
}
dom.window.HTMLCanvasElement.prototype.getContext = function () {
  if (!ctxCache.has(this)) ctxCache.set(this, makeCtx());
  return ctxCache.get(this);
};

// Fake Image: records every requested radar file and resolves decode at
// once — pins "the new floor's image loads immediately" without a real
// decoder (jsdom has none).
const imgSrcs = [];
globalThis.__imgSrcs = imgSrcs;
class FakeImage {
  set src(v) {
    this._src = v;
    imgSrcs.push(v);
  }
  get src() {
    return this._src;
  }
  decode() {
    return Promise.resolve(this);
  }
}
globalThis.Image = FakeImage;
dom.window.Image = FakeImage;

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const dir = freshCache('heatmap-layer');
mkdirSync(join(dir, 'components'), { recursive: true });
const compileTo = (src, filename, out) =>
  writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);

// Plain-ESM deps copied verbatim so the component's relative imports
// keep resolving at the new location: heatramp.js (the field→pixels
// raster pass) and components/mapxform.js (makeTransform — the harness
// builds its pack fixtures through the same reader the app uses).
writeFileSync(join(dir, 'heatramp.js'), readFileSync('src/lib/heatramp.js', 'utf8'));
writeFileSync(
  join(dir, 'components', 'mapxform.js'),
  readFileSync('src/lib/components/mapxform.js', 'utf8'),
);
// radartiles.js and radarsurface.js: the radar tile reader and the tile geometry the
// layer draws the map from (mapxform.js imports the reader too).
for (const f of ['radartiles.js', 'radarsurface.js']) {
  writeFileSync(
    join(dir, 'components', f),
    readFileSync(join('src/lib/components', f), 'utf8'),
  );
}
// zonefootprint.js: HeatmapLayer's zone-outline reader (plain ESM, no imports).
writeFileSync(
  join(dir, 'components', 'zonefootprint.js'),
  readFileSync('src/lib/components/zonefootprint.js', 'utf8'),
);
// zoneunion.js: the convex-region helpers zonefootprint.js trims zone outlines with.
writeFileSync(
  join(dir, 'components', 'zoneunion.js'),
  readFileSync('src/lib/components/zoneunion.js', 'utf8'),
);
// zonelabel.js: the label placer HeatmapLayer's drawZones calls (imports zonefootprint.js).
writeFileSync(
  join(dir, 'components', 'zonelabel.js'),
  readFileSync('src/lib/components/zonelabel.js', 'utf8'),
);
// heatkinds.js is HeatmapLayer's drill predicate (heatRegionTakesBBox);
// heatselect.js is its pointer/selection math — both plain ESM with no
// further app imports beyond heatkinds' own chain (replay/landmarks.js →
// rounds.js → nav.js …), copied as a closure so a new import never breaks it.
// radarview.js: the shared pan/zoom helper the layer's wheel/middle
// handlers and draw wire to (plain ESM, no imports).
// viewstate.svelte.js: the registry the layer's per-map pan/zoom record
// lives in (runes — compiled as a module, like chartcolors.svelte.js).
writeFileSync(join(dir, 'radarview.js'), readFileSync('src/lib/radarview.js', 'utf8'));
// rafcoalesce.js: the burst-coalescing seam the layer's draw effect marks
// through — a frame's first mark paints synchronously, marks landing before
// that frame's rAF collapse into one coalesced paint (plain ESM, no imports).
writeFileSync(join(dir, 'rafcoalesce.js'), readFileSync('src/lib/rafcoalesce.js', 'utf8'));
writeFileSync(
  join(dir, 'viewstate.svelte.js'),
  compileModule(readFileSync('src/lib/viewstate.svelte.js', 'utf8'), {
    filename: 'viewstate.svelte.js',
    generate: 'client',
  }).js.code,
);
// chartcolors.svelte.js: the colorblind-mode read (runes, so compiled) over its plain half.
writeFileSync(join(dir, 'chartcolors.js'), readFileSync('src/lib/chartcolors.js', 'utf8'));
writeFileSync(
  join(dir, 'chartcolors.svelte.js'),
  compileModule(readFileSync('src/lib/chartcolors.svelte.js', 'utf8'), {
    filename: 'chartcolors.svelte.js',
    generate: 'client',
  }).js.code,
);
mkdirSync(join(dir, 'replay'), { recursive: true });
copyClosure({ dir, entries: ['heatkinds.js', 'heatselect.js', 'rounds.js', 'replay/landmarks.js', 'replay/expflags.js'] });
compileTo(
  // plumbing (Strings Stage 3): the component imports the strings catalog
  // — resolve it from the real tree (the compiled file sits in components/).
  readFileSync('src/lib/components/HeatmapLayer.svelte', 'utf8').replace(
    "from '../strings/index.js'",
    `from '${pathToFileURL('src/lib/strings/index.js').href}'`,
  ),
  'HeatmapLayer.svelte',
  join(dir, 'components', 'HeatmapLayer.js'),
);
compileTo(
  readFileSync('test/heatmap-layer.harness.svelte', 'utf8'),
  'heatmap-layer.harness.svelte',
  join(dir, 'harness.js'),
);

const { mount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);
// The viewstate instance the LAYER imports (the same file URL its
// compiled import resolves to): the pan/zoom pins seed and reset the
// registry the component actually reads.
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
const target = document.createElement('div');
document.body.appendChild(target);
mount(mod.default, { target });

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
await sleep();

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const isOverlay = (src) => src instanceof dom.window.HTMLCanvasElement;
const overlayDraws = () => draws.filter(isOverlay).length;
const lastSrc = () => imgSrcs[imgSrcs.length - 1] || '';
const reset = () => {
  draws.length = 0;
  imageArgs.length = 0;
  imgSrcs.length = 0;
  backdrops.length = 0;
  fills = 0;
};
// The RADAR's draw destination: the [dx, dy, dw, dh] the view transformed the fit geometry
// into (the backdrop of the map's frame — no picture is drawn on a map without tiles). The
// pins below read z = dw/bw and the translation straight off it.
const radarDest = () => backdrops.filter((b) => b.fillStyle === '#0a0d12').at(-1)?.args;

console.log('A. matched floors: raster drawn over the live floor image');
check('overlay raster is drawn', overlayDraws() > 0, String(overlayDraws()));
check('no radar image is requested (a map without tiles has no picture file)', imgSrcs.length === 0, lastSrc());
check('the live floor frame is the plain backdrop', !!radarDest(), String(fills));
check('background was painted', fills >= 1, String(fills));

console.log('B. floor switch (layer=1, gridLayer=0): image flips, raster clears');
reset();
globalThis.__set(1, 0);
await sleep();
check('no raster overlay while the floors mismatch', overlayDraws() === 0, String(overlayDraws()));
check('the new floor is drawn at once (its backdrop, no image request)', !!radarDest() && imgSrcs.length === 0, String(fills));
check('the view still repaints (backdrop)', fills > 0, String(fills));

console.log('C. Regenerate on the new floor (gridLayer := layer): raster returns');
reset();
globalThis.__set(1, 1);
await sleep();
check('overlay raster is drawn again', overlayDraws() > 0, String(overlayDraws()));
check('regenerate does not reload the image', imgSrcs.length === 0, String(imgSrcs.length));

console.log('D. same-floor pending raster (kind/spacing change) stays visible');
reset();
globalThis.__newGrid(); // a fresh raster object on the same floor
await sleep();
check('overlay still drawn (gate is floor-only)', overlayDraws() > 0, String(overlayDraws()));

console.log('E. no-pack fallback (plain grid) unaffected by the gate');
reset();
globalThis.__setPack(null);
await sleep();
check('overlay drawn on the no-pack fallback', overlayDraws() > 0, String(overlayDraws()));
check('plain-grid background painted', fills >= 1, String(fills));

console.log('F. single-layer pack (selector hidden) unaffected by the gate');
reset();
globalThis.__setPack(globalThis.__singlePack);
await sleep();
check('overlay drawn on the single-layer pack', overlayDraws() > 0, String(overlayDraws()));

console.log('G. before first Generate: no grid, no raster (whatever the floor)');
reset();
globalThis.__setGrid(null);
await sleep();
check('no overlay without a fetched grid', overlayDraws() === 0, String(overlayDraws()));
check('backdrop still drawn', fills > 0, String(fills));
reset();
globalThis.__set(1, 0); // floor clicked before any Generate
await sleep();
check('still no overlay (floor mismatch + no grid)', overlayDraws() === 0, String(overlayDraws()));

console.log('H. Heatmaps view: the round-range <option> labels use roundScoreLabel (source pin)');
// The two round selects (Rounds from / Rounds to) are Heatmaps' only
// round pickers; the match-view wave standardised every round <option>
// on the canonical `RD<n> | <ct>-<t>` label (roundScoreLabel, lib/
// rounds.js — the helper Utility and Combat also render through), so the
// view must COMPOSE through it and never re-spell the format itself.
// No driver mounts the Heatmaps VIEW (heatmap-layer.dom.mjs drives
// components/HeatmapLayer.js), so this is a source pin over the view —
// mounting it would drag in the whole service surface for two <option>
// strings.
// The view's markup and controls live in the card; the panel is the thin wrapper that owns the match reads.
const heatSrc = readFileSync('src/lib/components/HeatmapCard.svelte', 'utf8');
// The control group is the SHARED component (HM-ZONES item 5): HeatmapCard and the
// three Zones panels all render HeatControls.svelte, so every markup pin on a control
// field (the round pickers, the toolbar, the floor select, the zones checkbox) reads
// ctrlSrc — the card keeps the radar, the legend, the float cluster and the drill.
const ctrlSrc = readFileSync('src/lib/components/HeatControls.svelte', 'utf8');
const panelSrc = readFileSync('src/lib/builtins/match/HeatmapsPanel.svelte', 'utf8');
// The shared heatmap logic (pad, arrival filter, kd polarity, default gen) lives in heatmapshared.js.
const sharedSrc = readFileSync('src/lib/heatmapshared.js', 'utf8');
// The score is the stored match_round_score (HeatControls' roundScores prop, read through roundScoreAt).
const scoreLabelCalls = (ctrlSrc.match(/roundScoreLabel\(r\.number, roundScoreAt\(roundScores, r\.number\)\)/g) || []).length;
check(
  'both round-range options render roundScoreLabel(r.number, roundScoreAt(roundScores, r.number))',
  scoreLabelCalls === 2,
  String(scoreLabelCalls),
);
check(
  'no hand-spelled RD{r.number} option label survives',
  !/RD\{r\.number\}/.test(ctrlSrc),
  '',
);
check(
  'roundScoreLabel comes from lib/rounds.js (the control group imports it directly; components use module paths)',
  /import \{[^}]*\broundScoreLabel\b[^}]*\} from '\.\.\/rounds\.js'/.test(ctrlSrc),
  '',
);

// The Heatmaps VIEW's load-failure alert is dismissible in place too
// (PRODUCT.md "Every error indication is dismissible") — a source pin
// again, for the same reason as H: no driver mounts Heatmaps.svelte, so
// building a mount harness for one ✕ would drag in the whole service
// surface. The shape pinned is the canonical idiom: the ✕ lives INSIDE
// p.error[role="alert"] and clears the `error` state variable (the
// generate-path retry already cleared it — this covers the mount-time
// failure path).
const errBlock = /\{#if error\}([\s\S]*?)\{\/if\}/.exec(heatSrc)?.[1] || '';
check(
  'Heatmaps error alert carries the ✕ that clears `error` in place',
  /<ErrorBanner/.test(errBlock) &&
    /ondismiss=\{\(\) => \(error = ''\)\}/.test(errBlock),
  errBlock.replace(/\s+/g, ' ').slice(0, 160),
);

// --- Region clicks and drags ------------------------------------------------
//
// The click path: client px → image space (the stubbed 1024×1024 rect) →
// toWorld (the pack transform: pos_x −50, pos_y 50, scale 1) → the grid
// cell containing the point. One click at client (10, 10) lands at world
// (−40, 40): col = floor((−40 − (−50)) / 25) = 0, row = floor((40 −
// (−50)) / 25) = 3 over the 4×4 fixture spanning [−50, 50]² — the raw cell
// [−50, −25] × [25, 50]. HeatmapLayer emits the CELL; the view pads it by
// grid.pad on the way into the drill (source-pinned in J below).
//
// Pointer events are built on dom.window: jsdom's PointerEvent exists but
// is NOT in the driver's global copy list (:49-56), so `new PointerEvent`
// would throw. Svelte 5 delegates pointer events, so everything bubbles.
const pe = (type, x, y, opts = {}) =>
  new dom.window.PointerEvent(type, { clientX: x, clientY: y, bubbles: true, button: 0, pointerId: 1, ...opts });

// A BARE CLICK: pointerdown + pointerup at the same point, no move — the
// gesture the map accepted before the drag existed (and what a user's
// normal click still is). Sub-threshold by construction, so the component
// takes the cell path.
const clickCanvas = (x, y) => {
  const canvas = document.querySelector('canvas.heat-canvas');
  canvas.dispatchEvent(pe('pointerdown', x, y));
  canvas.dispatchEvent(pe('pointerup', x, y));
};

// Gesture primitives — the driver dispatches them directly so a check can
// assert MID-gesture state (the overlay is up, no region yet) before the
// release resolves it. Svelte batches DOM updates, so callers await sleep()
// after a burst before querying the overlay.
const dragStart = (x, y) => document.querySelector('canvas.heat-canvas').dispatchEvent(pe('pointerdown', x, y));
const dragMove = (x, y) => document.querySelector('canvas.heat-canvas').dispatchEvent(pe('pointermove', x, y));
const dragEnd = (x, y) => document.querySelector('canvas.heat-canvas').dispatchEvent(pe('pointerup', x, y));
const cancelGesture = () => document.querySelector('canvas.heat-canvas').dispatchEvent(pe('pointercancel', 0, 0));

// A full DRAG: down at (x0, y0), the intermediate moves, up at (x1, y1) —
// one settled gesture (the caller reads regions/overlay after it resolves).
const dragCanvas = async (x0, y0, x1, y1, moves = []) => {
  dragStart(x0, y0);
  for (const [mx, my] of moves) dragMove(mx, my);
  dragMove(x1, y1);
  dragEnd(x1, y1);
  await sleep();
};

// The selection overlay (only rendered mid-drag).
const selBox = () => document.querySelector('.heat-selbox');
const selBoxRect = (el) => {
  const s = (el && el.getAttribute('style')) || '';
  const n = (k) => Number.parseFloat((new RegExp(`(?:^|;)\\s*${k}:\\s*(-?[\\d.]+)px`).exec(s) || [])[1]);
  return { left: n('left'), top: n('top'), width: n('width'), height: n('height') };
};

console.log('I. region click: emits the cell; a bbox-less kind drills nowhere');
reset();
globalThis.__set(0, 0);
globalThis.__setGrid(null);
await sleep();
globalThis.__regions.length = 0;
clickCanvas(10, 10);
check(
  'no region before any Generate (no grid → no drill)',
  globalThis.__regions.length === 0,
  String(globalThis.__regions.length),
);
// The crosshair (canvas.heat-canvas's stylesheet cursor) and the "Drag a box"
// title both PROMISE a bbox that yields a result — so with no raster yet, even
// a drillable kind (kills here) must show neither: a pre-generate drag lands
// no region (the check above) and must not look like it would.
const preGenCanvas = document.querySelector('canvas.heat-canvas');
check(
  'pre-generate: the drill affordance is off (no "Drag a box" title, inline default cursor)',
  !!preGenCanvas && /No region drill/.test(preGenCanvas.title) && preGenCanvas.style.cursor === 'default',
  preGenCanvas ? `${preGenCanvas.title} / ${preGenCanvas.style.cursor}` : 'no canvas',
);
globalThis.__newGrid();
await sleep();

globalThis.__setKind('kills');
await sleep();
globalThis.__regions.length = 0;
clickCanvas(10, 10);
const hit = globalThis.__regions[0];
check(
  'kills: the click emits exactly one region',
  globalThis.__regions.length === 1,
  String(globalThis.__regions.length),
);
check(
  'kills: the raw cell under the cursor (the view pads it — J)',
  hit &&
    hit.bbox.minX === -50 && hit.bbox.maxX === -25 &&
    hit.bbox.minY === 25 && hit.bbox.maxY === 50,
  JSON.stringify(hit && hit.bbox),
);
check(
  "kills: the click is tagged source 'cell' (only a cell gets grid.pad — J)",
  hit && hit.source === 'cell',
  String(hit && hit.source),
);
const canvasEl = document.querySelector('canvas.heat-canvas');
check('kills: drill affordance present (title)', /Drag a box/.test(canvasEl.title), canvasEl.title);
check(
  'kills: no inline cursor override (the stylesheet crosshair stands)',
  canvasEl.style.cursor === '',
  canvasEl.style.cursor,
);

// heatRegionTakesBBox(kind) === false → the click must not navigate.
// HeatmapLayer hides the affordance AND drops the callback; Heatmaps'
// onRegion carries the same gate (the nav backstop) — pinned in J.
globalThis.__regions.length = 0;
globalThis.__setKind('presence');
await sleep();
clickCanvas(10, 10);
check(
  'presence: the click emits NO region (no bbox → no drill)',
  globalThis.__regions.length === 0,
  String(globalThis.__regions.length),
);
check('presence: title states the drill is off', /No region drill/.test(canvasEl.title), canvasEl.title);
check(
  'presence: cursor affordance removed (inline default)',
  canvasEl.style.cursor === 'default',
  canvasEl.style.cursor,
);
globalThis.__setKind('kills');
await sleep();

console.log('J. Heatmaps.onRegion source pins: cell-only pad expansion + the no-bbox no-nav gate');
// No driver mounts the Heatmaps VIEW (mounting it would drag in the whole
// service surface), so its region composition is source-pinned here — the
// same precedent as section H.
const onRegionSrc = /function onRegionClick\([^)]*\)\s*\{([\s\S]*?)\n  \}/.exec(heatSrc)?.[1] || '';
check('onRegion body located in Heatmaps.svelte', onRegionSrc.length > 200, String(onRegionSrc.length));
check(
  'the gate reads heatRegionTakesBBox(src.kind) — generic, never a kind name',
  /heatRegionTakesBBox\(src\.kind\)/.test(onRegionSrc),
);
check(
  'bbox-less kinds return BEFORE replayHash (no navigation)',
  onRegionSrc.includes('!carries') &&
    onRegionSrc.indexOf('return;') >= 0 &&
    onRegionSrc.indexOf('return;') < onRegionSrc.indexOf('onRegion('),
  `return@${onRegionSrc.indexOf('return;')} onRegion@${onRegionSrc.indexOf('onRegion(')}`,
);
check(
  'the cell bbox expands by grid.pad on all four sides — ONLY for a cell emission',
  /source === 'cell' && grid && Number\.isFinite\(grid\.pad\) \? grid\.pad : 0/.test(sharedSrc) &&
    /bbox\.minX - pad/.test(onRegionSrc) &&
    /bbox\.minY - pad/.test(onRegionSrc) &&
    /bbox\.maxX \+ pad/.test(onRegionSrc) &&
    /bbox\.maxY \+ pad/.test(onRegionSrc),
);
check(
  'a drag is never padded — its applied rect is the drawn bbox verbatim',
  !/source === 'drag' \?/.test(onRegionSrc) &&
    !/pad = grid && Number\.isFinite/.test(onRegionSrc) &&
    /source === 'cell'/.test(sharedSrc),
);
check(
  'regionNote states the APPLIED rect — never the raw cell',
  /regionNote = S\.fill\(S\.heatmaps\.bboxLabel, \{\s*x0: Math\.round\(applied\.minX\)/.test(onRegionSrc) &&
    !/regionNote = S\.fill\(S\.heatmaps\.bboxLabel, \{\s*x0: Math\.round\(bbox\.minX\)/.test(onRegionSrc),
);

console.log('K. stale raster: the arrival reads the generating settings (source pin)');
// Owner ruling — "query what's displayed": while the dirty banner is up
// (live controls changed, raster not regenerated), the drill must still
// open the population the RASTER on screen depicts. The generating
// settings are captured with the fetch (generate → gen), stored with the
// raster in the viewstate record, and read through the `src` derived —
// no harness mounts the view, so these are source pins (same precedent
// as H/J).
const norm = heatSrc.replace(/\s+/g, ' ');
check(
  'src falls back to the live controls ONLY when no generating settings exist',
  /const src = \$derived\(gen \|\| \{ kind, player, team, roundFrom, roundTo \}\)/.test(norm),
);
check(
  'onRegion composes every arrival key from src (never the live controls)',
  /heatRegionFilter\(src\.kind, \{ player: src\.player, side: src\.team, roundFrom: src\.roundFrom, roundTo: src\.roundTo, steamIds: src\.steamIds,? \}\)/.test(
    sharedSrc.replace(/\s+/g, ' '),
  ) && !/heatRegionFilter\(kind,/.test(onRegionSrc) && onRegionSrc.includes('regionFilter(src, value, source, grid)'),
);
check(
  'the generating settings are captured with the fetch and stored with the raster',
  /const genSel = \{ kind, player, team, roundFrom, roundTo, steamIds: teamIds \}/.test(norm) &&
    norm.includes('gen = genSel;') &&
    norm.includes('gen = null;') &&
    // The record ends `..., gen, showZones` (showZones rides the record since
    // 2026-12-12, zones off by default — heatDefaults).
    /remember\(k, \{[^}]*gen, showZones \}\)/.test(norm) &&
    /gen: null,/.test(sharedSrc),
);

console.log('L. signed kd cell: the emitted value carries the sign');
// A kd grid is SIGNED (heatmap.go combineSignedHeatmaps: kills − deaths);
// the harness paints whatever fixture it is handed, so the driver swaps in
// a signed raster with the value under test at cell (col 0, row 3) — the
// cell the standard click lands in. The value is the POST-SMEAR cell the
// overlay draws (row 0 at grid.minY — the same indexing the click math
// uses), so what the view reads is what the user sees.
const mkSigned = (v) => ({
  kind: 'kd',
  w: 4,
  h: 4,
  max: 5,
  samples: 100,
  pad: 450,
  minX: -50,
  maxX: 50,
  minY: -50,
  maxY: 50,
  cells: Array.from({ length: 16 }, (_, i) => (i === 12 ? v : 0)),
});
globalThis.__setKind('kd');
await sleep();
for (const v of [5, -5, 0]) {
  globalThis.__setGrid(mkSigned(v));
  await sleep();
  globalThis.__regions.length = 0;
  clickCanvas(10, 10);
  const r = globalThis.__regions[0];
  const label =
    v > 0 ? 'positive (killers stood here)' : v < 0 ? 'negative (victims fell here)' : 'zero (no signal)';
  check(`kd cell value ${label} is emitted as-is`, r && r.value === v, String(r && r.value));
  check(
    `kd bbox stays the raw cell for ${label} (the view pads it)`,
    r &&
      r.bbox.minX === -50 && r.bbox.maxX === -25 &&
      r.bbox.minY === 25 && r.bbox.maxY === 50,
    JSON.stringify(r && r.bbox),
  );
}
// A click OUTSIDE the raster's own cells: no cell exists there, so the
// value is MISSING (undefined) — never a fabricated 0 (the kd sign rule
// reads missing as "no signal" → either endpoint).
globalThis.__setGrid(mkSigned(5));
await sleep();
globalThis.__regions.length = 0;
clickCanvas(500, 500);
const out = globalThis.__regions[0];
check(
  'outside the raster the value is missing (undefined), not 0',
  out && 'value' in out && out.value === undefined,
  JSON.stringify(out),
);

console.log('M. kd sign → cats mapping (source pin over Heatmaps.onRegion)');
// The override lives at the click site (Heatmaps.onRegion) — heatRegionCats
// keeps its pinned ['kills'] default for kd (heatkinds.test.js untouched).
const onRegionNorm = onRegionSrc.replace(/\s+/g, ' ');
const sharedNorm = sharedSrc.replace(/\s+/g, ' ');
check(
  'onRegion receives the cell value AND the gesture source',
  /function onRegionClick\(\w+, value, source\)/.test(heatSrc),
);
check(
  'kd maps value > 0 → cats kills, value < 0 → cats deaths',
  /if \(heatKindSigned\(src\.kind\)\)/.test(sharedNorm) &&
    /v > 0 \? \['kills'\] : \['deaths'\]/.test(sharedNorm),
);
check(
  'a 0 / missing cell → cats kills+deaths (either endpoint, killRoleFor → any)',
  /Number\.isFinite\(v\) && v !== 0 \? \(v > 0 \? \['kills'\] : \['deaths'\]\) : \['kills', 'deaths'\]/.test(
    sharedNorm,
  ),
);

console.log('N. progress presentation outside a cell (owner ruling, source pin)');
// No driver mounts the Heatmaps VIEW (mounting it would drag in the
// whole service surface), so the progress display's PLACEMENT is
// source-pinned here — the same precedent as H/J/K. The rule
// (PRODUCT.md "### Defaults"): outside a table cell a progress display
// is a centered ring/spinner with its details text underneath, and a
// horizontal control row cannot be "centered" — so the display lives in
// its own row AFTER the toolbar closes, never inside it. (V8b moved the
// toolbar AND this row onto the card together; the row's relation to the
// toolbar — its own, beneath — is what these checks pin.)
const toolbarAt = ctrlSrc.indexOf('<div class="toolbar heat-controls">');
check('the toolbar is present', toolbarAt >= 0, String(toolbarAt));
// No inline progress row: a run in flight is the frame's spinner over the whole panel (the
// inner content is hidden under it), so neither the card nor the control group carries one.
check(
  'no inline progress display: the in-flight run is the frame spinner',
  !/<StatusChip block progress=/.test(heatSrc) && !/<StatusChip block progress=/.test(ctrlSrc),
  '',
);
// The busy-button exemption: the Generate button keeps its plain
// "Generating…" label — no spinner or ring is ever rendered INSIDE it.
check(
  'Generate button keeps its plain busy label (busy-button exemption)',
  /\{loading \? S\.heatmaps\.generating : grid \? S\.heatmaps\.regenerate : S\.heatmaps\.generate\}/.test(heatSrc) &&
    !/<button[^>]*>[\s\S]{0,120}?chip-(spin|ring)/.test(heatSrc),
  '',
);

console.log('O. rubber-band drag: overlay while held, region on release');
// The gesture has two shapes (heatselect.js): a BARE PRESS (down + up with
// under 4px of movement) keeps the old cell drill; a DRAG past the
// threshold draws .heat-selbox and emits the world box it spans AS DRAWN
// (owner fix 2026-11-16 — re-pinned here: no clip to the raster, no
// anchor-cell fallback, and the emission is tagged 'drag' so the view
// never pads it; grid.pad is the clicked cell's splat reach only). The
// overlay's presence therefore means "this release selects a region" — a
// sub-threshold wobble draws nothing. All geometry runs over the harness
// fixture: the 1024×1024 stub rect, transform pos_x −50 / pos_y 50 /
// scale 1, the 4×4 grid over [−50, 50]² (cells i + 1).
reset();
globalThis.__regions.length = 0; // section L's out-of-raster click left one behind
globalThis.__set(0, 0);
globalThis.__setKind('kills');
globalThis.__newGrid();
await sleep();

// A settled drag (10,10) → (510,510): the overlay is up while the button
// is held, and NOTHING is emitted until the release resolves it.
dragStart(10, 10);
dragMove(510, 510);
await sleep();
{
  const box = selBox();
  check('drag: the selection overlay is present while held', !!box, box ? 'found' : 'missing');
  const r = selBoxRect(box);
  check(
    'drag: the overlay carries its CSS-px geometry (left/top/width/height)',
    r.left === 10 && r.top === 10 && r.width === 500 && r.height === 500,
    JSON.stringify(r),
  );
  check(
    'drag: no region is emitted mid-gesture (the release decides)',
    globalThis.__regions.length === 0,
    String(globalThis.__regions.length),
  );
}
dragEnd(510, 510);
await sleep();
{
  const hit = globalThis.__regions[0];
  check(
    'drag: the release emits exactly one region',
    globalThis.__regions.length === 1,
    String(globalThis.__regions.length),
  );
  // Corners (10,10) → world (−40, 40) and (510,510) → (460, −460): the
  // region is the DRAWN box on every side (re-pinned 2026-11-16: the old
  // expectation clipped it to the raster's [−50, 50]² bounds, and the view
  // padded THAT — both halves died with the pad-on-drag fix; a 'cell'
  // emission is the only one the view pads, source-pinned in J).
  check(
    'drag: the region is the drawn world box AS-IS (no raster clip)',
    hit &&
      hit.bbox.minX === -40 && hit.bbox.maxX === 460 &&
      hit.bbox.minY === -460 && hit.bbox.maxY === 40,
    JSON.stringify(hit && hit.bbox),
  );
  check(
    "drag: the emission is tagged source 'drag' (the view pads it never)",
    hit && hit.source === 'drag',
    String(hit && hit.source),
  );
  check(
    'drag: the anchor cell value rides along (the kd sign source)',
    hit && hit.value === 13,
    String(hit && hit.value),
  );
  check('drag: the overlay is gone after release', !selBox(), selBox() ? 'still present' : '');
}

// Under the threshold the gesture is a click: no overlay is ever drawn and
// the release emits the CELL, exactly as the map did before the drag.
globalThis.__regions.length = 0;
dragStart(10, 10);
dragMove(13, 13); // 3px — below DRAG_THRESHOLD_PX (4)
await sleep();
check('sub-threshold: no overlay is drawn for a 3px nudge', !selBox(), selBox() ? 'present' : '');
dragEnd(13, 13);
await sleep();
{
  const hit = globalThis.__regions[0];
  check(
    'sub-threshold: the release emits the single cell, tagged cell (the pre-drag click)',
    globalThis.__regions.length === 1 &&
      hit &&
      hit.source === 'cell' &&
      hit.bbox.minX === -50 && hit.bbox.maxX === -25 &&
      hit.bbox.minY === 25 && hit.bbox.maxY === 50,
    JSON.stringify(hit && hit.bbox),
  );
}

// The threshold boundary is inclusive: 4px CROSSES it, so the overlay goes
// up and the release takes the region path.
globalThis.__regions.length = 0;
dragStart(10, 10);
dragMove(14, 14);
await sleep();
{
  const r = selBoxRect(selBox());
  check(
    'threshold: a 4px move crosses it — the overlay goes up (4×4 box)',
    r.width === 4 && r.height === 4,
    JSON.stringify(r),
  );
}
dragEnd(14, 14);
await sleep();
{
  const hit = globalThis.__regions[0];
  check(
    'threshold: the release takes the region path (the 4px box, not the cell)',
    globalThis.__regions.length === 1 &&
      hit &&
      hit.bbox.minX === -40 && hit.bbox.maxX === -36 &&
      hit.bbox.minY === 36 && hit.bbox.maxY === 40,
    JSON.stringify(hit && hit.bbox),
  );
}

// The overlay is clamped to the canvas: a gesture running off the map still
// reports a box that never spills past the edge (the wrap clips anyway —
// the clamp keeps the numbers honest).
globalThis.__regions.length = 0;
dragStart(10, 10);
dragMove(4000, 4000);
await sleep();
{
  const r = selBoxRect(selBox());
  check(
    'clamp: the overlay stops at the canvas edge (never spills)',
    r.left === 10 && r.top === 10 && r.width === 1014 && r.height === 1014,
    JSON.stringify(r),
  );
}
// pointercancel (window blur, a stolen pointer) abandons the gesture: the
// overlay clears and nothing is emitted.
cancelGesture();
await sleep();
check('cancel: the overlay clears without emitting', !selBox() && globalThis.__regions.length === 0,
  `${selBox() ? 'overlay' : ''} ${globalThis.__regions.length} region(s)`);

// A bbox-less kind (presence) never even STARTS a gesture — the gate runs at
// pointerdown, so there is no overlay to show and no region to emit.
globalThis.__setKind('presence');
await sleep();
globalThis.__regions.length = 0;
dragStart(10, 10);
dragMove(510, 510);
await sleep();
check('presence: a drag draws no overlay (no drill → no gesture)', !selBox(), selBox() ? 'present' : '');
dragEnd(510, 510);
await sleep();
check(
  'presence: a drag emits NO region (no bbox → no drill)',
  globalThis.__regions.length === 0,
  String(globalThis.__regions.length),
);
globalThis.__setKind('kills');
await sleep();

// A gesture that NEVER reaches the raster (re-pinned 2026-11-16, owner
// fix Q2): the HONEST RAW RECT is emitted as-is — a selection over no
// data queries exactly what was drawn and may return nothing, which is
// the truth. The old anchor-cell fallback (a cell under the drag start,
// which the view then padded into playable space) is GONE: it invented a
// region the user never drew.
globalThis.__regions.length = 0;
dragStart(500, 500); // world (450, −450) — outside the [−50, 50]² raster
dragMove(900, 900);
dragEnd(900, 900);
await sleep();
{
  const hit = globalThis.__regions[0];
  check(
    'miss: the off-raster drag still emits exactly one region',
    globalThis.__regions.length === 1,
    String(globalThis.__regions.length),
  );
  check(
    'miss: the region is the RAW drawn rect — never the anchor cell',
    hit &&
      hit.bbox.minX === 450 && hit.bbox.maxX === 850 &&
      hit.bbox.minY === -850 && hit.bbox.maxY === -450 &&
      hit.source === 'drag',
    JSON.stringify(hit),
  );
  check(
    'miss: the anchor value is MISSING (out of raster — never a fabricated 0)',
    hit && 'value' in hit && hit.value === undefined,
    JSON.stringify(hit && hit.value),
  );
  check('miss: the overlay is gone after release', !selBox(), selBox() ? 'present' : '');
}

// A perfectly straight drag (zero width) is still a DRAG: it emits the
// line-shaped DRAWN box verbatim — no clip, no cell substitution
// (re-pinned 2026-11-16: the old expectation clipped minY to the
// raster's −50 edge; the raw gesture's minY is the drag's own −460, and
// the view pads a 'cell' only — J).
globalThis.__regions.length = 0;
dragStart(10, 10);
dragMove(10, 510);
dragEnd(10, 510);
await sleep();
{
  const hit = globalThis.__regions[0];
  check(
    'straight drag: a zero-width drag emits the drawn line verbatim (never a cell)',
    globalThis.__regions.length === 1 &&
      hit &&
      hit.bbox.minX === -40 && hit.bbox.maxX === -40 &&
      hit.bbox.minY === -460 && hit.bbox.maxY === 40,
    JSON.stringify(hit && hit.bbox),
  );
}

// --- O2: known-region fixture over the REAL de_cache meta ------------------
// The owner's repro map: pos_x −2000, pos_y 3250, scale 5.5, 1024² radar →
// world x ∈ [−2000, 3632], y ∈ [−2382, 3250]; the defect box sat in the
// map's NON-playable top-left margin (the art's opaque content starts at
// y = 2288 — margins thinner than the 450u cell pad). The old pipeline
// clipped/substituted the drawn rect (intersectGrid + the anchor-cell
// fallback) and Heatmaps padded whatever came out by grid.pad, so a margin
// box queried a rect that reached into the map. Both halves are gone: the
// component emits the drawn rect tagged 'drag', and the view pads only a
// 'cell' (source-pinned in J) — so the rects below ARE what the view
// queries. The transform is read through the SAME makeTransform copy the
// harness builds its packs with.
{
  const { makeTransform } = await import(
    pathToFileURL(join(dir, 'components', 'mapxform.js')).href
  );
  const meta = {
    transform: { pos_x: -2000, pos_y: 3250, scale: 5.5 },
    radar: { width: 1024, height: 1024 },
  };
  globalThis.__setPack({ meta, transform: makeTransform(meta), base: '/api/mappack/de_cache' });
  await sleep();

  // Drag A — a known px rect (10, 20) → (210, 320). Hand-computed corners
  // (world = px·5.5 + pos_x, pos_y − py·5.5): (10, 20) → (−1945, 3140);
  // (210, 320) → (−845, 1490).
  globalThis.__regions.length = 0;
  await dragCanvas(10, 20, 210, 320);
  {
    const hit = globalThis.__regions[0];
    check(
      'de_cache: the drawn px rect maps to its hand-computed world corners',
      globalThis.__regions.length === 1 &&
        hit &&
        hit.bbox.minX === -1945 && hit.bbox.minY === 1490 &&
        hit.bbox.maxX === -845 && hit.bbox.maxY === 3140,
      JSON.stringify(hit && hit.bbox),
    );
    check(
      "de_cache: the view receives exactly that rect — tagged 'drag', never ±450",
      hit && hit.source === 'drag',
      String(hit && hit.source),
    );
  }

  // Drag B — the NON-playable regression: a drag confined to world
  // y > 2288 (above the art's opaque content) may never reach INTO
  // playable space (y ≤ 2288). px (0, 0) → (100, 174): world y runs
  // 3250 → 3250 − 174·5.5 = 2293. With the old pad the query would have
  // been minY 1843 (deep inside the map) and maxY 3700 (off the map).
  globalThis.__regions.length = 0;
  await dragCanvas(0, 0, 100, 174);
  {
    const hit = globalThis.__regions[0];
    check(
      'non-playable: the emitted rect never reaches into playable space (y ≤ 2288)',
      hit && hit.bbox.minY > 2288 && hit.bbox.maxY <= 3250,
      JSON.stringify(hit && hit.bbox),
    );
    check(
      'non-playable: the emitted rect IS the drawn rect (maxY ≤ drawn maxY, no pad)',
      hit &&
        hit.bbox.minX === -2000 && hit.bbox.maxX === -1450 &&
        hit.bbox.minY === 2293 && hit.bbox.maxY === 3250,
      JSON.stringify(hit && hit.bbox),
    );
  }
}

// The overlay's STYLE is an owner ruling too (match-view V8f, restating
// row 22's "never side colors"): a selection is the user's own gesture,
// not a team, so it must not borrow --ct/--t — it renders WHITE (the
// "no side" mark: white is never a side colour in the design language),
// and a dashed border is already spoken for (provenance chips, the
// halftime separator). The old accent-orange spelling is retired with
// this ruling. CSS-text pin, econ-tables precedent — no driver asserts
// rendered CSS.
const m3a = readFileSync('public/style-m3a.css', 'utf8');
const selRule = /\.heat-selbox\s*\{[^}]*\}/.exec(m3a)?.[0] || '';
check('selbox rule exists (public/style-m3a.css)', selRule.length > 0, selRule);
check(
  'selbox: solid WHITE outline + low-alpha white fill, never side colours, accent or dashes',
  /border: 1px solid #fff/.test(selRule) &&
    /background: rgba\(255, 255, 255, 0\.\d+\)/.test(selRule) &&
    !/var\(--ct\)|var\(--t\)|var\(--accent\)|dashed/.test(selRule),
  selRule,
);
check(
  'selbox: pointer-events none (the overlay can never eat the gesture it draws)',
  /pointer-events: none/.test(selRule),
  selRule,
);

// --- Heatmaps layout wave (C16 + C18) --------------------------------------
//
// Still SOURCE pins: no driver mounts the Heatmaps VIEW (the precedent of
// H/J/K/N — mounting it would drag in the whole service surface). Pinned
// here is the lead-ruled layout: the floor BUTTON group became one native
// select; the heatmap CONTENT AND the filter controls (toolbar + progress
// row) now share the single card (V8b reversed C18 — section N's
// toolbar/progress pins above stay green); the empty-state hint line is
// gone (V8c); the floating bottom-right cluster carries Generate + Save
// image (V8e, extended by W17 — the toolbar lost its Generate button to
// the cluster); and the view's rows center on one axis with a height cap
// on the radar block — CSS text, the econ-tables/replay ruleBody
// precedent, since no driver asserts rendered CSS.
console.log('P. Heatmaps view: floor <select>, controls+content card, floating Generate+Save, centered rows, height cap');

{
  const floorAt = ctrlSrc.indexOf('id="heat-floor"');
  const floorBlock =
    /<select class="input" id="heat-floor"[\s\S]*?<\/select>/.exec(ctrlSrc)?.[0] || '';
  const short = (s) => s.replace(/\s+/g, ' ').slice(0, 140);
  check(
    'floor control = ONE native select bound to the live layer index, labelled by for/id',
    floorAt > 0 &&
      /bind:value=\{layer\}/.test(floorBlock) &&
      /<label class="field-label" for="heat-floor">\{S\.heatmaps\.floorLabel\}<\/label>/.test(ctrlSrc),
    short(floorBlock),
  );
  check(
    'floor options are the pack layers (name, else id) in pack order',
    /\{#each layers as l, i \(i\)\}/.test(floorBlock) && /\{l\.name \|\| l\.id\}/.test(floorBlock),
    short(floorBlock),
  );
  check(
    'the .sett-seg floor BUTTON group is gone (no aria-pressed floor buttons)',
    !ctrlSrc.includes('sett-seg') && !ctrlSrc.includes('aria-pressed={layer === i}'),
  );
  const gateAt = ctrlSrc.indexOf('{#if showLayers}');
  check(
    'the select keeps the showLayers gate — single-floor packs still show no floor field',
    gateAt > 0 &&
      gateAt < floorAt &&
      ctrlSrc.indexOf('{/if}', floorAt) > 0 &&
      ctrlSrc.indexOf('{/if}', floorAt) < ctrlSrc.indexOf('id="heat-zones"'),
    `gate@${gateAt} select@${floorAt}`,
  );
  // The ROW itself is conditional in the same shape as the Team/Player row's
  // {#if showTeam || showPlayer}: with neither field's condition true (the
  // Profile card before a map is picked — no pack → no floors, and the zones
  // toggle is a map's own) the empty row must not consume a gap in the
  // controls box. The wrap opens before the row and its {/if} closes after
  // the row's own </div> (bounded to before the radar, where no other
  // wrap-then-row-then-wrap chain exists).
  const rowWrapAt = ctrlSrc.indexOf('{#if showLayers || showMap}');
  const floorRowAt = ctrlSrc.lastIndexOf('<div class="heat-row">', floorAt);
  // The group's markup ends with the row it wraps (the card continues into the legend
  // and the radar), so the wrap block runs to the end of the control group.
  const wrapBlock = ctrlSrc.slice(rowWrapAt);
  check(
    'the floor/zones row waits for its fields: {#if showLayers || showMap} wraps the row and closes after it (the Team/Player shape)',
    rowWrapAt > 0 &&
      rowWrapAt < floorRowAt &&
      /id="heat-zones"[\s\S]*?<\/div>\s*\{\/if\}\s*<\/div>\s*\{\/if\}\s*<\/div>/.test(wrapBlock),
    `wrap@${rowWrapAt} row@${floorRowAt}`,
  );

  // Card shape (C18 as REVISED by V8b): exactly ONE panel now holds the
  // filter toolbar, the block progress row AND the content, in that
  // order — the old "toolbar stays outside" rule is inverted here
  // deliberately (section N still pins the toolbar→progress row order
  // over the same offsets). The empty-state hint line is gone (V8c), so
  // the content order is toolbar, radar, hint — with the legend riding
  // INSIDE the radar open tag (re-pointed 2026-12-12: the legend is the
  // radar wrap's top-right overlay, passed as HeatmapLayer's children,
  // so its markup now FOLLOWS <HeatmapLayer instead of preceding it).
  // The toolbar literal lives in the shared control group; the card renders it as
  // <HeatControls>, inside the section, before the radar.
  const toolbarAt = heatSrc.indexOf('<HeatControls');
    const panelAt = heatSrc.indexOf('<section {@attach fitRadar}>');
  const panelEnd = heatSrc.indexOf('</section>', panelAt);
  const legendAt = heatSrc.indexOf('class="heat-legend"', panelAt);
  const radarAt = heatSrc.indexOf('<HeatmapLayer', panelAt);
  const radarEndAt = heatSrc.indexOf('</HeatmapLayer>', radarAt);
  const hintAt = heatSrc.indexOf('class="heat-hint', panelAt);
  const emptyAt = heatSrc.indexOf('class="heat-empty', panelAt);
  check(
    'controls moved ONTO the card: the shared control group sits INSIDE the panel',
    panelAt > 0 && panelAt < toolbarAt && toolbarAt < panelEnd,
    `${panelAt} ${toolbarAt} ${panelEnd}`,
  );
  check(
    'exactly one section (the card) wraps controls + content in order — toolbar, radar (legend overlay inside), hint',
    (heatSrc.match(/<section\b/g) || []).length === 1 &&
      panelAt > 0 &&
      panelEnd > panelAt &&
      legendAt > toolbarAt &&
      radarAt > toolbarAt &&
      radarAt < legendAt &&
      legendAt < radarEndAt &&
      hintAt > radarEndAt &&
      emptyAt === -1 &&
      panelEnd > hintAt,
    `${panelAt} ${toolbarAt} ${radarAt} ${legendAt} ${radarEndAt} ${hintAt} ${emptyAt} ${panelEnd}`,
  );
  // The legend exists ONLY while a grid is described (owner, 2026-12-11 — the
  // title-space request): a card with no raster draws no legend over the radar.
  // Re-pointed 2026-12-12 with the overlay: the gate moved INSIDE the
  // <HeatmapLayer> children block, so the nearest `{#if grid}` before the
  // legend markup is still that gate.
  // The gate also drops the legend for a voice-status grid (comms absent or unknown: the card
  // says why in place of the map), so the nearest gate is `{#if grid && !voiceNote}`.
  const legendGateAt = heatSrc.lastIndexOf('{#if grid', legendAt);
  check(
    'the legend is gated on the grid: no empty reserved band over the radar before a raster',
    legendGateAt > panelAt && legendGateAt < legendAt && heatSrc.indexOf('{/if}', legendAt) > legendAt,
    `${legendGateAt} ${legendAt}`,
  );
  // V8c — the "Choose filters and press Generate" empty state and its
  // catalog key both died with it (the view never renders it; the key
  // must not linger in the catalog either).
  check(
    'the Generate empty-state line is gone: no .heat-empty row in the view, no emptyState key in the catalog',
    emptyAt === -1 &&
      !/S\.heatmaps\.emptyState/.test(heatSrc) &&
      !/emptyState\s*:/.test(readFileSync('src/lib/strings/heatmaps.js', 'utf8')),
    '',
  );

  // CSS text pins — the cap and the centering rules (no rendered CSS in a
  // jsdom driver).
  const cssMain = readFileSync('public/style.css', 'utf8');
  const cssNorm = cssMain.replace(/\s+/g, ' ');
  // Anchored at a line start: the base rule is the only `.heat-canvas-wrap {`
  // selector at column 0 (the legend overlay rides INSIDE the wrap now, so no
  // scoped companion selector spells the wrap — the old `.heat-stage
  // .heat-canvas-wrap` row rule died with the row, 2026-12-12).
  const capRule = /^\.heat-canvas-wrap \{[^}]*\}/m.exec(m3a)?.[0] || '';
  check(
    'height cap: the wrap bounds width by the measured --radar-h × --heat-aspect, overflow/box untouched',
    /max-width: calc\(var\(--radar-h, 60vh\) \* var\(--heat-aspect, 1\)\)/.test(capRule) &&
      /overflow: hidden/.test(capRule) &&
      /width: 100%/.test(capRule) &&
      !/padding|object-fit/.test(capRule),
    short(capRule),
  );
  check(
    'the view SETS --heat-aspect (the pack radar dims ride the heat-view root)',
    heatSrc.includes('style="--heat-aspect: {heatAspect}"'),
  );
  check(
    'CR-072: the controls bar sits at the top right (flex-end) wherever the shared group renders; the legend’s old centering rule is gone (it anchors to the radar wrap)',
    /\.heat-controls \{ justify-content: flex-end; \}/.test(cssNorm) &&
      !/\.heat-view \.heat-controls \{/.test(cssNorm) &&
      !/\.heat-view \.heat-legend \{/.test(cssNorm),
    '',
  );
  // CR3-060: the card carries NO title of its own (the Positioning tab's Heatmaps sub-tab is
  // the heading), and the controls float top right in four rows:
  // (1) Kind, Side; (2) Team, Player; (3) Rounds from, Rounds to; (4) Floor (multi-floor packs), Zones.
  {
    // The rows are the shared control group's (ctrlSrc); the card's own job in the
    // order is to render that group before its legend and radar.
    const at = (s) => ctrlSrc.indexOf(s);
    const cardAt = heatSrc.indexOf('<section {@attach fitRadar}>');
    const groupAt = heatSrc.indexOf('<HeatControls');
    const radarAt = heatSrc.indexOf('<HeatmapLayer', cardAt);
    const rowAts = [...ctrlSrc.matchAll(/class="heat-row"/g)].map((m) => m.index);
    const order = [
      at('<div class="toolbar heat-controls">'), rowAts[0], at('for="heat-kind"'), at('for="heat-side"'),
      rowAts[1], at('for="heat-team"'), at('for="heat-player"'), rowAts[2], at('for="heat-from"'), at('for="heat-to"'),
      rowAts[3], at('for="heat-floor"'), at('for="heat-zones"'),
    ];
    check(
      'CR3-060: the card carries no heading of its own, and the controls are four rows: Kind and Side; Team and Player; Rounds from and to; Floor and Zones',
      rowAts.length === 4 && order.every((v, i) => v >= 0 && (i === 0 || v > order[i - 1])) &&
        cardAt >= 0 && cardAt < groupAt && groupAt < radarAt,
      JSON.stringify(order),
    );
    check('the card draws no <h2> (the sub-tab is the heading)', !/<h2[\s>]/.test(heatSrc));
  }
  check(
    'hint: left-justified in the foot row beside the floating cluster, which wraps below it rather than overlap',
    /\.heat-foot \{[^}]*flex-wrap: wrap/.test(m3a.replace(/\s+/g, ' ')) && /\.heat-hint \{[^}]*text-align: left/.test(m3a.replace(/\s+/g, ' ')) && !/240px/.test(cssNorm) && !/heat-empty/.test(cssNorm),
    '',
  );
  check(
    'layout: the radar sits at the left of the card (margin-inline 0), no width/padding change (box ≡ canvas)',
    /\.heat-view \.heat-canvas-wrap \{ margin-inline: 0; \}/.test(cssNorm),
    '',
  );
  check(
    'layout: the controls FLOAT — absolute at the head’s top right, reserving no row (opaque panel bg)',
    /\.heat-head \{\s*position: relative;/.test(m3a) &&
      /\.heat-controls \{\s*position: absolute;\s*top: 0;\s*right: 0;/.test(m3a) &&
      /max-width: min\(380px, 100%\);/.test(m3a),
    '',
  );

  // --- V8e/W17: the floating bottom-right cluster ---------------------------
  // Save renders only once a heatmap exists (`grid && heatCanvas`), hands
  // HeatmapLayer's PRIVATE composite canvas to the canonical
  // downloadCanvasPNG through the explicit onCanvas bridge; W17 (owner,
  // 2026-11-16) moved Generate OUT of the toolbar into the SAME floating
  // cluster (Save to its LEFT), which needs .panel to become a positioning
  // context (scoped to .heat-view so no other panel gains one).
  const layerSrc = readFileSync('src/lib/components/HeatmapLayer.svelte', 'utf8');
  const saveAt = heatSrc.indexOf('class="btn heat-save"');
  const saveGateAt = heatSrc.indexOf('{#if grid && heatCanvas}');
  check(
    'Save button markup lives in the view, gated on the generated raster (grid && heatCanvas)',
    saveAt > panelAt && saveAt < panelEnd && saveGateAt > panelAt && saveGateAt < saveAt,
    `${panelAt} ${saveGateAt} ${saveAt} ${panelEnd}`,
  );
  // W17: the cluster itself — Generate rides it ALWAYS (out of the
  // toolbar, the card's primary action before any grid exists), the
  // gated Save sits to its LEFT, both inside the card.
  const floatAt = heatSrc.indexOf('<div class="heat-float">');
  const genAt = heatSrc.indexOf('class="btn primary heat-generate"');
  check(
    'the floating cluster: Generate always renders (out of the toolbar) with the gated Save to its LEFT',
    floatAt > panelAt &&
      floatAt < panelEnd &&
      saveGateAt > floatAt &&
      saveAt > saveGateAt &&
      genAt > saveAt &&
      genAt < panelEnd,
    `${panelAt} ${floatAt} ${saveGateAt} ${saveAt} ${genAt} ${panelEnd}`,
  );
  check(
    'Save path: spectra.saveCanvasPNG (the prop, which calls the canonical download) over the bridged canvas, dated heatmap-<map>-<date>.png name',
    /await spectra\.saveCanvasPNG\(heatCanvas, heatRasterName\(\)\)/.test(heatSrc) &&
      /`heatmap-\$\{map \|\| 'map'\}-\$\{stamp\}\.png`/.test(heatSrc),
    '',
  );
  check(
    'canvas bridge: HeatmapLayer hands its canvas out through the explicit onCanvas callback (no global state)',
    /onCanvas = \(\) => \{\}/.test(layerSrc) &&
      /onCanvas\(canvas, settleTiles\)/.test(layerSrc) &&
      /onCanvas=\{onHeatCanvas\}/.test(heatSrc),
    '',
  );
  const m3aNorm = m3a.replace(/\s+/g, ' ');
  check(
    'Save positioning: the .heat-float cluster sits at the foot row’s right, over the radar (Save left of Generate)',
    /\.heat-view \.panel \{ position: relative; \}/.test(m3aNorm) &&
      /\.heat-float \{ position: relative;/.test(m3aNorm) &&
      /\.heat-save \{ background: var\(--panel\);/.test(m3aNorm) &&
      !/\.heat-save \{[^}]*position: absolute/.test(m3aNorm),
    '',
  );

  // --- V8d: title-cased kind labels --------------------------------------
  // The dropdown renders through heatKindLabel, so pinning the registry's
  // spellings here covers what the selector shows (heatkinds.test.js pins
  // the function itself).
  const kindsSrc = readFileSync('src/lib/heatkinds.js', 'utf8');
  check(
    'kind labels title-cased on screen: Presence/Kills/Deaths/Damage, K/D untouched',
    /presence: 'Presence'/.test(kindsSrc) &&
      /damage: 'Damage'/.test(kindsSrc) &&
      /if \(kind === 'kd'\) return 'K\/D'/.test(kindsSrc) &&
      /heatKindLabel\(k\)/.test(ctrlSrc),
    '',
  );
  check(
    'grenade labels title-cased: "<Type> Thrown" / "<Type> Detonation"',
    /flavor === 'thrown' \? 'Thrown' : 'Detonation'/.test(kindsSrc),
    '',
  );
}

// T27-T32 (Match Heatmaps card) — source pins for the layout the tickets asked for.
console.log('R. Heatmaps card: zones carry no statistic (no zoneMark), zones checkbox left of label (T30), stale note above Generate (T32)');
{
  const normHeat = heatSrc.replace(/\s+/g, ' ');
  check(
    'the card passes the radar no zone statistic (zoneMark and zoneKdOf are gone)',
    !/zoneMark/.test(normHeat) && !/zoneKdOf/.test(normHeat),
    '',
  );
  const normCtrl = ctrlSrc.replace(/\s+/g, ' ');
  const checkAt = normCtrl.indexOf('class="heat-field heat-check"');
  const cbAt = normCtrl.indexOf('id="heat-zones" type="checkbox"');
  const lblAt = normCtrl.indexOf('for="heat-zones">{S.heatmaps.zonesToggle}');
  check('T30: the zones checkbox comes BEFORE its label inside the heat-check field', checkAt > 0 && cbAt > checkAt && lblAt > cbAt, `${checkAt} ${cbAt} ${lblAt}`);
  const floatAt = normHeat.indexOf('<div class="heat-float">');
  const statusAt = normHeat.indexOf('{#if statusNote}');
  const staleClsAt = normHeat.indexOf("cls: 'heat-stale muted heat-stale-float'");
  const genAt = normHeat.indexOf('class="btn primary heat-generate"');
  check(
    'T32: the status line (the stale note among them) sits inside the float cluster, above the Generate button',
    floatAt > 0 && statusAt > floatAt && staleClsAt > 0 && genAt > statusAt,
    `${floatAt} ${statusAt} ${staleClsAt} ${genAt}`,
  );
  check('T31: the plotted-points summary line is gone from the legend', !heatSrc.includes('plottedSuffix') && !heatSrc.includes('gridSuffix'), '');
  // The flash fix: no transient note (pack, zone, region) renders in the flow
  // above the card — every one of them is the status line in the float slot,
  // which takes no height, so fitRadar never re-measures when a note appears
  // or clears. Only the dismissible ErrorBanner stays in flow.
  const viewAt = normHeat.indexOf('<div class="view heat-view tab-root"');
  const sectionAt = normHeat.indexOf('<section {@attach fitRadar}>');
  const statusAll = [...normHeat.matchAll(/role="status"/g)].map((m) => m.index);
  check(
    'the transient notes are out of flow: no role="status" above the card, and every one sits inside the float cluster',
    viewAt > 0 && sectionAt > viewAt &&
      normHeat.slice(viewAt, sectionAt).indexOf('role="status"') === -1 &&
      statusAll.length > 0 && statusAll.every((at) => at > normHeat.indexOf('<div class="heat-float">')),
    JSON.stringify({ viewAt, sectionAt, statusAll, floatAt: normHeat.indexOf('<div class="heat-float">') }),
  );
}

console.log('Q. V8e canvas bridge (mounted): the layer hands its live <canvas> up through onCanvas');
// The Save button's whole premise: HeatmapLayer's composite canvas (the
// one draw() paints radar + overlay into) must reach the view as a LIVE
// element through the onCanvas callback. The harness records every
// hand-off, so this is a behavioural pin (the bridge actually fires with
// the element), not just a source mention of the prop.
{
  const handles = globalThis.__canvasHandles;
  const live = document.querySelector('canvas.heat-canvas');
  check('the bridge fired with the real canvas element', handles.length > 0 && handles[0] === live,
    `handles=${handles.length} live=${!!live}`);
  check(
    'exactly one hand-off so far (stable callback, no re-fire per render)',
    handles.length === 1,
    String(handles.length),
  );
}

console.log('S. visibility: the canvas repaints when its pane becomes visible again');
// The owner's bug: the pane goes warm-hidden and comes back blank. The
// observer on the live canvas must repaint on the hidden → visible
// transition only: a hidden callback paints nothing, the visible one
// repaints (draw calls recorded), and a repeated visible callback does not.
{
  const canvasEl = document.querySelector('canvas.heat-canvas');
  const io = globalThis.__ioInstances.filter((o) => o.el === canvasEl).pop();
  check('an IntersectionObserver watches the live canvas', !!io, String(globalThis.__ioInstances.length));
  if (io) {
    const sizeBefore = [canvasEl.width, canvasEl.height];
    reset();
    io.cb([{ isIntersecting: false, target: canvasEl }]);
    check('a hidden callback paints nothing', draws.length === 0, String(draws.length));
    reset();
    io.cb([{ isIntersecting: true, target: canvasEl }]);
    check('the visible transition repaints the canvas', draws.length > 0, String(draws.length));
    check(
      'the repaint keeps the canvas size',
      canvasEl.width === sizeBefore[0] && canvasEl.height === sizeBefore[1],
      `${sizeBefore} -> ${canvasEl.width}x${canvasEl.height}`,
    );
    reset();
    io.cb([{ isIntersecting: true, target: canvasEl }]);
    check('a repeated visible callback does NOT repaint', draws.length === 0, String(draws.length));
    reset();
    io.cb([{ isIntersecting: false, target: canvasEl }]);
    io.cb([{ isIntersecting: true, target: canvasEl }]);
    check('hidden then visible again repaints once more', draws.length > 0, String(draws.length));
  }
}

console.log('T. pan and zoom: wheel zoom-to-cursor, middle-drag pan, the drill reads the composed view');
{
  // Fixture: the single-floor pack (pos −50/50, scale 1, 1024² radar) over
  // the 4×4 grid — section I/O's geometry, client px = image px at fit
  // through the stubbed 1024×1024 rect — with the registry reset so the
  // pin starts from the fit view whatever ran before. The view is applied
  // AT DRAW TIME (never a CSS transform), so the recorded radar
  // destination rectangle is exactly what the drawn coordinates scale and
  // translate by: the pins read z and the translation straight off it.
  globalThis.__setPack(globalThis.__singlePack);
  globalThis.__set(0, 0);
  globalThis.__setKind('kills');
  globalThis.__newGrid();
  viewstate.resetViewState();
  await sleep();
  reset();
  globalThis.__regions.length = 0;

  const c = document.querySelector('canvas.heat-canvas');
  const bw = c.width; // the backing store (device px); rect = 1024² at the origin
  const wheelOn = async (x, y, deltaY) => {
    const ev = new dom.window.WheelEvent('wheel', { clientX: x, clientY: y, deltaY, bubbles: true, cancelable: true });
    c.dispatchEvent(ev);
    await sleep();
    return ev;
  };
  const pointerOn = async (type, x, y, opts = {}) => {
    c.dispatchEvent(pe(type, x, y, opts));
    await sleep();
  };

  // --- wheel: zoom-to-cursor, applied to the draw ------------------------
  const ev1 = await wheelOn(512, 512, -100);
  check('wheel: the zoom is preventDefault-ed (the page never scrolls while zooming)', ev1.defaultPrevented);
  const cursor = (512 * bw) / 1024; // client → backing px through the stub rect
  {
    const d = radarDest();
    const z = d ? d[2] / bw : 0;
    check(
      'wheel: the draw scales by 1.15 about the cursor (the image point under it stays put)',
      !!d &&
        Math.abs(z - 1.15) < 1e-12 &&
        Math.abs(d[0] + cursor * z - cursor) < 1e-9 &&
        Math.abs(d[1] + cursor * z - cursor) < 1e-9,
      JSON.stringify(d) + ` z=${z} cursor=${cursor}`,
    );
  }

  // --- middle-drag pan translates the draw (and claims nothing else) -----
  const before = radarDest().slice();
  await pointerOn('pointerdown', 100, 100, { button: 1, cancelable: true });
  await pointerOn('pointermove', 160, 140);
  await pointerOn('pointerup', 160, 140);
  {
    const d = radarDest();
    const dx = (60 * bw) / 1024;
    const dy = (40 * bw) / 1024;
    check(
      'middle-drag translates the draw by the delta (backing px)',
      !!d && d[0] === before[0] + dx && d[1] === before[1] + dy && d[2] === before[2] && d[3] === before[3],
      `tx ${before[0]} -> ${d && d[0]} (want +${dx}), ty ${before[1]} -> ${d && d[1]} (want +${dy})`,
    );
  }

  // --- the drill under zoom (the critical pin) ---------------------------
  {
    const d = radarDest();
    const z = d[2] / bw;
    const tx = d[0];
    const ty = d[1];
    // The composed read, hand-chained the way clientToWorld runs it with
    // viewTf(baseTf, viewImg): client → backing px → the view (un-scale
    // by z, un-translate by tx·W/bw — the backing-px translation in image
    // units) → image px → world (pos −50/50, scale 1).
    const worldAt = (cx, cy) => [
      (cx - tx * (1024 / bw)) / z - 50,
      50 - (cy - ty * (1024 / bw)) / z,
    ];
    const [ax, ay] = worldAt(200, 200);
    const [bx, by] = worldAt(400, 300);
    dragStart(200, 200);
    dragMove(400, 300);
    await sleep();
    {
      // .heat-selbox is screen-space: the client-px gesture box, verbatim,
      // whatever the view under it does.
      const r = selBoxRect(selBox());
      check(
        'the selection overlay stays screen-space under zoom (client px verbatim)',
        r.left === 200 && r.top === 200 && r.width === 200 && r.height === 100,
        JSON.stringify(r),
      );
    }
    dragEnd(400, 300);
    await sleep();
    const hit = globalThis.__regions[0];
    const near = (a, b) => Math.abs(a - b) < 1e-6;
    check(
      'the left-drag drill emits the region world box through the composed view (zoom active)',
      globalThis.__regions.length === 1 &&
        !!hit &&
        hit.source === 'drag' &&
        near(hit.bbox.minX, Math.min(ax, bx)) &&
        near(hit.bbox.maxX, Math.max(ax, bx)) &&
        near(hit.bbox.minY, Math.min(ay, by)) &&
        near(hit.bbox.maxY, Math.max(ay, by)),
      JSON.stringify(hit && hit.bbox) +
        ' want ' +
        JSON.stringify({ minX: Math.min(ax, bx), minY: Math.min(ay, by), maxX: Math.max(ax, bx), maxY: Math.max(ay, by) }),
    );
    // Non-vacuity: the same gesture's UNZOOMED box is (150, −250) ×
    // (350, −150) — a drill that read baseTf instead of the composed
    // transform would emit exactly that, so the pin fails on the revert.
    check(
      '...and the box is NOT the unzoomed one (the composed view is load-bearing)',
      !!hit &&
        !(near(hit.bbox.minX, 150) && near(hit.bbox.maxX, 350) && near(hit.bbox.minY, -250) && near(hit.bbox.maxY, -150)),
      JSON.stringify(hit && hit.bbox),
    );
  }

  // --- pan and zoom touch nothing but the draw ---------------------------
  const regionsNow = globalThis.__regions.length;
  const srcsNow = imgSrcs.length;
  await wheelOn(512, 512, -100);
  await wheelOn(512, 512, 100);
  await pointerOn('pointerdown', 300, 300, { button: 1, cancelable: true });
  await pointerOn('pointermove', 320, 310);
  await pointerOn('pointerup', 320, 310);
  check(
    'pan and zoom emit no region and read nothing (no drill, no image reload)',
    globalThis.__regions.length === regionsNow && imgSrcs.length === srcsNow,
    `regions ${regionsNow} -> ${globalThis.__regions.length}, images ${srcsNow} -> ${imgSrcs.length}`,
  );

  // --- the pan bound (radarview clampPan) --------------------------------
  // A large middle-drag stops at the bound instead of carrying the radar
  // off-stage: the drawn image rect keeps overlapping the backing store by
  // at least slack = bw/2 on each axis, so the centre stays on it (a radar panned
  // fully off-canvas had no recovery gesture — 2026-12-11).
  {
    const z = radarDest()[2] / bw;
    const slack = bw / 2;
    await pointerOn('pointerdown', 100, 100, { button: 1, cancelable: true });
    await pointerOn('pointermove', 4000, 4000);
    await pointerOn('pointerup', 4000, 4000);
    const d = radarDest();
    const want = bw - slack;
    check(
      'a large middle-drag stops at the pan bound (the image can never leave the stage)',
      !!d && d[0] === want && d[1] === want,
      `tx ${d && d[0]}, ty ${d && d[1]}, want ${want} (z=${z})`,
    );
    check(
      'at the bound the drawn image still overlaps the backing store',
      !!d &&
        Math.min(d[0] + d[2], bw) - Math.max(d[0], 0) >= slack - 1e-9 &&
        Math.min(d[1] + d[3], bw) - Math.max(d[1], 0) >= slack - 1e-9,
      JSON.stringify(d) + ` slack=${slack}`,
    );
  }
}

console.log('U. the overlay resolution cap: the render stays bounded at deep zoom');
{
  // The cap (HeatmapLayer drawOverlay, K = 4): the field→pixel render
  // never exceeds K× the BACKING store's pixels, so a zoom step costs a
  // bounded pixel count instead of O(z²) (~25 MP / ~102 MB of ImageData
  // per tick at z 8 before the cap). The default fixture grid is too
  // small for the cap to bind below the 8× ceiling (its rect is 63
  // device px), so this swaps in a raster spanning the WHOLE radar —
  // its uncapped render at deep zoom would be (bw·z)².
  const cU = document.querySelector('canvas.heat-canvas');
  globalThis.__setGrid({
    kind: 'presence',
    w: 4,
    h: 4,
    max: 16,
    samples: 100,
    minX: -512,
    maxX: 512,
    minY: -512,
    maxY: 512,
    cells: Array.from({ length: 16 }, (_, i) => i + 1),
  });
  await sleep();
  const K = 4;
  const overlayAt = () => imageArgs.filter((e) => isOverlay(e.src)).at(-1);
  {
    // Below the binding point nothing changes: the render IS the
    // uncapped round(ow·z) — crisp cells exactly as before the cap.
    const o = overlayAt();
    check(
      'below the cap the render is the uncapped zoomed size (no quality change)',
      !!o && o.src.width === Math.round(o.args[2]) && o.src.height === Math.round(o.args[3]),
      o
        ? `render ${o.src.width}×${o.src.height}, uncapped ${Math.round(o.args[2])}×${Math.round(o.args[3])}`
        : 'no overlay draw',
    );
  }
  const wheelU = async (deltaY) => {
    const ev = new dom.window.WheelEvent('wheel', {
      clientX: 512,
      clientY: 512,
      deltaY,
      bubbles: true,
      cancelable: true,
    });
    cU.dispatchEvent(ev);
    await sleep();
  };
  for (let i = 0; i < 10; i++) await wheelU(-100); // z ≈ 4.65 — well past the cap
  const o = overlayAt();
  const uncapped = o ? Math.round(o.args[2]) : 0;
  check(
    'at deep zoom the render is capped at K× the backing store (and the cap engaged)',
    !!o &&
      o.src.width * o.src.height <= K * cU.width * cU.height + 1 &&
      o.src.width < uncapped,
    o
      ? `render ${o.src.width}×${o.src.height}, uncapped ${uncapped}, cap ${K * cU.width * cU.height}`
      : 'no overlay draw',
  );
}

// V — the legend overlay (owner, 2026-12-12): the legend floats in the
// radar's TOP-RIGHT corner and is unaffected by pan/zoom. The mechanism
// pinned here: the legend is an HTML overlay INSIDE .heat-canvas-wrap
// (position: relative), while pan/zoom is draw-time only (the ctx
// transform, lib/radarview.js) and no heat rule carries a CSS transform,
// so the drawn view can move underneath while the legend cannot. jsdom
// has no layout (every rect is zeros), so the byte-identity pins the
// element, its inline style, its outerHTML and its DOM position — with
// the non-vacuity that the SAME gesture demonstrably moved the drawn
// radar destination rect beneath it.
console.log('V. the legend overlay: anchored to the radar wrap’s top-right, byte-identical after pan + zoom');
{
  // Fixture: back to the fit view over a raster (section T's shape), so
  // the wheel and the middle-drag below start from z = 1.
  globalThis.__setPack(globalThis.__singlePack);
  globalThis.__set(0, 0);
  globalThis.__setKind('kills');
  globalThis.__newGrid();
  viewstate.resetViewState();
  await sleep();

  const legend = document.querySelector('.heat-legend');
  check('the legend is mounted (the harness stub rides the layer’s children)', !!legend, legend ? 'found' : 'missing');
  const wrapV = document.querySelector('.heat-canvas-wrap');
  check(
    'the legend sits INSIDE the radar wrap — the wrap is its parent (the overlay’s positioning context)',
    !!legend && !!wrapV && legend.parentElement === wrapV,
    legend ? `parent: ${legend.parentElement && legend.parentElement.className}` : 'no legend',
  );

  const snapshot = () =>
    JSON.stringify({
      style: legend.getAttribute('style'),
      rect: legend.getBoundingClientRect(),
      parent: legend.parentElement && legend.parentElement.className,
      outer: legend.outerHTML,
      prev: legend.previousElementSibling && legend.previousElementSibling.className,
      next: legend.nextElementSibling && legend.nextElementSibling.className,
    });
  const before = legend ? snapshot() : null;
  const destBefore = radarDest() && radarDest().slice();

  // One zoom (wheel) and one pan (middle-drag) over the canvas.
  const cV = document.querySelector('canvas.heat-canvas');
  cV.dispatchEvent(
    new dom.window.WheelEvent('wheel', { clientX: 512, clientY: 512, deltaY: -100, bubbles: true, cancelable: true }),
  );
  await sleep();
  cV.dispatchEvent(pe('pointerdown', 200, 200, { button: 1, cancelable: true }));
  cV.dispatchEvent(pe('pointermove', 260, 240));
  cV.dispatchEvent(pe('pointerup', 260, 240));
  await sleep();

  const destAfter = radarDest();
  check(
    'the drawn view really moved under the legend (pan + zoom applied to the draw — the pin is not vacuous)',
    !!destBefore && !!destAfter && JSON.stringify(destAfter) !== JSON.stringify(destBefore),
    `${JSON.stringify(destBefore)} -> ${JSON.stringify(destAfter)}`,
  );
  check(
    'after pan + zoom the legend is byte-identical: same element, style, outerHTML, rect and DOM position',
    !!legend &&
      document.querySelector('.heat-legend') === legend &&
      snapshot() === before,
    legend ? (snapshot() === before ? '' : `${before} != ${snapshot()}`) : 'no legend',
  );

  // CSS text pins — the anchor itself (no rendered CSS in a jsdom driver).
  const wrapRuleV = /^\.heat-canvas-wrap \{[^}]*\}/m.exec(m3a)?.[0] || '';
  const legendRuleV = /\.heat-legend \{[^}]*\}/.exec(m3a)?.[0] || '';
  check(
    'the wrap is the positioning context the overlay anchors to (position: relative)',
    /position: relative/.test(wrapRuleV),
    wrapRuleV,
  );
  check(
    'the legend rule anchors top-right (absolute + top + right) and carries no transform',
    /position: absolute/.test(legendRuleV) &&
      /\btop: /.test(legendRuleV) &&
      /\bright: /.test(legendRuleV) &&
      !/transform/.test(legendRuleV) &&
      !/transform/.test(wrapRuleV),
    legendRuleV,
  );

  // Source pin: the card's HeatmapLayer children block (the legend's home)
  // references no pan/zoom state — pz lives in the layer, applied at draw
  // time, and the card cannot reach it.
  const layerBlockV = heatSrc.slice(
    heatSrc.indexOf('<HeatmapLayer'),
    heatSrc.indexOf('</HeatmapLayer>') + '</HeatmapLayer>'.length,
  );
  check(
    'the card passes the legend no view state (no pz/transform in the HeatmapLayer children block)',
    layerBlockV.length > 0 && !/\bpz\b/.test(layerBlockV) && !/transform/.test(layerBlockV),
    layerBlockV.slice(0, 120),
  );
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
