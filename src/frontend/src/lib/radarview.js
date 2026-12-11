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
// clamp, no anchor (the replay's panBy is unclamped the same way) — a
// consumer that wants the image pinned inside its box clamps at its own
// edge, where it knows the box.
export function panView(view, dx, dy) {
  return { ...view, tx: view.tx + dx, ty: view.ty + dy };
}
