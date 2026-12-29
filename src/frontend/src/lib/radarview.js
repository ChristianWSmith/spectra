// radarview.js — THE shared pan/zoom view helper for the radar surfaces
// (the zone-set editor, the heatmap layer and the zones radar). One pure
// state shape, no DOM, no Svelte:
//
//   view = { z, tx, ty }   z  — zoom factor, 1 = the pack's fit image;
//                          tx/ty — translation in CANVAS px (the base
//                          image's px at fit; a CSS-scaled canvas maps
//                          client px into the same space first, the way
//                          toWorldPoint already does).
//
// The rule this module encodes: WORLD STAYS THE TRUTH. `makeTransform`
// (components/mapxform.js, THE pack→transform reader) is never
// re-derived or mutated — viewTf composes a wrapper AFTER baseTf.toImage
// and BEFORE baseTf.toWorld, so every consumer (hit tests, label
// placement, pointer→world reads) just receives the composed transform
// and world coordinates keep meaning what the pack says they mean.
//
// The draw-side application is the consumer's choice and is NOT CSS:
// a consumer either draws under `ctx.setTransform(z, 0, 0, z, tx, ty)`
// with base-image coordinates (the zone-set editor), folds the same two
// ops into its own coordinate math at the backing store's device scale
// (the heatmap layer and the zones radar — their fonts and line widths
// then keep their screen size by construction), or draws at
// viewTf.toImage(...). All produce the same backing-store geometry.
// A CSS transform on the canvas would move getBoundingClientRect and
// break every client→px mapping — that is why the view is applied at
// draw time only.

// resetView — the fit state (z 1, no pan). A FRESH object every call:
// the viewstate registry's seed() shallow-copies its defaults, so the
// default must not be a shared module-level object.
export function resetView() {
  return { z: 1, tx: 0, ty: 0 };
}

// viewTf — compose the pan/zoom view onto a base transform: toImage
// scales/translates AFTER baseTf.toImage, toWorld inverts BEFORE
// baseTf.toWorld. Round trip world → view → world is the identity for
// any view (pinned in radarview.test.js against a real makeTransform).
export function viewTf(baseTf, view) {
  const { z, tx, ty } = view;
  return {
    toImage(x, y) {
      const p = baseTf.toImage(x, y);
      return { x: p.x * z + tx, y: p.y * z + ty };
    },
    toWorld(px, py) {
      return baseTf.toWorld((px - tx) / z, (py - ty) / z);
    },
  };
}

// zoomAt — zoom by `factor` about the cursor (cx, cy in canvas px):
// the image point under the cursor stays fixed, the replay camera's
// zoom-at-cursor algebra (lib/replay/renderer.js zoomAt/screenToImage)
// in this state's coordinates. Returns a NEW view.
//
// The clamp is [0.5, 8] by default — the SAME floor as the replay
// camera (renderer.js ZOOM_MIN). Wave A shipped min:1 ("never below
// fit"), and a pan could then slide the fit image off-stage with no
// zoom-out to recover with: recoverability beats the no-empty-stage
// preference. Below fit the image letterboxes inside the unchanged
// backing store (nothing is drawn in the margin), which is exactly
// what you want when recovering — zoom out, see everything, pan back.
//
// At a clamp the state does not move AT ALL (early return): z2 === z
// means the anchor algebra would reproduce tx/ty anyway, and callers
// rely on the exact no-op — the wheel handler lets a clamped wheel fall
// through to the page instead of preventDefault-ing it.
export function zoomAt(view, factor, cx, cy, { min = 0.5, max = 8 } = {}) {
  const z2 = Math.max(min, Math.min(max, view.z * factor));
  if (z2 === view.z) return { ...view };
  // The image point currently under (cx, cy) — held fixed at z2.
  const ix = (cx - view.tx) / view.z;
  const iy = (cy - view.ty) / view.z;
  return { z: z2, tx: cx - ix * z2, ty: cy - iy * z2 };
}

// panView — translate by (dx, dy) canvas px. Pure translation: no
// clamp, no anchor (the replay's panBy is unclamped the same way) —
// compose clampPan (below) after it for the radar surfaces' bound.
export function panView(view, dx, dy) {
  return { ...view, tx: view.tx + dx, ty: view.ty + dy };
}

// clampPan — THE pan bound for the radar surfaces (one canonical home,
// shared by the heatmap layer, the zones radar and the zone-set editor):
// per axis, the DRAWN image rect must keep overlapping the backing
// store [0, bw] (bh likewise) by at least slack:
//
//   drawn = [fit.ox·z + tx,  fit.ox·z + tx + fit.w·z]
//   slack = min(0.25·bw, fit.w·z / 2)
//   tx ∈ [slack − (fit.ox + fit.w)·z,  bw − slack − fit.ox·z]
//
// `fit` ({ w, h, ox, oy }) is the image's drawn rect at z 1 in backing
// px and defaults to null = the CONTAIN model every radar surface
// ships with: the fit image IS the backing store ({ w: bw, h: bh,
// ox 0, oy 0 }), which collapses the bound to the classic
// [slack − bw·z, bw − slack]. bw/bh are the backing store in the SAME
// units as tx/ty (each consumer's backing store / canvas size — at z 1
// with the default fit the image is exactly bw×bh).
//
// The zone-set editor's EXPANDED stage passes the COVER fit instead:
// its backing store is the stage box and the map is drawn at
// s = max(stage / image) and centred (fit.ox/oy ≤ 0, one axis exactly
// fitting), so the crop's overflow must stay pan-reachable under the
// same rule. Cover properties (fit.w ≥ bw because s ≥ stage/image):
//   - the centred state (tx 0, ty 0) is legal at every z in [0.5, 8]:
//     fit.ox ≤ 0 clears the upper bound, and the lower bound
//     slack − (fit.ox + fit.w)·z ≤ 0 because slack ≤ fit.w·z/2;
//   - every part of the map is reachable at every z: the legal drawn
//     left edge spans [slack − fit.w·z − fit.ox·z, bw − slack −
//     fit.ox·z] (length fit.w·z − bw + 2·slack ≥ 0); at the lower
//     bound the drawn rect's FAR edge sits at slack ∈ [0, bw] and at
//     the upper bound its NEAR edge at bw − slack ∈ [0, bw] — so each
//     cropped edge comes back into the stage — and for any image point
//     at offset u ∈ [0, fit.w·z] a legal tx places it in [0, bw]
//     (clamp −u into the interval: it escapes only when u exceeds
//     fit.w·z − slack, where the lower end already serves it).
//
// Contain properties (the default fit): the fit state (tx 0) is legal
// at every z in [0.5, 8]; every part of the image stays reachable at
// z 8 (the bound spans bw·z + bw − 2·slack, which is ≥ bw·z because
// slack ≤ bw/2); at least a quarter of the stage always shows the
// radar; and a drag that pushes the image off-stage stops smoothly at
// the bound instead of losing it (before this bound a radar panned
// fully off-canvas was lost until process restart — there is no reset
// gesture, only zooming back out). The slack cap at half the DRAWN
// image keeps the bound sane below the zoom floor too (a caller with a
// smaller min, or a degenerate z), where 0.25·bw would exceed the
// image itself.
//
// Compose AFTER panView (a pan stops at the bound) and defensively
// AFTER zoomAt (zoom-to-cursor carries the translation outward as z
// grows). Never inside viewTf — the world-stays-the-truth transform
// stays the pure composition, and this stays a pure view→view step.
// PAN_SLACK_FRACTION: the least part of a stage that keeps a radar on screen when it is dragged
// (the rule of clampPan, shared with the replay's camera through panSlack).
export const PAN_SLACK_FRACTION = 0.25;

// panSlack: the screen px of the stage that a drawn picture of `drawn` px keeps on it at the
// pan bound: a quarter of the stage, and at most half of the picture (a picture smaller than
// that is kept half on screen). stage and drawn are both in the same units.
export function panSlack(stage, drawn) {
  return Math.min(PAN_SLACK_FRACTION * stage, drawn / 2);
}

// camPanBounds: the bounds of a camera centre (image px) on one axis, so that the picture keeps
// panSlack on the visible band. ext is the picture's extent in image px, s the screen px per
// image px, stage the stage's size on the axis, and lead/trail the px the host covers at its
// start and end (theatre mode's side cards: the visible band is stage - lead - trail, centred
// on the same point as the stage). Converts clampPan's translation bound to the centre:
// with no insets, lo = (slack - stage/2) / s and hi = ext + (stage/2 - slack) / s.
export function camPanBounds({ ext, s, stage, lead = 0, trail = 0 }) {
  const slack = panSlack(stage - lead - trail, ext * s);
  return {
    lo: (slack + trail - stage / 2) / s,
    hi: ext + (stage / 2 - lead - slack) / s,
  };
}

// clampCamCenter: a centre within the bounds. A centre that is already outside them (a view
// that was framed before) may only come nearer: the range is widened to include old, so a drag
// never snaps the view back.
export function clampCamCenter(c, bounds, old) {
  const lo = Math.min(bounds.lo, old);
  const hi = Math.max(bounds.hi, old);
  return Math.min(Math.max(c, lo), hi);
}

export function clampPan(view, bw, bh, fit = null) {
  const fw = fit ? fit.w : bw;
  const fh = fit ? fit.h : bh;
  const fox = fit ? fit.ox : 0;
  const foy = fit ? fit.oy : 0;
  const slackX = panSlack(bw, fw * view.z);
  const slackY = panSlack(bh, fh * view.z);
  const tx = Math.min(Math.max(view.tx, slackX - (fox + fw) * view.z), bw - slackX - fox * view.z);
  const ty = Math.min(Math.max(view.ty, slackY - (foy + fh) * view.z), bh - slackY - foy * view.z);
  return { ...view, tx, ty };
}
