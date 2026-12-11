<script>
  import * as S from '../strings/index.js';
  import { DASH, fmt1, fmtInt } from '../fmt.js';
  import { heatKindLabel, heatRegionTakesBBox } from '../heatkinds.js';
  import { HEAT_STOPS, HEAT_STOPS_CB, DEATH_STOPS, rampCss, signedRampCss } from '../heatramp.js';
  import { colorblindOn } from '../chartcolors.svelte.js';
  import { isCounted, roundScoreLabel } from '../rounds.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import { whileCurrent } from '../current.js';
  import { errText, getCareerHeatmapEvents, getMapHeatmapEvents, onAssetsChanged } from '../services.js';
  import HeatEventsPreview from './HeatEventsPreview.svelte';
  import { fitRadar } from '../fitradar.js';
  import { loadMapPack } from './mapxform.js';
import { subscribeActiveZones, zoneEpoch } from '../activezones.svelte.js';
  import { untrack } from 'svelte';
  import { zoneOutlines } from './zonefootprint.js';
  import ErrorBanner from './ErrorBanner.svelte';
  import HeatmapLayer from './HeatmapLayer.svelte';
  import { KIND_GROUPS, heatDefaults, filterKey, teamIdsFor, fetchFilter, regionFilter } from '../heatmapshared.js';

  // The heatmap card: the controls, the radar (HeatmapLayer, zone outlines), the
  // legend and the region drill. It holds NO match-bound logic: the host passes the
  // match's map, roster and rounds in, and the raster comes from
  // `generate(kind, filter)` (a grid promise). The drill hands its applied bbox,
  // value, source and arrival filter to `onRegion`; the host decides the navigation.
  //
  //   spectra       the frame's service handle (track, saveCanvasPNG, report)
  //   map           the match's map name ('' = unknown)
  //   registryKey   the viewstate key the controls and the raster restore under
  //   players       the picker's humans; roster the whole scoreboard (team membership)
  //   rounds        the match's rounds; teamLabels the team names the selector shows
  //   loaded        the host's match read has landed (the pack note waits for it)
  //   generate      (kind, filter) => grid promise
  //   onRegion      (bbox, value, source, filter) => void, optional (the Match card: the replay)
  //   listScope     the scope a drag or click lists the events of, optional (Profile and Maps: a popup
  //                 table, no navigation). {kind:'career', steamId, window, map, side} or {kind:'map', map}
  //   showMap       the radar, the floor selector, the zone outlines and the pack note
  //   showTeam      the team selector; showPlayer the player selector
  //   kindGroups    the kind selector's groups (default: every kind; the Profile
  //                 career raster passes only the kinds its Go entry point takes)
  //   defaultKind   the kind a card starts on when it has no record
  //   extraControls a snippet rendered as the first field of the control group (the
  //                 Profile Positioning map select, T53); absent on the Match card
  //   showRoundRange the "rounds from" / "rounds to" selects (default true: the Match card);
  //                 false hides them, and the raster is drawn over every round
  //   reserveRadar  true: with no map shown, an empty radar frame keeps the radar's
  //                 final size (its aspect), so the layout does not jump when a map
  //                 is picked (the Profile Positioning card, T54), and Generate
  //                 waits — a career raster needs a map, so it stays disabled
  let {
    spectra,
    map = '',
    registryKey,
    players = [],
    roster = [],
    rounds = [],
    // The match's side switches: the round pickers' scorelines are by team (lib/rounds.js scoreThrough).
    sideSwitches = 0,
    teamLabels,
    loaded = true,
    generate,
    onRegion,
    listScope = null,
    showMap = false,
    showTeam = true,
    showPlayer = true,
    kindGroups = KIND_GROUPS,
    defaultKind = 'presence',
    extraControls = null,
    reserveRadar = false,
    showRoundRange = true,
  } = $props();

  // View-local controls AND the generated raster restore per registry key (the
  // host's key carries the match id, so match A's raster never seeds match B). The
  // record holds controls + grid + gridLayer + lastKey + gen TOGETHER, so a restored
  // raster is consistent with the controls it was fetched under and still knows the
  // population it depicts (gen — the region drill's source while the raster is
  // stale). Loading, error, region notes and pack data stay transient.
  const heatKey = $derived(registryKey);
  // Deliberate ONE-TIME init capture (Svelte's state_referenced_locally fix): the
  // combined reseed/write-through $effect below owns every later key change.
  const cardDefaults = () => ({ ...heatDefaults(), kind: defaultKind });
  const heatInit = () => ({ ...seed(registryKey, cardDefaults()), key: registryKey });
  const heatSeed = heatInit();

  let kind = $state(heatSeed.kind);
  let player = $state(heatSeed.player); // steamId, '' = all
  let team = $state(heatSeed.team); // '' | ct | t — SIDE at the round (the selector's label says Side; the generate payload's wire key stays `team`)
  // '' | ct | t — the TEAM filter, keyed by FINAL side (the teams table and
  // roster). Unlike `team` (side at round) it selects the same players on
  // either side of the halftime switch: the fetch sends their steamIds.
  let finalTeam = $state(heatSeed.finalTeam);
  let roundFrom = $state(heatSeed.roundFrom); // <0 = all
  let roundTo = $state(heatSeed.roundTo); // <0 = all

  let grid = $state(heatSeed.grid);
  // `gen` — the generating settings of the raster on screen: kind + the
  // player/side/round controls the fetch actually sent, captured with the
  // payload in runGenerate(). The region drill composes EVERY arrival key
  // from it (owner ruling: "query what's displayed"), so a stale raster
  // under changed live controls still opens the population it depicts.
  let gen = $state(heatSeed.gen);
  // The region list popup (listScope): the box's events, fetched on a drag or click.
  let listOpen = $state(false);
  let listLoading = $state(false);
  let listError = $state('');
  let listResult = $state(null);
  let listKindNow = $state('');
  // The single source the drill reads: the generating settings when a
  // raster produced them, else the live controls — the fallback is only
  // reachable with no raster at all (HeatmapLayer needs a grid to emit a
  // region), so it never becomes a second source of truth.
  const src = $derived(gen || { kind, player, team, roundFrom, roundTo });
  // Layer (floor) selector: `layer` is the LIVE selection — the radar
  // image switches with it immediately — while `gridLayer` is the layer
  // the displayed raster was FETCHED for. HeatmapLayer draws the raster
  // only while the two indices agree (owner decision: hybrid timing), so
  // a floor switch CLEARS the overlay until Regenerate refetches it.
  let layer = $state(heatSeed.layer);
  let gridLayer = $state(heatSeed.gridLayer);
  // Zone outlines over the radar (MA-01): a viewing control only, never part
  // of the fetch; it draws outlines and names only, no statistic. Missing zone geometry is stated by zoneNote below.
  let showZones = $state(true);
  let pack = $state(null);
  let packTried = $state(false); // pack load attempt finished (ok or failed)
  // Bumped ONLY by the assets (extraction) listener: the pack files (meta.json,
  // the radar image, the transform) are written by the in-app CS2 extractor and
  // announced through onAssetsChanged, so that is the one event that can create
  // a pack (both meta.json sources 404 before it) or move its transform, radar
  // size or layers. A card opened while "Read CS2 data" was still running used
  // to keep whatever it had loaded then — the pre-promote meta.json or the 404
  // behind the "map not found" note — for the rest of the visit, while the
  // active-zone labels beside it refreshed normally. The pack effect below
  // reads the tick, so one bounded meta.json round follows per announcement.
  let packTick = $state(0);
  $effect(() => {
    const off = onAssetsChanged(() => packTick++);
    return () => off?.();
  });
  // The map's ACTIVE zone set as zone meta (subscribeActiveZones): the zones come from the set, never the pack.
  let zoneMeta = $state(null);
  const zoneInfo = $derived(zoneOutlines(zoneMeta));
  // The kills ramp the canvas and the legend both draw: the colorblind ramp in the mode.
  const cb = $derived(colorblindOn());
  const killsRamp = $derived(cb ? HEAT_STOPS_CB : HEAT_STOPS);
  const zoneNote = $derived.by(() => {
    if (!showZones || !zoneMeta) return '';
    if (zoneInfo.status === 'reextract') return S.fill(S.heatmaps.zonesReextract, { map });
    if (zoneInfo.status === 'missing') return S.fill(S.heatmaps.zonesMissing, { map });
    return '';
  });
  // V8e — the floating Save needs the composite canvas (radar + overlay,
  // exactly what HeatmapLayer's draw() paints). That canvas is private to
  // the layer; it reaches this view only through the explicit onCanvas
  // bridge (a callback handle), handed over on mount and withdrawn (null)
  // on teardown. Never seeded/remembered: a live element handle.
  let heatCanvas = $state(null);
  // Stable identity (a const, never an inline arrow in the markup): the
  // layer's onCanvas effect reads the prop, so a fresh function every
  // parent render would re-fire it on every render.
  const onHeatCanvas = (c) => {
    heatCanvas = c;
  };
  let loading = $state(false);
  let error = $state('');
  let regionNote = $state('');
  // The note's chip wording is decided WITH the note (onRegion): a drill
  // that carried its bbox says so, a bbox-less kind's click says the
  // region was NOT applied — and that one never navigates (the gate in
  // onRegionClick, mirroring the affordance HeatmapLayer hides).
  let regionChip = $state(S.heatmaps.regionFiltered);

  let navTimer = null;

  $effect(() =>
    whileCurrent((isCurrent) => {
      const m = showMap ? map : '';
      void packTick;
      if (!m) {
        pack = null;
        return;
      }
      packTried = false;
      loadMapPack(m).then((p) => {
        if (isCurrent()) {
          pack = p;
          packTried = true;
          // Never keep a floor index the pack does not have — but only
          // clamp OUT-OF-RANGE values (a record restored from a pack with
          // more panels than this one — viewstate): a restored index in
          // range is this match's own and must survive the load. Index 0
          // stays the canonical default (layers.js "default first").
          const ls = p && p.transform && Array.isArray(p.transform.layers) ? p.transform.layers : [];
          if (ls.length && layer >= ls.length) layer = 0;
        }
      });
    }),
  );

  $effect(() => {
    const m = showMap ? map : '';
    zoneMeta = null;
    // The epoch this subscription STARTS at, read UNTRACKED: tracking it here would re-run
    // this effect on every change, and a re-subscription's own first delivery finds zoneMeta
    // reset to null — the guard would then see no change and the open list would keep the
    // retired labels. Held outside the effect, the epoch is what tells a change apart from
    // the subscription's own first delivery even when THAT delivery failed (zoneMeta stayed
    // null), which the zoneMeta guard alone cannot see.
    const atSub = untrack(zoneEpoch);
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      // The heat-events rows carry their stored zone labels (Go's fillHeatEventZones
      // stamps them from event_zones ON READ — the refetch below and that re-link are
      // one rule with two halves: without the refetch an open popup keeps the old
      // labels, without the re-link the refetch re-reads the same stale ones), so a zone
      // set that changed WHILE this card is mounted must re-run an open list: listResult
      // is this component's state, and the spectra:zone-sets-changed flush of the read
      // cache alone only serves the NEXT read. Re-runs on a change over an already-held
      // set (zoneMeta) and on ANY change since this subscription began (the epoch — a
      // failed first delivery leaves zoneMeta null, and a re-subscription after a map
      // change resets it, so the epoch alone tells the two apart); the subscription's own
      // first delivery with no change re-runs nothing.
      const changed = zoneMeta !== null || zoneEpoch() !== atSub;
      zoneMeta = meta;
      if (changed && listOpen && listBox && listScope) fetchList(listKindNow, listOffset);
    });
  });

  $effect(() => () => {
    if (navTimer) clearTimeout(navTimer);
  });

  const packNote = $derived.by(() => {
    if (!loaded) return '';
    if (!map) return S.heatmaps.noMapName;
    if (!pack) return packTried ? S.fill(S.heatmaps.mapNotFound, { map }) : S.heatmaps.loadingMapPack;
    if (!pack.transform) return S.fill(S.heatmaps.mapNoTransform, { map });
    if (!pack.meta.radar) return S.fill(S.heatmaps.mapNoRadar, { map });
    return '';
  });

  // The pack's radar panels — makeTransform's ONE pack→layers reader
  // (lib/components/mapxform.js): default first, each with its world-Z
  // band (zMin/zMax) and image file. Absent = single-floor pack.
  const layers = $derived(
    pack && pack.transform && Array.isArray(pack.transform.layers) ? pack.transform.layers : [],
  );
  // The selector shows only for a genuinely multi-floor pack. Deliberately
  // NO "All floors" option: one raster cannot be split — an unfiltered
  // raster painted on one floor's radar would show cross-floor samples at
  // the wrong XY.
  const showLayers = $derived(layers.length >= 2);

  // The radar's ASPECT (width ÷ height) for the height cap in
  // public/style-m3a.css (.heat-canvas-wrap): bounding the wrap's width by
  // (viewport − chrome) × aspect bounds the canvas's HEIGHT. It mirrors
  // HeatmapLayer's image-space W/H — the live floor's panel when the pack
  // declares layers, else the pack transform — and for the no-pack case the
  // plain-grid fallback (the heatmap's world bounds, the square 1024² default
  // with no grid). That last branch is floored at 1: an over-guessed aspect
  // would let a portrait canvas overrun the budget and scroll again.
  const heatAspect = $derived.by(() => {
    const t = pack && pack.transform ? pack.transform : null;
    const l = t && Array.isArray(t.layers) ? t.layers[layer] : null;
    const w = (l && l.width) || (t && t.width) || 0;
    const h = (l && l.height) || (t && t.height) || 0;
    if (w > 0 && h > 0) return Math.round((w / h) * 1000) / 1000;
    const spanX = grid && grid.w ? Math.max(1, grid.maxX - grid.minX) : 1024;
    const spanY = grid && grid.h ? Math.max(1, grid.maxY - grid.minY) : 1024;
    return Math.round(Math.min(1, spanX / spanY) * 1000) / 1000;
  });

  // Legend labels must describe the data on screen, not the pending
  // controls (fetch is on-demand, so the two can diverge). presence's
  // unit says "live play" because it IS the live-play population now:
  // the raster skips every frame inside a round's freeze window.
  const unitKind = $derived(grid && grid.kind ? grid.kind : kind);
  const unit = $derived(
    unitKind === 'presence'
      ? S.heatmaps.timeWeighted
      : unitKind === 'kd'
        ? S.heatmaps.killsMinusDeaths
        : S.heatmaps.unitCount,
  );
  const maxLabel = $derived(grid ? (unitKind === 'presence' ? fmt1(grid.max) : fmtInt(grid.max)) : DASH);

  let lastKey = $state(heatSeed.lastKey);
  // The layer is part of the key: switching floors changes the band the
  // NEXT raster is fetched with, so the pending raster is stale until
  // Regenerate — the same dirty/stale gate as kind and the other controls.
  // On top of the banner, a floor mismatch HIDES the raster outright
  // (HeatmapLayer's `layer === gridLayer` gate).
  const dirty = $derived(!!grid && lastKey !== filterKey(kind, player, team, finalTeam, roundFrom, roundTo, layer));

  // The ONE status line, rendered in the float slot (.heat-stale-float) instead of in
  // the flow above the card: a note in flow adds a line (and the view's flex gap),
  // which the fitRadar observer answers with a full re-measure of the radar a frame
  // later — the flash. Absolute over the radar, the same spot the stale note already
  // used, the line takes no flow height, so nothing reflows when it appears or clears.
  // Exactly one message at a time, so it never needs to wrap (nowrap keeps the float to
  // one line); priority is the stale line FIRST, then the pack note (it blocks the
  // radar), the zone note and the region note — the stale line leads because the other
  // three are states that stay up until the data changes, so under them it would never
  // be seen, and it is the one line that tells the user the raster on screen no longer
  // matches the controls. ErrorBanner stays in flow: it is dismissible and only ever
  // carries a real failure, never a transition.
  const statusNote = $derived.by(() => {
    if (dirty) return { cls: 'heat-stale muted heat-stale-float', text: S.heatmaps.controlsChanged };
    if (showMap && packNote) return { cls: 'note-amber heat-stale-float', text: packNote };
    if (showMap && zoneNote) return { cls: 'muted heat-stale-float', text: zoneNote };
    if (regionNote) return { cls: 'heat-region-note heat-stale-float', text: regionNote, chip: regionChip };
    return null;
  });

  // Combined re-seed + write-through (viewstate.svelte.js): the host's
  // {#if} chain reuses this component when only the key changes (no remount),
  // so on a key change the record for the NEW key is applied (fresh defaults
  // when it has none) and nothing is written. While the key is unchanged
  // every control/raster change writes through.
  let heatLastKey = heatSeed.key;
  $effect(() => {
    const k = heatKey;
    if (k !== heatLastKey) {
      // Another match without a remount: apply its record (defaults
      // when it has none) and do not write — the entry keeps exactly
      // what was applied, so the old match's raster/controls can never
      // land under the new key.
      heatLastKey = k;
      const s = seed(k, cardDefaults());
      kind = s.kind;
      player = s.player;
      team = s.team;
      finalTeam = s.finalTeam;
      roundFrom = s.roundFrom;
      roundTo = s.roundTo;
      layer = s.layer;
      grid = s.grid;
      gridLayer = s.gridLayer;
      lastKey = s.lastKey;
      gen = s.gen;
      return;
    }
    remember(k, { kind, player, team, finalTeam, roundFrom, roundTo, layer, grid, gridLayer, lastKey, gen });
  });

  // The heavy fetch fires only on Generate — never on control changes.
  // A reserved-radar card with no map picked has nothing to raster, so its
  // Generate waits (the Profile card's own map control is the first field).
  // The generate run goes through spectra.track, which now only passes the promise on: the card's own
  // Generate state shows the run, and the frame body is not held.
  const waitsForMap = $derived(reserveRadar && !map);
  function generateClick() {
    if (waitsForMap) return;
    return spectra.track(runGenerate());
  }

  async function runGenerate() {
    if (roundFrom >= 0 && roundTo >= 0 && roundFrom > roundTo) {
      error = S.heatmaps.roundRangeError;
      return;
    }
    loading = true;
    error = '';
    regionNote = '';
    regionChip = S.heatmaps.regionFiltered;
    // The fetch is FOR the layer selected right now: the band it sends and
    // the gridLayer it records must be that one index, even if the radar
    // is flipped to another floor while the call is in flight.
    const sel = layer;
    const l = layers[sel];
    // The generating settings, captured WITH the payload below (the same
    // live values the fetch sends) so `gen` always describes exactly the
    // raster that lands. The team filter's population: every roster row
    // (bots too) on the chosen FINAL side. Absent when no team is picked.
    const teamIds = teamIdsFor(roster, finalTeam);
    // steamIds rides the generating snapshot too: the region drill reads
    // the SAME team population the raster was fetched for.
    const genSel = { kind, player, team, roundFrom, roundTo, steamIds: teamIds };
    try {
      // The pack's own z band for the selected floor (see fetchFilter).
      const filter = fetchFilter({ roundFrom, roundTo, player, team, steamIds: teamIds }, l, sel);
      grid = await generate(kind, filter);
      gridLayer = sel;
      lastKey = filterKey(kind, player, team, finalTeam, roundFrom, roundTo, sel);
      // …and the population that fetch selected travels WITH the raster
      // (the record keeps grid/gridLayer/lastKey/gen together).
      gen = genSel;
    } catch (e) {
      grid = null;
      gen = null; // no raster → no generating settings (never a stale pair)
      error = errText(e);
    } finally {
      loading = false;
    }
  }

  // The list read's filter: the generating snapshot in fetchFilter's shape (the layer band of
  // the raster that is drawn), so the list and the raster select the same population.
  function listFilter() {
    const band = layers[gridLayer] || null;
    return fetchFilter({ roundFrom: src.roundFrom, roundTo: src.roundTo, player: src.player, team: src.team, steamIds: src.steamIds }, band, gridLayer);
  }

  // listSeq drops a superseded read: a second drag (or page turn) before the
  // first list lands shows only the latest. The list is PAGED: LIST_PAGE_SIZE
  // rows per read at an offset into the same ordered selection, so the popup
  // reaches every row of the box (each backend read is capped).
  const LIST_PAGE_SIZE = 50;
  let listSeq = 0;
  let listBox = $state(null);
  let listOffset = $state(0);

  // openList starts a fresh selection at its first page; listPage turns the
  // page of the list already open (same box and kind, offset by a page) — the
  // controls render in the popup's chips row.
  function openList(box, kindNow) {
    listBox = box;
    return fetchList(kindNow, 0);
  }

  function listPage(delta) {
    if (!listBox) return;
    const next = listOffset + delta * LIST_PAGE_SIZE;
    if (next < 0) return;
    if (listResult && next >= listResult.total) return;
    return fetchList(listKindNow, next);
  }

  async function fetchList(kindNow, offset) {
    const seq = ++listSeq;
    const box = listBox;
    listOpen = true;
    listKindNow = kindNow;
    listOffset = offset;
    listLoading = true;
    listError = '';
    listResult = null;
    const filter = listFilter();
    try {
      const rows =
        listScope.kind === 'career'
          ? await getCareerHeatmapEvents(listScope.steamId, listScope.window, listScope.map, listScope.side, kindNow, filter, box, LIST_PAGE_SIZE, offset)
          : await getMapHeatmapEvents(listScope.map, filter.team || 'all', kindNow, filter, box, LIST_PAGE_SIZE, offset);
      if (seq === listSeq) listResult = rows;
    } catch (e) {
      if (seq === listSeq) listError = errText(e);
    } finally {
      if (seq === listSeq) listLoading = false;
    }
  }

  // Clear: drop the generated raster and its generating settings, back to the
  // pre-generate state (the controls stay as they are; no fetch).
  function clearRaster() {
    grid = null;
    gen = null;
    gridLayer = 0;
    lastKey = '';
    error = '';
    regionNote = '';
  }

  // V8e — Save the raster on screen: the composite canvas (radar +
  // overlay, exactly what HeatmapLayer's draw() painted — handed up
  // through the onCanvas bridge) goes through spectra.saveCanvasPNG. A
  // cancelled dialog resolves "" and stays silent; a genuine failure lands
  // in the dismissible error alert above.
  async function saveRaster() {
    if (!heatCanvas) return;
    try {
      await spectra.saveCanvasPNG(heatCanvas, heatRasterName());
    } catch (e) {
      error = errText(e);
    }
  }

  // The default filename the save dialog opens on: the map (or "map" when
  // the match's map is unknown) + today's date.
  function heatRasterName() {
    const d = new Date();
    const stamp = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    return `heatmap-${map || 'map'}-${stamp}.png`;
  }

  // Region drill: the gesture's bbox (a 'cell' BBOX is the clicked cell,
  // expanded by grid.pad before it is queried; a 'drag' BBOX is the drawn
  // box, never padded) plus the arrival filter composed from the raster's
  // generating settings `src` (regionFilter, heatmapshared.js). The note
  // renders first so the effect of the drill is visible before the route
  // switch; the host's onRegion performs the navigation after 400ms.
  // A kind that takes NO bbox (heatRegionTakesBBox — presence, and any future
  // bbox-less kind) does not navigate: the gate reads the predicate, never a
  // kind name — HeatmapLayer hides the click affordance for the SAME predicate.
  function onRegionClick(bbox, value, source) {
    const carries = heatRegionTakesBBox(src.kind);
    if (!carries) {
      regionChip = S.heatmaps.regionNotApplied;
      regionNote = S.fill(S.heatmaps.noEventRows, { kind: src.kind });
      return;
    }
    const { filter, pad } = regionFilter(src, value, source, grid);
    const applied = {
      minX: bbox.minX - pad,
      minY: bbox.minY - pad,
      maxX: bbox.maxX + pad,
      maxY: bbox.maxY + pad,
    };
    if (listScope) {
      // The list popup reads the SAME population the raster was generated from (the
      // generating snapshot, fetchFilter's shape with the layer's band), never the arrival filter.
      openList(applied, src.kind);
      return;
    }
    regionChip = S.heatmaps.regionFiltered;
    regionNote = S.fill(S.heatmaps.bboxLabel, {
      x0: Math.round(applied.minX),
      y0: Math.round(applied.minY),
      x1: Math.round(applied.maxX),
      y1: Math.round(applied.maxY),
    });
    if (navTimer) clearTimeout(navTimer);
    navTimer = setTimeout(() => {
      navTimer = null;
      if (onRegion) onRegion(applied, value, source, filter);
    }, 400);
  }
</script>

<div class="view heat-view tab-root" style="--heat-aspect: {heatAspect}">
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}

  <section use:fitRadar>
    <div class="heat-head">
      <div class="toolbar heat-controls">
        <div class="heat-row">
      {#if extraControls}
        {@render extraControls()}
      {/if}
      <div class="heat-field">
        <label class="field-label" for="heat-kind">{S.heatmaps.kindLabel}</label>
        <select class="input" id="heat-kind" bind:value={kind}>
          {#each kindGroups as group (group.label)}
            <optgroup label={group.label}>
              {#each group.kinds as k (k)}
                <option value={k}>{heatKindLabel(k)}</option>
              {/each}
            </optgroup>
          {/each}
        </select>
      </div>
      <div class="heat-field">
        <!-- The selector is SIDE-AT-ROUND (the exact freeze-end sample via
             GetRoundPlayerSides) — relabelled to Side at round (R3). The option
             VALUES stay ct/t and the generate payload keeps its `team` key
             (HeatmapFilter.Team — the wire is unchanged). -->
        <label class="field-label" for="heat-side">{S.heatmaps.sideLabel}</label>
        <select class="input" id="heat-side" bind:value={team}>
          <option value="">{S.heatmaps.bothSides}</option>
          <option value="ct">{S.match.sideCt}</option>
          <option value="t">{S.match.sideT}</option>
        </select>
      </div>
        </div>
        {#if showTeam || showPlayer}
        <div class="heat-row">
      {#if showTeam}
      <div class="heat-field">
        <!-- The TEAM filter (CR-072): a team is its FINAL side, whatever
             side the players held at a round. Independent of Side and
             Player: it restricts the population, Side still filters the
             side at the round. Values are the final side keys ct/t. -->
        <label class="field-label" for="heat-team">{S.heatmaps.teamLabel}</label>
        <select class="input" id="heat-team" bind:value={finalTeam}>
          <option value="">{S.heatmaps.allTeams}</option>
          <option value="ct">{teamLabels.ct}</option>
          <option value="t">{teamLabels.t}</option>
        </select>
      </div>
      {/if}
      {#if showPlayer}
      <div class="heat-field">
        <label class="field-label" for="heat-player">{S.heatmaps.playerLabel}</label>
        <select class="input" id="heat-player" bind:value={player}>
          <option value="">{S.heatmaps.allPlayers}</option>
          {#each players as p (p.steamId)}
            <option value={p.steamId}>{p.name}</option>
          {/each}
        </select>
      </div>
      {/if}
        </div>
        {/if}
        {#if showRoundRange}
        <div class="heat-row">
      <div class="heat-field">
        <label class="field-label" for="heat-from">{S.heatmaps.roundsFrom}</label>
        <select class="input" id="heat-from" bind:value={roundFrom}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          <!-- Counted rounds only (lib/rounds.js): knife/warmup rounds are
               numbered negatively, and -1 is this range's "all" sentinel. -->
          {#each rounds.filter(isCounted) as r (r.number)}
            <option value={r.number}>{roundScoreLabel(rounds, r.number, sideSwitches)}</option>
          {/each}
        </select>
      </div>
      <div class="heat-field">
        <label class="field-label" for="heat-to">{S.heatmaps.roundsTo}</label>
        <select class="input" id="heat-to" bind:value={roundTo}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          {#each rounds.filter(isCounted) as r (r.number)}
            <option value={r.number}>{roundScoreLabel(rounds, r.number, sideSwitches)}</option>
          {/each}
        </select>
      </div>
        </div>
        {/if}
        <!-- The floor/zones row shows nothing before a map is picked (no pack →
             no floors, and the zones checkbox is a map's own): the empty row
             would consume a gap inside the opaque controls box. -->
        {#if showLayers || showMap}
        <div class="heat-row">
      {#if showLayers}
        <!-- Multi-floor pack only (see showLayers): the pack's own panels,
             default first, named as the pack names them. Switching flips the
             RADAR immediately AND clears the raster (HeatmapLayer's floor-mismatch
             gate); it is drawn again on Regenerate. -->
        <div class="heat-field">
          <label class="field-label" for="heat-floor">{S.heatmaps.floorLabel}</label>
          <select class="input" id="heat-floor" bind:value={layer}>
            {#each layers as l, i (i)}
              <option value={i}>{l.name || l.id}</option>
            {/each}
          </select>
        </div>
      {/if}
      {#if showMap}
      <!-- T30: the checkbox sits LEFT of its label, on one line. -->
      <div class="heat-field heat-check">
        <input class="input" id="heat-zones" type="checkbox" bind:checked={showZones} />
        <label class="field-label" for="heat-zones">{S.heatmaps.zonesToggle}</label>
      </div>
      {/if}
        </div>
        {/if}
      </div>
    </div>

    <!-- The legend only exists with a grid to describe: before a raster the card opens
         straight on the radar, with no reserved empty band where a title-less row would
         otherwise sit (the owner's title-space request; the row's reserved height is
         deliberately gone — see the pins that used to hold it). -->
    {#if grid}
      <div class="heat-legend">
        <!-- The ramp gradient is a complete background declaration built
             from lib/heatramp.js — the same stop tables the canvas
             renders — so legend and overlay cannot diverge. The kd legend is
             an opaque diverging bar: deaths (−) solid blue on the left,
             kills (+) amber→red→white-hot on the right. -->
        {#if unitKind === 'kd'}
          <span class="mono heat-legend-label heat-legend-neg">−{maxLabel}</span>
          <span class="heat-ramp signed" aria-hidden="true" style={signedRampCss(DEATH_STOPS, killsRamp)}
          ></span>
          <span class="mono heat-legend-label heat-legend-pos">+{maxLabel}</span>
        {:else}
          <span class="mono heat-legend-label">0</span>
          <span class="heat-ramp" aria-hidden="true" style={rampCss(killsRamp)}></span>
          <span class="mono heat-legend-label">{maxLabel}</span>
        {/if}
        <span class="chip heat-unit">{unit}</span>
      </div>
    {/if}

    {#if showMap}
    <HeatmapLayer
      {map}
      {pack}
      {zoneMeta}
      {grid}
      onRegion={onRegionClick}
      region={!!(onRegion || listScope)}
      {layer}
      {gridLayer}
      kind={src.kind}
      showZones={showZones}
      onCanvas={onHeatCanvas}
    />
    {:else if reserveRadar}
      <!-- T54: the radar's final frame, empty until a map is picked (same width cap and aspect). -->
      <div class="heat-canvas-wrap heat-radar-reserve" style="aspect-ratio: {heatAspect}" aria-hidden="true"></div>
    {/if}

    <div class="heat-foot">
      {#if grid && !heatRegionTakesBBox(src.kind)}
        <p class="heat-hint muted">{src.kind}{S.heatmaps.noRowsSuffix}</p>
      {/if}

      <div class="heat-float">
        <!-- The one status line, out of flow (statusNote): the stale line, the
             pack note, the zone note or the region note — one at a time, so it
             never wraps. -->
        {#if statusNote}
          <p class={statusNote.cls} role="status">
            {#if statusNote.chip}
              <span class="chip heat-region">{statusNote.chip}</span>
              <span class="mono muted">{statusNote.text}</span>
            {:else}
              {statusNote.text}
            {/if}
          </p>
        {/if}
        <div class="heat-float-row">
          {#if grid}
            <button class="btn heat-clear" onclick={clearRaster}>{S.heatmaps.clearHeatmap}</button>
          {/if}
          {#if grid && heatCanvas}
            <button class="btn heat-save" onclick={saveRaster}>
              <span class="codicon codicon-save" aria-hidden="true"></span>
              {S.heatmaps.saveImage}
            </button>
          {/if}
          <button class="btn primary heat-generate" disabled={loading || waitsForMap} onclick={generateClick}>
            <span class="codicon codicon-play" aria-hidden="true"></span>
            {loading ? S.heatmaps.generating : grid ? S.heatmaps.regenerate : S.heatmaps.generate}
          </button>
        </div>
      </div>
    </div>
  </section>
  {#if listScope}
    <HeatEventsPreview
      open={listOpen}
      {spectra}
      kind={listKindNow}
      loading={listLoading}
      error={listError}
      result={listResult}
      offset={listOffset}
      pageSize={LIST_PAGE_SIZE}
      onPage={listPage}
      onClose={() => (listOpen = false)}
    />
  {/if}
</div>
