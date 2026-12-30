<script>
  // The Positioning tab's Zones panel (map-zones): the map's ZONES as the subject — the
  // map's active zone set drawn on a radar (ZonesRadar), each zone carrying the map's
  // all-players zone figure for the chosen kind (map_zone_all_<kind>).
  //
  // The map surface is AGGREGATE ONLY (owner ruling): it has no player selector and reads
  // the all-players rows of the response — never a sum of per-player rows (AGENTS "View
  // computation": a view never aggregates).
  //
  // A zone value's dim is "<map>|<zone_key>", and zone_key is the zone's position in the
  // map's ACTIVE zone set, so a zone's index into that set is its key and its label is the
  // set's own name for it. A zone with no figure shows the dash: never a fabricated
  // name, never a zero.
  //
  // The controls are the ONE shared group (components/HeatControls.svelte — the heatmap
  // card renders the same component): the same kind selector and Side at round the map
  // heatmap carries (HM-ZONES item 4), the same persistence (viewstate) and the same
  // Generate machine (item 6) — a control change only marks the figures out of date;
  // GetMapZoneValues fires on Generate, never on a control change or a navigation.
  import {
    S, errText, metricCatalog, settledValue, loadThen, whileCurrent,
    subscribeActiveZones, zoneEpoch, seed, remember,
    ZonesRadar, HeatControls, ErrorBanner,
    filterKey, teamIdsFor, fetchFilter, zoneDefaults, zoneUnit,
    zoneRegion, heatRegionTakesBBox, ZoneEvents, zoneRasterName,
  } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The controls AND the generated figures: view-local working state (State
  // placement) under this map's key, the HeatmapCard record shape.
  const registryKey = $derived(mapName ? `map-zones-${mapName}` : '');
  // Deliberate ONE-time init capture (Svelte's state_referenced_locally fix).
  const zoneInit = () => ({ ...seed(registryKey, zoneDefaults()), key: registryKey });
  const zoneSeed = zoneInit();

  let kind = $state(zoneSeed.kind);
  let team = $state(zoneSeed.team); // '' | ct | t — SIDE at the round (the wire key stays `team`)
  let finalTeam = $state(zoneSeed.finalTeam); // no Team selector here: always ''
  let player = $state(zoneSeed.player); // no Player selector here: always ''
  let roundFrom = $state(zoneSeed.roundFrom); // no round range here: always the open bound
  let roundTo = $state(zoneSeed.roundTo);
  let layer = $state(zoneSeed.layer);
  let unit = $state(zoneSeed.unit);
  let lastKey = $state(zoneSeed.lastKey);
  let readEpoch = $state(zoneSeed.readEpoch);

  // The kind and format the generated figures were READ under: the radar's labels,
  // shape and colours follow these, so they move only on Generate (a live kind
  // change re-labels nothing). The dirty gate and the stale line stay on the live kind.
  let shownKind = $state(zoneSeed.shownKind);
  let shownFormat = $state(zoneSeed.shownFormat);
  // The filter the generated figures were READ under (fetchFilter's wire shape). The zone popup
  // reads this same population, so a control moved after Generate never moves the list.
  let shownFilter = $state(zoneSeed.shownFilter);
  // Combined re-seed + write-through (viewstate.svelte.js), the HeatmapCard pattern: the host's
  // {#if} chain reuses this panel when only the key changes, so a key change applies the NEW
  // key's record (defaults when it has none) and writes nothing. While the key is unchanged,
  // every control and figure change writes through, so a remount restores the same panel.
  // genRun: the Generate run counter (see HeatmapCard): a read that is no longer the latest, or
  // whose key changed while it was out, lands nothing.
  let genRun = 0;
  let zoneLastKey = zoneSeed.key;
  $effect(() => {
    const k = registryKey;
    // Every field is READ before the branch, so this effect tracks the whole record on every
    // run (the restore branch included): a later control change still writes through.
    const snap = { kind, player, team, finalTeam, roundFrom, roundTo, layer, unit, lastKey, readEpoch, shownKind, shownFormat, shownFilter };
    if (k !== zoneLastKey) {
      zoneLastKey = k;
      genRun++;
      loading = false;
      const s = seed(k, zoneDefaults());
      kind = s.kind;
      player = s.player;
      team = s.team;
      finalTeam = s.finalTeam;
      roundFrom = s.roundFrom;
      roundTo = s.roundTo;
      layer = s.layer;
      unit = s.unit;
      lastKey = s.lastKey;
      readEpoch = s.readEpoch;
      shownKind = s.shownKind;
      shownFormat = s.shownFormat;
      shownFilter = s.shownFilter;
      return;
    }
    remember(k, snap);
  });

  // The aggregate rows carry the empty subject.
  const subject = '';

  // The metric catalog (the figure's format).
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        metricCatalog(spectra),
        (c) => (catalog = c),
        (e) => spectra.report(e),
      );
    }),
  );

  // The map's active zone set: the zones of the radar, in the set's own order. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted re-reads the set, because a zone's key is its POSITION in the set — labels and
  // figures move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for; labelsStale gates the
  // read's APPLY — true only while a write has moved the epoch past the last delivery and
  // zoneMeta still holds rows. With no rows (no map, failed delivery) it is false, so an epoch
  // move is still seen — by the dirty gate below, which reads the epoch directly.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and their epoch together, so labelsStale falls in the same
  // flush the new set's names land in. The subscription's first delivery (mounting, a fresh
  // map) sets both and applies nothing.
  $effect(() => {
    const m = mapName;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });

  const format = $derived((catalog.get(`map_zone_all_${kind}`) || {}).format || 'int');

  // One zone per entry of the set, in the set's own order: zone_key is the zone's POSITION
  // in it, so the entry's index is its key.
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });

  // The pack's floor list, reported upward by the radar (onLayers): the panel owns the
  // floor index and composes the floor's z band into its Generate filter from it — it
  // never loads the pack itself (loadMapPack never caches).
  let packLayers = $state([]);
  const onPackLayers = (ls) => {
    packLayers = ls;
    if (ls.length && layer >= ls.length) layer = 0;
  };

  // The dirty gate (HeatmapCard's, over the same filterKey), with the zone-set
  // epoch as its second axis: the figures on screen are no longer the answer to
  // the controls, or a zone-set write has moved the set past them.
  const dirty = $derived(
    !!unit &&
      (lastKey !== filterKey(kind, player, team, finalTeam, roundFrom, roundTo, layer) ||
        readEpoch !== zoneEpoch()),
  );

  let loading = $state(false);
  let error = $state('');
  let radarCanvas = $state(null);
  let radarSettle = null; // the radar's settle: resolves once its tiles on screen are ready
  const onRadarCanvas = (c, settle) => {
    radarCanvas = c;
    radarSettle = settle || null;
  };

  // A zone click opens the heat-events list for that zone's events: the zone's box, read under
  // the filter and scope the figures were generated with (shownFilter / shownScope), so the list
  // is the population the clicked figure counts. The rendered kind (shownKind) decides the rows.
  let zoneRequest = $state(null);
  function onZoneRegion(zone, kindNow) {
    const box = zoneRegion(zone);
    if (!box || !shownFilter || !heatRegionTakesBBox(kindNow)) return;
    zoneRequest = { kind: kindNow, box, filter: { ...shownFilter } };
  }

  // The generate run: one server-side admitted read (GetMapZoneValues) fired
  // ONLY from the button, through the frame's tracker.
  function generateClick() {
    return spectra.track(runGenerate());
  }

  async function runGenerate() {
    const run = ++genRun;
    const runKey = registryKey;
    // The values this read is sent under: lastKey records THESE, never the live controls after the await.
    const sent = { kind, player, team, finalTeam, roundFrom, roundTo };
    loading = true;
    error = '';
    const sel = layer;
    // The epoch this read is ISSUED at: a zone-set write landing while it is in
    // flight moves the keys the rows are admitted under, so the figures may only
    // land while the epoch still stands (the labels gate below is the other half).
    const issued = zoneEpoch();
    const issuedKind = kind;
    const issuedFormat = format;
    try {
      const filter = fetchFilter({ roundFrom, roundTo, player, team, steamIds: teamIdsFor([], finalTeam) }, packLayers[sel], sel);
      const rows = await settledValue(spectra.stateful.getMapZoneValues(mapName, kind, filter));
      if (run !== genRun || runKey !== registryKey) return;
      // A zone-set write landed while this read was in flight: HOLD the applied
      // figures (one coherent old-labels/old-figures frame) until its delivery
      // lands; dirty stays up either way (the epoch axis below).
      // A write whose labels ALREADY landed is caught by `issued` instead: the
      // figures were admitted under the old set's keys, so they never land.
      if (!labelsStale && issued === zoneEpoch()) {
        unit = zoneUnit(rows);
        shownKind = issuedKind;
        shownFormat = issuedFormat;
        shownFilter = filter;
        lastKey = filterKey(sent.kind, sent.player, sent.team, sent.finalTeam, sent.roundFrom, sent.roundTo, sel);
        readEpoch = zoneEpoch();
      }
    } catch (e) {
      if (run !== genRun || runKey !== registryKey) return;
      unit = null;
      shownFilter = null;
      lastKey = '';
      readEpoch = 0;
      error = errText(e);
    } finally {
      if (run === genRun) loading = false;
    }
  }

  // Clear: drop the generated figures back to the pre-generate state (the
  // controls stay as they are; no fetch).
  function clearRead() {
    unit = null;
    shownFilter = null;
    lastKey = '';
    readEpoch = 0;
    error = '';
  }

  // Save image: the radar's own canvas (the onCanvas bridge) through the
  // canonical spectra.saveCanvasPNG.
  async function saveRadar() {
    if (!radarCanvas) return;
    try {
      await radarSettle?.();
      await spectra.saveCanvasPNG(radarCanvas, zoneRasterName(mapName));
    } catch (e) {
      error = errText(e);
    }
  }

</script>

<div class="map-zones">
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}
  {#if !mapName}
    <p class="muted">{S.maps.panelNoMap}</p>
  {:else}
    <HeatControls
      bind:kind
      bind:team
      layers={packLayers}
      showTeam={false}
      showPlayer={false}
      showRoundRange={false}
    />
    {#if zoneRows.length === 0}
      <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map: mapName })}</p>
    {:else}
      <ZonesRadar map={mapName} {zoneMeta} {unit} {subject} kind={shownKind} format={shownFormat} {layer} onLayers={onPackLayers} onCanvas={onRadarCanvas} onRegion={onZoneRegion} />
      <ZoneEvents spectra={spectra} scope={{ kind: 'map', map: mapName }} request={zoneRequest} />
      <!-- The floating cluster — the heatmap card's own arrangement (Generate
           always, Save image gated on a generated read AND the bridged canvas,
           Clear to its left), with the one status line above the buttons. It is
           rendered HERE, at the panel's root, and not inside the radar's wrap:
           the wrap is capped by --radar-h × aspect, so its bottom-right corner
           is not the panel's (the heatmap card's cluster sits in the card's own
           section for the same reason — style-m3a.css .heat-foot / .heat-view
           section). The render rides the radar's own branch, so the cluster
           exists only while a radar does. -->
      <div class="heat-foot">
        <div class="heat-float">
          {#if dirty}
            <p class="heat-stale muted heat-stale-float" role="status">{S.heatmaps.zoneControlsChanged}</p>
          {/if}
          <div class="heat-float-row">
            {#if unit}
              <button class="btn heat-clear" onclick={clearRead}>{S.heatmaps.clearHeatmap}</button>
            {/if}
            {#if unit && radarCanvas}
              <button class="btn heat-save" onclick={saveRadar}>
                <span class="codicon codicon-save" aria-hidden="true"></span>
                {S.heatmaps.saveImage}
              </button>
            {/if}
            <button class="btn primary heat-generate" disabled={loading} onclick={generateClick}>
              <span class="codicon codicon-play" aria-hidden="true"></span>
              {loading ? S.heatmaps.generating : unit ? S.heatmaps.regenerate : S.heatmaps.generate}
            </button>
          </div>
        </div>
      </div>
    {/if}
  {/if}
</div>
