<script>
  // The Zone sets view (power-user tab): a map's zone sets, the set's zones on the
  // radar, and the editor for a set. Extracted sets are edited in place (an override),
  // user sets are editable outright, and a plugin set is read-only. A zone's Bottom and Top are z values
  // (empty = no limit).
  import * as S from '../strings/index.js';
  import { fill } from '../strings/index.js';
  import HelpButton from '../components/HelpButton.svelte';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import Chip from '../components/Chip.svelte';
  import Popover from '../components/Popover.svelte';
  import LoadBox from '../components/LoadBox.svelte';
  import { createLoadState } from '../loadstate.svelte.js';
  import { fillHeight } from '../fillheight.js';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import { loadMapPack } from '../components/mapxform.js';
  import { inPoly, zonesInBand } from '../components/zonefootprint.js';
  import {
    loadMapNames,
    onLibraryChanged,
    onAssetsChanged,
    listZoneSets,
    getZoneSet,
    saveZoneSet,
    deleteZoneSet,
    copyZoneSet,
    setActiveZoneSet,
    clearActiveZoneSet,
    restoreZoneSet,
    onEvent,
    errText,
  } from '../services.js';
  import { fetchFloorPayload } from '../zonefloors.js';
  import {
    zRange,
    floorCandidates,
    floorLabels,
    seedFloor,
    validateRange,
    parseBound,
    FLOOR_SEARCH_RADIUS,
  } from '../zoneheights.js';
  import {
    hitVertex,
    addVertex,
    moveVertex,
    removeVertex,
    canClose,
    vertexMean,
    zoneProblem,
    nextZoneName,
    withLabel,
    filterZoneSets,
  } from '../zoneedit.js';
  import { whileCurrent } from '../current.js';
  import { seed, remember, mapKey } from '../viewstate.svelte.js';
  import { viewTf, zoomAt, panView, clampPan, resetView } from '../radarview.js';
  import { rafCoalesce } from '../rafcoalesce.js';
  import { onTilesChanged, isCurrentSet } from '../components/radartiles.js';
  import { loadSurfaceTiles, drawSurfaceTiles, tileSection } from '../components/radarsurface.js';
  import { expandable } from '../expandable.svelte.js';
  import { nextCopyName } from '../copyname.js';
  import { untrack } from 'svelte';

  // The zone set editor, hosted as the Zones sub-tab of the Analysis
  // primitives container (views/AnalysisPrimitives.svelte). `embedded`
  // drops this view's OWN header — the container's header is the one h1 —
  // and is false for a standalone mount (the zone-sets driver mounts the
  // file directly).
  let { openDocs = () => {}, query = {}, embedded = false } = $props();

  // The editor card's expand toggle (the same big-screen toggle the builders and the
  // console give their editor card).
  const editorPanel = expandable();

  // --- Map and set list ---------------------------------------------------------
  // The maps with ready matches (the Maps list). A map with only extracted zones has no match yet,
  // so the New picker also takes the maps the sets name (mapOptions).
  let maps = $state([]);
  let mapsLoaded = $state(false);
  // Bumped when the library or the CS2 data changes: the set list re-reads with the maps. The list
  // reads zone sets, not matches, so a first extraction shows its sets without any ready match.
  let libraryTick = $state(0);
  let mapsGen = 0;
  // The map a new set is made for; the open set's map is the map shown.
  let mapPick = $state(untrack(() => query.map || ''));
  let map = $derived(loaded ? loaded.map : mapPick);
  // The list spans every map: every set, filtered by the Map and Origin boxes (nothing excluded by default).
  let origins = $state({ extracted: true, user: true, plugin: true });
  let hiddenMaps = $state([]);
  let listQuery = $state('');
  let sets = $state([]);
  let setsLoading = $state(false);
  // The list's read state (LoadBox skeleton and busy hold), as the builders keep theirs.
  const load = createLoadState();
  let listReady = $state(false);
  // The sets the maps use (in use) come from the server on each row (`active`).
  let activeIds = $derived(new Set(sets.filter((s) => s.active).map((s) => s.id)));
  let filterOpen = $state(false);
  let filterAnchor = $state(null);
  let filterTrigger = $state(null);
  const iconHolder = liveIconManifest();
  const iconManifest = $derived(iconHolder.value);
  let setMapNames = $derived([...new Set(sets.map((s) => s.map))].sort());
  let mapOptions = $derived([...new Set([...maps, ...sets.map((s) => s.map)])].sort());
  let shownSets = $derived(filterZoneSets(sets, { origins, hiddenMaps, query: listQuery }));
  let listError = $state('');
  let actionError = $state('');
  let notice = $state('');

  // The open set: the server copy (`loaded`; id 0 is a new set not yet saved), the editable copy
  // (`name`, `zones`).
  let loaded = $state(null);
  let name = $state('');
  let zones = $state([]);
  let selected = $state(-1);
  let savedKey = $state('');
  let saving = $state(false);
  // An announced zone-set change asks the next list read to re-open the open set — the
  // owner's ruling, "Re-open when there are no unsaved edits" (syncOpenSet below, wired in
  // the subscription). Every announcement sets it: WHETHER the pane re-opens is decided by
  // the content comparison in syncOpenSet, never by attributing the event to a writer —
  // a consume-once flag around this pane's own writes consumed the wrong event whenever an
  // external write announced while one was in flight, or when two of this pane's writes
  // raced it, and under- or over-invalidated the pane either way.
  let reopenAfterList = false;

  let confirm;

  // Sets are edited in place: a user set is editable outright, an extracted set saves an override
  // (its name is the map's and stays), and a plugin set is read-only. A new set is a user
  // set with no id yet.
  // The map (the owner's rule: "only an unsaved zone set should be allowed to switch maps;
  // once it's saved, it's that map forever"): only a NEW set takes a map, so a saved set
  // keeps its map even after every zone of it is deleted — deleting zones does not re-open
  // the picker (delete the set and make a new one instead). A new set still carries the two
  // locks that guard the drawn GEOMETRY rather than immutability: it locks once it holds a
  // committed zone (its polygons are world coordinates of the map they were drawn on, and
  // the store's INSERT path checks no geometry — ValidateZoneSet only requires a defuse map
  // name and a finite, area'd polygon), and authoring locks it from Add zone rather than
  // from the committed zone, because the draft's vertices are already world coordinates of
  // the map on screen. A non-empty draft always implies addMode (onCanvasClick is the only
  // place a vertex is added, and it returns unless addMode), so `!addMode` alone covers the
  // draft window — including the moment before the first vertex, where a draft-length test
  // would still read 0. `isNew` already implies a loaded, non-read-only user set (startNew
  // is the only id-0 assignment), so no origin clause is needed here.
  let readOnly = $derived(!loaded || loaded.origin === 'plugin');
  let isNew = $derived(!!loaded && loaded.id === 0);
  let isUser = $derived(!!loaded && loaded.origin === 'user');
  let isExtracted = $derived(!!loaded && loaded.origin === 'extracted');
  let nameLocked = $derived(readOnly || isExtracted);
  let mapEditable = $derived(isNew && zones.length === 0 && !addMode);
  let inUse = $derived(!!loaded && !isNew && activeIds.has(loaded.id));
  let docDirty = $derived(!!loaded && snapshot() !== savedKey);
  // Unsaved work: the document moved from what the server holds, OR a draft
  // outline holds corners the server has never seen (they exist only in this
  // pane). Two fixes over the old single flag, both owner-ruled (2026-12-11):
  // startNew records the empty set it opens, so a brand-new set with nothing
  // typed and nothing drawn reads CLEAN (the old `savedKey = ''` read dirty
  // against its non-empty map); and the in-progress drawing counts, so a
  // half-drawn outline is not dropped by a switch or an external re-open while
  // it reads clean. A draft counts from its FIRST vertex — a bare Add-zone
  // click has thrown nothing away yet, so it switches without asking.
  let dirty = $derived(docDirty || draft.length > 0);
  // Restore default is offered for every loaded set and acts only when it can: an edited
  // extracted set with no unsaved changes to lose, or your own set with unsaved changes to
  // drop. A new set, a clean user set and a read-only set have nothing to restore.
  let restoreEnabled = $derived(
    !!loaded && !readOnly && ((isExtracted && loaded.edited && !dirty) || (isUser && !isNew && dirty)),
  );
  const BOUND_ROWS = [
    ['zMin', S.zoneEditor.bottomLabel],
    ['zMax', S.zoneEditor.topLabel],
  ];

  function snapshot() {
    return JSON.stringify({ name, map: loaded ? loaded.map : '', zones });
  }

  // The document as the server stores it: the set's name and map, and each zone through the
  // seven fields models.Zone carries, in struct order, with an absent value omitted on both
  // sides — so a fresh copy from getZoneSet stringifies exactly like this pane's own content
  // when nothing moved, and differently the moment an external write changed it. Extras a
  // drawn zone carries locally are not stored, so they are not content.
  function zoneKey(z) {
    const out = { name: z.name || '', label: z.label || '', polygon: z.polygon || [] };
    if (z.zMin != null) out.zMin = z.zMin;
    if (z.zMax != null) out.zMax = z.zMax;
    if (z.planes != null) out.planes = z.planes;
    if (z.centroid != null) out.centroid = z.centroid;
    return out;
  }
  function contentKey(doc) {
    return JSON.stringify({ name: doc.name, map: doc.map, zones: (doc.zones || []).map(zoneKey) });
  }

  // --- Radar --------------------------------------------------------------------
  let pack = $state(null);
  // The pack load attempt finished (ok or failed) — the packTried pattern
  // HeatmapCard and ZonesRadar already carry: the "No radar for this map."
  // note below renders only when a read has SETTLED and found nothing, so a
  // set click that changes the map never flashes the note while the new
  // map's meta.json is still in flight (it used to: the effect below nulls
  // pack synchronously on the map change, the note keys only on !pack, and
  // the fetch lands a beat later). Deliberately NOT stale-while-revalidate:
  // keeping the old pack would leave view.toWorld on the old map's
  // transform while loaded.map is the new one, and a click mid-flight would
  // write vertices in the wrong coordinates.
  let packTried = $state(false);
  // Bumped ONLY by the assets (extraction) listener (refreshAssets, below): the pack
  // files (meta.json, the radar image, the transform) are written by the in-app CS2
  // extractor and announced through onAssetsChanged, so that is the one event that can
  // create or move the pack — a zone-set write and a library change (imports, reprocess,
  // rules recompute) cannot. The pack effect below reads it, so an extraction reloads the
  // pack: one that did not exist yet (both meta.json sources 404, the state of every map
  // outside the bundled ones until extraction) or one whose transform moved (a game
  // update between extractions) is not left alone. Clearing pack here alone would strand
  // the radar: the effect reads `map`, so it would never re-run.
  let packTick = $state(0);
  // The layer (floor) on screen: view-local, non-navigation state in the registry
  // (AGENTS State-placement), so it survives navigation for the process's life.
  let layerIdx = $state(seed('zone-set-editor', { layer: 0 }).layer);
  $effect(() => remember('zone-set-editor', { layer: layerIdx }));
  // Pan/zoom (lib/radarview.js): view-local working state in the registry
  // (AGENTS State placement), per MAP — the view maps one map's world onto
  // its own radar, so the record rides mapKey: a map change seeds the
  // incoming map's OWN entry (first visit: the fit reset resetView()
  // returns), never the outgoing map's zoom, and returning to a map
  // restores that map's view. One combined effect re-seeds whenever the
  // key changes and writes through otherwise (the viewstate match-record
  // shape): a write only happens when the key did NOT change, so the
  // outgoing map's pan can never poison the incoming key.
  let pz = $state(resetView());
  let pzKey = $derived(mapKey('zone-set-editor', map));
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
  let radarImg = $state.raw(null);
  // The map's radar tile set for the layer on screen (radartiles.js): undefined while
  // it loads, null when the map has no tiles (the image path then applies), else the set.
  let tiles = $state.raw(undefined);
  let tileTick = $state(0); // counts tile arrivals: each one repaints
  const tileHolder = {}; // this pane's own pins (radartiles.js view.holder)
  // The screen's pixel ratio: the canvas backing store is CSS size x dpr, in both the
  // collapsed and the expanded card, so the map is drawn sharp on a hi-DPI screen.
  let dpr = $state(1);
  $effect(() => {
    const update = () => (dpr = Math.max(1, window.devicePixelRatio || 1));
    update();
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  });
  // The current layer's radar image failed to decode: the pack read settled but
  // its image did not, so the grid IS this map's frame (radarReady below must
  // not wait for an image that will never land).
  let imgFailed = $state(false);
  let canvas = $state();
  let stage = $state();
  let stageSize = $state({ w: 0, h: 0 });
  let addMode = $state(false);
  let draft = $state([]);
  let vIndex = $state(-1);
  let dragging = $state(null); // { zone, vertex }
  // Middle-button pan in flight: the last pointer position (client px), or
  // null. A middle-drag claims nothing else — no vertex, no pick, no draft —
  // so it coexists with every left-button state, drawing included.
  let panning = $state(null); // { x, y }

  // The active view: the pack's layer (or the shared transform) with its radar size, or a plain
  // world grid when the map has no pack (scale 4 units per pixel, origin at (-2048, 2048)).
  let view = $derived.by(() => {
    if (!pack || !pack.transform) {
      return { toImage: (x, y) => ({ x: (x + 2048) / 4, y: (2048 - y) / 4 }), toWorld: (px, py) => ({ x: px * 4 - 2048, y: 2048 - py * 4 }), scale: 4, width: 1024, height: 1024, file: null };
    }
    const layers = pack.transform.layers;
    const layer = layers && layers.length ? layers[Math.min(layerIdx, layers.length - 1)] : null;
    if (layer) return { toImage: layer.tf.toImage, toWorld: layer.tf.toWorld, scale: layer.tf.scale, width: layer.width, height: layer.height, file: layer.file };
    return { toImage: pack.transform.toImage, toWorld: pack.transform.toWorld, scale: pack.transform.scale, width: pack.transform.width, height: pack.transform.height, file: pack.meta.radar ? pack.meta.radar.file : null };
  });
  // --- The fit on screen --------------------------------------------------------
  // CONTAIN while the card is collapsed — the radar's own aspect, the largest
  // size that fits the stage's box, centred (align-items: center on .zs-stage:
  // a square source in a wide box leaves side bands) — exactly the pre-cover
  // behaviour — and COVER while the card is expanded (the owner's ruling,
  // 2026-12-12): the canvas takes the stage's full box and the map is drawn at
  // s = max(stage / image), centred, so BOTH stage axes are used and the
  // overflow is CROPPED instead of banded. Never a non-uniform scale: under
  // cover the canvas BACKING STORE becomes the stage box, so the CSS box and
  // the backing store stay 1:1 and toWorldPoint's client → px mapping holds.
  // The crop stays reachable by the existing pan/zoom — clampPan's fit rect
  // (radarview.js) carries the cover rect; the collapsed state passes none and
  // the classic contain bound runs unchanged.
  let coverBox = $derived.by(() => {
    // Collapsed: no cover terms — the backing store stays the image and only
    // the CSS box re-fits on a stage resize (no redraw).
    if (!editorPanel.on) return null;
    const { w, h } = stageSize;
    if (!w || !h) return null; // not measured yet: contain until the observer lands
    const bw = Math.floor(w);
    const bh = Math.floor(h);
    const s = Math.max(bw / view.width, bh / view.height);
    return { bw, bh, s, ox: (bw - view.width * s) / 2, oy: (bh - view.height * s) / 2 };
  });
  // clampPan's fit argument: the drawn image rect at z 1 in backing px — null
  // collapsed (the fit image IS the backing store), the cover rect expanded.
  // The bound's derivation (why every cropped edge stays reachable) lives with
  // clampPan in radarview.js.
  // The BACKING store (device px of the canvas): the CSS box times dpr, and the map is
  // drawn into it at fit scale s with offset (ox, oy). Collapsed: the contain fit (the
  // map's CSS box, centred by the stage). Expanded: the cover fit. The overlays map
  // through the same fit (toPx in drawFrame), so they stay on the map at every ratio.
  let backing = $derived.by(() => {
    if (coverBox) {
      return {
        bw: Math.round(coverBox.bw * dpr),
        bh: Math.round(coverBox.bh * dpr),
        s: coverBox.s * dpr,
        ox: coverBox.ox * dpr,
        oy: coverBox.oy * dpr,
      };
    }
    const { w, h } = stageSize;
    if (!w || !h) return { bw: view.width, bh: view.height, s: 1, ox: 0, oy: 0 };
    const cssW = Math.floor(view.width * Math.min(w / view.width, h / view.height));
    const bw = Math.max(1, Math.round(cssW * dpr));
    const s = bw / view.width;
    return { bw, bh: Math.max(1, Math.round(view.height * s)), s, ox: 0, oy: 0 };
  });
  // clampPan's fit argument: the drawn image rect at z 1 in backing px — null collapsed
  // (the image fills the backing store), the cover rect expanded.
  const fitRect = () => (coverBox ? { w: backing.s * view.width, h: backing.s * view.height, ox: backing.ox, oy: backing.oy } : null);
  // The radar fills its stage box: cover (full box) expanded, the contain fit
  // (largest aspect-preserving size) collapsed.
  let canvasStyle = $derived.by(() => {
    const { w, h } = stageSize;
    if (!w || !h) return '';
    if (coverBox) return `width:${coverBox.bw}px;height:${coverBox.bh}px`;
    const s = Math.min(w / view.width, h / view.height);
    return `width:${Math.floor(view.width * s)}px;height:${Math.floor(view.height * s)}px`;
  });
  // The composed transform: the pack's (world truth — makeTransform is never
  // re-derived) with this pane's pan/zoom on top. Every pointer → world read
  // goes through it (toWorldPoint below), so hit tests, vertex placement and
  // the polygon math all see one consistent view. The DRAW applies the same
  // view at draw time through ctx.setTransform instead (see the draw effect),
  // because a CSS transform on the canvas would move getBoundingClientRect
  // and break the client → px mapping those reads depend on.
  let tf = $derived.by(() => {
    // The fit mapping (scale + centring offsets, in backing px) folds in FRONT of the
    // pack transform, so this composed affine is exactly the one the draw applies
    // (setTransform over the image units): a pick lands on what is drawn at any zoom.
    const c = backing;
    const base = {
      toImage: (x, y) => {
        const p = view.toImage(x, y);
        return { x: p.x * c.s + c.ox, y: p.y * c.s + c.oy };
      },
      toWorld: (px, py) => view.toWorld((px - c.ox) / c.s, (py - c.oy) / c.s),
    };
    return viewTf(base, pz);
  });
  let layerList = $derived(pack && pack.transform && pack.transform.layers ? pack.transform.layers : []);
  // The Z band of the layer on screen — the SAME clamped index `view` uses above, so
  // the radar image and the zone band always follow one layer. Null without a layer
  // selector (a single-layer pack renders none): then nothing is filtered.
  let band = $derived(layerList.length > 1 ? layerList[Math.min(layerIdx, layerList.length - 1)] : null);
  // The zones shown, filtered by the layer band — THE one derivation behind BOTH the
  // drawn radar (the canvas effect below) and the list rows, so the two can never
  // disagree. The filter is zonesInBand (components/zonefootprint.js), the same
  // predicate the heatmap overlay draws with; each entry keeps the zone's own index
  // into `zones`, which selection and hit-testing are keyed by.
  let shownZones = $derived.by(() => {
    const all = zones.map((zone, i) => ({ zone, i, ...bandShape(zone) }));
    if (!band) return all;
    return zonesInBand(all, band.zMin, band.zMax);
  });
  // One zone as the outline shape zonesInBand reads ({ cz, zMin, zMax, volume }) —
  // equivalent to converting the zone with placesOfZoneSet (components/zoneset.js)
  // and reading it with zoneOutlines (components/zonefootprint.js): cz is the
  // centroid's z (null when it has none — a drawn zone has none), volume marks a
  // game-hull zone, and an unset bound is null.
  function bandShape(z) {
    const c = Array.isArray(z.centroid) ? z.centroid : null;
    return {
      cz: c && Number.isFinite(c[2]) ? c[2] : null,
      zMin: Number.isFinite(z.zMin) ? z.zMin : null,
      zMax: Number.isFinite(z.zMax) ? z.zMax : null,
      volume: Array.isArray(z.planes) && z.planes.length > 0,
    };
  }
  // A zone outside the layer band is not the active edit target: the selection
  // clears (its data is untouched — switch back to that layer to keep editing it).
  // It reads the same shownZones the radar and the list draw, so all three agree.
  $effect(() => {
    if (selected >= 0 && !shownZones.some((s) => s.i === selected)) {
      selected = -1;
      vIndex = -1;
    }
  });
  // The CURRENT map's radar state has settled: the pack read finished (packTried) and the
  // layer's image either decoded (radarImg) or will never exist for this view (!view.file —
  // no pack, no image file: the grid is its own frame) or failed (imgFailed). Until it is
  // ready the draw effect keeps the LAST COHERENT FRAME on the canvas — a map-changing
  // openSet nulls pack synchronously, and repainting the dark fallback grid for the
  // pack/image load is the flash seen when switching between sets of different maps. The
  // pointer handlers take the same gate: a click mid-flight would map through a view whose
  // pixels are not on screen yet. Deliberately NOT stale-while-revalidate of the pack —
  // the old pack's toWorld would write vertices in the wrong coordinates (in-code note
  // above, packTried).
  // With tiles the state settles when the set has answered and the view's tiles are
  // ready (or failed). Without tiles (null, or no pack) the image rule applies.
  let tileState = $derived(pack ? tiles : null);
  let radarReady = $derived(
    packTried &&
      (tileState === undefined
        ? false
        : tileState
          ? true
          : radarImg !== null || !view.file || imgFailed),
  );

  // The tile set of the layer on screen, per map, layer and pack: a new map or layer
  // drops the old answer at once, and a late answer for a map that is no longer live
  // is dropped.
  let tileSectionName = $derived(
    tileSection(
      pack && pack.transform && pack.transform.layers && pack.transform.layers.length
        ? pack.transform.layers[Math.min(layerIdx, pack.transform.layers.length - 1)]
        : null,
    ),
  );
  $effect(() => {
    const m = map;
    const p = pack;
    const section = tileSectionName;
    tiles = undefined;
    if (!m || !p) return;
    let live = true;
    loadSurfaceTiles(p.base || '/maps/' + encodeURIComponent(m), section, () => tileParamsFor(pz)).then(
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
  // A tile that arrives repaints the pane (the paint effect reads tileTick).
  $effect(() => onTilesChanged(() => (tileTick += 1)));
  // The tile geometry for a zoom and pan (radarsurface.js): the backing store, the fit
  // (backing px per image px, its offset) and the zoom and pan, which are in backing px.
  function tileParamsFor(zoom) {
    const c = backing;
    return {
      kx: c.s * zoom.z,
      ky: c.s * zoom.z,
      dx: c.ox * zoom.z + zoom.tx,
      dy: c.oy * zoom.z + zoom.ty,
      bw: c.bw,
      bh: c.bh,
      W: view.width,
      H: view.height,
      scale: view.scale,
      holder: tileHolder,
    };
  }

  // Floors: the map's learned floor document, read FRESH for every drawn zone —
  // deliberately NOT cached across draws (the zones audit's floor-document finding,
  // 2026-12-11). The document
  // is rebuilt from TWO sources: the <map>.floors file AND the floor_spots rows the
  // background floor scan keeps writing. Only the file's writer announces: extraction
  // fires onAssetsChanged. The scan's writes are announced by NOTHING — the import kicks
  // the scan and emits spectra:library-changed BEFORE it (for a multi-match import the
  // scan waits until imports are idle, so its writes land strictly after the final
  // library event), the boot pass fires no event at all, and the post-extraction kick
  // fires none either. A cache dropped on an event therefore still served a MID-SCAN
  // document — for the rest of the visit, until some unrelated event happened to drop it
  // — and a zone drawn in that window STORED the wrong default heights (they persist
  // until edited). One cheap local GET per drawn zone (floorsFor's only caller is
  // seedHeights) reads the post-change document by construction, so the whole class —
  // unannounced writers, invalidate-before-write ordering — disappears instead of being
  // chased writer by writer.
  //
  // floorGen stays, but ONLY as the in-flight supersession guard seedHeights re-checks
  // after its read (see below): a change landing inside a GET still retires the document
  // that GET was served, and heights seeded from it would be stored by the next save.
  let floorGen = 0;
  // One read, never stored. A null payload is a FAILED read (fetchFloorPayload is
  // fail-soft): seedHeights computes floorCandidates(null) → no bounds, so the zone
  // stays unseeded and the next draw simply reads again — a failure is never remembered
  // as a document, which is exactly what a cache would have had to be taught not to do.
  function floorsFor(m) {
    return fetchFloorPayload(m);
  }

  // The selected zone (null when none), and the span of its game hull (null for a drawn outline).
  let cur = $derived(selected >= 0 && zones[selected] ? zones[selected] : null);
  // A hull zone's span is stored on the zone (hullZMin/hullZMax, the zone read's models.HullZRange).
  let hullRange = $derived(cur && cur.planes && cur.planes.length && cur.hullZMin != null ? { zMin: cur.hullZMin, zMax: cur.hullZMax } : null);
  // The bounds shown: a game-hull zone shows its hull's span (prefilled); any other zone its zMin and zMax.
  let bounds = $derived.by(() => {
    if (!cur) return { lo: null, hi: null };
    if (cur.planes && cur.planes.length && hullRange) return { lo: Math.round(hullRange.zMin), hi: Math.round(hullRange.zMax) };
    return { lo: cur.zMin ?? null, hi: cur.zMax ?? null };
  });

  // --- Loading ------------------------------------------------------------------
  async function loadMaps() {
    const my = ++mapsGen;
    try {
      const rows = await loadMapNames();
      if (my !== mapsGen) return;
      const next = rows.map((r) => r.map);
      // Assign only when the list genuinely differs: the set list below re-reads when `maps`
      // changes, and a fresh array carrying the same maps would run that refresh a second time
      // for nothing — the maps did not change, and every write announces its own change.
      if (next.length !== maps.length || next.some((m, i) => m !== maps[i])) maps = next;
    } catch (e) {
      if (my !== mapsGen) return;
      listError = S.zoneEditor.loadError.replace('{err}', errText(e));
    } finally {
      if (my === mapsGen) mapsLoaded = true;
    }
  }

  // Every official map's sets (the list spans all maps). Each row says whether it is in use.
  async function refreshSets() {
    // An announced change to the open set re-opens it once this read lands (syncOpenSet).
    // The ask is taken here, so a read that never lands puts it back for the next one.
    const reopen = reopenAfterList;
    reopenAfterList = false;
    setsLoading = true;
    let landed = false;
    try {
      await load.track(listZoneSets('', ''), 'sets', (list) => {
        sets = list || [];
        listError = '';
        landed = true;
      });
    } catch (e) {
      sets = [];
      listError = S.zoneEditor.loadError.replace('{err}', errText(e));
    } finally {
      setsLoading = false;
      listReady = true;
    }
    if (reopen) {
      if (landed) syncOpenSet();
      else reopenAfterList = true;
    }
  }

  // Load the radar for the map — and again on every finished CS2 extraction (the assets
  // listener bumps packTick: the pack may not have existed yet, or its transform moved).
  $effect(() => {
    const m = map;
    void packTick;
    return whileCurrent((isCurrent) => {
      pack = null;
      packTried = false;
      radarImg = null;
      if (!m) return;
      loadMapPack(m).then((p) => {
        if (!isCurrent()) return;
        pack = p;
        packTried = true;
      });
    });
  });

  // The radar image of the current layer (only for a map without radar tiles).
  $effect(() => {
    const file = view.file;
    const base = pack ? pack.base : '';
    if (tiles !== null || !pack || !file) {
      radarImg = null;
      imgFailed = false;
      return;
    }
    const img = new Image();
    let live = true;
    imgFailed = false; // a new attempt: the previous failure does not vouch for this one
    img.src = `${base}/${file}`;
    img
      .decode()
      .then(() => {
        if (live) radarImg = img;
      })
      .catch(() => {
        // A failed decode un-gates the draw (radarReady): the grid is this map's
        // frame, and freezing on the previous map's pixels would be the worse bug.
        if (live) {
          radarImg = null;
          imgFailed = true;
        }
      });
    return () => {
      live = false;
    };
  });

  // The stage's box: the radar is sized to fit it (ResizeObserver, so the radar fills the panel).
  $effect(() => {
    const el = stage;
    if (!el) return;
    const measure = () => {
      const r = el.getBoundingClientRect();
      stageSize = { w: r.width, h: r.height };
    };
    measure();
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    return () => ro?.disconnect();
  });

  // Every set, re-read when the maps load or the library or the CS2 data changes.
  $effect(() => {
    void maps;
    void libraryTick;
    return whileCurrent(() => {
      refreshSets();
    });
  });

  // An announced change re-opens the open set — the owner's ruling: "Re-open when there are
  // no unsaved edits". Called after the refreshed list has landed, so an external DELETION
  // is read off the list itself (the pane returns to its pick prompt, no phantom document).
  // A set still in the list is re-opened only when its CONTENT differs from what this pane
  // holds: an external rewrite (a re-extraction's rewritten zones, a plugin op's edit) then
  // shows on the right instead of retired zones a Save would write back over it, while this
  // pane's own just-committed write compares equal and costs nothing — the Saved notice and
  // the selection stay. Deciding by content rather than by attributing the event to a writer
  // makes the timing and the success of any write irrelevant: an external change is never
  // missed, and own content is never re-adopted. With unsaved edits the pane is left alone —
  // the user's work wins over any external change (the absolute rule, section T).
  async function syncOpenSet() {
    if (!loaded || loaded.id === 0 || dirty) return;
    const id = loaded.id;
    if (!sets.some((s) => s.id === id)) {
      clearEditing();
      // An external deletion clears the pane: with rows left, re-select the
      // first VISIBLE one (the same default the entry ruling gives the list,
      // 2026-12-11) rather than falling back to the pick prompt; with the
      // list empty the prompt is all there is.
      if (shownSets.length) openSet(shownSets[0].id);
      return;
    }
    const before = contentKey({ name, map: loaded.map, zones });
    let fresh;
    try {
      fresh = await getZoneSet(id);
    } catch {
      return; // a read that fails leaves the pane as it is; the refreshed list still shows the row
    }
    // Never clobber an edit (or a pane that moved on to another set) that landed while the
    // read was in flight: re-check the pane, not just the list.
    if (!loaded || loaded.id !== id || dirty) return;
    if (contentKey({ name, map: loaded.map, zones }) !== before) return;
    if (contentKey(fresh) === before) return; // this pane's own write: nothing new on screen
    adopt(fresh);
    notice = '';
    if (zones.length) selectZone(0);
  }

  // Open the initial set from ?set= once the list is in — and with no
  // resolving ?set=, the first VISIBLE row (the owner's ruling, 2026-12-11:
  // the editor selects the first element of the zone-set list by default,
  // filters respected). One-shot: the flag arms on the first list load that
  // has a row to pick (an explicit-but-missing ?set= consumes it too, with
  // no fallback to row one), and later filter changes never re-select. The
  // URL is never written (this view has no nav in its props). openSet's
  // dirty-confirm is a no-op here: nothing is loaded yet, so dirty is false.
  let initialSetDone = false;
  $effect(() => {
    if (initialSetDone || setsLoading) return;
    const want = Number(query.set || 0);
    if (want) {
      initialSetDone = true;
      if (sets.some((s) => s.id === want)) openSet(want);
      return;
    }
    if (!shownSets.length) return; // no row yet: the one-shot stays armed
    initialSetDone = true;
    openSet(shownSets[0].id);
  });

  // --- Opening and switching ----------------------------------------------------
  // Replacing the open document with ANOTHER STORED set asks first when it holds
  // unsaved work (the owner's ruling, 2026-12-11 — the same treatment the
  // builders get; New is exempt, see startNew): the guard sits at the one entry
  // point below, openSet (a list row), NOT in clearEditing — clearEditing also
  // runs behind actions that already asked (delete, restore), behind New (which
  // never asks), or explicitly discard (Restore default on your own set), and an
  // external deletion re-opening the pane only ever happens from a clean one
  // (syncOpenSet's own dirty check).
  // A vertex drag in flight belongs to the document it started on: without this the stale
  // {zone, vertex} would outlive the switch and the next pointermove would move a corner
  // of whatever zone sits at that index in the NEW document (or throw, if there is none).
  function clearEditing() {
    loaded = null;
    name = '';
    zones = [];
    selected = -1;
    vIndex = -1;
    dragging = null;
    panning = null; // a middle-pan in flight belongs to the view of the map it started on
    savedKey = '';
    addMode = false;
    draft = [];
    actionError = '';
    notice = '';
  }

  function toggleMap(m) {
    hiddenMaps = hiddenMaps.includes(m) ? hiddenMaps.filter((x) => x !== m) : [...hiddenMaps, m];
  }

  function closeFilters() {
    filterOpen = false;
    filterTrigger?.focus();
  }
  function closeFiltersOutside() {
    filterOpen = false;
  }

  // Take a server copy of a set as the open one (its zones are the editable copy).
  function adopt(got) {
    loaded = got;
    name = got.name;
    zones = (got.zones || []).map((z) => ({ ...z, polygon: z.polygon.map((p) => [p[0], p[1]]) }));
    selected = -1;
    vIndex = -1;
    dragging = null; // as clearEditing: a drag started on the document this one replaces
    panning = null;
    addMode = false;
    draft = [];
    savedKey = snapshot();
  }

  // The one switch guard: replacing the open document while it holds unsaved
  // work asks first (owner ruling, 2026-12-11). Two ways out — the confirm
  // drops the work and the caller proceeds; Cancel, Escape or a backdrop click
  // resolves false and the caller leaves the pane exactly as it is.
  async function confirmLeave() {
    return !!(await confirm?.ask({
      title: S.zoneEditor.switchConfirmTitle,
      message: S.zoneEditor.switchConfirmMessage,
      confirmLabel: S.zoneEditor.switchConfirmLabel,
    }));
  }

  async function openSet(id) {
    if (!id) return;
    // The open set's own row is a no-op: re-adopting here would silently drop
    // this pane's edits (it replaced them with the server copy before the
    // ruling), and a click that asks for nothing must change nothing.
    if (loaded && loaded.id === id) return;
    if (dirty && !(await confirmLeave())) return;
    actionError = '';
    try {
      adopt(await getZoneSet(id));
      notice = '';
      if (zones.length) selectZone(0);
    } catch (e) {
      actionError = S.zoneEditor.actionError.replace('{err}', errText(e));
    }
  }

  function pickOrigin(key) {
    origins = { ...origins, [key]: !origins[key] };
  }

  // --- Actions ------------------------------------------------------------------
  async function runAction(fn) {
    actionError = '';
    notice = '';
    try {
      // No notify here: every action this wraps writes through a ZoneService method that
      // announces spectra:zone-sets-changed itself once its transaction commits
      // (zoneservice.go), and a second announcement of the same write would make every
      // subscriber re-read it twice. The announcement of this pane's own write reaches
      // syncOpenSet like any other: its content compares equal, so nothing re-opens.
      const v = await fn();
      return v === undefined ? true : v;
    } catch (e) {
      actionError = S.zoneEditor.actionError.replace('{err}', errText(e));
      return undefined;
    }
  }

  // New opens an unsaved user set in the panel; its map is picked in the header.
  // New NEVER asks (the owner's "exempt New" ruling, 2026-12-11 — the same rule
  // the builders carry): its label already means "throw this away and start
  // over", so it switches immediately, unsaved edits or not. The confirm stays
  // on openSet, where a DIFFERENT stored set replaces the document.
  function startNew() {
    const m = mapOptions.includes(mapPick) ? mapPick : mapOptions[0] || '';
    if (!m) return;
    clearEditing();
    mapPick = m;
    loaded = { id: 0, name: '', map: m, origin: 'user', edited: false, active: false };
    name = '';
    // The empty set New just opened IS what the server would get: record it as
    // the saved key, so a brand-new set with nothing typed and nothing drawn
    // reads clean (Save stays dimmed behind its empty name, and switching away
    // from it to another set does not ask). The first edit — a name, a zone, a
    // map change — moves the snapshot and arms both again.
    savedKey = snapshot();
  }

  // The map picker: only an UNSAVED set takes another map (the owner's rule — a saved set
  // stays on its map, even with every zone of it deleted), and even a new set locks while
  // it holds a zone or an open draft: those polygons are world coordinates of the map they
  // were drawn on (the store's INSERT path checks no geometry). The guard is mapEditable
  // itself, the same derivation the disabled attribute and the option list use, so a draft
  // in progress blocks a programmatic change event here too. The value is always one of
  // the option list's maps — there is no empty option, and startNew refuses to open a set
  // without one — so a stored payload can never carry a map-less new set.
  function changeMap(m) {
    if (!mapEditable || !loaded || m === loaded.map) return;
    mapPick = m;
    loaded = { ...loaded, map: m };
  }

  // Use: the map uses this set. An extracted set's use drops the map's own choice (the map falls back
  // to its extracted set); any other set is chosen for the map.
  async function useSet() {
    if (!loaded || isNew || inUse) return;
    const id = loaded.id;
    const before = contentKey({ name, map: loaded.map, zones });
    const ok = isExtracted ? await runAction(() => clearActiveZoneSet(loaded.map)) : await runAction(() => setActiveZoneSet(loaded.map, loaded.id));
    if (ok === undefined) return;
    // Use reports success on the pane that clicked it, not on whatever the pane shows now:
    // an announced rewrite adopted while the write was in flight (syncOpenSet) has already
    // cleared the notice for content this pane never saved, and "Saved" over it would be
    // false. A pane that moved on to another set is the same case.
    if (!loaded || loaded.id !== id || contentKey({ name, map: loaded.map, zones }) !== before) return;
    notice = S.zoneEditor.saved;
  }

  // Restore to default: an extracted set's override is dropped and it reads its shipped zones again.
  async function restoreEdit() {
    if (!isExtracted || !loaded.edited || dirty) return;
    const cur1 = loaded;
    if (!(await confirm?.ask({
      title: S.zoneEditor.restoreEditConfirmTitle,
      message: S.zoneEditor.restoreEditConfirmMessage.replace('{name}', cur1.name),
      confirmLabel: S.zoneEditor.restoreEditConfirmLabel,
    }))) return;
    const ok = await runAction(() => restoreZoneSet(cur1.id));
    if (ok === undefined) return;
    clearEditing();
    await openSet(cur1.id);
  }

  // A user set's Restore default: back to the saved copy, or no set for a new one.
  function discardEdits() {
    if (!loaded) return;
    const id = loaded.id;
    clearEditing();
    if (id) openSet(id);
  }

  async function removeSet() {
    if (!isUser || isNew) return;
    const cur1 = loaded;
    if (!(await confirm?.ask({
      title: S.zoneEditor.deleteConfirmTitle,
      message: S.zoneEditor.deleteConfirmMessage.replace('{name}', cur1.name),
      confirmLabel: S.zoneEditor.deleteConfirmLabel,
    }))) return;
    const ok = await runAction(() => deleteZoneSet(cur1.id));
    if (ok === undefined) return;
    clearEditing();
  }

  // Copy — a NEW set of your own stored from the one open, then opened
  // here. The name follows copyname.js (the one copy-naming rule), capped
  // at the zone set's 60-character name. The server copies the STORED
  // zones (CopyZoneSet), so this is also how a read-only plugin set or a
  // locked-name extracted set gets an editable twin of its own.
  let copying = $state(false);
  async function copySet() {
    if (!loaded || isNew || copying) return;
    const newName = nextCopyName(loaded.name, 60);
    copying = true;
    try {
      const out = await runAction(() => copyZoneSet(loaded.id, newName));
      if (!out || out === true) return;
      await openSet(out.id);
      notice = S.zoneEditor.saved;
    } finally {
      copying = false;
    }
  }

  // --- Save ---------------------------------------------------------------------
  function zoneProblems() {
    for (let i = 0; i < zones.length; i++) {
      const p = zoneProblem(zones[i]) || validateRange(zones[i].zMin ?? null, zones[i].zMax ?? null);
      if (p) return { index: i, key: p };
    }
    return null;
  }

  let problem = $derived(readOnly || !loaded ? null : zoneProblems());

  async function save() {
    if (readOnly || !loaded || saving) return;
    const nm = name.trim();
    if (!nm) {
      actionError = S.zoneEditor.problemNoName;
      return;
    }
    if (problem) {
      actionError = S.zoneEditor[`problem${problem.key[0].toUpperCase()}${problem.key.slice(1)}`];
      selected = problem.index;
      return;
    }
    saving = true;
    actionError = '';
    notice = '';
    try {
      // A user or plugin zone is stored under its label (the name = label rule), and an extracted
      // zone keeps the game's place key as its name. A user zone whose label was CLEARED is stored
      // under its name: that is the name zoneProblem already accepted and the row and the radar
      // already show (`label || name`), so the payload sends the same thing the client check
      // judged — otherwise the client says fine and ValidateZoneSet refuses "zone needs a label".
      const payload = {
        id: loaded.id,
        name: nm,
        map: loaded.map,
        zones: zones.map((z) => withLabel({ name: isExtracted ? z.name : z.label || z.name, label: z.label, polygon: z.polygon, zMin: z.zMin ?? null, zMax: z.zMax ?? null, planes: z.planes, centroid: z.centroid })),
      };
      // What the pane held when the payload was built. The continuation below may only
      // touch the pane while it still holds exactly this: the await is a whole Wails
      // invoke, and the pane can move inside it — a label typed into a live field, a
      // drawn zone's heights seeded by seedHeights (its floorsFor fetch resolves
      // whenever it likes), or a switch to another set (openSet/startNew/removeSet).
      // Force-writing the mirror and a fresh savedKey over that movement destroyed the
      // edit and read clean, so it was never re-savable. (Not chased here: an
      // announcement of this write OVERTAKING the response — it would need cross-channel
      // reordering plus two round trips to beat an in-flight response. The pane is dirty
      // for the whole flight, so syncOpenSet bails at its dirty check either way.)
      const zonesBefore = zones;
      const paneBefore = snapshot();
      const out = await saveZoneSet(payload);
      // Another document is open now: opening, New and a delete all replace the zone
      // list, so leave this save's pane alone entirely — no id, no name, no mirror, no
      // notice over a document this save does not describe. (A map change on a set with
      // no zones rebuilds `loaded` but keeps this zone list: it is the same document,
      // handled by the content check below.)
      if (zones !== zonesBefore) return;
      if (snapshot() !== paneBefore) {
        // Same document, content moved while the write was in flight: the user's edit
        // wins. The pane stays dirty (savedKey is untouched, so the notice stays hidden
        // behind !dirty and syncOpenSet bails at its dirty check) and the edit is
        // re-saved by hand. Only the server's own bookkeeping lands: a new set takes its
        // stored id, so the next save updates it instead of creating a second one.
        loaded = { ...loaded, id: out.id, origin: out.origin, edited: out.edited };
        return;
      }
      // Nothing moved: mirror the payload back, so the pane's own content compares equal
      // (the zoneKey seven are exactly the payload's fields) — without that, this save's
      // own announcement would read as an external rewrite and re-open the pane, wiping
      // the Saved notice and jumping the selection to the first zone. The mirror applies
      // the fields onto the zones the pane already holds instead of replacing them, so a
      // heights seeding still in flight applies to the zone it started on and leaves the
      // pane dirty for a re-save, rather than being silently discarded.
      zones.forEach((z, i) => {
        const p = payload.zones[i];
        z.name = p.name;
        z.label = p.label;
        z.polygon = p.polygon.map((pt) => [pt[0], pt[1]]);
        z.zMin = p.zMin;
        z.zMax = p.zMax;
        z.planes = p.planes;
        z.hullZMin = p.hullZMin;
        z.hullZMax = p.hullZMax;
        z.centroid = p.centroid;
      });
      loaded = { ...loaded, id: out.id, origin: out.origin, map: out.map, edited: out.edited };
      name = out.name;
      savedKey = snapshot();
      notice = S.zoneEditor.saved;
    } catch (e) {
      actionError = S.zoneEditor.saveError.replace('{err}', errText(e));
    } finally {
      saving = false;
    }
  }

  // --- Zone list ----------------------------------------------------------------
  function newZone() {
    if (readOnly || !loaded) return;
    addMode = true;
    draft = [];
    selected = -1;
  }

  // A drawn zone gets the default height: a learned floor near it (floor + 0) up one crouch jump
  // (floor + 1 crouch jump). The floor is one inside the layer band on screen (seedFloor), so the
  // layer filter keeps the new zone visible; with no such floor it is the lowest learned floor.
  // A zone with no floor learned near it keeps no limit and the editor says so.
  // The seed belongs to the band the draw STARTED under: a layer switch while the floor read is
  // in flight leaves the zone unseeded rather than seeding it from the other band's floor.
  async function seedHeights(i) {
    const z = zones[i];
    if (!z) return;
    const centre = vertexMean(z.polygon);
    // The layer band as the draw left it. The floor read below is a real HTTP GET and the
    // layer buttons never gate it, so the layer can move inside the await. The seed belongs
    // to the band the zone was drawn under: re-seeding from the band that took over lands
    // another layer's floor on the zone, which drops it out of shownZones and clears the
    // selection. Bail on a moved layer, the way the document guard below bails on a moved
    // document.
    const bandBefore = band;
    const genBefore = floorGen;
    const doc = await floorsFor(map);
    if (band !== bandBefore) return;
    // A change landing inside the read retires the document it was served (the library
    // and assets listeners below bump floorGen whenever the document can change): the
    // doc still answers this seed, but its floors may predate the scan the change ran,
    // and heights seeded from them would be STORED by the next save — not eventual, they
    // persist until edited. Bail the way the band guard above bails: the zone stays
    // unseeded, and the next draw reads the document the change left behind (nothing is
    // cached, so that read happens by construction). One check, no loop.
    if (floorGen !== genBefore) return;
    const cands = centre ? floorLabels(floorCandidates(doc, centre, FLOOR_SEARCH_RADIUS)) : [];
    const floor = seedFloor(cands, bandBefore);
    if (!floor || zones[i] !== z) return;
    const r = zRange(floor.z, { jumps: 0, crouches: 0, exact: true }, { jumps: 0, crouches: 1, exact: true });
    z.zMin = r.zMin;
    z.zMax = r.zMax;
    selectZone(i);
  }

  function finishDraft() {
    if (!canClose(draft)) {
      actionError = S.zoneEditor.drawNeedPoints;
      return;
    }
    const nm = nextZoneName(zones.map((z) => z.label || z.name));
    zones.push({ name: nm, label: nm, polygon: draft, zMin: null, zMax: null });
    selected = zones.length - 1;
    draft = [];
    addMode = false;
    const i = selected;
    selectZone(i);
    seedHeights(i); // async: the learned floor seeds the new zone's heights
  }

  function cancelDraft() {
    draft = [];
    addMode = false;
  }

  // Delete the selected zone (the Zone button).
  function removeZone() {
    if (readOnly || selected < 0) return;
    const i = selected;
    zones.splice(i, 1);
    vIndex = -1;
    if (zones.length) selectZone(Math.min(i, zones.length - 1));
    else selected = -1;
  }

  // The first edit of a game-hull zone converts it to an outline zone: its shown span is
  // stored as zMin / zMax and its planes and centroid are dropped — the server rebuilds
  // nothing for user sets. Every edit path goes through here: a typed bound (setBound),
  // a vertex drag (onCanvasMove) and a Corner delete (deleteCorner) are all edits, so the
  // one rule "No button does this; the first edit does" holds for all three. The span
  // comes from the zone's OWN planes, not from `bounds`/`cur`: those are the selection's,
  // and a layer switch can clear the selection while a drag is in flight, so by the time
  // the edit runs they may read another zone (or none at all).
  function touchZone(i) {
    const z = zones[i];
    if (!z) return;
    if (z.planes && z.planes.length && z.hullZMin != null) {
      z.zMin = Math.round(z.hullZMin);
      z.zMax = Math.round(z.hullZMax);
    }
    z.planes = undefined;
    z.hullZMin = undefined;
    z.hullZMax = undefined;
    z.centroid = undefined;
  }

  // selectZone makes a zone the active edit target (its corner pick resets with it).
  function selectZone(i) {
    selected = i;
    vIndex = -1;
  }

  function boundShown(which) {
    return which === 'zMin' ? bounds.lo : bounds.hi;
  }

  // Every bound edit (typed or cleared) goes through here, and it is the zone's first
  // edit if the zone is still a game hull: touchZone converts it (the span first, then
  // the drop), then the typed value lands on the bound that was edited.
  function setBound(which, v) {
    if (readOnly || selected < 0 || !zones[selected]) return;
    touchZone(selected);
    zones[selected][which] = v;
  }

  // A typed bound: empty is no limit; text that is not a number puts the shown value back.
  function typeBound(which, el) {
    const v = parseBound(el.value);
    if (v === undefined) {
      el.value = String(boundShown(which) ?? '');
      return;
    }
    setBound(which, v);
  }

  let heightProblem = $derived(cur ? validateRange(bounds.lo, bounds.hi) : null);

  // --- Canvas -------------------------------------------------------------------
  function toWorldPoint(e) {
    const rect = canvas.getBoundingClientRect();
    const px = ((e.clientX - rect.left) * canvas.width) / rect.width;
    const py = ((e.clientY - rect.top) * canvas.height) / rect.height;
    // The COMPOSED transform (pack truth + this pane's pan/zoom), so a
    // pointer lands on the world point that is actually under it at any zoom.
    return tf.toWorld(px, py);
  }

  // Vertex pick tolerance: 8 screen pixels, in world units — divided by the
  // zoom, because the composed toWorld un-scales by z as well: without the
  // division a zoomed-in pick would reach 8·z canvas px away from the
  // corner instead of the 8 screen px the pick reaches (the corner handles
  // draw at a constant 5 screen px, radius ÷ z, so the reach sits just
  // outside the visible handle at every zoom). dpr / backing.s turns the
  // 8 CSS px into image px at the pane's fit.
  function tolerance() {
    return (8 * dpr * view.scale) / (backing.s * pz.z);
  }

  function onCanvasClick(e) {
    // The primary button only: a middle click is a pan gesture (button 1,
    // handled in onCanvasDown), never a corner placement.
    if (e.button) return;
    // While the current map's radar state is in flight the pixels on screen are
    // the LAST map's (or the pre-load frame): no placement through them
    // (radarReady above — the same gate the draw takes).
    if (!radarReady) return;
    if (!addMode) return;
    const p = toWorldPoint(e);
    const last = draft[draft.length - 1];
    if (last && Math.hypot(last[0] - p.x, last[1] - p.y) < 2) return;
    draft = addVertex(draft, p);
  }

  // Right-click closes the outline while drawing (the context menu stays off the radar then).
  function onCanvasContext(e) {
    if (!addMode) return;
    e.preventDefault();
    finishDraft();
  }

  function onCanvasDown(e) {
    // No pick, no drag and no pan start while the current map's radar state is
    // in flight — the same radarReady gate as the draw and onCanvasClick.
    if (!radarReady) return;
    // Middle button = pan, in EVERY state (the owner's ruling: pan and zoom
    // both stay available while drawing — the middle button never conflicted
    // with left-click drawing). It claims nothing else: no vertex, no pick,
    // no draft corner. preventDefault stops the browser's autoscroll-on-
    // middle-click default (pointerdown is cancelable where the browser
    // allows it).
    if (e.button === 1) {
      e.preventDefault();
      panning = { x: e.clientX, y: e.clientY };
      canvas.setPointerCapture(e.pointerId);
      return;
    }
    if (addMode) return;
    const p = toWorldPoint(e);
    if (selected >= 0 && zones[selected]) {
      const i = hitVertex(zones[selected].polygon, p, tolerance());
      if (i >= 0 && !readOnly) {
        vIndex = i;
        dragging = { zone: selected, vertex: i };
        canvas.setPointerCapture(e.pointerId);
        return;
      }
    }
    // Pick the topmost zone on this layer under the point (a zone outside the band is
    // not drawn and not pickable); a click on nothing clears the pick.
    let hit = -1;
    for (let k = shownZones.length - 1; k >= 0; k--) {
      if (inPoly([p.x, p.y], shownZones[k].zone.polygon)) {
        hit = shownZones[k].i;
        break;
      }
    }
    vIndex = -1;
    if (hit >= 0) selectZone(hit);
    else selected = -1;
  }

  function onCanvasMove(e) {
    // A middle-drag pans (read-only sets and drawing included — panning is
    // not an edit), in canvas px: client px map into the backing store the
    // same way toWorldPoint maps them (rect vs canvas size).
    if (panning) {
      const rect = canvas.getBoundingClientRect();
      const dx = ((e.clientX - panning.x) * canvas.width) / rect.width;
      const dy = ((e.clientY - panning.y) * canvas.height) / rect.height;
      // clampPan after panView (radarview.js): the drag stops at the
      // bound — the image can never be panned fully off-stage. The fit
      // rect carries the COVER mapping under the expanded card (the
      // drawn image at z 1 in backing px); collapsed it is null and the
      // classic contain bound runs. The cover bound's derivation — why
      // every cropped edge stays reachable — is documented with clampPan.
      pz = clampPan(panView(pz, dx, dy), canvas.width, canvas.height, fitRect());
      panning = { x: e.clientX, y: e.clientY };
    }
    if (!dragging || readOnly) return;
    const p = toWorldPoint(e);
    const z = zones[dragging.zone];
    z.polygon = moveVertex(z.polygon, dragging.vertex, p);
    touchZone(dragging.zone);
  }

  function onCanvasUp(e) {
    dragging = null;
    if (panning) {
      panning = null;
      try {
        canvas.releasePointerCapture(e.pointerId);
      } catch {
        /* already released */
      }
    }
  }

  // Delete the selected corner (the Corner button).
  function deleteCorner() {
    if (readOnly || selected < 0 || vIndex < 0) return;
    const z = zones[selected];
    const next = removeVertex(z.polygon, vIndex);
    if (next === z.polygon) {
      actionError = S.zoneEditor.problemTooFewPoints;
      return;
    }
    z.polygon = next;
    touchZone(selected);
    vIndex = -1;
  }

  // The view's one window key handler (a component may have only one <svelte:window>).
  // Escape cancels a draft being drawn first — the draw hint promises it — and otherwise
  // goes to the expand toggle's own key, which collapses the expanded card (only while
  // it is open, so the key stays the panel's own everywhere else).
  function onWindowKey(e) {
    const t = e.target && e.target.tagName;
    const inField = t === 'INPUT' || t === 'TEXTAREA';
    if (addMode && !inField && (e.key === 'Escape' || e.key === 'Enter')) {
      e.preventDefault();
      if (e.key === 'Escape') cancelDraft();
      else finishDraft();
      return;
    }
    editorPanel.key(e);
  }

  // Wheel zoom, zoom-to-cursor, in every state — drawing included (the
  // owner's ruling: pan and zoom both stay available while drawing zones).
  // The listener must be NON-PASSIVE to preventDefault, so it is attached
  // by hand with its cleanup (the replay's lib/replay/input.js shape), not
  // through a Svelte attribute. It keys only on the canvas element: the
  // handler reads pz live (an event listener runs outside any reactive
  // context), so a zoom never re-attaches the listener.
  $effect(() => {
    const c = canvas;
    if (!c) return;
    const onWheel = (e) => {
      const rect = c.getBoundingClientRect();
      const px = ((e.clientX - rect.left) * c.width) / rect.width;
      const py = ((e.clientY - rect.top) * c.height) / rect.height;
      const next = zoomAt(pz, e.deltaY < 0 ? 1.15 : 1 / 1.15, px, py);
      // At a clamp the zoom does NOT apply (zoomAt returns the state
      // unchanged): the wheel is not preventDefault-ed, so it falls
      // through to the page — the editor has nothing more to give.
      if (next.z === pz.z) return;
      e.preventDefault();
      // Defensive clamp after zoomAt (radarview.js): a zoom-out carried
      // the anchor translation outward; the bound holds either way (the
      // fit rect: the cover mapping under the expanded card, null
      // collapsed — see the pan handler above).
      pz = clampPan(next, c.width, c.height, fitRect());
    };
    c.addEventListener('wheel', onWheel, { passive: false });
    return () => c.removeEventListener('wheel', onWheel);
  });

  // Draw the radar (or the grid), every zone's outline and label, and the draft.
  // Set once a draw has completed on this canvas: it arms the radarReady gate below,
  // so the FIRST load still draws empty → grid → radar while a later map switch
  // freezes its last coherent frame instead of flashing the fallback grid.
  let paintedOnce = false;
  // The frame paint, extracted from the effect below so the burst coalescer's
  // frame callback can run it (lib/rafcoalesce.js): every reactive input is
  // read at the TOP — the effect re-collects its dependencies from exactly
  // these reads — then the gates, then the paint. The coalescer decides WHEN
  // this runs (synchronously on a frame's first change, one coalesced run for
  // the rest of a burst); WHAT it paints is unchanged.
  function drawFrame() {
    const c = canvas;
    const v = view;
    const zv = pz; // pan/zoom: the whole frame draws under it
    const img = radarImg;
    const zs = shownZones.map(({ zone: z }) => ({ name: z.label || z.name, polygon: z.polygon }));
    // The selection's place in the DRAWN list (a zone filtered out of the band has its
    // selection cleared, so this is -1 exactly when nothing is selected).
    const sel = shownZones.findIndex((s) => s.i === selected);
    const dr = draft;
    const vi = vIndex;
    const adding = addMode;
    if (!c) return;
    // Freeze: the current map's radar state is in flight and this canvas already
    // holds a coherent frame. Return BEFORE touching ctx — setting c.width alone
    // clears the backing store, which is the flash this gate exists for.
    if (!radarReady && paintedOnce) return;
    // Cover under the expanded card: the backing store IS the stage box and the
    // map is drawn into the fit rect below (scale + centring offsets). Collapsed:
    // the backing store is the image and the fit rect is the whole of it — the
    // contain model, draw-for-draw identical to the pre-cover code.
    const B = backing;
    c.width = B.bw;
    c.height = B.bh;
    const ctx = c.getContext('2d');
    // Clear in identity, then draw the WHOLE frame under the pane's
    // pan/zoom: ctx.setTransform applies the view to the drawn
    // coordinates at draw time, never as a CSS transform on the canvas
    // (a CSS transform would move getBoundingClientRect and break
    // toWorldPoint's client → px mapping — and every hit test with it).
    // The backing store is the stage box (cover) or view.width × view.height
    // (contain); world geometry (polygons, corner handles, labels) follows
    // through the transform, and the image sits in the SAME fit rect the
    // composed tf folds in front of it — so a pick lands on what is drawn.
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, c.width, c.height);
    // The map from tiles, in backing px under the pan and zoom (identity ctx).
    const set = tiles && isCurrentSet(tiles) ? tiles : null;
    if (set) drawSurfaceTiles(ctx, set, tileParamsFor(zv));
    ctx.setTransform(zv.z, 0, 0, zv.z, zv.tx, zv.ty);
    const fs = B.s;
    const fx = B.ox;
    const fy = B.oy;
    const iw = fs * v.width;
    const ih = fs * v.height;
    if (!set && img) ctx.drawImage(img, fx, fy, iw, ih);
    else if (!set) {
      ctx.fillStyle = '#1b1f2a';
      ctx.fillRect(fx, fy, iw, ih);
      ctx.strokeStyle = 'rgba(120,130,150,0.18)';
      // The grid IS this map's frame: lines at image-px multiples of 64,
      // carried by the fit rect (contain: exactly the old backing-store grid).
      for (let g = 0; g <= v.width; g += 64) {
        const p = g * fs;
        ctx.beginPath();
        ctx.moveTo(fx + p, fy);
        ctx.lineTo(fx + p, fy + ih);
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(fx, fy + p);
        ctx.lineTo(fx + iw, fy + p);
        ctx.stroke();
      }
    }
    // Overlays are image units carried by the fit rect, so they sit on the drawn map.
    const toPx = (pt) => {
      const p = v.toImage(pt[0], pt[1]);
      return [p.x * fs + fx, p.y * fs + fy];
    };
    zs.forEach((z, i) => {
      const pts = z.polygon.map(toPx);
      if (!pts.length) return;
      ctx.beginPath();
      pts.forEach(([x, y], k) => (k ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.closePath();
      ctx.fillStyle = i === sel ? 'rgba(255, 196, 64, 0.28)' : 'rgba(120, 200, 255, 0.14)';
      ctx.fill();
      ctx.lineWidth = (i === sel ? 3 : 1.5) * dpr;
      ctx.strokeStyle = i === sel ? 'rgba(255, 196, 64, 0.95)' : 'rgba(215, 225, 240, 0.8)';
      ctx.stroke();
      const cx = pts.reduce((a, p) => a + p[0], 0) / pts.length;
      const cy = pts.reduce((a, p) => a + p[1], 0) / pts.length;
      // Chrome keeps a CONSTANT SCREEN size under the view transform
      // (lead ruling): the font is divided by the zoom so a label reads
      // 12 screen px at any z, while its placement still follows the
      // composed transform. Polygon strokes may scale — the shape's
      // emphasis is data-adjacent — but handles and text are chrome.
      ctx.font = `${(12 * dpr) / zv.z}px "Noto Sans", sans-serif`;
      ctx.fillStyle = 'rgba(245, 247, 250, 0.95)';
      ctx.textAlign = 'center';
      ctx.fillText(z.name, cx, cy);
    });
    if (sel >= 0 && zs[sel]) {
      zs[sel].polygon.map(toPx).forEach(([x, y], k) => {
        ctx.beginPath();
        // Radius ÷ z: the handle lands at a constant 5 (3.5) SCREEN px,
        // matching the pick tolerance, which also divides by z — at z 8
        // an un-divided handle would render 40 px wide while the pick
        // still reached only 8 screen px (the handle out-reached its
        // own hit target).
        ctx.arc(x, y, ((k === vi ? 5 : 3.5) * dpr) / zv.z, 0, Math.PI * 2);
        ctx.fillStyle = k === vi ? '#fff' : 'rgba(255, 196, 64, 1)';
        ctx.fill();
      });
    }
    if (adding && dr.length) {
      const pts = dr.map(toPx);
      ctx.beginPath();
      pts.forEach(([x, y], k) => (k ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.strokeStyle = 'rgba(120, 255, 160, 0.95)';
      ctx.lineWidth = 2 * dpr;
      ctx.stroke();
      pts.forEach(([x, y]) => {
        ctx.beginPath();
        ctx.arc(x, y, (3.5 * dpr) / zv.z, 0, Math.PI * 2);
        ctx.fillStyle = 'rgba(120, 255, 160, 1)';
        ctx.fill();
      });
    }
    // A completed draw: from here on the radarReady gate may freeze THIS frame
    // while a later map's radar state loads (radarReady above).
    paintedOnce = true;
  }
  // Burst coalescing (lib/rafcoalesce.js): the FIRST change of a frame paints
  // synchronously — one dispatched event behaves exactly as an unconditional
  // draw did — and marks landing before that frame's rAF collapse into ONE
  // coalesced paint, so a wheel/trackpad burst never queues a full repaint per
  // event.
  //
  // The explicit read list is LOAD-BEARING: Svelte re-collects an effect's
  // dependencies on every run, and a run whose paint is deferred (mark returns
  // without drawing) reads nothing on its own — without these reads the effect
  // would subscribe to nothing and the NEXT change would never schedule a
  // repaint (the editor would freeze after one burst). The list mirrors the
  // inputs drawFrame reads at its top; drawFrame re-reads them live when it
  // paints.
  const paint = rafCoalesce(drawFrame);
  $effect(() => {
    void canvas;
    void view;
    void pz;
    void radarImg;
    void tiles;
    void tileTick;
    void backing;
    void dpr;
    void shownZones;
    void selected;
    void draft;
    void vIndex;
    void addMode;
    void radarReady;
    // coverBox carries the expand toggle + stage measurement into the PAINT:
    // without it this effect never re-runs on maximize, canvasStyle (template)
    // resizes the CSS box to the stage while drawFrame keeps painting the
    // stale contain frame into the old backing store.
    void coverBox;
    paint.mark();
  });
  // Unmount: drop the frame the last mark armed so a coalesced repaint never
  // paints a dead canvas. This effect reads nothing, so it runs once and its
  // cleanup is the teardown — the mark effect above must NOT cancel on re-run
  // (its cleanup would close the coalescing window on every change).
  $effect(() => () => paint.cancel());

  // --- Keyboard and lifecycle ---------------------------------------------------
  // The maps and the sets re-read on every library change (a fresh import), on every finished
  // CS2 extraction (the extraction writes the zone sets; it fires no library change) and on
  // every zone-set change announced from Go — a plugin's sets arrive through that event alone,
  // with no library and no assets change, and this pane stays mounted while hidden, so without
  // the subscription the list would keep a stale row (a missing plugin set, or a deleted one
  // with its "in use" marker) until the next import.
  // The announcement of an announced change ALSO re-opens the set open on the right — the
  // owner's ruling, "Re-open when there are no unsaved edits": a re-extraction or a plugin op
  // rewriting that set would otherwise leave retired zones on screen while the list shows the
  // updated row, and a Save would write that stale content over the external change
  // (reopenAfterList → refreshSets → syncOpenSet). Every announcement asks; syncOpenSet
  // decides by CONTENT — a set whose content this pane already shows (its own write) is
  // left exactly as it is, so the Saved notice and the selection stand.
  $effect(() => {
    loadMaps();
    // Shared by every event: the maps and sets re-read. There is no cached floor
    // document to drop here any more, and the comment that used to justify dropping it
    // was causally wrong: it credited the library event with covering the floor scan's
    // growth, but the import emits spectra:library-changed BEFORE it kicks the scan —
    // for a multi-match import the scan waits until imports are idle, so its floor_spots
    // writes land strictly AFTER the final library event (and the boot pass and the
    // post-extraction kick announce nothing at all). A cache dropped here therefore
    // served a mid-scan document for the rest of the visit; floorsFor reads per draw
    // instead, so every draw sees the post-change document by construction.
    const refresh = () => {
      libraryTick++;
      loadMaps();
    };
    // floorGen is NOT a cache drop (there is no cache): it is the in-flight
    // supersession guard seedHeights re-checks after its floor read. It bumps only
    // where the document can actually change — the library (the import's floor scan)
    // and an extraction (the geometry job rewrites <map>.floors). A zone-set write
    // changes neither, so it must not bump: a bump there would retire a still-current
    // document and kill the seed of a draw whose floor read races this pane's own save
    // announcement (AF pins that the seed lands).
    const refreshFloors = () => {
      floorGen++;
      refresh();
    };
    // The pack reloads ONLY here: the extraction writes the pack files, so a finished
    // extraction is the one event that can create a pack (before it both meta.json
    // sources 404 — the world grid and the no-radar note) or move pos_x/pos_y/scale, the
    // radar size or the layers, which would map this pane's clicks through the old
    // transform. The pack effect reads packTick, so one bounded meta.json read per
    // extraction follows (one per source tried, stopping at the first that answers);
    // radarImg reloads through its own effect (view.file + pack.base). Bumping the tick
    // from the other two events could not create or move the pack — it only cleared pack
    // and radarImg (the note flashed, the view dropped to the world grid) and fetched
    // meta.json plus the image back on every zone-set write. Clearing pack here alone
    // would strand the radar, since that effect reads `map` — hence the tick, not a null.
    const refreshAssets = () => {
      floorGen++;
      packTick++;
      refresh();
    };
    const onZoneSetsChanged = () => {
      reopenAfterList = true;
      refresh();
    };
    const off = onLibraryChanged(refreshFloors);
    const offAssets = onAssetsChanged(refreshAssets);
    const offZones = onEvent('spectra:zone-sets-changed', onZoneSetsChanged);
    return () => {
      off?.();
      offAssets?.();
      offZones?.();
      mapsGen++;
    };
  });

</script>

<svelte:window onkeydown={onWindowKey} />

<div class="view zs-view">
  {#if !embedded}
  <header class="view-header">
    <h1>{S.zoneEditor.heading}</h1>
    <p class="muted zs-head-note">{S.zoneEditor.headNote}</p>
    <div class="spacer"></div>
    <HelpButton section="zone-sets" {openDocs} />
  </header>
  {/if}

  {#if listError}
    <p class="error" role="alert">{listError}</p>
  {/if}
  {#if actionError}
    <p class="error" role="alert">
      {actionError}
      <button class="btn small ghost" aria-label={S.common.dismissErrorLine} title={S.common.dismissErrorLine} onclick={() => (actionError = '')}><span class="codicon codicon-close" aria-hidden="true"></span></button>
    </p>
  {/if}

  <div class="bld-grid">
    <section class="panel bld-list" use:fillHeight>
      <div class="row-between">
        <h2>{S.zoneEditor.setsHeading}</h2>
        <button class="btn small" onclick={startNew} disabled={!mapOptions.length}
          ><span class="codicon codicon-add" aria-hidden="true"></span>
          {S.zoneEditor.newSet}</button
        >
      </div>
      <div class="bld-search-row">
        <input
          class="input bld-search"
          type="search"
          aria-label={S.zoneEditor.searchAria}
          placeholder={S.zoneEditor.searchPlaceholder}
          bind:value={listQuery}
        />
        <span class="bld-filter-host" bind:this={filterAnchor}>
          <button
            type="button"
            class="btn small bld-filter-btn"
            class:multi-open={filterOpen}
            bind:this={filterTrigger}
            aria-haspopup="true"
            aria-expanded={filterOpen}
            aria-controls={filterOpen ? 'zs-filter-pop' : null}
            aria-label={S.common.filtersLabel}
            title={S.common.filtersTitle}
            onclick={() => (filterOpen = !filterOpen)}
          >
            <span class="codicon codicon-filter" aria-hidden="true"></span>
            <span class="codicon codicon-chevron-{filterOpen ? 'up' : 'down'}" aria-hidden="true"></span>
          </button>
          <Popover open={filterOpen} anchor={filterAnchor} onClose={closeFilters} onOutside={closeFiltersOutside}>
            <div class="bld-filter-pop" id="zs-filter-pop" role="group" aria-label={S.common.filtersLabel}>
              <!-- Origin leads, the Builder popover's order (Builder.svelte): the origin
                   choice narrows the list before the per-map boxes do. -->
              <div class="bld-filter-group" role="group" aria-label={S.zoneEditor.originGroup}>
                <span class="filt-lab">{S.zoneEditor.originGroup}</span>
                <label class="filt-check"><input type="checkbox" checked={origins.extracted} onchange={() => pickOrigin('extracted')} /> {S.zoneEditor.originExtracted}</label>
                <label class="filt-check"><input type="checkbox" checked={origins.user} onchange={() => pickOrigin('user')} /> {S.zoneEditor.originCustom}</label>
                <label class="filt-check"><input type="checkbox" checked={origins.plugin} onchange={() => pickOrigin('plugin')} /> {S.zoneEditor.originPlugin}</label>
              </div>
              <div class="bld-filter-group" role="group" aria-label={S.zoneEditor.mapLabel}>
                <span class="filt-lab">{S.zoneEditor.mapLabel}</span>
                {#each setMapNames as m (m)}
                  <label class="filt-check"><input type="checkbox" checked={!hiddenMaps.includes(m)} onchange={() => toggleMap(m)} /> {m}</label>
                {:else}
                  <span class="muted">{S.zoneEditor.noSets}</span>
                {/each}
              </div>
            </div>
          </Popover>
        </span>
      </div>

      <LoadBox tag="div" class="bld-list-body" busy={load.busy && listReady} key={load.key} name="view:zonesets">
        {#if !listReady}
          <!-- The list is in flight: its frame is drawn, the rows fill in over these skeleton rows. -->
          <div class="bld-rows" aria-hidden="true">
            {#each [0, 1, 2, 3, 4, 5] as r (r)}
              <div class="bld-skel-row"><span class="lib-skel-bar"></span></div>
            {/each}
          </div>
        {:else if !sets.length && !listError}
          <p class="muted" role="status">{S.zoneEditor.noSets}</p>
        {:else if !shownSets.length}
          <p class="muted" role="status">{S.zoneEditor.noSetsFiltered}</p>
        {:else}
          <ul class="bld-rows zs-rows">
            {#each shownSets as s (s.id)}
              {@const logo = mapIconURL(s.map, iconManifest)}
              <li>
                <div class="bld-row" class:active={s.id === loaded?.id}>
                  <button class="bld-row-main" aria-current={s.id === loaded?.id ? 'true' : undefined} onclick={() => openSet(s.id)}>
                    <span class="zs-row-body">
                      {#if logo}<img src={logo} alt={s.map} title={s.map} class="zs-map-logo" />{/if}
                      <span class="zs-row-text">
                        <span class="bld-row-title" title={s.name}><span class="bld-row-title-text">{s.name}</span></span>
                        <span class="bld-row-sub">
                          {#if s.active}<Chip tone="accent" title={S.zoneEditor.chipInUseTitle}>{S.zoneEditor.chipInUse}</Chip>{/if}
                          {#if s.edited}<Chip title={S.zoneEditor.chipEditedTitle}>{S.zoneEditor.chipEdited}</Chip>{/if}
                          <Chip>{s.origin === 'user' ? S.zoneEditor.chipCustom : s.origin === 'plugin' ? S.zoneEditor.chipPlugin : S.zoneEditor.chipExtracted}</Chip>
                        </span>
                      </span>
                    </span>
                  </button>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      </LoadBox>
    </section>

    <div class="bld-right" use:fillHeight>
      <section class="panel bld-editor zs-card" class:editor-expanded={editorPanel.on}>
        {#if !loaded}
          <p class="muted">{mapOptions.length ? S.zoneEditor.pickSet : S.zoneEditor.noMaps}</p>
        {:else}
          <div class="row-between">
            <h2>{isNew ? S.zoneEditor.newHeading : S.zoneEditor.editHeading}</h2>
            <div class="toolbar">
              {#if readOnly}
                <Chip tone="accent" title={S.zoneEditor.readOnlyNote}>{S.common.chipReadOnly}</Chip>
              {:else if !isNew}
                <Chip tone="accent">{isUser ? S.zoneEditor.chipCustom : S.zoneEditor.chipExtracted}</Chip>
              {/if}
              {#if inUse}<Chip tone="accent" title={S.zoneEditor.chipInUseTitle}>{S.zoneEditor.chipInUse}</Chip>{/if}
              {#if loaded.edited}<Chip title={S.zoneEditor.chipEditedTitle}>{S.zoneEditor.chipEdited}</Chip>{/if}
              <!-- The expand toggle belongs to the card: the whole editor takes the window. -->
              <button
                type="button"
                class="btn small card-expand"
                aria-label={editorPanel.on ? S.common.collapseEditor : S.common.expandEditor}
                title={editorPanel.on ? S.common.collapseEditor : S.common.expandEditor}
                aria-expanded={editorPanel.on}
                onclick={editorPanel.toggle}
              >
                <span class="codicon codicon-{editorPanel.on ? 'screen-normal' : 'screen-full'}"></span>
              </button>
            </div>
          </div>
          <div class="zs-head-fields">
            <div class="zs-field zs-grow">
              <label class="field-label" for="zs-name">{S.zoneEditor.nameFieldLabel}</label>
              <input id="zs-name" class="input" type="text" bind:value={name} readonly={nameLocked} placeholder={S.zoneEditor.nameFieldPlaceholder} />
            </div>
            <!-- One select element at one width in every state: a read-only map is the disabled select with its own map. -->
            <div class="zs-field zs-map-field">
              <label class="field-label" for="zs-map">{S.zoneEditor.mapLabel}</label>
              <select id="zs-map" class="input zs-map-ctl" value={loaded.map} disabled={!mapEditable} onchange={(e) => changeMap(e.currentTarget.value)}>
                {#each mapEditable ? mapOptions : [loaded.map] as m (m)}
                  <option value={m}>{m}</option>
                {/each}
              </select>
            </div>
          </div>
          {#if readOnly}
            <p class="muted">{S.zoneEditor.readOnlyNote}</p>
          {/if}
          {#if notice && !docDirty}<p class="muted" role="status">{notice}</p>{/if}

          <!-- Settled-and-null only (packTried): in flight the note stays
               away, so a set click that changes the map never flashes
               "No radar for this map." while the read runs. -->
          {#if !pack && packTried && loaded.map}
            <p class="muted">{S.zoneEditor.noRadar}</p>
          {/if}
          {#if layerList.length > 1}
            <div class="zs-layers" role="group" aria-label={S.zoneEditor.layerLabel}>
              {#each layerList as l, i (i)}
                <button class="btn small" class:primary={i === layerIdx} onclick={() => (layerIdx = i)}>{l.name || l.id}</button>
              {/each}
            </div>
          {/if}

          <div class="zs-body">
            <div class="zs-stage" bind:this={stage}>
              <canvas
                bind:this={canvas}
                class="zs-canvas"
                class:adding={addMode}
                style={canvasStyle}
                onclick={onCanvasClick}
                oncontextmenu={onCanvasContext}
                onpointerdown={onCanvasDown}
                onpointermove={onCanvasMove}
                onpointerup={onCanvasUp}
                onpointercancel={onCanvasUp}
              ></canvas>
              {#if addMode}<p class="zs-draw-hint" role="status">{S.zoneEditor.drawHint}</p>{/if}
            </div>

            <div class="zs-side">
              <div class="zs-zones">
                <div class="zs-zones-head">
                  <h3>{S.zoneEditor.zonesHeading}</h3>
                  {#if !readOnly}
                    <button class="btn small" onclick={newZone} disabled={addMode}><span class="codicon codicon-add" aria-hidden="true"></span> {S.zoneEditor.addZone}</button>
                  {/if}
                </div>
                {#if !zones.length}
                  <p class="muted">{S.zoneEditor.noZones}</p>
                {:else if !shownZones.length}
                  <!-- Zones exist, but none is on the layer on screen: noZones would lie here. -->
                  <p class="muted">{S.zoneEditor.noZonesOnLayer}</p>
                {:else}
                  <ul class="bld-rows zs-rows zs-zone-scroll">
                    {#each shownZones as { zone: z, i } (i)}
                      <li>
                        <div class="bld-row" class:active={i === selected}>
                          <button class="bld-row-main" aria-current={i === selected ? 'true' : undefined} onclick={() => selectZone(i)}>
                            <span class="bld-row-title" title={z.label || z.name}><span class="bld-row-title-text">{z.label || z.name}</span></span>
                            <span class="bld-row-sub"><span class="muted">{fill(S.zoneEditor.cornerCount, { n: z.polygon.length })}</span></span>
                          </button>
                        </div>
                      </li>
                    {/each}
                  </ul>
                {/if}
              </div>

              <div class="zs-field">
                <label class="field-label" for="zs-zone-label">{S.zoneEditor.fieldLabel}</label>
                <input
                  id="zs-zone-label"
                  class="input"
                  type="text"
                  disabled={readOnly || !cur}
                  value={cur ? cur.label : ''}
                  oninput={(e) => cur && (cur.label = e.currentTarget.value)}
                  placeholder={S.zoneEditor.labelPlaceholder}
                />
              </div>

              <section class="zs-height">
                <!-- Bottom and Top side by side: one row of two bound fields. -->
                <div class="zs-bounds">
                  {#each BOUND_ROWS as [which, label] (which)}
                    <div class="zs-bound">
                      <label class="zs-bound-name field-label" for="zs-bound-{which}">{label}</label>
                      <input
                        id="zs-bound-{which}"
                        class="input zs-bound-input"
                        type="number"
                        step="any"
                        disabled={readOnly || !cur}
                        placeholder={S.zoneEditor.boundPlaceholder}
                        aria-label={fill(S.zoneEditor.boundAria, { name: label })}
                        value={boundShown(which) ?? ''}
                        onchange={(e) => typeBound(which, e.currentTarget)}
                      />
                    </div>
                  {/each}
                </div>
                {#if heightProblem}
                  <p class="error">{S.zoneEditor.problemTopBelowBottom}</p>
                {/if}
                <p class="muted zs-help">{S.zoneEditor.heightNote}</p>
              </section>

              {#if !readOnly}
                <div class="zs-row-actions">
                  <button class="btn small danger" onclick={removeZone} disabled={!cur} title={S.zoneEditor.deleteZone} aria-label={S.zoneEditor.deleteZone}><span class="codicon codicon-trash" aria-hidden="true"></span> {S.zoneEditor.zoneButton}</button>
                  <button class="btn small danger" onclick={deleteCorner} disabled={vIndex < 0} title={S.zoneEditor.deleteCorner} aria-label={S.zoneEditor.deleteCorner}><span class="codicon codicon-trash" aria-hidden="true"></span> {S.zoneEditor.cornerButton}</button>
                </div>
              {/if}
            </div>
          </div>

          <div class="row-between bld-actions">
            <span class="toolbar">
              {#if isUser && !isNew && !readOnly}
                <button class="btn danger" onclick={removeSet} title={S.zoneEditor.delete} aria-label={fill(S.zoneEditor.deleteAria, { name: loaded.name })}>
                  <span class="codicon codicon-trash" aria-hidden="true"></span>
                </button>
              {/if}
              {#if !isNew}
                <button class="btn" onclick={useSet} disabled={inUse} title={inUse ? S.zoneEditor.chipInUseTitle : S.zoneEditor.useTitle}>{S.zoneEditor.useSet}{inUse ? ' ✓' : ''}</button>
              {/if}
              <!-- Offered for every loaded set, disabled when it cannot act (restoreEnabled):
                   an edited extracted set to restore, or your set's unsaved changes to drop. -->
              <button class="btn" onclick={isExtracted ? restoreEdit : discardEdits} disabled={!restoreEnabled} title={S.zoneEditor.restoreTitle}>{S.zoneEditor.restoreDefault}</button>
              <!-- Copy closes the left group (bottom-left of the editor).
                   Every stored set offers it — a plugin's and an
                   extracted set's copy is yours to edit — while unsaved
                   changes dim it, as they dim Restore default. -->
              {#if loaded && !isNew}
                <button class="btn" onclick={copySet} disabled={dirty || copying} title={S.zoneEditor.copyTitle} aria-label={fill(S.zoneEditor.copyAria, { name: loaded.name })}>{S.zoneEditor.copySet}</button>
              {/if}
            </span>
            <span class="bld-valid">
              {#if problem}<span class="error" title={S.zoneEditor[`problem${problem.key[0].toUpperCase()}${problem.key.slice(1)}`]}>{S.zoneEditor[`problem${problem.key[0].toUpperCase()}${problem.key.slice(1)}`]}</span>{/if}
            </span>
            {#if !readOnly}
              <span class="toolbar">
                <!-- Save persists the DOCUMENT (docDirty): a draft outline is
                     unsaved work, but Save cannot write it, so it never arms
                     the button — a Save that could not clear itself would be a
                     button that appears to do nothing. -->
                <button class="btn primary" onclick={save} disabled={!docDirty || saving || !!problem || !name.trim()}>
                  <span class="codicon codicon-save" aria-hidden="true"></span>
                  {S.zoneEditor.saveButton}
                </button>
              </span>
            {/if}
          </div>
        {/if}
      </section>
    </div>
  </div>
</div>

<ConfirmDialog bind:this={confirm} />

<style>
  /* The builders' grid, list column and right column (style-m3a.css .bld-grid / .bld-right) and the rows
     (style.css .bld-row). The editor card fills the column (fillHeight): its header, then the body (radar
     left, side column right) takes the rest, and the footer sits at the bottom. */
  .zs-row-body {
    flex: 1 1 auto;
    min-width: 0;
    align-self: stretch;
    display: flex;
    gap: 8px;
    align-items: stretch;
  }
  .zs-row-text {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  /* The map logo spans both lines of the row (the stretch fills the row's height). */
  .zs-map-logo {
    width: 28px;
    height: auto;
    align-self: stretch;
    object-fit: contain;
    flex: none;
  }
  .zs-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .zs-grow {
    flex: 1 1 auto;
    min-width: 0;
  }
  /* The map select is one width in every state (editable or read-only). */
  .zs-map-field {
    flex: 0 0 200px;
    min-width: 0;
  }
  .zs-map-ctl {
    width: 100%;
    box-sizing: border-box;
  }
  .zs-head-fields {
    display: flex;
    gap: 8px;
    align-items: flex-end;
    flex-wrap: wrap;
  }
  .zs-card {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
  }
  .zs-body {
    display: flex;
    gap: 12px;
    flex: 1 1 auto;
    min-height: 0;
  }
  /* The radar takes the body's width and height; the canvas is sized to it (ResizeObserver)
     and centred in the stage: a square source leaves its leftover space split evenly top and
     bottom (align-items: center), never pooled below the radar. */
  .zs-stage {
    flex: 1 1 0;
    min-width: 0;
    min-height: 260px;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .zs-canvas {
    background: #111;
    border-radius: 6px;
    touch-action: none;
  }
  .zs-canvas.adding {
    cursor: crosshair;
  }
  /* The drawing hint floats over the radar's top-right corner; it takes no pointer events. */
  .zs-draw-hint {
    position: absolute;
    top: 8px;
    right: 8px;
    margin: 0;
    padding: 4px 8px;
    max-width: 60%;
    text-align: right;
    font-size: 12px;
    background: rgba(0, 0, 0, 0.6);
    color: #f5f7fa;
    border-radius: 4px;
    pointer-events: none;
  }
  /* The side column: the zones list (the scroller), the label, the height rows, the two delete buttons. */
  .zs-side {
    flex: 0 0 300px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-height: 0;
    overflow-y: auto;
  }
  .zs-zones {
    display: flex;
    flex-direction: column;
    gap: 6px;
    flex: 1 1 auto;
    min-height: 120px;
  }
  .zs-zones-head,
  .zs-row-actions,
  .zs-layers {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
  }
  .zs-zones-head {
    justify-content: space-between;
  }
  .zs-rows {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .zs-zone-scroll {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
  }
  /* The separator below the zones list: it sits above the Label input (never between
     the label and the heights), with the side column's own gap above it. */
  .zs-side > .zs-field {
    border-top: 1px solid var(--border, rgba(128, 128, 128, 0.3));
    padding-top: 8px;
  }
  .zs-height {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  /* Bottom and Top side by side: two bound fields in one row. Each field
     shrinks its input to fit the side column's fixed width (a label, then
     the number), so the pair never overflows the column. */
  .zs-bounds {
    display: flex;
    gap: 6px;
  }
  .zs-bound {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 6px;
    align-items: center;
    flex: 1 1 0;
    min-width: 0;
  }
  .zs-bound-name {
    flex: 0 0 52px;
  }
  .zs-bound-input {
    flex: 1 1 auto;
    min-width: 0;
    font-variant-numeric: tabular-nums;
  }
  .zs-help {
    margin: 0;
    font-size: 12px;
  }
</style>
