// Radar layers (multi-floor maps): the pure layer-assignment rule the
// renderer draws from. Everything here is a pure function of pack config
// and world coordinates; no canvas, no engine. The above/below elevation
// marks are their own module (elevation.js), built from the floors players
// have stood on.
//
// Pack config shape (frontend/public/maps/README.md): `layers` is an
// ordered array of radar panels — default first (the extractor's
// sortSections order) — each with a world-Z band [zMin, zMax]. A pack
// without `layers` behaves as one default layer (the renderer synthesizes
// the panel).

// layerIndexForZ — which layer (panel) a world Z belongs to.
//
// Band convention: HALF-OPEN [zMin, zMax) — inclusive low bound,
// exclusive high bound. Adjacent sections share a boundary value in the
// game's own config (de_nuke: default zMin = lower zMax = -495 — CS2.md
// "verticalsections"), and exactly ONE band claims that value: the one
// whose zMin it is. Never both.
//
// This module is THE rule (the elevation/layer rule's canonical home).
// The server-side sample pass restates it cell for cell in Go —
// HeatmapFilter.zInBand (src/analyticservice.go, cited on HeatmapFilter)
// — because a heatmap raster or a zone-value read is computed there; it
// must agree with this function, and heatmap_kinds_test.go pins THAT twin
// against these cases so a divergence fails in Go too.
//
// Missing/invalid Z (null/undefined/NaN), or a Z outside every band,
// falls back to the DEFAULT layer — index 0, the order the extractor
// writes (default first). Never throws, never guesses a non-default
// layer it cannot prove.
export function layerIndexForZ(z, layers) {
  if (!Array.isArray(layers) || layers.length === 0) return 0;
  if (!Number.isFinite(z)) return 0;
  for (let i = 0; i < layers.length; i++) {
    const l = layers[i];
    if (!l) continue;
    const lo = l.zMin;
    const hi = l.zMax;
    if (!Number.isFinite(lo) || !Number.isFinite(hi)) continue; // unbounded band never claims
    if (z >= lo && z < hi) return i;
  }
  return 0; // outside every band → the default layer
}
