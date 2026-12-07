<script>
  import DataTable from './DataTable.svelte';
  import * as S from '../strings/index.js';
  import { DASH, fmt1, fmtInt, fmtMetric } from '../fmt.js';
  import { dimPres } from '../builtins/match/panelhelpers.js';
  import { heatKindLabel, heatRegionTakesBBox } from '../heatkinds.js';
  import { HEAT_STOPS, HEAT_STOPS_CB, DEATH_STOPS, rampCss, signedRampCss } from '../heatramp.js';
  import { colorblindActive } from '../chartcolors.svelte.js';
  import { isCounted, roundScoreLabel } from '../rounds.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import { whileCurrent } from '../current.js';
  import { errText } from '../services.js';
  import { loadMapPack } from './mapxform.js';
  import { zoneOutlines } from './zonefootprint.js';
  import ErrorBanner from './ErrorBanner.svelte';
  import HeatmapLayer from './HeatmapLayer.svelte';
  import { KIND_GROUPS, heatDefaults, filterKey, teamIdsFor, fetchFilter, regionFilter, zoneText } from '../heatmapshared.js';

  // The heatmap card: the controls, the zone table, the radar (HeatmapLayer), the
  // legend and the region drill. It holds NO match-bound logic: the host passes the
  // match's map, roster, rounds and zone reads in, and the raster comes from
  // `generate(kind, filter)` (a grid promise). The drill hands its applied bbox,
  // value, source and arrival filter to `onRegion`; the host decides the navigation.
  //
  //   spectra       the frame's service handle (track, saveCanvasPNG, report)
  //   map           the match's map name ('' = unknown)
  //   registryKey   the viewstate key the controls and the raster restore under
  //   players       the picker's humans; roster the whole scoreboard (team membership)
  //   rounds        the match's rounds; teamLabels the team names the selector shows
  //   zoneReads     the stored zone values { kd, share } or null
  //   zoneSubject   the steamId the zone values read; null reads the card's player
  //                 (the Profile Positioning card has no player picker, so it passes its player)
  //   zoneOverlay   true: the zones are drawn on the radar coloured by K/D (red below
  //                 break-even, green above) and no zone table is shown (the Match
  //                 Heatmaps panel, T27/T28; the Profile card too, T52). false: the
  //                 zone table (no host uses it now)
  //   loaded        the host's match read has landed (the pack note waits for it)
  //   generate      (kind, filter) => grid promise
  //   onRegion      (bbox, value, source, filter) => void, optional
  //   showMap       the radar, the floor selector, the zone table and the pack note
  //   showTeam      the team selector; showPlayer the player selector
  //   kindGroups    the kind selector's groups (default: every kind; the Profile
  //                 career raster passes only the kinds its Go entry point takes)
  //   defaultKind   the kind a card starts on when it has no record
  //   blockedHint   non-empty: Generate is disabled and this text says why
  //   extraControls a snippet rendered as the first field of the control group (the
  //                 Profile Positioning map select, T53); absent on the Match card
  //   reserveRadar  true: with no map shown, an empty radar frame keeps the radar's
  //                 final size (its aspect), so the layout does not jump when a map
  //                 is picked (the Profile Positioning card, T54)
  let {
    spectra,
    map = '',
    registryKey,
    players = [],
    roster = [],
    rounds = [],
    teamLabels,
    zoneReads = null,
    zoneSubject = null,
    zoneOverlay = false,
    loaded = true,
    generate,
    onRegion,
    showMap = false,
    showTeam = true,
    showPlayer = true,
    kindGroups = KIND_GROUPS,
    defaultKind = 'presence',
    blockedHint = '',
    extraControls = null,
    reserveRadar = false,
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
  // of the fetch. Missing zone geometry is stated by zoneNote below.
  let showZones = $state(true);
  let pack = $state(null);
  let packTried = $state(false); // pack load attempt finished (ok or failed)
  const zoneInfo = $derived(zoneOutlines(pack && pack.meta));
  // The zone table has one row per zone: a zone with several pieces (a map's
  // volumes that share a name) is one row, read by the same key the row's values
  // use (label, else name). The first piece is kept. Unnamed zones are kept as they are.
  const zoneRows = $derived.by(() => {
    const seen = new Set();
    return zoneInfo.zones.filter((z) => {
      const key = z.label || z.name;
      if (!key) return true;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  });
  // The steamId the zone table's values are read for.
  const zoneWho = $derived(zoneSubject ?? player);
  // The zone table waits for a player (its pick sentence shows in the legend row, see below).
  const zonePickState = $derived(showMap && showZones && zoneRows.length > 0 && !zoneWho);
  // T28 — the zone K/D on the radar. Break-even is K/D 1 (kills equal deaths):
  // above it the zone tints green, below it red, and the strength is the
  // distance from 1, capped at 1. Read from the stored zone K/D (the same values
  // the table read), per the zone's label, for the zone subject.
  const ZONE_GREEN = '74, 200, 120';
  const ZONE_RED = '224, 91, 91';
  // Colorblind mode: orange above break-even, blue below (Okabe-Ito pair), with an up/down mark.
  const ZONE_CB_UP = '230, 159, 0';
  const ZONE_CB_DOWN = '0, 114, 178';
  // The kills ramp the canvas and the legend both draw: the colorblind ramp in the mode.
  const cb = $derived(colorblindActive());
  const killsRamp = $derived(cb ? HEAT_STOPS_CB : HEAT_STOPS);
  const zoneKdOf = (label) => {
    const u = zoneReads && zoneReads.kd;
    if (!u || u.state !== 'fresh' || !zoneWho) return null;
    const p = dimPres(u, zoneWho, label);
    return p.kind === 'value' && Number.isFinite(p.value) ? p.value : null;
  };
  const zoneMarks = $derived.by(() => {
    if (!zoneOverlay) return null;
    const m = new Map();
    const colorblind = cb;
    for (const z of zoneRows) {
      const key = z.label || z.name;
      const v = zoneKdOf(key);
      if (v === null) continue;
      const s = Math.max(-1, Math.min(1, v - 1));
      const up = s >= 0;
      const text = `K/D ${fmtMetric(v, 'float2')}`;
      m.set(key, {
        t: Math.abs(s),
        rgb: colorblind ? (up ? ZONE_CB_UP : ZONE_CB_DOWN) : up ? ZONE_GREEN : ZONE_RED,
        text: colorblind ? `${text} ${up ? '▲' : '▼'}` : text,
      });
    }
    return m;
  });
  // A stable function (HeatmapLayer's draw effect reads the prop): new only when the marks change.
  const zoneMark = $derived(zoneMarks ? (label) => zoneMarks.get(label) ?? null : null);
  const zoneNote = $derived.by(() => {
    if (!showZones || !pack || !pack.meta) return '';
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
  // The generate run goes through spectra.track, which now only passes the promise on: the card's own
  // Generate state shows the run, and the frame body is not held.
  function generateClick() {
    if (blockedHint) return;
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

  {#if showMap && packNote}
    <p class="note-amber" role="status">{packNote}</p>
  {/if}

  {#if showMap && zoneNote}
    <p class="heat-hint muted" role="status">{zoneNote}</p>
  {/if}

  {#if showMap && showZones && zoneRows.length && !zoneOverlay}
    <DataTable class="compact heat-zone-table" wrapClass="heat-zones">
      {#snippet thead()}
        <tr>
          <th scope="col">{S.match.positionZone}</th>
          <th scope="col" class="num">{S.match.positionKd}</th>
          <th scope="col" class="num">{S.match.positionShare}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each zoneRows as z, i (i)}
          <tr>
            <td>{z.label || z.name}</td>
            <td class="num">{zoneText(zoneReads && zoneReads.kd, z.label || z.name, 'float2', zoneWho)}</td>
            <td class="num">{zoneText(zoneReads && zoneReads.share, z.label || z.name, 'percent', zoneWho)}</td>
          </tr>
        {/each}
      {/snippet}
    </DataTable>
  {/if}

  {#if regionNote}
    <p class="heat-region-note" role="status">
      <span class="chip heat-region">{regionChip}</span>
      <span class="mono muted">{regionNote}</span>
    </p>
  {/if}

  <section>
    <div class="heat-head">
      <h2>{S.match.heatmapsHeading}</h2>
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
        <div class="heat-row">
      <div class="heat-field">
        <label class="field-label" for="heat-from">{S.heatmaps.roundsFrom}</label>
        <select class="input" id="heat-from" bind:value={roundFrom}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          <!-- Counted rounds only (lib/rounds.js): knife/warmup rounds are
               numbered negatively, and -1 is this range's "all" sentinel. -->
          {#each rounds.filter(isCounted) as r (r.number)}
            <option value={r.number}>{roundScoreLabel(rounds, r.number)}</option>
          {/each}
        </select>
      </div>
      <div class="heat-field">
        <label class="field-label" for="heat-to">{S.heatmaps.roundsTo}</label>
        <select class="input" id="heat-to" bind:value={roundTo}>
          <option value={-1}>{S.heatmaps.allRounds}</option>
          {#each rounds.filter(isCounted) as r (r.number)}
            <option value={r.number}>{roundScoreLabel(rounds, r.number)}</option>
          {/each}
        </select>
      </div>
        </div>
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
      </div>
    </div>

    <div class="heat-legend">
      {#if grid}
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
      {:else}
        <!-- Before the first run the reserved row says what to do, so the panel is not blank. The zone pick
             sentence leads it while the zone table waits for a player. -->
        <span class="muted">{[zonePickState ? S.heatmaps.zonePickPlayer : '', blockedHint || S.heatmaps.generatePrompt].filter(Boolean).join(' ')}</span>
      {/if}
      {#if grid && zonePickState}
        <span class="muted">{S.heatmaps.zonePickPlayer}</span>
      {/if}
    </div>

    {#if showMap}
    <HeatmapLayer
      {map}
      {pack}
      {grid}
      onRegion={onRegionClick}
      region={!!onRegion}
      {layer}
      {gridLayer}
      kind={src.kind}
      showZones={showZones}
      {zoneMark}
      onCanvas={onHeatCanvas}
    />
    {:else if reserveRadar}
      <!-- T54: the radar's final frame, empty until a map is picked (same width cap and aspect). -->
      <div class="heat-canvas-wrap heat-radar-reserve" style="aspect-ratio: {heatAspect}" aria-hidden="true"></div>
    {/if}

    <p class="heat-hint muted">
      {#if grid}
        {#if heatRegionTakesBBox(src.kind)}
          {S.heatmaps.bboxHint}
        {:else}
          {src.kind}{S.heatmaps.noRowsSuffix}
        {/if}
      {/if}
    </p>

    <div class="heat-float">
      <!-- T32: the "controls changed" note sits ABOVE the Generate button (same text). -->
      {#if dirty}
        <p class="heat-stale muted heat-stale-float" role="status">
          {S.heatmaps.controlsChanged}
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
        <button class="btn primary heat-generate" disabled={loading || !!blockedHint} onclick={generateClick}>
          <span class="codicon codicon-play" aria-hidden="true"></span>
          {loading ? S.heatmaps.generating : grid ? S.heatmaps.regenerate : S.heatmaps.generate}
        </button>
      </div>
    </div>
  </section>
</div>
