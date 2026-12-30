<script>
  // The Positioning tab's Zones panel (profile-zones): the player's CAREER zones as the
  // subject — one map's active zone set drawn on a radar (ZonesRadar), each zone carrying
  // this player's career zone figure for the chosen kind (career_zone_<kind>).
  //
  // A career zone value's dim is "<map>|<zone_key>", so a value names the map it pooled
  // over: the panel reads the career rows and shows ONE map's zones, picked with the same
  // map control the career heatmap uses (the profile scope does not reach either). Zones of
  // another map are simply never looked up — the cell key carries this map's prefix. The
  // read is single-subject (this player), so there is no player selector and no
  // aggregate to read.
  //
  // The controls are the ONE shared group (components/HeatControls.svelte — the heatmap
  // card renders the same component): the same kind selector, the same Side at round
  // control the career heatmap carries (HM-ZONES item 4), the same map select as the first
  // field, the same persistence (viewstate) and the same Generate machine (item 6) — a
  // control change only marks the figures out of date; GetCareerZoneValues fires on
  // Generate, never on a control change or a navigation.
  import {
    S, errText, metricCatalog, settledValue, loadThen, whileCurrent,
    subscribeActiveZones, zoneEpoch, seed, remember,
    ZonesRadar, HeatControls, ErrorBanner, ZONE_KIND_GROUPS,
    filterKey, teamIdsFor, fetchFilter, zoneDefaults, zoneUnit,
    zoneRegion, heatRegionTakesBBox, ZoneEvents, zoneRasterName,
  } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The controls AND the generated figures: view-local working state (State
  // placement) under this player's key, the HeatmapCard record shape.
  // The map pick is the panel's own control, remembered under the player (the pick record):
  // a remount reopens on the map the user left. The zone record is keyed by the map as well,
  // as the career heatmap card's key is, so a map change is a key change: the new map's record
  // applies (defaults when none), and the figures of the old map never pair with its zones.
  const pickKey = $derived(steamId ? `profile-zones-pick-${steamId}` : '');
  const pickInit = () => ({ ...seed(pickKey, { mapPick: 'all' }), key: pickKey });
  const pickSeed = pickInit();
  let mapPick = $state(pickSeed.mapPick);
  const map = $derived(mapPick === 'all' ? '' : mapPick);
  const registryKey = $derived(steamId ? `profile-zones-${steamId}:${map}` : '');
  // Deliberate ONE-time init capture (Svelte's state_referenced_locally fix).
  const profileZoneDefaults = () => ({ ...zoneDefaults(), shownScope: null });
  const zoneInit = () => ({ ...seed(registryKey, profileZoneDefaults()), key: registryKey });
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
  // Combined re-seed + write-through (viewstate.svelte.js), the HeatmapCard pattern: a key change
  // without a remount applies the NEW key's record (defaults when it has none) and writes nothing;
  // while the key is unchanged every change writes through, so a remount restores the same panel.
  // The map pick is seeded and written the same way under its own (per-player) key.
  let pickLastKey = pickSeed.key;
  $effect(() => {
    const k = pickKey;
    const snap = { mapPick };
    if (k !== pickLastKey) {
      pickLastKey = k;
      mapPick = seed(k, { mapPick: 'all' }).mapPick;
      return;
    }
    remember(k, snap);
  });
  // genRun: the Generate run counter (see HeatmapCard): a read that is no longer the latest, or
  // whose key changed while it was out, lands nothing.
  let genRun = 0;
  let zoneLastKey = zoneSeed.key;
  $effect(() => {
    const k = registryKey;
    // Every field is READ before the branch, so this effect tracks the whole record on every
    // run (the restore branch included): a later control change still writes through.
    const snap = { kind, team, finalTeam, player, roundFrom, roundTo, layer, unit, lastKey, readEpoch, shownKind, shownFormat, shownFilter, shownScope };
    if (k !== zoneLastKey) {
      zoneLastKey = k;
      genRun++;
      loading = false;
      const s = seed(k, profileZoneDefaults());
      kind = s.kind;
      team = s.team;
      finalTeam = s.finalTeam;
      player = s.player;
      roundFrom = s.roundFrom;
      roundTo = s.roundTo;
      layer = s.layer;
      unit = s.unit;
      lastKey = s.lastKey;
      readEpoch = s.readEpoch;
      shownKind = s.shownKind;
      shownFormat = s.shownFormat;
      shownFilter = s.shownFilter;
      shownScope = s.shownScope;
      return;
    }
    remember(k, snap);
  });
  let shownScope = $state(zoneSeed.shownScope); // the career scope the figures were read under (the popup's scope)

  // The map whose zones show ('all' = none picked, so the panel waits: a
  // career figure cannot be shown without the map its key names).
  const metricName = $derived(`career_zone_${kind}`);

  // The map names the picker lists (the career heatmap's own list source) and the metric
  // catalog (the figure's format).
  let maps = $state([]);
  let catalog = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        Promise.all([settledValue(spectra.stateful.listMapNames()), metricCatalog(spectra)]),
        ([names, cat]) => {
          maps = names || [];
          catalog = cat;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The picked map's active zone set: the zones of the radar. SUBSCRIBED
  // (subscribeActiveZones), never one-shot: a zone-set write that lands while this panel is
  // mounted re-reads the set, because a zone's key is its POSITION in the set — labels and
  // figures move together, or one set's names land on another set's numbers.
  let zoneMeta = $state(null);
  // labelsEpoch: the zoneEpoch() the delivered zoneMeta is current for; labelsStale gates the
  // read's APPLY — true only while a write has moved the epoch past the last delivery and
  // zoneMeta still holds rows. With no rows ('all' pick, failed delivery) it is false, so an
  // epoch move is still seen — by the dirty gate below, which reads the epoch directly.
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  // The delivery sets the labels and their epoch together, so labelsStale falls in the same
  // flush the new set's names land in. The subscription's first delivery (mounting, a fresh
  // pick) sets both and applies nothing.
  $effect(() => {
    const m = map;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });

  const format = $derived((catalog.get(metricName) || {}).format || 'int');

  // One zone per entry of the set, in the set's own order: zone_key is the zone's POSITION
  // in it, so the entry's index is its key. The figure's key carries the picked map's prefix.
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

  // The generate run: one server-side admitted read (GetCareerZoneValues) fired
  // ONLY from the button, through the frame's tracker.
  function generateClick() {
    if (!map) return;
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
    const issuedMap = map;
    const runSteam = steamId;
    try {
      const filter = fetchFilter({ roundFrom, roundTo, player, team, steamIds: teamIdsFor([], finalTeam) }, packLayers[sel], sel);
      const rows = await settledValue(spectra.stateful.getCareerZoneValues(steamId, map, kind, filter));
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
        shownScope = { kind: 'career', steamId: runSteam, window: 'all', map: issuedMap, side: 'all' };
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
      await spectra.saveCanvasPNG(radarCanvas, zoneRasterName(map));
    } catch (e) {
      error = errText(e);
    }
  }

</script>

<!-- T53's map control, the career heatmap's own: the profile scope does not reach it. -->
{#snippet mapSelect()}
  <div class="heat-field">
    <label class="field-label" for="zone-map">{S.profiles.careerHeatmapMapLabel}</label>
    <select class="input" id="zone-map" bind:value={mapPick}>
      <option value="all">{S.profiles.careerHeatmapMapPick}</option>
      {#each maps as name (name)}
        <option value={name}>{name}</option>
      {/each}
    </select>
  </div>
{/snippet}

<div class="prof-zones">
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}
  <HeatControls
    kindGroups={ZONE_KIND_GROUPS}
    bind:kind
    bind:team
    layers={packLayers}
    showTeam={false}
    showPlayer={false}
    showRoundRange={false}
    extraControls={mapSelect}
  />
  {#if !map}
    <!-- The radar's frame, reserved while no map is picked (the heatmaps'
         rule): ZonesRadar ITSELF in its reserve state (map '' → no pack
         read, no paint, no list) — the loaded radar's own .zr chain, so the
         blank box is the loaded box by construction: the same fitRadar
         --radar-h cap, the same pre-pack --heat-aspect fallback, the same
         .heat-canvas-wrap width cap and the same canvas-driven height (the
         wrap's background is the box the empty state shows). There is no
         hand-written aspect here: a mismatch would be a jump the moment a
         map is picked. heat-radar-reserve marks the frame (the class
         HeatmapCard's reserve carries) while no map is picked. -->
    <ZonesRadar
      map=""
      {zoneMeta}
      {unit}
      subject={steamId}
      kind={shownKind}
      format={shownFormat}
      {layer}
      onLayers={onPackLayers}
      onCanvas={onRadarCanvas}
    />
  {:else if zoneRows.length === 0}
    <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map })}</p>
  {:else}
    <ZonesRadar {map} {zoneMeta} {unit} subject={steamId} kind={shownKind} format={shownFormat} {layer} onLayers={onPackLayers} onCanvas={onRadarCanvas} onRegion={onZoneRegion} />
  {/if}
  <ZoneEvents spectra={spectra} scope={shownScope || { kind: 'career', steamId, window: 'all', map, side: 'all' }} request={zoneRequest} />
  <!-- The floating cluster — the heatmap card's own arrangement (Generate
       always, disabled while no map is picked; Save image gated on a generated
       read AND the bridged canvas; Clear to its left), with the one status line
       above the buttons. It is rendered HERE, at the panel's root, and not
       inside the radar's wrap: the wrap is capped by --radar-h × aspect, so its
       bottom-right corner is not the panel's (the heatmap card's cluster sits in
       the card's own section for the same reason — style-m3a.css .heat-foot /
       .heat-view section). It renders in both branches, so Generate is visible
       before a map is picked, as on Profile → Heatmaps. -->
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
        <button class="btn primary heat-generate" disabled={loading || !map} onclick={generateClick}>
          <span class="codicon codicon-play" aria-hidden="true"></span>
          {loading ? S.heatmaps.generating : unit ? S.heatmaps.regenerate : S.heatmaps.generate}
        </button>
      </div>
    </div>
  </div>
</div>
