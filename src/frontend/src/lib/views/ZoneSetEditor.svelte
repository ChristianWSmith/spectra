<script>
  // The Zone sets view (power-user tab): a map's zone sets, the set's zones on the
  // radar, and the editor for a set. Extracted sets are edited in place (an override),
  // user sets are editable outright, and a plugin set is read-only (Copy makes an
  // editable user set). Heights are set from a floor in jump primitives; see zoneheights.js.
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
  import { inPoly } from '../components/zonefootprint.js';
  import {
    loadMapNames,
    onLibraryChanged,
    onAssetsChanged,
    listZoneSets,
    getZoneSet,
    saveZoneSet,
    copyZoneSet,
    deleteZoneSet,
    setActiveZoneSet,
    clearActiveZoneSet,
    restoreZoneSet,
    fetchFloorPayload,
    errText,
  } from '../services.js';
  import {
    adjustBound,
    boundOffset,
    boundsFromZ,
    zRange,
    describeBound,
    floorCandidates,
    floorLabels,
    nearestFloor,
    validateRange,
    hullZRange,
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
  import { notifyZoneSetsChanged } from '../activezones.js';
  import { untrack } from 'svelte';

  let { openDocs = () => {}, query = {} } = $props();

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
  let guard = $state(null); // { label, run } — a switch waiting on the discard choice

  let confirm;

  // Sets are edited in place: a user set is editable outright, an extracted set saves an override
  // (its name is the map's and stays), and a plugin set is read-only (copy it). A new set is a user
  // set with no id yet; its map is chosen in the header, as is a user set's while it has no zones.
  let readOnly = $derived(!loaded || loaded.origin === 'plugin');
  let isNew = $derived(!!loaded && loaded.id === 0);
  let isUser = $derived(!!loaded && loaded.origin === 'user');
  let isExtracted = $derived(!!loaded && loaded.origin === 'extracted');
  let nameLocked = $derived(readOnly || isExtracted);
  let mapEditable = $derived(!readOnly && (isNew || (isUser && zones.length === 0)));
  let inUse = $derived(!!loaded && !isNew && activeIds.has(loaded.id));
  let dirty = $derived(!!loaded && snapshot() !== savedKey);

  function snapshot() {
    return JSON.stringify({ name, map: loaded ? loaded.map : '', zones });
  }

  // --- Radar --------------------------------------------------------------------
  let pack = $state(null);
  let layerIdx = $state(0);
  let radarImg = $state.raw(null);
  let canvas = $state();
  let stage = $state();
  let stageSize = $state({ w: 0, h: 0 });
  let addMode = $state(false);
  let draft = $state([]);
  let vIndex = $state(-1);
  let dragging = $state(null); // { zone, vertex }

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
  let layerList = $derived(pack && pack.transform && pack.transform.layers ? pack.transform.layers : []);
  // The radar fills the stage at its own aspect: the largest size that fits the stage's box.
  let canvasStyle = $derived.by(() => {
    const { w, h } = stageSize;
    if (!w || !h) return '';
    const s = Math.min(w / view.width, h / view.height);
    return `width:${Math.floor(view.width * s)}px;height:${Math.floor(view.height * s)}px`;
  });

  // Floors: the map's learned floor document, fetched once per map.
  let floorDoc = null;
  let floorDocMap = '';
  async function floorsFor(m) {
    if (floorDocMap !== m) {
      floorDoc = await fetchFloorPayload(m);
      floorDocMap = m;
    }
    return floorDoc;
  }

  // The selected zone's height state: the floor it stands on and its two bounds.
  let hz = $state({ candidates: [], floorZ: null, bottom: null, top: null, manual: '' });
  let heightToken = 0;
  // The selected zone (null when none), and the span of its game hull (null for a drawn outline).
  let cur = $derived(selected >= 0 && zones[selected] ? zones[selected] : null);
  let hullRange = $derived(cur && cur.planes && cur.planes.length ? hullZRange(cur.planes) : null);

  // --- Loading ------------------------------------------------------------------
  async function loadMaps() {
    const my = ++mapsGen;
    try {
      const rows = await loadMapNames();
      if (my !== mapsGen) return;
      maps = rows.map((r) => r.map);
    } catch (e) {
      if (my !== mapsGen) return;
      listError = S.zoneEditor.loadError.replace('{err}', errText(e));
    } finally {
      if (my === mapsGen) mapsLoaded = true;
    }
  }

  // Every official map's sets (the list spans all maps). Each row says whether it is in use.
  async function refreshSets() {
    setsLoading = true;
    try {
      await load.track(listZoneSets('', ''), 'sets', (list) => {
        sets = list || [];
        listError = '';
      });
    } catch (e) {
      sets = [];
      listError = S.zoneEditor.loadError.replace('{err}', errText(e));
    } finally {
      setsLoading = false;
      listReady = true;
    }
  }

  // Load the radar for the map (a fresh result only while the map is still the one shown).
  $effect(() => {
    const m = map;
    return whileCurrent((isCurrent) => {
      pack = null;
      radarImg = null;
      layerIdx = 0;
      if (!m) return;
      loadMapPack(m).then((p) => {
        if (!isCurrent()) return;
        pack = p;
      });
    });
  });

  // The radar image of the current layer.
  $effect(() => {
    const file = view.file;
    const base = pack ? pack.base : '';
    if (!pack || !file) {
      radarImg = null;
      return;
    }
    const img = new Image();
    let live = true;
    img.src = `${base}/${file}`;
    img
      .decode()
      .then(() => {
        if (live) radarImg = img;
      })
      .catch(() => {
        if (live) radarImg = null;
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

  // Open the initial set from ?set= once the list is in.
  let initialSetDone = false;
  $effect(() => {
    if (initialSetDone || setsLoading || !sets.length) return;
    initialSetDone = true;
    const want = Number(query.set || 0);
    if (want && sets.some((s) => s.id === want)) openSet(want);
  });

  // --- Opening and switching ----------------------------------------------------
  // Every switch (set, new set, copy) that would lose edits asks first.
  function guarded(label, run) {
    if (dirty) {
      guard = { label, run };
      return;
    }
    run();
  }
  function discardAndRun() {
    const g = guard;
    guard = null;
    if (g) {
      clearEditing();
      g.run();
    }
  }
  function keepEditing() {
    guard = null;
  }

  function clearEditing() {
    loaded = null;
    name = '';
    zones = [];
    selected = -1;
    vIndex = -1;
    savedKey = '';
    addMode = false;
    draft = [];
    hz = { candidates: [], floorZ: null, bottom: null, top: null, manual: '' };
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
    addMode = false;
    draft = [];
    savedKey = snapshot();
  }

  async function openSet(id) {
    if (!id) return;
    const run = async () => {
      actionError = '';
      try {
        adopt(await getZoneSet(id));
        notice = '';
        if (zones.length) await selectZone(0);
      } catch (e) {
        actionError = S.zoneEditor.actionError.replace('{err}', errText(e));
      }
    };
    guarded(String(id), run);
  }

  function pickOrigin(key) {
    origins = { ...origins, [key]: !origins[key] };
  }

  // --- Actions ------------------------------------------------------------------
  function uniqueSetName(base) {
    const taken = new Set(sets.map((s) => s.name));
    if (!taken.has(base)) return base;
    for (let n = 2; ; n++) {
      if (!taken.has(`${base} ${n}`)) return `${base} ${n}`;
    }
  }

  async function runAction(fn) {
    actionError = '';
    notice = '';
    try {
      const v = await fn();
      // Every successful zone-set write or active-set change: throw logs and heatmap overlays re-read.
      notifyZoneSetsChanged();
      return v === undefined ? true : v;
    } catch (e) {
      actionError = S.zoneEditor.actionError.replace('{err}', errText(e));
      return undefined;
    }
  }

  // New opens an unsaved user set in the panel; its map is picked in the header.
  function startNew() {
    guarded('new', () => {
      const m = mapOptions.includes(mapPick) ? mapPick : mapOptions[0] || '';
      if (!m) return;
      clearEditing();
      mapPick = m;
      loaded = { id: 0, name: '', map: m, origin: 'user', edited: false, active: false };
      name = '';
      savedKey = '';
    });
  }

  // Copy makes an editable user set from the open set (the server copy), named "Copy of …".
  async function copySet() {
    if (!loaded || isNew) return;
    const src = loaded;
    guarded('copy', async () => {
      const made = await runAction(() => copyZoneSet(src.id, uniqueSetName(S.zoneEditor.copyPrefix.replace('{name}', src.name))));
      if (made) {
        await refreshSets();
        await openSet(made.id);
      }
    });
  }

  // The map picker: a new set or a user set with no zones takes another map.
  function changeMap(m) {
    if (!mapEditable || !loaded || m === loaded.map) return;
    mapPick = m;
    loaded = { ...loaded, map: m };
    hz = { candidates: [], floorZ: null, bottom: null, top: null, manual: '' };
  }

  // Use: the map uses this set. An extracted set's use drops the map's own choice (the map falls back
  // to its extracted set); any other set is chosen for the map.
  async function useSet() {
    if (!loaded || isNew || inUse) return;
    const ok = isExtracted ? await runAction(() => clearActiveZoneSet(loaded.map)) : await runAction(() => setActiveZoneSet(loaded.map, loaded.id));
    if (ok === undefined) return;
    await refreshSets();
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
    await refreshSets();
    await openSet(cur1.id);
  }

  // Discard unsaved changes (a user set's Restore to default): back to the saved copy, or no set for a new one.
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
    await refreshSets();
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
      // A user or plugin zone is stored under its label (the name = label rule); an extracted zone
      // keeps the game's place key as its name.
      const payload = {
        id: loaded.id,
        name: nm,
        map: loaded.map,
        zones: zones.map((z) => withLabel({ name: isExtracted ? z.name : z.label, label: z.label, polygon: z.polygon, zMin: z.zMin ?? null, zMax: z.zMax ?? null, planes: z.planes, centroid: z.centroid })),
      };
      const out = await saveZoneSet(payload);
      notifyZoneSetsChanged();
      loaded = { ...loaded, id: out.id, origin: out.origin, map: out.map, edited: out.edited };
      name = out.name;
      savedKey = snapshot();
      notice = S.zoneEditor.saved;
      await refreshSets();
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

  // A drawn zone gets the default height: its lowest floor (floor + 0) up one crouch jump
  // (floor + 1 crouch jump). A zone with no floor learned near it keeps no limit and the editor says so.
  async function seedHeights(i) {
    const z = zones[i];
    if (!z) return;
    const centre = vertexMean(z.polygon);
    const doc = await floorsFor(map);
    const cands = centre ? floorLabels(floorCandidates(doc, centre, FLOOR_SEARCH_RADIUS)) : [];
    if (!cands.length || zones[i] !== z) return;
    const r = zRange(cands[0].z, { jumps: 0, crouches: 0, exact: true }, { jumps: 0, crouches: 1, exact: true });
    z.zMin = r.zMin;
    z.zMax = r.zMax;
    await selectZone(i);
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
    selectZone(i).then(() => seedHeights(i));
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
    else {
      selected = -1;
      hz = { candidates: [], floorZ: null, bottom: null, top: null, manual: '' };
    }
  }

  function touchZone(i) {
    // Edited outlines no longer match the stored hull; the server rebuilds nothing for user sets.
    const z = zones[i];
    z.planes = undefined;
    z.centroid = undefined;
  }

  // selectZone loads the zone's floor candidates (at its centre) and its heights.
  async function selectZone(i) {
    selected = i;
    vIndex = -1;
    const token = ++heightToken;
    const z = zones[i];
    if (!z) return;
    const centre = vertexMean(z.polygon);
    const doc = await floorsFor(map);
    const cands = centre ? floorLabels(floorCandidates(doc, centre, FLOOR_SEARCH_RADIUS)) : [];
    if (token !== heightToken) return;
    const floor = z.zMin != null ? nearestFloor(cands, z.zMin) : cands[0] || null;
    const floorZ = floor ? floor.z : null;
    const bounds = floorZ == null ? { bottom: null, top: null } : boundsFromZ(floorZ, z.zMin ?? null, z.zMax ?? null);
    hz = { candidates: cands, floorZ, bottom: bounds.bottom, top: bounds.top, manual: floorZ == null ? '' : String(floorZ) };
  }

  function commitHeights() {
    if (selected < 0) return;
    const z = zones[selected];
    if (hz.floorZ == null) return;
    const r = zRange(hz.floorZ, hz.bottom, hz.top);
    z.zMin = r.zMin;
    z.zMax = r.zMax;
  }

  // Choosing a floor keeps each bound's offset from it. A zone with no floor yet keeps its stored
  // heights as bounds on the new floor.
  function setFloor(zv) {
    const z = zones[selected];
    const hadFloor = hz.floorZ != null;
    hz.floorZ = zv;
    if (!hadFloor && z && (z.zMin != null || z.zMax != null)) {
      const b = boundsFromZ(zv, z.zMin ?? null, z.zMax ?? null);
      hz.bottom = b.bottom;
      hz.top = b.top;
    }
    commitHeights();
  }

  function onManualFloor(v) {
    hz.manual = v;
    const n = Number(v);
    if (v.trim() !== '' && Number.isFinite(n)) setFloor(n);
  }

  // A bound step (−/+ jump, −/+ crouch jump): a missing bound starts at the floor.
  function pressPrimitive(which, id) {
    if (readOnly || hz.floorZ == null) return;
    hz[which] = adjustBound(hz[which] || { jumps: 0, crouches: 0 }, id);
    commitHeights();
  }

  function clearBound(which) {
    if (readOnly) return;
    hz[which] = null;
    commitHeights();
  }

  // The game hull's span becomes the zone's own heights: the hull is dropped and the bounds are
  // editable from the floor the span starts at.
  function setHeightManually() {
    if (readOnly || selected < 0 || !hullRange) return;
    const z = zones[selected];
    z.zMin = Math.round(hullRange.zMin);
    z.zMax = Math.round(hullRange.zMax);
    z.planes = undefined;
    z.centroid = undefined;
    selectZone(selected);
  }

  let heightProblem = $derived(cur ? validateRange(cur.zMin ?? null, cur.zMax ?? null) : null);

  // --- Canvas -------------------------------------------------------------------
  function toWorldPoint(e) {
    const rect = canvas.getBoundingClientRect();
    const px = ((e.clientX - rect.left) * canvas.width) / rect.width;
    const py = ((e.clientY - rect.top) * canvas.height) / rect.height;
    return view.toWorld(px, py);
  }

  // Vertex pick tolerance: 8 canvas pixels, in world units.
  function tolerance() {
    return 8 * view.scale;
  }

  function onCanvasClick(e) {
    if (!addMode) return;
    const p = toWorldPoint(e);
    const last = draft[draft.length - 1];
    if (last && Math.hypot(last[0] - p.x, last[1] - p.y) < 2) return;
    draft = addVertex(draft, p);
  }

  function onCanvasDblClick(e) {
    if (!addMode) return;
    e.preventDefault();
    finishDraft();
  }

  function onCanvasDown(e) {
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
    // Pick the topmost zone under the point; a click on nothing clears the pick.
    let hit = -1;
    for (let i = zones.length - 1; i >= 0; i--) {
      if (inPoly([p.x, p.y], zones[i].polygon)) {
        hit = i;
        break;
      }
    }
    vIndex = -1;
    if (hit >= 0) selectZone(hit);
    else selected = -1;
  }

  function onCanvasMove(e) {
    if (!dragging || readOnly) return;
    const p = toWorldPoint(e);
    const z = zones[dragging.zone];
    z.polygon = moveVertex(z.polygon, dragging.vertex, p);
    touchZone(dragging.zone);
  }

  function onCanvasUp() {
    dragging = null;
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

  function onKey(e) {
    if (!addMode) return;
    const t = e.target && e.target.tagName;
    if (t === 'INPUT' || t === 'TEXTAREA') return;
    if (e.key === 'Escape') {
      e.preventDefault();
      cancelDraft();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      finishDraft();
    }
  }

  // Draw the radar (or the grid), every zone's outline and label, and the draft.
  $effect(() => {
    const c = canvas;
    const v = view;
    const img = radarImg;
    const zs = zones.map((z) => ({ name: z.label || z.name, polygon: z.polygon }));
    const sel = selected;
    const dr = draft;
    const vi = vIndex;
    const adding = addMode;
    if (!c) return;
    c.width = v.width;
    c.height = v.height;
    const ctx = c.getContext('2d');
    ctx.clearRect(0, 0, c.width, c.height);
    if (img) ctx.drawImage(img, 0, 0, c.width, c.height);
    else {
      ctx.fillStyle = '#1b1f2a';
      ctx.fillRect(0, 0, c.width, c.height);
      ctx.strokeStyle = 'rgba(120,130,150,0.18)';
      for (let g = 0; g <= c.width; g += 64) {
        ctx.beginPath();
        ctx.moveTo(g, 0);
        ctx.lineTo(g, c.height);
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(0, g);
        ctx.lineTo(c.width, g);
        ctx.stroke();
      }
    }
    const toPx = (pt) => {
      const p = v.toImage(pt[0], pt[1]);
      return [p.x, p.y];
    };
    zs.forEach((z, i) => {
      const pts = z.polygon.map(toPx);
      if (!pts.length) return;
      ctx.beginPath();
      pts.forEach(([x, y], k) => (k ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.closePath();
      ctx.fillStyle = i === sel ? 'rgba(255, 196, 64, 0.28)' : 'rgba(120, 200, 255, 0.14)';
      ctx.fill();
      ctx.lineWidth = i === sel ? 3 : 1.5;
      ctx.strokeStyle = i === sel ? 'rgba(255, 196, 64, 0.95)' : 'rgba(215, 225, 240, 0.8)';
      ctx.stroke();
      const cx = pts.reduce((a, p) => a + p[0], 0) / pts.length;
      const cy = pts.reduce((a, p) => a + p[1], 0) / pts.length;
      ctx.font = '12px sans-serif';
      ctx.fillStyle = 'rgba(245, 247, 250, 0.95)';
      ctx.textAlign = 'center';
      ctx.fillText(z.name, cx, cy);
    });
    if (sel >= 0 && zs[sel]) {
      zs[sel].polygon.map(toPx).forEach(([x, y], k) => {
        ctx.beginPath();
        ctx.arc(x, y, k === vi ? 5 : 3.5, 0, Math.PI * 2);
        ctx.fillStyle = k === vi ? '#fff' : 'rgba(255, 196, 64, 1)';
        ctx.fill();
      });
    }
    if (adding && dr.length) {
      const pts = dr.map(toPx);
      ctx.beginPath();
      pts.forEach(([x, y], k) => (k ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.strokeStyle = 'rgba(120, 255, 160, 0.95)';
      ctx.lineWidth = 2;
      ctx.stroke();
      pts.forEach(([x, y]) => {
        ctx.beginPath();
        ctx.arc(x, y, 3.5, 0, Math.PI * 2);
        ctx.fillStyle = 'rgba(120, 255, 160, 1)';
        ctx.fill();
      });
    }
  });

  // --- Keyboard and lifecycle ---------------------------------------------------
  // The maps and the sets re-read on every library change (a fresh import) and on every finished
  // CS2 extraction (the extraction writes the zone sets; it fires no library change).
  $effect(() => {
    loadMaps();
    const refresh = () => {
      libraryTick++;
      loadMaps();
    };
    const off = onLibraryChanged(refresh);
    const offAssets = onAssetsChanged(refresh);
    return () => {
      off?.();
      offAssets?.();
      mapsGen++;
    };
  });

  // Set-level dirty state also guards leaving the page.
  $effect(() => {
    const onBeforeUnload = (e) => {
      if (dirty) e.preventDefault();
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  });
</script>

<svelte:window onkeydown={onKey} />

<div class="view zs-view">
  <header class="view-header">
    <h1>{S.zoneEditor.heading}</h1>
    <p class="muted zs-head-note">{S.zoneEditor.headNote}</p>
    <div class="spacer"></div>
    <HelpButton section="zone-sets" {openDocs} />
  </header>

  {#if listError}
    <p class="error" role="alert">{listError}</p>
  {/if}
  {#if actionError}
    <p class="error" role="alert">
      {actionError}
      <button class="btn small ghost" aria-label={S.common.dismissErrorLine} title={S.common.dismissErrorLine} onclick={() => (actionError = '')}><span class="codicon codicon-close" aria-hidden="true"></span></button>
    </p>
  {/if}
  {#if guard}
    <div class="zs-guard" role="alertdialog" aria-label={S.zoneEditor.discardTitle}>
      <span>{S.zoneEditor.discardMessage.replace('{name}', name || '')}</span>
      <button class="btn small danger" onclick={discardAndRun}>{S.zoneEditor.discardLabel}</button>
      <button class="btn small" onclick={keepEditing}>{S.zoneEditor.keepEditing}</button>
    </div>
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
              <div class="bld-filter-group" role="group" aria-label={S.zoneEditor.mapLabel}>
                <span class="filt-lab">{S.zoneEditor.mapLabel}</span>
                {#each setMapNames as m (m)}
                  <label class="filt-check"><input type="checkbox" checked={!hiddenMaps.includes(m)} onchange={() => toggleMap(m)} /> {m}</label>
                {:else}
                  <span class="muted">{S.zoneEditor.noSets}</span>
                {/each}
              </div>
              <div class="bld-filter-group" role="group" aria-label={S.zoneEditor.originGroup}>
                <span class="filt-lab">{S.zoneEditor.originGroup}</span>
                <label class="filt-check"><input type="checkbox" checked={origins.extracted} onchange={() => pickOrigin('extracted')} /> {S.zoneEditor.originExtracted}</label>
                <label class="filt-check"><input type="checkbox" checked={origins.user} onchange={() => pickOrigin('user')} /> {S.zoneEditor.originUser}</label>
                <label class="filt-check"><input type="checkbox" checked={origins.plugin} onchange={() => pickOrigin('plugin')} /> {S.zoneEditor.originPlugin}</label>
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
                <button class="zs-row" class:on={s.id === loaded?.id} aria-current={s.id === loaded?.id ? 'true' : undefined} onclick={() => openSet(s.id)}>
                  <span class="zs-row-main">
                    {#if logo}<img src={logo} alt="" class="zs-map-logo" />{/if}
                    <span class="zs-row-name">{s.name}</span>
                    <span class="muted zs-row-map">{s.map}</span>
                  </span>
                  <span class="zs-chips">
                    {#if s.active}<Chip tone="accent" title={S.zoneEditor.chipInUseTitle}>{S.zoneEditor.chipInUse}</Chip>{/if}
                    {#if s.edited}<Chip title={S.zoneEditor.chipEditedTitle}>{S.zoneEditor.chipEdited}</Chip>{/if}
                    <Chip>{s.origin === 'user' ? S.zoneEditor.chipYours : s.origin === 'plugin' ? S.zoneEditor.originPlugin : S.zoneEditor.originExtracted}</Chip>
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </LoadBox>
    </section>

    <div class="bld-right" use:fillHeight>
      <section class="panel bld-editor zs-card">
        {#if !loaded}
          <p class="muted">{mapOptions.length ? S.zoneEditor.pickSet : S.zoneEditor.noMaps}</p>
        {:else}
          <div class="row-between">
            <h2>{isNew ? S.zoneEditor.newHeading : S.zoneEditor.editHeading}</h2>
            <div class="toolbar">
              {#if !isNew}
                <button class="btn small" onclick={copySet} title={S.zoneEditor.copyTitle}>{S.zoneEditor.copy}</button>
              {/if}
              {#if readOnly}
                <Chip tone="accent" title={S.zoneEditor.readOnlyNote}>{S.common.chipReadOnly}</Chip>
              {:else if !isNew}
                <Chip tone="accent">{isUser ? S.zoneEditor.chipYours : S.zoneEditor.originExtracted}</Chip>
              {/if}
              {#if inUse}<Chip tone="accent" title={S.zoneEditor.chipInUseTitle}>{S.zoneEditor.chipInUse}</Chip>{/if}
              {#if loaded.edited}<Chip title={S.zoneEditor.chipEditedTitle}>{S.zoneEditor.chipEdited}</Chip>{/if}
              {#if dirty}<Chip>{S.zoneEditor.unsavedNote}</Chip>{/if}
            </div>
          </div>
          <div class="zs-head-fields">
            <label class="zs-field zs-grow">
              <span class="muted">{S.zoneEditor.nameFieldLabel}</span>
              <input class="input" type="text" bind:value={name} readonly={nameLocked} placeholder={S.zoneEditor.nameFieldPlaceholder} />
            </label>
            <label class="zs-field">
              <span class="muted">{S.zoneEditor.mapLabel}</span>
              {#if mapEditable}
                <select class="input" value={loaded.map} onchange={(e) => changeMap(e.currentTarget.value)}>
                  {#each mapOptions as m (m)}
                    <option value={m}>{m}</option>
                  {/each}
                </select>
              {:else}
                <input class="input" type="text" value={loaded.map} readonly />
              {/if}
            </label>
          </div>
          {#if readOnly}
            <p class="muted">{S.zoneEditor.readOnlyNote}</p>
          {/if}
          {#if notice && !dirty}<p class="muted" role="status">{notice}</p>{/if}

          {#if !pack && loaded.map}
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
                ondblclick={onCanvasDblClick}
                onpointerdown={onCanvasDown}
                onpointermove={onCanvasMove}
                onpointerup={onCanvasUp}
                onpointercancel={onCanvasUp}
              ></canvas>
            </div>

            <div class="zs-side">
              {#if addMode}
                <p class="zs-draw-hint">{S.zoneEditor.drawHint} <button class="btn small" onclick={finishDraft} disabled={!canClose(draft)}>{S.zoneEditor.drawing}</button> <button class="btn small ghost" onclick={cancelDraft}>{S.zoneEditor.nameCancel}</button></p>
              {/if}

              <label class="zs-field">
                <span class="muted">{S.zoneEditor.fieldLabel}</span>
                <input
                  type="text"
                  disabled={readOnly || !cur}
                  value={cur ? cur.label : ''}
                  oninput={(e) => cur && (cur.label = e.currentTarget.value)}
                  placeholder={S.zoneEditor.labelPlaceholder}
                />
              </label>

              <div class="zs-zones">
                <div class="zs-zones-head">
                  <h3>{S.zoneEditor.zonesHeading}</h3>
                  {#if !readOnly}
                    <button class="btn small" onclick={newZone} disabled={addMode}><span class="codicon codicon-add" aria-hidden="true"></span> {S.zoneEditor.addZone}</button>
                  {/if}
                </div>
                {#if !zones.length}
                  <p class="muted">{S.zoneEditor.noZones}</p>
                {:else}
                  <ul class="bld-rows zs-rows zs-zone-scroll">
                    {#each zones as z, i (i)}
                      <li>
                        <button class="zs-row" class:on={i === selected} onclick={() => selectZone(i)}>
                          <span class="zs-row-name">{z.label || z.name}</span>
                          <span class="muted">{fill(S.zoneEditor.cornerCount, { n: z.polygon.length })}</span>
                        </button>
                      </li>
                    {/each}
                  </ul>
                {/if}
              </div>

              {#if !readOnly}
                <div class="zs-row-actions">
                  <button class="btn small danger" onclick={removeZone} disabled={!cur} title={S.zoneEditor.deleteZone} aria-label={S.zoneEditor.deleteZone}><span class="codicon codicon-trash" aria-hidden="true"></span> {S.zoneEditor.zoneButton}</button>
                  <button class="btn small danger" onclick={deleteCorner} disabled={vIndex < 0} title={S.zoneEditor.deleteCorner} aria-label={S.zoneEditor.deleteCorner}><span class="codicon codicon-trash" aria-hidden="true"></span> {S.zoneEditor.cornerButton}</button>
                </div>
              {/if}

              {#if cur}
                <section class="zs-height" aria-labelledby="zs-height-head">
                  <h3 id="zs-height-head">{S.zoneEditor.heightHeading}</h3>
                  {#if hullRange}
                    <p class="zs-height-line">{fill(S.zoneEditor.heightGame, { lo: Math.round(hullRange.zMin), hi: Math.round(hullRange.zMax) })}</p>
                    {#if !readOnly}
                      <button class="btn small" onclick={setHeightManually}>{S.zoneEditor.heightManual}</button>
                    {/if}
                  {:else}
                    {#if hz.candidates.length}
                      <label class="zs-field">
                        <span class="muted">{S.zoneEditor.floorLabel}</span>
                        <select disabled={readOnly} value={hz.floorZ == null ? '' : String(hz.floorZ)} onchange={(e) => setFloor(Number(e.currentTarget.value))}>
                          {#each hz.candidates as c (c.z)}
                            <option value={String(c.z)}>{c.label}</option>
                          {/each}
                        </select>
                      </label>
                    {:else}
                      <label class="zs-field">
                        <span class="muted">{S.zoneEditor.floorManual}</span>
                        <input type="text" inputmode="decimal" disabled={readOnly} value={hz.manual} oninput={(e) => onManualFloor(e.currentTarget.value)} />
                        <span class="muted">{S.zoneEditor.floorNone}</span>
                      </label>
                    {/if}
                    {#if hz.floorZ != null}
                      {#each [['bottom', S.zoneEditor.bottomLabel], ['top', S.zoneEditor.topLabel]] as [which, label] (which)}
                        <div class="zs-bound">
                          <span class="zs-bound-words"><strong>{label}:</strong> {hz[which] ? `${describeBound(hz[which])} (z ≈ ${Math.round(hz.floorZ + boundOffset(hz[which]))})` : S.zoneEditor.noLimitBound}</span>
                          {#if !readOnly}
                            <span class="zs-prims">
                              <button class="btn small" onclick={() => pressPrimitive(which, 'jump-down')} title={S.zoneEditor.primJumpDown} aria-label={S.zoneEditor.primJumpDown}>{S.zoneEditor.btnJumpDown}</button>
                              <button class="btn small" onclick={() => pressPrimitive(which, 'jump-up')} title={S.zoneEditor.primJumpUp} aria-label={S.zoneEditor.primJumpUp}>{S.zoneEditor.btnJumpUp}</button>
                              <button class="btn small" onclick={() => pressPrimitive(which, 'crouch-down')} title={S.zoneEditor.primCrouchDown} aria-label={S.zoneEditor.primCrouchDown}>{S.zoneEditor.btnCrouchDown}</button>
                              <button class="btn small" onclick={() => pressPrimitive(which, 'crouch-up')} title={S.zoneEditor.primCrouchUp} aria-label={S.zoneEditor.primCrouchUp}>{S.zoneEditor.btnCrouchUp}</button>
                              {#if hz[which]}
                                <button class="btn small ghost" onclick={() => clearBound(which)} title={S.zoneEditor.clearBound} aria-label={S.zoneEditor.clearBound}><span class="codicon codicon-close" aria-hidden="true"></span></button>
                              {/if}
                            </span>
                          {/if}
                        </div>
                      {/each}
                    {/if}
                    {#if heightProblem}
                      <p class="error">{S.zoneEditor.problemTopBelowBottom}</p>
                    {/if}
                  {/if}
                  <p class="muted zs-help">{S.zoneEditor.heightNote}</p>
                </section>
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
              {#if isExtracted && loaded.edited}
                <button class="btn" onclick={restoreEdit} disabled={dirty} title={S.zoneEditor.restoreTitle}>{S.zoneEditor.restoreDefault}</button>
              {:else if isUser && dirty}
                <button class="btn" onclick={discardEdits} title={S.zoneEditor.discardTitle}>{S.zoneEditor.restoreDefault}</button>
              {/if}
            </span>
            <span class="bld-valid">
              {#if problem}<span class="error" title={S.zoneEditor[`problem${problem.key[0].toUpperCase()}${problem.key.slice(1)}`]}>{S.zoneEditor[`problem${problem.key[0].toUpperCase()}${problem.key.slice(1)}`]}</span>{/if}
            </span>
            {#if !readOnly}
              <span class="toolbar">
                <button class="btn primary" onclick={save} disabled={!dirty || saving || !!problem || !name.trim()}>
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
  /* The builders' grid, list column and right column (style-m3a.css .bld-grid / .bld-right); the editor
     card fills the column (fillHeight): its header, then the body (radar left, side column right) takes
     the rest, and the footer sits at the bottom. */
  .zs-map-logo {
    width: 18px;
    height: 18px;
    flex: none;
  }
  .zs-row-main {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .zs-row-map {
    font-size: 11px;
    white-space: nowrap;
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
  /* The radar takes the body's width and height; the canvas is sized to it (ResizeObserver). */
  .zs-stage {
    flex: 1 1 0;
    min-width: 0;
    min-height: 260px;
    position: relative;
    display: flex;
    align-items: flex-start;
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
  /* The side column: the label, the zones list (the scroller), the two delete buttons, the height group. */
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
  .zs-layers,
  .zs-prims {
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
  .zs-row {
    width: 100%;
    display: flex;
    justify-content: space-between;
    gap: 6px;
    align-items: center;
    text-align: left;
  }
  .zs-row.on {
    outline: 1px solid var(--accent, #ffc440);
  }
  .zs-row-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .zs-chips {
    display: flex;
    gap: 4px;
  }
  .zs-zone-scroll {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
  }
  .zs-height {
    display: flex;
    flex-direction: column;
    gap: 6px;
    border-top: 1px solid var(--border, rgba(128, 128, 128, 0.3));
    padding-top: 8px;
  }
  .zs-height h3 {
    margin: 0;
  }
  .zs-height-line {
    margin: 0;
    font-variant-numeric: tabular-nums;
  }
  .zs-bound {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .zs-bound-words {
    font-variant-numeric: tabular-nums;
  }
  .zs-help {
    margin: 0;
    font-size: 12px;
  }
  .zs-guard {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    padding: 8px 10px;
    border: 1px solid #e0a040;
    border-radius: 6px;
  }
</style>
