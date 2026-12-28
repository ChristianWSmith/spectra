<script>
  // ZonesRadar — the radar the Positioning → Zones panels draw (Match, Profile
  // and Maps): the map picture as the base (the pack's radar tiles, or its radar image
  // for a map without tiles), the map's ACTIVE zone set drawn
  // over it, each zone FILLED with the heat ramp at its stored figure and
  // labelled with two lines — the zone's name, then "<kind>: <figure>".
  //
  // It is a canvas, so the geometry and colour maths live in pure modules
  // (zonefootprint.js, zonelabel.js, zoneramp.js) and are unit tested there;
  // this file only wires them. It draws even when the pack ships no radar art
  // (a dark stage under the zones) and guards getContext, because jsdom
  // returns null from it — a DOM harness therefore asserts the MOUNT, the
  // controls and the drawn LABELS (a recording context sees fillText), never
  // pixels.
  //
  // No aggregation happens here: `unit` is the panel's stored-metric read and
  // `subject` is the row's subject — '' for the all-players aggregate metric
  // the panel chose (AGENTS "View computation": a view never sums rows).
  //
  //   map         the map the zone set and the value dims name; '' is the
//               RESERVE state a panel renders while no map is picked: the
//               same frame, the same fitRadar cap and the same pre-pack
//               aspect, no pack read, no paint, no text list — the blank box
//               IS the loaded box (the panel's heat-radar-reserve marker
//               rides the wrap while no map is picked)
  //   zoneMeta    the map's active zone set (the panel's subscription)
  //   unit        the panel's read, partitioned by (subject, dim)
  //   subject     the row's subject ('' = the all-players aggregate)
  //   kind        the heat kind the figures were GENERATED under (its label, the
  //               shape and colour, and the kind a region click drills into).
  //               The panels pass their snapshot, which moves only on Generate:
  //               the live kind select never relabels the drawn zones
  //   format      the metric catalog's format tag for the figure, snapshotted
  //               with kind at Generate
  //   layer       the LIVE floor index — the panel owns it (viewstate) and
  //               this radar draws the band it names; a clamp on a pack that
  //               has fewer panels is the panel's (it owns the index)
  //   onLayers    reports the pack's panel list upward (the panel composes
  //               the floor's z band into its Generate filter from it — the
  //               panel must NOT load the pack itself: loadMapPack never
  //               caches, so a second loader is a second meta.json read)
  //   onCanvas    the Save bridge: this radar's canvas element and its settle (a promise
  //               of the tiles on screen, awaited before a save; withdrawn as
  //               null on teardown), exactly HeatmapLayer's
  //   onRegion    (zone, kind) => void: a bare left click on a zone. The panel maps
  //               it to the same region drill the heatmap's click performs
  //
  // The panels render their own Generate / Regenerate / Save / Clear cluster
  // (the .heat-foot float) at the panel's root, beside this radar: the radar's
  // wrap is capped by --radar-h × aspect, so its bottom-right corner is not
  // the panel's. This component draws the stage and nothing else.
  import * as S from '../strings/index.js';
  import { DASH, fmtMetric } from '../fmt.js';
  import { heatKindLabel, heatRegionTakesBBox } from '../heatkinds.js';
  import { colorblindOn } from '../chartcolors.svelte.js';
  import { whileCurrent } from '../current.js';
  import { onAssetsChanged } from '../services.js';
  import { fitRadar } from '../fitradar.js';
  import {
    loadCachedMapPack,
    invalidateCachedMapPacks,
    loadRadarImage,
    invalidateRadarImages,
  } from './mapxform.js';
  import { finalZoneShapes, zoneAt } from './zonefootprint.js';
  import { onTilesChanged, isCurrentSet } from './radartiles.js';
  import { loadSurfaceTiles, drawSurfaceTiles, settleSurfaceTiles, tileSection } from './radarsurface.js';
  import { isBareClick } from '../heatselect.js';
  import { placeZoneLabelsCached } from './zonelabel.js';
  import { zoneScale, zoneFill } from './zoneramp.js';
  import { dimPres, valueOrNull, STATE_WORD } from '../builtins/match/panelhelpers.js';
  import { seed, remember, mapKey } from '../viewstate.svelte.js';
  import { zoomAt, panView, clampPan, resetView } from '../radarview.js';
  import { rafCoalesce } from '../rafcoalesce.js';

  let {
    map = '',
    zoneMeta = null,
    unit = null,
    subject = '',
    // Vestigial fallback (every panel binds `kind`): K/D, the default kind
    // the zones panels start on (zoneDefaults, owner 2026-12-11).
    kind = 'kd',
    format = 'int',
    layer = 0,
    onLayers = () => {},
    onCanvas = () => {},
    // A left-button click (a bare click, not a drag) on a zone: onRegion(zone, kind),
    // where zone is the drawn shape the point falls in ({ key, label, loops }) and
    // kind the heat kind the radar draws. Nothing fires on a pan, a click off every
    // zone, or while no map is picked.
    onRegion = () => {},
  } = $props();

  // The pack: radar art, the shared transform and the per-floor panels
  // (lib/components/mapxform.js — THE pack→transform reader). Loaded once per
  // map, superseded by a later map through whileCurrent — and re-loaded on
  // every finished CS2 extraction (packTick, below): the pack files are
  // written by the in-app extractor and announced through onAssetsChanged, so
  // that is the one event that can CREATE a pack (both meta.json sources 404
  // before it — every map outside the bundled ones) or MOVE its transform,
  // radar size or layers. A panel opened while "Read CS2 data" was still
  // running used to keep whatever it had loaded then — the pre-promote
  // meta.json or the 404 behind the "map not found" note — for the rest of the
  // visit, while the active-zone labels beside it refreshed normally.
  let pack = $state(null);
  let packTried = $state(false);
  let packTick = $state(0);
  $effect(() => {
    const off = onAssetsChanged(() => {
      invalidateCachedMapPacks();
      invalidateRadarImages();
      packTick++;
    });
    return () => off?.();
  });
  $effect(() =>
    whileCurrent((isCurrent) => {
      const m = map;
      void packTick;
      pack = null;
      packTried = false;
      if (!m) return;
      loadCachedMapPack(m).then((p) => {
        if (!isCurrent()) return;
        pack = p;
        packTried = true;
        // The floor index is the PANEL's (viewstate): it clamps an
        // out-of-range restored index against this list when onLayers
        // delivers it — this radar only draws the band it is given.
      });
    }),
  );

  // The pack's radar panels; the floor select (rendered by the shared
  // HeatControls group) shows only for a genuinely multi-floor pack
  // (HeatmapCard's rule — one zone set cannot be split across floors, so
  // there is deliberately no "all floors" option).
  const layers = $derived(
    pack && pack.transform && Array.isArray(pack.transform.layers) ? pack.transform.layers : [],
  );
  const xf = $derived(pack && pack.transform ? pack.transform : null);
  const liveLayer = $derived(layers[layer] || null);

  // The pack's panel list travels UP to the panel (onLayers): the panel owns
  // the floor index (viewstate) and composes the floor's own z band into its
  // Generate filter, so it needs exactly this list — never a second
  // loadMapPack of its own (loadMapPack never caches, so a second loader
  // would double every meta.json read). Fires on every pack change; the
  // panel's handler is a stable const, so a re-render re-delivers nothing.
  $effect(() => {
    onLayers(layers);
  });
  // Image space follows the LIVE floor, so the radar, the zone band and the
  // canvas aspect all move together when the selector flips.
  const baseTf = $derived(liveLayer ? liveLayer.tf : xf);
  const W = $derived(liveLayer ? liveLayer.width : xf ? xf.width : 1024);
  const H = $derived(liveLayer ? liveLayer.height : xf ? xf.height : 1024);

  // The SIZING pair the box is BUILT from: the live pack's image-space dims
  // once the current radar state has settled (radarReady, below), the last
  // settled pair while a new map's read is in flight, and the 1024² fallback
  // before any read settles — the PRE-PACK box, which is exactly the box a
  // panel's pre-map reserve draws (the heat-radar-reserve chain: same fitRadar
  // cap, same --heat-aspect fallback). Freezing the pair keeps the FRAME's box
  // frozen with the frame: `pack = null` is synchronous on a map change, and
  // sizing at the fallback mid-flight would resize the wrap around the frozen
  // pixels (the frame freeze has to hold the box too). The adoption effect is
  // declared BEFORE the draw effect, so in one flush the pair is current
  // before draw() reads it through bw/bh.
  let shownW = 1024;
  let shownH = 1024;

  // The radar's ASPECT for --heat-aspect (style-m3a.css .heat-canvas-wrap:
  // width cap = height cap × aspect) — the radar-sizing concept's existing
  // spelling, shared with the heatmap rather than forked for zones — read off
  // the frozen pair, so an in-flight read never moves the cap.
  const heatAspect = $derived.by(() => {
    if (shownW > 0 && shownH > 0) return Math.round((shownW / shownH) * 1000) / 1000;
    return 1;
  });

  // A frame has been painted on this canvas at least once: it arms the
  // loading line below (an EMPTY box is the only thing that ever needs one)
  // and it is what the draw freeze protects on a map/set switch — the first
  // load deliberately paints nothing until radarReady lets ONE frame through,
  // so this stays false until that first paint.
  let paintedOnce = $state(false);

  // The one line that says why no radar art is on screen: the pack has no
  // transform to place the zones with (settled), or — and only while the box
  // on screen would otherwise stay EMPTY and unexplained — a read that has
  // not settled after PACK_NOTE_DELAY_MS. A fast flight never shows it (the
  // freeze's pin), and a switch that holds a coherent frame never does
  // either: its flight is not an empty box, the frame says what is on screen.
  // A generous delay: the line is feedback for a GENUINELY slow local read
  // (an extraction running, a busy disk), never a spinner for the normal
  // one — and the margin keeps the freeze pin's flight window well clear of
  // it on a loaded machine.
  const PACK_NOTE_DELAY_MS = 1000;
  let packSlow = $state(false);
  const packNote = $derived.by(() => {
    if (!map) return '';
    if (!pack) {
      if (packTried) return S.fill(S.heatmaps.zoneRadarNoMap, { map });
      return packSlow && !paintedOnce ? S.heatmaps.loadingMapPack : '';
    }
    if (!pack.transform) return S.fill(S.heatmaps.zoneRadarNoMap, { map });
    return '';
  });
  // The delay's arm/clear: one timer per in-flight read, cancelled the moment
  // the read settles (or the frame paints), so the line can never outlive the
  // state it explains.
  $effect(() => {
    const waiting = !!map && !pack && !packTried && !paintedOnce;
    if (!waiting) {
      packSlow = false;
      return;
    }
    const t = setTimeout(() => (packSlow = true), PACK_NOTE_DELAY_MS);
    return () => clearTimeout(t);
  });

  let canvas = $state(null);
  let radar = $state(null); // decoded radar image | null
  // The map's radar tile set for the live section (radartiles.js): undefined while it
  // loads, null when the map has no tiles (the image path then applies), else the set.
  let tiles = $state.raw(undefined);
  let tileTick = $state(0); // counts tile arrivals: each one repaints
  const tileHolder = {}; // this radar's own pins (radartiles.js view.holder)
  // The current map's radar image FAILED to decode: the pack read settled but
  // its image did not, so the stage IS this map's frame (radarReady below must
  // not wait for an image that will never land).
  let imgFailed = $state(false);
  let boxW = $state(0); // wrapper content width (CSS px)
  let dpr = $state(1);

  // Pan/zoom (lib/radarview.js): view-local working state in the registry
  // (AGENTS State placement), per MAP — a radar maps one map's world onto
  // its own image, so the record rides mapKey: a map change seeds the
  // incoming map's OWN entry (first visit: the fit reset resetView()
  // returns), never the outgoing map's zoom, and a remount restores that
  // map's view instead of wiping it (ZoneSetEditor's combined
  // re-seed/write-through effect, the viewstate match-record shape). It
  // lives HERE, not in the panel's record: the wheel and middle-button
  // handlers and the draw all live in this radar, and the panels are the
  // floor's owners (parity lifted `layer` up to them) — the pan/zoom view
  // is the radar's own, exactly like the editor's. tx/ty are TRANSLATION
  // IN BACKING px (the zone editor's convention — radarview states
  // translations in canvas px), read directly by the draw.
  let pz = $state(resetView());
  let pzKey = $derived(mapKey('zones-radar', map));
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
  // Middle-button pan in flight: the last pointer position (client px), or
  // null. A middle-drag claims nothing else — no read, no control, no
  // floor select (that one is DOM) — so it coexists with every left
  // gesture the panels own.
  let panning = $state(null); // { x, y }

  // The Save bridge (HeatmapLayer's, verbatim): this radar's canvas is
  // private, so the panel's floating Save reaches it only through this
  // callback — handed over when bind:this lands, withdrawn (null) on
  // teardown, so the panel never holds a dead element.
  // The bridge also hands the settle: the tiles of the view on screen (Save awaits it).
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
    return tiles && isCurrentSet(tiles)
      ? settleSurfaceTiles(tiles, () => tileParams(pz, shownW, shownH), draw)
      : Promise.resolve();
  };

  $effect(() => {
    const update = () => (dpr = Math.max(1, window.devicePixelRatio || 1));
    update();
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  });

  // The image file the CURRENT pack/floor names — '' while no pack has
  // settled for this view (a read in flight, or a pack without art): no image
  // can ever land for that view, so it never gates the readiness below.
  const radarFile = $derived(
    !map
      ? ''
      : ((liveLayer && liveLayer.file) ||
        (pack && pack.meta && pack.meta.radar && pack.meta.radar.file) ||
        ''),
  );

  $effect(() => {
    const file = radarFile;
    // A map with tiles draws them: its image is not loaded at all.
    if (tiles !== null || !map || !file) {
      radar = null;
      imgFailed = false;
      return;
    }
    const base = pack.base || '/maps/' + encodeURIComponent(map);
    let live = true;
    imgFailed = false; // a new attempt: the previous failure does not vouch for this one
    loadRadarImage(`${base}/${file}`)
      .then((img) => {
        if (live) radar = img;
      })
      .catch(() => {
        // A failed decode un-gates radarReady: the stage is this map's frame,
        // and freezing on the previous map's pixels would be the worse bug
        // (the zone set editor's rule, 7b0d93e4).
        if (live) {
          radar = null;
          imgFailed = true;
        }
      });
    return () => {
      live = false;
    };
  });

  // The CURRENT map's radar state has settled: the pack read finished
  // (packTried) and the layer's image either decoded (radar), will never
  // exist for this view (no file: the stage is its own frame) or failed
  // (imgFailed). Until it is ready the draw effect returns BEFORE touching
  // the canvas — setting c.width alone clears the backing store, which is the
  // flash this gate exists for: the first load holds the reserved empty box
  // until its ONE paint, and a map/set switch keeps the last coherent frame.
  // Deliberately NOT stale-while-revalidate of the pack — the old pack's
  // transform would place the new map's zones in the wrong coordinates.
  // With tiles, the state settles when the tile set has answered and the tiles of the
  // view are ready (or failed): tileReady. Without tiles (null) the image rule applies.
  const tileState = $derived(pack ? tiles : null);
  const radarReady = $derived(
    packTried &&
      (tileState === undefined
        ? false
        : tileState
          ? true
          : radar !== null || !radarFile || imgFailed),
  );

  // The tile set of the live section, per map, section and pack. A new map or floor
  // drops the old answer at once, and a late answer for a map that is no longer live
  // is dropped (the live guard).
  $effect(() => {
    const m = map;
    const p = pack;
    const section = tileSection(liveLayer);
    tiles = undefined;
    if (!m || !p) return;
    let live = true;
    loadSurfaceTiles(p.base || '/maps/' + encodeURIComponent(m), section, () =>
      tileParams(pz, W, H),
    ).then(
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
  // A tile that arrives repaints the radar (the paint effect below reads tileTick).
  $effect(() => onTilesChanged(() => (tileTick += 1)));

  // The tile geometry of this radar (radarsurface.js) for a backing store bw x bh and
  // an image of w x h: the zoom and pan are in backing px, as drawImage places the image.
  function tileParams(zoom, w, h) {
    if (!baseTf || !w || !h) return null;
    return {
      kx: (bw / w) * zoom.z,
      ky: (bh / h) * zoom.z,
      dx: zoom.tx,
      dy: zoom.ty,
      bw,
      bh,
      W: w,
      H: h,
      scale: baseTf.scale,
      holder: tileHolder,
    };
  }

  // The live floor's final zone shapes (zonefootprint.js: overlap-trimmed,
  // holes, and each shape's `key` — its index in meta.places, which is the
  // zone_key the stored value is dimmed by).
  const zoneShapes = $derived(
    zoneMeta
      ? finalZoneShapes(
          'zones:' + map,
          zoneMeta,
          liveLayer ? liveLayer.zMin : null,
          liveLayer ? liveLayer.zMax : null,
        )
      : [],
  );

  // One stored figure per (subject, dim) — the panel's read, never summed here.
  const presAt = (key) => dimPres(unit, subject, `${map}|${key}`);
  const valueAt = (key) => valueOrNull(presAt(key));

  // The text of one figure: the value, the dash, or the state's word. A
  // pending cell carries no text (its dot has no word) — the label line is
  // simply not drawn yet, never a dash that would read as "no data".
  const presText = (pres) => {
    if (pres.kind === 'value') return fmtMetric(pres.value, format);
    if (pres.kind === 'nodata') return DASH;
    if (pres.kind === 'pending') return '';
    return STATE_WORD[pres.state] || DASH;
  };

  // The label list: EXACTLY the zones the canvas draws on the live floor
  // (zoneShapes — the same derived set drawZones iterates), in the draw
  // order, as the radar's text alternative (a screen reader gets what the
  // picture shows; owner ruling: the list mirrors the drawing, so a zone
  // with no geometry on this floor is drawn nowhere and leaves the list
  // too). A drawn zone with no figure keeps its row and shows the dash —
  // it is drawn outline-only, and the list says so with the dash.
  const entries = $derived.by(() =>
    zoneShapes.map((g) => ({
      key: g.key,
      label: g.label,
      text: presText(presAt(g.key)),
    })),
  );

  // The normalisation radius over the zones ON SCREEN — the analogue of the
  // heatmap's per-grid max (zoneramp.js).
  const drawnValues = $derived.by(() => {
    const out = [];
    for (const g of zoneShapes) {
      const v = valueAt(g.key);
      if (Number.isFinite(v)) out.push(v);
    }
    return out;
  });
  const scale = $derived(zoneScale(drawnValues, kind));
  // The drill affordance (HeatmapLayer's rule, minus its raster gate): a
  // generated read exists AND the drawn kind takes a bbox. Before Generate
  // there is nothing to drill, so the cursor stays the default arrow.
  const drillable = $derived(!!unit && heatRegionTakesBBox(kind));
  // The colorblind flag is read by draw(), so the draw effect repaints on a
  // toggle — the same coupling HeatmapLayer keeps.
  const cb = $derived(colorblindOn());

  // Adopt the settled pair (top): declared before the draw effect so one flush
  // sizes and paints consistently. Reads W/H — the live pack's dims — only
  // while the radar state is ready; a flight holds the last settled pair.
  $effect(() => {
    if (!radarReady) return;
    if (shownW !== W || shownH !== H) {
      shownW = W;
      shownH = H;
    }
  });

  // Device-pixel backing store: displayed CSS width × DPR, aspect-locked to
  // image space (the heatmap's sizing, unchanged) — off the FROZEN pair, so
  // the canvas attributes never move mid-flight either (they would clear the
  // bitmap without any ctx call).
  const bw = $derived(Math.max(1, Math.round(boxW * dpr)));
  const bh = $derived(Math.max(1, Math.round((bw * shownH) / shownW)));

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
  // list is every input draw() reads, directly or through drawZones (the
  // figure text reads unit/subject/format through presAt/presText); draw()
  // re-reads them live when it paints.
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
    void baseTf;
    void zoneShapes;
    void W;
    void H;
    void kind;
    void scale;
    void unit;
    void subject;
    void format;
    paint.mark();
  });
  // Unmount: drop the frame the last mark armed so a coalesced repaint never
  // paints a dead canvas. This effect reads nothing, so it runs once and its
  // cleanup is the teardown — the mark effect above must NOT cancel on re-run
  // (its cleanup would close the coalescing window on every change).
  $effect(() => () => paint.cancel());

  // --- Pan and zoom (lib/radarview.js) ---------------------------------------
  // The owner's ruling: pan = MIDDLE-button drag (it claims nothing else —
  // no read, no control, no floor select — so it coexists with every left
  // gesture the panels own), zoom = the scroll wheel, zoom-to-cursor. Both
  // are view-local working state in the registry (mapKey, above) and are
  // applied at draw time only.
  // The left press that may become a click: its client point, judged on release
  // (isBareClick — a drag is never a region).
  let clickAt = null;

  function onPointerDown(e) {
    if (e.button === 0) {
      clickAt = map && radarReady ? { x: e.clientX, y: e.clientY } : null;
      return;
    }
    if (e.button !== 1) return;
    // preventDefault stops the browser's autoscroll-on-middle-click
    // default (pointerdown is cancelable where the browser allows it).
    e.preventDefault();
    // While the current map's radar state is in flight the pixels on screen
    // are the LAST map's (or none at all): no drag through them (the same
    // radarReady gate the draw takes — the editor's input rule). The
    // preventDefault above still stands, so a mid-flight middle click never
    // starts the page's autoscroll either.
    if (!radarReady) return;
    panning = { x: e.clientX, y: e.clientY };
    if (typeof canvas?.setPointerCapture === 'function') {
      try {
        canvas.setPointerCapture(e.pointerId);
      } catch {
        /* not capturable — the drag still works over the canvas */
      }
    }
  }

  function onPointerMove(e) {
    if (!panning) return;
    // Client px → backing px (rect vs canvas size), the mapping every
    // client → px read on this canvas uses.
    const rect = canvas.getBoundingClientRect();
    if (!(rect.width > 0) || !(rect.height > 0)) return;
    const dx = ((e.clientX - panning.x) * canvas.width) / rect.width;
    const dy = ((e.clientY - panning.y) * canvas.height) / rect.height;
    // clampPan after panView (radarview.js): the drag stops at the
    // bound — the image can never be panned fully off-stage.
    pz = clampPan(panView(pz, dx, dy), canvas.width, canvas.height);
    panning = { x: e.clientX, y: e.clientY };
  }

  // The zone under a client point: the canvas px inverted through the draw's own
  // view (at() in drawZones: image * sx * k + tx), then the transform's toWorld.
  // Null when the point is off every zone.
  function zoneAtClient(clientX, clientY) {
    const c = canvas;
    if (!c || !baseTf || !zoneShapes.length) return null;
    const rect = c.getBoundingClientRect();
    if (!(rect.width > 0) || !(rect.height > 0)) return null;
    const v = pz;
    const bx = ((clientX - rect.left) * c.width) / rect.width;
    const by = ((clientY - rect.top) * c.height) / rect.height;
    const sx = bw / shownW;
    const sy = bh / shownH;
    const world = baseTf.toWorld((bx - v.tx) / (sx * v.z), (by - v.ty) / (sy * v.z));
    if (!world || !Number.isFinite(world.x) || !Number.isFinite(world.y)) return null;
    return zoneAt(zoneShapes, [world.x, world.y]);
  }

  function onPointerCancel() {
    clickAt = null;
    if (panning) onPointerUp({ pointerId: undefined, button: 1, clientX: 0, clientY: 0 });
  }

  function onPointerUp(e) {
    const press = clickAt;
    clickAt = null;
    if (press && e.button === 0 && isBareClick(press.x, press.y, e.clientX, e.clientY)) {
      const zone = zoneAtClient(e.clientX, e.clientY);
      if (zone) onRegion(zone, kind);
    }
    if (!panning) return;
    panning = null;
    try {
      canvas.releasePointerCapture?.(e.pointerId);
    } catch {
      /* never captured */
    }
  }

  // The wheel listener must be NON-PASSIVE to preventDefault, so it is
  // attached by hand with its cleanup (the replay's lib/replay/input.js
  // shape, the zone editor's too), not through a Svelte attribute. It keys
  // only on the canvas element: the handler reads pz live (an event
  // listener runs outside any reactive context), so a zoom never
  // re-attaches the listener. At a clamp the wheel falls through to the
  // page instead of being swallowed.
  $effect(() => {
    const c = canvas;
    if (!c) return;
    const onWheel = (e) => {
      // In flight the frame is not this map's (radarReady): swallow the
      // wheel — no zoom through pixels about to be replaced, and no
      // preventDefault-less fall-through that would scroll the pane while
      // the radar holds still.
      if (!radarReady) {
        e.preventDefault();
        return;
      }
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

  // Repaint when the pane becomes visible again: a hidden tab keeps its
  // pixels but comes back blank when it reopens, so the observer repaints on
  // the false → true transition (HeatmapLayer's fix, same reason). No
  // IntersectionObserver (jsdom, old WebKit) → no observer, no throw.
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

  function draw() {
    const c = canvas;
    if (!c) return;
    // Freeze: the current map's radar state is in flight. Return BEFORE
    // touching ctx — and before the width/height write below, which would
    // clear the backing store on its own. The first load has no frame to
    // lose and so paints nothing either: the reserved empty box (the wrap's
    // own stage background) stands until radarReady lets ONE paint through;
    // a map/set switch keeps the last coherent frame instead of flashing the
    // stage colour and the loading line (the zone set editor's gate,
    // 7b0d93e4).
    if (!radarReady) return;
    if (c.width !== bw || c.height !== bh) {
      c.width = bw;
      c.height = bh;
    }
    const ctx = c.getContext('2d');
    if (!ctx) return;
    // Pan/zoom (lib/radarview.js) applied AT DRAW TIME: the fit geometry
    // moves by (tx, ty) and scales by z inside the backing store — never
    // a CSS transform on the canvas (that would move getBoundingClientRect
    // and break the client → px mapping the wheel and pan handlers read).
    // The ctx transform stays identity, so chrome (the label fonts) keeps
    // its screen size by construction while world geometry follows the
    // view through the coordinate math itself.
    const v = pz;
    ctx.clearRect(0, 0, bw, bh);
    const set = tiles && isCurrentSet(tiles) ? tiles : null;
    if (set) {
      // The map picture from tiles, on the frozen image space (shownW x shownH).
      drawSurfaceTiles(ctx, set, tileParams(v, shownW, shownH));
    } else if (radar) {
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(radar, v.tx, v.ty, bw * v.z, bh * v.z);
    } else {
      // No radar art (a pack without an image, or none yet): the stage
      // colour alone — the zone outlines are the structure, so no second
      // coordinate grid is drawn here. Below fit (z < 1) it letterboxes
      // inside the unchanged backing store.
      ctx.fillStyle = '#0a0d12';
      ctx.fillRect(v.tx, v.ty, bw * v.z, bh * v.z);
    }
    drawZones(ctx, v);
    // A completed draw: the frame freeze now protects THIS frame, and the
    // loading line (packNote) may never be needed again for this instance.
    paintedOnce = true;
  }

  // Zones: each footprint through the LIVE floor's transform (the same
  // world→image mapping as the radar), FILLED at its figure's ramp colour
  // and outlined, then labelled — the name and, on a second line at the same
  // anchor, "<kind>: <figure>". A zone with no stored figure is outlined
  // only (fainter), and its label line reads the dash; a real 0 takes the
  // ramp's worst end instead (zoneramp.js).
  //
  // The label placement's pan cache (zonelabel.js placeZoneLabelsCached):
  // component state, never rendered — { sig, dpr, placed }, keyed by
  // everything but the translation and the zoom (see the call inside drawZones).
  const labelCache = { sig: null, dpr: 0, placed: [] };

  function drawZones(ctx, v) {
    if (!baseTf || !zoneShapes.length) return;
    // Image space off the FROZEN pair (the same values bw/bh were built
    // from): a draw is always internally consistent, even if it were to run
    // in the flush that adopts a new pair.
    const sx = bw / shownW;
    const sy = bh / shownH;
    // The view baked into the coordinate math (draw-time application):
    // every point lands where the radar image lands, so the outlines and
    // their labels follow pan and zoom with the art they sit on.
    const k = v.z;
    // The view baked into the coordinate math (draw-time application):
    // every point lands where the radar image lands, so the outlines and
    // their labels follow pan and zoom with the art they sit on. at0 is
    // the UNZOOMED, translation-ZERO form (the label placer's input, below
    // — its placements come back scaled by k and translated by (v.tx,
    // v.ty)); at is that plus the zoom and the translation, so the formula
    // exists exactly once.
    const at0 = (x, y) => {
      const p = baseTf.toImage(x, y);
      return [p.x * sx, p.y * sy];
    };
    const at = (x, y) => {
      const [px, py] = at0(x, y);
      return [px * k + v.tx, py * k + v.ty];
    };
    const kindNow = kind;
    const scaleNow = scale;
    const colorblind = cb;
    ctx.save();
    ctx.lineWidth = Math.max(1, dpr);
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
    };
    for (const g of zoneShapes) {
      if (!g.loops.length) continue;
      const fill = zoneFill(valueAt(g.key), kindNow, scaleNow, colorblind);
      paint(g.loops);
      if (fill) {
        ctx.fillStyle = fill;
        ctx.fill('evenodd');
      }
      // The outline carries the presence the fill does not: a figure (a 0
      // included) reads at full strength, an absent one only faintly.
      ctx.strokeStyle = fill ? 'rgba(240, 242, 246, 0.7)' : 'rgba(240, 242, 246, 0.35)';
      ctx.stroke();
    }
    // Names go on top of every fill. zonelabel.js places each one in pixel
    // space (its contract is ONE string per group, so the figure rides as a
    // second fillText at the same anchor rather than changing the placer).
    // Under the view the FONT stays at its screen size. The placement is
    // computed ONCE per zone set / transform / canvas size, in unzoomed
    // space (at0, the groups below), and its box centres are then scaled by
    // the zoom and translated by the pan — so a zoom step moves the labels
    // with the zones and never re-runs the grid search + measureText ladder.
    // The trade-off (owner decision): a zoomed zone gets no extra room for
    // its name; the placement is the unzoomed one, only moved.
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
      const g = zoneShapes[p.g];
      ctx.font = `${p.px}px "Noto Sans", sans-serif`;
      // The pair is centred on the placement anchor, so the extra line
      // overhangs evenly rather than pushing the name off its clear point.
      const gap = p.px * 0.6;
      ctx.fillText(g.label, p.x, p.y - gap);
      const figure = presText(presAt(g.key));
      if (figure) ctx.fillText(`${heatKindLabel(kindNow)}: ${figure}`, p.x, p.y + gap);
    }
    ctx.restore();
  }
</script>

<div class="zr" use:fitRadar style="--heat-aspect: {heatAspect}">
  <!-- The stylesheet's crosshair (canvas.heat-canvas) promises a click that
       yields a result. The zones radar has no bbox drag: a click on a zone
       hands the zone up (onRegion), so the crosshair shows only once a read
       is generated AND the kind takes a bbox (drillable). Before that the
       inline default cursor holds the rule, as HeatmapLayer does. -->
  <div
    class="heat-canvas-wrap zr-wrap {map ? '' : 'heat-radar-reserve'}"
    bind:clientWidth={boxW}
    aria-hidden={map ? undefined : 'true'}
  >
    <canvas
      bind:this={canvas}
      class="heat-canvas"
      width={bw}
      height={bh}
      style={drillable ? undefined : 'cursor: default'}
      aria-label={S.heatmaps.zoneRadarLabel}
      onpointerdown={onPointerDown}
      onpointermove={onPointerMove}
      onpointerup={onPointerUp}
      onpointercancel={onPointerCancel}
    ></canvas>
    {#if packNote}
      <!-- The one status line, INSIDE the wrap and out of flow: in flow it
           would grow the box's chrome, and the fitRadar cap would answer with
           a re-size of the very frame the line is about (the heatmap card's
           out-of-flow status-line rule). It overlays the reserved empty box or
           the frozen stage, and pointer-events keeps the wheel and pan
           gestures on the canvas underneath. -->
      <p class="muted zr-note" role="status">{packNote}</p>
    {/if}
  </div>
  <!-- The radar's text alternative: the zones the live floor draws, in
       draw order, with their figures — the data, not a second presentation
       of it (the owner's "draw a radar, not a table" leaves the canvas as
       the picture and this as what a screen reader reads). With no map
       picked there is no radar and nothing to describe, so the list is not
       rendered at all — the pre-map frame is a reservation, aria-hidden
       above. -->
  {#if map}
    <ul class="sr-only zr-list" aria-label={S.heatmaps.zoneListLabel}>
      {#each entries as e (e.key)}
        <li>
          <span class="zr-name">{e.label || DASH}</span><span class="zr-value">{e.text}</span>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  /* The status line overlays the wrap it explains and takes no flow height
     (the comment at its render site). The wrap is the positioning context
     (.heat-canvas-wrap, public/style-m3a.css). */
  .zr-note {
    position: absolute;
    inset: 0;
    margin: 0;
    padding: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    text-align: center;
    pointer-events: none;
  }
</style>
