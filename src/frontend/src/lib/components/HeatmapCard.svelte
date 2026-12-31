<script>
  import * as S from '../strings/index.js';
  import { DASH, fmt1, fmtInt } from '../fmt.js';
  import { heatKindSigned, heatKindTimed, heatRegionTakesBBox, isSideloadId, sideloadId, sideloadDef } from '../heatkinds.js';
  import { HEAT_STOPS, HEAT_STOPS_CB, DEATH_STOPS, rampCss, signedRampCss } from '../heatramp.js';
  import { colorblindOn } from '../chartcolors.svelte.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import { whileCurrent } from '../current.js';
  import { errText, getCareerHeatmapEvents, getMapHeatmapEvents, getMatchHeatmapEvents, getUserHeatmapEvents, onAssetsChanged } from '../services.js';
  import HeatEventsPreview from './HeatEventsPreview.svelte';
  import UserEventsPreview from './UserEventsPreview.svelte';
  import { fitRadar } from '../fitradar.js';
  import { loadCachedMapPack, invalidateCachedMapPacks } from './mapxform.js';
  import { loadTileSet, onTilesChanged } from './radartiles.js';
import { subscribeActiveZones, zoneEpoch } from '../activezones.svelte.js';
  import { untrack } from 'svelte';
  import { zoneOutlines } from './zonefootprint.js';
  import ErrorBanner from './ErrorBanner.svelte';
  import HeatmapLayer from './HeatmapLayer.svelte';
  import HeatControls from './HeatControls.svelte';
  import { KIND_GROUPS, heatDefaults, filterKey, teamIdsFor, fetchFilter, regionPad } from '../heatmapshared.js';

  // The heatmap card: the controls, the radar (HeatmapLayer, zone outlines), the
  // legend and the region drill. It holds NO match-bound logic: the host passes the
  // match's map, roster and rounds in, and the raster comes from
  // `generate(kind, filter)` (a grid promise). The drill hands its applied bbox,
  // value and source; a list scope opens its popup table.
  //
  //   spectra       the frame's service handle (track, saveCanvasPNG, report)
  //   map           the match's map name ('' = unknown)
  //   registryKey   the viewstate key the controls and the raster restore under
  //   players       the picker's humans; roster the whole scoreboard (team membership)
  //   rounds        the match's rounds; roundScores the stored running round score rows (the round pickers' labels);
  //                 teamLabels the team names the selector shows
  //   loaded        the host's match read has landed (the pack note waits for it)
  //   generate      (kind, filter) => grid promise
  //   listScope     the scope a drag or click lists the events of, optional: a popup table, no
  //                 navigation (Profile, Maps and the Match view). {kind:'career', steamId, window, map, side},
  //                 {kind:'map', map} or {kind:'match', matchId}
  //   showMap       the radar, the floor selector, the zone outlines and the pack note
  //   showTeam      the team selector; showPlayer the player selector
  //   kindGroups    the kind selector's groups (default: every kind; the Profile
  //                 career raster passes only the kinds its Go entry point takes)
  //   kinds         the sideloaded heatmap kinds the view declares beside the built-in ones: [{ id, label,
  //                 kind: 'heatmap', sql, negativeSql?, positiveLabel?, negativeLabel? }] (the config
  //                 heatkinds.js sideloadDef reads; a negativeSql makes it polar). Each runs when
  //                 generated, through generate(kind, filter, def) with def the kind's definition.
  //   kindsLabel    the selector group the sideloaded kinds are listed under
  //   kindParams   the values of the named binds (:name) the extra kinds' SQL reads, from the component's own
  //                selectors. Every kind receives them with its definition; a change makes the raster stale, as every control does.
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
    roundScores = [],
    teamLabels,
    loaded = true,
    generate,
    listScope = null,
    showMap = false,
    showTeam = true,
    showPlayer = true,
    kindGroups = KIND_GROUPS,
    kinds = [],
    kindsLabel = '',
    kindParams = {},
    defaultKind = 'kd',
    extraControls = null,
    reserveRadar = false,
    showRoundRange = true,
  } = $props();

  // View-local controls AND the generated raster restore per registry key (the
  // host's key carries the match id, so match A's raster never seeds match B). The
  // record holds controls + grid + gridLayer + lastKey + gen + showZones TOGETHER, so a restored
  // raster is consistent with the controls it was fetched under and still knows the
  // population it depicts (gen — the region drill's source while the raster is
  // stale). showZones rides the record as plain viewing state (off by default,
  // owner 2026-12-12). Loading, error, region notes and pack data stay transient.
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
  // The polar end a sideloaded list reads ('positive', 'negative' or 'both'; '' for a single source),
  // picked by the sign of the drilled cell when the drill opens.
  let listSource = $state('');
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
  // Seeded WITH the record (heatDefaults: off by default, owner 2026-12-12), so a
  // session keeps the toggle's value and a fresh launch starts with zones off.
  let showZones = $state(heatSeed.showZones);
  let pack = $state(null);
  let packTried = $state(false); // pack load attempt finished (ok or failed)
  // Bumped ONLY by the assets (extraction) listener: the pack files (meta.json,
  // the tiles, the transform) are written by the in-app CS2 extractor and
  // announced through onAssetsChanged, so that is the one event that can create
  // a pack (both meta.json sources 404 before it) or move its transform, radar
  // size or layers. A card opened while "Read CS2 data" was still running used
  // to keep whatever it had loaded then — the pre-promote meta.json or the 404
  // behind the "map not found" note — for the rest of the visit, while the
  // active-zone labels beside it refreshed normally. The pack effect below
  // reads the tick, so one bounded meta.json round follows per announcement.
  let packTick = $state(0);
  $effect(() => {
    const off = onAssetsChanged(() => {
      invalidateCachedMapPacks();
      packTick++;
    });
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
  let heatSettle = null; // the layer's settle: resolves once its tiles on screen are ready
  const onHeatCanvas = (c, settle) => {
    heatCanvas = c;
    heatSettle = settle || null;
  };
  let loading = $state(false);
  let error = $state('');
  let regionNote = $state('');
  // A bbox-less kind's click says the region was NOT applied (the gate in
  // onRegionClick, mirroring the affordance HeatmapLayer hides).
  let regionChip = $state(S.heatmaps.regionNotApplied);

  $effect(() =>
    whileCurrent((isCurrent) => {
      const m = showMap ? map : '';
      void packTick;
      if (!m) {
        pack = null;
        return;
      }
      packTried = false;
      loadCachedMapPack(m).then((p) => {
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

  // Whether the pack has a tile pyramid for the main level (radartiles.js): THE answer to
  // "does this map have a picture". undefined while the answer is pending (no note
  // meanwhile), null when it has none (no picture: the view shows the plain backdrop).
  let mainTiles = $state(undefined);
  // A tile change (an invalidation: a render, a setting) reads the set again: the set this card holds
  // was read before it, and a stale set draws nothing. The answer of an earlier read is dropped (live).
  let tilesTick = $state(0);
  $effect(() => onTilesChanged(() => (tilesTick += 1)));
  let tilesOf = null; // the pack the held answer belongs to
  $effect(() => {
    const p = pack;
    void tilesTick;
    if (p !== tilesOf) mainTiles = undefined; // another map: no answer until its own is read
    tilesOf = p;
    if (!p) return;
    let live = true;
    loadTileSet(p.base || '/maps/' + encodeURIComponent(map), 'default').then(
      (set) => {
        if (live) mainTiles = set;
      },
      () => {
        if (live) mainTiles = null;
      },
    );
    return () => {
      live = false;
    };
  });

  const packNote = $derived.by(() => {
    if (!loaded) return '';
    if (!map) return S.heatmaps.noMapName;
    if (!pack) return packTried ? S.fill(S.heatmaps.mapNotFound, { map }) : S.heatmaps.loadingMapPack;
    if (!pack.transform) return S.fill(S.heatmaps.mapNoTransform, { map });
    if (mainTiles === null) return S.common.noPicture;
    return '';
  });

  // The pack's radar panels — makeTransform's ONE pack→layers reader
  // (lib/components/mapxform.js): default first, each with its world-Z
  // band (zMin/zMax). Absent = single-floor pack.
  const layers = $derived(
    pack && pack.transform && Array.isArray(pack.transform.layers) ? pack.transform.layers : [],
  );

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
  // The component's kinds: the selector groups and labels they add, their signed flag (polar) and
  // the definition generate receives for each.
  const userDefs = $derived(Object.fromEntries(kinds.map((k) => [sideloadId(k.id), sideloadDef(k, kindParams)])));
  // The params travel with the kind in the stale key: a changed selector marks the raster stale.
  const paramsKey = $derived(JSON.stringify(kindParams ?? {}));
  const signedKind = (k) => (userDefs[k] ? userDefs[k].polar : heatKindSigned(k));
  const unitKind = $derived(kind in userDefs ? kind : grid && grid.kind ? grid.kind : kind);
  const unit = $derived(
    unitKind === 'presence'
      ? S.heatmaps.timeWeighted
      : unitKind === 'comms'
        ? S.heatmaps.commsUnit
        : signedKind(unitKind)
          ? S.heatmaps.killsMinusDeaths
          : S.heatmaps.unitCount,
  );
  const maxLabel = $derived(grid ? (heatKindTimed(unitKind) ? fmt1(grid.max) : fmtInt(grid.max)) : DASH);
  // A comms raster of a match whose voice is absent or unknown plots nothing: the card says
  // why in place of the map and legend (the grid carries the status; the zero cells are not shown).
  const voiceNote = $derived(
    grid && grid.voice
      ? grid.voice === 'absent'
        ? S.heatmaps.commsVoiceAbsent
        : S.heatmaps.commsVoiceUnknown
      : '',
  );

  let lastKey = $state(heatSeed.lastKey);
  // The layer is part of the key: switching floors changes the band the
  // NEXT raster is fetched with, so the pending raster is stale until
  // Regenerate — the same dirty/stale gate as kind and the other controls.
  // On top of the banner, a floor mismatch HIDES the raster outright
  // (HeatmapLayer's `layer === gridLayer` gate).
  const dirty = $derived(!!grid && lastKey !== filterKey(`${kind}#${paramsKey}`, player, team, finalTeam, roundFrom, roundTo, layer));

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
    if (voiceNote) return { cls: 'muted heat-stale-float', text: voiceNote };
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
  // genRun: the Generate run counter. A read whose run is no longer the latest, or whose key
  // changed while it was out, lands nothing (its result and its error are dropped).
  let genRun = 0;
  let heatLastKey = heatSeed.key;
  $effect(() => {
    const k = heatKey;
    // Every field is READ before the branch, so this effect tracks the whole record on every run
    // (the restore branch included): a control changed after a key change still writes through.
    const snap = { kind, player, team, finalTeam, roundFrom, roundTo, layer, grid, gridLayer, lastKey, gen, showZones };
    if (k !== heatLastKey) {
      genRun++;
      loading = false;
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
      showZones = s.showZones;
      return;
    }
    remember(k, snap);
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
    const run = ++genRun;
    const runKey = heatKey;
    // The values this read is sent under: lastKey records THESE, never the live controls after the await.
    const sent = { kind, player, team, finalTeam, roundFrom, roundTo, params: paramsKey };
    loading = true;
    error = '';
    regionNote = '';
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
      const raster = await generate(kind, filter, userDefs[kind]);
      if (run !== genRun || runKey !== heatKey) return;
      grid = raster;
      gridLayer = sel;
      lastKey = filterKey(`${sent.kind}#${sent.params}`, sent.player, sent.team, sent.finalTeam, sent.roundFrom, sent.roundTo, sel);
      // …and the population that fetch selected travels WITH the raster
      // (the record keeps grid/gridLayer/lastKey/gen together).
      gen = genSel;
    } catch (e) {
      if (run !== genRun || runKey !== heatKey) return;
      grid = null;
      gen = null; // no raster → no generating settings (never a stale pair)
      error = errText(e);
    } finally {
      if (run === genRun) loading = false;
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
  function openList(box, kindNow, value) {
    listBox = box;
    listSource = userSource(kindNow, value);
    return fetchList(kindNow, 0);
  }

  // userLabel — the label a sideloaded kind's list titles itself with (its config's label).
  const userLabel = (id) => kinds.find((k) => sideloadId(k.id) === id)?.label ?? id;

  // userSource — the polar end a sideloaded drill reads: the sign of the drilled cell (positive →
  // the positive statement, negative → the negative one, no sign or no cell → both). A single-source
  // kind and a built-in kind have no end.
  function userSource(kindNow, value) {
    const def = userDefs[kindNow];
    if (!def || !def.polar) return '';
    if (typeof value !== 'number' || value === 0 || Number.isNaN(value)) return 'both';
    return value > 0 ? 'positive' : 'negative';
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
      const rows = isSideloadId(kindNow)
        ? await getUserHeatmapEvents(listScope, userDefs[kindNow], filter, box, listSource, LIST_PAGE_SIZE, offset)
        : listScope.kind === 'match'
          ? await getMatchHeatmapEvents(listScope.matchId, kindNow, filter, box, LIST_PAGE_SIZE, offset)
          : listScope.kind === 'career'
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
      await heatSettle?.();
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
  // box, never padded) opens the list popup. A kind that takes NO bbox
  // (heatRegionTakesBBox — presence, and any future bbox-less kind) lists
  // nothing: the gate reads the predicate, never a kind name — HeatmapLayer
  // hides the click affordance for the SAME predicate.
  // The cell's value (HeatmapLayer's callback argument) is not needed: a region drill
  // names no endpoint, so the list reads the same kinds whatever the cell holds.
  function onRegionClick(bbox, value, source) {
    const carries = heatRegionTakesBBox(src.kind);
    if (!carries) {
      regionChip = S.heatmaps.regionNotApplied;
      regionNote = S.fill(S.heatmaps.noEventRows, { kind: src.kind });
      return;
    }
    const pad = regionPad(source, grid);
    const applied = {
      minX: bbox.minX - pad,
      minY: bbox.minY - pad,
      maxX: bbox.maxX + pad,
      maxY: bbox.maxY + pad,
    };
    // The list popup reads the SAME population the raster was generated from (the
    // generating snapshot, fetchFilter's shape with the layer's band).
    if (listScope) openList(applied, src.kind, value);
  }
</script>

<div class="view heat-view tab-root" style="--heat-aspect: {heatAspect}">
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}

  <section {@attach fitRadar}>
    <!-- The ONE control group (components/HeatControls.svelte): the same
         component the three Zones panels render, so every heat surface's
         controls are visually identical and behave identically. -->
    <HeatControls
      bind:kind
      bind:player
      bind:team
      bind:finalTeam
      bind:roundFrom
      bind:roundTo
      bind:layer
      bind:showZones
      {kindGroups}
      {kinds}
      {kindsLabel}
      {players}
      {rounds}
      {roundScores}
      {teamLabels}
      {showTeam}
      {showPlayer}
      {showRoundRange}
      showMap={showMap}
      {layers}
      {extraControls}
    />

    <!-- The radar, with the legend FLOATING in its top-right corner (owner,
         2026-12-12): the legend rides HeatmapLayer's children slot INSIDE
         .heat-canvas-wrap, so it is anchored to the WRAP's box and never to
         the drawn image — pan/zoom is draw-time (the ctx transform,
         lib/radarview.js), never a CSS transform on the wrap or the canvas,
         so the legend cannot move, scale or transform with the view
         (style-m3a.css .heat-legend). The legend only exists with a grid to
         describe: before a raster the card opens straight on the radar, with
         no reserved empty band (the owner's title-space request,
         2026-12-11). -->
    {#if showMap}
    <HeatmapLayer
      {map}
      {pack}
      {zoneMeta}
      onRegion={onRegionClick}
      region={!!listScope}
      {layer}
      {gridLayer}
      grid={voiceNote ? null : grid}
      kind={src.kind}
      showZones={showZones}
      onCanvas={onHeatCanvas}
    >
      {#if grid && !voiceNote}
        <div class="heat-legend">
          <!-- The ramp gradient is a complete background declaration built
               from lib/heatramp.js — the same stop tables the canvas
               renders — so legend and overlay cannot diverge. The kd legend is
               an opaque diverging bar: deaths (−) solid blue on the left,
               kills (+) amber→red→white-hot on the right. -->
          {#if signedKind(unitKind)}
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
    </HeatmapLayer>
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
  {#if listScope && isSideloadId(listKindNow)}
    <UserEventsPreview
      open={listOpen}
      {spectra}
      kind={userLabel(listKindNow)}
      loading={listLoading}
      error={listError}
      result={listResult}
      offset={listOffset}
      pageSize={LIST_PAGE_SIZE}
      onPage={listPage}
      onClose={() => (listOpen = false)}
    />
  {:else if listScope}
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
