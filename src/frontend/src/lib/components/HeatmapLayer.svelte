<script>
  import { makeTransform } from './mapxform.js';
  import { finalZoneShapes } from './zonefootprint.js';
  import { placeZoneLabelsCached } from './zonelabel.js';
  import { renderHeatField } from '../heatramp.js';
  import { colorblindOn } from '../chartcolors.svelte.js';
  import { heatRegionTakesBBox } from '../heatkinds.js';
  import {
    isBareClick,
    clientToWorld,
    dragWorldBox,
    overlayRect,
    cellAt,
  } from '../heatselect.js';
  import { seed, remember, mapKey } from '../viewstate.svelte.js';
  import { viewTf, zoomAt, panView, clampPan, resetView } from '../radarview.js';
  import { rafCoalesce } from '../rafcoalesce.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)
  import { onTilesChanged, isCurrentSet } from './radartiles.js';
  import {
    loadSurfaceTiles,
    drawSurfaceTiles,
    settleSurfaceTiles,
    tileSection,
  } from './radarsurface.js';

  // Canvas heatmap layer: the map-pack picture as base (radar tiles, or the radar
  // image for a map without tiles), HeatmapGrid raster as
  // overlay. All world→image math goes through mapxform's transform — the
  // formula is never duplicated here. With no pack transform, a fallback
  // transform built from the heatmap's own world bounds gives one generic
  // presentation: a plain coordinate grid (the app ships no radar art).
  //
  // Multi-floor timing split (owner decision): the RADAR follows the LIVE
  // floor selection (`layer`) — switch floors and the image under the
  // cursor changes at once — while the RASTER draws ONLY while the live
  // floor is the floor it was fetched for (`layer === gridLayer`). So a
  // floor switch CLEARS the overlay (the new floor has no data yet) until
  // Regenerate refetches with the new band; other pending controls (kind,
  // spacing, region…) keep the stale raster on screen under the dirty
  // banner — only a FLOOR MISMATCH hides it. Because the gate guarantees
  // the two indices agree whenever anything is drawn, the overlay is
  // positioned with the SAME transform as the image (`baseTf`); the
  // canvas image space (W/H, the image, click mapping) is likewise the
  // LIVE floor's.
  //
  // The backing store is sized in DEVICE pixels (wrapper width ×
  // devicePixelRatio), so neither the radar nor the overlay is ever
  // browser-upscaled from CSS pixels — the classic hiDPI smudge. The
  // overlay is rasterized by heatramp's renderHeatField at the device
  // resolution of the grid's world-bounds rect and blitted at ~1:1, so
  // cells never appear as blocks. cells[] is row-major (r*w+c) with row
  // 0 at grid.minY (the BOTTOM of image space — renderHeatField flips
  // rows into image space itself).
  // `kind` is the heatmap kind the view's region gate reads (Heatmaps
  // passes its own, so the cursor affordance and the click gate can never
  // disagree with the view's nav gate). It defaults to '' = drillable
  // (heatRegionTakesBBox: only presence refuses today), which keeps any
  // driver that passes no kind on the old behavior.
  let {
    map = '',
    pack = null,
    grid = null,
    layer = 0,
    gridLayer = 0,
    kind = '',
    // Zone outlines (MA-01, approach A): the pack's zone footprints drawn
    // over the radar, filtered to the live floor's Z band. Off by default,
    // so every other user of this layer paints exactly as before.
    showZones = false,
    // The map's active zone set as zone meta (HeatmapCard, via subscribeActiveZones); its zones are drawn.
    zoneMeta = null,
    // Region drill callback: (bbox, value, source) — `source` is 'drag'
    // (the drawn world rect, queried as-is) or 'cell' (the clicked cell,
    // which the view expands by grid.pad). See Heatmaps.onRegion.
    onRegion = () => {},
    // false: no region drill on this radar (the Profile Positioning card, which has no
    // drill). The drag box and the cell click are off; the card passes it from onRegion.
    region = true,
    // V8e bridge — the composite canvas (radar + overlay, exactly what
    // draw() paints) is PRIVATE to this component; the view reaches it
    // only through this callback so its floating Save button can
    // rasterize the very pixels the user sees. No global state: the
    // handle is handed over on mount/replace and withdrawn (null) on
    // teardown (effect below), so the view never holds a dead element.
    onCanvas = () => {},
    // The card's overlay content (HeatmapCard's legend): rendered INSIDE
    // .heat-canvas-wrap beside the canvas, so it is anchored to the
    // wrap's box — an HTML overlay the draw-time pan/zoom (ctx transform
    // only) can never move. Absent = nothing rendered (the test harness
    // passes its own stub).
    children = undefined,
  } = $props();

  // The ONE drill affordance predicate (lib/heatkinds.js — generic: any
  // future bbox-less kind is covered here and in Heatmaps.onRegion, never
  // a kind-name special case in either place) — AND a raster to drill:
  // before the first Generate a drag yields no result at all, so the
  // crosshair (which promises one) and the "Drag a box" title stay off
  // until a grid exists. The cursor and the title read this one gate.
  const drillable = $derived(region && heatRegionTakesBBox(kind) && !!grid);

  let canvas = $state(null);
  let radar = $state(null); // decoded radar image | null
  // The map's radar tile set (radartiles.js) for the live section: undefined while
  // it is loading, null when the map has no tiles (the radar image then draws), the
  // set once it answered and its visible tiles are ready. tileTick counts arrivals.
  let tiles = $state.raw(undefined);
  let tileTick = $state(0);
  // The tile holder: this view's own pins (radartiles.js view.holder).
  const tileHolder = {};
  let boxW = $state(0); // wrapper content width (CSS px)
  let dpr = $state(1); // window devicePixelRatio

  // Hand the composite canvas to the view (the onCanvas bridge above):
  // fires once bind:this lands the element, re-fires if it is ever
  // re-created, and withdraws (null) on teardown.
  // The Save bridge also hands the settle: the tiles of the view on screen (Save awaits
  // it, so the saved raster is the sharp one).
  $effect(() => {
    onCanvas(canvas, settleTiles);
    return () => onCanvas(null);
  });
  // The set may still be loading: the settle waits for it (settleSetWaiters, run when tiles arrives).
  let settleSetWaiters = [];
  $effect(() => {
    if (tiles !== undefined) settleSetWaiters.splice(0).forEach((f) => f());
  });
  const settleTiles = () => {
    if (tiles === undefined) return new Promise((res) => settleSetWaiters.push(res)).then(settleTiles);
    return tiles && isCurrentSet(tiles) ? settleSurfaceTiles(tiles, () => tileParams(pz), draw) : Promise.resolve();
  };

  const xf = $derived(pack && pack.transform ? pack.transform : null);
  // The pack's radar panels (makeTransform's ONE pack→layers reader):
  // default first, each with its own image/size/transform. Absent = a
  // single-floor pack, and `layers` stays empty — every path then reads
  // xf/fb exactly as before (single-layer behavior unchanged).
  const layers = $derived(xf && Array.isArray(xf.layers) ? xf.layers : []);
  const liveLayer = $derived(layers[layer] || null); // floor on screen NOW
  // No-pack fallback: derive the world→image mapping from the heatmap's own
  // world bounds — the same honest presentation as the replay renderer's
  // no-pack grid (plain world-coordinate grid, never invented map art).
  // Built through makeTransform (mapxform), so the formula stays canonical:
  // image space = padded bounds at ~900 px, mirroring renderer.reproject().
  const fb = $derived.by(() => {
    // A radar image without a transform paints the image alone — never
    // position data over pixels we can't align.
    if (xf || radar || !grid || !grid.w || !grid.h) return null;
    const spanX = Math.max(1, grid.maxX - grid.minX);
    const spanY = Math.max(1, grid.maxY - grid.minY);
    const scale = Math.max(spanX, spanY) / 900;
    return makeTransform({
      transform: {
        pos_x: grid.minX - spanX * 0.05,
        pos_y: grid.maxY + spanY * 0.05,
        scale,
      },
      radar: {
        width: Math.max(64, (spanX * 1.1) / scale),
        height: Math.max(64, (spanY * 1.1) / scale),
      },
    });
  });
  const eff = $derived(xf || fb);
  // The live floor's final zone shapes (zonefootprint.js: one per zone, overlap-trimmed,
  // holes), from the map's active zone set; each zone is drawn as its own outline (no merging). Cached per map and
  // floor band, so a card mount or a floor change is a lookup. Empty for a map with no zones.
  const zoneShapes = $derived(
    showZones && zoneMeta
      ? finalZoneShapes('zones:' + map, zoneMeta, liveLayer ? liveLayer.zMin : null, liveLayer ? liveLayer.zMax : null)
      : [],
  );
  // Image space (canvas W/H + the image + click mapping) follows the LIVE
  // floor — and so does the overlay's transform, because drawOverlay only
  // lets the raster through when the fetched floor IS the live one
  // (header comment: `layer === gridLayer` is the gate, so there is no
  // separate fetched-floor transform to position data with). A pack layer
  // carries its own logical image size, so the radar is never drawn at a
  // distorted aspect.
  const baseTf = $derived(liveLayer ? liveLayer.tf : eff);
  const W = $derived(liveLayer ? liveLayer.width : eff ? eff.width : 1024);
  const H = $derived(liveLayer ? liveLayer.height : eff ? eff.height : 1024);

  // Device-pixel backing store: displayed CSS width × DPR, aspect-locked
  // to image space. The canvas keeps width:100%/height:auto in CSS, so
  // this only changes resolution, never layout.
  const bw = $derived(Math.max(1, Math.round(boxW * dpr)));
  const bh = $derived(Math.max(1, Math.round((bw * H) / W)));

  // Pan/zoom (lib/radarview.js): view-local working state in the registry
  // (AGENTS State placement), per MAP — a radar maps one map's world onto
  // its own image, so the record rides mapKey: a map change seeds the
  // incoming map's OWN entry (first visit: the fit reset resetView()
  // returns), never the outgoing map's zoom, and a remount restores that
  // map's view instead of wiping it (ZoneSetEditor's combined
  // re-seed/write-through effect, the viewstate match-record shape). tx/ty
  // are TRANSLATION IN BACKING px (the zone editor's convention — radarview
  // states translations in canvas px): the draw reads
  // them directly, and the world reads below convert them to image units
  // once, in `viewImg`.
  let pz = $state(resetView());
  let pzKey = $derived(mapKey('heatmap-layer', map));
  let pzSeen = null;
  $effect(() => {
    const k = pzKey;
    if (k !== pzSeen) {
      pzSeen = k;
      pz = seed(k, { view: resetView() }).view;
      return;
    }
    // A plain copy into the registry: the record is data, never the
    // component's live state proxy (seed returns a fresh object the
    // caller's $state owns — the viewstate contract).
    remember(k, { view: { ...pz } });
  });
  // The view in IMAGE units (clientToWorld's space: frac·W), the one
  // conversion the backing-px translation needs — device px =
  // image·(bw/W)·z + tx, so image units = device/sx with tx un-scaled by
  // the same factor. viewTf composes it AFTER baseTf.toImage and BEFORE
  // baseTf.toWorld (world stays the truth), so the region drill's world
  // box is exactly the region under the cursor at any zoom.
  const viewImg = $derived({ z: pz.z, tx: pz.tx * (W / bw), ty: pz.ty * (H / bh) });
  const tf = $derived(baseTf ? viewTf(baseTf, viewImg) : null);
  // Middle-button pan in flight (the owner's ruling: pan = middle-drag
  // everywhere, left-drag keeps the region drill). It claims nothing
  // else — no anchor, no drill — so it coexists with the left gesture.
  let panning = $state(null); // { x, y } client px | null

  $effect(() => {
    const update = () => (dpr = Math.max(1, window.devicePixelRatio || 1));
    update();
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  });

  // The map picture: the radar tiles when the map has them (tiles === null is the
  // answer for a map without any: the image below then draws, as before).
  $effect(() => {
    const meta = pack && pack.meta;
    if (tiles !== null) {
      radar = null;
      return;
    }
    // The gate stays on the pack's radar metadata (no radar at all = no
    // image, plain grid); WHICH image is on screen follows the LIVE floor
    // — a panel's own file when it has one, the pack's radar otherwise
    // (index 0, or a meta that omits per-layer files). Reading liveLayer
    // here is the dependency: flipping the selector reloads the image at
    // once, while the floor-mismatch gate in drawOverlay clears the
    // raster until Regenerate fetches it for the new floor.
    if (!map || !meta || !meta.radar || !meta.radar.file) {
      radar = null;
      return;
    }
    const file = (liveLayer && liveLayer.file) || meta.radar.file;
    let live = true;
    const img = new Image();
    // pack.base: /api/mappack/<map> for extracted packs, /maps/<map> for
    // the bundled meta (loadMapPack resolves the source; the bundle ships
    // metadata only, never radar art — maps/README.md).
    img.src = `${pack.base || '/maps/' + encodeURIComponent(map)}/${file}`;
    img
      .decode()
      .then(() => {
        if (live) radar = img;
      })
      .catch(() => {
        if (live) radar = null;
      });
    return () => {
      live = false;
    };
  });

  // The tile set of the live section, per map, section and pack: a new map or floor
  // drops the old answer at once (undefined), and a late answer for a map or section
  // that is no longer live is dropped.
  $effect(() => {
    const m = map;
    const p = pack;
    const section = tileSection(liveLayer);
    tiles = undefined;
    if (!m || !p) return;
    let live = true;
    loadSurfaceTiles(p.base || '/maps/' + encodeURIComponent(m), section, () => tileParams(pz))
      .then(
        (set) => {
          if (live) tiles = set;
        },
        () => {
          if (live) tiles = null;
        },
      );
    return () => {
      live = false;
    };
  });
  // A tile that arrives repaints the view (coalesced by the paint effect below).
  $effect(() => onTilesChanged(() => (tileTick += 1)));

  // The tile geometry of this view (radarsurface.js): the zoom and pan in backing px,
  // the backing store, the live layer's image size and transform scale.
  function tileParams(zoom) {
    if (!baseTf || !W || !H) return null;
    return {
      kx: (bw / W) * zoom.z,
      ky: (bh / H) * zoom.z,
      dx: zoom.tx,
      dy: zoom.ty,
      bw,
      bh,
      W,
      H,
      scale: baseTf.scale,
      holder: tileHolder,
    };
  }

  // Burst coalescing (lib/rafcoalesce.js): the FIRST change of a frame paints
  // synchronously — one dispatched event behaves exactly as an unconditional
  // draw did — and marks landing before that frame's rAF collapse into ONE
  // coalesced paint, so a wheel/trackpad burst never queues a full repaint per
  // event. `draw` itself is untouched: this only decides WHEN it runs.
  //
  // The explicit read list below is LOAD-BEARING: Svelte re-collects an
  // effect's dependencies on every run, and a run whose paint is deferred
  // (mark returns without drawing) reads nothing on its own — without these
  // reads the effect would subscribe to nothing and the NEXT change would
  // never schedule a repaint (the radar would freeze after one burst). The
  // list is every input draw() reads, directly or through drawOverlay /
  // drawZones; draw() re-reads them live when it paints.
  const paint = rafCoalesce(draw);
  $effect(() => {
    void canvas;
    void radar;
    void tiles;
    void tileTick;
    void bw;
    void bh;
    void dpr;
    void cb;
    void pz;
    void grid;
    void layer;
    void gridLayer;
    void showZones;
    void zoneShapes;
    void baseTf;
    void W;
    void H;
    paint.mark();
  });
  // Unmount: drop the frame the last mark armed so a coalesced repaint never
  // paints a dead canvas. This effect reads nothing, so it runs once and its
  // cleanup is the teardown — the mark effect above must NOT cancel on re-run
  // (its cleanup would close the coalescing window on every change).
  $effect(() => () => paint.cancel());

  // Repaint when the canvas's pane becomes visible again. The owner's bug:
  // the pane is hidden with `.warm-hidden` (height 0, overflow hidden,
  // visibility hidden) when another tab is shown, and the canvas keeps its
  // last pixels while hidden but comes back blank when the pane reopens —
  // nothing repaints it. The observer sees the canvas clipped to an empty
  // box while hidden (isIntersecting false) and unclipped when shown (true).
  // Only the false → true transition repaints; the first callback (the
  // initial observation) is covered by the draw effect above. draw() only
  // paints: the canvas size is set by the same bw/bh logic, unchanged here.
  // No IntersectionObserver (jsdom, old WebKit): no observer, no throw.
  $effect(() => {
    const c = canvas;
    if (!c || typeof IntersectionObserver === 'undefined') return;
    let wasVisible = null;
    const io = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        const visible = entry.isIntersecting;
        if (visible && wasVisible === false) draw();
        wasVisible = visible;
      }
    });
    io.observe(c);
    return () => io.disconnect();
  });

  // The colorblind flag is read by draw() so the draw effect repaints on a toggle; the raster
  // and the zone colours both follow it.
  const cb = $derived(colorblindOn());

  function draw() {
    const c = canvas;
    if (!c) return;
    const colorblind = cb;
    if (c.width !== bw || c.height !== bh) {
      c.width = bw;
      c.height = bh;
    }
    const ctx = c.getContext('2d');
    if (!ctx) return;
    // Pan/zoom (lib/radarview.js) applied AT DRAW TIME: every destination
    // below is the fit geometry moved by (tx, ty) and scaled by z, in the
    // backing store — never a CSS transform on the canvas (a CSS transform
    // would move getBoundingClientRect and break heatselect's client →
    // image mapping and every world read with it). The ctx transform stays
    // identity: chrome (fonts, line widths) then keeps its screen size by
    // construction, while world geometry follows the view through the
    // coordinate math itself.
    const v = pz;
    ctx.clearRect(0, 0, bw, bh);
    const set = tiles && isCurrentSet(tiles) ? tiles : null;
    if (set) {
      // The map picture from tiles: transparent outside the map, as the image is.
      drawSurfaceTiles(ctx, set, tileParams(v));
    } else if (radar) {
      // Radar art → device-pixel backing: smoothing high, and no
      // CSS-pixel upscale on either side of this draw. Below fit (z < 0.5
      // floor) the image letterboxes inside the unchanged backing store —
      // the recoverability the zoom floor exists for.
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(radar, v.tx, v.ty, bw * v.z, bh * v.z);
    } else {
      // No radar art (missing pack, or a pack without an image): one
      // generic presentation — dark surface + plain coordinate grid,
      // same line colors as the replay renderer's grid.
      ctx.fillStyle = '#0a0d12';
      ctx.fillRect(v.tx, v.ty, bw * v.z, bh * v.z);
      drawPlainGrid(ctx, v);
    }
    drawOverlay(ctx, colorblind, v);
    if (showZones) drawZones(ctx, v);
  }

  // Zone outlines: each zone's XY footprint through the LIVE floor's
  // transform (the same world→image mapping as the radar), filled faintly
  // and outlined, with its label at the centroid. Neutral colours only:
  // CT/T colours are reserved for side data (owner ruling R5). The zones carry
  // no statistic: the Zones toggle only shows or hides outlines and names.
  // zoneShapes holds each zone as one set of loops (finalZoneShapes): the
  // smaller of two overlapping zones wins, the larger is cut, and a contained
  // zone is a hole. Each zone is one path, filled even-odd.
  //
  // The label placement's pan cache (zonelabel.js placeZoneLabelsCached):
  // component state, never rendered — { sig, dpr, placed }, keyed by
  // everything but the translation and the zoom (see the call inside drawZones).
  const labelCache = { sig: null, dpr: 0, placed: [] };

  function drawZones(ctx, v) {
    if (!baseTf || !zoneShapes.length) return;
    const sx = bw / W;
    const sy = bh / H;
    // The view baked into the coordinate math (draw-time application):
    // every point lands where the radar image lands, so the outlines
    // follow pan and zoom with the art they sit on.
    const k = v.z;
    // The view baked into the coordinate math (draw-time application):
    // every point lands where the radar image lands, so the outlines
    // follow pan and zoom with the art they sit on. at0 is the UNZOOMED,
    // translation-ZERO form (the label placer's input, below — its
    // placements come back scaled by k and translated by (v.tx, v.ty));
    // at is that plus the zoom and the translation, so the formula exists
    // exactly once.
    const at0 = (x, y) => {
      const p = baseTf.toImage(x, y);
      return [p.x * sx, p.y * sy];
    };
    const at = (x, y) => {
      const [px, py] = at0(x, y);
      return [px * k + v.tx, py * k + v.ty];
    };
    ctx.save();
    ctx.lineWidth = Math.max(1, dpr);
    ctx.strokeStyle = 'rgba(240, 242, 246, 0.7)';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const paint = (loops) => {
      ctx.beginPath();
      for (const loop of loops) {
        loop.forEach(([x, y], i) => {
          const [px, py] = at(x, y);
          if (i === 0) ctx.moveTo(px, py);
          else ctx.lineTo(px, py);
        });
        ctx.closePath();
      }
      ctx.fill('evenodd');
      ctx.stroke();
    };
    for (const g of zoneShapes) {
      ctx.fillStyle = 'rgba(240, 242, 246, 0.07)';
      if (g.loops.length) paint(g.loops);
    }
    // Names go on top of every fill. zonelabel.js places each one in pixel
    // space: the centre with the most room inside its area, clear of the holes
    // and of the names already placed; the font shrinks (11 to 8 css px) when
    // the box does not fit, and a small area that fits nothing gets no name.
    // Under the view the FONT stays at its screen size. The placement is
    // computed ONCE per zone set / transform / canvas size, in unzoomed
    // space (at0, the groups below), and its box centres are then scaled by
    // the zoom and translated by the pan — so a zoom step moves the labels
    // with the zones and never re-runs the grid search + measureText
    // ladder. Owner decision: a zoomed zone gets no extra room for its
    // name; the placement is the unzoomed one, only moved.
    //
    // The sig names every input the placement reads (the zone set, the
    // transform, the drawn scale); zoom and pan are not in it (dpr rides
    // the options).
    const placed = placeZoneLabelsCached(
      zoneShapes.map((g) => ({
        label: g.label,
        holes: g.holes.map((loop) => loop.map(([x, y]) => at0(x, y))),
        areas: g.areas.map((a) => ({
          loops: a.loops.map((loop) => loop.map(([x, y]) => at0(x, y))),
          anchor: at0(a.anchor[0], a.anchor[1]),
          size: a.size * sx * sy,
        })),
      })),
      {
        dpr,
        tx: v.tx,
        ty: v.ty,
        scale: k,
        sig: [zoneShapes, baseTf, sx, sy],
        measure: (text, px) => {
          ctx.font = `${px}px "Noto Sans", sans-serif`;
          return ctx.measureText(text).width;
        },
      },
      labelCache,
    );
    ctx.fillStyle = 'rgba(240, 242, 246, 0.9)';
    for (const p of placed) {
      ctx.font = `${p.px}px "Noto Sans", sans-serif`;
      ctx.fillText(zoneShapes[p.g].label, p.x, p.y);
    }
    ctx.restore();
  }

  // Plain grid drawn straight in device pixels (the 64-image-px step of
  // renderer.drawGrid(), scaled and snapped so lines stay hairlines) —
  // inside the image's view rect, so it pans and zooms with the art it
  // stands in for. At the fit view (z 1, no pan) this is byte-identical
  // to the unviewed grid: origin 0, extent = the backing store.
  function drawPlainGrid(ctx, v) {
    const sx = bw / W;
    const sy = bh / H;
    const x0 = v.tx;
    const y0 = v.ty;
    const x1 = v.tx + bw * v.z;
    const y1 = v.ty + bh * v.z;
    ctx.strokeStyle = 'rgba(215, 221, 232, 0.06)';
    ctx.lineWidth = 1;
    ctx.beginPath();
    const stepX = 64 * sx * v.z;
    const stepY = 64 * sy * v.z;
    for (let x = x0 + stepX; x < x1; x += stepX) {
      const px = Math.round(x) + 0.5;
      ctx.moveTo(px, y0);
      ctx.lineTo(px, y1);
    }
    for (let y = y0 + stepY; y < y1; y += stepY) {
      const py = Math.round(y) + 0.5;
      ctx.moveTo(x0, py);
      ctx.lineTo(x1, py);
    }
    ctx.stroke();
    // extent border
    ctx.strokeStyle = 'rgba(58, 67, 86, 0.9)';
    ctx.lineWidth = 2;
    ctx.strokeRect(x0 + 1, y0 + 1, x1 - x0 - 2, y1 - y0 - 2);
  }

  // Overlay raster cache: the field→pixel render is the expensive step;
  // redraws (radar arrival, resize) reuse it while both inputs — the
  // grid object and the device-pixel rect size — are unchanged.
  let overlay = null; // { grid, ow, oh, cv } | null

  // The render-resolution cap (K in drawOverlay): the raster never
  // renders more than K× the BACKING store's pixels, so the zoom tail
  // costs a bounded number of pixels instead of O(z²).
  const OVERLAY_PIXEL_CAP = 4;

  function overlayCanvas(g, ow, oh, colorblind) {
    if (overlay && overlay.grid === g && overlay.ow === ow && overlay.oh === oh && overlay.cb === colorblind) {
      return overlay.cv;
    }
    const cv = document.createElement('canvas');
    cv.width = ow;
    cv.height = oh;
    const octx = cv.getContext('2d');
    if (!octx) return null;
    const img = octx.createImageData(ow, oh);
    img.data.set(renderHeatField(g.cells, g.w, g.h, g.max, g.kind === 'kd', ow, oh, colorblind));
    octx.putImageData(img, 0, 0);
    overlay = { grid: g, ow, oh, cb: colorblind, cv };
    return cv;
  }

  function drawOverlay(ctx, colorblind, v) {
    // Floor-mismatch gate (owner rule): the raster draws ONLY while the
    // live floor is the floor it was fetched for — a floor switch clears
    // the overlay from view (the new floor has no data yet) while the
    // radar image flips immediately; Regenerate records the selected
    // index as gridLayer and the raster is drawn again. Before the first
    // Generate `grid` is null so nothing draws regardless (gridLayer
    // starts at 0 = layer's initial value); with no pack layers the
    // selector is hidden so `layer` never leaves 0 — the single-layer /
    // no-pack / bundled-grid fallbacks always pass this gate, unchanged.
    if (layer !== gridLayer) return;
    const g = grid;
    if (!baseTf || !g || !g.w || !g.h) return;
    const cells = g.cells;
    if (!cells || cells.length < g.w * g.h) return;
    const cw = (g.maxX - g.minX) / g.w;
    const ch = (g.maxY - g.minY) / g.h;
    if (!(cw > 0) || !(ch > 0)) return;

    // World-bounds rect → device pixels (image space × the device
    // scale). The overlay is rendered AT that rect's device resolution
    // and drawn ~1:1 (fractional origin keeps it locked to world space;
    // the ≤1 device-px edge softness beats a half-pixel world shift).
    // Top-left is (minX, maxY) because toImage flips Y. Cells whose
    // bounds run past the radar simply clip. The image space here is the
    // LIVE floor's — the gate above guarantees that is also the floor the
    // raster was fetched for (same index whenever anything is drawn).
    //
    // Under the view the raster re-renders at ZOOMED device size (rw/rh
    // carry the zoom into the cache key, so a zoom step invalidates it
    // and renderHeatField runs again at the new resolution) and draws at
    // the view's rect — but only up to a RESOLUTION CAP: the render is
    // capped at K = 4× the BACKING store's pixels
    // (s = min(1, √(K·bw·bh / (ow·z · oh·z))), rw = round(ow·z·s)).
    // Below the cap nothing changes (crisp cells exactly as before);
    // above it the raster upscales through the existing drawImage
    // smoothing — a heat field is smooth, while an uncapped re-render is
    // an O(z²) pixel cost per wheel tick (~25 MP / ~102 MB of
    // ImageData at z 8 for a full-radar raster), which was the actual
    // zoom-jank bug. Past the cap rw/rh stop growing with z, so the
    // rw/rh-keyed cache also coalesces zoom steps past it.
    const p0 = baseTf.toImage(g.minX, g.maxY);
    const p1 = baseTf.toImage(g.maxX, g.minY);
    const sx = bw / W;
    const sy = bh / H;
    const ox = p0.x * sx;
    const oy = p0.y * sy;
    const ow = Math.max(1, Math.round((p1.x - p0.x) * sx));
    const oh = Math.max(1, Math.round((p1.y - p0.y) * sy));
    const cap = Math.min(1, Math.sqrt((OVERLAY_PIXEL_CAP * bw * bh) / (ow * v.z * oh * v.z)));
    const rw = Math.max(1, Math.round(ow * v.z * cap));
    const rh = Math.max(1, Math.round(oh * v.z * cap));
    const off = overlayCanvas(g, rw, rh, colorblind);
    if (!off) return;
    ctx.save();
    ctx.imageSmoothingEnabled = true;
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(off, ox * v.z + v.tx, oy * v.z + v.ty, ow * v.z, oh * v.z);
    ctx.restore();
  }

  // Click/drag → world coords. Client pixels map through the displayed size
  // to IMAGE space (the backing store is device pixels, so c.width is the
  // wrong scale here); all of that math is lib/heatselect.js — one formula
  // shared by the bare click and the rubber-band drag.
  //
  // Two gestures, one drill — the callback's THIRD argument names which
  // (Heatmaps.onRegion pads only a 'cell'):
  //   • a BARE CLICK (pointer down + up with under 4px of movement) emits
  //     the CELL containing the point — exactly what the map did before the
  //     drag existed, snapped to cell size;
  //   • a DRAG emits the world box it spans, AS DRAWN (owner fix
  //     2026-11-16: no clip to the raster's bounds, no anchor-cell
  //     fallback — the user drew this box, so the filter is what they
  //     drew; a box over a non-playable margin honestly queries, and can
  //     honestly return, nothing). The overlay's presence means "this
  //     release selects a region": a sub-threshold wobble draws no box at
  //     all.
  //
  // No bbox for this kind (heatRegionTakesBBox — the view's nav gate is the
  // same predicate) → the gesture does nothing: a drill that navigated
  // nowhere useful would open the replay with no region selected. The gate
  // runs at POINTERDOWN, so a bbox-less kind never starts a gesture. The
  // cell readout under the cursor stays available (the title still names
  // what the map shows) — only the DRILL affordance goes away.
  // The cell's DISPLAYED value rides the callback (second argument): the
  // post-smear figure the overlay paints — cells are row-major with row 0
  // at grid.minY, the convention this cell math and heatramp's
  // sampleField share — so the view can read the SIGN of a signed kd
  // cell (> 0 killers stood here, < 0 victims fell here —
  // heatmap.go combineSignedHeatmaps, kills − deaths). A cell outside
  // the grid reads undefined (no signal — never a fabricated 0). A drag
  // carries the ANCHOR cell's value — the SECOND argument only, never
  // its bbox as a substitute region — because it is where the gesture
  // started reading from; a gesture that starts off the raster thus
  // carries an undefined value while the region stays the drawn box.
  //
  // The gesture state below is transient component $state — never viewstate,
  // never the URL (State placement: a half-finished drag never restores).
  let drag = $state(null); // { left, top, width, height } CSS px | null
  let anchor = null; // press point + canvas rect (plain: never rendered)

  function beginDrag(e) {
    const c = canvas;
    if (!c) return;
    // Middle button = pan (the owner's ruling: pan is middle-drag on
    // every radar surface — heatmap, zones radar, zone editor — while
    // left-drag keeps its own meaning, the region drill here). It claims
    // nothing else: no anchor, no drill, no read. preventDefault stops
    // the browser's autoscroll-on-middle-click default.
    if (e.button === 1) {
      e.preventDefault();
      panning = { x: e.clientX, y: e.clientY };
      if (typeof c.setPointerCapture === 'function') {
        try {
          c.setPointerCapture(e.pointerId);
        } catch {
          /* not capturable — the drag still works over the canvas */
        }
      }
      return;
    }
    if (!drillable || e.button !== 0) return;
    // baseTf (the LIVE floor's mapping — same space as the image on screen
    // and the W/H below): the gesture drills into the world region the
    // cursor is over on the radar the user is actually looking at.
    if (!baseTf || !c || !grid || !grid.w || !grid.h) return;
    const cw = (grid.maxX - grid.minX) / grid.w;
    const ch = (grid.maxY - grid.minY) / grid.h;
    if (!(cw > 0) || !(ch > 0)) return;
    const rect = c.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    anchor = { x: e.clientX, y: e.clientY, rect };
    drag = null;
    // Capture keeps the gesture alive past the canvas edge. jsdom has no
    // setPointerCapture at all (and a browser may refuse it for a detached
    // element) — guarded, because a failed capture must never swallow the
    // drag; the overlay simply stops at the canvas then.
    if (typeof c.setPointerCapture === 'function') {
      try {
        c.setPointerCapture(e.pointerId);
      } catch {
        /* not capturable — the in-canvas gesture still works */
      }
    }
  }

  function moveDrag(e) {
    // A middle-drag pans, in backing px: client px map into the backing
    // store the same way every client → px read on this canvas maps them
    // (rect vs canvas size). The drill below never sees a middle drag —
    // anchor is only ever set by a left press.
    if (panning) {
      const rect = canvas.getBoundingClientRect();
      if (!(rect.width > 0) || !(rect.height > 0)) return;
      const dx = ((e.clientX - panning.x) * canvas.width) / rect.width;
      const dy = ((e.clientY - panning.y) * canvas.height) / rect.height;
      // clampPan after panView (radarview.js): the drag stops at the
      // bound — the image can never be panned fully off-stage.
      pz = clampPan(panView(pz, dx, dy), canvas.width, canvas.height);
      panning = { x: e.clientX, y: e.clientY };
      return;
    }
    if (!anchor) return;
    // Under the threshold the gesture is still a click: no box, so the
    // overlay never shows a selection the release will not make.
    drag = isBareClick(anchor.x, anchor.y, e.clientX, e.clientY)
      ? null
      : overlayRect(anchor.x, anchor.y, e.clientX, e.clientY, anchor.rect);
  }

  function endDrag(e) {
    const wasPan = panning !== null;
    panning = null;
    const a = anchor;
    anchor = null;
    drag = null;
    if (!a && !wasPan) return;
    if (typeof canvas?.setPointerCapture === 'function') {
      try {
        canvas.releasePointerCapture(e.pointerId);
      } catch {
        /* never captured */
      }
    }
    // A pan ends with its own gesture: it emits no region (the drill is
    // left-drag's alone).
    if (wasPan) return;
    if (!drillable) return;
    // The release decides, not the overlay: a press with no move (or one
    // that never cleared the threshold) is the old cell click.
    if (isBareClick(a.x, a.y, e.clientX, e.clientY)) {
      emitCell(e.clientX, e.clientY, a.rect);
      return;
    }
    // A DRAG emits EXACTLY the world rect it spans (owner fix 2026-11-16 —
    // see the gesture contract above): no intersectGrid clip, no
    // anchor-cell fallback. The old clip existed only to serve the view's
    // cell pad, and it could both shrink the drawn box (dropping valid
    // either-endpoint rows — the kills raster plots the attacker while the
    // store predicate matches either endpoint) and replace a margin
    // selection outright with the cell under the drag start. The world box
    // runs through the COMPOSED transform (pack truth + this radar's
    // pan/zoom), so the box is the region the cursor actually spanned on
    // the zoomed radar — the drill keeps working under zoom.
    const box = dragWorldBox(tf, a.rect, W, H, a.x, a.y, e.clientX, e.clientY);
    if (!box) return;
    // The anchor cell contributes its VALUE only (the kd sign source the
    // view reads) — cellAt returns null only for a degenerate grid, in
    // which case the value is missing, never fabricated.
    const anchorCell = cellAt(grid, clientToWorld(tf, a.rect, a.x, a.y, W, H));
    onRegion(box, anchorCell ? anchorCell.value : undefined, 'drag');
  }

  function cancelDrag() {
    panning = null;
    anchor = null;
    drag = null;
  }

  // The bare click: the cell containing the point (heatselect's cellAt —
  // row-major, row 0 at grid.minY, missing value outside the raster).
  // 'cell' tags the emission so the view applies grid.pad to THIS shape
  // only (the pad's contract is the clicked cell — see Heatmaps.onRegion).
  // Through the composed transform, so a click lands on the cell under
  // the cursor at any zoom.
  function emitCell(clientX, clientY, rect) {
    const world = clientToWorld(tf, rect, clientX, clientY, W, H);
    const cell = world && cellAt(grid, world);
    if (!cell) return;
    onRegion(cell.bbox, cell.value, 'cell');
  }

  // Wheel zoom, zoom-to-cursor, on the heat canvas — the zone editor's
  // wiring (lib/radarview.js): the listener must be NON-PASSIVE to
  // preventDefault, so it is attached by hand with its cleanup (the
  // replay's lib/replay/input.js shape), not through a Svelte attribute.
  // It keys only on the canvas element: the handler reads pz live (an
  // event listener runs outside any reactive context), so a zoom never
  // re-attaches the listener. At a clamp the wheel falls through to the
  // page instead of being swallowed.
  $effect(() => {
    const c = canvas;
    if (!c) return;
    const onWheel = (e) => {
      const rect = c.getBoundingClientRect();
      if (!(rect.width > 0) || !(rect.height > 0)) return;
      const px = ((e.clientX - rect.left) * c.width) / rect.width;
      const py = ((e.clientY - rect.top) * c.height) / rect.height;
      const next = zoomAt(pz, e.deltaY < 0 ? 1.15 : 1 / 1.15, px, py);
      if (next.z === pz.z) return;
      e.preventDefault();
      // Defensive clamp after zoomAt (radarview.js): a zoom-out carried
      // the anchor translation outward; the bound holds either way.
      pz = clampPan(next, c.width, c.height);
    };
    c.addEventListener('wheel', onWheel, { passive: false });
    return () => c.removeEventListener('wheel', onWheel);
  });
</script>

<div class="heat-canvas-wrap" bind:clientWidth={boxW}>
  <canvas
    bind:this={canvas}
    class="heat-canvas"
    width={bw}
    height={bh}
    title={drillable ? S.common.heatmapLayerDrillTitle : S.common.heatmapLayerNoDrillTitle}
    style={drillable ? undefined : 'cursor: default'}
    onpointerdown={beginDrag}
    onpointermove={moveDrag}
    onpointerup={endDrag}
    onpointercancel={cancelDrag}
    aria-label={S.common.heatmapLayerLabel}
  ></canvas>
  {#if drag}
    <div
      class="heat-selbox"
      style={`left:${drag.left}px;top:${drag.top}px;width:${drag.width}px;height:${drag.height}px`}
    ></div>
  {/if}
  {@render children?.()}
</div>
