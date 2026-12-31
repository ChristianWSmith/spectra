<script>
  // The zones scope: the one composition every Zones built-in declares, the zone twin of the
  // heatmap scope (HeatmapScope). A built-in names its SCOPE and nothing else:
  //
  //   { kind: 'match', matchId, map }     the match's zones: player, team, round and floor controls
  //   { kind: 'map', map }                the map's zones, the all-players aggregate
  //   { kind: 'career', steamId, map }    one player's career zones on one map (map '' = none picked)
  //
  // The scope decides the viewstate key, the figures' read (GetZoneValues, GetMapZoneValues or
  // GetCareerZoneValues), the metric the figures are labelled with, the subject the radar draws,
  // the zone popup's scope and the controls shown. The controls and the Generate machine are
  // one: a control change only marks the figures out of date, and only Generate reads.
  // Content only: no tabs and no sub-tabs. The match's roster, rounds and players are loaded
  // by the host and passed in (the team filter's membership, bots included, is the host's).
  import * as S from '../strings/index.js';
  import { errText, settledValue, loadThen, whileCurrent } from '../helperdefs.js';
  import { subscribeActiveZones, zoneEpoch } from '../activezones.svelte.js';
  import { seed, remember, matchKey } from '../viewstate.svelte.js';
  import { zoneDefaults, filterKey, teamIdsFor, fetchFilter, ZONE_KIND_GROUPS, zoneRegion } from '../heatmapshared.js';
  import { heatRegionTakesBBox } from '../heatkinds.js';
  import { zoneUnit, zoneRasterName, metricCatalog } from '../builtins/match/panelhelpers.js';
  import ZonesRadar from './ZonesRadar.svelte';
  import HeatControls from './HeatControls.svelte';
  import ErrorBanner from './ErrorBanner.svelte';
  import ZoneEvents from './ZoneEvents.svelte';

  let {
    spectra,
    scope,
    players = [],
    roster = [],
    rounds = [],
    roundScores = [],
    teamLabels = undefined,
    extraControls = null,
    noMapText = '',
  } = $props();

  const isMatch = $derived(scope.kind === 'match');
  const map = $derived(scope.map || '');
  const subject = $derived(scope.kind === 'match' ? player : scope.kind === 'career' ? scope.steamId : '');
  // The scope the figures are read under and the zone popup lists: the same population the figures count.
  const readScope = $derived(
    scope.kind === 'match'
      ? { kind: 'match', matchId: scope.matchId }
      : scope.kind === 'map'
        ? { kind: 'map', map: scope.map }
        : { kind: 'career', steamId: scope.steamId, window: 'all', map, side: 'all' },
  );
  const registryKey = $derived(
    scope.kind === 'match'
      ? matchKey('zones', scope.matchId)
      : scope.kind === 'map'
        ? `map-zones-${scope.map}`
        : `profile-zones-${scope.steamId}:${map}`,
  );

  // The controls AND the generated figures: view-local working state under this scope's key, the
  // HeatmapCard record shape. Deliberate ONE-time init capture; the effect below owns later changes.
  const zoneInit = () => ({ ...seed(registryKey, { ...zoneDefaults(), shownScope: null }), key: registryKey });
  const zoneSeed = zoneInit();

  let kind = $state(zoneSeed.kind);
  let player = $state(zoneSeed.player);
  let team = $state(zoneSeed.team); // '' | ct | t — SIDE at the round (the wire key stays `team`)
  let finalTeam = $state(zoneSeed.finalTeam); // '' | ct | t — the TEAM filter, keyed by final side
  let roundFrom = $state(zoneSeed.roundFrom);
  let roundTo = $state(zoneSeed.roundTo);
  let layer = $state(zoneSeed.layer);
  let unit = $state(zoneSeed.unit);
  let lastKey = $state(zoneSeed.lastKey);
  let readEpoch = $state(zoneSeed.readEpoch);
  // The kind, format, filter and scope the generated figures were READ under: the radar's labels
  // and the zone popup move only on Generate; the dirty gate stays on the live controls.
  let shownKind = $state(zoneSeed.shownKind);
  let shownFormat = $state(zoneSeed.shownFormat);
  let shownFilter = $state(zoneSeed.shownFilter);
  let shownScope = $state(zoneSeed.shownScope);

  // genRun: the Generate run counter: a read that is no longer the latest, or whose key changed
  // while it was out, lands nothing. A key change applies the NEW key's record and writes nothing.
  let genRun = 0;
  let zoneLastKey = zoneSeed.key;
  $effect(() => {
    const k = registryKey;
    const snap = { kind, player, team, finalTeam, roundFrom, roundTo, layer, unit, lastKey, readEpoch, shownKind, shownFormat, shownFilter, shownScope };
    if (k !== zoneLastKey) {
      zoneLastKey = k;
      genRun++;
      loading = false;
      const s = seed(k, { ...zoneDefaults(), shownScope: null });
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
      shownScope = s.shownScope;
      return;
    }
    remember(k, snap);
  });

  // The metric the figures are labelled with: the match's player figure or its aggregate, the map's
  // aggregate, or the career figure.
  const metricName = $derived(
    scope.kind === 'match' ? (player ? `match_zone_${kind}` : `match_zone_all_${kind}`) : scope.kind === 'map' ? `map_zone_all_${kind}` : `career_zone_${kind}`,
  );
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
  const format = $derived((catalog.get(metricName) || {}).format || 'int');

  // The zone set: the map's active zones, SUBSCRIBED (a zone's key is its POSITION in the set, so
  // labels and figures must move together). labelsEpoch is the epoch the delivered labels are
  // current for; labelsStale gates APPLYING a read that was in flight when a set write landed.
  let zoneMeta = $state(null);
  let labelsEpoch = $state(zoneEpoch());
  const labelsStale = $derived(zoneMeta !== null && labelsEpoch !== zoneEpoch());
  $effect(() => {
    const m = map;
    zoneMeta = null;
    if (!m) return undefined;
    return subscribeActiveZones(m, (meta) => {
      zoneMeta = meta;
      labelsEpoch = zoneEpoch();
    });
  });
  const zoneRows = $derived.by(() => {
    const places = zoneMeta && Array.isArray(zoneMeta.places) ? zoneMeta.places : [];
    return places.map((p, i) => ({ key: i, label: (p && (p.label || p.name)) || '' }));
  });

  // The pack's floor list, reported upward by the radar: the panel owns the floor index.
  let packLayers = $state([]);
  const onPackLayers = (ls) => {
    packLayers = ls;
    if (ls.length && layer >= ls.length) layer = 0;
  };

  // The dirty gate: the figures on screen no longer answer the controls, or a set write has moved
  // the epoch past them.
  const dirty = $derived(
    !!unit && (lastKey !== filterKey(kind, player, team, finalTeam, roundFrom, roundTo, layer) || readEpoch !== zoneEpoch()),
  );

  let loading = $state(false);
  let error = $state('');
  let radarCanvas = $state(null);
  let radarSettle = null;
  const onRadarCanvas = (c, settle) => {
    radarCanvas = c;
    radarSettle = settle || null;
  };

  // A zone click lists the zone's events under the filter and scope the figures were generated with.
  let zoneRequest = $state(null);
  function onZoneRegion(zone, kindNow) {
    const box = zoneRegion(zone);
    if (!box || !shownFilter || !heatRegionTakesBBox(kindNow)) return;
    zoneRequest = { kind: kindNow, box, filter: { ...shownFilter } };
  }

  // The read: one server-side admitted read, fired ONLY from the button, through the frame's tracker.
  function generateClick() {
    if (!map) return undefined;
    return spectra.track(runGenerate());
  }

  function readZones(filter) {
    if (scope.kind === 'match') return spectra.stateful.getZoneValues(scope.matchId, kind, filter);
    if (scope.kind === 'map') return spectra.stateful.getMapZoneValues(scope.map, kind, filter);
    return spectra.stateful.getCareerZoneValues(scope.steamId, map, kind, filter);
  }

  async function runGenerate() {
    if (roundFrom >= 0 && roundTo >= 0 && roundFrom > roundTo) {
      error = S.heatmaps.roundRangeError;
      return;
    }
    const run = ++genRun;
    const runKey = registryKey;
    // The values this read is sent under: lastKey records THESE, never the live controls after the await.
    const sent = { kind, player, team, finalTeam, roundFrom, roundTo };
    loading = true;
    error = '';
    const sel = layer;
    // The epoch this read is ISSUED at: a set write landing while it is in flight moves the keys the
    // rows are admitted under, so the figures land only while the epoch still stands.
    const issued = zoneEpoch();
    const issuedKind = kind;
    const issuedFormat = format;
    const issuedScope = readScope;
    try {
      const filter = fetchFilter({ roundFrom, roundTo, player, team, steamIds: teamIdsFor(roster, finalTeam) }, packLayers[sel], sel);
      const rows = await settledValue(readZones(filter));
      if (run !== genRun || runKey !== registryKey) return;
      // HOLD the applied figures while a set write whose labels already landed is pending; a write
      // that landed while in flight is caught by `issued`.
      if (!labelsStale && issued === zoneEpoch()) {
        unit = zoneUnit(rows);
        shownKind = issuedKind;
        shownFormat = issuedFormat;
        shownFilter = filter;
        shownScope = issuedScope;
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

  // Clear: drop the generated figures back to the pre-generate state (no fetch).
  function clearRead() {
    unit = null;
    shownFilter = null;
    lastKey = '';
    readEpoch = 0;
    error = '';
  }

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

<div class={isMatch ? 'match-zones' : scope.kind === 'map' ? 'map-zones' : 'prof-zones'}>
  {#if error}
    <ErrorBanner ondismiss={() => (error = '')} dismissLabel={S.heatmaps.dismissError}>{error}</ErrorBanner>
  {/if}
  {#if !map && isMatch}
    <p class="muted">{noMapText || S.heatmaps.zoneMapUnknown}</p>
  {:else}
    <HeatControls
      kindGroups={ZONE_KIND_GROUPS}
      bind:kind
      bind:team
      bind:finalTeam
      bind:player
      bind:roundFrom
      bind:roundTo
      bind:layer
      {players}
      {rounds}
      {roundScores}
      {teamLabels}
      layers={packLayers}
      showTeam={isMatch}
      showPlayer={isMatch}
      showRoundRange={isMatch}
      {extraControls}
    />
    {#if !map}
      <!-- The radar's frame, reserved while no map is picked: ZonesRadar in its reserve state (no pack read). -->
      <ZonesRadar map="" {zoneMeta} {unit} {subject} kind={shownKind} format={shownFormat} {layer} onLayers={onPackLayers} onCanvas={onRadarCanvas} onRegion={onZoneRegion} />
    {:else if zoneRows.length === 0}
      <p class="muted">{S.fill(S.heatmaps.zoneSetMissing, { map })}</p>
    {:else}
      <ZonesRadar {map} {zoneMeta} {unit} {subject} kind={shownKind} format={shownFormat} {layer} onLayers={onPackLayers} onCanvas={onRadarCanvas} onRegion={onZoneRegion} />
    {/if}
    <ZoneEvents spectra={spectra} scope={shownScope || readScope} request={zoneRequest} />
    <!-- The floating cluster: Generate always (disabled while no map is picked), Save image gated on a
         generated read AND the bridged canvas, Clear to its left. Rendered at the panel's root, not in
         the radar's wrap (style-m3a.css .heat-foot). -->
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
  {/if}
</div>
